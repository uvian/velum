package main

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/xboard-ng/xboard-core/internal/audit"
	"github.com/xboard-ng/xboard-core/internal/metrics"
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
