package xray

import (
	"context"
	"errors"
	"net"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"testing"

	"github.com/uvian/velum/internal/gate"
	"github.com/uvian/velum/internal/panel"
	"github.com/xtls/xray-core/core"
)

func addUserStats(t *testing.T, n *Node, u panel.UserInfo, up, down int64) {
	t.Helper()
	sm := n.Stats()
	if sm == nil {
		t.Fatal("stats manager unavailable")
	}
	email := Email(u)
	cUp, err := sm.GetOrRegisterCounter("user>>>" + email + ">>>traffic>>>uplink")
	if err != nil {
		t.Fatalf("register uplink: %v", err)
	}
	cDown, err := sm.GetOrRegisterCounter("user>>>" + email + ">>>traffic>>>downlink")
	if err != nil {
		t.Fatalf("register downlink: %v", err)
	}
	cUp.Add(up)
	cDown.Add(down)
}

func TestReloadSamePortAndTrafficPreserved(t *testing.T) {
	port := freeTCPPort(t)
	u1 := panel.UserInfo{ID: 1, UUID: "11111111-1111-1111-1111-111111111111"}
	nodeCfg := &panel.NodeConfig{
		Tag:        "node-reload-same-port",
		Protocol:   "vless",
		ServerPort: port,
		Network:    "tcp",
		TLS:        panel.SecurityNone,
	}

	g := gate.New()
	defer g.Close()
	n := NewNode(g)
	ctx := context.Background()
	if err := n.Start(ctx, nodeCfg, []panel.UserInfo{u1}); err != nil {
		t.Fatalf("Start: %v", err)
	}
	defer n.Close()
	if !n.Healthy() {
		t.Fatal("expected Healthy()=true after Start")
	}

	// 先采样一拍基线，再写入尚未采样的增量流量
	addUserStats(t, n, u1, 1000, 2000)
	first := n.SampleTraffic()
	if first[1] != [2]int64{1000, 2000} {
		t.Fatalf("first sample want [1000 2000], got %v", first[1])
	}

	// 在 Reload 之前产生尚未采样的增量流量
	addUserStats(t, n, u1, 300, 400)

	// 同端口重载（例如新增主动封禁规则）
	nextCfg := *nodeCfg
	nextCfg.AuditBlockRules = []string{"domain:blocked.example"}
	if err := n.Reload(ctx, &nextCfg, []panel.UserInfo{u1}); err != nil {
		t.Fatalf("Reload same port: %v", err)
	}

	// 验证端口仍在真实监听
	conn, err := net.Dial("tcp", net.JoinHostPort("127.0.0.1", strconv.Itoa(port)))
	if err != nil {
		t.Fatalf("dial after reload: %v", err)
	}
	_ = conn.Close()

	// 新实例再写入增量，SampleTraffic 必须包含重载前残留 [300, 400] + 重载后 [50, 60]
	addUserStats(t, n, u1, 50, 60)
	got := n.SampleTraffic()
	if got[1] != [2]int64{350, 460} {
		t.Fatalf("traffic across reload want [350 460], got %v", got[1])
	}

	// 再次采样无新增流量应返回 nil
	if got2 := n.SampleTraffic(); len(got2) != 0 {
		t.Fatalf("expected empty second sample, got %v", got2)
	}
}

func TestReloadSamePortShadowsocksTCPUDP(t *testing.T) {
	port := freeTCPPort(t)
	u1 := panel.UserInfo{ID: 7, UUID: "77777777-7777-7777-7777-777777777777"}
	nodeCfg := &panel.NodeConfig{
		Tag:        "node-ss-reload",
		Protocol:   "shadowsocks",
		ServerPort: port,
		Cipher:     "aes-256-gcm",
		TLS:        panel.SecurityNone,
	}

	g := gate.New()
	defer g.Close()
	n := NewNode(g)
	ctx := context.Background()
	if err := n.Start(ctx, nodeCfg, []panel.UserInfo{u1}); err != nil {
		t.Fatalf("Start SS: %v", err)
	}
	defer n.Close()

	addUserStats(t, n, u1, 512, 1024)
	nextCfg := *nodeCfg
	nextCfg.AuditBlockRules = []string{"domain:ads.example"}
	if err := n.Reload(ctx, &nextCfg, []panel.UserInfo{u1}); err != nil {
		t.Fatalf("Reload SS same port: %v", err)
	}
	conn, err := net.Dial("tcp", net.JoinHostPort("127.0.0.1", strconv.Itoa(port)))
	if err != nil {
		t.Fatalf("dial SS after reload: %v", err)
	}
	_ = conn.Close()

	got := n.SampleTraffic()
	if got[7] != [2]int64{512, 1024} {
		t.Fatalf("SS residual traffic want [512 1024], got %v", got[7])
	}
}

func TestReloadInvalidConfigKeepsOldInstanceRunning(t *testing.T) {
	port := freeTCPPort(t)
	u1 := panel.UserInfo{ID: 1, UUID: "11111111-1111-1111-1111-111111111111"}
	nodeCfg := &panel.NodeConfig{
		Tag:        "node-reload-invalid",
		Protocol:   "vless",
		ServerPort: port,
		Network:    "tcp",
		TLS:        panel.SecurityNone,
	}

	g := gate.New()
	defer g.Close()
	n := NewNode(g)
	ctx := context.Background()
	if err := n.Start(ctx, nodeCfg, []panel.UserInfo{u1}); err != nil {
		t.Fatalf("Start: %v", err)
	}
	defer n.Close()

	addUserStats(t, n, u1, 200, 300)

	// 传入非法配置（TLS 启用但缺证书），Reload 必须失败且旧实例继续服务、流量不丢失
	badCfg := *nodeCfg
	badCfg.TLS = panel.SecurityTLS
	if err := n.Reload(ctx, &badCfg, []panel.UserInfo{u1}); err == nil {
		t.Fatal("expected error on invalid TLS config")
	}
	if !n.Healthy() {
		t.Fatal("old instance must remain healthy after failed reload")
	}
	conn, err := net.Dial("tcp", net.JoinHostPort("127.0.0.1", strconv.Itoa(port)))
	if err != nil {
		t.Fatalf("old listener must stay reachable: %v", err)
	}
	_ = conn.Close()

	got := n.SampleTraffic()
	if got[1] != [2]int64{200, 300} {
		t.Fatalf("traffic after rejected reload want [200 300], got %v", got[1])
	}
}

func TestReloadAddrInUseFallbackAndRollback(t *testing.T) {
	t.Run("close-old-then-start-new", func(t *testing.T) {
		port := freeTCPPort(t)
		u1 := panel.UserInfo{ID: 1, UUID: "11111111-1111-1111-1111-111111111111"}
		nodeCfg := &panel.NodeConfig{
			Tag:        "node-reload-fallback",
			Protocol:   "vless",
			ServerPort: port,
			Network:    "tcp",
			TLS:        panel.SecurityNone,
		}

		g := gate.New()
		defer g.Close()
		n := NewNode(g)
		ctx := context.Background()
		if err := n.Start(ctx, nodeCfg, []panel.UserInfo{u1}); err != nil {
			t.Fatalf("Start: %v", err)
		}
		defer n.Close()

		addUserStats(t, n, u1, 700, 800)

		// 模拟无 SO_REUSEPORT 平台：首次并存 Start 返回 EADDRINUSE，关闭旧实例后的第二次 Start 真正启动
		var attempts atomic.Int32
		n.startHook = func(inst *core.Instance) error {
			if attempts.Add(1) == 1 {
				return syscall.EADDRINUSE
			}
			return inst.Start()
		}

		nextCfg := *nodeCfg
		nextCfg.AuditBlockRules = []string{"domain:fallback.example"}
		if err := n.Reload(ctx, &nextCfg, []panel.UserInfo{u1}); err != nil {
			t.Fatalf("Reload with EADDRINUSE fallback failed: %v", err)
		}
		if attempts.Load() != 2 {
			t.Fatalf("expected 2 start attempts (initial EADDRINUSE + fallback), got %d", attempts.Load())
		}
		if !n.Healthy() {
			t.Fatal("expected Healthy()=true after fallback reload")
		}
		conn, err := net.Dial("tcp", net.JoinHostPort("127.0.0.1", strconv.Itoa(port)))
		if err != nil {
			t.Fatalf("dial after fallback reload: %v", err)
		}
		_ = conn.Close()

		got := n.SampleTraffic()
		if got[1] != [2]int64{700, 800} {
			t.Fatalf("traffic lost during EADDRINUSE fallback: want [700 800], got %v", got[1])
		}
	})

	t.Run("rollback-to-previous-on-retry-failure", func(t *testing.T) {
		port := freeTCPPort(t)
		u1 := panel.UserInfo{ID: 1, UUID: "11111111-1111-1111-1111-111111111111"}
		nodeCfg := &panel.NodeConfig{
			Tag:        "node-reload-rollback",
			Protocol:   "vless",
			ServerPort: port,
			Network:    "tcp",
			TLS:        panel.SecurityNone,
		}

		g := gate.New()
		defer g.Close()
		n := NewNode(g)
		ctx := context.Background()
		if err := n.Start(ctx, nodeCfg, []panel.UserInfo{u1}); err != nil {
			t.Fatalf("Start: %v", err)
		}
		defer n.Close()

		addUserStats(t, n, u1, 123, 456)

		// 第 1 次并存 Start 报 EADDRINUSE；关闭旧实例后第 2 次新配置 Start 报不可恢复错误；第 3 次回滚旧配置成功
		var attempts atomic.Int32
		n.startHook = func(inst *core.Instance) error {
			switch attempts.Add(1) {
			case 1:
				return syscall.EADDRINUSE
			case 2:
				return errors.New("simulated fatal runtime start error")
			default:
				return inst.Start()
			}
		}

		nextCfg := *nodeCfg
		nextCfg.AuditBlockRules = []string{"domain:bad.example"}
		err := n.Reload(ctx, &nextCfg, []panel.UserInfo{u1})
		if err == nil || !strings.Contains(err.Error(), "rolled back") {
			t.Fatalf("expected rollback error, got %v", err)
		}
		if !n.Healthy() {
			t.Fatal("expected Healthy()=true after rollback")
		}
		conn, err := net.Dial("tcp", net.JoinHostPort("127.0.0.1", strconv.Itoa(port)))
		if err != nil {
			t.Fatalf("dial after rollback: %v", err)
		}
		_ = conn.Close()

		got := n.SampleTraffic()
		if got[1] != [2]int64{123, 456} {
			t.Fatalf("traffic lost during rollback: want [123 456], got %v", got[1])
		}
	})

	t.Run("cancel-during-retry-exits-immediately-and-rolls-back", func(t *testing.T) {
		port := freeTCPPort(t)
		u1 := panel.UserInfo{ID: 1, UUID: "11111111-1111-1111-1111-111111111111"}
		nodeCfg := &panel.NodeConfig{
			Tag:        "node-reload-cancel",
			Protocol:   "vless",
			ServerPort: port,
			Network:    "tcp",
			TLS:        panel.SecurityNone,
		}

		g := gate.New()
		defer g.Close()
		n := NewNode(g)
		if err := n.Start(context.Background(), nodeCfg, []panel.UserInfo{u1}); err != nil {
			t.Fatalf("Start: %v", err)
		}
		defer n.Close()

		reloadCtx, cancel := context.WithCancel(context.Background())
		defer cancel()

		// 第 1 次并存 Start 返回 EADDRINUSE；关闭旧实例后第 2 次（attempt=0）取消 ctx 并返回 EADDRINUSE；
		// attempt=1 进入退避 select 时必须立刻 break retryLoop，不再尝试新配置，而是直接进入第 3 次旧配置回滚。
		var attempts atomic.Int32
		n.startHook = func(inst *core.Instance) error {
			switch attempts.Add(1) {
			case 1:
				return syscall.EADDRINUSE
			case 2:
				cancel()
				return syscall.EADDRINUSE
			case 3:
				return inst.Start()
			default:
				return syscall.EADDRINUSE
			}
		}

		nextCfg := *nodeCfg
		nextCfg.AuditBlockRules = []string{"domain:cancel.example"}
		err := n.Reload(reloadCtx, &nextCfg, []panel.UserInfo{u1})
		if err == nil || !errors.Is(err, context.Canceled) || !strings.Contains(err.Error(), "rolled back") {
			t.Fatalf("expected wrapped context.Canceled rollback error, got %v", err)
		}
		if got := attempts.Load(); got != 3 {
			t.Fatalf("expected exactly 3 start attempts (initial + attempt0 + rollback), got %d", got)
		}
		if !n.Healthy() {
			t.Fatal("expected Healthy()=true after rollback on canceled reload")
		}
		conn, err := net.Dial("tcp", net.JoinHostPort("127.0.0.1", strconv.Itoa(port)))
		if err != nil {
			t.Fatalf("dial after rollback: %v", err)
		}
		_ = conn.Close()
	})
}

func TestTrafficPreservedOnUserDeleteAndUUIDRotate(t *testing.T) {
	port := freeTCPPort(t)
	u1 := panel.UserInfo{ID: 1, UUID: "11111111-1111-1111-1111-111111111111"}
	u2 := panel.UserInfo{ID: 2, UUID: "22222222-2222-2222-2222-222222222222"}
	nodeCfg := &panel.NodeConfig{
		Tag:        "node-traffic-del-rot",
		Protocol:   "vless",
		ServerPort: port,
		Network:    "tcp",
		TLS:        panel.SecurityNone,
	}

	g := gate.New()
	defer g.Close()
	n := NewNode(g)
	ctx := context.Background()
	if err := n.Start(ctx, nodeCfg, []panel.UserInfo{u1, u2}); err != nil {
		t.Fatalf("Start: %v", err)
	}
	defer n.Close()

	// u1 与 u2 产生未采样流量
	addUserStats(t, n, u1, 111, 222)
	addUserStats(t, n, u2, 333, 444)

	// 删除 u1，同时轮换 u2 的 UUID
	u2New := panel.UserInfo{ID: 2, UUID: "33333333-3333-3333-3333-333333333333"}
	if err := n.UpdateUsers(ctx, []panel.UserInfo{u2New}, []panel.UserInfo{u1, u2}, nil); err != nil {
		t.Fatalf("UpdateUsers: %v", err)
	}

	// 新 UUID 下 u2 又产生了新流量
	addUserStats(t, n, u2New, 10, 20)

	got := n.SampleTraffic()
	if got[1] != [2]int64{111, 222} {
		t.Fatalf("deleted user u1 traffic lost: want [111 222], got %v", got[1])
	}
	if got[2] != [2]int64{343, 464} {
		t.Fatalf("rotated user u2 traffic want [343 464], got %v", got[2])
	}

	// 若 u1 以相同 UUID 被重新加回同一 Xray 实例，绝不可重复计费旧累计值
	if err := n.UpdateUsers(ctx, []panel.UserInfo{u1}, nil, nil); err != nil {
		t.Fatalf("re-add u1: %v", err)
	}
	addUserStats(t, n, u1, 5, 6)
	got2 := n.SampleTraffic()
	if got2[1] != [2]int64{5, 6} {
		t.Fatalf("re-added user u1 double-counted: want [5 6], got %v", got2[1])
	}
}

func TestReloadAndSampleTrafficConcurrentRace(t *testing.T) {
	port := freeTCPPort(t)
	u1 := panel.UserInfo{ID: 1, UUID: "11111111-1111-1111-1111-111111111111"}
	nodeCfg := &panel.NodeConfig{
		Tag:        "node-reload-race",
		Protocol:   "vless",
		ServerPort: port,
		Network:    "tcp",
		TLS:        panel.SecurityNone,
	}

	g := gate.New()
	defer g.Close()
	n := NewNode(g)
	ctx := context.Background()
	if err := n.Start(ctx, nodeCfg, []panel.UserInfo{u1}); err != nil {
		t.Fatalf("Start: %v", err)
	}
	defer n.Close()

	var (
		totalUp   atomic.Int64
		totalDown atomic.Int64
		done      = make(chan struct{})
		wg        sync.WaitGroup
	)
	wg.Add(1)
	go func() {
		defer wg.Done()
		for {
			select {
			case <-done:
				return
			default:
				if s := n.SampleTraffic(); len(s) > 0 {
					totalUp.Add(s[1][0])
					totalDown.Add(s[1][1])
				}
			}
		}
	}()

	const rounds = 6
	for i := 0; i < rounds; i++ {
		addUserStats(t, n, u1, 100, 200)
		nextCfg := *nodeCfg
		nextCfg.AuditBlockRules = []string{"domain:r" + strconv.Itoa(i) + ".example"}
		if err := n.Reload(ctx, &nextCfg, []panel.UserInfo{u1}); err != nil {
			t.Fatalf("Reload round %d: %v", i, err)
		}
	}
	close(done)
	wg.Wait()

	// 排空最后一拍
	if s := n.SampleTraffic(); len(s) > 0 {
		totalUp.Add(s[1][0])
		totalDown.Add(s[1][1])
	}
	if totalUp.Load() != rounds*100 || totalDown.Load() != rounds*200 {
		t.Fatalf("concurrent reload+sample lost or doubled bytes: got [%d %d], want [%d %d]",
			totalUp.Load(), totalDown.Load(), rounds*100, rounds*200)
	}
}
