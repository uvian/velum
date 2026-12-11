package xray

import (
	"context"
	"net"
	"sync/atomic"
	"testing"

	"github.com/uvian/velum/internal/gate"
	"github.com/uvian/velum/internal/panel"
	"github.com/xtls/xray-core/app/usergate"
	"github.com/xtls/xray-core/common/buf"
	xnet "github.com/xtls/xray-core/common/net"
	"github.com/xtls/xray-core/common/protocol"
	"github.com/xtls/xray-core/common/session"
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
