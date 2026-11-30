package gate

import (
	"context"
	"sync"
	"testing"
	"time"
)

// mkUser 造一个面板语义的用户：email 就是内核里的 "uid.uuid"。
func mkUser(uid int, deviceLimit, speedLimit int) User {
	return User{
		UID:         uid,
		Email:       emailOf(uid),
		SpeedLimit:  speedLimit,
		DeviceLimit: deviceLimit,
	}
}

func emailOf(uid int) string {
	return itoa(uid) + "." + []string{
		"00000000-0000-0000-0000-000000000001",
		"00000000-0000-0000-0000-000000000002",
		"00000000-0000-0000-0000-000000000003",
		"00000000-0000-0000-0000-000000000004",
	}[uid-1]
}

type fakeClock struct {
	mu  sync.Mutex
	now time.Time
}

func newClock() *fakeClock {
	return &fakeClock{now: time.Date(2026, 11, 28, 12, 0, 0, 0, time.UTC)}
}

func (c *fakeClock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.now
}

func (c *fakeClock) Advance(d time.Duration) {
	c.mu.Lock()
	c.now = c.now.Add(d)
	c.mu.Unlock()
}

// 第三台设备必须被拒，已登记 IP 重连不受影响。
func TestDeviceLimit(t *testing.T) {
	g := New()
	defer g.Close()
	g.LoadUsers("node-1", []User{mkUser(1, 2, 0)})
	ctx := context.Background()
	email := emailOf(1)

	for _, ip := range []string{"10.0.0.1", "10.0.0.2"} {
		if err := g.Admit(ctx, "node-1", email, ip); err != nil {
			t.Fatalf("%s should pass: %v", ip, err)
		}
	}
	if err := g.Admit(ctx, "node-1", email, "10.0.0.3"); err != ErrDeviceLimit {
		t.Fatalf("third device want ErrDeviceLimit, got %v", err)
	}
	if err := g.Admit(ctx, "node-1", email, "10.0.0.1"); err != nil {
		t.Fatalf("known device should pass: %v", err)
	}
}

// 面板删人后，内核不应等下一轮拉取才拒绝。
func TestUnknownUserRejected(t *testing.T) {
	g := New()
	defer g.Close()
	g.LoadUsers("node-1", []User{mkUser(1, 0, 0)})
	if err := g.Admit(context.Background(), "node-1", "1.nope", "10.0.0.1"); err != ErrUnknownUser {
		t.Fatalf("want ErrUnknownUser, got %v", err)
	}
}

// 节点级与用户级限速取非零最小值，Mbps → 字节/秒。
func TestRateTakesSmallerLimit(t *testing.T) {
	const mbps = 1000 * 1000 / 8
	g := New()
	defer g.Close()
	g.SetNodeLimit("node-1", 100)
	g.LoadUsers("node-1", []User{mkUser(1, 0, 20)})
	if got, want := g.Rate("node-1", emailOf(1)), int64(20*mbps); got != want {
		t.Fatalf("want %d got %d", want, got)
	}
	g.SetNodeLimit("node-1", 5)
	if got, want := g.Rate("node-1", emailOf(1)), int64(5*mbps); got != want {
		t.Fatalf("node limit smaller: want %d got %d", want, got)
	}
}

// 动态限速到期必须失效，否则"限速 1 小时"会变成永久。
func TestDynamicLimitExpires(t *testing.T) {
	clk := newClock()
	g := NewWithOptions(Options{Now: clk.Now})
	defer g.Close()
	g.LoadUsers("node-1", []User{mkUser(1, 0, 0)})
	g.SetDynamicLimit("node-1", emailOf(1), 1, clk.Now().Add(-time.Second))
	if got := g.Rate("node-1", emailOf(1)); got != 0 {
		t.Fatalf("expired dynamic limit still active: %d", got)
	}
}

// 面板改 device_limit 必须即时生效。
func TestUpdateUserLimit(t *testing.T) {
	g := New()
	defer g.Close()
	g.LoadUsers("node-1", []User{mkUser(1, 1, 0)})
	ctx := context.Background()
	if err := g.Admit(ctx, "node-1", emailOf(1), "10.0.0.1"); err != nil {
		t.Fatalf("first: %v", err)
	}
	if err := g.Admit(ctx, "node-1", emailOf(1), "10.0.0.2"); err != ErrDeviceLimit {
		t.Fatalf("want limit: %v", err)
	}
	g.UpdateUser("node-1", nil, nil, []User{mkUser(1, 5, 0)})
	if err := g.Admit(ctx, "node-1", emailOf(1), "10.0.0.2"); err != nil {
		t.Fatalf("after raising limit: %v", err)
	}
}

// 在线设备快照用于 alive 上报。
func TestOnlineSnapshot(t *testing.T) {
	g := New()
	defer g.Close()
	g.LoadUsers("node-1", []User{mkUser(1, 0, 0)})
	if err := g.Admit(context.Background(), "node-1", emailOf(1), "10.0.0.1"); err != nil {
		t.Fatalf("admit: %v", err)
	}
	online := g.Online("node-1")
	if len(online) != 1 || online[0].UID != 1 || online[0].IP != "10.0.0.1" {
		t.Fatalf("unexpected snapshot: %+v", online)
	}
}

// IPv6 临时隐私地址（同 /64）必须聚合为 1 台设备；::ffff: 映射与端口号自动剥离。
func TestIPv6PrefixAggregationAndNormalization(t *testing.T) {
	cases := []struct {
		in   string
		want string
	}{
		{"1.2.3.4:54321", "1.2.3.4"},
		{"::ffff:1.2.3.4", "1.2.3.4"},
		{"[::ffff:1.2.3.4]:443", "1.2.3.4"},
		{"240e:1234:5678:9abc::1", "240e:1234:5678:9abc::/64"},
		{"[240e:1234:5678:9abc:dead:beef:cafe:1234]:8443", "240e:1234:5678:9abc::/64"},
	}
	for _, tc := range cases {
		if got := NormalizeIP(tc.in, 64); got != tc.want {
			t.Fatalf("NormalizeIP(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}

	g := New()
	defer g.Close()
	g.LoadUsers("node-1", []User{mkUser(1, 1, 0)})
	ctx := context.Background()
	email := emailOf(1)

	// 同一设备在同 /64 下轮换 3 个临时 IPv6 地址，必须全部放行且在线数仍为 1。
	for _, ip := range []string{
		"240e:abcd:1111:2222::1001",
		"240e:abcd:1111:2222::2002",
		"240e:abcd:1111:2222:aaaa:bbbb:cccc:dddd",
	} {
		if err := g.Admit(ctx, "node-1", email, ip); err != nil {
			t.Fatalf("same /64 privacy IP %s rejected: %v", ip, err)
		}
	}
	if online := g.Online("node-1"); len(online) != 1 {
		t.Fatalf("want 1 aggregated /64 device, got %d: %+v", len(online), online)
	}
	// 不同 /64 前缀代表另一台设备，必须被拒。
	if err := g.Admit(ctx, "node-1", email, "240e:abcd:1111:3333::1"); err != ErrDeviceLimit {
		t.Fatalf("different /64 should be rejected, got %v", err)
	}
}

// 活跃连接感知：只要连接未关闭，超过 IdleGrace 仍保持在线；关闭后过 IdleGrace 立刻过期。
func TestActiveConnTrackingAndShortGrace(t *testing.T) {
	clk := newClock()
	g := NewWithOptions(Options{
		IdleGrace: 30 * time.Second,
		IdleEvict: 15 * time.Second,
		Now:       clk.Now,
	})
	defer g.Close()
	g.LoadUsers("node-1", []User{mkUser(1, 1, 0)})
	ctx := context.Background()
	email := emailOf(1)

	if err := g.Admit(ctx, "node-1", email, "10.0.0.1"); err != nil {
		t.Fatalf("admit: %v", err)
	}
	g.TrackConn("node-1", email, "10.0.0.1")

	// 推进 45s（超过 30s IdleGrace），但连接仍活跃，不能被清理，也不能被新 IP 挤掉。
	clk.Advance(45 * time.Second)
	if online := g.Online("node-1"); len(online) != 1 {
		t.Fatalf("active IP should stay online, got %+v", online)
	}
	if err := g.Admit(ctx, "node-1", email, "10.0.0.2"); err != ErrDeviceLimit {
		t.Fatalf("active IP must not be evicted, got %v", err)
	}

	// 连接关闭后等待 31s（超过 IdleGrace），设备必须干净释放。
	g.Release("node-1", email, "10.0.0.1")
	clk.Advance(31 * time.Second)
	if online := g.Online("node-1"); len(online) != 0 {
		t.Fatalf("released IP past grace should expire, got %+v", online)
	}
}

// 手机切网（5G/Wi-Fi）场景：旧 IP 连接已关闭且空闲 >= IdleEvict，新 IP 进来时自动 LRU 驱逐旧 IP。
func TestIdleLRUEvictionOnNetworkSwitch(t *testing.T) {
	clk := newClock()
	g := NewWithOptions(Options{
		IdleGrace: 30 * time.Second,
		IdleEvict: 15 * time.Second,
		Now:       clk.Now,
	})
	defer g.Close()
	g.LoadUsers("node-1", []User{mkUser(1, 1, 0)})
	ctx := context.Background()
	email := emailOf(1)

	if err := g.Admit(ctx, "node-1", email, "10.0.0.1"); err != nil {
		t.Fatalf("admit ip1: %v", err)
	}
	g.TrackConn("node-1", email, "10.0.0.1")
	g.Release("node-1", email, "10.0.0.1")

	// 只过了 5s（< 15s IdleEvict），此时新 IP 仍应被拒（防止短时间高频轮流蹭号）。
	clk.Advance(5 * time.Second)
	if err := g.Admit(ctx, "node-1", email, "10.0.0.2"); err != ErrDeviceLimit {
		t.Fatalf("before IdleEvict want ErrDeviceLimit, got %v", err)
	}

	// 再过 11s（总空闲 16s >= 15s，但仍在 30s IdleGrace 内），新 IP 应驱逐旧 IP 并放行。
	clk.Advance(11 * time.Second)
	if err := g.Admit(ctx, "node-1", email, "10.0.0.2"); err != nil {
		t.Fatalf("expected LRU eviction of idle IP, got %v", err)
	}
	online := g.Online("node-1")
	if len(online) != 1 || online[0].IP != "10.0.0.2" {
		t.Fatalf("want only 10.0.0.2 after eviction, got %+v", online)
	}
}

// 跨节点设备融合：他节点已占用名额应计入上限；本节点刚驱逐的 IP 不能被延迟回声复活。
func TestSyncRemoteDevicesAndNoEcho(t *testing.T) {
	clk := newClock()
	g := NewWithOptions(Options{
		IdleGrace: 30 * time.Second,
		IdleEvict: 15 * time.Second,
		RemoteTTL: 90 * time.Second,
		Now:       clk.Now,
	})
	defer g.Close()
	g.LoadUsers("node-1", []User{mkUser(1, 2, 0)})
	ctx := context.Background()
	email := emailOf(1)

	// 他节点在线 1 台（20.0.0.1），本节点在线 1 台（10.0.0.1）-> 合计已满 2 台。
	g.SyncRemoteDevices("node-1", map[int][]string{1: {"20.0.0.1"}})
	if err := g.Admit(ctx, "node-1", email, "10.0.0.1"); err != nil {
		t.Fatalf("local ip1: %v", err)
	}
	g.TrackConn("node-1", email, "10.0.0.1")

	// 第 3 台（30.0.0.1）必须被拒。
	if err := g.Admit(ctx, "node-1", email, "30.0.0.1"); err != ErrDeviceLimit {
		t.Fatalf("third global device want ErrDeviceLimit, got %v", err)
	}
	// 但来自他节点的同一台设备（20.0.0.1）切到本节点必须放行（去重）。
	if err := g.Admit(ctx, "node-1", email, "20.0.0.1"); err != nil {
		t.Fatalf("same device roaming from other node should pass: %v", err)
	}

	// 释放并过期 10.0.0.1，随后立即收到含 10.0.0.1 的延迟 sync.devices，不能复活。
	g.Release("node-1", email, "10.0.0.1")
	clk.Advance(31 * time.Second)
	_ = g.Online("node-1") // 触发 prune 记录 cleared
	g.SyncRemoteDevices("node-1", map[int][]string{1: {"10.0.0.1"}})
	// 现在 10.0.0.1 与 20.0.0.1 均已不在活跃列表（20.0.0.1 也过期），新 IP 30.0.0.1 应顺利接入。
	if err := g.Admit(ctx, "node-1", email, "30.0.0.1"); err != nil {
		t.Fatalf("stale echo resurrected cleared IP: %v", err)
	}
}

// 面板改限速时必须触发 OnRateChange 回调以原地更新活跃连接令牌桶。
func TestRateChangeCallback(t *testing.T) {
	const mbps = 1000 * 1000 / 8
	g := New()
	defer g.Close()
	var gotRate int64 = -1
	g.OnRateChange(func(tag, email string, bps int64) {
		gotRate = bps
	})
	g.LoadUsers("node-1", []User{mkUser(1, 0, 10)})
	g.UpdateUser("node-1", nil, nil, []User{mkUser(1, 0, 50)})
	if gotRate != 50*mbps {
		t.Fatalf("want callback rate %d, got %d", 50*mbps, gotRate)
	}
	g.SetNodeLimit("node-1", 20)
	if gotRate != 20*mbps {
		t.Fatalf("want node-clamped callback rate %d, got %d", 20*mbps, gotRate)
	}
}

func TestRemoveNode(t *testing.T) {
	g := New()
	defer g.Close()
	var resetCalled bool
	g.OnRateChange(func(tag, email string, bps int64) {
		if tag == "node-rm" && email == emailOf(1) && bps == 0 {
			resetCalled = true
		}
	})
	g.SetNodeLimit("node-rm", 50)
	g.LoadUsers("node-rm", []User{mkUser(1, 2, 10)})
	if err := g.Admit(context.Background(), "node-rm", emailOf(1), "10.0.0.1"); err != nil {
		t.Fatalf("admit before remove: %v", err)
	}
	g.RemoveNode("node-rm")
	if !resetCalled {
		t.Fatal("expected RemoveNode to trigger rate reset callback")
	}
	if err := g.Admit(context.Background(), "node-rm", emailOf(1), "10.0.0.1"); err != ErrUnknownUser {
		t.Fatalf("expected ErrUnknownUser after RemoveNode, got %v", err)
	}
}
