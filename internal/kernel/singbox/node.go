// Package singbox 用「生成 config + 拉子进程」的方式接入 sing-box 内核。
//
// 为什么不用库：sing-box 作为库引入会带来几十个间接依赖和一套自己的启动模型，
// 而我们只需要 vless/vmess/trojan/ss2022 覆盖不到的 anytls/tuic/hysteria2 三种协议。
// xray 侧继续承担主协议（见 ADR-2），sing-box 只做补充，产物是一份 JSON + 一个进程。
//
// 取舍（重要）：
//   - sing-box 没有"热更用户"的 API（experimental.v2ray_api 只管统计，clash_api 不管用户），
//     所以用户变化靠**重启进程**生效。UpdateUsers 内置真正的防抖合并重启（debounce），
//     避免面板短时间批量推送 delta 时把子进程反复拉起。
//   - 流量统计按二进制能力自动探测：若本机 sing-box 编译包含 with_v2ray_api，自动挂载
//     loopback experimental.v2ray_api 并通过 gRPC QueryStats 回传每用户增量流量；
//     若为官方默认发布版（未编入 with_v2ray_api），则安全降级并不中断启动，同时打印明确提示。
//   - 重启意味着该节点上的连接会断一次。这是 sing-box 的固有限制，不是实现偷懒；
//     需要零中断的协议请用 xray 侧承载（vless/vmess/trojan/ss2022 支持热更用户）。
package singbox

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/uvian/velum/internal/gate"
	"github.com/uvian/velum/internal/panel"
)

// 支持的协议集合。anytls / tuic / hysteria2 在 xray 上游没有（wyx2685 fork 才有），
// 交给 sing-box 是"零协议补丁"这条 ADR 的落点。
var protocols = map[string]struct{}{
	"anytls":    {},
	"tuic":      {},
	"hysteria2": {},
	"hysteria":  {},
}

const (
	defaultDebounce       = 1500 * time.Millisecond
	defaultRestartBackoff = 2 * time.Second
	maxRestartBackoff     = 30 * time.Second
)

// Options 是进程相关配置，来自 config.yaml 的 Kernel 段。
type Options struct {
	Binary  string // 默认 sing-box
	WorkDir string // 默认 run/singbox，放生成的 config 与日志
	// Debounce 控制 UpdateUsers 合并重启的防抖窗口（默认 1.5s；< 0 表示立即同步重启，测试用）。
	Debounce time.Duration
	// LogMaxBytes 单个节点日志文件的滚动上限（默认 10 MiB，自动轮转到 .1 备份）。
	LogMaxBytes int64
	// RestartBackoff 子进程异常退出后的初始退避重拉间隔（默认 2s，指数退避上限 30s；< 0 禁用自动重拉）。
	RestartBackoff time.Duration
}

// Node 是一个 sing-box 承载的节点。
type Node struct {
	opts Options
	gate *gate.Gate

	mu        sync.Mutex
	tag       string
	node      *panel.NodeConfig
	users     []panel.UserInfo
	proc      process
	cfgPath   string
	logPath   string
	statsAddr string
	gen       int
	closed    bool

	lifeMu     sync.Mutex
	lifeCtx    context.Context
	lifeCancel context.CancelFunc

	debounceTimer *time.Timer
	debounceSeq   uint64

	v2rayAPIChecked   bool
	v2rayAPISupported bool
	v2rayAPIWarned    bool

	pendingMu      sync.Mutex
	pendingTraffic map[int][2]int64
}

// 两个可替换点，只为让单测不必真的拉进程 / 占端口。
var (
	newProcess = newExecProcess
	waitFor    = waitReady
)

// process 抽象子进程，测试里替换成假实现。
type process interface {
	Start() error
	Stop() error
	Running() bool
	Done() <-chan struct{}
	ExitErr() error
}

func New(g *gate.Gate, opts Options) *Node {
	if opts.Binary == "" {
		opts.Binary = "sing-box"
	}
	if opts.WorkDir == "" {
		opts.WorkDir = filepath.Join("run", "singbox")
	}
	if opts.Debounce == 0 {
		opts.Debounce = defaultDebounce
	}
	if opts.LogMaxBytes <= 0 {
		opts.LogMaxBytes = defaultLogMaxBytes
	}
	if opts.RestartBackoff == 0 {
		opts.RestartBackoff = defaultRestartBackoff
	}
	return &Node{opts: opts, gate: g}
}

func (n *Node) Name() string { return "singbox" }

func (n *Node) Supported(protocol string) bool {
	_, ok := protocols[normalize(protocol)]
	return ok
}

// Healthy 反映子进程当前是否处于真实存活状态（供 runner.report 向面板上报 kernel_status）。
func (n *Node) Healthy() bool {
	n.mu.Lock()
	defer n.mu.Unlock()
	return !n.closed && n.proc != nil && n.proc.Running()
}

func normalize(p string) string {
	p = strings.ToLower(strings.TrimSpace(p))
	if p == "hysteria2" || p == "hy2" {
		return "hysteria2"
	}
	return p
}

func (n *Node) ensureLifeLocked() {
	n.lifeMu.Lock()
	if n.lifeCtx == nil || n.closed || n.lifeCtx.Err() != nil {
		n.lifeCtx, n.lifeCancel = context.WithCancel(context.Background())
	}
	n.lifeMu.Unlock()
	n.closed = false
}

func (n *Node) getLifeCtx() context.Context {
	n.lifeMu.Lock()
	ctx := n.lifeCtx
	n.lifeMu.Unlock()
	return ctx
}

func (n *Node) cancelLife() {
	n.lifeMu.Lock()
	cancel := n.lifeCancel
	n.lifeCancel = nil
	n.lifeMu.Unlock()
	if cancel != nil {
		cancel()
	}
}

func (n *Node) cancelDebounceLocked() {
	if n.debounceTimer != nil {
		n.debounceTimer.Stop()
		n.debounceTimer = nil
	}
	n.debounceSeq++
}

func (n *Node) supportsV2RayAPILocked() bool {
	if !n.v2rayAPIChecked {
		n.v2rayAPIChecked = true
		n.v2rayAPISupported = probeV2RayAPI(n.opts.Binary)
		if !n.v2rayAPISupported && !n.v2rayAPIWarned {
			n.v2rayAPIWarned = true
			slog.Warn("singbox: binary built without with_v2ray_api; per-user traffic reporting disabled (rebuild sing-box with -tags with_v2ray_api to enable)",
				"binary", n.opts.Binary)
		}
	}
	return n.v2rayAPISupported
}

func (n *Node) Start(ctx context.Context, node *panel.NodeConfig, users []panel.UserInfo) error {
	n.mu.Lock()
	defer n.mu.Unlock()
	n.ensureLifeLocked()
	n.cancelDebounceLocked()
	return n.startLocked(ctx, node, users)
}

func (n *Node) startLocked(ctx context.Context, node *panel.NodeConfig, users []panel.UserInfo) error {
	if node == nil {
		return fmt.Errorf("singbox: nil node")
	}
	if !n.Supported(node.Protocol) {
		return fmt.Errorf("singbox: 不支持协议 %q", node.Protocol)
	}
	if node.ServerPort <= 0 || node.ServerPort > 65535 {
		return fmt.Errorf("singbox: 非法端口 %d", node.ServerPort)
	}

	var statsAddr string
	if n.supportsV2RayAPILocked() {
		if addr, err := allocLoopbackAddr(); err == nil {
			statsAddr = addr
		} else {
			slog.Warn("singbox: failed to allocate loopback port for v2ray_api stats; continuing without traffic stats", "err", err)
		}
	}

	cfg, err := BuildWithOptions(node, users, BuildOptions{V2RayAPIListen: statsAddr})
	if err != nil {
		return err
	}
	raw, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		return fmt.Errorf("singbox: 编码 config: %w", err)
	}

	dir := n.opts.WorkDir
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return fmt.Errorf("singbox: 建目录 %s: %w", dir, err)
	}
	tag := node.Tag
	if tag == "" {
		tag = fmt.Sprintf("node-%d", node.ServerPort)
	}
	cfgPath := filepath.Join(dir, tag+".json")
	logPath := filepath.Join(dir, tag+".log")
	if err := os.WriteFile(cfgPath, raw, 0o600); err != nil {
		return fmt.Errorf("singbox: 写 config: %w", err)
	}

	// 换配置 = 换进程。停旧进程前先抢救最后一拍统计流量，避免重启丢计费数据。
	if n.proc != nil {
		n.harvestStatsBestEffort(n.statsAddr)
		oldProc := n.proc
		n.proc = nil
		n.statsAddr = ""
		if err := oldProc.Stop(); err != nil {
			slog.Warn("singbox: 停旧进程", "tag", tag, "err", err)
		}
	}

	n.tag = tag
	n.node = node
	n.users = append([]panel.UserInfo(nil), users...)
	n.cfgPath = cfgPath
	n.logPath = logPath
	n.gen++
	gen := n.gen

	proc := newProcess(n.opts.Binary, []string{"run", "-c", cfgPath}, logPath, n.opts.LogMaxBytes)
	if err := proc.Start(); err != nil {
		return fmt.Errorf("singbox: 启动 %s: %w", n.opts.Binary, err)
	}
	if err := waitFor(ctx, node.Protocol, node.ListenIP, node.ServerPort, statsAddr, proc, 10*time.Second); err != nil {
		// 端口没起来通常是 config 被 sing-box 拒了，日志尾巴比 err 有用。
		_ = proc.Stop()
		return fmt.Errorf("singbox: 端口 %d 未就绪: %w（日志 %s: %s）", node.ServerPort, err, logPath, tail(logPath, 800))
	}
	n.proc = proc
	n.statsAddr = statsAddr
	lifeCtx := n.getLifeCtx()
	slog.Info("singbox started", "tag", tag, "protocol", node.Protocol, "port", node.ServerPort,
		"users", len(users), "config", cfgPath, "gen", gen, "v2ray_api", statsAddr != "")

	if done := proc.Done(); done != nil {
		go n.watchProcess(lifeCtx, proc, done, gen, time.Now())
	}
	return nil
}

// watchProcess 监控子进程是否异常退出；一旦崩溃立即置 proc=nil（让 Healthy()=false 并上报面板），
// 并在允许自动拉起时按指数退避重启以自愈。
func (n *Node) watchProcess(lifeCtx context.Context, proc process, done <-chan struct{}, gen int, startedAt time.Time) {
	if done == nil {
		return
	}
	select {
	case <-done:
	case <-lifeCtx.Done():
		return
	}

	n.mu.Lock()
	if n.closed || n.proc != proc || n.gen != gen {
		n.mu.Unlock()
		return
	}
	tag := n.tag
	logPath := n.logPath
	n.proc = nil
	n.statsAddr = ""
	backoff := n.opts.RestartBackoff
	n.mu.Unlock()

	slog.Error("singbox exited unexpectedly",
		"tag", tag, "gen", gen, "uptime", time.Since(startedAt).Round(time.Millisecond).String(),
		"err", proc.ExitErr(), "log_tail", tail(logPath, 800))

	if backoff < 0 {
		return
	}

	curBackoff := backoff
	for {
		timer := time.NewTimer(curBackoff)
		select {
		case <-lifeCtx.Done():
			timer.Stop()
			return
		case <-timer.C:
		}

		n.mu.Lock()
		if n.closed || n.gen != gen || n.node == nil || lifeCtx.Err() != nil {
			n.mu.Unlock()
			return
		}
		node := n.node
		users := append([]panel.UserInfo(nil), n.users...)
		err := n.startLocked(lifeCtx, node, users)
		n.mu.Unlock()
		if err == nil {
			slog.Info("singbox recovered after unexpected exit", "tag", tag)
			return
		}
		if lifeCtx.Err() != nil {
			return
		}
		slog.Warn("singbox auto-restart failed; retrying", "tag", tag, "next_in", curBackoff.String(), "err", err)
		curBackoff *= 2
		if curBackoff > maxRestartBackoff {
			curBackoff = maxRestartBackoff
		}
	}
}

func (n *Node) Reload(ctx context.Context, node *panel.NodeConfig, users []panel.UserInfo) error {
	n.mu.Lock()
	defer n.mu.Unlock()
	if n.node == nil {
		return fmt.Errorf("singbox: not started")
	}
	n.ensureLifeLocked()
	n.cancelDebounceLocked()
	if users == nil {
		users = n.users
	}
	slog.Info("singbox reloading (process restart)", "tag", n.tag)
	return n.startLocked(ctx, node, users)
}

// UpdateUsers：sing-box 无法热更用户，只能重写 config 再重启。
// 连续到达的用户变更会在 Debounce 窗口内合并成一次重启；配置非法（如 fail-closed 限速/空用户）立即同步报错。
func (n *Node) UpdateUsers(ctx context.Context, added, deleted, modified []panel.UserInfo) error {
	n.mu.Lock()
	defer n.mu.Unlock()
	if n.node == nil {
		return fmt.Errorf("singbox: not started")
	}
	users := mergeUsers(n.users, added, deleted, modified)
	if sameUsers(n.users, users) {
		return nil
	}
	// 先做前置校验（fail-closed：空用户 / 设备数 / 限速等），避免防抖异步阶段才暴露配置错误。
	if _, err := Build(n.node, users); err != nil {
		return err
	}
	n.users = users

	if n.opts.Debounce < 0 {
		n.cancelDebounceLocked()
		slog.Info("singbox restarting for user change",
			"tag", n.tag, "added", len(added), "deleted", len(deleted), "modified", len(modified), "total", len(users))
		return n.startLocked(ctx, n.node, users)
	}

	n.cancelDebounceLocked()
	seq := n.debounceSeq
	delay := n.opts.Debounce
	n.debounceTimer = time.AfterFunc(delay, func() {
		n.flushDebouncedRestart(seq)
	})
	slog.Debug("singbox user change coalesced for debounced restart",
		"tag", n.tag, "added", len(added), "deleted", len(deleted), "modified", len(modified),
		"total", len(users), "delay", delay.String())
	return nil
}

func (n *Node) flushDebouncedRestart(seq uint64) {
	n.mu.Lock()
	defer n.mu.Unlock()
	if n.closed || n.debounceSeq != seq || n.node == nil {
		return
	}
	n.debounceTimer = nil
	lifeCtx := n.getLifeCtx()
	if lifeCtx == nil || lifeCtx.Err() != nil {
		return
	}
	slog.Info("singbox restarting for coalesced user changes", "tag", n.tag, "total", len(n.users))
	if err := n.startLocked(lifeCtx, n.node, n.users); err != nil {
		slog.Error("singbox debounced restart failed", "tag", n.tag, "err", err)
	}
}

// SampleTraffic 实现 kernel.TrafficSampler：当 sing-box 启用了 experimental.v2ray_api 时，
// 拉取并重置每用户上下行增量，并与重启/关闭前抢救出的 pendingTraffic 合并返回。
func (n *Node) SampleTraffic() map[int][2]int64 {
	n.mu.Lock()
	addr := ""
	if !n.closed && n.proc != nil && n.proc.Running() {
		addr = n.statsAddr
	}
	n.mu.Unlock()

	if addr != "" {
		n.harvestStatsBestEffort(addr)
	}

	n.pendingMu.Lock()
	defer n.pendingMu.Unlock()
	if len(n.pendingTraffic) == 0 {
		return nil
	}
	out := n.pendingTraffic
	n.pendingTraffic = nil
	return out
}

func (n *Node) harvestStatsBestEffort(addr string) {
	if addr == "" {
		return
	}
	delta, err := queryV2RayStats(context.Background(), addr)
	if err != nil {
		slog.Debug("singbox: query v2ray_api stats failed", "addr", addr, "err", err)
		return
	}
	if len(delta) == 0 {
		return
	}
	n.pendingMu.Lock()
	if n.pendingTraffic == nil {
		n.pendingTraffic = make(map[int][2]int64, len(delta))
	}
	for uid, d := range delta {
		cur := n.pendingTraffic[uid]
		n.pendingTraffic[uid] = [2]int64{cur[0] + d[0], cur[1] + d[1]}
	}
	n.pendingMu.Unlock()
}

func (n *Node) Close() error {
	// 先于获取 n.mu 取消 lifeCtx，立刻打断 watchProcess / flushDebouncedRestart 中可能正持有 n.mu 阻塞在 waitFor 的重试流程。
	n.cancelLife()

	n.mu.Lock()
	n.closed = true
	n.cancelDebounceLocked()
	// 再次取消以防 Close 获取 n.mu 前有并发 Start/Reload 重建了 lifeCtx。
	n.cancelLife()
	proc := n.proc
	statsAddr := n.statsAddr
	tag := n.tag
	n.proc = nil
	n.statsAddr = ""
	n.node = nil
	n.mu.Unlock()

	if statsAddr != "" {
		n.harvestStatsBestEffort(statsAddr)
	}
	if proc == nil {
		return nil
	}
	err := proc.Stop()
	slog.Info("singbox stopped", "tag", tag)
	return err
}

func mergeUsers(current, added, deleted, modified []panel.UserInfo) []panel.UserInfo {
	drop := make(map[int]struct{}, len(deleted))
	for _, u := range deleted {
		drop[u.ID] = struct{}{}
	}
	out := make([]panel.UserInfo, 0, len(current)+len(added))
	for _, u := range current {
		if _, gone := drop[u.ID]; gone {
			continue
		}
		out = append(out, u)
	}
	for _, u := range append(append([]panel.UserInfo{}, added...), modified...) {
		replaced := false
		for i := range out {
			if out[i].ID == u.ID {
				out[i] = u
				replaced = true
				break
			}
		}
		if !replaced {
			out = append(out, u)
		}
	}
	return out
}

func sameUsers(a, b []panel.UserInfo) bool {
	if len(a) != len(b) {
		return false
	}
	idx := make(map[int]panel.UserInfo, len(a))
	for _, u := range a {
		idx[u.ID] = u
	}
	for _, u := range b {
		old, ok := idx[u.ID]
		if !ok || old.UUID != u.UUID || old.SpeedLimit != u.SpeedLimit || old.DeviceLimit != u.DeviceLimit {
			return false
		}
	}
	return true
}
