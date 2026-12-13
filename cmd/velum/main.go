package main

import (
	"context"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"os"
	"os/signal"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"

	"github.com/uvian/velum/internal/audit"
	"github.com/uvian/velum/internal/certmgr"
	"github.com/uvian/velum/internal/config"
	"github.com/uvian/velum/internal/gate"
	"github.com/uvian/velum/internal/kernel"
	"github.com/uvian/velum/internal/kernel/singbox"
	"github.com/uvian/velum/internal/kernel/xray"
	"github.com/uvian/velum/internal/metrics"
	"github.com/uvian/velum/internal/panel"
	"github.com/uvian/velum/internal/sysinfo"
	"github.com/uvian/velum/internal/traffic"
	"github.com/xtls/xray-core/app/usergate"
	xraycore "github.com/xtls/xray-core/core"
)

// version 默认值，正式发版通过 -ldflags "-X main.version=v0.5.2" 注入真实版本号。
var version = "0.5.2"

// auditBridge 把 vendored xray 的 usergate.AuditEvent 桥接到 internal/audit.Collector。
type auditBridge struct{ c *audit.Collector }

func (b auditBridge) Record(ev usergate.AuditEvent) {
	b.c.Record(audit.Event{
		Tag:      ev.Tag,
		Email:    ev.Email,
		SrcIP:    ev.SrcIP,
		DestHost: ev.DestHost,
		DestPort: ev.DestPort,
		Network:  ev.Network,
		Action:   ev.OutboundTag,
		Time:     ev.Time,
	})
}

func main() {
	if err := run(); err != nil {
		slog.Error("fatal", "err", err)
		os.Exit(1)
	}
}

func run() error {
	if hasArg("-smoke") {
		return smoke()
	}
	if hasArg("-probe") || hasArg("--probe") {
		return runProbe(context.Background(), os.Args[1:], os.Stdout)
	}
	if hasArg("-doctor") || hasArg("--doctor") {
		return runDoctor(context.Background(), os.Args[1:], os.Stdout)
	}
	if hasArg("-keygen-pqc") || hasArg("--keygen-pqc") {
		return runKeygenPQC(os.Args[1:], os.Stdout)
	}
	if hasArg("-version") || hasArg("--version") {
		fmt.Println(version)
		return nil
	}
	cfgPath := configPath()
	cfg, err := config.Load(cfgPath)
	if err != nil {
		return err
	}
	applyRuntimeKnobs(cfg)

	// 纵深防御：MPTCP 是 CVE-2026-98432 的触发面。vendored 的 v26.11.9 在
	// DefaultListener 里已经 SetMultipathTCP(false)，这里再确保运行时层也被兜住。
	if v, ok := os.LookupEnv("GODEBUG"); !ok || !strings.Contains(v, "multipathtcp=0") {
		slog.Info("GODEBUG lacks multipathtcp=0; socket-level SetMultipathTCP(false) still applies", "GODEBUG", v)
	}

	g := gate.NewWithOptions(gate.Options{
		IPv6PrefixLen:   cfg.Gate.IPv6PrefixLen,
		IdleGrace:       time.Duration(cfg.Gate.IdleGraceSec) * time.Second,
		IdleEvict:       time.Duration(cfg.Gate.IdleEvictSec) * time.Second,
		MaxConnsPerUser: cfg.Gate.MaxConnsPerUser,
		MaxConnsPerNode: cfg.Gate.MaxConnsPerNode,
	})
	defer g.Close()
	mx := metrics.New()
	mx.SetVersion(version)
	g.OnReject(func(err error) {
		mx.GateRejects.Add(1)
		if errors.Is(err, gate.ErrConnLimit) {
			mx.ConnLimitRejects.Add(1)
		}
		if errors.Is(err, gate.ErrNodeConnLimit) {
			mx.NodeConnLimitRejects.Add(1)
		}
	})
	g.OnRateChange(xray.UpdateUserRate)
	xray.SetOnKick(func(n int) { mx.KickedConns.Add(int64(n)) })
	defer xray.SetOnKick(nil)

	var apiToken atomic.Value
	apiToken.Store(strings.TrimSpace(cfg.API.Token))

	cm := certmgr.New(certmgr.Options{
		Dir:          cfg.Cert.Dir,
		Email:        cfg.Cert.Email,
		DirectoryURL: cfg.Cert.DirectoryURL,
		HTTPListen:   cfg.Cert.HTTPListen,
		RenewBefore:  time.Duration(cfg.Cert.RenewBeforeDays) * 24 * time.Hour,
	})

	aud := audit.New(audit.Config{
		Enabled:       cfg.Audit.Enabled,
		ReportToPanel: cfg.Audit.ReportToPanel,
		ReportPath:    cfg.Audit.ReportPath,
		FlushInterval: time.Duration(cfg.Audit.FlushEverySec) * time.Second,
		MaxBatch:      cfg.Audit.MaxBatch,
		LocalFile:     cfg.Audit.LocalFile,
		LocalMaxBytes: int64(cfg.Audit.LocalMaxMB) * 1024 * 1024,
		IPv6PrefixLen: cfg.Gate.IPv6PrefixLen,
	})
	if cfg.Audit.Enabled {
		xray.InstallAuditor(auditBridge{c: aud})
		slog.Info("access audit enabled",
			"report_to_panel", cfg.Audit.ReportToPanel,
			"report_path", cfg.Audit.ReportPath,
			"rules_path", cfg.Audit.RulesPath,
			"block_sync_every_sec", cfg.Audit.BlockSyncEverySec,
			"flush_every_sec", cfg.Audit.FlushEverySec,
			"local_file", cfg.Audit.LocalFile)
	}
	defer func() {
		xray.InstallAuditor(nil)
		aud.Close()
	}()

	// 机器模式下的 token 是"机器"身份，但面板 V2 每个请求仍要 node_id，
	// 所以一个机器管 N 个节点 = N 条独立 runner（各自 tag / 计数器 / 内核实例）。
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	// 支持 SIGHUP 热重载日志级别、出站策略、单用户/节点并发连接上限、API Bearer Token、ECH 密钥与 REALITY 过渡兼容开关（不中断现有连接）。
	hup := make(chan os.Signal, 1)
	signal.Notify(hup, syscall.SIGHUP)
	defer signal.Stop(hup)
	go func() {
		for {
			select {
			case <-ctx.Done():
				return
			case <-hup:
				next, err := config.Load(cfgPath)
				if err != nil {
					slog.Warn("SIGHUP reload config failed", "err", err)
					continue
				}
				applyRuntimeKnobs(next)
				g.SetMaxConnsPerUser(next.Gate.MaxConnsPerUser)
				g.SetMaxConnsPerNode(next.Gate.MaxConnsPerNode)
				apiToken.Store(strings.TrimSpace(next.API.Token))
				slog.Info("SIGHUP runtime config reloaded",
					"log_level", next.Log.Level,
					"outbound_strategy", next.Kernel.OutboundStrategy,
					"max_conns_per_user", next.Gate.MaxConnsPerUser,
					"max_conns_per_node", next.Gate.MaxConnsPerNode,
					"api_token_set", strings.TrimSpace(next.API.Token) != "",
					"ech_keys_set", strings.TrimSpace(next.Cert.ECHServerKeys) != "",
					"reality_allow_legacy_x25519", next.Kernel.RealityAllowLegacyX25519)
			}
		}
	}()

	sup := &supervisor{
		cfg:     cfg,
		gate:    g,
		audit:   aud,
		certs:   cm,
		metrics: mx,
		baseCtx: ctx,
		runners: map[int]*runner{},
		cancels: map[int]context.CancelFunc{},
		done:    map[int]chan struct{}{},
	}
	if cfg.Machine.Enabled {
		// 面板可能在运行中改"这台机器管哪些节点"（sync.nodes），由 supervisor 增删。
		sup.reconcile(ctx, cfg.Machine.NodeIDs)
	} else {
		sup.spawn(0, panel.NewWithType(cfg.Node.APIHost, cfg.Node.NodeID, cfg.Node.NodeType, cfg.Node.APIKey, cfg.Timeout()))
	}

	srv := &http.Server{
		Addr:              cfg.API.Listen,
		Handler:           localMux(mx, aud, cfg.API.Metrics, &apiToken),
		ReadHeaderTimeout: 5 * time.Second,
	}
	go func() {
		if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			slog.Error("local api", "err", err)
		}
	}()
	defer func() {
		sctx, scancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer scancel()
		_ = srv.Shutdown(sctx)
	}()

	<-ctx.Done()
	sup.stopAll()
	sup.wg.Wait()
	return nil
}

func applyRuntimeKnobs(cfg *config.Conf) {
	slog.SetDefault(slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: level(cfg.Log.Level)})))
	xray.SetLogLevel(cfg.Log.Level)
	xray.SetOutboundStrategy(cfg.Kernel.OutboundStrategy)
	xray.SetAllowPrivateTargets(cfg.Kernel.AllowPrivateTargets)
	singbox.SetAllowPrivateTargets(cfg.Kernel.AllowPrivateTargets)
	xray.SetStrictClientVer(cfg.Kernel.StrictClientVer)
	xray.SetRealityAllowLegacyX25519(cfg.Kernel.RealityAllowLegacyX25519)
	xray.SetSniffing(cfg.Kernel.Sniffing || cfg.Audit.Enabled)
	xray.SetDefaultECHServerKeys(cfg.Cert.ECHServerKeys)
	slog.Info("xray runtime knobs applied",
		"version", version,
		"allow_legacy_x25519", cfg.Kernel.RealityAllowLegacyX25519,
		"outbound_strategy", cfg.Kernel.OutboundStrategy,
		"sniffing", cfg.Kernel.Sniffing || cfg.Audit.Enabled,
		"ech_keys_set", strings.TrimSpace(cfg.Cert.ECHServerKeys) != "")
}

// supervisor 管一批 runner 的生命周期。单节点模式只有 key=0 一条；
// 机器模式每条节点一个 key，面板推 sync.nodes 时在这里增删。
type supervisor struct {
	cfg     *config.Conf
	gate    *gate.Gate
	audit   *audit.Collector
	certs   *certmgr.Manager
	metrics *metrics.Registry
	baseCtx context.Context

	reconcileMu sync.Mutex
	mu          sync.Mutex
	runners     map[int]*runner
	cancels     map[int]context.CancelFunc
	done        map[int]chan struct{}
	wg          sync.WaitGroup
}

func (s *supervisor) spawn(key int, client *panel.Client) {
	r := newRunner(s.cfg, client, s.gate, s.metrics)
	r.audit = s.audit
	r.certs = s.certs
	if s.audit != nil && client != nil {
		reportPath := s.cfg.Audit.ReportPath
		s.audit.RegisterNode(client.Tag(), client.NodeID(), func(ctx context.Context, recs []audit.Record) error {
			err := client.ReportAudit(ctx, reportPath, recs)
			if errors.Is(err, panel.ErrNotFound) {
				return audit.ErrEndpointNotFound
			}
			return err
		})
	}
	if s.cfg.Machine.Enabled {
		r.onNodes = s.reconcile
	}
	rctx, cancel := context.WithCancel(s.baseCtx)
	doneCh := make(chan struct{})

	s.mu.Lock()
	if s.runners == nil {
		s.runners = map[int]*runner{}
	}
	if s.cancels == nil {
		s.cancels = map[int]context.CancelFunc{}
	}
	if s.done == nil {
		s.done = map[int]chan struct{}{}
	}
	s.runners[key] = r
	s.cancels[key] = cancel
	s.done[key] = doneCh
	s.mu.Unlock()

	s.wg.Add(1)
	go func() {
		defer s.wg.Done()
		defer close(doneCh)
		defer func() {
			if client != nil {
				if s.audit != nil {
					s.audit.UnregisterNode(client.Tag())
				}
				if s.gate != nil {
					s.gate.RemoveNode(client.Tag())
				}
			}
		}()
		// handshake 可能慢（面板没起、证书不对），放 goroutine 里免得卡住 reconcile。
		r.handshake(rctx)
		if err := r.loop(rctx); err != nil && !errors.Is(err, context.Canceled) {
			slog.Error("runner stopped", "node", key, "err", err)
		}
	}()
	slog.Info("runner scheduled", "node", key)
}

func (s *supervisor) stop(key int) {
	s.mu.Lock()
	cancel := s.cancels[key]
	doneCh := s.done[key]
	delete(s.cancels, key)
	delete(s.runners, key)
	delete(s.done, key)
	s.mu.Unlock()
	if cancel != nil {
		cancel() // loop 退出时会关内核并尽量冲刷最后一拍流量
	}
	if doneCh != nil {
		// 等待旧 runner 彻底释放端口与 audit/gate 注册，防止同 key 快速重启时 UnregisterNode 误删新注册。
		<-doneCh
	}
	slog.Info("runner stopped", "node", key)
}

func (s *supervisor) stopAll() {
	s.mu.Lock()
	cancels := make([]context.CancelFunc, 0, len(s.cancels))
	for k, c := range s.cancels {
		cancels = append(cancels, c)
		delete(s.cancels, k)
		delete(s.runners, k)
		delete(s.done, k)
	}
	s.mu.Unlock()
	for _, c := range cancels {
		if c != nil {
			c()
		}
	}
}

func (s *supervisor) has(key int) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	_, ok := s.runners[key]
	return ok
}

// reconcile 让运行中的 runner 集合与面板下发的节点列表对齐（互斥串行，防止并发 sync.nodes 重复拉起同节点）。
func (s *supervisor) reconcile(_ context.Context, ids []int) {
	s.reconcileMu.Lock()
	defer s.reconcileMu.Unlock()

	want := make(map[int]struct{}, len(ids))
	dedupIDs := make([]int, 0, len(ids))
	for _, id := range ids {
		if _, dup := want[id]; dup {
			continue
		}
		want[id] = struct{}{}
		dedupIDs = append(dedupIDs, id)
	}
	s.mu.Lock()
	current := make([]int, 0, len(s.runners))
	for k := range s.runners {
		current = append(current, k)
	}
	s.mu.Unlock()

	for _, k := range current {
		if _, ok := want[k]; !ok {
			s.stop(k)
		}
	}
	for _, id := range dedupIDs {
		if s.has(id) {
			continue
		}
		c := panel.NewMachine(s.cfg.Machine.APIHost, fmt.Sprint(s.cfg.Machine.MachineID), id, s.cfg.Machine.Token, s.cfg.Timeout())
		s.spawn(id, c)
	}
}

// buildRegistry 按配置注册内核。顺序即优先级：能承载同一协议时取先注册的（xray 在前）。
func buildRegistry(cfg *config.Conf, g *gate.Gate) *kernel.Registry {
	ks := make([]kernel.Kernel, 0, 2)
	if cfg.Kernel.Xray {
		ks = append(ks, xray.NewNode(g))
	}
	if cfg.Kernel.Singbox {
		ks = append(ks, singbox.New(g, singbox.Options{
			Binary:  cfg.Kernel.SingboxBinary,
			WorkDir: cfg.Kernel.SingboxDir,
		}))
	}
	return kernel.NewRegistry(ks...)
}

// newRunner 每个节点一条：独立的内核实例、流量计数器与标签。
func newRunner(cfg *config.Conf, c *panel.Client, g *gate.Gate, mx *metrics.Registry) *runner {
	if c != nil {
		capState := "disabled"
		if cfg.Upgrade.Enabled {
			capState = "enabled"
		}
		c.SetMeta(panel.ClientMeta{
			Version:    version,
			Kernel:     "xray/v" + strings.TrimPrefix(xraycore.Version(), "v"),
			UpgradeCap: capState,
		})
	}
	return &runner{
		cfg:           cfg,
		client:        c,
		registry:      buildRegistry(cfg, g),
		gate:          g,
		traffic:       traffic.NewCollector(),
		metrics:       mx,
		upgrade:       newUpgradeTrigger(),
		since:         time.Now(),
		pull:          time.Duration(cfg.Node.PullEvery) * time.Second,
		resched:       make(chan time.Duration, 1),
		wsUp:          make(chan bool, 1),
		lastAliveUIDs: make(map[int]struct{}),
	}
}

type runner struct {
	cfg      *config.Conf
	client   *panel.Client
	registry *kernel.Registry
	gate     *gate.Gate
	audit    *audit.Collector
	certs    *certmgr.Manager
	traffic  *traffic.Collector
	metrics  *metrics.Registry
	upgrade  *upgradeTrigger

	node   *panel.NodeConfig
	kernel kernel.Kernel
	users  []panel.UserInfo
	since  time.Time
	pull   time.Duration

	// resched 让面板下发的 base_config.pull_interval 能改本地节奏（面板改配置不用重启节点）。
	resched chan time.Duration

	// wsURL 为空表示面板没开推送（或 handshake 失败），此时纯轮询。
	wsURL      string
	wsInsecure bool
	// wsUp 由 socket goroutine 通知"推送通道是否在线"，在线时轮询退化为兜底。
	wsUp chan bool
	// applyMu 串行化"应用配置/用户"的逻辑：WS 事件与兜底轮询会同时到达。
	applyMu sync.Mutex
	// onNodes 只在机器模式用到：面板推 sync.nodes 时通知上层增删 runner。
	onNodes func(ctx context.Context, ids []int)
	// gateWarned 保证"sing-box 无闸门"这条警告每个节点只打一次。
	gateWarned bool
	// lastAliveUIDs 记录上一拍报过在线设备的 uid；若本拍归零，显式上报 uid: [] 清除面板 Redis 残留。
	lastAliveUIDs map[int]struct{}

	// auditBlockRules / rulesBackoffUntil 保存从 AccessAudit 插件同步的主动封禁规则。
	auditBlockRules   []string
	rulesBackoffUntil time.Time
	// lastProbeKey 记录上次探测的 REALITY tls_settings，变化时立即触发一次异步探活。
	lastProbeKey string
	// managedCert / managedCertFiles 保存当前由 certmgr 托管的 ACME 证书需求与落盘路径，供定期续期使用。
	managedCert      *certmgr.Request
	managedCertFiles [2]string
}

// handshake 问面板要不要走 WS 推送。拿不到就纯轮询，正确性不受影响：
// WS 只把轮询间隔拉长到兜底值，省掉无意义的 config/user 请求（见 socket.go）。
func (r *runner) handshake(ctx context.Context) {
	h, err := r.client.Handshake(ctx)
	if err != nil {
		slog.Debug("handshake failed, polling only", "err", err)
		return
	}
	if !h.Websocket.Enabled {
		return
	}
	rawURL := h.Websocket.WSURL
	if rawURL == "" {
		slog.Warn("panel reports ws enabled but ws_url is empty, polling only")
		return
	}
	// 面板只给 ws://host:port/ws，鉴权参数要自己拼：Workerman 侧从 query 取
	// token + node_id（节点模式）或 token + machine_id（机器模式），否则连上即被 close。
	r.wsURL = withAuth(rawURL, r.cfg, r.client.NodeID())
	if r.cfg.Machine.Enabled {
		r.wsInsecure = r.cfg.Machine.WSInsecure
	} else {
		r.wsInsecure = r.cfg.Node.WSInsecure
	}
	slog.Info("panel offers websocket push", "ws_url", rawURL)
}

// withAuth 把面板要求鉴权参数拼进 ws_url 的 query。
func withAuth(raw string, cfg *config.Conf, nodeID int) string {
	u, err := url.Parse(raw)
	if err != nil {
		return raw
	}
	q := u.Query()
	if cfg.Machine.Enabled {
		q.Set("token", cfg.Machine.Token)
		q.Set("machine_id", strconv.Itoa(cfg.Machine.MachineID))
		if nodeID > 0 {
			q.Set("node_id", strconv.Itoa(nodeID))
		}
	} else {
		q.Set("token", cfg.Node.APIKey)
		q.Set("node_id", strconv.Itoa(cfg.Node.NodeID))
	}
	u.RawQuery = q.Encode()
	return u.String()
}

func (r *runner) loop(ctx context.Context) error {
	if r.pull <= 0 {
		r.pull = 60 * time.Second
	}
	tick := time.NewTicker(r.pull)
	defer tick.Stop()
	reportTick := time.NewTicker(reportEvery(r.pull))
	defer reportTick.Stop()

	var rulesTickC <-chan time.Time
	if (r.cfg.Audit.Enabled && r.cfg.Audit.ReportToPanel) || r.cfg.Upgrade.Enabled {
		every := time.Duration(r.cfg.Audit.BlockSyncEverySec) * time.Second
		if every < 5*time.Second {
			every = 300 * time.Second
		}
		rt := time.NewTicker(every)
		defer rt.Stop()
		rulesTickC = rt.C
		// 启动首拍先拉一次主动封禁规则与目标升级版本，让内核直接带着规则启动，避免多重启一次。
		r.syncAuditRules(ctx, false)
	}

	probeTick := time.NewTicker(6 * time.Hour)
	defer probeTick.Stop()
	certTick := time.NewTicker(12 * time.Hour)
	defer certTick.Stop()

	if err := r.pullOnce(ctx); err != nil {
		slog.Warn("initial pull failed", "err", err)
	}
	if r.wsURL != "" {
		go r.socket(ctx)
	}
	for {
		select {
		case <-ctx.Done():
			// 优雅退出：尽量把最后一拍流量与在线清理上报给面板后再关内核。
			fctx, fcancel := context.WithTimeout(context.Background(), 3*time.Second)
			_ = r.report(fctx)
			fcancel()
			r.applyMu.Lock()
			k := r.kernel
			r.kernel = nil
			r.applyMu.Unlock()
			if k != nil {
				return k.Close()
			}
			return nil
		case <-tick.C:
			if err := r.pullOnce(ctx); err != nil {
				slog.Error("pull", "err", err)
				r.metrics.ReloadErrors.Add(1)
			}
		case <-rulesTickC:
			r.syncAuditRules(ctx, true)
		case <-probeTick.C:
			r.applyMu.Lock()
			node := r.node
			r.applyMu.Unlock()
			if node != nil && node.TLS == panel.SecurityReality {
				cp := *node
				go r.probeReality(ctx, &cp)
			}
		case <-certTick.C:
			go r.checkCertRenewal(ctx)
		case every := <-r.resched:
			r.pull = every
			tick.Reset(every)
			reportTick.Reset(reportEvery(every))
			slog.Info("pull interval updated by panel", "every", every.String())
		case up := <-r.wsUp:
			// 推送在线时把轮询退成兜底（防"事件丢了"）；掉线立刻回到面板配置的节奏。
			every := r.pull
			if up {
				every = wsPollFallback
				if r.pull > every {
					every = r.pull
				}
			}
			tick.Reset(every)
		case <-reportTick.C:
			if err := r.report(ctx); err != nil {
				slog.Warn("report", "err", err)
			}
		}
	}
}

func (r *runner) syncAuditRules(ctx context.Context, triggerReload bool) {
	if r.client == nil || !((r.cfg.Audit.Enabled && r.cfg.Audit.ReportToPanel) || r.cfg.Upgrade.Enabled) {
		return
	}
	r.applyMu.Lock()
	backoff := r.rulesBackoffUntil
	r.applyMu.Unlock()
	if !backoff.IsZero() && time.Now().Before(backoff) {
		return
	}
	sctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	res, err := r.client.AuditRulesWithMeta(sctx, r.cfg.Audit.RulesPath)
	cancel()
	if err != nil {
		if errors.Is(err, panel.ErrNotFound) {
			r.applyMu.Lock()
			r.rulesBackoffUntil = time.Now().Add(10 * time.Minute)
			r.applyMu.Unlock()
			slog.Debug("audit block rules endpoint not found on panel; backing off 10m")
			return
		}
		slog.Warn("sync audit block rules failed", "err", err)
		return
	}

	if r.cfg.Upgrade.Enabled && r.upgrade != nil && res.DesiredVersion != "" {
		if _, uerr := r.upgrade.maybeRequest(true, r.cfg.Upgrade.TriggerFile, version, res.DesiredVersion); uerr != nil {
			slog.Warn("write upgrade trigger failed", "desired", res.DesiredVersion, "err", uerr)
		}
	}
	if !r.cfg.Audit.Enabled {
		return
	}

	r.applyMu.Lock()
	r.auditBlockRules = append([]string(nil), res.Rules...)
	r.metrics.AuditBlockRules.Store(int64(len(res.Rules)))
	curNode := r.node
	r.applyMu.Unlock()

	if res.Changed {
		slog.Info("audit block rules synced", "count", len(res.Rules))
		if triggerReload && curNode != nil {
			if err := r.apply(ctx, curNode, nil, true); err != nil {
				slog.Error("reload after audit block rules change failed", "err", err)
				r.metrics.ReloadErrors.Add(1)
			}
		}
	}
}

func (r *runner) probeReality(ctx context.Context, node *panel.NodeConfig) {
	res := xray.ProbeRealityDest(ctx, node)
	if !res.Applicable {
		return
	}
	r.metrics.RealityDestRTTMs.Store(res.RTT.Milliseconds())
	r.metrics.RealityDestCertBytes.Store(int64(res.CertChainBytes))
	if res.PQCSupported {
		r.metrics.RealityDestPQC.Store(1)
	} else {
		r.metrics.RealityDestPQC.Store(0)
	}
	if res.OK {
		r.metrics.RealityDestOK.Store(1)
		if res.HasMLDSA65 && !res.MLDSA65Safe {
			slog.Warn("REALITY dest cert chain too small for ML-DSA-65 PQC camouflage",
				"tag", node.Tag, "dest", res.Dest, "sni", res.ServerName,
				"cert_bytes", res.CertChainBytes, "min_recommended_bytes", xray.MinMLDSA65CertChainBytes,
				"curve", res.Curve, "alpn", res.ALPN)
		} else if res.RTT > 500*time.Millisecond || res.ALPN != "h2" || !res.PQCSupported {
			slog.Warn("REALITY dest health degraded or lacks PQC X25519MLKEM768",
				"tag", node.Tag, "dest", res.Dest, "sni", res.ServerName,
				"rtt_ms", res.RTT.Milliseconds(), "alpn", res.ALPN,
				"curve", res.Curve, "pqc", res.PQCSupported, "cert_bytes", res.CertChainBytes,
				"detail", res.Detail)
		} else {
			slog.Info("REALITY dest health probe ok", "tag", node.Tag, "dest", res.Dest,
				"sni", res.ServerName, "rtt_ms", res.RTT.Milliseconds(), "alpn", res.ALPN,
				"curve", res.Curve, "pqc", res.PQCSupported, "cert_bytes", res.CertChainBytes)
		}
		return
	}
	r.metrics.RealityDestOK.Store(0)
	slog.Warn("REALITY dest health probe FAILED (camouflage target unreachable or TLS 1.3 broken)",
		"tag", node.Tag, "dest", res.Dest, "sni", res.ServerName,
		"rtt_ms", res.RTT.Milliseconds(), "detail", res.Detail)
}

func reportEvery(pull time.Duration) time.Duration {
	d := pull / 2
	if d < 10*time.Second {
		d = 10 * time.Second
	}
	if d > 60*time.Second {
		d = 60 * time.Second
	}
	return d
}

// pull 拉配置与用户，按需 启动 / 重建 / 热更用户。
func (r *runner) pullOnce(ctx context.Context) error {
	node, changed, err := r.client.Config(ctx)
	if err != nil {
		return fmt.Errorf("config: %w", err)
	}
	users, err := r.client.Users(ctx)
	if err != nil {
		return fmt.Errorf("users: %w", err)
	}
	return r.apply(ctx, node, users, changed)
}

// checkCertRenewal 定期检查由 certmgr 托管的 TLS 证书是否临近过期；若触发续期成功则重载内核使新证书立即生效。
func (r *runner) checkCertRenewal(ctx context.Context) {
	if r.certs == nil {
		return
	}
	r.applyMu.Lock()
	req := r.managedCert
	files := r.managedCertFiles
	r.applyMu.Unlock()
	if req == nil {
		return
	}
	need, notAfter := r.certs.NeedsRenewal(files[0], files[1], req.Domain)
	if !notAfter.IsZero() {
		r.metrics.CertExpiryTimestamp.Store(notAfter.Unix())
	}
	if !need {
		return
	}
	rctx, cancel := context.WithTimeout(ctx, 3*time.Minute)
	defer cancel()
	res, err := r.certs.Ensure(rctx, *req)
	if err != nil {
		slog.Warn("certmgr: automatic renewal failed", "domain", req.Domain, "mode", req.Mode, "err", err)
		return
	}
	r.metrics.CertExpiryTimestamp.Store(res.NotAfter.Unix())
	if !res.Issued {
		return
	}

	r.applyMu.Lock()
	defer r.applyMu.Unlock()
	if r.kernel == nil || r.node == nil {
		return
	}
	r.metrics.Reloads.Add(1)
	if err := r.kernel.Reload(ctx, r.node, r.users); err != nil {
		slog.Error("certmgr: kernel reload after cert renewal failed", "domain", req.Domain, "err", err)
		r.metrics.ReloadErrors.Add(1)
		return
	}
	r.metrics.KernelRestarts.Add(1)
	slog.Info("certmgr: kernel reloaded with renewed TLS certificate",
		"domain", req.Domain, "not_after", res.NotAfter.Format(time.RFC3339))
}

// apply 是唯一改内核/闸门状态的地方，由 applyMu 串行化（WS 事件与轮询会撞车）。
func (r *runner) apply(ctx context.Context, node *panel.NodeConfig, users []panel.UserInfo, changed bool) error {
	r.applyMu.Lock()
	defer r.applyMu.Unlock()
	if node == nil {
		return nil
	}
	if users == nil {
		// 304：面板说用户没变，在 applyMu 保护下沿用最新本地快照。
		users = r.users
	}
	// 不拷改 panel.Client 内部缓存的 *NodeConfig：在浅拷贝上合并同步到的主动封禁规则与托管证书路径。
	nodeCopy := *node
	nodeCopy.AuditBlockRules = append([]string(nil), r.auditBlockRules...)
	if req, ok := certmgr.FromNode(&nodeCopy); ok && r.certs != nil {
		cctx, cancel := context.WithTimeout(ctx, 3*time.Minute)
		res, err := r.certs.Ensure(cctx, *req)
		cancel()
		if err != nil {
			return fmt.Errorf("certmgr: %w", err)
		}
		var cc panel.CertConfig
		if nodeCopy.CertConfig != nil {
			cc = *nodeCopy.CertConfig
		}
		cc.CertFile = res.CertFile
		cc.KeyFile = res.KeyFile
		nodeCopy.CertConfig = &cc
		r.managedCert = req
		r.managedCertFiles = [2]string{res.CertFile, res.KeyFile}
		r.metrics.CertExpiryTimestamp.Store(res.NotAfter.Unix())
	} else {
		r.managedCert = nil
		r.managedCertFiles = [2]string{}
		r.metrics.CertExpiryTimestamp.Store(0)
	}
	node = &nodeCopy

	r.applyPanelIntervals(node)
	// 只要面板拉取/推送本身成功到达（含 HTTP 304 无变化），就必须刷新 LastPullOK，避免 Prometheus 存活告警误报。
	r.metrics.LastPullOK.Store(time.Now().Unix())

	if !changed && r.kernel != nil && sameUsers(r.users, users) && finger(r.node) == finger(node) && nodeUpMbps(r.node) == nodeUpMbps(node) {
		return nil
	}

	k := r.kernel
	if k == nil {
		var err error
		if k, err = r.registry.For(node.Protocol); err != nil {
			return err
		}
	}

	switch {
	case r.kernel == nil:
		// 先把用户灌进闸门再起内核：反过来的话，配置就绪到 LoadUsers 之间的新连接
		// 会全部命中 ErrUnknownUser（用户侧表现为"刚切节点就断流"）。
		r.gate.SetNodeLimit(node.Tag, nodeUpMbps(node))
		r.gate.LoadUsers(node.Tag, toGateUsers(users))
		if err := k.Start(ctx, node, users); err != nil {
			return err
		}
		r.kernel, r.node, r.users = k, node, users
		r.updateClientMetaLocked(k, node)
		if k.Name() != "xray" && !r.gateWarned {
			r.gateWarned = true
			slog.Warn("该协议由 sing-box 承载：设备数限制与限速在此节点不生效",
				"protocol", node.Protocol, "kernel", k.Name())
		}
		r.metrics.Users.Store(int64(len(users)))
		slog.Info("kernel started", "kernel", k.Name(), "protocol", node.Protocol,
			"security", securityLabel(node), "tag", node.Tag, "network", node.Network,
			"port", node.ServerPort, "users", len(users), "api", apiModeLabel(r.client),
			"audit_block_rules", len(node.AuditBlockRules))
		if !slog.Default().Enabled(ctx, slog.LevelInfo) {
			fmt.Fprintf(os.Stderr, "velum: started tag=%s kernel=%s protocol=%s security=%s network=%s port=%d users=%d api=%s\n",
				node.Tag, k.Name(), node.Protocol, securityLabel(node), node.Network, node.ServerPort, len(users), apiModeLabel(r.client))
		}
		if len(users) == 0 {
			slog.Warn("node has no users from panel; every connection will be rejected",
				"node", node.Tag, "hint", "check group_ids / transfer_enable / expired_at / banned (note: vanilla Xboard requires non-NULL expired_at)")
		}
		r.maybeProbeRealityLocked(ctx, node)

	case finger(r.node) != finger(node):
		r.metrics.Reloads.Add(1)
		r.gate.SetNodeLimit(node.Tag, nodeUpMbps(node))
		r.gate.LoadUsers(node.Tag, toGateUsers(users))
		if !k.Supported(node.Protocol) {
			nextK, err := r.registry.For(node.Protocol)
			if err != nil {
				return err
			}
			// 切换内核前先抢救旧内核最后一拍未采样流量再关闭。
			if s, ok := k.(kernel.TrafficSampler); ok {
				for uid, d := range s.SampleTraffic() {
					r.traffic.Add(uid, d[0], d[1])
				}
			}
			if err := k.Close(); err != nil {
				slog.Warn("close previous kernel before switch", "old_kernel", k.Name(), "err", err)
			}
			if s, ok := k.(kernel.TrafficSampler); ok {
				for uid, d := range s.SampleTraffic() {
					r.traffic.Add(uid, d[0], d[1])
				}
			}
			if err := nextK.Start(ctx, node, users); err != nil {
				r.kernel = nil
				return err
			}
			r.kernel = nextK
			k = nextK
		} else {
			if err := k.Reload(ctx, node, users); err != nil {
				return err
			}
		}
		r.node = node
		r.users = users
		r.updateClientMetaLocked(k, node)
		r.metrics.Users.Store(int64(len(users)))
		r.metrics.KernelRestarts.Add(1)
		slog.Info("kernel reloaded", "kernel", k.Name(), "tag", node.Tag, "protocol", node.Protocol,
			"security", securityLabel(node), "network", node.Network, "port", node.ServerPort,
			"users", len(users), "audit_block_rules", len(node.AuditBlockRules))
		if !slog.Default().Enabled(ctx, slog.LevelInfo) {
			fmt.Fprintf(os.Stderr, "velum: reloaded tag=%s kernel=%s protocol=%s security=%s network=%s port=%d users=%d api=%s\n",
				node.Tag, k.Name(), node.Protocol, securityLabel(node), node.Network, node.ServerPort, len(users), apiModeLabel(r.client))
		}
		r.maybeProbeRealityLocked(ctx, node)

	default:
		if nodeUpMbps(r.node) != nodeUpMbps(node) {
			r.gate.SetNodeLimit(node.Tag, nodeUpMbps(node))
			r.node = node
			slog.Info("node speed limit updated in-place", "tag", node.Tag, "up_mbps", node.UpMbps)
		}
		added, deleted, modified := diff(r.users, users)
		if len(added)+len(deleted)+len(modified) > 0 {
			r.gate.UpdateUser(node.Tag, toGateUsers(added), toGateUsers(deleted), toGateUsers(modified))
			if err := k.UpdateUsers(ctx, added, deleted, modified); err != nil {
				return err
			}
			r.users = users
			r.metrics.Users.Store(int64(len(users)))
			slog.Info("users updated", "added", len(added), "deleted", len(deleted), "modified", len(modified))
		}
	}
	return nil
}

func (r *runner) updateClientMetaLocked(k kernel.Kernel, node *panel.NodeConfig) {
	if r.client == nil || node == nil {
		return
	}
	kern := "xray/v" + strings.TrimPrefix(xraycore.Version(), "v")
	if k != nil && k.Name() != "xray" {
		kern = k.Name()
	}
	capState := "disabled"
	if r.cfg != nil && r.cfg.Upgrade.Enabled {
		capState = "enabled"
	}
	r.client.SetMeta(panel.ClientMeta{
		Version:    version,
		Kernel:     kern,
		Protocol:   fmt.Sprintf("%s/%s/%d", node.Protocol, securityLabel(node), node.ServerPort),
		UpgradeCap: capState,
	})
}

func (r *runner) maybeProbeRealityLocked(ctx context.Context, node *panel.NodeConfig) {
	if node == nil || node.TLS != panel.SecurityReality {
		return
	}
	probeKey := string(node.TLSSettings)
	if probeKey == r.lastProbeKey {
		return
	}
	r.lastProbeKey = probeKey
	cp := *node
	go r.probeReality(ctx, &cp)
}

// applyPanelIntervals 采信面板下发的 pull_interval（管理员改面板即可改节点节奏），下限 15s。
func (r *runner) applyPanelIntervals(node *panel.NodeConfig) {
	if node == nil || node.BaseConfig == nil {
		return
	}
	sec, ok := toInt(node.BaseConfig.PullInterval)
	if !ok || sec <= 0 {
		return
	}
	want := time.Duration(sec) * time.Second
	if want < 15*time.Second {
		want = 15 * time.Second
	}
	if want == r.pull {
		return
	}
	select {
	case r.resched <- want:
	default:
	}
}

func toInt(v any) (int, bool) {
	switch x := v.(type) {
	case float64:
		return int(x), true
	case int:
		return x, true
	case string:
		n, err := strconv.Atoi(strings.TrimSpace(x))
		return n, err == nil
	default:
		return 0, false
	}
}

// report 一次上报带全部五类数据（V2 的 report 就是为此设计的：一个 RTT）。
func (r *runner) report(ctx context.Context) error {
	r.applyMu.Lock()
	k, node, users := r.kernel, r.node, r.users
	r.applyMu.Unlock()
	if k == nil || node == nil {
		return nil
	}

	r.metrics.ActiveConns.Store(xray.ActiveConns())
	if r.audit != nil {
		r.metrics.AuditSent.Store(r.audit.Sent())
		r.metrics.AuditDropped.Store(r.audit.Dropped())
	}
	if s, ok := k.(kernel.TrafficSampler); ok {
		for uid, d := range s.SampleTraffic() {
			r.traffic.Add(uid, d[0], d[1])
		}
	}

	online := r.gate.Online(node.Tag)
	limited := limitedOnly(online, users)
	alive := aliveMap(limited)

	// 主动清空离线幽灵 IP：若某用户在上一拍有在线设备、本拍在本节点已归零，
	// 显式上报 uid: [] 让官方 Xboard DeviceStateService::setDevices($uid, $nodeId, [])
	// 立即清除 Redis 中本节点的残留记录，避免残留满 300s 造成多节点设备数虚高。
	nextAliveUIDs := make(map[int]struct{}, len(alive))
	for uid := range alive {
		nextAliveUIDs[uid] = struct{}{}
	}
	for prevUID := range r.lastAliveUIDs {
		if _, stillOnline := nextAliveUIDs[prevUID]; !stillOnline {
			if alive == nil {
				alive = make(map[int][]string)
			}
			alive[prevUID] = []string{}
		}
	}

	rep := &panel.Report{
		Traffic: r.traffic.Drain(),
		Alive:   alive,
		Online:  onlineCount(online),
	}
	kernelOK := k != nil
	if hc, ok := k.(kernel.HealthChecker); ok {
		kernelOK = hc.Healthy()
	}
	if l, err := sysinfo.Stat(); err == nil {
		rep.Status = &panel.LoadStatus{
			CPU:          l.CPUPercent,
			Mem:          panel.Usage{Total: l.MemTotal, Used: l.MemUsed},
			Swap:         panel.Usage{Total: l.SwapTotal, Used: l.SwapUsed},
			Disk:         panel.Usage{Total: l.DiskTotal, Used: l.DiskUsed},
			KernelStatus: kernelOK,
		}
	} else {
		slog.Warn("sysinfo unavailable; status will be skipped", "err", err)
	}
	rep.Metrics = &panel.Metrics{
		Uptime:            int64(time.Since(r.since).Seconds()),
		Goroutines:        runtime.NumGoroutine(),
		ActiveConnections: int(r.metrics.ActiveConns.Load()),
		TotalUsers:        len(users),
		ActiveUsers:       len(nextAliveUIDs),
		KernelStatus:      kernelOK,
		Kernel:            k.Name(),
		Version:           version,
	}
	if err := r.client.Report(ctx, rep); err != nil {
		// 上报失败时把已 Drain 的流量加回累加器，避免瞬时网络抖动永久丢计费流量。
		for uid, td := range rep.Traffic {
			r.traffic.Add(uid, td[0], td[1])
		}
		return err
	}
	r.lastAliveUIDs = nextAliveUIDs
	return nil
}

// smoke 是 CI 里的「配置能装配出来吗」多协议矩阵检查，不需要面板、不需要网络。
func smoke() error {
	// 32 字节标准 base64url 测试私钥（仅冒烟使用）
	const dummyKey = "AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA"
	users := []panel.UserInfo{{ID: 1, UUID: "11111111-2222-3333-4444-555555555555"}}
	cases := []struct {
		name string
		node *panel.NodeConfig
	}{
		{
			name: "vless/tcp/none",
			node: &panel.NodeConfig{Protocol: "vless", ListenIP: "127.0.0.1", ServerPort: 8443, Network: "tcp", TLS: panel.SecurityNone, Decryption: "none", Tag: "smoke-vless-tcp"},
		},
		{
			name: "vless/tcp/reality+vision",
			node: &panel.NodeConfig{
				Protocol: "vless", ListenIP: "127.0.0.1", ServerPort: 8444, Network: "tcp",
				Flow: "xtls-rprx-vision", TLS: panel.SecurityReality, Tag: "smoke-vless-reality",
				TLSSettings: json.RawMessage(`{"server_name":"www.microsoft.com","server_port":443,"private_key":"` + dummyKey + `","short_id":"0123abcd"}`),
			},
		},
		{
			name: "vless/xhttp/reality",
			node: &panel.NodeConfig{
				Protocol: "vless", ListenIP: "127.0.0.1", ServerPort: 8445, Network: "xhttp",
				NetworkSettings: json.RawMessage(`{"path":"/x","mode":"auto"}`),
				TLS:             panel.SecurityReality, Tag: "smoke-vless-xhttp-reality",
				TLSSettings: json.RawMessage(`{"server_name":"www.microsoft.com","server_port":443,"private_key":"` + dummyKey + `","short_id":"0123abcd"}`),
			},
		},
		{
			name: "trojan/tcp/reality",
			node: &panel.NodeConfig{
				Protocol: "trojan", ListenIP: "127.0.0.1", ServerPort: 8446, Network: "tcp",
				TLS: panel.SecurityReality, Tag: "smoke-trojan-reality",
				TLSSettings: json.RawMessage(`{"server_name":"www.microsoft.com","server_port":443,"private_key":"` + dummyKey + `","short_id":"0123abcd"}`),
			},
		},
		{
			name: "vless/tcp/pq-encryption",
			node: &panel.NodeConfig{
				Protocol: "vless", ListenIP: "127.0.0.1", ServerPort: 8447, Network: "tcp",
				TLS: panel.SecurityNone, Tag: "smoke-vless-pq",
				Decryption: "mlkem768x25519plus.native.600s." + dummyKey + "." + dummyKey + dummyKey,
			},
		},
		{
			name: "shadowsocks/aes-256-gcm",
			node: &panel.NodeConfig{
				Protocol: "shadowsocks", ListenIP: "127.0.0.1", ServerPort: 8448,
				Cipher: "aes-256-gcm", TLS: panel.SecurityNone, Tag: "smoke-ss-classic",
			},
		},
		{
			name: "shadowsocks/2022-blake3-aes-128-gcm",
			node: &panel.NodeConfig{
				Protocol: "shadowsocks", ListenIP: "127.0.0.1", ServerPort: 8449,
				Cipher: "2022-blake3-aes-128-gcm", ServerKey: "AAAAAAAAAAAAAAAAAAAAAA==",
				TLS: panel.SecurityNone, Tag: "smoke-ss-2022",
			},
		},
	}

	xray.SetSniffing(true)
	for _, tc := range cases {
		cfg, err := xray.Build(tc.node, users)
		if err != nil {
			return fmt.Errorf("smoke %s: %w", tc.name, err)
		}
		b, err := json.Marshal(cfg)
		if err != nil {
			return fmt.Errorf("smoke %s marshal: %w", tc.name, err)
		}
		fmt.Printf("smoke ok: %s inbound=%d app=%d bytes=%d\n", tc.name, len(cfg.Inbound), len(cfg.App), len(b))
	}
	return nil
}

func localMux(m *metrics.Registry, aud *audit.Collector, withMetrics bool, apiToken *atomic.Value) *http.ServeMux {
	mux := http.NewServeMux()
	mux.HandleFunc("/healthz", func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("ok"))
	})
	if withMetrics {
		mux.Handle("/metrics", requireBearerToken(apiToken, m.Handler()))
	}
	if aud != nil {
		mux.Handle("/audit/recent", requireBearerToken(apiToken, aud.Handler()))
	}
	return mux
}

func requireBearerToken(tokenRef *atomic.Value, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var want string
		if tokenRef != nil {
			if v, ok := tokenRef.Load().(string); ok {
				want = strings.TrimSpace(v)
			}
		}
		if want == "" {
			next.ServeHTTP(w, r)
			return
		}
		auth := strings.TrimSpace(r.Header.Get("Authorization"))
		const prefix = "bearer "
		var got string
		if len(auth) > len(prefix) && strings.EqualFold(auth[:len(prefix)], prefix) {
			got = strings.TrimSpace(auth[len(prefix):])
		}
		if len(got) == 0 || subtle.ConstantTimeCompare([]byte(got), []byte(want)) != 1 {
			w.Header().Set("WWW-Authenticate", `Bearer realm="velum"`)
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		next.ServeHTTP(w, r)
	})
}

func toGateUsers(users []panel.UserInfo) []gate.User {
	out := make([]gate.User, 0, len(users))
	for _, u := range users {
		out = append(out, gate.User{UID: u.ID, Email: xray.Email(u), SpeedLimit: u.SpeedLimit, DeviceLimit: u.DeviceLimit})
	}
	return out
}

func nodeUpMbps(n *panel.NodeConfig) int {
	if n == nil {
		return 0
	}
	return n.UpMbps
}

// limitedOnly 过滤出「面板设置了 device_limit」的用户，减少 alive 上报的写放大。
// 注意返回新切片，绝不能原地覆写 online（后续 onlineCount 仍需使用完整 online）。
func limitedOnly(online []gate.Online, users []panel.UserInfo) []gate.Online {
	if len(online) == 0 {
		return nil
	}
	limited := make(map[int]struct{}, len(users))
	for _, u := range users {
		if u.DeviceLimit > 0 {
			limited[u.ID] = struct{}{}
		}
	}
	if len(limited) == 0 {
		return nil
	}
	out := make([]gate.Online, 0, len(online))
	for _, o := range online {
		if _, ok := limited[o.UID]; ok {
			out = append(out, o)
		}
	}
	return out
}

func aliveMap(online []gate.Online) map[int][]string {
	if len(online) == 0 {
		return nil
	}
	out := make(map[int][]string, len(online))
	for _, o := range online {
		out[o.UID] = append(out[o.UID], o.IP)
	}
	return out
}

func onlineCount(online []gate.Online) map[int]int {
	if len(online) == 0 {
		return nil
	}
	out := make(map[int]int, len(online))
	for _, o := range online {
		out[o.UID]++
	}
	return out
}

// finger 只包含「改了就必须重建内核」的字段；Xray 侧用户与节点级限速变化走热更不重启内核。
func finger(n *panel.NodeConfig) string {
	if n == nil {
		return ""
	}
	routesJSON, _ := json.Marshal(n.Routes)
	certJSON, _ := json.Marshal(n.CertConfig)
	auditBlockJSON, _ := json.Marshal(n.AuditBlockRules)
	var hyBW string
	switch strings.ToLower(strings.TrimSpace(n.Protocol)) {
	case "hysteria", "hysteria2", "hy2":
		hyBW = fmt.Sprintf("%d/%d", n.UpMbps, n.DownMbps)
	}
	return fmt.Sprintf("%s|%s|%s|%d|%d|%s|%s|%s|%s|%s|%s|%s|%s|%s|%s|%s|%s|%s|%s|%s|%s|%s|%s|%t|%s|%s",
		n.Tag, n.Protocol, n.ListenIP, n.TLS, n.ServerPort, n.Network, hyBW,
		n.Flow, n.Decryption, n.Cipher, n.ServerKey, n.ServerName,
		string(certJSON), string(n.TLSSettings), string(n.NetworkSettings),
		string(routesJSON), string(n.CustomRoutes), string(n.CustomOutbounds),
		string(auditBlockJSON),
		n.Obfs, n.ObfsPassword, n.Congestion, n.AuthTimeout, n.ZeroRTT, n.Heartbeat, string(n.PaddingScheme))
}

func diff(old, new []panel.UserInfo) (added, deleted, modified []panel.UserInfo) {
	prev := make(map[string]panel.UserInfo, len(old))
	for _, u := range old {
		prev[u.UUID] = u
	}
	seen := make(map[string]struct{}, len(new))
	for _, u := range new {
		seen[u.UUID] = struct{}{}
		if p, ok := prev[u.UUID]; !ok {
			added = append(added, u)
		} else if p.SpeedLimit != u.SpeedLimit || p.DeviceLimit != u.DeviceLimit || p.ID != u.ID {
			modified = append(modified, u)
		}
	}
	for _, u := range old {
		if _, ok := seen[u.UUID]; !ok {
			deleted = append(deleted, u)
		}
	}
	return
}

func sameUsers(a, b []panel.UserInfo) bool {
	a1, d1, m1 := diff(a, b)
	return len(a1)+len(d1)+len(m1) == 0
}

func configPath() string {
	args := os.Args[1:]
	for i := 0; i < len(args); i++ {
		a := args[i]
		if a == "-c" || a == "-config" || a == "--config" {
			if i+1 < len(args) {
				return args[i+1]
			}
			continue
		}
		if strings.HasPrefix(a, "-c=") {
			return strings.TrimPrefix(a, "-c=")
		}
		if strings.HasPrefix(a, "-config=") {
			return strings.TrimPrefix(a, "-config=")
		}
		if strings.HasPrefix(a, "--config=") {
			return strings.TrimPrefix(a, "--config=")
		}
		if !strings.HasPrefix(a, "-") {
			return a
		}
	}
	return "config.yaml"
}

func hasArg(flag string) bool {
	for _, a := range os.Args[1:] {
		if a == flag {
			return true
		}
	}
	return false
}

func level(s string) slog.Level {
	switch strings.ToLower(s) {
	case "debug":
		return slog.LevelDebug
	case "warn", "warning":
		return slog.LevelWarn
	case "error":
		return slog.LevelError
	}
	return slog.LevelInfo
}

type probeResult struct {
	NodeID            int    `json:"node_id"`
	NodeType          string `json:"node_type,omitempty"`
	APIMode           string `json:"api_mode"`
	Protocol          string `json:"protocol"`
	Security          string `json:"security"`
	TLS               int    `json:"tls"`
	Network           string `json:"network"`
	ServerPort        int    `json:"server_port"`
	Flow              string `json:"flow,omitempty"`
	Cipher            string `json:"cipher,omitempty"`
	SNI               string `json:"sni,omitempty"`
	Users             int    `json:"users"`
	RecommendedKernel string `json:"recommended_kernel"`
	NeedsSingbox      bool   `json:"needs_singbox"`
}

func securityLabel(n *panel.NodeConfig) string {
	if n == nil {
		return "none"
	}
	switch n.TLS {
	case panel.SecurityReality:
		return "reality"
	case panel.SecurityTLS:
		return "tls"
	default:
		switch strings.ToLower(strings.TrimSpace(n.Protocol)) {
		case "hysteria", "hysteria2", "hy2", "tuic", "anytls":
			return "tls"
		default:
			return "none"
		}
	}
}

func apiModeLabel(c *panel.Client) string {
	if c == nil {
		return "v2"
	}
	if strings.HasPrefix(c.Tag(), "machine-") {
		return "machine"
	}
	if nt := c.NodeType(); nt != "" {
		return "v1-uniproxy(" + nt + ")"
	}
	return "v2"
}

func extractNodeSNI(n *panel.NodeConfig) string {
	if n == nil {
		return ""
	}
	if n.TLS == panel.SecurityReality {
		if rs, err := n.Reality(); err == nil && rs != nil {
			if names := rs.EffectiveServerNames(); len(names) > 0 {
				return names[0]
			}
			if s := strings.TrimSpace(rs.Dest); s != "" {
				return s
			}
		}
	} else if len(n.TLSSettings) > 0 {
		if ts, err := n.TLSCfg(); err == nil && ts != nil {
			if s := strings.TrimSpace(ts.ServerName); s != "" {
				return s
			}
			if len(ts.ServerNames) > 0 && strings.TrimSpace(ts.ServerNames[0]) != "" {
				return strings.TrimSpace(ts.ServerNames[0])
			}
		}
	}
	if s := strings.TrimSpace(n.ServerName); s != "" {
		return s
	}
	return strings.TrimSpace(n.Host)
}

func needsSingbox(proto string) bool {
	switch strings.ToLower(strings.TrimSpace(proto)) {
	case "hysteria", "hysteria2", "hy2", "tuic", "anytls":
		return true
	default:
		return false
	}
}

func firstEnv(keys ...string) string {
	for _, k := range keys {
		if v := strings.TrimSpace(os.Getenv(k)); v != "" {
			return v
		}
	}
	return ""
}

// runProbe 探测面板实际返回的节点协议、端口、SNI 与可用用户数，供 install.sh 交互确认或运维排障使用。
// 支持通过 -c 读取现有配置，或通过参数 / 环境变量（VELUM_*，兼容 XBOARD_*）直接探测。
func runProbe(ctx context.Context, args []string, out io.Writer) error {
	filtered := make([]string, 0, len(args))
	for _, a := range args {
		if a == "-probe" || a == "--probe" {
			continue
		}
		filtered = append(filtered, a)
	}
	fs := flag.NewFlagSet("probe", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	var (
		cfgPath    string
		apiHost    string
		apiKey     string
		nodeID     int
		nodeType   string
		machineID  int
		timeoutSec int
		asJSON     bool
	)
	fs.StringVar(&cfgPath, "c", "", "config yaml path")
	fs.StringVar(&cfgPath, "config", "", "config yaml path")
	fs.StringVar(&apiHost, "api-host", "", "panel api host")
	fs.StringVar(&apiKey, "api-key", "", "panel server token")
	fs.IntVar(&nodeID, "node-id", 0, "panel node id")
	fs.StringVar(&nodeType, "node-type", "", "optional panel node_type (uses V1 UniProxy when set)")
	fs.IntVar(&machineID, "machine-id", 0, "optional machine id (uses V2 machine mode when > 0)")
	fs.IntVar(&timeoutSec, "timeout", 15, "request timeout seconds")
	fs.BoolVar(&asJSON, "json", false, "output JSON")
	if err := fs.Parse(filtered); err != nil {
		return fmt.Errorf("probe flags: %w", err)
	}

	if strings.TrimSpace(cfgPath) != "" {
		cfg, err := config.Load(cfgPath)
		if err != nil {
			return err
		}
		if cfg.Machine.Enabled {
			if apiHost == "" {
				apiHost = cfg.Machine.APIHost
			}
			if apiKey == "" {
				apiKey = cfg.Machine.Token
			}
			if machineID == 0 {
				machineID = cfg.Machine.MachineID
			}
			if nodeID == 0 && len(cfg.Machine.NodeIDs) > 0 {
				nodeID = cfg.Machine.NodeIDs[0]
			}
		} else {
			if apiHost == "" {
				apiHost = cfg.Node.APIHost
			}
			if apiKey == "" {
				apiKey = cfg.Node.APIKey
			}
			if nodeID == 0 {
				nodeID = cfg.Node.NodeID
			}
			if nodeType == "" {
				nodeType = cfg.Node.NodeType
			}
		}
		if timeoutSec <= 0 {
			timeoutSec = cfg.Node.Timeout
		}
	}

	if apiHost == "" {
		apiHost = firstEnv("VELUM_API_HOST", "XBOARD_API_HOST")
	}
	if apiKey == "" {
		apiKey = firstEnv("VELUM_API_KEY", "XBOARD_API_KEY")
	}
	if nodeID == 0 {
		if raw := firstEnv("VELUM_NODE_ID", "XBOARD_NODE_ID"); raw != "" {
			if n, err := strconv.Atoi(raw); err == nil {
				nodeID = n
			}
		}
	}
	if nodeType == "" {
		nodeType = firstEnv("VELUM_NODE_TYPE", "XBOARD_NODE_TYPE")
	}
	if apiHost == "" || apiKey == "" || nodeID <= 0 {
		return fmt.Errorf("probe requires -api-host, -api-key (or VELUM_API_KEY), and -node-id > 0 (or -c config.yaml)")
	}
	if timeoutSec <= 0 {
		timeoutSec = 15
	}

	// 探测期间静默 resty 非致命重试验日志，避免污染 JSON 输出。
	prev := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(io.Discard, &slog.HandlerOptions{Level: slog.LevelError})))
	defer slog.SetDefault(prev)

	timeout := time.Duration(timeoutSec) * time.Second
	var cli *panel.Client
	apiMode := "v2"
	if machineID > 0 {
		cli = panel.NewMachine(apiHost, strconv.Itoa(machineID), nodeID, apiKey, timeout)
		apiMode = "machine"
	} else {
		cli = panel.NewWithType(apiHost, nodeID, nodeType, apiKey, timeout)
		if cli.NodeType() != "" {
			apiMode = "v1-uniproxy"
		}
	}

	pctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	node, _, err := cli.Config(pctx)
	if err != nil {
		return err
	}
	users, err := cli.Users(pctx)
	if err != nil {
		return err
	}

	sb := needsSingbox(node.Protocol)
	kernelName := "xray"
	if sb {
		kernelName = "singbox"
	}
	res := probeResult{
		NodeID:            nodeID,
		NodeType:          cli.NodeType(),
		APIMode:           apiMode,
		Protocol:          node.Protocol,
		Security:          securityLabel(node),
		TLS:               node.TLS,
		Network:           node.Network,
		ServerPort:        node.ServerPort,
		Flow:              node.Flow,
		Cipher:            node.Cipher,
		SNI:               extractNodeSNI(node),
		Users:             len(users),
		RecommendedKernel: kernelName,
		NeedsSingbox:      sb,
	}

	if asJSON {
		enc := json.NewEncoder(out)
		enc.SetEscapeHTML(false)
		return enc.Encode(res)
	}
	fmt.Fprintf(out, "node_id=%d api_mode=%s node_type=%s protocol=%s security=%s network=%s port=%d sni=%s users=%d kernel=%s\n",
		res.NodeID, res.APIMode, res.NodeType, res.Protocol, res.Security, res.Network, res.ServerPort, res.SNI, res.Users, res.RecommendedKernel)
	return nil
}
