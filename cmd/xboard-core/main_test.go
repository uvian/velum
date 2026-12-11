package main

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/xboard-ng/xboard-core/internal/audit"
	"github.com/xboard-ng/xboard-core/internal/kernel/xray"
	"github.com/xboard-ng/xboard-core/internal/metrics"
	"github.com/xboard-ng/xboard-core/internal/panel"
)

func TestLocalMuxBearerAuthAndHotReload(t *testing.T) {
	mx := metrics.New()
	mx.SetVersion("0.3.0-test")
	mx.NodeConnLimitRejects.Add(3)
	mx.KickedConns.Add(7)
	mx.RealityDestPQC.Store(1)
	mx.RealityDestCertBytes.Store(4096)

	aud := audit.New(audit.Config{Enabled: false})
	defer aud.Close()

	var tok atomic.Value
	tok.Store("")
	mux := localMux(mx, aud, true, &tok)

	// 1) 未配置 api.token 时保持向后兼容，/healthz /metrics /audit/recent 均放行
	for _, path := range []string{"/healthz", "/metrics", "/audit/recent"} {
		rr := httptest.NewRecorder()
		mux.ServeHTTP(rr, httptest.NewRequest(http.MethodGet, path, nil))
		if rr.Code != http.StatusOK {
			t.Fatalf("open mode %s: expected 200, got %d", path, rr.Code)
		}
	}

	// 2) 配置 token 后（模拟 SIGHUP 热生效），/healthz 依然放行，/metrics 与 /audit/recent 强制鉴权
	tok.Store("super-secret-token")

	rr := httptest.NewRecorder()
	mux.ServeHTTP(rr, httptest.NewRequest(http.MethodGet, "/healthz", nil))
	if rr.Code != http.StatusOK {
		t.Fatalf("/healthz must stay open when token is set, got %d", rr.Code)
	}

	for _, path := range []string{"/metrics", "/audit/recent"} {
		// 无 Authorization 头
		rr = httptest.NewRecorder()
		mux.ServeHTTP(rr, httptest.NewRequest(http.MethodGet, path, nil))
		if rr.Code != http.StatusUnauthorized {
			t.Fatalf("%s without header: expected 401, got %d", path, rr.Code)
		}
		if !strings.Contains(rr.Header().Get("WWW-Authenticate"), "Bearer") {
			t.Fatalf("%s missing WWW-Authenticate Bearer header", path)
		}

		// 错误 token
		req := httptest.NewRequest(http.MethodGet, path, nil)
		req.Header.Set("Authorization", "Bearer wrong-token")
		rr = httptest.NewRecorder()
		mux.ServeHTTP(rr, req)
		if rr.Code != http.StatusUnauthorized {
			t.Fatalf("%s wrong token: expected 401, got %d", path, rr.Code)
		}

		// 正确 token（支持大小写无关的 Bearer 前缀）
		req = httptest.NewRequest(http.MethodGet, path, nil)
		req.Header.Set("Authorization", "bearer super-secret-token")
		rr = httptest.NewRecorder()
		mux.ServeHTTP(rr, req)
		if rr.Code != http.StatusOK {
			t.Fatalf("%s valid token: expected 200, got %d", path, rr.Code)
		}
		if path == "/metrics" {
			body := rr.Body.String()
			for _, metric := range []string{
				"xboard_core_node_conn_limit_rejects_total 3",
				"xboard_core_kicked_conns_total 7",
				"xboard_core_reality_dest_pqc 1",
				"xboard_core_reality_dest_cert_bytes 4096",
			} {
				if !strings.Contains(body, metric) {
					t.Fatalf("/metrics missing %q", metric)
				}
			}
		}
	}
}

func TestSmokeMatrix(t *testing.T) {
	if err := smoke(); err != nil {
		t.Fatalf("smoke() failed: %v", err)
	}
}

func TestRunProbeV2AndV1JSON(t *testing.T) {
	// 模拟真实撞号场景：V2 按 code=8 命中了老 Shadowsocks（0 用户），
	// 而带 node_type=vless 的 V1 UniProxy 精确命中了真正的 VLESS REALITY 节点（2 用户）。
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/api/v2/server/config":
			_, _ = w.Write([]byte(`{"protocol":"shadowsocks","server_port":443,"cipher":"aes-128-gcm"}`))
		case "/api/v2/server/user":
			_, _ = w.Write([]byte(`{"users":[]}`))
		case "/api/v1/server/UniProxy/config":
			nt := r.URL.Query().Get("node_type")
			switch nt {
			case "vless":
				_, _ = w.Write([]byte(`{"protocol":"vless","server_port":443,"network":"tcp","tls":2,"flow":"xtls-rprx-vision","tls_settings":{"server_name":"www.microsoft.com"}}`))
			case "hysteria":
				_, _ = w.Write([]byte(`{"protocol":"hysteria","server_port":8443,"server_name":"hy2.example.com"}`))
			default:
				http.Error(w, "unknown node_type", http.StatusNotFound)
			}
		case "/api/v1/server/UniProxy/user":
			_, _ = w.Write([]byte(`{"users":[{"id":1,"uuid":"u1"},{"id":2,"uuid":"u2"}]}`))
		default:
			http.Error(w, "not found", http.StatusNotFound)
		}
	}))
	defer srv.Close()

	// 1) 默认 V2 探测（模拟撞到老 SS）
	t.Setenv("XBOARD_API_KEY", "secret-tok")
	var buf bytes.Buffer
	err := runProbe(context.Background(), []string{"-probe", "-json", "-api-host", srv.URL, "-node-id", "8"}, &buf)
	if err != nil {
		t.Fatalf("v2 probe failed: %v", err)
	}
	var res probeResult
	if err := json.Unmarshal(buf.Bytes(), &res); err != nil {
		t.Fatalf("decode v2 probe json: %v (raw=%s)", err, buf.String())
	}
	if res.APIMode != "v2" || res.Protocol != "shadowsocks" || res.Users != 0 || res.RecommendedKernel != "xray" || res.NeedsSingbox {
		t.Fatalf("unexpected v2 probe result: %+v", res)
	}

	// 2) 指定 -node-type vless 精确命中 VLESS REALITY
	buf.Reset()
	err = runProbe(context.Background(), []string{"-probe", "-json", "-api-host", srv.URL, "-node-id", "8", "-node-type", "vless"}, &buf)
	if err != nil {
		t.Fatalf("v1 vless probe failed: %v", err)
	}
	res = probeResult{}
	if err := json.Unmarshal(buf.Bytes(), &res); err != nil {
		t.Fatalf("decode v1 probe json: %v", err)
	}
	if res.APIMode != "v1-uniproxy" || res.NodeType != "vless" || res.Protocol != "vless" || res.Security != "reality" || res.SNI != "www.microsoft.com" || res.Users != 2 || res.NeedsSingbox {
		t.Fatalf("unexpected v1 vless probe result: %+v", res)
	}

	// 3) 指定 -node-type hy2 自动归一化为 hysteria 且提示 needs_singbox=true
	buf.Reset()
	err = runProbe(context.Background(), []string{"-probe", "-json", "-api-host", srv.URL, "-node-id", "8", "-node-type", "hy2"}, &buf)
	if err != nil {
		t.Fatalf("v1 hy2 probe failed: %v", err)
	}
	res = probeResult{}
	if err := json.Unmarshal(buf.Bytes(), &res); err != nil {
		t.Fatalf("decode v1 hy2 probe json: %v", err)
	}
	if res.NodeType != "hysteria" || res.Protocol != "hysteria" || res.Security != "tls" || !res.NeedsSingbox || res.RecommendedKernel != "singbox" || res.SNI != "hy2.example.com" {
		t.Fatalf("unexpected v1 hy2 probe result: %+v", res)
	}
}

func TestKeygenPQCAndXrayBuildCompatibility(t *testing.T) {
	var buf bytes.Buffer
	if err := runKeygenPQC([]string{"-keygen-pqc", "-json", "-node-match", "JP-Reality"}, &buf); err != nil {
		t.Fatalf("runKeygenPQC failed: %v", err)
	}
	var b pqcKeyBundle
	if err := json.Unmarshal(buf.Bytes(), &b); err != nil {
		t.Fatalf("decode keygen json: %v", err)
	}
	if b.RealityX25519.PrivateKey == "" || b.RealityX25519.PublicKey == "" || len(b.RealityX25519.ShortID) != 16 {
		t.Fatalf("invalid x25519 bundle: %+v", b.RealityX25519)
	}
	if b.RealityMLDSA65.Seed == "" || b.RealityMLDSA65.Verify == "" {
		t.Fatalf("invalid mldsa65 bundle: %+v", b.RealityMLDSA65)
	}
	if !strings.HasPrefix(b.VLESSEncryptionPQ.Decryption, "mlkem768x25519plus.native.600s.") ||
		!strings.HasPrefix(b.VLESSEncryptionPQ.Encryption, "mlkem768x25519plus.native.0rtt.") {
		t.Fatalf("invalid vlessenc bundle: %+v", b.VLESSEncryptionPQ)
	}
	if !strings.HasPrefix(b.AccessAuditOverride, "JP-Reality | pqv=") || !strings.Contains(b.AccessAuditOverride, " | enc=mlkem768x25519plus.") {
		t.Fatalf("unexpected override snippet: %q", b.AccessAuditOverride)
	}

	// 验证生成的 X25519 + ML-DSA-65 + VLESS ML-KEM-768 密钥可直接通过真实 Xray-core Build() 校验！
	node := &panel.NodeConfig{
		Protocol:   "vless",
		ListenIP:   "127.0.0.1",
		ServerPort: 8443,
		Network:    "tcp",
		TLS:        panel.SecurityReality,
		Tag:        "test-pqc-build",
		Decryption: b.VLESSEncryptionPQ.Decryption,
		TLSSettings: json.RawMessage(
			`{"server_name":"www.microsoft.com","server_port":443,"private_key":"` + b.RealityX25519.PrivateKey +
				`","short_id":"` + b.RealityX25519.ShortID + `","mldsa65Seed":"` + b.RealityMLDSA65.Seed + `"}`),
	}
	users := []panel.UserInfo{{ID: 1, UUID: "11111111-2222-3333-4444-555555555555"}}
	if _, err := xray.Build(node, users); err != nil {
		t.Fatalf("generated PQC keys failed xray.Build: %v", err)
	}
}

func TestUpgradeTriggerSafety(t *testing.T) {
	trigFile := filepath.Join(t.TempDir(), "upgrade.want")
	u := newUpgradeTrigger()

	// 1) 未开启时不写文件
	if wrote, err := u.maybeRequest(false, trigFile, "0.4.0", "v0.4.1"); err != nil || wrote {
		t.Fatalf("disabled trigger should not write: wrote=%v err=%v", wrote, err)
	}
	// 2) 非法版本/注入串被拒绝
	for _, bad := range []string{"v0.4.1; rm -rf /", "latest", "v0.4.1-rc1", "../v0.4.1", "0.4.1"} {
		if wrote, err := u.maybeRequest(true, trigFile, "0.4.0", bad); err != nil || wrote {
			t.Fatalf("malicious/invalid version %q should be ignored: wrote=%v err=%v", bad, wrote, err)
		}
	}
	// 3) 同版本或降级被拒绝
	for _, old := range []string{"v0.4.0", "v0.3.9", "v0.0.1"} {
		if wrote, err := u.maybeRequest(true, trigFile, "v0.4.0", old); err != nil || wrote {
			t.Fatalf("same/older version %q should be ignored: wrote=%v err=%v", old, wrote, err)
		}
	}
	// 4) 合法更新版本写入触发文件，且冷却期内不会重复写入
	wrote, err := u.maybeRequest(true, trigFile, "v0.4.0", "v0.4.1")
	if err != nil || !wrote {
		t.Fatalf("expected valid upgrade trigger write: wrote=%v err=%v", wrote, err)
	}
	got, err := os.ReadFile(trigFile)
	if err != nil || string(got) != "v0.4.1\n" {
		t.Fatalf("unexpected trigger content: %q err=%v", string(got), err)
	}
	if wrote2, err := u.maybeRequest(true, trigFile, "v0.4.0", "v0.4.1"); err != nil || wrote2 {
		t.Fatalf("expected cooldown to suppress duplicate trigger: wrote=%v err=%v", wrote2, err)
	}
}

func TestRunDoctorJSON(t *testing.T) {
	// 模拟面板 + 本地 /healthz /metrics
	panelSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("Date", time.Now().UTC().Format(http.TimeFormat))
		switch r.URL.Path {
		case "/api/v1/server/UniProxy/config":
			_, _ = w.Write([]byte(`{"protocol":"vless","server_port":443,"network":"tcp","tls":0}`))
		case "/api/v1/server/UniProxy/user":
			_, _ = w.Write([]byte(`{"users":[{"id":1,"uuid":"u1"}]}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer panelSrv.Close()

	localSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/healthz":
			_, _ = w.Write([]byte("ok"))
		case "/metrics":
			_, _ = w.Write([]byte("xboard_core_active_conns 7\nxboard_core_audit_dropped_total 0\n"))
		}
	}))
	defer localSrv.Close()

	cfgPath := filepath.Join(t.TempDir(), "node-8.yaml")
	cfgYAML := "node:\n  api_host: " + panelSrv.URL + "\n  node_id: 8\n  node_type: vless\n  api_key: tok\napi:\n  listen: " +
		strings.TrimPrefix(localSrv.URL, "http://") + "\nupgrade:\n  enabled: true\n"
	if err := os.WriteFile(cfgPath, []byte(cfgYAML), 0o600); err != nil {
		t.Fatal(err)
	}

	var buf bytes.Buffer
	if err := runDoctor(context.Background(), []string{"-doctor", "-json", "-c", cfgPath}, &buf); err != nil {
		t.Fatalf("runDoctor failed: %v", err)
	}
	var rep doctorReport
	if err := json.Unmarshal(buf.Bytes(), &rep); err != nil {
		t.Fatalf("decode doctor json: %v (raw=%s)", err, buf.String())
	}
	if !rep.Healthy || len(rep.Instances) != 1 || rep.Host.ClockStatus != "ok" {
		t.Fatalf("unexpected doctor report: %+v", rep)
	}
	inst := rep.Instances[0]
	if !inst.PanelOK || !inst.HealthzOK || inst.Users != 1 || inst.APIMode != "v1-uniproxy" || !inst.AutoUpgrade || inst.ActiveConns == nil || *inst.ActiveConns != 7 {
		t.Fatalf("unexpected instance report: %+v", inst)
	}
}
