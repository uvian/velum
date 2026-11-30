package audit

import (
	"bufio"
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/xboard-ng/xboard-core/internal/gate"
)

// Config 控制节点侧分用户访问审计的行为。
type Config struct {
	Enabled       bool
	ReportToPanel bool
	ReportPath    string        // 默认 /api/v2/plugin/access-audit/report
	FlushInterval time.Duration // 聚合上报周期，默认 30s（下限 5s）
	MaxBatch      int           // 单次上报最大条数，默认 500
	MaxPending    int           // 内存聚合表上限，防内存暴涨，默认 4096
	RecentSize    int           // 本机 /audit/recent 环形缓存大小，默认 200
	LocalFile     string        // 可选本地 JSONL 文件路径
	LocalMaxBytes int64         // 本地日志单文件上限，默认 10MB
	IPv6PrefixLen int           // 与 Gate 一致的 IPv6 前缀聚合长度，默认 64
}

func normalizeConfig(c Config) Config {
	if c.ReportPath == "" {
		c.ReportPath = "/api/v2/plugin/access-audit/report"
	}
	if c.FlushInterval <= 0 {
		c.FlushInterval = 30 * time.Second
	}
	if c.FlushInterval < 5*time.Second {
		c.FlushInterval = 5 * time.Second
	}
	if c.MaxBatch <= 0 {
		c.MaxBatch = 500
	}
	if c.MaxPending <= 0 {
		c.MaxPending = 4096
	}
	if c.RecentSize <= 0 {
		c.RecentSize = 200
	}
	if c.LocalMaxBytes <= 0 {
		c.LocalMaxBytes = 10 * 1024 * 1024
	}
	if c.IPv6PrefixLen <= 0 {
		c.IPv6PrefixLen = 64
	}
	return c
}

// Event 是数据面（xray usergate）产生的单条原始访问事件。
type Event struct {
	Tag      string
	Email    string
	SrcIP    string
	DestHost string
	DestPort uint16
	Network  string
	Action   string
	Time     time.Time
}

// Record 是经窗口聚合后，落盘与上报给 Xboard AccessAudit 插件的结构。
type Record struct {
	NodeID      int    `json:"node_id"`
	UserID      int    `json:"user_id"`
	SrcIP       string `json:"src_ip"`
	TargetHost  string `json:"target_host"`
	TargetPort  uint16 `json:"target_port"`
	Network     string `json:"network"`
	Action      string `json:"action"`
	HitCount    uint32 `json:"hit_count"`
	FirstSeenAt int64  `json:"first_seen_at"`
	LastSeenAt  int64  `json:"last_seen_at"`
}

// ReportFunc 由 runner 注入，负责把批次发给 Xboard 插件接口。
// 若返回 ErrEndpointNotFound，Collector 会退避静默，不影响节点正常工作。
type ReportFunc func(ctx context.Context, records []Record) error

// ErrEndpointNotFound 表示面板未安装或未启用 AccessAudit 插件（HTTP 404）。
var ErrEndpointNotFound = &notFoundError{}

type notFoundError struct{}

func (*notFoundError) Error() string { return "audit plugin endpoint not found (404)" }

type aggKey struct {
	nodeID  int
	uid     int
	host    string
	port    uint16
	network string
	action  string
}

type sendJob struct {
	nodeID  int
	records []Record
}

const (
	sendQueueCap        = 16
	closeDrainTimeout   = 3 * time.Second
	perBatchHTTPTimeout = 10 * time.Second
)

// Collector 负责非阻塞接收数据面事件、按滑动窗口去重聚合、可选落本地滚动日志并异步批量上报面板。
type Collector struct {
	cfg Config

	ch      chan Event
	sendCh  chan sendJob
	dropped atomic.Int64
	sent    atomic.Int64

	// tag -> nodeID / reporter 映射，支持单节点与机器模式多节点共用同一 Collector。
	mu        sync.RWMutex
	nodeIDs   map[string]int
	reporters map[int]ReportFunc
	backoff   map[int]time.Time // nodeID -> 下次允许上报时间（404 退避）

	// recent 供本机 127.0.0.1/audit/recent 查询最近记录。
	recentMu sync.RWMutex
	recent   []Record
	recentAt int
	recentN  int

	stopOnce     sync.Once
	stopCh       chan struct{}
	doneCh       chan struct{}
	senderCtx    context.Context
	senderCancel context.CancelFunc
	senderDone   chan struct{}
}

func New(cfg Config) *Collector {
	nc := normalizeConfig(cfg)
	sctx, scancel := context.WithCancel(context.Background())
	c := &Collector{
		cfg:          nc,
		ch:           make(chan Event, 4096),
		sendCh:       make(chan sendJob, sendQueueCap),
		nodeIDs:      make(map[string]int),
		reporters:    make(map[int]ReportFunc),
		backoff:      make(map[int]time.Time),
		recent:       make([]Record, nc.RecentSize),
		stopCh:       make(chan struct{}),
		doneCh:       make(chan struct{}),
		senderCtx:    sctx,
		senderCancel: scancel,
		senderDone:   make(chan struct{}),
	}
	go c.senderLoop()
	go c.run()
	return c
}

// RegisterNode 把 inbound tag 绑定到面板 nodeID 和上报函数。
func (c *Collector) RegisterNode(tag string, nodeID int, fn ReportFunc) {
	c.mu.Lock()
	c.nodeIDs[tag] = nodeID
	if fn != nil {
		c.reporters[nodeID] = fn
	}
	delete(c.backoff, nodeID)
	c.mu.Unlock()
}

// UnregisterNode 在机器模式停掉某节点 runner 时解除绑定。
func (c *Collector) UnregisterNode(tag string) {
	c.mu.Lock()
	if nid, ok := c.nodeIDs[tag]; ok {
		delete(c.nodeIDs, tag)
		delete(c.reporters, nid)
		delete(c.backoff, nid)
	}
	c.mu.Unlock()
}

// Record 非阻塞写入事件；队列满时立即丢弃并递增 Dropped，绝不阻塞代理转发。
func (c *Collector) Record(ev Event) {
	if !c.cfg.Enabled || ev.Email == "" || ev.DestHost == "" {
		return
	}
	if ev.Time.IsZero() {
		ev.Time = time.Now()
	}
	select {
	case c.ch <- ev:
	default:
		c.dropped.Add(1)
	}
}

// Dropped 返回因队列满或聚合表饱和而丢弃的事件数（暴露到 Prometheus /metrics）。
func (c *Collector) Dropped() int64 { return c.dropped.Load() }

// Sent 返回成功上报给面板的聚合记录条数。
func (c *Collector) Sent() int64 { return c.sent.Load() }

// Close 优雅停止：排空本地缓冲并在有界超时（3s）内尽量冲刷最后一拍异步上报。
func (c *Collector) Close() {
	c.stopOnce.Do(func() { close(c.stopCh) })
	<-c.doneCh
	timer := time.NewTimer(closeDrainTimeout)
	defer timer.Stop()
	select {
	case <-c.senderDone:
	case <-timer.C:
		c.senderCancel()
		<-c.senderDone
	}
	c.senderCancel()
}

func (c *Collector) run() {
	defer func() {
		close(c.sendCh)
		close(c.doneCh)
	}()
	pending := make(map[aggKey]*Record, 256)
	tick := time.NewTicker(c.cfg.FlushInterval)
	defer tick.Stop()

	for {
		select {
		case ev := <-c.ch:
			c.absorb(pending, ev)
		case <-tick.C:
			c.flush(pending)
		case <-c.stopCh:
			for {
				select {
				case ev := <-c.ch:
					c.absorb(pending, ev)
				default:
					c.flush(pending)
					return
				}
			}
		}
	}
}

func (c *Collector) senderLoop() {
	defer close(c.senderDone)
	for job := range c.sendCh {
		if c.senderCtx.Err() != nil {
			c.dropped.Add(int64(len(job.records)))
			continue
		}
		c.mu.RLock()
		fn := c.reporters[job.nodeID]
		until := c.backoff[job.nodeID]
		c.mu.RUnlock()
		if fn == nil || (!until.IsZero() && time.Now().Before(until)) {
			continue
		}
		ctx, cancel := context.WithTimeout(c.senderCtx, perBatchHTTPTimeout)
		err := fn(ctx, job.records)
		cancel()
		if err == nil {
			c.sent.Add(int64(len(job.records)))
			continue
		}
		if err == ErrEndpointNotFound {
			// 面板未安装或未启用 AccessAudit 插件：静默退避 10 分钟，不刷错误日志。
			c.mu.Lock()
			c.backoff[job.nodeID] = time.Now().Add(10 * time.Minute)
			c.mu.Unlock()
			slog.Info("audit plugin endpoint not found on panel; backing off 10m", "node_id", job.nodeID)
			continue
		}
		c.dropped.Add(int64(len(job.records)))
		slog.Warn("audit report failed (dropped to protect dataplane)", "node_id", job.nodeID, "count", len(job.records), "err", err)
	}
}

func (c *Collector) absorb(pending map[aggKey]*Record, ev Event) {
	uid := parseUID(ev.Email)
	if uid <= 0 {
		return
	}
	c.mu.RLock()
	nodeID := c.nodeIDs[ev.Tag]
	c.mu.RUnlock()

	host := strings.ToLower(strings.TrimSpace(ev.DestHost))
	if host == "" {
		return
	}
	netName := strings.ToLower(strings.TrimSpace(ev.Network))
	if netName == "" {
		netName = "tcp"
	}
	action := strings.ToLower(strings.TrimSpace(ev.Action))
	if action == "" {
		action = "direct"
	}
	srcIP := gate.NormalizeIP(ev.SrcIP, c.cfg.IPv6PrefixLen)
	ts := ev.Time.Unix()

	k := aggKey{
		nodeID:  nodeID,
		uid:     uid,
		host:    host,
		port:    ev.DestPort,
		network: netName,
		action:  action,
	}
	if rec, ok := pending[k]; ok {
		rec.HitCount++
		if ts > rec.LastSeenAt {
			rec.LastSeenAt = ts
		}
		if srcIP != "" {
			rec.SrcIP = srcIP
		}
		return
	}
	if len(pending) >= c.cfg.MaxPending {
		c.dropped.Add(1)
		return
	}
	pending[k] = &Record{
		NodeID:      nodeID,
		UserID:      uid,
		SrcIP:       srcIP,
		TargetHost:  host,
		TargetPort:  ev.DestPort,
		Network:     netName,
		Action:      action,
		HitCount:    1,
		FirstSeenAt: ts,
		LastSeenAt:  ts,
	}
}

func (c *Collector) flush(pending map[aggKey]*Record) {
	if len(pending) == 0 {
		return
	}
	byNode := make(map[int][]Record)
	all := make([]Record, 0, len(pending))
	for k, rec := range pending {
		r := *rec
		all = append(all, r)
		byNode[r.NodeID] = append(byNode[r.NodeID], r)
		delete(pending, k)
	}

	c.pushRecent(all)
	if c.cfg.LocalFile != "" {
		c.writeLocal(all)
	}
	if !c.cfg.ReportToPanel {
		return
	}

	now := time.Now()
	for nodeID, list := range byNode {
		c.mu.RLock()
		fn := c.reporters[nodeID]
		until := c.backoff[nodeID]
		c.mu.RUnlock()
		if fn == nil || (!until.IsZero() && now.Before(until)) {
			continue
		}
		for i := 0; i < len(list); i += c.cfg.MaxBatch {
			end := i + c.cfg.MaxBatch
			if end > len(list) {
				end = len(list)
			}
			batch := append([]Record(nil), list[i:end]...)
			select {
			case c.sendCh <- sendJob{nodeID: nodeID, records: batch}:
			default:
				c.dropped.Add(int64(len(batch)))
				slog.Warn("audit send queue full (dropped batch to protect dataplane)", "node_id", nodeID, "count", len(batch))
			}
		}
	}
}

func (c *Collector) pushRecent(records []Record) {
	c.recentMu.Lock()
	defer c.recentMu.Unlock()
	if len(c.recent) == 0 {
		return
	}
	for _, r := range records {
		c.recent[c.recentAt] = r
		c.recentAt = (c.recentAt + 1) % len(c.recent)
		if c.recentN < len(c.recent) {
			c.recentN++
		}
	}
}

// Recent 按时间倒序返回最近聚合的审计记录（支持按 uid / host 子串过滤）。
func (c *Collector) Recent(uid int, hostSub string, limit int) []Record {
	if limit <= 0 || limit > c.cfg.RecentSize {
		limit = c.cfg.RecentSize
	}
	hostSub = strings.ToLower(strings.TrimSpace(hostSub))

	c.recentMu.RLock()
	defer c.recentMu.RUnlock()
	if c.recentN == 0 {
		return nil
	}
	out := make([]Record, 0, min(limit, c.recentN))
	for i := 0; i < c.recentN && len(out) < limit; i++ {
		idx := (c.recentAt - 1 - i + len(c.recent)) % len(c.recent)
		r := c.recent[idx]
		if uid > 0 && r.UserID != uid {
			continue
		}
		if hostSub != "" && !strings.Contains(r.TargetHost, hostSub) {
			continue
		}
		out = append(out, r)
	}
	return out
}

// Handler 提供本机 127.0.0.1/audit/recent 排查接口（只读 JSON）。
func (c *Collector) Handler() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		uid, _ := strconv.Atoi(q.Get("uid"))
		limit, _ := strconv.Atoi(q.Get("limit"))
		host := q.Get("host")
		records := c.Recent(uid, host, limit)
		if records == nil {
			records = []Record{}
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"enabled": c.cfg.Enabled,
			"dropped": c.Dropped(),
			"sent":    c.Sent(),
			"records": records,
		})
	})
}

func (c *Collector) writeLocal(records []Record) {
	path := c.cfg.LocalFile
	if dir := filepath.Dir(path); dir != "" && dir != "." {
		_ = os.MkdirAll(dir, 0o750)
	}
	if st, err := os.Stat(path); err == nil && st.Size() >= c.cfg.LocalMaxBytes {
		_ = os.Rename(path, path+".1")
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		slog.Warn("audit local log open failed", "path", path, "err", err)
		return
	}
	defer f.Close()
	bw := bufio.NewWriter(f)
	enc := json.NewEncoder(bw)
	for _, r := range records {
		_ = enc.Encode(r)
	}
	_ = bw.Flush()
}

// parseUID 从 xray email（"uid.uuid"）提取用户 ID。
func parseUID(email string) int {
	dot := strings.IndexByte(email, '.')
	if dot <= 0 {
		return 0
	}
	id, err := strconv.Atoi(email[:dot])
	if err != nil || id <= 0 {
		return 0
	}
	return id
}
