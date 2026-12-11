package panel

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"
)

func TestClientV1UniProxyWithNodeType(t *testing.T) {
	var (
		mu       sync.Mutex
		requests []string
		pushBody map[string][2]int64
		alive    map[string][]string
		status   map[string]any
		failPush bool
		failAlv  bool
	)

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		if q.Get("token") != "tok-123" || q.Get("node_id") != "8" || q.Get("node_type") != "vless" {
			http.Error(w, "bad query: "+r.URL.RawQuery, http.StatusBadRequest)
			return
		}
		mu.Lock()
		requests = append(requests, r.Method+" "+r.URL.Path)
		fp, fa := failPush, failAlv
		mu.Unlock()

		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/api/v1/server/UniProxy/config":
			w.Header().Set("ETag", `"v1-cfg"`)
			_, _ = w.Write([]byte(`{"protocol":"vless","server_port":443,"network":"tcp","tls":2,"tls_settings":{"server_name":"www.microsoft.com"}}`))
		case "/api/v1/server/UniProxy/user":
			w.Header().Set("ETag", `"v1-usr"`)
			_, _ = w.Write([]byte(`{"users":[{"id":1,"uuid":"11111111-2222-3333-4444-555555555555"}]}`))
		case "/api/v1/server/UniProxy/push":
			if fp {
				http.Error(w, "db busy", http.StatusServiceUnavailable)
				return
			}
			var m map[string][2]int64
			if err := json.NewDecoder(r.Body).Decode(&m); err != nil {
				http.Error(w, err.Error(), http.StatusBadRequest)
				return
			}
			mu.Lock()
			pushBody = m
			mu.Unlock()
			_, _ = w.Write([]byte(`{"data":true}`))
		case "/api/v1/server/UniProxy/alive":
			if fa {
				http.Error(w, "redis down", http.StatusInternalServerError)
				return
			}
			var m map[string][]string
			if err := json.NewDecoder(r.Body).Decode(&m); err != nil {
				http.Error(w, err.Error(), http.StatusBadRequest)
				return
			}
			mu.Lock()
			alive = m
			mu.Unlock()
			_, _ = w.Write([]byte(`{"data":true}`))
		case "/api/v1/server/UniProxy/status":
			var m map[string]any
			if err := json.NewDecoder(r.Body).Decode(&m); err != nil {
				http.Error(w, err.Error(), http.StatusBadRequest)
				return
			}
			mu.Lock()
			status = m
			mu.Unlock()
			_, _ = w.Write([]byte(`{"data":true}`))
		default:
			http.Error(w, "unexpected path: "+r.URL.Path, http.StatusNotFound)
		}
	}))
	defer srv.Close()

	cli := NewWithType(srv.URL, 8, " VLESS ", "tok-123", 5*time.Second)
	if cli.NodeType() != "vless" || !cli.useV1UniProxy() {
		t.Fatalf("expected normalized vless V1 mode, got nodeType=%q useV1=%v", cli.NodeType(), cli.useV1UniProxy())
	}

	ctx := context.Background()
	cfg, changed, err := cli.Config(ctx)
	if err != nil || !changed || cfg.Protocol != "vless" || cfg.TLS != SecurityReality || cfg.ServerPort != 443 {
		t.Fatalf("unexpected Config result: cfg=%+v changed=%v err=%v", cfg, changed, err)
	}

	users, err := cli.Users(ctx)
	if err != nil || len(users) != 1 || users[0].ID != 1 {
		t.Fatalf("unexpected Users result: users=%+v err=%v", users, err)
	}

	// Handshake should be skipped in V1 node_type mode (no HTTP request made).
	h, err := cli.Handshake(ctx)
	if err != nil || h.Websocket.Enabled {
		t.Fatalf("expected disabled handshake in V1 mode, got h=%+v err=%v", h, err)
	}

	// Report splits into push + alive + status.
	rep := &Report{
		Traffic: map[int][2]int64{1: {100, 200}},
		Alive:   map[int][]string{1: {"1.2.3.4"}},
		Status:  &LoadStatus{CPU: 12.5, Mem: Usage{Total: 1000, Used: 250}},
	}
	if err := cli.Report(ctx, rep); err != nil {
		t.Fatalf("Report failed: %v", err)
	}
	mu.Lock()
	if pushBody["1"] != [2]int64{100, 200} || len(alive["1"]) != 1 || status["cpu"] != 12.5 {
		mu.Unlock()
		t.Fatalf("unexpected V1 report bodies: push=%v alive=%v status=%v", pushBody, alive, status)
	}
	// If alive fails after push succeeds, Report MUST still return nil so traffic is not rolled back and double-billed.
	failAlv = true
	mu.Unlock()
	if err := cli.Report(ctx, rep); err != nil {
		t.Fatalf("expected nil when push succeeds and alive fails, got %v", err)
	}

	// If push fails, Report MUST return error so traffic is rolled back.
	mu.Lock()
	failPush = true
	mu.Unlock()
	if err := cli.Report(ctx, rep); err == nil {
		t.Fatal("expected error when v1 push fails")
	}
}

func TestNormalizeNodeType(t *testing.T) {
	cases := map[string]string{
		"":            "",
		"  ":          "",
		"VLESS":       "vless",
		"hy2":         "hysteria",
		"hysteria2":   "hysteria",
		"ss":          "shadowsocks",
		"SS2022":      "shadowsocks",
		"trojan":      "trojan",
		"anytls":      "anytls",
		"tuic":        "tuic",
		"vmess":       "vmess",
		"shadowsocks": "shadowsocks",
	}
	for in, want := range cases {
		if got := normalizeNodeType(in); got != want {
			t.Errorf("normalizeNodeType(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestClientMetaHeadersAndDesiredVersion(t *testing.T) {
	var (
		gotVer   string
		gotKern  string
		gotProto string
		gotCap   string
		calls    int
	)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		gotVer = r.Header.Get("X-Xboard-Core-Version")
		gotKern = r.Header.Get("X-Xboard-Core-Kernel")
		gotProto = r.Header.Get("X-Xboard-Core-Protocol")
		gotCap = r.Header.Get("X-Xboard-Core-Upgrade-Cap")
		w.Header().Set("Date", time.Now().UTC().Format(http.TimeFormat))
		if r.Header.Get("If-None-Match") == `"r1"` {
			w.WriteHeader(http.StatusNotModified)
			return
		}
		w.Header().Set("ETag", `"r1"`)
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"rules":["domain:ads.test"],"desired_version":"v0.4.1"}`))
	}))
	defer srv.Close()

	cli := New(srv.URL, 5, "tok", 5*time.Second)
	cli.SetMeta(ClientMeta{
		Version:    "v0.4.0",
		Kernel:     "xray/v26.11.9",
		Protocol:   "vless/reality/443",
		UpgradeCap: "enabled",
	})

	res, err := cli.AuditRulesWithMeta(context.Background(), "")
	if err != nil {
		t.Fatalf("AuditRulesWithMeta: %v", err)
	}
	if !res.Changed || len(res.Rules) != 1 || res.DesiredVersion != "v0.4.1" {
		t.Fatalf("unexpected result: %+v", res)
	}
	if gotVer != "v0.4.0" || gotKern != "xray/v26.11.9" || gotProto != "vless/reality/443" || gotCap != "enabled" {
		t.Fatalf("missing meta headers: ver=%q kern=%q proto=%q cap=%q", gotVer, gotKern, gotProto, gotCap)
	}
	if cli.LastServerDate().IsZero() {
		t.Fatal("expected LastServerDate to be recorded from Date header")
	}

	// Second call hits 304 and preserves cached rules + desired_version
	res2, err := cli.AuditRulesWithMeta(context.Background(), "")
	if err != nil {
		t.Fatalf("AuditRulesWithMeta 304: %v", err)
	}
	if res2.Changed || len(res2.Rules) != 1 || res2.DesiredVersion != "v0.4.1" {
		t.Fatalf("unexpected 304 result: %+v", res2)
	}
}
