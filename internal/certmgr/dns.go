package certmgr

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"strings"
	"sync"
)

// DNSProvider 抽象 ACME DNS-01 挑战的 TXT 记录写入与清理。
type DNSProvider interface {
	Present(ctx context.Context, fqdn, value string) error
	CleanUp(ctx context.Context, fqdn, value string) error
}

func newDNSProvider(name string, env map[string]string, httpClient *http.Client) (DNSProvider, error) {
	if httpClient == nil {
		httpClient = &http.Client{}
	}
	switch strings.ToLower(strings.TrimSpace(name)) {
	case "cloudflare", "cf":
		return newCloudflareProvider(env, httpClient, "")
	case "httpreq", "webhook":
		return newHTTPReqProvider(env, httpClient)
	case "":
		return nil, fmt.Errorf("certmgr: dns-01 模式缺少 provider（支持 cloudflare / httpreq）")
	default:
		return nil, fmt.Errorf("certmgr: 不支持的 dns-01 provider %q（内置支持 cloudflare / httpreq）", name)
	}
}

func lookupDNSEnv(env map[string]string, keys ...string) string {
	for _, k := range keys {
		if env != nil {
			if v := strings.TrimSpace(env[k]); v != "" {
				return v
			}
			// 兼容面板表单里大小写不一致的键名
			for ek, ev := range env {
				if strings.EqualFold(strings.TrimSpace(ek), k) && strings.TrimSpace(ev) != "" {
					return strings.TrimSpace(ev)
				}
			}
		}
		if v := strings.TrimSpace(os.Getenv(k)); v != "" {
			return v
		}
	}
	return ""
}

// ---------------------------------------------------------------- Cloudflare DNS-01

const defaultCloudflareAPI = "https://api.cloudflare.com/client/v4"

type cloudflareProvider struct {
	apiBase   string
	token     string
	zoneToken string
	email     string
	apiKey    string
	client    *http.Client

	mu      sync.Mutex
	records map[string]cfRecordRef // fqdn|value -> {zoneID, recordID}
}

type cfRecordRef struct {
	zoneID   string
	recordID string
}

func newCloudflareProvider(env map[string]string, client *http.Client, apiBase string) (*cloudflareProvider, error) {
	token := lookupDNSEnv(env, "CF_DNS_API_TOKEN", "CLOUDFLARE_DNS_API_TOKEN", "CF_API_TOKEN")
	zoneToken := lookupDNSEnv(env, "CF_ZONE_API_TOKEN", "CLOUDFLARE_ZONE_API_TOKEN")
	email := lookupDNSEnv(env, "CF_API_EMAIL", "CLOUDFLARE_EMAIL")
	apiKey := lookupDNSEnv(env, "CF_API_KEY", "CLOUDFLARE_API_KEY")
	if token == "" && (email == "" || apiKey == "") {
		return nil, fmt.Errorf("certmgr: cloudflare DNS-01 缺少凭据（请在 dns_env 中提供 CF_DNS_API_TOKEN 或 CF_API_EMAIL + CF_API_KEY）")
	}
	if apiBase == "" {
		apiBase = lookupDNSEnv(env, "CF_API_BASE_URL")
	}
	if apiBase == "" {
		apiBase = defaultCloudflareAPI
	}
	if zoneToken == "" {
		zoneToken = token
	}
	return &cloudflareProvider{
		apiBase:   strings.TrimRight(apiBase, "/"),
		token:     token,
		zoneToken: zoneToken,
		email:     email,
		apiKey:    apiKey,
		client:    client,
		records:   make(map[string]cfRecordRef),
	}, nil
}

func (p *cloudflareProvider) setAuth(req *http.Request, forZone bool) {
	tok := p.token
	if forZone && p.zoneToken != "" {
		tok = p.zoneToken
	}
	if tok != "" {
		req.Header.Set("Authorization", "Bearer "+tok)
		return
	}
	req.Header.Set("X-Auth-Email", p.email)
	req.Header.Set("X-Auth-Key", p.apiKey)
}

func (p *cloudflareProvider) findZoneID(ctx context.Context, fqdn string) (string, error) {
	name := strings.TrimSuffix(strings.TrimSpace(fqdn), ".")
	labels := strings.Split(name, ".")
	for i := 0; i < len(labels)-1; i++ {
		candidate := strings.Join(labels[i:], ".")
		u := fmt.Sprintf("%s/zones?name=%s&status=active", p.apiBase, url.QueryEscape(candidate))
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
		if err != nil {
			return "", err
		}
		p.setAuth(req, true)
		resp, err := p.client.Do(req)
		if err != nil {
			return "", fmt.Errorf("certmgr: cloudflare 查询 zone %s: %w", candidate, err)
		}
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
		_ = resp.Body.Close()
		if resp.StatusCode < 200 || resp.StatusCode >= 300 {
			return "", fmt.Errorf("certmgr: cloudflare 查询 zone %s 返回 HTTP %d", candidate, resp.StatusCode)
		}
		var out struct {
			Success bool `json:"success"`
			Result  []struct {
				ID   string `json:"id"`
				Name string `json:"name"`
			} `json:"result"`
		}
		if err := json.Unmarshal(body, &out); err != nil {
			return "", fmt.Errorf("certmgr: cloudflare 解析 zone 响应: %w", err)
		}
		if out.Success && len(out.Result) > 0 && out.Result[0].ID != "" {
			return out.Result[0].ID, nil
		}
	}
	return "", fmt.Errorf("certmgr: cloudflare 未找到匹配 %s 的有效 Zone", name)
}

func (p *cloudflareProvider) Present(ctx context.Context, fqdn, value string) error {
	zoneID, err := p.findZoneID(ctx, fqdn)
	if err != nil {
		return err
	}
	recName := strings.TrimSuffix(strings.TrimSpace(fqdn), ".")
	payload, err := json.Marshal(map[string]any{
		"type":    "TXT",
		"name":    recName,
		"content": value,
		"ttl":     120,
	})
	if err != nil {
		return err
	}
	u := fmt.Sprintf("%s/zones/%s/dns_records", p.apiBase, url.PathEscape(zoneID))
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, u, bytes.NewReader(payload))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	p.setAuth(req, false)

	resp, err := p.client.Do(req)
	if err != nil {
		return fmt.Errorf("certmgr: cloudflare 创建 TXT 记录失败: %w", err)
	}
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	_ = resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return fmt.Errorf("certmgr: cloudflare 创建 TXT 记录返回 HTTP %d", resp.StatusCode)
	}
	var out struct {
		Success bool `json:"success"`
		Result  struct {
			ID string `json:"id"`
		} `json:"result"`
	}
	if err := json.Unmarshal(body, &out); err != nil || !out.Success || out.Result.ID == "" {
		return fmt.Errorf("certmgr: cloudflare 创建 TXT 记录未返回有效 ID")
	}

	p.mu.Lock()
	p.records[recName+"|"+value] = cfRecordRef{zoneID: zoneID, recordID: out.Result.ID}
	p.mu.Unlock()
	return nil
}

func (p *cloudflareProvider) CleanUp(ctx context.Context, fqdn, value string) error {
	recName := strings.TrimSuffix(strings.TrimSpace(fqdn), ".")
	key := recName + "|" + value
	p.mu.Lock()
	ref, ok := p.records[key]
	delete(p.records, key)
	p.mu.Unlock()
	if !ok {
		return nil
	}
	u := fmt.Sprintf("%s/zones/%s/dns_records/%s", p.apiBase, url.PathEscape(ref.zoneID), url.PathEscape(ref.recordID))
	req, err := http.NewRequestWithContext(ctx, http.MethodDelete, u, nil)
	if err != nil {
		return err
	}
	p.setAuth(req, false)
	resp, err := p.client.Do(req)
	if err != nil {
		return fmt.Errorf("certmgr: cloudflare 清理 TXT 记录失败: %w", err)
	}
	_ = resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return fmt.Errorf("certmgr: cloudflare 清理 TXT 记录返回 HTTP %d", resp.StatusCode)
	}
	return nil
}

// ---------------------------------------------------------------- Generic httpreq DNS-01 Webhook

// httpreqProvider 兼容 lego httpreq 协议（POST <endpoint>/present 与 /cleanup，
// JSON {"fqdn":"_acme-challenge.example.com.","value":"..."}），方便对接任意自定义 DNS 服务商。
type httpreqProvider struct {
	endpoint string
	username string
	password string
	client   *http.Client
}

func newHTTPReqProvider(env map[string]string, client *http.Client) (*httpreqProvider, error) {
	ep := lookupDNSEnv(env, "HTTPREQ_ENDPOINT")
	if ep == "" {
		return nil, fmt.Errorf("certmgr: httpreq DNS-01 缺少 HTTPREQ_ENDPOINT")
	}
	u, err := url.Parse(ep)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return nil, fmt.Errorf("certmgr: 非法的 HTTPREQ_ENDPOINT %q", ep)
	}
	return &httpreqProvider{
		endpoint: strings.TrimRight(ep, "/"),
		username: lookupDNSEnv(env, "HTTPREQ_USERNAME"),
		password: lookupDNSEnv(env, "HTTPREQ_PASSWORD"),
		client:   client,
	}, nil
}

func (p *httpreqProvider) call(ctx context.Context, action, fqdn, value string) error {
	payload, err := json.Marshal(map[string]string{
		"fqdn":  fqdn,
		"value": value,
	})
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, p.endpoint+"/"+action, bytes.NewReader(payload))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	if p.username != "" || p.password != "" {
		req.SetBasicAuth(p.username, p.password)
	}
	resp, err := p.client.Do(req)
	if err != nil {
		return fmt.Errorf("certmgr: httpreq %s 失败: %w", action, err)
	}
	_ = resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return fmt.Errorf("certmgr: httpreq %s 返回 HTTP %d", action, resp.StatusCode)
	}
	return nil
}

func (p *httpreqProvider) Present(ctx context.Context, fqdn, value string) error {
	return p.call(ctx, "present", fqdn, value)
}

func (p *httpreqProvider) CleanUp(ctx context.Context, fqdn, value string) error {
	return p.call(ctx, "cleanup", fqdn, value)
}
