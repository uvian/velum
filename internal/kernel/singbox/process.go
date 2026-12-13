package singbox

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"os/exec"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"
)

const defaultLogMaxBytes int64 = 10 * 1024 * 1024 // 10 MiB

// rotatingLogWriter 把子进程 stdout/stderr 写入有界滚动日志文件（单文件达上限自动轮转到 .1 备份），
// 防止长期运行的 sing-box 把宿主机磁盘打满。
type rotatingLogWriter struct {
	path     string
	maxBytes int64

	mu   sync.Mutex
	f    *os.File
	size int64
}

func newRotatingLogWriter(path string, maxBytes int64) (*rotatingLogWriter, error) {
	if maxBytes <= 0 {
		maxBytes = defaultLogMaxBytes
	}
	w := &rotatingLogWriter{path: path, maxBytes: maxBytes}
	if err := w.openLocked(); err != nil {
		return nil, err
	}
	return w, nil
}

func (w *rotatingLogWriter) openLocked() error {
	f, err := os.OpenFile(w.path, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
	if err != nil {
		return err
	}
	var size int64
	if st, err := f.Stat(); err == nil {
		size = st.Size()
	}
	w.f = f
	w.size = size
	return nil
}

func (w *rotatingLogWriter) Write(p []byte) (int, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.f == nil {
		return 0, os.ErrClosed
	}
	if w.size+int64(len(p)) > w.maxBytes && w.size > 0 {
		_ = w.f.Close()
		w.f = nil
		_ = os.Rename(w.path, w.path+".1")
		if err := w.openLocked(); err != nil {
			return 0, err
		}
	}
	n, err := w.f.Write(p)
	w.size += int64(n)
	return n, err
}

func (w *rotatingLogWriter) Close() error {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.f == nil {
		return nil
	}
	err := w.f.Close()
	w.f = nil
	return err
}

// execProcess 是真的子进程实现：stdout/stderr 写入滚动日志文件，
// 退出时同步清理运行态并关闭 done 通道，供健康检查与异常拉起监控使用。
type execProcess struct {
	bin      string
	args     []string
	log      string
	maxBytes int64

	mu      sync.Mutex
	cmd     *exec.Cmd
	done    chan struct{}
	exitErr error
}

func newExecProcess(bin string, args []string, logPath string, maxBytes int64) process {
	return &execProcess{bin: bin, args: args, log: logPath, maxBytes: maxBytes}
}

func (p *execProcess) Start() error {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.cmd != nil {
		return fmt.Errorf("process already started")
	}
	lw, err := newRotatingLogWriter(p.log, p.maxBytes)
	if err != nil {
		return err
	}
	cmd := exec.Command(p.bin, p.args...)
	cmd.Stdout = lw
	cmd.Stderr = lw
	cmd.Stdin = nil
	if err := cmd.Start(); err != nil {
		_ = lw.Close()
		return err
	}
	p.cmd = cmd
	done := make(chan struct{})
	p.done = done
	p.exitErr = nil
	go func(c *exec.Cmd, w *rotatingLogWriter) {
		err := c.Wait()
		_ = w.Close()
		p.mu.Lock()
		if p.cmd == c {
			p.cmd = nil
		}
		p.exitErr = err
		p.mu.Unlock()
		close(done)
	}(cmd, lw)
	return nil
}

func (p *execProcess) Stop() error {
	p.mu.Lock()
	cmd := p.cmd
	done := p.done
	p.cmd = nil
	p.mu.Unlock()
	if cmd == nil || cmd.Process == nil {
		return nil
	}
	if runtime.GOOS != "windows" {
		_ = cmd.Process.Signal(syscall.SIGTERM)
		if done != nil {
			select {
			case <-done:
				return nil
			case <-time.After(1500 * time.Millisecond):
			}
		}
	}
	_ = cmd.Process.Kill()
	if done != nil {
		select {
		case <-done:
		case <-time.After(3500 * time.Millisecond):
			return fmt.Errorf("process did not exit within 5s")
		}
	}
	return nil
}

func (p *execProcess) Running() bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.cmd != nil
}

func (p *execProcess) Done() <-chan struct{} {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.done
}

func (p *execProcess) ExitErr() error {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.exitErr
}

// isUDPProtocol 判断 sing-box 承载协议是否纯 UDP/QUIC（不监听 TCP 端口）。
func isUDPProtocol(proto string) bool {
	switch normalize(proto) {
	case "tuic", "hysteria2", "hysteria":
		return true
	}
	return false
}

// waitReady 按协议区分就绪探测方式，并实时监控子进程退出通道（崩溃即快失败，不再傻等 10s）：
//   - TCP 协议（anytls）：拨号探测本地 TCP 监听端口。
//   - UDP/QUIC 协议（tuic / hysteria2）：
//     1) 若启用了 v2ray_api，拨号探测 loopback gRPC 监听端口（证明完整配置与入站均已启动）；
//     2) 否则在 Linux 上检查 /proc/net/udp{,6} 是否已绑定目标端口；
//     3) 非 Linux 或受限 procfs 回退为短稳态存活探测（确认进程在窗口内未报错退出）。
func waitReady(ctx context.Context, proto, listen string, port int, statsAddr string, proc process, timeout time.Duration) error {
	var procDone <-chan struct{}
	if proc != nil {
		procDone = proc.Done()
	}
	checkExited := func() error {
		if procDone == nil {
			return nil
		}
		select {
		case <-procDone:
			if err := proc.ExitErr(); err != nil {
				return fmt.Errorf("process exited prematurely: %w", err)
			}
			return errors.New("process exited prematurely")
		default:
			return nil
		}
	}

	if isUDPProtocol(proto) {
		if statsAddr != "" {
			return waitTCPAddr(ctx, statsAddr, procDone, proc, timeout)
		}
		return waitUDPPort(ctx, port, procDone, proc, timeout)
	}

	host := listen
	switch host {
	case "", "0.0.0.0", "::", "[::]":
		host = "127.0.0.1"
	}
	addr := net.JoinHostPort(host, strconv.Itoa(port))
	if err := checkExited(); err != nil {
		return err
	}
	return waitTCPAddr(ctx, addr, procDone, proc, timeout)
}

func waitTCPAddr(ctx context.Context, addr string, procDone <-chan struct{}, proc process, timeout time.Duration) error {
	deadline := time.Now().Add(timeout)
	tick := time.NewTicker(100 * time.Millisecond)
	defer tick.Stop()
	var last error
	for {
		if procDone != nil {
			select {
			case <-procDone:
				if err := proc.ExitErr(); err != nil {
					return fmt.Errorf("process exited prematurely: %w", err)
				}
				return errors.New("process exited prematurely")
			default:
			}
		}
		d := net.Dialer{Timeout: 500 * time.Millisecond}
		c, err := d.DialContext(ctx, "tcp", addr)
		if err == nil {
			_ = c.Close()
			return nil
		}
		last = err
		if time.Now().After(deadline) {
			return fmt.Errorf("dial %s: %w", addr, last)
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-procDone:
			if err := proc.ExitErr(); err != nil {
				return fmt.Errorf("process exited prematurely: %w", err)
			}
			return errors.New("process exited prematurely")
		case <-tick.C:
		}
	}
}

func waitUDPPort(ctx context.Context, port int, procDone <-chan struct{}, proc process, timeout time.Duration) error {
	deadline := time.Now().Add(timeout)
	tick := time.NewTicker(100 * time.Millisecond)
	defer tick.Stop()

	// Linux 下优先通过 /proc/net/udp{,6} 直接确认内核 UDP 套接字已绑定目标端口。
	procReadable := runtime.GOOS == "linux" && procNetUDPReadable()
	settleUntil := time.Now().Add(500 * time.Millisecond)

	for {
		if procDone != nil {
			select {
			case <-procDone:
				if err := proc.ExitErr(); err != nil {
					return fmt.Errorf("process exited prematurely: %w", err)
				}
				return errors.New("process exited prematurely")
			default:
			}
		}
		if procReadable {
			if udpPortBound(port) {
				return nil
			}
		} else if !time.Now().Before(settleUntil) {
			if proc != nil && !proc.Running() {
				return errors.New("process not running after settle window")
			}
			return nil
		}
		if time.Now().After(deadline) {
			return fmt.Errorf("udp port %d not bound within %s", port, timeout)
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-procDone:
			if err := proc.ExitErr(); err != nil {
				return fmt.Errorf("process exited prematurely: %w", err)
			}
			return errors.New("process exited prematurely")
		case <-tick.C:
		}
	}
}

func procNetUDPReadable() bool {
	for _, p := range []string{"/proc/net/udp", "/proc/net/udp6"} {
		if f, err := os.Open(p); err == nil {
			_ = f.Close()
			return true
		}
	}
	return false
}

// udpPortBound 检查 Linux /proc/net/udp 与 /proc/net/udp6 中是否存在已绑定到 port 的本地套接字。
func udpPortBound(port int) bool {
	wantHex := fmt.Sprintf(":%04X", port)
	for _, path := range []string{"/proc/net/udp", "/proc/net/udp6"} {
		f, err := os.Open(path)
		if err != nil {
			continue
		}
		found := false
		sc := bufio.NewScanner(f)
		// 跳过表头
		if sc.Scan() {
			for sc.Scan() {
				fields := strings.Fields(sc.Text())
				if len(fields) >= 2 && strings.HasSuffix(strings.ToUpper(fields[1]), wantHex) {
					found = true
					break
				}
			}
		}
		_ = f.Close()
		if found {
			return true
		}
	}
	return false
}

// tail 以 O(max) 内存安全读取日志文件尾部，避免大日志整文件读入内存。
func tail(path string, max int) string {
	if max <= 0 {
		return ""
	}
	f, err := os.Open(path)
	if err != nil {
		return ""
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil {
		return ""
	}
	size := st.Size()
	if size <= 0 {
		return ""
	}
	if size > int64(max) {
		if _, err := f.Seek(size-int64(max), io.SeekStart); err != nil {
			return ""
		}
	}
	b, err := io.ReadAll(io.LimitReader(f, int64(max)))
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(b))
}
