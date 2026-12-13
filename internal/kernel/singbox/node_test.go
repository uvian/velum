package singbox

import (
	"context"
	"encoding/json"
	"errors"
	"net"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/uvian/velum/internal/gate"
	"github.com/uvian/velum/internal/panel"
	"github.com/xtls/xray-core/app/stats/command"
	"google.golang.org/grpc"
)

func certNode(proto string) *panel.NodeConfig {
	return &panel.NodeConfig{
		Protocol:    proto,
		ListenIP:    "0.0.0.0",
		ServerPort:  8443,
		Tag:         "node-9",
		TLSSettings: json.RawMessage(`{"server_name":"example.com","cert_file":"/c.pem","key_file":"/k.pem"}`),
	}
}

func us() []panel.UserInfo {
	return []panel.UserInfo{{ID: 1, UUID: "uuid-a"}, {ID: 2, UUID: "uuid-b"}}
}

func inboundOf(t *testing.T, cfg map[string]any) map[string]any {
	t.Helper()
	in, ok := cfg["inbounds"].([]any)
	if !ok || len(in) != 1 {
		t.Fatalf("inbounds 形状不对: %#v", cfg["inbounds"])
	}
	m, ok := in[0].(map[string]any)
	if !ok {
		t.Fatalf("inbound 不是对象: %#v", in[0])
	}
	return m
}

func TestBuildAnytls(t *testing.T) {
	n := certNode("anytls")
	n.PaddingScheme = json.RawMessage(`["stop=8","0=30-30"]`)
	cfg, err := Build(n, us())
	if err != nil {
		t.Fatalf("Build: %v", err)
	}
	in := inboundOf(t, cfg)
	if in["type"] != "anytls" || in["listen_port"] != 8443 || in["tag"] != "node-9" {
		t.Fatalf("inbound 基础字段错: %#v", in)
	}
	users := in["users"].([]any)
	if len(users) != 2 {
		t.Fatalf("用户数 %d", len(users))
	}
	first := users[0].(map[string]any)
	if first["password"] != "uuid-a" || first["name"] != "1.uuid-a" {
		t.Fatalf("用户字段错: %#v", first)
	}
	scheme := in["padding_scheme"].([]string)
	if len(scheme) != 2 || scheme[0] != "stop=8" {
		t.Fatalf("padding_scheme 没透传: %#v", in["padding_scheme"])
	}
	tls := in["tls"].(map[string]any)
	if tls["enabled"] != true || tls["certificate_path"] != "/c.pem" || tls["server_name"] != "example.com" {
		t.Fatalf("tls 段错: %#v", tls)
	}
}

func TestBuildTuicDefaults(t *testing.T) {
	n := certNode("tuic")
	cfg, err := Build(n, us())
	if err != nil {
		t.Fatalf("Build: %v", err)
	}
	in := inboundOf(t, cfg)
	if in["type"] != "tuic" {
		t.Fatalf("type=%v", in["type"])
	}
	// 面板没下发时要落到 sing-box 能接受的默认值，否则 config 直接被拒。
	if in["congestion_control"] != "bbr" || in["auth_timeout"] != "3s" || in["zero_rtt_handshake"] != false {
		t.Fatalf("tuic 默认值错: %#v", in)
	}
	u := in["users"].([]any)[0].(map[string]any)
	if u["uuid"] != "uuid-a" || u["password"] != "uuid-a" {
		t.Fatalf("tuic 用户字段错: %#v", u)
	}
}

func TestBuildHysteria2ObfsAndBandwidth(t *testing.T) {
	n := certNode("hysteria2")
	n.UpMbps, n.DownMbps = 100, 500
	n.Obfs, n.ObfsPassword = "salamander", "pw"
	cfg, err := Build(n, us())
	if err != nil {
		t.Fatalf("Build: %v", err)
	}
	in := inboundOf(t, cfg)
	if in["up_mbps"] != 100 || in["down_mbps"] != 500 {
		t.Fatalf("带宽没透传: %#v", in)
	}
	obfs := in["obfs"].(map[string]any)
	if obfs["type"] != "salamander" || obfs["password"] != "pw" {
		t.Fatalf("obfs 段错: %#v", obfs)
	}
}

func TestBuildIgnoresUnknownObfs(t *testing.T) {
	n := certNode("hysteria2")
	n.Obfs, n.ObfsPassword = "not-a-real-obfs", "pw"
	cfg, err := Build(n, us())
	if err != nil {
		t.Fatalf("Build: %v", err)
	}
	// 认不出的 obfs 必须整段丢掉：写进去 sing-box 会拒掉整份 config，
	// 结果是"节点起不来"，比"没有 obfs"严重得多。
	if _, ok := inboundOf(t, cfg)["obfs"]; ok {
		t.Fatal("未知 obfs 不该写进 config")
	}
}

func TestBuildHysteriaAliasMapsToV2(t *testing.T) {
	n := certNode("hysteria")
	cfg, err := Build(n, us())
	if err != nil {
		t.Fatalf("Build: %v", err)
	}
	if inboundOf(t, cfg)["type"] != "hysteria2" {
		t.Fatalf("hysteria 应映射成 hysteria2: %v", inboundOf(t, cfg)["type"])
	}
}

func TestBuildRejects(t *testing.T) {
	cases := []struct {
		name string
		node *panel.NodeConfig
		user []panel.UserInfo
		want string
	}{
		{"无证书", &panel.NodeConfig{Protocol: "tuic", ServerPort: 443}, us(), "缺少证书"},
		{"未知协议", certNode("vless"), us(), "不支持协议"},
		{"空用户", certNode("anytls"), nil, "没有可用用户"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if _, err := Build(c.node, c.user); err == nil || !strings.Contains(err.Error(), c.want) {
				t.Fatalf("期望包含 %q 的错误，得到 %v", c.want, err)
			}
		})
	}
}

// fakeProcess 线程安全地记录启停次数，支持模拟异常崩溃。
type fakeProcess struct {
	mu       sync.Mutex
	starts   int
	stops    int
	running  bool
	startErr error
	done     chan struct{}
	exitErr  error
}

func (f *fakeProcess) Start() error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.starts++
	if f.startErr != nil {
		return f.startErr
	}
	f.running = true
	f.exitErr = nil
	f.done = make(chan struct{})
	return nil
}

func (f *fakeProcess) Stop() error {
	f.mu.Lock()
	f.stops++
	f.running = false
	d := f.done
	f.mu.Unlock()
	if d != nil {
		select {
		case <-d:
		default:
			close(d)
		}
	}
	return nil
}

func (f *fakeProcess) crash(err error) {
	f.mu.Lock()
	f.running = false
	f.exitErr = err
	d := f.done
	f.mu.Unlock()
	if d != nil {
		select {
		case <-d:
		default:
			close(d)
		}
	}
}

func (f *fakeProcess) Running() bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.running
}

func (f *fakeProcess) Done() <-chan struct{} {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.done
}

func (f *fakeProcess) ExitErr() error {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.exitErr
}

func (f *fakeProcess) counts() (starts, stops int) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.starts, f.stops
}

func withFakes(t *testing.T, ok bool) (*fakeProcess, func()) {
	t.Helper()
	fp := &fakeProcess{}
	oldNew, oldWait, oldProbe := newProcess, waitFor, probeV2RayAPI
	newProcess = func(string, []string, string, int64) process { return fp }
	waitFor = func(context.Context, string, string, int, string, process, time.Duration) error {
		if ok {
			return nil
		}
		return context.DeadlineExceeded
	}
	probeV2RayAPI = func(string) bool { return false }
	return fp, func() { newProcess, waitFor, probeV2RayAPI = oldNew, oldWait, oldProbe }
}

func TestStartWritesConfigAndRestartsWithUsers(t *testing.T) {
	fp, restore := withFakes(t, true)
	defer restore()

	dir := t.TempDir()
	g := gate.New()
	defer g.Close()
	n := New(g, Options{Binary: "sing-box", WorkDir: dir, Debounce: -1})

	ctx := context.Background()
	if err := n.Start(ctx, certNode("anytls"), us()); err != nil {
		t.Fatalf("Start: %v", err)
	}
	cfgPath := filepath.Join(dir, "node-9.json")
	raw, err := os.ReadFile(cfgPath)
	if err != nil {
		t.Fatalf("config 没落盘: %v", err)
	}
	if !strings.Contains(string(raw), "uuid-a") {
		t.Fatalf("config 里没有用户: %s", raw)
	}
	if s, _ := fp.counts(); s != 1 {
		t.Fatalf("进程启动 %d 次", s)
	}
	if !n.Healthy() {
		t.Fatal("expected Healthy()=true after Start")
	}

	// 用户变化 → 重写 config + 重启（sing-box 无法热更用户）。
	newUser := []panel.UserInfo{{ID: 3, UUID: "uuid-c"}}
	if err := n.UpdateUsers(ctx, newUser, nil, nil); err != nil {
		t.Fatalf("UpdateUsers: %v", err)
	}
	if s, st := fp.counts(); s != 2 || st != 1 {
		t.Fatalf("期望重启（starts=%d stops=%d）", s, st)
	}
	// added 是"新增"，老的必须还在（删人走 deleted 参数）。
	raw, _ = os.ReadFile(cfgPath)
	if !strings.Contains(string(raw), "uuid-c") || !strings.Contains(string(raw), "uuid-a") {
		t.Fatalf("重启后的 config 没带上新用户: %s", raw)
	}
	if strings.Count(string(raw), `"password"`) != 3 {
		t.Fatalf("期望 3 个用户，得到 %s", raw)
	}

	if err := n.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}
	if n.Healthy() {
		t.Fatal("expected Healthy()=false after Close")
	}
}

func TestUpdateUsersDebounceCoalescesBursts(t *testing.T) {
	fp, restore := withFakes(t, true)
	defer restore()

	dir := t.TempDir()
	g := gate.New()
	defer g.Close()
	n := New(g, Options{Binary: "sing-box", WorkDir: dir, Debounce: 60 * time.Millisecond})
	defer n.Close()

	ctx := context.Background()
	if err := n.Start(ctx, certNode("tuic"), us()); err != nil {
		t.Fatalf("Start: %v", err)
	}

	// 短时间内连续推 5 条用户增量，必须合并成一次重启，不能拉起 5 次进程。
	for i := 3; i <= 7; i++ {
		if err := n.UpdateUsers(ctx, []panel.UserInfo{{ID: i, UUID: "uuid-" + string(rune('a'+i))}}, nil, nil); err != nil {
			t.Fatalf("UpdateUsers %d: %v", i, err)
		}
		time.Sleep(8 * time.Millisecond)
	}

	// 防抖窗口结束后应恰好额外重启 1 次（总 starts == 2）。
	deadline := time.Now().Add(time.Second)
	for time.Now().Before(deadline) {
		if s, _ := fp.counts(); s >= 2 {
			break
		}
		time.Sleep(15 * time.Millisecond)
	}
	// 再等一个窗口确认没有多余重启。
	time.Sleep(100 * time.Millisecond)
	if s, st := fp.counts(); s != 2 || st != 1 {
		t.Fatalf("burst of 5 updates should coalesce into 1 restart (starts=2, stops=1), got starts=%d stops=%d", s, st)
	}
	raw, err := os.ReadFile(filepath.Join(dir, "node-9.json"))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Count(string(raw), `"uuid"`) != 7 {
		t.Fatalf("expected all 7 users in coalesced config, got:\n%s", raw)
	}
}

func TestUpdateUsersNoopWhenUnchanged(t *testing.T) {
	fp, restore := withFakes(t, true)
	defer restore()
	n := New(gate.New(), Options{WorkDir: t.TempDir(), Debounce: -1})
	defer n.Close()
	ctx := context.Background()
	if err := n.Start(ctx, certNode("tuic"), us()); err != nil {
		t.Fatalf("Start: %v", err)
	}
	// 同名同 uuid 的"变更"不该触发重启（面板常见重复推同一批）。
	if err := n.UpdateUsers(ctx, []panel.UserInfo{{ID: 1, UUID: "uuid-a"}}, nil, nil); err != nil {
		t.Fatalf("UpdateUsers: %v", err)
	}
	if s, _ := fp.counts(); s != 1 {
		t.Fatalf("不该重启，实际启动 %d 次", s)
	}
}

func TestStartFailsWhenPortNeverOpens(t *testing.T) {
	fp, restore := withFakes(t, false)
	defer restore()
	n := New(gate.New(), Options{WorkDir: t.TempDir()})
	defer n.Close()
	err := n.Start(context.Background(), certNode("anytls"), us())
	if err == nil || !strings.Contains(err.Error(), "未就绪") {
		t.Fatalf("期望端口未就绪的错误，得到 %v", err)
	}
	if _, st := fp.counts(); st != 1 {
		t.Fatal("端口没起来要把半死的进程收掉")
	}
	if n.Healthy() {
		t.Fatal("启动失败后 Healthy() 必须为 false")
	}
}

func TestCrashWatchdogMarksUnhealthyAndRecovers(t *testing.T) {
	var (
		mu    sync.Mutex
		procs []*fakeProcess
	)
	oldNew, oldWait, oldProbe := newProcess, waitFor, probeV2RayAPI
	defer func() { newProcess, waitFor, probeV2RayAPI = oldNew, oldWait, oldProbe }()
	newProcess = func(string, []string, string, int64) process {
		fp := &fakeProcess{}
		mu.Lock()
		procs = append(procs, fp)
		mu.Unlock()
		return fp
	}
	waitFor = func(context.Context, string, string, int, string, process, time.Duration) error { return nil }
	probeV2RayAPI = func(string) bool { return false }

	n := New(gate.New(), Options{WorkDir: t.TempDir(), RestartBackoff: 30 * time.Millisecond})
	defer n.Close()
	if err := n.Start(context.Background(), certNode("hysteria2"), us()); err != nil {
		t.Fatalf("Start: %v", err)
	}
	if !n.Healthy() {
		t.Fatal("expected Healthy()=true initially")
	}

	// 模拟子进程异常崩溃
	mu.Lock()
	firstProc := procs[0]
	mu.Unlock()
	firstProc.crash(errors.New("signal: killed"))

	// 崩溃后看门狗立刻感知并置 Healthy()=false，随后自动拉起新进程恢复 Healthy()=true。
	deadline := time.Now().Add(time.Second)
	recovered := false
	for time.Now().Before(deadline) {
		mu.Lock()
		count := len(procs)
		mu.Unlock()
		if count >= 2 && n.Healthy() {
			recovered = true
			break
		}
		time.Sleep(15 * time.Millisecond)
	}
	if !recovered {
		t.Fatal("expected watchdog to auto-restart singbox after unexpected crash")
	}
}

func TestExecProcessUnexpectedExitSyncsRunningState(t *testing.T) {
	logPath := filepath.Join(t.TempDir(), "crash.log")
	p := newExecProcess("sh", []string{"-c", "echo boom >&2; exit 2"}, logPath, 1024)
	if err := p.Start(); err != nil {
		t.Fatalf("Start sh: %v", err)
	}
	select {
	case <-p.Done():
	case <-time.After(3 * time.Second):
		t.Fatal("process did not exit")
	}
	if p.Running() {
		t.Fatal("Running() must be false after child process exits unexpectedly")
	}
	if p.ExitErr() == nil {
		t.Fatal("expected non-nil ExitErr() for exit code 2")
	}
	if got := tail(logPath, 64); !strings.Contains(got, "boom") {
		t.Fatalf("expected 'boom' in log tail, got %q", got)
	}
}

func TestWaitReadyUDPvsTCPAndEarlyExit(t *testing.T) {
	// 1) UDP 协议（tuic / hysteria2）真实绑定本地 UDP 端口时，waitReady 绝不误判超时。
	pc, err := net.ListenPacket("udp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer pc.Close()
	udpPort := pc.LocalAddr().(*net.UDPAddr).Port

	fp := &fakeProcess{}
	_ = fp.Start()
	defer fp.Stop()
	if err := waitReady(context.Background(), "hysteria2", "0.0.0.0", udpPort, "", fp, 2*time.Second); err != nil {
		t.Fatalf("waitReady for bound UDP hysteria2 port failed: %v", err)
	}

	// 2) 子进程提前崩溃时，waitReady 必须立即快速失败，而不是傻等 timeout。
	fpDead := &fakeProcess{}
	_ = fpDead.Start()
	fpDead.crash(errors.New("bad config"))
	start := time.Now()
	err = waitReady(context.Background(), "anytls", "127.0.0.1", 1, "", fpDead, 5*time.Second)
	if err == nil || !strings.Contains(err.Error(), "exited prematurely") {
		t.Fatalf("expected premature exit error, got %v", err)
	}
	if time.Since(start) > time.Second {
		t.Fatalf("waitReady should fail fast on premature exit, took %v", time.Since(start))
	}
}

func TestRotatingLogWriterAndBoundedTail(t *testing.T) {
	logPath := filepath.Join(t.TempDir(), "node.log")
	w, err := newRotatingLogWriter(logPath, 64)
	if err != nil {
		t.Fatal(err)
	}
	_, _ = w.Write([]byte(strings.Repeat("A", 50) + "\n"))
	_, _ = w.Write([]byte(strings.Repeat("B", 50) + "\n"))
	_ = w.Close()

	if _, err := os.Stat(logPath + ".1"); err != nil {
		t.Fatalf("expected rotated backup %s.1 to exist: %v", logPath, err)
	}
	got := tail(logPath, 20)
	if len(got) > 20 || !strings.Contains(got, "BBBB") {
		t.Fatalf("unexpected bounded tail: %q", got)
	}
}

type fakeV2RayStatsServer struct {
	mu    sync.Mutex
	stats map[string]int64
	calls atomic.Int32
}

func (s *fakeV2RayStatsServer) queryStats(_ context.Context, req *command.QueryStatsRequest) (*command.QueryStatsResponse, error) {
	s.calls.Add(1)
	s.mu.Lock()
	defer s.mu.Unlock()
	resp := &command.QueryStatsResponse{}
	for k, v := range s.stats {
		if req.Pattern == "" || strings.Contains(k, req.Pattern) {
			resp.Stat = append(resp.Stat, &command.Stat{Name: k, Value: v})
			if req.Reset_ {
				s.stats[k] = 0
			}
		}
	}
	return resp, nil
}

func TestV2RayAPIStatsGRPCAndPreRestartHarvest(t *testing.T) {
	// 启动真实 loopback gRPC 服务，注册与 sing-box 完全一致的 /v2ray.core.app.stats.command.StatsService/QueryStats
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	srv := &fakeV2RayStatsServer{
		stats: map[string]int64{
			"user>>>1.uuid-a>>>traffic>>>uplink":   1234,
			"user>>>1.uuid-a>>>traffic>>>downlink": 5678,
			"user>>>2.uuid-b>>>traffic>>>uplink":   90,
		},
	}
	gs := grpc.NewServer()
	gs.RegisterService(&grpc.ServiceDesc{
		ServiceName: "v2ray.core.app.stats.command.StatsService",
		HandlerType: (*any)(nil),
		Methods: []grpc.MethodDesc{
			{
				MethodName: "QueryStats",
				Handler: func(_ any, ctx context.Context, dec func(any) error, _ grpc.UnaryServerInterceptor) (any, error) {
					var req command.QueryStatsRequest
					if err := dec(&req); err != nil {
						return nil, err
					}
					return srv.queryStats(ctx, &req)
				},
			},
		},
	}, srv)
	go func() { _ = gs.Serve(ln) }()
	defer gs.Stop()

	oldNew, oldWait, oldProbe, oldAlloc := newProcess, waitFor, probeV2RayAPI, allocLoopbackAddr
	defer func() {
		newProcess, waitFor, probeV2RayAPI, allocLoopbackAddr = oldNew, oldWait, oldProbe, oldAlloc
	}()
	newProcess = func(string, []string, string, int64) process { return &fakeProcess{} }
	waitFor = func(context.Context, string, string, int, string, process, time.Duration) error { return nil }
	probeV2RayAPI = func(string) bool { return true }
	allocLoopbackAddr = func() (string, error) { return ln.Addr().String(), nil }

	dir := t.TempDir()
	n := New(gate.New(), Options{WorkDir: dir, Debounce: -1})
	defer n.Close()

	if err := n.Start(context.Background(), certNode("tuic"), us()); err != nil {
		t.Fatalf("Start with v2ray_api: %v", err)
	}
	raw, err := os.ReadFile(filepath.Join(dir, "node-9.json"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(raw), `"v2ray_api"`) || !strings.Contains(string(raw), ln.Addr().String()) {
		t.Fatalf("expected experimental.v2ray_api in config, got:\n%s", raw)
	}

	// 触发 Reload 前，节点应主动抢救未采样流量；随后再新增流量并 SampleTraffic，须合并两段增量。
	if err := n.Reload(context.Background(), certNode("tuic"), us()); err != nil {
		t.Fatalf("Reload: %v", err)
	}
	srv.mu.Lock()
	srv.stats["user>>>1.uuid-a>>>traffic>>>uplink"] = 100
	srv.mu.Unlock()

	got := n.SampleTraffic()
	if got[1] != [2]int64{1334, 5678} || got[2] != [2]int64{90, 0} {
		t.Fatalf("unexpected sampled traffic across reload: %+v", got)
	}
	if got2 := n.SampleTraffic(); len(got2) != 0 {
		t.Fatalf("expected empty sample after reset, got %+v", got2)
	}
}

func TestCloseInterruptsWatchProcessRetryImmediately(t *testing.T) {
	fp := &fakeProcess{}
	oldNew, oldWait, oldProbe := newProcess, waitFor, probeV2RayAPI
	defer func() { newProcess, waitFor, probeV2RayAPI = oldNew, oldWait, oldProbe }()

	var waitCalls atomic.Int32
	inRetryWait := make(chan struct{})
	var signalOnce sync.Once

	newProcess = func(string, []string, string, int64) process { return fp }
	probeV2RayAPI = func(string) bool { return false }
	waitFor = func(ctx context.Context, _ string, _ string, _ int, _ string, _ process, _ time.Duration) error {
		if waitCalls.Add(1) == 1 {
			return nil
		}
		// 模拟 watchProcess 重拉期间在持锁状态下的长时间 waitFor 阻塞（最多 10s）。
		signalOnce.Do(func() { close(inRetryWait) })
		timer := time.NewTimer(10 * time.Second)
		defer timer.Stop()
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-timer.C:
			return context.DeadlineExceeded
		}
	}

	g := gate.New()
	defer g.Close()
	n := New(g, Options{
		Binary:         "sing-box",
		WorkDir:        t.TempDir(),
		Debounce:       -1,
		RestartBackoff: 10 * time.Millisecond,
	})

	if err := n.Start(context.Background(), certNode("hysteria2"), us()); err != nil {
		t.Fatalf("Start: %v", err)
	}

	// 触发子进程崩溃，等待 watchProcess 拿到 n.mu 并阻塞在 waitFor 中。
	fp.crash(errors.New("simulated crash"))
	select {
	case <-inRetryWait:
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for watchProcess to enter retry waitFor")
	}

	// 并发调用 Healthy() 与 Close()：Close 必须先取消 lifeCtx 立刻打断 waitFor，二者均应在毫秒级返回。
	start := time.Now()
	healthyDone := make(chan bool, 1)
	go func() {
		healthyDone <- n.Healthy()
	}()
	if err := n.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}
	<-healthyDone
	elapsed := time.Since(start)
	if elapsed > 500*time.Millisecond {
		t.Fatalf("Close/Healthy blocked during watchProcess retry: took %v (expected < 500ms)", elapsed)
	}
	if n.Healthy() {
		t.Fatal("expected Healthy()=false after Close")
	}
	// 确认不再出现后续重试拉起。
	time.Sleep(50 * time.Millisecond)
	if calls := waitCalls.Load(); calls != 2 {
		t.Fatalf("expected exactly 2 waitFor calls (initial + interrupted retry), got %d", calls)
	}
}

func TestSupported(t *testing.T) {
	n := New(gate.New(), Options{})
	for _, p := range []string{"anytls", "tuic", "hysteria2", "Hysteria", " hy2 "} {
		if !n.Supported(p) {
			t.Fatalf("%q 应支持", p)
		}
	}
	for _, p := range []string{"vless", "vmess", "trojan", "shadowsocks", ""} {
		if n.Supported(p) {
			t.Fatalf("%q 不该由 sing-box 承载", p)
		}
	}
}
