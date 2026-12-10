package certmgr

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"fmt"
	"io"
	"math/big"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/xboard-ng/xboard-core/internal/panel"
)

// fakeACMEServer 实现最小可用的 RFC 8555 ACME v2 目录/订单/挑战/签发服务端，用于离线全链路单测。
type fakeACMEServer struct {
	srv         *httptest.Server
	caKey       *ecdsa.PrivateKey
	caCert      *x509.Certificate
	certLife    time.Duration
	nowFn       func() time.Time
	challengeOK func(chalType, token string) error

	mu          sync.Mutex
	orderDomain string
	chalToken   string
	authzStatus string
	orderStatus string
	issuedCert  []byte
	orders      atomic.Int32
}

func newFakeACMEServer(t *testing.T, nowFn func() time.Time, certLife time.Duration, challengeOK func(chalType, token string) error) *fakeACMEServer {
	t.Helper()
	caKey, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatalf("ca key: %v", err)
	}
	caTpl := &x509.Certificate{
		SerialNumber:          big.NewInt(1),
		Subject:               pkix.Name{CommonName: "Fake ACME Test CA"},
		NotBefore:             nowFn().Add(-24 * time.Hour),
		NotAfter:              nowFn().Add(10 * 365 * 24 * time.Hour),
		KeyUsage:              x509.KeyUsageCertSign | x509.KeyUsageCRLSign,
		BasicConstraintsValid: true,
		IsCA:                  true,
	}
	caDER, err := x509.CreateCertificate(rand.Reader, caTpl, caTpl, &caKey.PublicKey, caKey)
	if err != nil {
		t.Fatalf("ca cert: %v", err)
	}
	caCert, _ := x509.ParseCertificate(caDER)

	fa := &fakeACMEServer{
		caKey:       caKey,
		caCert:      caCert,
		certLife:    certLife,
		nowFn:       nowFn,
		challengeOK: challengeOK,
	}
	mux := http.NewServeMux()
	mux.HandleFunc("/directory", func(w http.ResponseWriter, r *http.Request) {
		base := fa.srv.URL
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"newNonce":   base + "/new-nonce",
			"newAccount": base + "/new-account",
			"newOrder":   base + "/new-order",
		})
	})
	mux.HandleFunc("/new-nonce", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Replay-Nonce", "nonce-123456")
		w.WriteHeader(http.StatusOK)
	})
	mux.HandleFunc("/new-account", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Replay-Nonce", "nonce-acct")
		w.Header().Set("Location", fa.srv.URL+"/acct/1")
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusCreated)
		_ = json.NewEncoder(w).Encode(map[string]any{"status": "valid"})
	})
	mux.HandleFunc("/new-order", func(w http.ResponseWriter, r *http.Request) {
		payload := decodeJWSPayload(t, r)
		var req struct {
			Identifiers []struct {
				Type  string `json:"type"`
				Value string `json:"value"`
			} `json:"identifiers"`
		}
		_ = json.Unmarshal(payload, &req)
		dom := "example.com"
		if len(req.Identifiers) > 0 {
			dom = req.Identifiers[0].Value
		}
		n := fa.orders.Add(1)
		fa.mu.Lock()
		fa.orderDomain = dom
		fa.chalToken = fmt.Sprintf("tok-%d-abcdef", n)
		fa.authzStatus = "pending"
		fa.orderStatus = "pending"
		fa.issuedCert = nil
		fa.mu.Unlock()

		w.Header().Set("Replay-Nonce", "nonce-order")
		w.Header().Set("Location", fa.srv.URL+"/order/1")
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusCreated)
		_ = json.NewEncoder(w).Encode(map[string]any{
			"status":         "pending",
			"identifiers":    req.Identifiers,
			"authorizations": []string{fa.srv.URL + "/authz/1"},
			"finalize":       fa.srv.URL + "/finalize/1",
		})
	})
	mux.HandleFunc("/authz/1", func(w http.ResponseWriter, r *http.Request) {
		fa.mu.Lock()
		st := fa.authzStatus
		dom := fa.orderDomain
		tok := fa.chalToken
		fa.mu.Unlock()

		w.Header().Set("Replay-Nonce", "nonce-authz")
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"status":     st,
			"identifier": map[string]string{"type": "dns", "value": dom},
			"challenges": []map[string]any{
				{"type": "http-01", "url": fa.srv.URL + "/chal/http-01", "token": tok, "status": st},
				{"type": "dns-01", "url": fa.srv.URL + "/chal/dns-01", "token": tok, "status": st},
			},
		})
	})
	mux.HandleFunc("/chal/", func(w http.ResponseWriter, r *http.Request) {
		chalType := strings.TrimPrefix(r.URL.Path, "/chal/")
		fa.mu.Lock()
		tok := fa.chalToken
		fa.mu.Unlock()

		if fa.challengeOK != nil {
			if err := fa.challengeOK(chalType, tok); err != nil {
				w.Header().Set("Replay-Nonce", "nonce-chal-err")
				w.WriteHeader(http.StatusBadRequest)
				_ = json.NewEncoder(w).Encode(map[string]any{"type": "urn:ietf:params:acme:error:incorrectResponse", "detail": err.Error()})
				return
			}
		}
		fa.mu.Lock()
		fa.authzStatus = "valid"
		fa.orderStatus = "ready"
		fa.mu.Unlock()

		w.Header().Set("Replay-Nonce", "nonce-chal")
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"type":   chalType,
			"url":    fa.srv.URL + r.URL.Path,
			"token":  tok,
			"status": "valid",
		})
	})
	mux.HandleFunc("/order/1", func(w http.ResponseWriter, r *http.Request) {
		fa.mu.Lock()
		st := fa.orderStatus
		dom := fa.orderDomain
		fa.mu.Unlock()

		resp := map[string]any{
			"status":         st,
			"identifiers":    []map[string]string{{"type": "dns", "value": dom}},
			"authorizations": []string{fa.srv.URL + "/authz/1"},
			"finalize":       fa.srv.URL + "/finalize/1",
		}
		if st == "valid" {
			resp["certificate"] = fa.srv.URL + "/cert/1"
		}
		w.Header().Set("Replay-Nonce", "nonce-order-get")
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(resp)
	})
	mux.HandleFunc("/finalize/1", func(w http.ResponseWriter, r *http.Request) {
		payload := decodeJWSPayload(t, r)
		var req struct {
			CSR string `json:"csr"`
		}
		_ = json.Unmarshal(payload, &req)
		csrDER, err := base64.RawURLEncoding.DecodeString(req.CSR)
		if err != nil {
			http.Error(w, "bad csr", http.StatusBadRequest)
			return
		}
		csr, err := x509.ParseCertificateRequest(csrDER)
		if err != nil {
			http.Error(w, "parse csr", http.StatusBadRequest)
			return
		}
		now := fa.nowFn()
		leafTpl := &x509.Certificate{
			SerialNumber: big.NewInt(time.Now().UnixNano()),
			Subject:      csr.Subject,
			DNSNames:     csr.DNSNames,
			NotBefore:    now.Add(-time.Minute),
			NotAfter:     now.Add(fa.certLife),
			KeyUsage:     x509.KeyUsageDigitalSignature,
			ExtKeyUsage:  []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
		}
		leafDER, err := x509.CreateCertificate(rand.Reader, leafTpl, fa.caCert, csr.PublicKey, fa.caKey)
		if err != nil {
			http.Error(w, "sign", http.StatusInternalServerError)
			return
		}
		chain := append(
			pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: leafDER}),
			pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: fa.caCert.Raw})...,
		)
		fa.mu.Lock()
		fa.issuedCert = chain
		fa.orderStatus = "valid"
		fa.mu.Unlock()

		w.Header().Set("Replay-Nonce", "nonce-fin")
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"status":      "valid",
			"certificate": fa.srv.URL + "/cert/1",
		})
	})
	mux.HandleFunc("/cert/1", func(w http.ResponseWriter, r *http.Request) {
		fa.mu.Lock()
		chain := fa.issuedCert
		fa.mu.Unlock()
		w.Header().Set("Replay-Nonce", "nonce-cert")
		w.Header().Set("Content-Type", "application/pem-certificate-chain")
		_, _ = w.Write(chain)
	})

	fa.srv = httptest.NewServer(mux)
	t.Cleanup(fa.srv.Close)
	return fa
}

func decodeJWSPayload(t *testing.T, r *http.Request) []byte {
	t.Helper()
	raw, _ := io.ReadAll(r.Body)
	var jws struct {
		Payload string `json:"payload"`
	}
	if err := json.Unmarshal(raw, &jws); err != nil {
		t.Fatalf("decode jws: %v", err)
	}
	if jws.Payload == "" {
		return nil
	}
	b, err := base64.RawURLEncoding.DecodeString(jws.Payload)
	if err != nil {
		t.Fatalf("decode payload: %v", err)
	}
	return b
}

func TestEnsureHTTP01IssueReuseAndRenew(t *testing.T) {
	now := time.Date(2026, 12, 10, 12, 0, 0, 0, time.UTC)
	var httpAddr atomic.Value

	fa := newFakeACMEServer(t, func() time.Time { return now }, 90*24*time.Hour, func(chalType, token string) error {
		if chalType != "http-01" {
			return fmt.Errorf("unexpected chal type %s", chalType)
		}
		addr, _ := httpAddr.Load().(string)
		if addr == "" {
			return fmt.Errorf("http-01 listener not started")
		}
		resp, err := http.Get("http://" + addr + "/.well-known/acme-challenge/" + token)
		if err != nil {
			return err
		}
		defer resp.Body.Close()
		body, _ := io.ReadAll(resp.Body)
		if resp.StatusCode != http.StatusOK || !strings.HasPrefix(string(body), token+".") {
			return fmt.Errorf("unexpected challenge response: status=%d body=%q", resp.StatusCode, string(body))
		}
		return nil
	})

	dir := t.TempDir()
	mgr := New(Options{
		Dir:          dir,
		Email:        "ops@example.com",
		DirectoryURL: fa.srv.URL + "/directory",
		HTTPListen:   "127.0.0.1:0",
		RenewBefore:  30 * 24 * time.Hour,
		Now:          func() time.Time { return now },
		onHTTPListen: func(addr string) { httpAddr.Store(addr) },
	})

	ctx := context.Background()
	res, err := mgr.Ensure(ctx, Request{Mode: "http", Domain: "node1.example.com"})
	if err != nil {
		t.Fatalf("Ensure HTTP-01 failed: %v", err)
	}
	if !res.Issued {
		t.Fatal("first Ensure must issue a new cert")
	}
	if _, err := tls.LoadX509KeyPair(res.CertFile, res.KeyFile); err != nil {
		t.Fatalf("issued keypair invalid: %v", err)
	}
	fi, err := os.Stat(res.KeyFile)
	if err != nil {
		t.Fatalf("stat key: %v", err)
	}
	if fi.Mode().Perm() != 0o600 {
		t.Fatalf("expected key perm 0600, got %o", fi.Mode().Perm())
	}

	// 未临期再次 Ensure：必须复用磁盘证书，不重复请求 ACME
	res2, err := mgr.Ensure(ctx, Request{Mode: "http", Domain: "node1.example.com"})
	if err != nil {
		t.Fatalf("second Ensure failed: %v", err)
	}
	if res2.Issued || fa.orders.Load() != 1 {
		t.Fatalf("expected cert reuse without new ACME order, issued=%v orders=%d", res2.Issued, fa.orders.Load())
	}

	// 推进时钟至过期前 15 天（< RenewBefore 30 天）：必须触发自动续期
	now = now.Add(75 * 24 * time.Hour)
	if need, _ := mgr.NeedsRenewal(res.CertFile, res.KeyFile, "node1.example.com"); !need {
		t.Fatal("expected NeedsRenewal=true inside 30d window")
	}
	res3, err := mgr.Ensure(ctx, Request{Mode: "http", Domain: "node1.example.com"})
	if err != nil {
		t.Fatalf("renew Ensure failed: %v", err)
	}
	if !res3.Issued || fa.orders.Load() != 2 {
		t.Fatalf("expected renewal to issue 2nd order, issued=%v orders=%d", res3.Issued, fa.orders.Load())
	}
}

func TestEnsureDNS01CloudflareWildcard(t *testing.T) {
	now := time.Date(2026, 12, 10, 12, 0, 0, 0, time.UTC)

	var (
		mu      sync.Mutex
		records = map[string]string{} // name -> content
		deleted = false
	)
	cfSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer cf-secret-token" {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/zones":
			if r.URL.Query().Get("name") == "example.com" {
				_ = json.NewEncoder(w).Encode(map[string]any{
					"success": true,
					"result":  []map[string]string{{"id": "zone-42", "name": "example.com"}},
				})
				return
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"success": true, "result": []any{}})
		case r.Method == http.MethodPost && r.URL.Path == "/zones/zone-42/dns_records":
			var body struct {
				Type    string `json:"type"`
				Name    string `json:"name"`
				Content string `json:"content"`
			}
			_ = json.NewDecoder(r.Body).Decode(&body)
			mu.Lock()
			records[body.Name] = body.Content
			mu.Unlock()
			_ = json.NewEncoder(w).Encode(map[string]any{"success": true, "result": map[string]string{"id": "rec-99"}})
		case r.Method == http.MethodDelete && r.URL.Path == "/zones/zone-42/dns_records/rec-99":
			mu.Lock()
			deleted = true
			mu.Unlock()
			_ = json.NewEncoder(w).Encode(map[string]any{"success": true})
		default:
			http.NotFound(w, r)
		}
	}))
	defer cfSrv.Close()

	fa := newFakeACMEServer(t, func() time.Time { return now }, 90*24*time.Hour, func(chalType, token string) error {
		if chalType != "dns-01" {
			return fmt.Errorf("unexpected chal type %s", chalType)
		}
		mu.Lock()
		val := records["_acme-challenge.example.com"]
		mu.Unlock()
		if val == "" {
			return fmt.Errorf("TXT record _acme-challenge.example.com not present")
		}
		return nil
	})

	mgr := New(Options{
		Dir:          t.TempDir(),
		DirectoryURL: fa.srv.URL + "/directory",
		DNSWait:      -1,
		Now:          func() time.Time { return now },
	})

	res, err := mgr.Ensure(context.Background(), Request{
		Mode:     "dns",
		Domain:   "*.example.com",
		Provider: "cloudflare",
		DNSEnv: map[string]string{
			"CF_DNS_API_TOKEN": "cf-secret-token",
			"CF_API_BASE_URL":  cfSrv.URL,
		},
	})
	if err != nil {
		t.Fatalf("DNS-01 wildcard Ensure failed: %v", err)
	}
	if !res.Issued {
		t.Fatal("expected wildcard cert issued")
	}
	mu.Lock()
	wasDeleted := deleted
	mu.Unlock()
	if !wasDeleted {
		t.Fatal("expected Cloudflare TXT record to be cleaned up after challenge")
	}
	if _, err := tls.LoadX509KeyPair(res.CertFile, res.KeyFile); err != nil {
		t.Fatalf("wildcard keypair invalid: %v", err)
	}
}

func TestEnsureDNS01HTTPReqWebhook(t *testing.T) {
	now := time.Date(2026, 12, 10, 12, 0, 0, 0, time.UTC)
	var presented, cleaned atomic.Bool

	hookSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		u, p, ok := r.BasicAuth()
		if !ok || u != "bot" || p != "pass" {
			http.Error(w, "auth", http.StatusUnauthorized)
			return
		}
		var body struct {
			FQDN  string `json:"fqdn"`
			Value string `json:"value"`
		}
		_ = json.NewDecoder(r.Body).Decode(&body)
		if body.FQDN != "_acme-challenge.sub.example.com." || body.Value == "" {
			http.Error(w, "bad body", http.StatusBadRequest)
			return
		}
		switch r.URL.Path {
		case "/present":
			presented.Store(true)
		case "/cleanup":
			cleaned.Store(true)
		default:
			http.NotFound(w, r)
			return
		}
		w.WriteHeader(http.StatusOK)
	}))
	defer hookSrv.Close()

	fa := newFakeACMEServer(t, func() time.Time { return now }, 90*24*time.Hour, func(chalType, token string) error {
		if !presented.Load() {
			return fmt.Errorf("webhook present not called")
		}
		return nil
	})

	mgr := New(Options{
		Dir:          t.TempDir(),
		DirectoryURL: fa.srv.URL + "/directory",
		DNSWait:      -1,
		Now:          func() time.Time { return now },
	})

	res, err := mgr.Ensure(context.Background(), Request{
		Mode:     "dns-01",
		Domain:   "sub.example.com",
		Provider: "httpreq",
		DNSEnv: map[string]string{
			"HTTPREQ_ENDPOINT": hookSrv.URL,
			"HTTPREQ_USERNAME": "bot",
			"HTTPREQ_PASSWORD": "pass",
		},
	})
	if err != nil {
		t.Fatalf("httpreq Ensure failed: %v", err)
	}
	if !res.Issued || !presented.Load() || !cleaned.Load() {
		t.Fatalf("unexpected state: issued=%v presented=%v cleaned=%v", res.Issued, presented.Load(), cleaned.Load())
	}
}

func TestEnsureSelfSignedAndValidation(t *testing.T) {
	mgr := New(Options{Dir: t.TempDir()})

	res, err := mgr.Ensure(context.Background(), Request{Mode: "self", Domain: "internal.example.com"})
	if err != nil {
		t.Fatalf("self-signed Ensure failed: %v", err)
	}
	if !res.Issued || filepath.Base(res.CertFile) != "fullchain.pem" {
		t.Fatalf("unexpected self-signed result: %+v", res)
	}

	// 泛域名不能用 HTTP-01
	if _, err := mgr.Ensure(context.Background(), Request{Mode: "http", Domain: "*.example.com"}); err == nil {
		t.Fatal("expected wildcard HTTP-01 to be rejected")
	}
	// 非法路径穿越域名必须被拒绝
	if _, err := mgr.Ensure(context.Background(), Request{Mode: "http", Domain: "../etc/passwd"}); err == nil {
		t.Fatal("expected path traversal domain to be rejected")
	}
}

func TestFromNode(t *testing.T) {
	// REALITY 节点不走 certmgr
	if _, ok := FromNode(&panel.NodeConfig{
		Protocol:   "vless",
		TLS:        panel.SecurityReality,
		CertConfig: &panel.CertConfig{CertMode: "http", Domain: "a.example.com"},
	}); ok {
		t.Fatal("REALITY node should not be managed by certmgr")
	}

	// VLESS + TLS + http-01
	req, ok := FromNode(&panel.NodeConfig{
		Protocol:   "vless",
		TLS:        panel.SecurityTLS,
		CertConfig: &panel.CertConfig{CertMode: "http", Domain: "tls.example.com", Email: "a@b.com"},
	})
	if !ok || req.Mode != ModeHTTP01 || req.Domain != "tls.example.com" {
		t.Fatalf("unexpected FromNode for VLESS+TLS: ok=%v req=%+v", ok, req)
	}

	// sing-box AnyTLS / Hysteria2 即使 TLS==0 也需要 TLS 证书
	req2, ok := FromNode(&panel.NodeConfig{
		Protocol:   "hysteria2",
		TLS:        0,
		ServerName: "hy2.example.com",
		CertConfig: &panel.CertConfig{Mode: "dns", Provider: "cloudflare", DNSEnv: map[string]string{"CF_DNS_API_TOKEN": "t"}},
	})
	if !ok || req2.Mode != ModeDNS01 || req2.Domain != "hy2.example.com" || req2.Provider != "cloudflare" {
		t.Fatalf("unexpected FromNode for hysteria2: ok=%v req=%+v", ok, req2)
	}

	// file 模式不接管
	if _, ok := FromNode(&panel.NodeConfig{
		Protocol:   "trojan",
		TLS:        panel.SecurityTLS,
		CertConfig: &panel.CertConfig{CertMode: "file", CertFile: "/a.pem", KeyFile: "/a.key"},
	}); ok {
		t.Fatal("file mode should not be managed by certmgr")
	}
}
