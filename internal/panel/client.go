package panel

import (
	"bytes"
	"compress/gzip"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/url"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/go-resty/resty/v2"
	"github.com/vmihailenco/msgpack/v5"
)

// Client 实现 Xboard 的**节点侧 V2 契约**，路径与 payload 形状全部对照源码核过：
//
//	GET  /api/v2/server/config    -> 扁平 NodeConfig（+ 顶层 base_config），ETag/304
//	GET  /api/v2/server/user      -> {"users":[...]}，支持 X-Response-Format: msgpack
//	POST /api/v2/server/report    -> traffic/alive/online/status/metrics 五合一的合并上报
//	GET  /api/v2/server/handshake -> {"websocket":{"enabled":true,"ws_url":"wss://..."}}
//
// 鉴权：query `token` + `node_id`（middleware ServerV2.php）。面板忽略 node_type，我们不发。
// 机器模式：query `machine_id` + `token`，此时节点列表由 handshake 下发（M2 里程碑实现）。
// ClientMeta 描述当前节点进程上报给 AccessAudit 插件的只读运行元信息（通过 HTTP 请求头携带，零额外请求）。
type ClientMeta struct {
	Version    string // e.g. "v0.4.0"
	Kernel     string // e.g. "xray/v26.11.9"
	Protocol   string // e.g. "vless/reality/443"
	UpgradeCap string // "enabled" | "disabled"
}

type Client struct {
	base     string
	token    string
	node     int
	nodeType string
	machid   string
	http     *resty.Client

	kaOnce sync.Once

	mu              sync.RWMutex
	nodeETag        string
	userETag        string
	rulesETag       string
	rulesCache      []string
	desiredVerCache string
	cache           *NodeConfig
	meta            ClientMeta
	lastServerDate  time.Time
}

func New(base string, nodeID int, token string, timeout time.Duration) *Client {
	return NewWithType(base, nodeID, "", token, timeout)
}

// NewWithType 创建支持可选 node_type 的节点客户端。
// 当 nodeType 非空（如 "vless" / "trojan" / "vmess" / "shadowsocks" / "hysteria" / "tuic" / "anytls"）时，
// 自动走 Xboard 的 V1 UniProxy 接口并携带 node_type 参数，绕开官方 ServerV2 按 code 优先匹配导致的跨协议撞号问题。
func NewWithType(base string, nodeID int, nodeType, token string, timeout time.Duration) *Client {
	cli := &Client{
		base:     strings.TrimRight(base, "/"),
		token:    token,
		node:     nodeID,
		nodeType: normalizeNodeType(nodeType),
	}
	c := resty.New().
		SetTimeout(timeout).
		SetRetryCount(2).
		SetLogger(&redactedRestyLogger{client: cli}).
		SetHeader("User-Agent", "xboard-core/0.4 (+https://github.com/uvian/xboard-core)")
	cli.http = c
	return cli
}

// NewMachine 返回机器模式客户端（一个 token 带多个节点；官方 ServerV2 在机器模式下严格按 id 查，不会撞 code）。
func NewMachine(base, machineID string, nodeID int, token string, timeout time.Duration) *Client {
	c := New(base, nodeID, token, timeout)
	c.machid = machineID
	return c
}

func normalizeNodeType(raw string) string {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "":
		return ""
	case "hy2", "hysteria2":
		return "hysteria"
	case "ss", "ss2022":
		return "shadowsocks"
	default:
		return strings.ToLower(strings.TrimSpace(raw))
	}
}

// NodeID 返回该客户端绑定的面板节点 ID。
func (c *Client) NodeID() int { return c.node }

// NodeType 返回客户端显式限定的协议类型（空表示默认走 V2 接口）。
func (c *Client) NodeType() string { return c.nodeType }

// SetMeta 更新随 AccessAudit 请求携带的节点元信息（版本、内核、协议端口、自动升级能力）。
func (c *Client) SetMeta(m ClientMeta) {
	c.mu.Lock()
	c.meta = m
	c.mu.Unlock()
}

// LastServerDate 返回最近一次面板 HTTP 响应的 Date 头时间（用于 -doctor 检查宿主机时钟偏移）。
func (c *Client) LastServerDate() time.Time {
	c.mu.RLock()
	defer c.mu.RUnlock()
	return c.lastServerDate
}

func (c *Client) recordServerDate(r *resty.Response) {
	if r == nil {
		return
	}
	raw := strings.TrimSpace(r.Header().Get("Date"))
	if raw == "" {
		return
	}
	if t, err := http.ParseTime(raw); err == nil {
		c.mu.Lock()
		c.lastServerDate = t
		c.mu.Unlock()
	}
}

func (c *Client) applyMetaHeaders(req *resty.Request) *resty.Request {
	c.mu.RLock()
	m := c.meta
	c.mu.RUnlock()
	if m.Version != "" {
		req = req.SetHeader("X-Xboard-Core-Version", m.Version)
	}
	if m.Kernel != "" {
		req = req.SetHeader("X-Xboard-Core-Kernel", m.Kernel)
	}
	if m.Protocol != "" {
		req = req.SetHeader("X-Xboard-Core-Protocol", m.Protocol)
	}
	if m.UpgradeCap != "" {
		req = req.SetHeader("X-Xboard-Core-Upgrade-Cap", m.UpgradeCap)
	}
	return req
}

// useV1UniProxy 判断是否应使用带 node_type 限定的 V1 UniProxy 节点接口。
func (c *Client) useV1UniProxy() bool {
	return c.machid == "" && c.nodeType != ""
}

func (c *Client) query() map[string]string {
	// 面板 V2 中间件除 handshake 外都要求 node_id；machine_id 只是额外的机器身份。
	// 若显式设置了 node_type，则附加 node_type 让 V1 Server 中间件（及 AccessAudit）按协议精确过滤。
	q := map[string]string{"token": c.token, "node_id": strconv.Itoa(c.node)}
	if c.machid != "" {
		q["machine_id"] = c.machid
	} else if c.nodeType != "" {
		q["node_type"] = c.nodeType
	}
	return q
}

// Tag 是内部分桶键：xray inbound tag、gate 的 tag、日志都用它。
// 面板不下发 tag，用节点 ID 派生即可稳定唯一。
// 面板常挂在 nginx + PHP-FPM 后面，keep-alive 空闲超时后服务端会直接发 RST，
// 客户端复用这条连接就会拿到 "wsarecv: An existing connection was forcibly closed"。
// resty 自带的 RetryCount 只覆盖 5xx 与连接建立失败，不覆盖"连接复用到一半被对端重置"，
// 所以这里显式做一次连接层重试：识别出重置 → 关掉空闲连接 → 后续改走短连接。
func (c *Client) do(ctx context.Context, method, path string, prep func(*resty.Request) *resty.Request) (*resty.Response, error) {
	var lastErr error
	for attempt := 0; attempt < 3; attempt++ {
		req := prep(c.http.R().SetContext(ctx).SetQueryParams(c.query()))
		var r *resty.Response
		if method == http.MethodGet {
			r, lastErr = req.Get(c.base + path)
		} else {
			r, lastErr = req.Post(c.base + path)
		}
		if lastErr == nil {
			c.recordServerDate(r)
			return r, nil
		}
		if !isConnReset(lastErr) {
			return nil, lastErr
		}
		c.disableKeepAlive()
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-time.After(time.Duration(attempt+1) * 150 * time.Millisecond):
		}
	}
	return nil, lastErr
}

// isConnReset 判断是不是"连接层"错误（值得换一条新连接重试），而不是业务层错误。
func isConnReset(err error) bool {
	if err == nil {
		return false
	}
	s := strings.ToLower(err.Error())
	for _, k := range []string{
		"forcibly closed", "wsarecv", "connection reset", "econnreset",
		"server closed idle connection", "unexpected eof", "broken pipe", "eof",
	} {
		if strings.Contains(s, k) {
			return true
		}
	}
	return false
}

// disableKeepAlive 关掉池里的空闲连接，并让后续请求不再复用（幂等）。
func (c *Client) disableKeepAlive() {
	c.kaOnce.Do(func() {
		if tr, ok := c.http.GetClient().Transport.(*http.Transport); ok {
			tr.DisableKeepAlives = true
		}
	})
	c.http.GetClient().CloseIdleConnections()
}

func (c *Client) Tag() string {
	if c.machid != "" {
		if c.node > 0 {
			return "machine-" + c.machid + "-node-" + strconv.Itoa(c.node)
		}
		return "machine-" + c.machid
	}
	return "node-" + strconv.Itoa(c.node)
}

// Config 拉节点配置。第二个返回值表示「配置真的变了」（面板 304 -> false）。
// ETag 命中 304 时返回缓存副本，调用方据此跳过重建内核——这是节点进程最贵的操作。
func (c *Client) Config(ctx context.Context) (*NodeConfig, bool, error) {
	path := "/api/v2/server/config"
	if c.useV1UniProxy() {
		path = "/api/v1/server/UniProxy/config"
	}
	r, err := c.do(ctx, http.MethodGet, path, func(req *resty.Request) *resty.Request {
		return req.SetHeader("If-None-Match", c.etag()).ForceContentType("application/json")
	})
	if err != nil {
		return nil, false, fmt.Errorf("GET config: %w", redact(err))
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	switch r.StatusCode() {
	case http.StatusNotModified:
		if c.cache == nil {
			return nil, false, fmt.Errorf("config: 304 without cache")
		}
		return c.cache, false, nil
	case http.StatusOK:
	default:
		return nil, false, fmt.Errorf("config: status %d body %s", r.StatusCode(), scrub(truncate(r.Body(), 256)))
	}
	var out NodeConfig
	if err := json.Unmarshal(r.Body(), &out); err != nil {
		return nil, false, fmt.Errorf("config: decode: %w", err)
	}
	out.Raw = append(out.Raw[:0], r.Body()...)
	out.Tag = c.Tag()
	c.nodeETag = r.Header().Get("Etag")
	c.cache = &out
	return &out, true, nil
}

// AdoptConfig 把 WS 推送来的 sync.config 载荷解成 NodeConfig，走和 REST 完全相同的
// 归一化（Tag、Raw）。面板推送用的是同一个 buildNodeConfig，所以不需要第二套解析。
func (c *Client) AdoptConfig(raw []byte) (*NodeConfig, error) {
	if len(raw) == 0 {
		return nil, fmt.Errorf("config: 空载荷")
	}
	var out NodeConfig
	if err := json.Unmarshal(raw, &out); err != nil {
		return nil, fmt.Errorf("config: decode push: %w", err)
	}
	out.Raw = append(out.Raw[:0], raw...)
	out.Tag = c.Tag()
	return &out, nil
}

// Users 拉可用用户。返回 nil, nil 表示 304（没变）。
//
// 面板 master 的 user() 直接 response($response)，并不看 X-Response-Format；
// 早期社区后端用的 msgpack 头部在 PHP 侧没有任何读取点。这里发 Accept 而非伪造头，
// 解码仍按响应 Content-Type 分派，将来面板真上 msgpack 也不用改代码。
func (c *Client) Users(ctx context.Context) ([]UserInfo, error) {
	path := "/api/v2/server/user"
	if c.useV1UniProxy() {
		path = "/api/v1/server/UniProxy/user"
	}
	r, err := c.do(ctx, http.MethodGet, path, func(req *resty.Request) *resty.Request {
		return req.SetHeader("If-None-Match", c.etagUser()).
			SetHeader("Accept", "application/x-msgpack, application/json").
			SetDoNotParseResponse(true)
	})
	if err != nil {
		return nil, fmt.Errorf("GET user: %w", redact(err))
	}
	if r.RawResponse == nil {
		return nil, fmt.Errorf("user: empty response")
	}
	defer r.RawResponse.Body.Close()

	switch r.StatusCode() {
	case http.StatusNotModified:
		// 304 响应不带 ETag；这里必须保留旧值，否则下一轮会全量拉取。
		return nil, nil
	case http.StatusOK:
	default:
		return nil, fmt.Errorf("user: status %d", r.StatusCode())
	}

	// 面板只在 Accept 到位时才回 msgpack；这里两种都吃。
	var body UsersResponse
	if strings.Contains(r.Header().Get("Content-Type"), "msgpack") {
		if err := msgpack.NewDecoder(r.RawResponse.Body).Decode(&body); err != nil {
			return nil, fmt.Errorf("user: decode msgpack: %w", err)
		}
	} else if err := json.NewDecoder(r.RawResponse.Body).Decode(&body); err != nil {
		return nil, fmt.Errorf("user: decode json: %w", err)
	}
	// 解码成功后再更新 ETag，避免半截响应毒化 ETag 导致后续 304 漏更用户。
	if et := r.Header().Get("Etag"); et != "" {
		c.mu.Lock()
		c.userETag = et
		c.mu.Unlock()
	}
	return body.Users, nil
}

// Report 发合并上报。空字段会被 omitempty 去掉，面板按 is_array && !empty 逐类处理，
// 所以"只报流量"和"只报状态"都是合法调用——V2 相比 V1 的收益就在这里（一次 RTT）。
// 当显式配置了 node_type（V1 UniProxy 协议限定模式）时，自动拆分为 push / alive / status 三条 V1 请求。
func (c *Client) Report(ctx context.Context, rep *Report) error {
	if rep == nil {
		return nil
	}
	if len(rep.Traffic) == 0 && len(rep.Alive) == 0 && len(rep.Online) == 0 && rep.Status == nil {
		return nil
	}
	if c.useV1UniProxy() {
		return c.reportV1(ctx, rep)
	}
	r, err := c.do(ctx, http.MethodPost, "/api/v2/server/report", func(req *resty.Request) *resty.Request {
		return req.SetBody(rep)
	})
	if err != nil {
		return fmt.Errorf("POST report: %w", redact(err))
	}
	if r.StatusCode() != http.StatusOK {
		return fmt.Errorf("report: status %d body %s", r.StatusCode(), scrub(truncate(r.Body(), 256)))
	}
	return nil
}

func (c *Client) reportV1(ctx context.Context, rep *Report) error {
	// 1) 计费流量优先上报；若失败直接返回错误，触发上层把流量退回累加器（避免丢计费）。
	if len(rep.Traffic) > 0 {
		r, err := c.do(ctx, http.MethodPost, "/api/v1/server/UniProxy/push", func(req *resty.Request) *resty.Request {
			return req.SetBody(rep.Traffic)
		})
		if err != nil {
			return fmt.Errorf("POST v1 push: %w", redact(err))
		}
		if r.StatusCode() != http.StatusOK {
			return fmt.Errorf("v1 push: status %d body %s", r.StatusCode(), scrub(truncate(r.Body(), 256)))
		}
	}
	// 2) 在线设备与负载状态：流量已落库，此处失败仅告警不返回错误，防止上层回滚导致重复计费。
	if len(rep.Alive) > 0 {
		r, err := c.do(ctx, http.MethodPost, "/api/v1/server/UniProxy/alive", func(req *resty.Request) *resty.Request {
			return req.SetBody(rep.Alive)
		})
		if err != nil {
			slog.Warn("panel v1 alive report failed", "err", redact(err))
		} else if r.StatusCode() != http.StatusOK {
			slog.Warn("panel v1 alive report status", "status", r.StatusCode())
		}
	}
	if rep.Status != nil {
		statusBody := map[string]any{
			"cpu":  rep.Status.CPU,
			"mem":  rep.Status.Mem,
			"swap": rep.Status.Swap,
			"disk": rep.Status.Disk,
		}
		r, err := c.do(ctx, http.MethodPost, "/api/v1/server/UniProxy/status", func(req *resty.Request) *resty.Request {
			return req.SetBody(statusBody)
		})
		if err != nil {
			slog.Warn("panel v1 status report failed", "err", redact(err))
		} else if r.StatusCode() != http.StatusOK {
			slog.Warn("panel v1 status report status", "status", r.StatusCode())
		}
	}
	return nil
}

// ErrNotFound 表示面板未安装对应可选插件接口（HTTP 404）。
var ErrNotFound = errors.New("panel endpoint not found (404)")

// ReportAudit 把聚合后的分用户访问审计批次以 gzip JSON 上报给 Xboard AccessAudit 插件。
// 复用现有 query 鉴权（token + node_id / machine_id），零新增密钥。
func (c *Client) ReportAudit(ctx context.Context, reportPath string, records any) error {
	if reportPath == "" {
		reportPath = "/api/v2/plugin/access-audit/report"
	}
	payload, err := json.Marshal(map[string]any{"records": records})
	if err != nil {
		return fmt.Errorf("audit marshal: %w", err)
	}
	var gzBuf bytes.Buffer
	gw := gzip.NewWriter(&gzBuf)
	if _, err := gw.Write(payload); err != nil {
		_ = gw.Close()
		return fmt.Errorf("audit gzip: %w", err)
	}
	if err := gw.Close(); err != nil {
		return fmt.Errorf("audit gzip close: %w", err)
	}
	body := gzBuf.Bytes()

	r, err := c.do(ctx, http.MethodPost, reportPath, func(req *resty.Request) *resty.Request {
		return c.applyMetaHeaders(req).
			SetHeader("Content-Type", "application/json").
			SetHeader("Content-Encoding", "gzip").
			SetBody(body)
	})
	if err != nil {
		return fmt.Errorf("POST audit: %w", redact(err))
	}
	if r.StatusCode() == http.StatusNotFound {
		return ErrNotFound
	}
	if r.StatusCode() < 200 || r.StatusCode() >= 300 {
		return fmt.Errorf("audit report: status %d body %s", r.StatusCode(), scrub(truncate(r.Body(), 256)))
	}
	return nil
}

// AuditRulesResult 包含主动封禁规则列表及面板下发的可选目标升级版本。
type AuditRulesResult struct {
	Rules          []string
	DesiredVersion string
	Changed        bool
}

// AuditRules 从 Xboard AccessAudit 插件拉取主动封禁规则列表（支持 ETag/304 与 404 ErrNotFound）。
func (c *Client) AuditRules(ctx context.Context, rulesPath string) ([]string, bool, error) {
	res, err := c.AuditRulesWithMeta(ctx, rulesPath)
	if err != nil {
		return nil, false, err
	}
	return res.Rules, res.Changed, nil
}

// AuditRulesWithMeta 拉取主动封禁规则并同时接收面板可选下发的 desired_version（零额外 RTT）。
func (c *Client) AuditRulesWithMeta(ctx context.Context, rulesPath string) (*AuditRulesResult, error) {
	if strings.TrimSpace(rulesPath) == "" {
		rulesPath = "/api/v2/plugin/access-audit/rules"
	}
	r, err := c.do(ctx, http.MethodGet, rulesPath, func(req *resty.Request) *resty.Request {
		req = c.applyMetaHeaders(req)
		if et := c.etagRules(); et != "" {
			req = req.SetHeader("If-None-Match", et)
		}
		return req.ForceContentType("application/json")
	})
	if err != nil {
		return nil, fmt.Errorf("GET audit rules: %w", redact(err))
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	switch r.StatusCode() {
	case http.StatusNotModified:
		return &AuditRulesResult{
			Rules:          append([]string(nil), c.rulesCache...),
			DesiredVersion: c.desiredVerCache,
			Changed:        false,
		}, nil
	case http.StatusNotFound:
		return nil, ErrNotFound
	case http.StatusOK:
	default:
		return nil, fmt.Errorf("audit rules: status %d body %s", r.StatusCode(), scrub(truncate(r.Body(), 256)))
	}
	var payload struct {
		Rules          []string `json:"rules"`
		DesiredVersion string   `json:"desired_version"`
		Data           struct {
			Rules          []string `json:"rules"`
			DesiredVersion string   `json:"desired_version"`
		} `json:"data"`
	}
	if err := json.Unmarshal(r.Body(), &payload); err != nil {
		return nil, fmt.Errorf("audit rules: decode: %w", err)
	}
	raw := payload.Rules
	if len(raw) == 0 && len(payload.Data.Rules) > 0 {
		raw = payload.Data.Rules
	}
	desired := strings.TrimSpace(payload.DesiredVersion)
	if desired == "" {
		desired = strings.TrimSpace(payload.Data.DesiredVersion)
	}
	seen := make(map[string]struct{}, len(raw))
	out := make([]string, 0, len(raw))
	for _, s := range raw {
		s = strings.TrimSpace(s)
		if s == "" {
			continue
		}
		if _, dup := seen[s]; dup {
			continue
		}
		seen[s] = struct{}{}
		out = append(out, s)
	}
	sort.Strings(out)
	changed := !equalStringSlices(c.rulesCache, out)
	if et := r.Header().Get("Etag"); et != "" {
		c.rulesETag = et
	}
	c.rulesCache = out
	c.desiredVerCache = desired
	return &AuditRulesResult{
		Rules:          append([]string(nil), out...),
		DesiredVersion: desired,
		Changed:        changed,
	}, nil
}

func equalStringSlices(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

// Handshake 拿 WS 推送通道。面板侧要求 server_ws_enable 打开且 NodeWorker 心跳存在，
// 否则 websocket.enabled=false —— 此时退回纯轮询，功能不受影响。
// 在 V1 协议限定模式（node_type 非空）下跳过 V2 WS，避免 V2 鉴权按 code 撞到其他协议节点。
func (c *Client) Handshake(ctx context.Context) (*Handshake, error) {
	if c.useV1UniProxy() {
		return &Handshake{}, nil
	}
	r, err := c.do(ctx, http.MethodGet, "/api/v2/server/handshake", func(req *resty.Request) *resty.Request {
		return req
	})
	if err != nil {
		return nil, fmt.Errorf("handshake: %w", redact(err))
	}
	if r.StatusCode() != http.StatusOK {
		return nil, fmt.Errorf("handshake: status %d body %s", r.StatusCode(), scrub(truncate(r.Body(), 256)))
	}
	var h Handshake
	if err := json.Unmarshal(r.Body(), &h); err != nil {
		return nil, fmt.Errorf("handshake: decode: %w", err)
	}
	return &h, nil
}

func (c *Client) etag() string      { c.mu.RLock(); defer c.mu.RUnlock(); return c.nodeETag }
func (c *Client) etagUser() string  { c.mu.RLock(); defer c.mu.RUnlock(); return c.userETag }
func (c *Client) etagRules() string { c.mu.RLock(); defer c.mu.RUnlock(); return c.rulesETag }

// redact 去掉 *url.Error 里的完整 URL（含 ?token=），避免令牌经错误日志外泄。
// resty 把底层错误包成 *url.Error，它的 Error() 会打印 "Get \"https://…?token=…\": …"。
func redact(err error) error {
	if err == nil {
		return nil
	}
	var ue *url.Error
	if errors.As(err, &ue) {
		return fmt.Errorf("%s %s: %s", ue.Op, "<redacted-url>", scrub(ue.Err.Error()))
	}
	return fmt.Errorf("%s", scrub(err.Error()))
}

// 面板把 node token 放在 query 里（app/Http/Middleware/ServerV2.php 只读 input('token')），
// 于是任何带 URL 的错误串、面板回显的 body 都可能把令牌抄进日志。
// scrub 对自由文本做兜底清洗：出错路径一律先过它，再落盘。
var secretPattern = regexp.MustCompile(`(?i)((?:token|api_key|machine_id)=)[^&\s"'<>]+`)

func scrub(s string) string {
	return secretPattern.ReplaceAllString(s, "${1}<redacted>")
}

// redactedRestyLogger 接管 go-resty 内部日志（含瞬时超时/RST 触发重试时的 WARN/ERROR），
// 先清洗 query 参数与当前客户端密钥再交给 slog，彻底杜绝 resty 默认 logger 向 stderr 泄露 ?token=。
type redactedRestyLogger struct {
	client *Client
	log    *slog.Logger // nil 时动态取 slog.Default()
}

func (l *redactedRestyLogger) target() *slog.Logger {
	if l != nil && l.log != nil {
		return l.log
	}
	return slog.Default()
}

func (l *redactedRestyLogger) sanitize(format string, v ...any) string {
	msg := scrub(fmt.Sprintf(format, v...))
	if l == nil || l.client == nil {
		return msg
	}
	for _, raw := range []string{l.client.token, l.client.machid} {
		if len(raw) < 4 {
			continue
		}
		msg = strings.ReplaceAll(msg, raw, "<redacted>")
		if esc := url.QueryEscape(raw); esc != raw {
			msg = strings.ReplaceAll(msg, esc, "<redacted>")
		}
	}
	return msg
}

func (l *redactedRestyLogger) Errorf(format string, v ...any) {
	l.target().Error("panel http", "msg", l.sanitize(format, v...))
}

func (l *redactedRestyLogger) Warnf(format string, v ...any) {
	l.target().Warn("panel http", "msg", l.sanitize(format, v...))
}

func (l *redactedRestyLogger) Debugf(format string, v ...any) {
	l.target().Debug("panel http", "msg", l.sanitize(format, v...))
}

func truncate(b []byte, n int) string {
	if len(b) <= n {
		return string(b)
	}
	return string(b[:n]) + "…"
}
