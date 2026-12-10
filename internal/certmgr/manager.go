// Package certmgr 实现面向非 REALITY TLS 节点（VLESS+TLS+xhttp / Trojan / AnyTLS / TUIC / Hysteria2）
// 的自动证书签发与到期续期，直接复用已引入的 golang.org/x/crypto/acme，零额外第三方云 SDK 依赖。
//
// 支持的模式（对齐 Xboard 面板 cert_config.cert_mode / mode）：
//   - http / http-01 / http01：ACME v2 HTTP-01（仅在校验窗口期临时监听配置端口，完成后立即关闭）
//   - dns / dns-01 / dns01：ACME v2 DNS-01（内置 Cloudflare API 与通用 httpreq webhook，支持泛域名）
//   - self / self-signed：生成本地 ECDSA P-256 自签证书（内网/测试场景）
//   - file / none / 空：透传已有文件路径，不接管
package certmgr

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/hex"
	"encoding/pem"
	"errors"
	"fmt"
	"log/slog"
	"math/big"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/xboard-ng/xboard-core/internal/panel"
	"golang.org/x/crypto/acme"
)

const (
	ModeHTTP01     = "http"
	ModeDNS01      = "dns"
	ModeSelfSigned = "self"
)

// Options 控制证书管理器存储目录、ACME 目录与续期窗口。
type Options struct {
	Dir          string
	Email        string
	DirectoryURL string
	HTTPListen   string
	RenewBefore  time.Duration
	DNSWait      time.Duration // DNS-01 写入 TXT 后的传播等待（默认 10s，测试可设为 0）
	HTTPClient   *http.Client
	Now          func() time.Time

	// dnsProviderOverride 仅用于单元测试注入假 DNS 提供商。
	dnsProviderOverride DNSProvider
	// onHTTPListen 仅用于单元测试获取临时 :0 监听的真实地址。
	onHTTPListen func(addr string)
}

// Request 描述单个节点的托管证书需求。
type Request struct {
	Mode     string
	Domain   string
	Email    string
	Provider string
	DNSEnv   map[string]string
	CertFile string
	KeyFile  string
}

// Result 是 Ensure 成功后的落盘证书路径与过期时间。
type Result struct {
	CertFile string
	KeyFile  string
	NotAfter time.Time
	Issued   bool
}

// Manager 管理节点的 ACME 账户密钥、证书落盘、单域名并发互斥与到期判断。
type Manager struct {
	opts Options

	mu      sync.Mutex
	domLock map[string]*sync.Mutex
}

func New(opts Options) *Manager {
	if strings.TrimSpace(opts.Dir) == "" {
		opts.Dir = "run/certs"
	}
	if strings.TrimSpace(opts.HTTPListen) == "" {
		opts.HTTPListen = ":80"
	}
	if opts.RenewBefore <= 0 {
		opts.RenewBefore = 30 * 24 * time.Hour
	}
	if opts.DNSWait == 0 {
		opts.DNSWait = 10 * time.Second
	} else if opts.DNSWait < 0 {
		opts.DNSWait = 0
	}
	if opts.Now == nil {
		opts.Now = time.Now
	}
	if opts.HTTPClient == nil {
		opts.HTTPClient = &http.Client{Timeout: 30 * time.Second}
	}
	return &Manager{
		opts:    opts,
		domLock: make(map[string]*sync.Mutex),
	}
}

// FromNode 判断面板下发的节点是否需要由 certmgr 托管自动签发/续期证书。
// 返回 false 表示不托管（例如 REALITY 节点或纯 file 模式）。
func FromNode(node *panel.NodeConfig) (*Request, bool) {
	if node == nil {
		return nil, false
	}
	needsTLS := node.TLS == panel.SecurityTLS
	switch strings.ToLower(strings.TrimSpace(node.Protocol)) {
	case "anytls", "tuic", "hysteria", "hysteria2", "hy2":
		needsTLS = true
	}
	if !needsTLS {
		return nil, false
	}

	ts, _ := node.TLSCfg()
	mode := ""
	if node.CertConfig != nil {
		mode = node.CertConfig.EffectiveMode()
	}
	if mode == "" && ts != nil {
		mode = ts.CertMode
	}

	normMode := normalizeMode(mode)
	if normMode == "" {
		return nil, false
	}

	req := &Request{Mode: normMode}
	if node.CertConfig != nil {
		req.Domain = strings.TrimSpace(node.CertConfig.Domain)
		req.Email = strings.TrimSpace(node.CertConfig.Email)
		req.Provider = strings.TrimSpace(node.CertConfig.Provider)
		req.CertFile = strings.TrimSpace(node.CertConfig.CertFile)
		req.KeyFile = strings.TrimSpace(node.CertConfig.KeyFile)
		if len(node.CertConfig.DNSEnv) > 0 {
			req.DNSEnv = make(map[string]string, len(node.CertConfig.DNSEnv))
			for k, v := range node.CertConfig.DNSEnv {
				req.DNSEnv[k] = v
			}
		}
	}
	if ts != nil {
		if req.Domain == "" {
			req.Domain = strings.TrimSpace(ts.ServerName)
		}
		if req.Domain == "" && len(ts.ServerNames) > 0 {
			req.Domain = strings.TrimSpace(ts.ServerNames[0])
		}
		if req.Provider == "" {
			req.Provider = strings.TrimSpace(ts.Provider)
		}
		if req.CertFile == "" {
			req.CertFile = strings.TrimSpace(ts.CertFile)
		}
		if req.KeyFile == "" {
			req.KeyFile = strings.TrimSpace(ts.KeyFile)
		}
		if len(req.DNSEnv) == 0 && len(ts.DNSEnv) > 0 {
			req.DNSEnv = make(map[string]string, len(ts.DNSEnv))
			for k, v := range ts.DNSEnv {
				req.DNSEnv[k] = v
			}
		}
	}
	if req.Domain == "" {
		req.Domain = strings.TrimSpace(node.ServerName)
	}
	return req, true
}

func normalizeMode(raw string) string {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "http", "http-01", "http01":
		return ModeHTTP01
	case "dns", "dns-01", "dns01":
		return ModeDNS01
	case "self", "self-signed", "selfsigned":
		return ModeSelfSigned
	default:
		return ""
	}
}

// Ensure 确保目标域名拥有未临近过期的有效证书；若已存在且有效则直接复用，否则自动签发并原子落盘。
func (m *Manager) Ensure(ctx context.Context, req Request) (*Result, error) {
	mode := normalizeMode(req.Mode)
	if mode == "" {
		return nil, fmt.Errorf("certmgr: 不支持的证书模式 %q", req.Mode)
	}
	domain, err := sanitizeDomain(req.Domain)
	if err != nil {
		return nil, err
	}
	if mode == ModeHTTP01 && strings.HasPrefix(domain, "*.") {
		return nil, fmt.Errorf("certmgr: 泛域名 %q 不支持 HTTP-01，请改用 DNS-01 模式", domain)
	}

	certFile, keyFile := m.resolvePaths(domain, req.CertFile, req.KeyFile)

	mu := m.domainLock(domain)
	mu.Lock()
	defer mu.Unlock()

	if notAfter, ok := m.inspectValid(certFile, keyFile, domain); ok {
		return &Result{CertFile: certFile, KeyFile: keyFile, NotAfter: notAfter, Issued: false}, nil
	}

	if mode == ModeSelfSigned {
		notAfter, err := m.issueSelfSigned(domain, certFile, keyFile)
		if err != nil {
			return nil, err
		}
		return &Result{CertFile: certFile, KeyFile: keyFile, NotAfter: notAfter, Issued: true}, nil
	}

	email := strings.TrimSpace(req.Email)
	if email == "" {
		email = strings.TrimSpace(m.opts.Email)
	}
	notAfter, err := m.issueACME(ctx, mode, domain, email, req.Provider, req.DNSEnv, certFile, keyFile)
	if err != nil {
		return nil, err
	}
	return &Result{CertFile: certFile, KeyFile: keyFile, NotAfter: notAfter, Issued: true}, nil
}

// NeedsRenewal 检查落盘证书是否缺失、无法匹配域名或已进入到期续期窗口。
func (m *Manager) NeedsRenewal(certFile, keyFile, domain string) (bool, time.Time) {
	if certFile == "" || keyFile == "" || domain == "" {
		return true, time.Time{}
	}
	notAfter, ok := m.inspectValid(certFile, keyFile, domain)
	return !ok, notAfter
}

func (m *Manager) domainLock(domain string) *sync.Mutex {
	m.mu.Lock()
	defer m.mu.Unlock()
	if l, ok := m.domLock[domain]; ok {
		return l
	}
	l := &sync.Mutex{}
	m.domLock[domain] = l
	return l
}

func (m *Manager) resolvePaths(domain, explicitCert, explicitKey string) (string, string) {
	if explicitCert != "" && explicitKey != "" {
		return explicitCert, explicitKey
	}
	safeDir := strings.ReplaceAll(domain, "*", "_wildcard_")
	base := filepath.Join(m.opts.Dir, safeDir)
	return filepath.Join(base, "fullchain.pem"), filepath.Join(base, "privkey.pem")
}

func (m *Manager) inspectValid(certFile, keyFile, domain string) (time.Time, bool) {
	pair, err := tls.LoadX509KeyPair(certFile, keyFile)
	if err != nil || len(pair.Certificate) == 0 {
		return time.Time{}, false
	}
	leaf, err := x509.ParseCertificate(pair.Certificate[0])
	if err != nil {
		return time.Time{}, false
	}
	hostCheck := domain
	if strings.HasPrefix(domain, "*.") {
		hostCheck = "a." + strings.TrimPrefix(domain, "*.")
	}
	if err := leaf.VerifyHostname(hostCheck); err != nil {
		return leaf.NotAfter, false
	}
	now := m.opts.Now()
	if now.Before(leaf.NotBefore) || !now.Before(leaf.NotAfter.Add(-m.opts.RenewBefore)) {
		return leaf.NotAfter, false
	}
	return leaf.NotAfter, true
}

func (m *Manager) issueSelfSigned(domain, certFile, keyFile string) (time.Time, error) {
	priv, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return time.Time{}, fmt.Errorf("certmgr: generate key: %w", err)
	}
	serialLimit := new(big.Int).Lsh(big.NewInt(1), 128)
	serial, err := rand.Int(rand.Reader, serialLimit)
	if err != nil {
		return time.Time{}, fmt.Errorf("certmgr: serial: %w", err)
	}
	now := m.opts.Now()
	notAfter := now.Add(365 * 24 * time.Hour)
	tpl := &x509.Certificate{
		SerialNumber:          serial,
		Subject:               pkix.Name{CommonName: domain},
		NotBefore:             now.Add(-5 * time.Minute),
		NotAfter:              notAfter,
		KeyUsage:              x509.KeyUsageDigitalSignature | x509.KeyUsageKeyEncipherment,
		ExtKeyUsage:           []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
		BasicConstraintsValid: true,
		DNSNames:              []string{domain},
	}
	der, err := x509.CreateCertificate(rand.Reader, tpl, tpl, &priv.PublicKey, priv)
	if err != nil {
		return time.Time{}, fmt.Errorf("certmgr: create self-signed cert: %w", err)
	}
	if err := writeCertAndKey([][]byte{der}, priv, certFile, keyFile); err != nil {
		return time.Time{}, err
	}
	slog.Info("certmgr: self-signed certificate issued", "domain", domain, "cert", certFile, "not_after", notAfter.Format(time.RFC3339))
	return notAfter, nil
}

func (m *Manager) issueACME(ctx context.Context, mode, domain, email, providerName string, dnsEnv map[string]string, certFile, keyFile string) (time.Time, error) {
	acctKey, err := m.loadOrCreateAccountKey()
	if err != nil {
		return time.Time{}, err
	}
	dirURL := strings.TrimSpace(m.opts.DirectoryURL)
	if dirURL == "" {
		dirURL = acme.LetsEncryptURL
	}
	client := &acme.Client{
		Key:          acctKey,
		DirectoryURL: dirURL,
		HTTPClient:   m.opts.HTTPClient,
		UserAgent:    "xboard-core",
	}

	acct := &acme.Account{}
	if email != "" {
		acct.Contact = []string{"mailto:" + email}
	}
	if _, err := client.Register(ctx, acct, acme.AcceptTOS); err != nil && !errors.Is(err, acme.ErrAccountAlreadyExists) {
		return time.Time{}, fmt.Errorf("certmgr: ACME 账户注册失败: %w", err)
	}

	order, err := client.AuthorizeOrder(ctx, acme.DomainIDs(domain))
	if err != nil {
		return time.Time{}, fmt.Errorf("certmgr: 创建 ACME 订单失败 (%s): %w", domain, err)
	}

	for _, authzURL := range order.AuthzURLs {
		authz, err := client.GetAuthorization(ctx, authzURL)
		if err != nil {
			return time.Time{}, fmt.Errorf("certmgr: 获取 ACME 授权失败: %w", err)
		}
		if authz.Status == acme.StatusValid {
			continue
		}
		switch mode {
		case ModeHTTP01:
			if err := m.solveHTTP01(ctx, client, authz); err != nil {
				return time.Time{}, err
			}
		case ModeDNS01:
			if err := m.solveDNS01(ctx, client, authz, domain, providerName, dnsEnv); err != nil {
				return time.Time{}, err
			}
		default:
			return time.Time{}, fmt.Errorf("certmgr: 未知 ACME 模式 %q", mode)
		}
	}

	order, err = client.WaitOrder(ctx, order.URI)
	if err != nil {
		return time.Time{}, fmt.Errorf("certmgr: 等待 ACME 订单就绪失败: %w", err)
	}

	leafKey, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return time.Time{}, fmt.Errorf("certmgr: 生成证书私钥失败: %w", err)
	}
	csr, err := x509.CreateCertificateRequest(rand.Reader, &x509.CertificateRequest{
		Subject:  pkix.Name{CommonName: domain},
		DNSNames: []string{domain},
	}, leafKey)
	if err != nil {
		return time.Time{}, fmt.Errorf("certmgr: 生成 CSR 失败: %w", err)
	}

	derChain, _, err := client.CreateOrderCert(ctx, order.FinalizeURL, csr, true)
	if err != nil {
		return time.Time{}, fmt.Errorf("certmgr: 签发证书失败 (%s): %w", domain, err)
	}
	if len(derChain) == 0 {
		return time.Time{}, fmt.Errorf("certmgr: CA 返回空证书链")
	}
	leaf, err := x509.ParseCertificate(derChain[0])
	if err != nil {
		return time.Time{}, fmt.Errorf("certmgr: 解析签发证书失败: %w", err)
	}
	if err := writeCertAndKey(derChain, leafKey, certFile, keyFile); err != nil {
		return time.Time{}, err
	}
	slog.Info("certmgr: ACME certificate issued",
		"mode", mode, "domain", domain, "cert", certFile, "not_after", leaf.NotAfter.Format(time.RFC3339))
	return leaf.NotAfter, nil
}

func (m *Manager) solveHTTP01(ctx context.Context, client *acme.Client, authz *acme.Authorization) error {
	var chal *acme.Challenge
	for _, c := range authz.Challenges {
		if c.Type == "http-01" {
			chal = c
			break
		}
	}
	if chal == nil {
		return fmt.Errorf("certmgr: CA 未提供 http-01 挑战")
	}
	keyAuth, err := client.HTTP01ChallengeResponse(chal.Token)
	if err != nil {
		return fmt.Errorf("certmgr: 生成 http-01 响应失败: %w", err)
	}
	chalPath := client.HTTP01ChallengePath(chal.Token)

	ln, err := net.Listen("tcp", m.opts.HTTPListen)
	if err != nil {
		return fmt.Errorf("certmgr: 监听 HTTP-01 地址 %s 失败（请确认 80 端口未被占用或改用 DNS-01）: %w", m.opts.HTTPListen, err)
	}
	if m.opts.onHTTPListen != nil {
		m.opts.onHTTPListen(ln.Addr().String())
	}

	mux := http.NewServeMux()
	mux.HandleFunc(chalPath, func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			w.WriteHeader(http.StatusMethodNotAllowed)
			return
		}
		w.Header().Set("Content-Type", "text/plain")
		_, _ = w.Write([]byte(keyAuth))
	})
	srv := &http.Server{
		Handler:           mux,
		ReadHeaderTimeout: 5 * time.Second,
	}
	go func() {
		_ = srv.Serve(ln)
	}()
	defer func() {
		sctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		_ = srv.Shutdown(sctx)
		cancel()
	}()

	if _, err := client.Accept(ctx, chal); err != nil {
		return fmt.Errorf("certmgr: 提交 http-01 挑战失败: %w", err)
	}
	if _, err := client.WaitAuthorization(ctx, authz.URI); err != nil {
		return fmt.Errorf("certmgr: http-01 校验失败: %w", err)
	}
	return nil
}

func (m *Manager) solveDNS01(ctx context.Context, client *acme.Client, authz *acme.Authorization, domain, providerName string, dnsEnv map[string]string) error {
	var chal *acme.Challenge
	for _, c := range authz.Challenges {
		if c.Type == "dns-01" {
			chal = c
			break
		}
	}
	if chal == nil {
		return fmt.Errorf("certmgr: CA 未提供 dns-01 挑战")
	}
	prov := m.opts.dnsProviderOverride
	if prov == nil {
		var err error
		prov, err = newDNSProvider(providerName, dnsEnv, m.opts.HTTPClient)
		if err != nil {
			return err
		}
	}
	txtVal, err := client.DNS01ChallengeRecord(chal.Token)
	if err != nil {
		return fmt.Errorf("certmgr: 生成 dns-01 记录值失败: %w", err)
	}
	fqdn := "_acme-challenge." + strings.TrimPrefix(domain, "*.") + "."

	if err := prov.Present(ctx, fqdn, txtVal); err != nil {
		return err
	}
	defer func() {
		cctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		if cerr := prov.CleanUp(cctx, fqdn, txtVal); cerr != nil {
			slog.Warn("certmgr: DNS-01 cleanup failed", "fqdn", fqdn, "err", cerr)
		}
		cancel()
	}()

	wait := m.opts.DNSWait
	if wait > 0 {
		t := time.NewTimer(wait)
		select {
		case <-ctx.Done():
			t.Stop()
			return ctx.Err()
		case <-t.C:
		}
	}

	if _, err := client.Accept(ctx, chal); err != nil {
		return fmt.Errorf("certmgr: 提交 dns-01 挑战失败: %w", err)
	}
	if _, err := client.WaitAuthorization(ctx, authz.URI); err != nil {
		return fmt.Errorf("certmgr: dns-01 校验失败: %w", err)
	}
	return nil
}

func (m *Manager) loadOrCreateAccountKey() (*ecdsa.PrivateKey, error) {
	if err := os.MkdirAll(m.opts.Dir, 0o700); err != nil {
		return nil, fmt.Errorf("certmgr: 创建证书目录失败: %w", err)
	}
	dirURL := strings.TrimSpace(m.opts.DirectoryURL)
	if dirURL == "" {
		dirURL = acme.LetsEncryptURL
	}
	sum := sha256.Sum256([]byte(dirURL))
	keyPath := filepath.Join(m.opts.Dir, "account-"+hex.EncodeToString(sum[:6])+".key")

	if data, err := os.ReadFile(keyPath); err == nil {
		if blk, _ := pem.Decode(data); blk != nil {
			if k, err := x509.ParseECPrivateKey(blk.Bytes); err == nil {
				return k, nil
			}
			if raw, err := x509.ParsePKCS8PrivateKey(blk.Bytes); err == nil {
				if k, ok := raw.(*ecdsa.PrivateKey); ok {
					return k, nil
				}
			}
		}
	}

	k, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return nil, fmt.Errorf("certmgr: 生成 ACME 账户密钥失败: %w", err)
	}
	der, err := x509.MarshalPKCS8PrivateKey(k)
	if err != nil {
		return nil, err
	}
	pemBytes := pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: der})
	if err := writeFileAtomic(keyPath, pemBytes, 0o600); err != nil {
		return nil, fmt.Errorf("certmgr: 保存 ACME 账户密钥失败: %w", err)
	}
	return k, nil
}

func writeCertAndKey(derChain [][]byte, key *ecdsa.PrivateKey, certFile, keyFile string) error {
	var certPEM []byte
	for _, der := range derChain {
		certPEM = append(certPEM, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})...)
	}
	keyDER, err := x509.MarshalPKCS8PrivateKey(key)
	if err != nil {
		return fmt.Errorf("certmgr: 编码私钥失败: %w", err)
	}
	keyPEM := pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: keyDER})

	if err := writeFileAtomic(keyFile, keyPEM, 0o600); err != nil {
		return fmt.Errorf("certmgr: 写入私钥失败: %w", err)
	}
	if err := writeFileAtomic(certFile, certPEM, 0o644); err != nil {
		return fmt.Errorf("certmgr: 写入证书链失败: %w", err)
	}
	return nil
}

func writeFileAtomic(path string, data []byte, perm os.FileMode) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, ".tmp-cert-*")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	ok := false
	defer func() {
		if !ok {
			_ = os.Remove(tmpName)
		}
	}()
	if err := tmp.Chmod(perm); err != nil {
		_ = tmp.Close()
		return err
	}
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Rename(tmpName, path); err != nil {
		return err
	}
	ok = true
	return nil
}

func sanitizeDomain(raw string) (string, error) {
	d := strings.ToLower(strings.TrimSpace(raw))
	d = strings.TrimSuffix(d, ".")
	if d == "" {
		return "", fmt.Errorf("certmgr: 缺少证书域名（cert_config.domain 或 tls_settings.server_name）")
	}
	if strings.ContainsAny(d, "/\\ \t\r\n") || strings.Contains(d, "..") {
		return "", fmt.Errorf("certmgr: 非法域名 %q", raw)
	}
	check := strings.TrimPrefix(d, "*.")
	if strings.Contains(check, "*") || !strings.Contains(check, ".") {
		return "", fmt.Errorf("certmgr: 非法域名 %q", raw)
	}
	return d, nil
}
