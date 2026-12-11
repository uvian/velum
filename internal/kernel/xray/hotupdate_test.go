package xray

import (
	"context"
	"encoding/binary"
	"net"
	"sync/atomic"
	"testing"
	"time"

	"github.com/uvian/velum/internal/gate"
	"github.com/uvian/velum/internal/panel"
	"github.com/xtls/xray-core/app/dispatcher"
	"github.com/xtls/xray-core/app/usergate"
	"github.com/xtls/xray-core/common/buf"
	"github.com/xtls/xray-core/common/mux"
	xnet "github.com/xtls/xray-core/common/net"
	"github.com/xtls/xray-core/common/protocol"
	"github.com/xtls/xray-core/common/session"
	"github.com/xtls/xray-core/features/routing"
	"github.com/xtls/xray-core/transport"
	"github.com/xtls/xray-core/transport/pipe"
)

func freeTCPPort(t *testing.T) int {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	port := ln.Addr().(*net.TCPAddr).Port
	_ = ln.Close()
	return port
}

// 回归测试：确保 Xray v26.11.9 真实启动的 VLESS 入站能通过 proxy.GetInbound -> proxy.UserManager
// 无重启完成热增、热改（含仅改限额不重加与换 UUID 吊销旧凭据）、热删用户。
func TestNodeUpdateUsersHotVLESS(t *testing.T) {
	port := freeTCPPort(t)
	nodeCfg := &panel.NodeConfig{
		Tag:        "node-hot-test",
		Protocol:   "vless",
		ServerPort: port,
		Network:    "tcp",
		TLS:        panel.SecurityNone,
		Flow:       "",
	}
	u1 := panel.UserInfo{ID: 1, UUID: "11111111-1111-1111-1111-111111111111"}
	u2 := panel.UserInfo{ID: 2, UUID: "22222222-2222-2222-2222-222222222222"}

	g := gate.New()
	defer g.Close()
	n := NewNode(g)
	ctx := context.Background()
	if err := n.Start(ctx, nodeCfg, []panel.UserInfo{u1}); err != nil {
		t.Fatalf("Start: %v", err)
	}
	defer n.Close()

	// 1) 热增新用户 u2
	if err := n.UpdateUsers(ctx, []panel.UserInfo{u2}, nil, nil); err != nil {
		t.Fatalf("UpdateUsers add u2: %v", err)
	}

	// 2) 仅改限速/设备数的 modified 用户（UUID 未变）不应触发 User already exists
	u2Mod := u2
	u2Mod.SpeedLimit = 50
	u2Mod.DeviceLimit = 2
	if err := n.UpdateUsers(ctx, nil, nil, []panel.UserInfo{u2Mod}); err != nil {
		t.Fatalf("UpdateUsers modify u2 limits: %v", err)
	}

	// 3) 模拟 UUID 轮换：先删旧 UUID 再加新 UUID
	u2Rotated := panel.UserInfo{ID: 2, UUID: "33333333-3333-3333-3333-333333333333"}
	if err := n.UpdateUsers(ctx, []panel.UserInfo{u2Rotated}, []panel.UserInfo{u2}, nil); err != nil {
		t.Fatalf("UpdateUsers rotate u2 uuid: %v", err)
	}

	// 4) 热删用户 u1 并验证活跃存量连接被立刻踢断 + onKick 回调计数
	var kicked atomic.Int64
	SetOnKick(func(cnt int) { kicked.Add(int64(cnt)) })
	t.Cleanup(func() { SetOnKick(nil) })

	rUp, wUp := pipe.New()
	rDown, wDown := pipe.New()
	defer wUp.Close()
	defer rDown.Interrupt()
	lnk := &transport.Link{Reader: rUp, Writer: wDown}
	sessCtx := session.ContextWithInbound(ctx, &session.Inbound{
		Tag:    "node-hot-test",
		Source: xnet.TCPDestination(xnet.ParseAddress("10.0.0.1"), 12345),
		User:   &protocol.MemoryUser{Email: Email(u1)},
	})
	usergate.Limit(sessCtx, lnk)

	if err := n.UpdateUsers(ctx, nil, []panel.UserInfo{u1}, nil); err != nil {
		t.Fatalf("UpdateUsers remove u1: %v", err)
	}
	if kicked.Load() != 1 {
		t.Fatalf("expected onKick=1 when deleting user with 1 active link, got %d", kicked.Load())
	}
	b := buf.New()
	_, _ = b.Write([]byte("ping"))
	if err := lnk.Writer.WriteMultiBuffer(buf.MultiBuffer{b}); err == nil {
		t.Fatal("expected kicked user's active writer to fail immediately")
	}
}

// 回归测试：validateRealityDest 必须拦截单斜杠 unix socket、纯端口（-> localhost）、localhost. 与 CGNAT/0.0.0.0。
func TestValidateRealityDestSSRFBypasses(t *testing.T) {
	bad := []string{
		"/var/run/docker.sock",
		"@abstract",
		"8090",
		"443",
		"localhost:443",
		"localhost.:443",
		"sub.localhost:443",
		"127.0.0.1:443",
		"100.100.100.200:80",
		"0.0.0.0:443",
		"[::]:443",
	}
	for _, d := range bad {
		if err := validateRealityDest(d); err == nil {
			t.Errorf("validateRealityDest(%q) should have failed", d)
		}
	}
	if err := validateRealityDest("www.lapl.org:443"); err != nil {
		t.Errorf("validateRealityDest(www.lapl.org:443) unexpected err: %v", err)
	}
}

// 回归测试：经典 AEAD Shadowsocks（server_key 为空）从 0 用户启动，随后无重启完成热增、热改、轮换 UUID 与热删。
func TestNodeUpdateUsersHotShadowsocksClassic(t *testing.T) {
	port := freeTCPPort(t)
	nodeCfg := &panel.NodeConfig{
		Tag:        "node-ss-classic-hot",
		Protocol:   "shadowsocks",
		ServerPort: port,
		Cipher:     "aes-256-gcm",
		ServerKey:  "",
		TLS:        panel.SecurityNone,
	}
	u1 := panel.UserInfo{ID: 1, UUID: "11111111-1111-1111-1111-111111111111"}
	u2 := panel.UserInfo{ID: 2, UUID: "22222222-2222-2222-2222-222222222222"}

	g := gate.New()
	defer g.Close()
	n := NewNode(g)
	ctx := context.Background()
	if err := n.Start(ctx, nodeCfg, nil); err != nil {
		t.Fatalf("Start classic SS (0 users): %v", err)
	}
	defer n.Close()

	if err := n.UpdateUsers(ctx, []panel.UserInfo{u1, u2}, nil, nil); err != nil {
		t.Fatalf("UpdateUsers add u1+u2: %v", err)
	}
	u2Mod := u2
	u2Mod.SpeedLimit = 20
	if err := n.UpdateUsers(ctx, nil, nil, []panel.UserInfo{u2Mod}); err != nil {
		t.Fatalf("UpdateUsers modify u2: %v", err)
	}
	u2Rotated := panel.UserInfo{ID: 2, UUID: "33333333-3333-3333-3333-333333333333"}
	if err := n.UpdateUsers(ctx, []panel.UserInfo{u2Rotated}, []panel.UserInfo{u2}, nil); err != nil {
		t.Fatalf("UpdateUsers rotate u2: %v", err)
	}
	if err := n.UpdateUsers(ctx, nil, []panel.UserInfo{u1}, nil); err != nil {
		t.Fatalf("UpdateUsers delete u1: %v", err)
	}
}

// 回归测试：Shadowsocks-2022（128 & 256）从 0 用户启动时仍保持 MultiUserInbound，
// 并能用 Xboard 标准 36 位 UUID 派生用户 PSK 无重启完成热增、轮换与热删。
func TestNodeUpdateUsersHotShadowsocks2022(t *testing.T) {
	cases := []struct {
		cipher string
		key    string
	}{
		{"2022-blake3-aes-128-gcm", "MDEyMzQ1Njc4OWFiY2RlZg=="},
		{"2022-blake3-aes-256-gcm", "MDEyMzQ1Njc4OWFiY2RlZjAxMjM0NTY3ODlhYmNkZWY="},
	}
	for _, tc := range cases {
		t.Run(tc.cipher, func(t *testing.T) {
			port := freeTCPPort(t)
			nodeCfg := &panel.NodeConfig{
				Tag:        "node-ss2022-hot-" + tc.cipher,
				Protocol:   "shadowsocks",
				ServerPort: port,
				Cipher:     tc.cipher,
				ServerKey:  tc.key,
				TLS:        panel.SecurityNone,
			}
			u1 := panel.UserInfo{ID: 10, UUID: "aaaaaaaa-bbbb-cccc-dddd-eeeeeeeeeeee"}
			u2 := panel.UserInfo{ID: 11, UUID: "12345678-1234-5678-1234-567812345678"}

			g := gate.New()
			defer g.Close()
			n := NewNode(g)
			ctx := context.Background()
			if err := n.Start(ctx, nodeCfg, nil); err != nil {
				t.Fatalf("Start %s (0 users): %v", tc.cipher, err)
			}
			defer n.Close()

			if err := n.UpdateUsers(ctx, []panel.UserInfo{u1, u2}, nil, nil); err != nil {
				t.Fatalf("UpdateUsers add u1+u2: %v", err)
			}
			u2Rotated := panel.UserInfo{ID: 11, UUID: "87654321-4321-8765-4321-876543218765"}
			if err := n.UpdateUsers(ctx, []panel.UserInfo{u2Rotated}, []panel.UserInfo{u2}, nil); err != nil {
				t.Fatalf("UpdateUsers rotate u2: %v", err)
			}
			if err := n.UpdateUsers(ctx, nil, []panel.UserInfo{u1}, nil); err != nil {
				t.Fatalf("UpdateUsers delete u1: %v", err)
			}
		})
	}
}

// 回归测试（复现现网 5 台机器 XUDP 崩溃栈）：
// 真实 Xray 实例 + usergate.Install(g) + DefaultDispatcher.Dispatch + common/mux.NewServerWorker(XUDP)
//  1. Dispatch 返回的 inbound.Reader 必须保持原始 *pipe.Reader、inbound.Writer 保持 *dispatcher.SizeStatWriter；
//  2. mux.ServerWorker 收到带 GlobalID 的 XUDP 帧后关闭 worker，触发 ServerWorker.monitor ->
//     SessionManager.Close -> Session.Close -> s.input.(*pipe.Reader).ReturnAnError/Recover，
//     绝不能触发 interface conversion panic。
func TestXrayDispatchMuxXUDPCloseNoPanic(t *testing.T) {
	port := freeTCPPort(t)
	u1 := panel.UserInfo{ID: 42, UUID: "42424242-4242-4242-4242-424242424242"}
	nodeCfg := &panel.NodeConfig{
		Tag:        "node-xudp-reg",
		Protocol:   "vless",
		ServerPort: port,
		Network:    "tcp",
		TLS:        panel.SecurityNone,
	}

	g := gate.New()
	defer g.Close()
	g.LoadUsers(nodeCfg.Tag, []gate.User{{UID: u1.ID, Email: Email(u1)}})

	n := NewNode(g)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if err := n.Start(ctx, nodeCfg, []panel.UserInfo{u1}); err != nil {
		t.Fatalf("Start: %v", err)
	}
	defer func() {
		_ = n.Close()
		usergate.Install(nil)
	}()

	disp, ok := n.instance.GetFeature(routing.DispatcherType()).(routing.Dispatcher)
	if !ok || disp == nil {
		t.Fatal("dispatcher feature unavailable")
	}

	inCtx := session.ContextWithInbound(ctx, &session.Inbound{
		Tag:    nodeCfg.Tag,
		Source: xnet.TCPDestination(xnet.ParseAddress("198.51.100.42"), 51234),
		User:   &protocol.MemoryUser{Email: Email(u1)},
	})

	// 1) 直接验证 DefaultDispatcher.Dispatch 返回契约：Reader=*pipe.Reader, Writer=*dispatcher.SizeStatWriter
	// 使用私网目标会走内置 block 出站并立即返回，不发外网流量。
	probeLink, err := disp.Dispatch(inCtx, xnet.UDPDestination(xnet.ParseAddress("127.0.0.1"), 53))
	if err != nil {
		t.Fatalf("Dispatch direct probe: %v", err)
	}
	if _, ok := probeLink.Reader.(*pipe.Reader); !ok {
		t.Fatalf("Dispatch inbound.Reader must be *pipe.Reader, got %T", probeLink.Reader)
	}
	if _, ok := probeLink.Writer.(*dispatcher.SizeStatWriter); !ok {
		t.Fatalf("Dispatch inbound.Writer must be *dispatcher.SizeStatWriter, got %T", probeLink.Writer)
	}
	usergate.Close(probeLink)

	// 2) 构造真实 mux.ServerWorker 并喂入一条带 GlobalID 的 XUDP 帧，然后关闭 worker 触发完整 XUDP Close 路径。
	muxInR, muxInW := pipe.New()
	muxOutR, muxOutW := pipe.New()
	defer muxOutR.Interrupt()

	worker, err := mux.NewServerWorker(inCtx, disp, &transport.Link{Reader: muxInR, Writer: muxOutW})
	if err != nil {
		t.Fatalf("mux.NewServerWorker: %v", err)
	}

	// 启动一个本地 UDP 回声端作为 XUDP 目标（或走 allow_private=false 被 block；使用不可达公网保留地址 192.0.2.1:53
	// 让 freedom 保持 UDP 会话活跃直到 worker.Close()，从而稳定命中 SessionManager.Close -> Session.Close）。
	udpTarget := xnet.UDPDestination(xnet.ParseAddress("192.0.2.1"), 53)
	frame := buf.New()
	frame.UDP = &udpTarget
	meta := mux.FrameMetadata{
		SessionID:     1,
		SessionStatus: mux.SessionStatusNew,
		Option:        mux.OptionData,
		Target:        udpTarget,
		GlobalID:      [8]byte{0xde, 0xad, 0xbe, 0xef, 0x01, 0x02, 0x03, 0x04},
	}
	if err := meta.WriteTo(frame); err != nil {
		t.Fatalf("FrameMetadata.WriteTo: %v", err)
	}
	payload := []byte("xudp-ping")
	var lenBuf [2]byte
	binary.BigEndian.PutUint16(lenBuf[:], uint16(len(payload)))
	_, _ = frame.Write(lenBuf[:])
	_, _ = frame.Write(payload)

	if err := muxInW.WriteMultiBuffer(buf.MultiBuffer{frame}); err != nil {
		t.Fatalf("write XUDP frame: %v", err)
	}

	deadline := time.Now().Add(2 * time.Second)
	for worker.ActiveConnections() == 0 && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	if worker.ActiveConnections() == 0 {
		t.Fatal("XUDP session did not become active in mux.ServerWorker")
	}

	// 关闭 worker：旧代码此处会在 common/mux/session.go:190 立即 panic！
	if err := worker.Close(); err != nil {
		t.Fatalf("worker.Close: %v", err)
	}
	muxInW.Interrupt()

	select {
	case <-worker.WaitClosed():
	case <-time.After(2 * time.Second):
		t.Fatal("mux.ServerWorker did not close in time")
	}
	// 给 monitor() goroutine 留出执行 w.sessionManager.Close() 的时间，确保不会延迟 panic
	time.Sleep(50 * time.Millisecond)

	// 清理 XUDPManager 中的测试条目
	mux.XUDPManager.Lock()
	if x, ok := mux.XUDPManager.Map[meta.GlobalID]; ok {
		x.Interrupt()
		delete(mux.XUDPManager.Map, meta.GlobalID)
	}
	mux.XUDPManager.Unlock()
}
