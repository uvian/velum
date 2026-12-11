package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"math"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/xboard-ng/xboard-core/internal/config"
	"github.com/xboard-ng/xboard-core/internal/kernel/xray"
	"github.com/xboard-ng/xboard-core/internal/panel"
)

type doctorHostReport struct {
	Version           string `json:"version"`
	OSArch            string `json:"os_arch"`
	TCPCongestion     string `json:"tcp_congestion,omitempty"`
	DefaultQdisc      string `json:"default_qdisc,omitempty"`
	BBREnabled        bool   `json:"bbr_enabled"`
	SingboxBinaryPath string `json:"singbox_binary_path,omitempty"`
	UpdaterArmed      bool   `json:"updater_armed"`
	ClockSkewSec      *int64 `json:"clock_skew_sec,omitempty"`
	ClockStatus       string `json:"clock_status"`
}

type doctorInstanceReport struct {
	ConfigPath   string   `json:"config_path"`
	Instance     string   `json:"instance"`
	ServiceName  string   `json:"service_name,omitempty"`
	ServiceState string   `json:"service_state,omitempty"`
	NodeID       int      `json:"node_id"`
	NodeType     string   `json:"node_type,omitempty"`
	APIMode      string   `json:"api_mode,omitempty"`
	Protocol     string   `json:"protocol,omitempty"`
	Security     string   `json:"security,omitempty"`
	Network      string   `json:"network,omitempty"`
	ServerPort   int      `json:"server_port,omitempty"`
	SNI          string   `json:"sni,omitempty"`
	Users        int      `json:"users"`
	PanelOK      bool     `json:"panel_ok"`
	PanelRTTMs   int64    `json:"panel_rtt_ms,omitempty"`
	PanelError   string   `json:"panel_error,omitempty"`
	APIListen    string   `json:"api_listen"`
	HealthzOK    bool     `json:"healthz_ok"`
	ActiveConns  *int64   `json:"active_conns,omitempty"`
	AuditDropped *int64   `json:"audit_dropped,omitempty"`
	RealityOK    *bool    `json:"reality_dest_ok,omitempty"`
	RealityPQC   *bool    `json:"reality_dest_pqc,omitempty"`
	RealityRTTMs int64    `json:"reality_dest_rtt_ms,omitempty"`
	RealityCertB int      `json:"reality_dest_cert_bytes,omitempty"`
	AutoUpgrade  bool     `json:"auto_upgrade"`
	Warnings     []string `json:"warnings,omitempty"`
	Errors       []string `json:"errors,omitempty"`
}

type doctorReport struct {
	CheckedAt string                 `json:"checked_at"`
	Host      doctorHostReport       `json:"host"`
	Instances []doctorInstanceReport `json:"instances"`
	Healthy   bool                   `json:"healthy"`
}

func readTrimmedFile(path string) string {
	b, err := os.ReadFile(path)
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(b))
}

func instanceMetaFromPath(cfgPath string) (inst, svc string) {
	base := strings.TrimSuffix(filepath.Base(cfgPath), filepath.Ext(cfgPath))
	if base == "" || base == "config" {
		return "default", "xboard-core"
	}
	return base, "xboard-core-" + base
}

func checkSystemdActive(svc string) string {
	if runtime.GOOS != "linux" {
		return ""
	}
	if _, err := exec.LookPath("systemctl"); err != nil {
		return ""
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	out, _ := exec.CommandContext(ctx, "systemctl", "is-active", svc).Output()
	s := strings.TrimSpace(string(out))
	if s == "" {
		return "unknown"
	}
	return s
}

func checkLocalAPI(ctx context.Context, listen, token string) (healthOK bool, activeConns, auditDropped *int64) {
	if strings.TrimSpace(listen) == "" {
		return false, nil, nil
	}
	base := listen
	if strings.HasPrefix(base, ":") {
		base = "127.0.0.1" + base
	}
	httpCli := &http.Client{Timeout: 3 * time.Second}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "http://"+base+"/healthz", nil)
	if err != nil {
		return false, nil, nil
	}
	resp, err := httpCli.Do(req)
	if err != nil {
		return false, nil, nil
	}
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return false, nil, nil
	}
	healthOK = true

	mreq, err := http.NewRequestWithContext(ctx, http.MethodGet, "http://"+base+"/metrics", nil)
	if err != nil {
		return healthOK, nil, nil
	}
	if strings.TrimSpace(token) != "" {
		mreq.Header.Set("Authorization", "Bearer "+strings.TrimSpace(token))
	}
	mresp, err := httpCli.Do(mreq)
	if err != nil {
		return healthOK, nil, nil
	}
	defer mresp.Body.Close()
	if mresp.StatusCode != http.StatusOK {
		return healthOK, nil, nil
	}
	body, err := io.ReadAll(io.LimitReader(mresp.Body, 128*1024))
	if err != nil {
		return healthOK, nil, nil
	}
	for _, line := range strings.Split(string(body), "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		fields := strings.Fields(line)
		if len(fields) < 2 {
			continue
		}
		switch fields[0] {
		case "xboard_core_active_conns":
			if v, err := strconv.ParseInt(fields[1], 10, 64); err == nil {
				activeConns = &v
			}
		case "xboard_core_audit_dropped_total":
			if v, err := strconv.ParseInt(fields[1], 10, 64); err == nil {
				auditDropped = &v
			}
		}
	}
	return healthOK, activeConns, auditDropped
}

// runDoctor 对本机单个或全部 xboard-core 实例做零依赖全链路体检：
// 配置校验、面板实时拉取、REALITY 伪装目标 PQC/证书链探活、时钟偏移（防 REALITY >90s 拒连）、BBR、本地 /healthz 与 /metrics。
func runDoctor(ctx context.Context, args []string, out io.Writer) error {
	filtered := make([]string, 0, len(args))
	for _, a := range args {
		if a == "-doctor" || a == "--doctor" {
			continue
		}
		filtered = append(filtered, a)
	}
	fs := flag.NewFlagSet("doctor", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	var (
		cfgPath    string
		cfgDir     string
		scanAll    bool
		asJSON     bool
		timeoutSec int
	)
	fs.StringVar(&cfgPath, "c", "", "single config yaml path")
	fs.StringVar(&cfgPath, "config", "", "single config yaml path")
	fs.StringVar(&cfgDir, "dir", "/etc/xboard-core", "config directory to scan when -all is set")
	fs.BoolVar(&scanAll, "all", false, "inspect all *.yaml configs in -dir")
	fs.BoolVar(&asJSON, "json", false, "output JSON")
	fs.IntVar(&timeoutSec, "timeout", 12, "per-instance probe timeout seconds")
	if err := fs.Parse(filtered); err != nil {
		return fmt.Errorf("doctor flags: %w", err)
	}
	if timeoutSec <= 0 {
		timeoutSec = 12
	}

	var paths []string
	if strings.TrimSpace(cfgPath) != "" {
		paths = []string{cfgPath}
	} else {
		if scanAll || cfgPath == "" {
			matches, _ := filepath.Glob(filepath.Join(cfgDir, "*.yaml"))
			sort.Strings(matches)
			paths = matches
		}
		if len(paths) == 0 {
			if _, err := os.Stat("config.yaml"); err == nil {
				paths = []string{"config.yaml"}
			}
		}
	}

	prev := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(io.Discard, &slog.HandlerOptions{Level: slog.LevelError})))
	defer slog.SetDefault(prev)

	host := doctorHostReport{
		Version:       version,
		OSArch:        runtime.GOOS + "/" + runtime.GOARCH,
		TCPCongestion: readTrimmedFile("/proc/sys/net/ipv4/tcp_congestion_control"),
		DefaultQdisc:  readTrimmedFile("/proc/sys/net/core/default_qdisc"),
		ClockStatus:   "unknown",
	}
	host.BBREnabled = strings.Contains(strings.ToLower(host.TCPCongestion), "bbr")
	if sbPath, err := exec.LookPath("sing-box"); err == nil {
		host.SingboxBinaryPath = sbPath
	}
	if checkSystemdActive("xboard-core-updater.path") == "active" {
		host.UpdaterArmed = true
	}

	report := doctorReport{
		CheckedAt: time.Now().UTC().Format(time.RFC3339),
		Host:      host,
		Instances: make([]doctorInstanceReport, 0, len(paths)),
		Healthy:   true,
	}

	var panelDate time.Time
	for _, p := range paths {
		instName, svcName := instanceMetaFromPath(p)
		ir := doctorInstanceReport{
			ConfigPath:   p,
			Instance:     instName,
			ServiceName:  svcName,
			ServiceState: checkSystemdActive(svcName),
		}
		cfg, err := config.Load(p)
		if err != nil {
			ir.Errors = append(ir.Errors, "配置加载失败: "+err.Error())
			report.Healthy = false
			report.Instances = append(report.Instances, ir)
			continue
		}
		ir.APIListen = cfg.API.Listen
		ir.AutoUpgrade = cfg.Upgrade.Enabled

		// 本地 /healthz 与 /metrics
		hctx, hcancel := context.WithTimeout(ctx, 4*time.Second)
		ir.HealthzOK, ir.ActiveConns, ir.AuditDropped = checkLocalAPI(hctx, cfg.API.Listen, cfg.API.Token)
		hcancel()
		if !ir.HealthzOK && ir.ServiceState == "active" {
			ir.Warnings = append(ir.Warnings, "systemd 显示 active 但本地 /healthz 未响应")
		}
		if ir.AuditDropped != nil && *ir.AuditDropped > 0 {
			ir.Warnings = append(ir.Warnings, fmt.Sprintf("审计队列存在丢弃记录 (%d)", *ir.AuditDropped))
		}

		// 面板探测（机器模式取首个节点）
		var cli *panel.Client
		timeout := time.Duration(timeoutSec) * time.Second
		if cfg.Machine.Enabled {
			ir.APIMode = "machine"
			if len(cfg.Machine.NodeIDs) > 0 {
				ir.NodeID = cfg.Machine.NodeIDs[0]
				cli = panel.NewMachine(cfg.Machine.APIHost, strconv.Itoa(cfg.Machine.MachineID), ir.NodeID, cfg.Machine.Token, timeout)
			}
		} else {
			ir.NodeID = cfg.Node.NodeID
			ir.NodeType = cfg.Node.NodeType
			cli = panel.NewWithType(cfg.Node.APIHost, cfg.Node.NodeID, cfg.Node.NodeType, cfg.Node.APIKey, timeout)
			if cli.NodeType() != "" {
				ir.APIMode = "v1-uniproxy"
			} else {
				ir.APIMode = "v2"
			}
		}

		if cli != nil {
			pctx, pcancel := context.WithTimeout(ctx, timeout)
			t0 := time.Now()
			node, _, err := cli.Config(pctx)
			ir.PanelRTTMs = time.Since(t0).Milliseconds()
			if err != nil {
				ir.PanelError = err.Error()
				ir.Errors = append(ir.Errors, "面板拉取配置失败: "+err.Error())
				report.Healthy = false
			} else {
				ir.PanelOK = true
				ir.Protocol = node.Protocol
				ir.Security = securityLabel(node)
				ir.Network = node.Network
				ir.ServerPort = node.ServerPort
				ir.SNI = extractNodeSNI(node)
				if panelDate.IsZero() {
					panelDate = cli.LastServerDate()
				}
				if users, uerr := cli.Users(pctx); uerr != nil {
					ir.Warnings = append(ir.Warnings, "拉取用户失败: "+uerr.Error())
				} else {
					ir.Users = len(users)
					if len(users) == 0 {
						ir.Warnings = append(ir.Warnings, "可用用户数为 0（若发生跨协议撞号请配置 node_type）")
					}
				}
				if needsSingbox(node.Protocol) {
					if !cfg.Kernel.Singbox {
						ir.Errors = append(ir.Errors, fmt.Sprintf("协议 %s 需要 kernel.singbox: true", node.Protocol))
						report.Healthy = false
					} else if _, err := exec.LookPath(cfg.Kernel.SingboxBinary); err != nil {
						ir.Errors = append(ir.Errors, fmt.Sprintf("未找到 sing-box 可执行文件 (%s)", cfg.Kernel.SingboxBinary))
						report.Healthy = false
					}
				}
				if node.TLS == panel.SecurityReality {
					rctx, rcancel := context.WithTimeout(ctx, 8*time.Second)
					res := xray.ProbeRealityDest(rctx, node)
					rcancel()
					if res.Applicable {
						okVal := res.OK
						pqcVal := res.PQCSupported
						ir.RealityOK = &okVal
						ir.RealityPQC = &pqcVal
						ir.RealityRTTMs = res.RTT.Milliseconds()
						ir.RealityCertB = res.CertChainBytes
						if !res.OK {
							ir.Errors = append(ir.Errors, "REALITY 伪装目标探活失败: "+res.Detail)
							report.Healthy = false
						} else if !res.PQCSupported {
							ir.Warnings = append(ir.Warnings, fmt.Sprintf("REALITY 伪装目标 %s 未协商 X25519MLKEM768（curve=%s）", res.Dest, res.Curve))
						}
						if res.HasMLDSA65 && !res.MLDSA65Safe {
							ir.Warnings = append(ir.Warnings, fmt.Sprintf("开启了 mldsa65Seed 但伪装证书链仅 %dB (< %dB)", res.CertChainBytes, xray.MinMLDSA65CertChainBytes))
						}
					}
				}
			}
			pcancel()
		}
		if len(ir.Errors) > 0 {
			report.Healthy = false
		}
		report.Instances = append(report.Instances, ir)
	}

	if !panelDate.IsZero() {
		skew := int64(math.Round(time.Since(panelDate).Seconds()))
		report.Host.ClockSkewSec = &skew
		absSkew := skew
		if absSkew < 0 {
			absSkew = -absSkew
		}
		switch {
		case absSkew > 60:
			report.Host.ClockStatus = "critical"
			report.Healthy = false
		case absSkew > 20:
			report.Host.ClockStatus = "warn"
		default:
			report.Host.ClockStatus = "ok"
		}
	}

	if asJSON {
		enc := json.NewEncoder(out)
		enc.SetEscapeHTML(false)
		enc.SetIndent("", "  ")
		return enc.Encode(report)
	}

	fmt.Fprintf(out, "=== xboard-core 系统体检 (%s · %s) ===\n", report.Host.Version, report.Host.OSArch)
	bbrDesc := report.Host.TCPCongestion
	if bbrDesc == "" {
		bbrDesc = "n/a"
	}
	if report.Host.DefaultQdisc != "" {
		bbrDesc += " / " + report.Host.DefaultQdisc
	}
	clockDesc := report.Host.ClockStatus
	if report.Host.ClockSkewSec != nil {
		clockDesc = fmt.Sprintf("%s (与面板时间差 %+ds)", report.Host.ClockStatus, *report.Host.ClockSkewSec)
	}
	fmt.Fprintf(out, "宿主机  : BBR=%v (%s) | 时钟=%s | 自动升级守卫=%v | sing-box=%s\n",
		report.Host.BBREnabled, bbrDesc, clockDesc, report.Host.UpdaterArmed, nonEmptyOr(report.Host.SingboxBinaryPath, "未安装"))

	if len(report.Instances) == 0 {
		fmt.Fprintf(out, "\n未找到配置文件（扫描目录：%s）。可使用 -c /path/to/config.yaml 指定。\n", cfgDir)
		return nil
	}
	fmt.Fprintln(out)
	for _, ir := range report.Instances {
		fmt.Fprintf(out, "[实例 %s] %s  (service=%s healthz=%v auto_upgrade=%v)\n",
			ir.Instance, ir.ConfigPath, nonEmptyOr(ir.ServiceState, "n/a"), ir.HealthzOK, ir.AutoUpgrade)
		if ir.PanelOK {
			fmt.Fprintf(out, "  面板   : OK (%dms) | node_id=%d api=%s | %s/%s/%s :%d | sni=%s | users=%d\n",
				ir.PanelRTTMs, ir.NodeID, ir.APIMode, ir.Protocol, ir.Security, nonEmptyOr(ir.Network, "raw"), ir.ServerPort, nonEmptyOr(ir.SNI, "-"), ir.Users)
		}
		if ir.RealityOK != nil {
			fmt.Fprintf(out, "  REALITY: dest_ok=%v pqc_mlkem768=%v rtt=%dms cert=%dB\n",
				*ir.RealityOK, ir.RealityPQC != nil && *ir.RealityPQC, ir.RealityRTTMs, ir.RealityCertB)
		}
		if ir.ActiveConns != nil {
			dropped := int64(0)
			if ir.AuditDropped != nil {
				dropped = *ir.AuditDropped
			}
			fmt.Fprintf(out, "  监控   : %s | active_conns=%d | audit_dropped=%d\n", ir.APIListen, *ir.ActiveConns, dropped)
		}
		for _, w := range ir.Warnings {
			fmt.Fprintf(out, "  WARN   : %s\n", w)
		}
		for _, e := range ir.Errors {
			fmt.Fprintf(out, "  ERROR  : %s\n", e)
		}
	}
	if report.Healthy {
		fmt.Fprintln(out, "\n结论: 全部体检项正常 ✓")
	} else {
		fmt.Fprintln(out, "\n结论: 存在异常项，请按上方 ERROR 提示处理 ✗")
	}
	return nil
}

func nonEmptyOr(s, fallback string) string {
	if strings.TrimSpace(s) == "" {
		return fallback
	}
	return s
}
