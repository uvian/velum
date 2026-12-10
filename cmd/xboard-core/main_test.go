package main

import (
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
