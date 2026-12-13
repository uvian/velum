package gate

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func TestGateMaxConnsPerUser(t *testing.T) {
	now := time.Now()
	g := NewWithOptions(Options{
		MaxConnsPerUser: 3,
		Now:             func() time.Time { return now },
	})
	defer g.Close()

	var connRejects atomic.Int64
	g.OnReject(func(err error) {
		if errors.Is(err, ErrConnLimit) {
			connRejects.Add(1)
		}
	})

	g.LoadUsers("node-1", []User{
		{UID: 1, Email: "1.u1", DeviceLimit: 5},
		{UID: 2, Email: "2.u2", DeviceLimit: 5},
	})

	ctx := context.Background()
	// 同一用户跨两个 IP 最多允许 3 条活跃连接
	for i, ip := range []string{"1.1.1.1:1001", "1.1.1.1:1002", "2.2.2.2:1003"} {
		if err := g.Admit(ctx, "node-1", "1.u1", ip); err != nil {
			t.Fatalf("conn %d should be admitted, got %v", i+1, err)
		}
		g.TrackConn("node-1", "1.u1", ip)
	}

	// 第 4 条连接无论来自已知 IP 还是新 IP 都必须被 ErrConnLimit 拒绝
	if err := g.Admit(ctx, "node-1", "1.u1", "1.1.1.1:1004"); !errors.Is(err, ErrConnLimit) {
		t.Fatalf("expected ErrConnLimit on known IP, got %v", err)
	}
	if err := g.Admit(ctx, "node-1", "1.u1", "3.3.3.3:1005"); !errors.Is(err, ErrConnLimit) {
		t.Fatalf("expected ErrConnLimit on new IP, got %v", err)
	}
	if connRejects.Load() != 2 {
		t.Fatalf("expected 2 ErrConnLimit rejects, got %d", connRejects.Load())
	}

	// 其他用户不受影响
	if err := g.Admit(ctx, "node-1", "2.u2", "9.9.9.9:2001"); err != nil {
		t.Fatalf("other user should be admitted, got %v", err)
	}

	// 释放 1 条连接后立即放行 1 条新连接
	g.Release("node-1", "1.u1", "2.2.2.2:1003")
	if err := g.Admit(ctx, "node-1", "1.u1", "1.1.1.1:1006"); err != nil {
		t.Fatalf("expected admit after release, got %v", err)
	}
	g.TrackConn("node-1", "1.u1", "1.1.1.1:1006")

	// SIGHUP 热更新上限：调高到 4 放行，归零彻底关闭限制
	g.SetMaxConnsPerUser(4)
	if err := g.Admit(ctx, "node-1", "1.u1", "1.1.1.1:1007"); err != nil {
		t.Fatalf("expected admit after raising limit to 4, got %v", err)
	}
	g.TrackConn("node-1", "1.u1", "1.1.1.1:1007")
	if err := g.Admit(ctx, "node-1", "1.u1", "1.1.1.1:1008"); !errors.Is(err, ErrConnLimit) {
		t.Fatalf("expected ErrConnLimit at new limit 4, got %v", err)
	}

	g.SetMaxConnsPerUser(0)
	if err := g.Admit(ctx, "node-1", "1.u1", "1.1.1.1:1009"); err != nil {
		t.Fatalf("expected unlimited admit when set to 0, got %v", err)
	}
}

func TestGateMaxConnsPerNode(t *testing.T) {
	now := time.Now()
	g := NewWithOptions(Options{
		MaxConnsPerNode: 3,
		Now:             func() time.Time { return now },
	})
	defer g.Close()

	var nodeRejects atomic.Int64
	g.OnReject(func(err error) {
		if errors.Is(err, ErrNodeConnLimit) {
			nodeRejects.Add(1)
		}
	})

	g.LoadUsers("node-a", []User{
		{UID: 1, Email: "1.u1", DeviceLimit: 5},
		{UID: 2, Email: "2.u2", DeviceLimit: 5},
	})
	g.LoadUsers("node-b", []User{
		{UID: 3, Email: "3.u3", DeviceLimit: 5},
	})

	ctx := context.Background()
	for _, tc := range []struct{ email, ip string }{
		{"1.u1", "1.1.1.1:1001"},
		{"1.u1", "1.1.1.1:1002"},
		{"2.u2", "2.2.2.2:1003"},
	} {
		if err := g.Admit(ctx, "node-a", tc.email, tc.ip); err != nil {
			t.Fatalf("expected admit for %s, got %v", tc.email, err)
		}
		g.TrackConn("node-a", tc.email, tc.ip)
	}

	// node-a 满 3 条后，任意用户的新连接必须命中 ErrNodeConnLimit
	if err := g.Admit(ctx, "node-a", "2.u2", "2.2.2.2:1004"); !errors.Is(err, ErrNodeConnLimit) {
		t.Fatalf("expected ErrNodeConnLimit on node-a, got %v", err)
	}
	if nodeRejects.Load() != 1 {
		t.Fatalf("expected 1 ErrNodeConnLimit reject, got %d", nodeRejects.Load())
	}

	// node-b 独立计数，不受 node-a 影响
	if err := g.Admit(ctx, "node-b", "3.u3", "3.3.3.3:2001"); err != nil {
		t.Fatalf("expected node-b independent admit, got %v", err)
	}
	g.TrackConn("node-b", "3.u3", "3.3.3.3:2001")

	// 释放 node-a 上 u1 一条连接后，u2 立即恢复放行
	g.Release("node-a", "1.u1", "1.1.1.1:1001")
	if err := g.Admit(ctx, "node-a", "2.u2", "2.2.2.2:1005"); err != nil {
		t.Fatalf("expected admit after release on node-a, got %v", err)
	}
	g.TrackConn("node-a", "2.u2", "2.2.2.2:1005")

	// 热重载 SIGHUP 提高上限到 4
	g.SetMaxConnsPerNode(4)
	if err := g.Admit(ctx, "node-a", "2.u2", "2.2.2.2:1006"); err != nil {
		t.Fatalf("expected admit after raising node limit to 4, got %v", err)
	}
	g.TrackConn("node-a", "2.u2", "2.2.2.2:1006")
	if err := g.Admit(ctx, "node-a", "1.u1", "1.1.1.1:1007"); !errors.Is(err, ErrNodeConnLimit) {
		t.Fatalf("expected ErrNodeConnLimit at limit 4, got %v", err)
	}
}

func TestGateHighConcurrencyStress(t *testing.T) {
	g := NewWithOptions(Options{
		IPv6PrefixLen:   64,
		IdleGrace:       20 * time.Millisecond,
		IdleEvict:       10 * time.Millisecond,
		MaxConnsPerUser: 16,
		MaxConnsPerNode: 128,
		SweepInterval:   25 * time.Millisecond,
	})
	defer g.Close()

	const numUsers = 32
	users := make([]User, numUsers)
	for i := range users {
		users[i] = User{
			UID:         i + 1,
			Email:       fmt.Sprintf("%d.stress-%d", i+1, i+1),
			SpeedLimit:  100,
			DeviceLimit: 4,
		}
	}
	g.LoadUsers("node-stress", users)

	var (
		wg       sync.WaitGroup
		admitted atomic.Int64
		rejected atomic.Int64
	)
	ctx := context.Background()

	// 48 个并发数据面协程 + 2 个控制面更新协程同时压测
	for w := 0; w < 48; w++ {
		wg.Add(1)
		go func(id int) {
			defer wg.Done()
			for i := 0; i < 400; i++ {
				u := users[(id*13+i)%numUsers]
				var ip string
				if i%2 == 0 {
					ip = fmt.Sprintf("10.0.%d.%d:%d", (id+i)%4, (i%3)+1, 10000+i)
				} else {
					// 模拟 IPv6 /64 隐私地址高频轮换
					ip = fmt.Sprintf("[2001:db8:%x::%x]:%d", (id%3)+1, i+1, 20000+i)
				}
				if err := g.Admit(ctx, "node-stress", u.Email, ip); err != nil {
					rejected.Add(1)
					continue
				}
				admitted.Add(1)
				g.TrackConn("node-stress", u.Email, ip)
				g.Release("node-stress", u.Email, ip)
			}
		}(w)
	}

	// 并发控制面：Online 快照、SyncRemoteDevices、SetNodeLimit 与动态调限
	wg.Add(1)
	go func() {
		defer wg.Done()
		for i := 0; i < 120; i++ {
			_ = g.Online("node-stress")
			g.SyncRemoteDevices("node-stress", map[int][]string{
				(i % numUsers) + 1: {"203.0.113.10"},
			})
			g.SetNodeLimit("node-stress", 100+(i%5)*10)
			time.Sleep(time.Millisecond)
		}
	}()

	wg.Wait()

	if admitted.Load() == 0 {
		t.Fatal("expected admitted connections > 0")
	}

	// 所有 Release 结束后，每用户与节点级活跃连接必须严格归零，无计数泄漏
	for i := range g.shards {
		sh := &g.shards[i]
		sh.mu.Lock()
		for k, st := range sh.users {
			if active := st.activeConnsLocked(); active != 0 {
				sh.mu.Unlock()
				t.Fatalf("user %s>%s leaked activeConns=%d after all releases", k.tag, k.email, active)
			}
		}
		sh.mu.Unlock()
	}
	g.nodesMu.RLock()
	ne := g.nodes["node-stress"]
	g.nodesMu.RUnlock()
	if ne != nil && ne.activeConns.Load() != 0 {
		t.Fatalf("node-stress leaked nodeConns=%d after all releases", ne.activeConns.Load())
	}
}

func BenchmarkGateAdmitTrackRelease(b *testing.B) {
	g := NewWithOptions(Options{MaxConnsPerUser: 512, MaxConnsPerNode: 4096})
	defer g.Close()
	g.LoadUsers("node-bench", []User{{UID: 1, Email: "1.bench", DeviceLimit: 5}})
	ctx := context.Background()

	b.ResetTimer()
	b.RunParallel(func(pb *testing.PB) {
		for pb.Next() {
			if err := g.Admit(ctx, "node-bench", "1.bench", "2001:db8:abcd::1234"); err == nil {
				g.TrackConn("node-bench", "1.bench", "2001:db8:abcd::1234")
				g.Release("node-bench", "1.bench", "2001:db8:abcd::1234")
			}
		}
	})
}

func BenchmarkGateAdmitTrackReleaseMultiUser(b *testing.B) {
	const numUsers = 512
	g := NewWithOptions(Options{MaxConnsPerUser: 512, MaxConnsPerNode: 65536})
	defer g.Close()
	users := make([]User, numUsers)
	ips := make([]string, numUsers)
	for i := range users {
		users[i] = User{
			UID:         i + 1,
			Email:       fmt.Sprintf("%d.bench-%d", i+1, i+1),
			SpeedLimit:  100,
			DeviceLimit: 5,
		}
		ips[i] = fmt.Sprintf("198.51.%d.%d", (i/250)+1, (i%250)+1)
	}
	g.LoadUsers("node-bench", users)
	ctx := context.Background()

	var workerSeq atomic.Uint64
	b.ResetTimer()
	b.RunParallel(func(pb *testing.PB) {
		idx := int(workerSeq.Add(1))
		for pb.Next() {
			u := users[idx%numUsers]
			ip := ips[idx%numUsers]
			idx++
			if err := g.Admit(ctx, "node-bench", u.Email, ip); err == nil {
				g.TrackConn("node-bench", u.Email, ip)
				_ = g.Rate("node-bench", u.Email)
				g.Release("node-bench", u.Email, ip)
			}
		}
	})
}

func BenchmarkGateMultiUserWithConcurrentOnline(b *testing.B) {
	const numUsers = 1024
	g := NewWithOptions(Options{MaxConnsPerUser: 512, MaxConnsPerNode: 65536})
	defer g.Close()
	users := make([]User, numUsers)
	ips := make([]string, numUsers)
	for i := range users {
		users[i] = User{
			UID:         i + 1,
			Email:       fmt.Sprintf("%d.bench-%d", i+1, i+1),
			SpeedLimit:  100,
			DeviceLimit: 5,
		}
		ips[i] = fmt.Sprintf("203.0.%d.%d", (i/250)+1, (i%250)+1)
	}
	g.LoadUsers("node-bench", users)
	ctx := context.Background()

	stopOnline := make(chan struct{})
	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		for {
			select {
			case <-stopOnline:
				return
			default:
				_ = g.Online("node-bench")
			}
		}
	}()

	var workerSeq atomic.Uint64
	b.ResetTimer()
	b.RunParallel(func(pb *testing.PB) {
		idx := int(workerSeq.Add(1))
		for pb.Next() {
			u := users[idx%numUsers]
			ip := ips[idx%numUsers]
			idx++
			if err := g.Admit(ctx, "node-bench", u.Email, ip); err == nil {
				g.TrackConn("node-bench", u.Email, ip)
				g.Release("node-bench", u.Email, ip)
			}
		}
	})
	b.StopTimer()
	close(stopOnline)
	wg.Wait()
}
