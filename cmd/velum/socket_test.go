package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"

	"github.com/uvian/velum/internal/config"
	"github.com/uvian/velum/internal/gate"
	"github.com/uvian/velum/internal/kernel"
	"github.com/uvian/velum/internal/metrics"
	"github.com/uvian/velum/internal/panel"
)

// fakeKernel 记录内核收到的用户变更，用来验证"WS 事件 → 内核"这条链路。
type fakeKernel struct {
	mu       sync.Mutex
	started  []panel.UserInfo
	reloaded []panel.UserInfo
	added    []panel.UserInfo
	deleted  []panel.UserInfo
	modified []panel.UserInfo
	closed   bool
}

func (f *fakeKernel) Name() string          { return "fake" }
func (f *fakeKernel) Supported(string) bool { return true }
func (f *fakeKernel) Reload(_ context.Context, _ *panel.NodeConfig, users []panel.UserInfo) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.reloaded = append([]panel.UserInfo(nil), users...)
	return nil
}
func (f *fakeKernel) Close() error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.closed = true
	return nil
}
func (f *fakeKernel) Start(_ context.Context, _ *panel.NodeConfig, users []panel.UserInfo) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.started = users
	return nil
}
func (f *fakeKernel) UpdateUsers(_ context.Context, added, deleted, modified []panel.UserInfo) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.added = append(f.added, added...)
	f.deleted = append(f.deleted, deleted...)
	f.modified = append(f.modified, modified...)
	return nil
}

func testRunner(t *testing.T, users []panel.UserInfo) (*runner, *gate.Gate, *fakeKernel) {
	t.Helper()
	cfg := &config.Conf{}
	cfg.Node.PullEvery = 60
	g := gate.New()
	t.Cleanup(g.Close)
	node := &panel.NodeConfig{Protocol: "vless", ServerPort: 443, Tag: "node-7"}
	g.SetNodeLimit(node.Tag, 0)
	g.LoadUsers(node.Tag, toGateUsers(users))

	r := newRunner(cfg, panel.New("http://127.0.0.1:1", 7, "tok", time.Second), g, metrics.New())
	k := &fakeKernel{started: users}
	r.kernel, r.node, r.users = k, node, users
	return r, g, k
}

func TestApplyDeltaAddThenRemove(t *testing.T) {
	old := panel.UserInfo{ID: 1, UUID: "uuid-1", DeviceLimit: 1}
	r, g, k := testRunner(t, []panel.UserInfo{old})

	nu := panel.UserInfo{ID: 2, UUID: "uuid-2", SpeedLimit: 100, DeviceLimit: 2}
	if err := r.applyDelta(context.Background(), "add", []panel.UserInfo{nu}); err != nil {
		t.Fatalf("add: %v", err)
	}
	if len(k.added) != 1 || k.added[0].UUID != "uuid-2" {
		t.Fatalf("内核没收到新增用户: %+v", k.added)
	}
	if len(r.users) != 2 {
		t.Fatalf("本地快照 %d 条，期望 2", len(r.users))
	}
	// 闸门必须立刻认识新用户，否则用户侧"刚加就断流"。
	if err := g.Admit(context.Background(), "node-7", "2.uuid-2", "1.2.3.4"); err != nil {
		t.Fatalf("新增用户被闸门拒: %v", err)
	}

	if err := r.applyDelta(context.Background(), "remove", []panel.UserInfo{{ID: 2}}); err != nil {
		t.Fatalf("remove: %v", err)
	}
	if len(k.deleted) != 1 || k.deleted[0].UUID != "uuid-2" {
		t.Fatalf("内核没收到删除（应补全 uuid）: %+v", k.deleted)
	}
	if err := g.Admit(context.Background(), "node-7", "2.uuid-2", "1.2.3.4"); err == nil {
		t.Fatal("已删除用户仍被放行")
	}
}

func TestApplyDeltaModifyUsesLocalUUID(t *testing.T) {
	old := panel.UserInfo{ID: 3, UUID: "uuid-3", SpeedLimit: 10, DeviceLimit: 1}
	r, _, k := testRunner(t, []panel.UserInfo{old})

	// 面板的 delta 可能不带 uuid；匹配到本地记录就该走"改"而不是"加/删"。
	upd := panel.UserInfo{ID: 3, SpeedLimit: 200, DeviceLimit: 5}
	if err := r.applyDelta(context.Background(), "update", []panel.UserInfo{upd}); err != nil {
		t.Fatalf("update: %v", err)
	}
	if len(k.modified) != 1 || k.modified[0].UUID != "uuid-3" || k.modified[0].SpeedLimit != 200 {
		t.Fatalf("期望按 uid 命中并补 uuid，实际 %+v", k.modified)
	}
	if len(r.users) != 1 || r.users[0].SpeedLimit != 200 {
		t.Fatalf("本地快照没更新: %+v", r.users)
	}
}

func TestApplyDeltaRemoveUnknownIsNoop(t *testing.T) {
	r, _, k := testRunner(t, nil)
	if err := r.applyDelta(context.Background(), "remove", []panel.UserInfo{{ID: 99}}); err != nil {
		t.Fatalf("remove unknown: %v", err)
	}
	if len(k.deleted) != 0 {
		t.Fatalf("不该给内核发删除: %+v", k.deleted)
	}
}

func TestOnEventSyncUsersApplies(t *testing.T) {
	r, g, k := testRunner(t, []panel.UserInfo{{ID: 1, UUID: "uuid-1"}})
	raw, _ := json.Marshal(map[string]any{
		"event": "sync.users",
		"data": map[string]any{
			"users": []map[string]any{
				{"id": 1, "uuid": "uuid-1"},
				{"id": 2, "uuid": "uuid-2", "device_limit": 1},
			},
		},
	})
	if err := r.onEvent(context.Background(), nil, raw); err != nil {
		t.Fatalf("onEvent: %v", err)
	}
	if len(k.added) != 1 || k.added[0].UUID != "uuid-2" {
		t.Fatalf("内核没收到新增: %+v", k.added)
	}
	if err := g.Admit(context.Background(), "node-7", "2.uuid-2", "9.9.9.9"); err != nil {
		t.Fatalf("新用户被拒: %v", err)
	}
}

func TestOnEventIgnoresUnknownAndDevices(t *testing.T) {
	r, _, _ := testRunner(t, nil)
	for _, ev := range []string{
		`{"event":"metrics.something","data":{}}`,
		`{"event":"sync.devices","data":{"users":{"1":["1.1.1.1"]}}}`,
	} {
		if err := r.onEvent(context.Background(), nil, []byte(ev)); err != nil {
			t.Fatalf("事件 %s 不该报错: %v", ev, err)
		}
	}
	if err := r.onEvent(context.Background(), nil, []byte(`{"event":"error","data":{"message":"invalid token"}}`)); err == nil {
		t.Fatal("面板 error 事件应该让连接重建")
	}
}

func TestSupervisorReconcileDropsStale(t *testing.T) {
	base, cancel := context.WithCancel(context.Background())
	defer cancel()
	sup := &supervisor{
		cfg:     &config.Conf{},
		gate:    gate.New(),
		metrics: metrics.New(),
		baseCtx: base,
		runners: map[int]*runner{},
		cancels: map[int]context.CancelFunc{},
		done:    map[int]chan struct{}{},
	}
	stopped := false
	// 只放一条"假" runner（不真起循环），验证不在新列表里的会被取消。
	sup.runners[1] = &runner{}
	sup.cancels[1] = func() { stopped = true }

	sup.reconcile(base, []int{2})
	if !stopped {
		t.Fatal("节点 1 不在新列表里，应该被停掉")
	}
	if _, ok := sup.runners[1]; ok {
		t.Fatal("节点 1 应从 runners 里移除")
	}
	if _, ok := sup.runners[2]; !ok {
		t.Fatal("节点 2 应被加入")
	}
	sup.stopAll()
	sup.wg.Wait()
}

func TestOnEventSyncDevicesWhenEnabled(t *testing.T) {
	r, g, _ := testRunner(t, []panel.UserInfo{{ID: 1, UUID: "uuid-1", DeviceLimit: 1}})
	r.cfg.Gate.SyncRemoteDevices = true
	raw := `{"event":"sync.devices","data":{"users":{"1":["20.0.0.1"]}}}`
	if err := r.onEvent(context.Background(), nil, []byte(raw)); err != nil {
		t.Fatalf("onEvent sync.devices: %v", err)
	}
	// 他节点已占用 1 台名额（20.0.0.1），本节点新 IP 应触发 ErrDeviceLimit。
	if err := g.Admit(context.Background(), "node-7", "1.uuid-1", "30.0.0.1"); err != gate.ErrDeviceLimit {
		t.Fatalf("expected ErrDeviceLimit from remote device sync, got %v", err)
	}
}

func TestApply304RefreshesLastPullOKAndInPlaceUpMbps(t *testing.T) {
	users := []panel.UserInfo{{ID: 1, UUID: "uuid-1", SpeedLimit: 100}}
	r, g, k := testRunner(t, users)
	r.metrics.LastPullOK.Store(0)

	// 1) HTTP 304（changed=false, users=nil）必须刷新 LastPullOK 且不重启内核。
	if err := r.apply(context.Background(), r.node, nil, false); err != nil {
		t.Fatalf("apply 304: %v", err)
	}
	if r.metrics.LastPullOK.Load() == 0 {
		t.Fatal("expected LastPullOK updated on HTTP 304 no-op pull")
	}
	if r.metrics.KernelRestarts.Load() != 0 {
		t.Fatalf("unexpected kernel restart on 304")
	}

	// 2) Xray 节点修改 UpMbps 必须原地更新 Gate 限速，不重启内核。
	next := *r.node
	next.UpMbps = 25
	if err := r.apply(context.Background(), &next, users, true); err != nil {
		t.Fatalf("apply up_mbps: %v", err)
	}
	if r.metrics.KernelRestarts.Load() != 0 {
		t.Fatalf("Xray UpMbps change must not restart kernel")
	}
	if got := g.Rate("node-7", "1.uuid-1"); got != 25*1000*1000/8 {
		t.Fatalf("expected gate rate clamped to 25Mbps, got %d", got)
	}

	// 3) AuditBlockRules 变化必须触发 Reload，并且携带最新用户列表。
	r.auditBlockRules = []string{"domain:blocked.example"}
	newUsers := append(users, panel.UserInfo{ID: 2, UUID: "uuid-2"})
	if err := r.apply(context.Background(), &next, newUsers, true); err != nil {
		t.Fatalf("apply block rules: %v", err)
	}
	if r.metrics.KernelRestarts.Load() != 1 {
		t.Fatalf("expected kernel reload when AuditBlockRules change")
	}
	if len(k.reloaded) != 2 {
		t.Fatalf("expected Reload to receive latest 2 users, got %d", len(k.reloaded))
	}
}

func TestSignalWSNeverDropsFalse(t *testing.T) {
	r, _, _ := testRunner(t, nil)
	r.signalWS(true)
	r.signalWS(false)
	select {
	case v := <-r.wsUp:
		if v != false {
			t.Fatalf("expected latest state false, got %v", v)
		}
	default:
		t.Fatal("expected state in wsUp channel")
	}
}

func TestFingerIncludesCriticalFields(t *testing.T) {
	base := &panel.NodeConfig{Protocol: "shadowsocks", Tag: "n1", ServerPort: 443, ListenIP: "0.0.0.0", Cipher: "2022-blake3-aes-128-gcm", ServerKey: "k1"}
	same := *base
	same.UpMbps = 500
	if finger(base) != finger(&same) {
		t.Fatal("Xray UpMbps change should not change finger")
	}
	diffCipher := *base
	diffCipher.Cipher = "2022-blake3-aes-256-gcm"
	if finger(base) == finger(&diffCipher) {
		t.Fatal("Cipher change must change finger")
	}
	diffCert := *base
	diffCert.CertConfig = &panel.CertConfig{CertFile: "/a.pem", KeyFile: "/a.key"}
	if finger(base) == finger(&diffCert) {
		t.Fatal("CertConfig change must change finger")
	}
	hy1 := &panel.NodeConfig{Protocol: "hysteria2", Tag: "h1", ServerPort: 443, UpMbps: 100}
	hy2 := *hy1
	hy2.UpMbps = 200
	if finger(hy1) == finger(&hy2) {
		t.Fatal("hysteria2 UpMbps change must change finger")
	}
	hyObfs := *hy1
	hyObfs.Obfs = "salamander"
	hyObfs.ObfsPassword = "pw"
	if finger(hy1) == finger(&hyObfs) {
		t.Fatal("hysteria2 Obfs change must change finger")
	}
	tuic1 := &panel.NodeConfig{Protocol: "tuic", Tag: "t1", ServerPort: 443, Congestion: "bbr"}
	tuic2 := *tuic1
	tuic2.ZeroRTT = true
	if finger(tuic1) == finger(&tuic2) {
		t.Fatal("tuic ZeroRTT change must change finger")
	}
}

type unhealthyFakeKernel struct {
	fakeKernel
	healthy bool
	proto   string
}

func (u *unhealthyFakeKernel) Supported(p string) bool { return u.proto == "" || u.proto == p }
func (u *unhealthyFakeKernel) Healthy() bool           { return u.healthy }

func TestReportPropagatesHealthCheckerStatus(t *testing.T) {
	var gotPayload map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewDecoder(r.Body).Decode(&gotPayload)
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()

	cfg := &config.Conf{}
	cfg.Node.PullEvery = 60
	g := gate.New()
	defer g.Close()
	r := newRunner(cfg, panel.New(srv.URL, 7, "tok", time.Second), g, metrics.New())
	uk := &unhealthyFakeKernel{healthy: false}
	r.kernel = uk
	r.node = &panel.NodeConfig{Protocol: "tuic", ServerPort: 443, Tag: "node-7"}

	if err := r.report(context.Background()); err != nil {
		t.Fatalf("report: %v", err)
	}
	metricsObj, _ := gotPayload["metrics"].(map[string]any)
	if metricsObj["kernel_status"] != false {
		t.Fatalf("expected metrics.kernel_status=false when Healthy()=false, got %#v", metricsObj["kernel_status"])
	}
	if statusObj, ok := gotPayload["status"].(map[string]any); ok {
		if statusObj["kernel_status"] != false {
			t.Fatalf("expected status.kernel_status=false when Healthy()=false, got %#v", statusObj["kernel_status"])
		}
	}
}

func TestApplySwitchesKernelWhenProtocolChanges(t *testing.T) {
	cfg := &config.Conf{}
	cfg.Node.PullEvery = 60
	g := gate.New()
	defer g.Close()
	r := newRunner(cfg, panel.New("http://127.0.0.1:1", 7, "tok", time.Second), g, metrics.New())
	oldK := &unhealthyFakeKernel{healthy: true, proto: "vless"}
	newK := &unhealthyFakeKernel{healthy: true, proto: "tuic"}
	r.registry = kernel.NewRegistry(oldK, newK)
	r.kernel = oldK
	r.node = &panel.NodeConfig{Protocol: "vless", ServerPort: 443, Tag: "node-7"}
	users := []panel.UserInfo{{ID: 1, UUID: "u1"}}
	r.users = users

	nextNode := &panel.NodeConfig{Protocol: "tuic", ServerPort: 443, Tag: "node-7"}
	if err := r.apply(context.Background(), nextNode, users, true); err != nil {
		t.Fatalf("apply kernel switch: %v", err)
	}
	if !oldK.closed {
		t.Fatal("expected old kernel to be closed on protocol switch")
	}
	if r.kernel != newK || len(newK.started) != 1 {
		t.Fatalf("expected switch to new kernel with 1 user, got kernel=%v started=%d", r.kernel, len(newK.started))
	}
}
