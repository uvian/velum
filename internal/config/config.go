package config

import (
	"errors"
	"fmt"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/spf13/viper"
)

// Conf 是节点进程的全部本地配置。面板侧的节点参数不在这里，走 panel.NodeInfo 拉取。
type Conf struct {
	Log     LogConf     `mapstructure:"Log"`
	Node    NodeConf    `mapstructure:"Node"`
	Machine MachineConf `mapstructure:"Machine"`
	API     APIConf     `mapstructure:"API"`
	Kernel  KernelConf  `mapstructure:"Kernel"`
	Gate    GateConf    `mapstructure:"Gate"`
	Audit   AuditConf   `mapstructure:"Audit"`
	Cert    CertConf    `mapstructure:"Cert"`
	Upgrade UpgradeConf `mapstructure:"Upgrade"`
}

type LogConf struct {
	Level  string `mapstructure:"Level"`
	Output string `mapstructure:"Output"`
}

type NodeConf struct {
	APIHost string `mapstructure:"ApiHost"`
	NodeID  int    `mapstructure:"NodeID"`
	// NodeType 可选协议限定（如 vless / trojan / vmess / shadowsocks / hysteria / tuic / anytls）。
	// 留空走官方 V2 接口；填写后走官方 V1 UniProxy 接口并携带 node_type，
	// 用于绕开 Xboard 历史迁移导致的 code 与新节点 id 撞号（跨协议拉错节点）问题。
	NodeType  string `mapstructure:"NodeType"`
	APIKey    string `mapstructure:"ApiKey"`
	Timeout   int    `mapstructure:"Timeout"`   // 秒，默认 15
	Retry     int    `mapstructure:"Retry"`     // 默认 3
	PullEvery int    `mapstructure:"PullEvery"` // 秒，默认 60；WS 推送可用时降级为兜底
	// WSInsecure 只在面板的 ws_url 用自签证书时需要打开。
	// 单独一个开关而不是全局 InsecureSkipVerify：TLS 校验一旦全局关掉，
	// 配置下发这条链路（token 就在里面）就没有任何保护了。
	WSInsecure bool `mapstructure:"WsInsecure"`
}

type MachineConf struct {
	Enabled    bool   `mapstructure:"Enabled"`
	WSInsecure bool   `mapstructure:"WsInsecure"`
	MachineID  int    `mapstructure:"MachineID"`
	NodeIDs    []int  `mapstructure:"NodeIDs"`
	Token      string `mapstructure:"Token"`
	APIHost    string `mapstructure:"ApiHost"`
}

type APIConf struct {
	Listen  string `mapstructure:"Listen"`  // 默认 127.0.0.1:8090，仅监听本地
	Metrics bool   `mapstructure:"Metrics"` // /metrics 开关
	Token   string `mapstructure:"Token"`   // 可选 Bearer Token，配置后 /metrics 与 /audit/recent 均强制鉴权（/healthz 保持放行）
}

type KernelConf struct {
	// Xray 用于 vless/vmess/trojan/ss2022 与 REALITY/xhttp；
	// sing-box 用于 anytls/tuic/hysteria2（默认关闭）。
	Xray    bool `mapstructure:"Xray"`
	Singbox bool `mapstructure:"Singbox"`
	// SingboxBinary / SingboxDir：sing-box 走子进程（不是库），这两个是它的可执行文件与工作目录。
	SingboxBinary string `mapstructure:"SingboxBinary"`
	SingboxDir    string `mapstructure:"SingboxDir"`
	// AllowPrivateTargets 放行「客户端 → 节点 → 内网/回环」这类目标。
	// 默认 false：防 SSRF 的最后一道闸；确实需要访问内网（自建监控、内网 API）再打开。
	AllowPrivateTargets bool `mapstructure:"AllowPrivateTargets"`

	// StrictClientVer 把「面板下发的 REALITY minClientVer 会打死 mihomo 系客户端」
	// 从告警升级为启动失败。默认 false（只告警）。
	StrictClientVer bool `mapstructure:"StrictClientVer"`

	// RealityAllowLegacyX25519 控制是否允许未携带 X25519MLKEM768 的客户端回退独立 X25519。
	// 默认 false（严格对齐上游 XTLS/REALITY，配合面板 AccessAudit 插件自动为新版 Mihomo 注入 support-x25519mlkem768）。
	// 迁移过渡期可临时设为 true，防止尚未刷新订阅的客户端断连。
	RealityAllowLegacyX25519 bool `mapstructure:"RealityAllowLegacyX25519"`

	// Sniffing 开启 inbound 的 http/tls/quic 域名嗅探（RouteOnly=true，不篡改目标 IP）。
	// 开启 Audit.Enabled 时会自动启用嗅探以还原访问域名。
	Sniffing bool `mapstructure:"Sniffing"`

	// OutboundStrategy 控制默认 direct 出站的域名解析策略（AsIs / UseIP / UseIPv4 / UseIPv6 / UseIPv4v6 / UseIPv6v4）。
	// 默认 AsIs：让 Go net.Dialer（Happy Eyeballs v2）自适应纯 IPv4 / 双栈宿主机。
	OutboundStrategy string `mapstructure:"OutboundStrategy"`
}

// GateConf 控制设备数限制、防激增与并发连接限制参数。
type GateConf struct {
	// IPv6PrefixLen 将 IPv6 客户端源地址按前缀聚合为一台设备（默认 64，防止 RFC 8981 隐私地址轮换造成设备数暴涨）。
	IPv6PrefixLen int `mapstructure:"IPv6PrefixLen"`
	// IdleGraceSec 某 IP 所有连接关闭后保留在线状态的短宽限期（秒，默认 30）。
	IdleGraceSec int `mapstructure:"IdleGraceSec"`
	// IdleEvictSec 达到设备上限且新 IP 接入时，空闲超过该秒数的无活跃连接旧 IP 可被 LRU 驱逐（秒，默认 15）。
	IdleEvictSec int `mapstructure:"IdleEvictSec"`
	// SyncRemoteDevices 是否融合面板 WS 推来的跨节点 sync.devices 快照（默认 true）。
	SyncRemoteDevices bool `mapstructure:"SyncRemoteDevices"`
	// MaxConnsPerUser 单用户在本节点允许的最大活跃并发连接数（0 = 不限，建议重负载节点按需设为 256~512）。
	MaxConnsPerUser int `mapstructure:"MaxConnsPerUser"`
	// MaxConnsPerNode 单节点允许的最大活跃并发连接总数（0 = 不限，用于保护宿主机端口与 FD 上限）。
	MaxConnsPerNode int `mapstructure:"MaxConnsPerNode"`
}

// AuditConf 控制节点侧分用户访问审计采集、上报与主动封禁规则同步。
type AuditConf struct {
	Enabled           bool   `mapstructure:"Enabled"`           // 总开关（默认 false，建议配合 Xboard AccessAudit 插件开启）
	ReportToPanel     bool   `mapstructure:"ReportToPanel"`     // 是否批量 gzip 上报到 Xboard 插件 API（默认 true）
	ReportPath        string `mapstructure:"ReportPath"`        // 默认 /api/v2/plugin/access-audit/report
	RulesPath         string `mapstructure:"RulesPath"`         // 默认 /api/v2/plugin/access-audit/rules
	BlockSyncEverySec int    `mapstructure:"BlockSyncEverySec"` // 主动封禁规则同步周期秒数（默认 300，下限 5）
	FlushEverySec     int    `mapstructure:"FlushEverySec"`     // 聚合上报间隔秒数（默认 30，下限 5）
	MaxBatch          int    `mapstructure:"MaxBatch"`          // 单批最大记录数（默认 500）
	LocalFile         string `mapstructure:"LocalFile"`         // 可选本地滚动 JSONL 日志路径（空则不写盘）
	LocalMaxMB        int    `mapstructure:"LocalMaxMB"`        // 本地 JSONL 单文件上限 MB（默认 10）
}

// CertConf 控制节点侧 ACME 自动证书签发（HTTP-01 / DNS-01）、到期续期与服务端 ECH 密钥。
type CertConf struct {
	Dir             string `mapstructure:"Dir"`             // 证书与 ACME 账户密钥存储目录（默认 run/certs）
	Email           string `mapstructure:"Email"`           // 默认 ACME 联系邮箱（面板 cert_config.email 为空时兜底）
	DirectoryURL    string `mapstructure:"DirectoryURL"`    // ACME CA 目录地址（空则使用 Let's Encrypt 生产环境）
	HTTPListen      string `mapstructure:"HTTPListen"`      // HTTP-01 临时校验监听地址（默认 :80）
	RenewBeforeDays int    `mapstructure:"RenewBeforeDays"` // 到期前多少天触发自动续期（默认 30）
	ECHServerKeys   string `mapstructure:"ECHServerKeys"`   // 可选非 REALITY TLS 服务端 ECH 私钥（base64 或文件路径）
}

// UpgradeConf 控制面板下发目标版本时的特权分离自动升级触发器。
// 节点进程本身以非 root 只读权限运行，只负责把经严格 semver 校验的目标版本号写入 TriggerFile；
// 实际下载、SHA256 校验、-smoke 自检、二进制替换与 10 秒健康检查回滚由独立 root systemd path 单元执行。
type UpgradeConf struct {
	Enabled     bool   `mapstructure:"Enabled"`     // 默认 false（按需通过 install.sh --enable-auto-upgrade 开启）
	TriggerFile string `mapstructure:"TriggerFile"` // 默认 /var/lib/velum/upgrade.want
}

func defaults() *Conf {
	return &Conf{
		Log:    LogConf{Level: "info"},
		Node:   NodeConf{Timeout: 15, Retry: 3, PullEvery: 60},
		API:    APIConf{Listen: "127.0.0.1:8090", Metrics: true},
		Kernel: KernelConf{Xray: true, SingboxBinary: "sing-box", SingboxDir: "run/singbox", OutboundStrategy: "AsIs"},
		Gate: GateConf{
			IPv6PrefixLen:     64,
			IdleGraceSec:      30,
			IdleEvictSec:      15,
			SyncRemoteDevices: true,
			MaxConnsPerUser:   0,
		},
		Audit: AuditConf{
			Enabled:           false,
			ReportToPanel:     true,
			ReportPath:        "/api/v2/plugin/access-audit/report",
			RulesPath:         "/api/v2/plugin/access-audit/rules",
			BlockSyncEverySec: 300,
			FlushEverySec:     30,
			MaxBatch:          500,
			LocalMaxMB:        10,
		},
		Cert: CertConf{
			Dir:             "run/certs",
			HTTPListen:      ":80",
			RenewBeforeDays: 30,
		},
		Upgrade: UpgradeConf{
			Enabled:     false,
			TriggerFile: "/var/lib/velum/upgrade.want",
		},
	}
}

// Load 读取 YAML 并做最小校验；若未提供配置文件（或文件不存在）但设置了 VELUM_API_HOST / XBOARD_API_HOST / API_HOST
// 环境变量，则直接以纯环境变量模式启动（方便 Docker / docker-compose 零配置文件部署）。
func Load(path string) (*Conf, error) {
	c := defaults()
	if strings.TrimSpace(path) != "" {
		f, err := os.Open(path)
		if err != nil {
			if !errors.Is(err, os.ErrNotExist) || !hasEnvConfig() {
				return nil, fmt.Errorf("open config: %w", err)
			}
		} else {
			_ = f.Close()
			v := viper.New()
			v.SetConfigFile(path)
			if err := v.ReadInConfig(); err != nil {
				return nil, fmt.Errorf("read config: %w", err)
			}
			applyAliases(v)
			if err := v.Unmarshal(c); err != nil {
				return nil, fmt.Errorf("unmarshal config: %w", err)
			}
		}
	}
	if err := c.applyEnv(); err != nil {
		return nil, err
	}
	if err := c.validate(); err != nil {
		return nil, err
	}
	return c, nil
}

func hasEnvConfig() bool {
	return envFirst("VELUM_API_HOST", "XBOARD_API_HOST", "API_HOST") != ""
}

func envFirst(keys ...string) string {
	for _, k := range keys {
		if v, ok := os.LookupEnv(k); ok && strings.TrimSpace(v) != "" {
			return strings.TrimSpace(v)
		}
	}
	return ""
}

func parseEnvBool(keys ...string) (bool, bool, error) {
	raw := envFirst(keys...)
	if raw == "" {
		return false, false, nil
	}
	b, err := strconv.ParseBool(raw)
	if err != nil {
		return false, false, fmt.Errorf("invalid bool env %s=%q: %w", keys[0], raw, err)
	}
	return b, true, nil
}

func parseEnvInt(keys ...string) (int, bool, error) {
	raw := envFirst(keys...)
	if raw == "" {
		return 0, false, nil
	}
	n, err := strconv.Atoi(raw)
	if err != nil {
		return 0, false, fmt.Errorf("invalid int env %s=%q: %w", keys[0], raw, err)
	}
	return n, true, nil
}

func (c *Conf) applyEnv() error {
	if v := envFirst("VELUM_LOG_LEVEL", "XBOARD_LOG_LEVEL", "LOG_LEVEL"); v != "" {
		c.Log.Level = v
	}
	if v := envFirst("VELUM_API_LISTEN", "XBOARD_API_LISTEN"); v != "" {
		c.API.Listen = v
	}
	if v := envFirst("VELUM_API_TOKEN", "XBOARD_API_TOKEN"); v != "" {
		c.API.Token = v
	}
	if b, ok, err := parseEnvBool("VELUM_MACHINE_ENABLED", "XBOARD_MACHINE_ENABLED"); err != nil {
		return err
	} else if ok {
		c.Machine.Enabled = b
	}

	host := envFirst("VELUM_API_HOST", "XBOARD_API_HOST", "API_HOST")
	key := envFirst("VELUM_API_KEY", "VELUM_TOKEN", "XBOARD_API_KEY", "API_KEY", "XBOARD_TOKEN", "SERVER_TOKEN")
	if c.Machine.Enabled {
		if host != "" {
			c.Machine.APIHost = host
		}
		if key != "" {
			c.Machine.Token = key
		}
		if n, ok, err := parseEnvInt("VELUM_MACHINE_ID", "XBOARD_MACHINE_ID", "MACHINE_ID"); err != nil {
			return err
		} else if ok {
			c.Machine.MachineID = n
		}
		if raw := envFirst("VELUM_NODE_IDS", "XBOARD_NODE_IDS", "NODE_IDS"); raw != "" {
			parts := strings.Split(raw, ",")
			ids := make([]int, 0, len(parts))
			for _, p := range parts {
				p = strings.TrimSpace(p)
				if p == "" {
					continue
				}
				id, err := strconv.Atoi(p)
				if err != nil {
					return fmt.Errorf("invalid VELUM_NODE_IDS entry %q: %w", p, err)
				}
				ids = append(ids, id)
			}
			c.Machine.NodeIDs = ids
		}
	} else {
		if host != "" {
			c.Node.APIHost = host
		}
		if key != "" {
			c.Node.APIKey = key
		}
		if n, ok, err := parseEnvInt("VELUM_NODE_ID", "XBOARD_NODE_ID", "NODE_ID"); err != nil {
			return err
		} else if ok {
			c.Node.NodeID = n
		}
		if v := envFirst("VELUM_NODE_TYPE", "XBOARD_NODE_TYPE", "NODE_TYPE"); v != "" {
			c.Node.NodeType = v
		}
	}

	if n, ok, err := parseEnvInt("VELUM_PULL_EVERY", "XBOARD_PULL_EVERY"); err != nil {
		return err
	} else if ok {
		c.Node.PullEvery = n
	}
	if b, ok, err := parseEnvBool("VELUM_KERNEL_SINGBOX", "XBOARD_KERNEL_SINGBOX"); err != nil {
		return err
	} else if ok {
		c.Kernel.Singbox = b
	}
	if v := envFirst("VELUM_KERNEL_SINGBOX_BINARY", "XBOARD_KERNEL_SINGBOX_BINARY"); v != "" {
		c.Kernel.SingboxBinary = v
	}
	if b, ok, err := parseEnvBool("VELUM_REALITY_ALLOW_LEGACY_X25519", "XBOARD_REALITY_ALLOW_LEGACY_X25519"); err != nil {
		return err
	} else if ok {
		c.Kernel.RealityAllowLegacyX25519 = b
	}
	if b, ok, err := parseEnvBool("VELUM_ALLOW_PRIVATE_TARGETS", "XBOARD_ALLOW_PRIVATE_TARGETS"); err != nil {
		return err
	} else if ok {
		c.Kernel.AllowPrivateTargets = b
	}
	if b, ok, err := parseEnvBool("VELUM_SNIFFING", "XBOARD_SNIFFING"); err != nil {
		return err
	} else if ok {
		c.Kernel.Sniffing = b
	}
	if v := envFirst("VELUM_OUTBOUND_STRATEGY", "XBOARD_OUTBOUND_STRATEGY"); v != "" {
		c.Kernel.OutboundStrategy = v
	}
	if b, ok, err := parseEnvBool("VELUM_AUDIT_ENABLED", "XBOARD_AUDIT_ENABLED"); err != nil {
		return err
	} else if ok {
		c.Audit.Enabled = b
	}
	if b, ok, err := parseEnvBool("VELUM_AUDIT_REPORT_TO_PANEL", "XBOARD_AUDIT_REPORT_TO_PANEL"); err != nil {
		return err
	} else if ok {
		c.Audit.ReportToPanel = b
	}
	if v := envFirst("VELUM_AUDIT_LOCAL_FILE", "XBOARD_AUDIT_LOCAL_FILE"); v != "" {
		c.Audit.LocalFile = v
	}
	if n, ok, err := parseEnvInt("VELUM_AUDIT_FLUSH_EVERY_SEC", "XBOARD_AUDIT_FLUSH_EVERY_SEC"); err != nil {
		return err
	} else if ok {
		c.Audit.FlushEverySec = n
	}
	if n, ok, err := parseEnvInt("VELUM_AUDIT_BLOCK_SYNC_EVERY_SEC", "XBOARD_AUDIT_BLOCK_SYNC_EVERY_SEC"); err != nil {
		return err
	} else if ok {
		c.Audit.BlockSyncEverySec = n
	}
	if n, ok, err := parseEnvInt("VELUM_GATE_MAX_CONNS_PER_USER", "XBOARD_GATE_MAX_CONNS_PER_USER"); err != nil {
		return err
	} else if ok {
		c.Gate.MaxConnsPerUser = n
	}
	if n, ok, err := parseEnvInt("VELUM_GATE_MAX_CONNS_PER_NODE", "XBOARD_GATE_MAX_CONNS_PER_NODE"); err != nil {
		return err
	} else if ok {
		c.Gate.MaxConnsPerNode = n
	}
	if v := envFirst("VELUM_CERT_DIR", "XBOARD_CERT_DIR"); v != "" {
		c.Cert.Dir = v
	}
	if v := envFirst("VELUM_CERT_EMAIL", "XBOARD_CERT_EMAIL"); v != "" {
		c.Cert.Email = v
	}
	if v := envFirst("VELUM_CERT_DIRECTORY_URL", "XBOARD_CERT_DIRECTORY_URL"); v != "" {
		c.Cert.DirectoryURL = v
	}
	if v := envFirst("VELUM_CERT_HTTP_LISTEN", "XBOARD_CERT_HTTP_LISTEN"); v != "" {
		c.Cert.HTTPListen = v
	}
	if n, ok, err := parseEnvInt("VELUM_CERT_RENEW_BEFORE_DAYS", "XBOARD_CERT_RENEW_BEFORE_DAYS"); err != nil {
		return err
	} else if ok {
		c.Cert.RenewBeforeDays = n
	}
	if v := envFirst("VELUM_CERT_ECH_SERVER_KEYS", "XBOARD_CERT_ECH_SERVER_KEYS"); v != "" {
		c.Cert.ECHServerKeys = v
	}
	if b, ok, err := parseEnvBool("VELUM_AUTO_UPGRADE", "XBOARD_AUTO_UPGRADE"); err != nil {
		return err
	} else if ok {
		c.Upgrade.Enabled = b
	}
	if v := envFirst("VELUM_UPGRADE_TRIGGER_FILE", "XBOARD_UPGRADE_TRIGGER_FILE"); v != "" {
		c.Upgrade.TriggerFile = v
	}
	return nil
}

func (c *Conf) validate() error {
	if strings.TrimSpace(c.API.Listen) == "" {
		// 空 Addr 在 net/http 里等于 ":http"（0.0.0.0:80），而 /metrics 没有鉴权。
		return fmt.Errorf("API.Listen must not be empty (default 127.0.0.1:8090)")
	}
	if c.Machine.Enabled {
		if c.Machine.APIHost == "" || c.Machine.Token == "" {
			return fmt.Errorf("Machine.Enabled requires ApiHost and Token")
		}
		if len(c.Machine.NodeIDs) == 0 {
			return fmt.Errorf("Machine.Enabled requires at least one NodeID")
		}
	} else if c.Node.APIHost == "" || c.Node.NodeID == 0 {
		return fmt.Errorf("node mode requires Node.ApiHost and Node.NodeID")
	}
	c.Node.NodeType = strings.TrimSpace(c.Node.NodeType)
	if !c.Kernel.Xray && !c.Kernel.Singbox {
		return fmt.Errorf("at least one kernel must be enabled")
	}
	switch strings.ToLower(strings.TrimSpace(c.Kernel.OutboundStrategy)) {
	case "", "asis":
		c.Kernel.OutboundStrategy = "AsIs"
	case "useip":
		c.Kernel.OutboundStrategy = "UseIP"
	case "useipv4":
		c.Kernel.OutboundStrategy = "UseIPv4"
	case "useipv6":
		c.Kernel.OutboundStrategy = "UseIPv6"
	case "useipv4v6":
		c.Kernel.OutboundStrategy = "UseIPv4v6"
	case "useipv6v4":
		c.Kernel.OutboundStrategy = "UseIPv6v4"
	default:
		return fmt.Errorf("invalid Kernel.OutboundStrategy %q (allowed: AsIs, UseIP, UseIPv4, UseIPv6, UseIPv4v6, UseIPv6v4)", c.Kernel.OutboundStrategy)
	}
	if c.Node.Timeout <= 0 {
		c.Node.Timeout = 15
	}
	if c.Node.Retry <= 0 {
		c.Node.Retry = 3
	}
	if c.Node.PullEvery <= 0 {
		c.Node.PullEvery = 60
	}
	if c.Gate.IPv6PrefixLen <= 0 || c.Gate.IPv6PrefixLen > 128 {
		c.Gate.IPv6PrefixLen = 64
	}
	if c.Gate.IdleGraceSec <= 0 {
		c.Gate.IdleGraceSec = 30
	}
	if c.Gate.IdleEvictSec <= 0 {
		c.Gate.IdleEvictSec = 15
	}
	if c.Gate.MaxConnsPerUser < 0 {
		return fmt.Errorf("Gate.MaxConnsPerUser must be >= 0")
	}
	if c.Gate.MaxConnsPerNode < 0 {
		return fmt.Errorf("Gate.MaxConnsPerNode must be >= 0")
	}
	if c.Audit.FlushEverySec <= 0 {
		c.Audit.FlushEverySec = 30
	}
	if c.Audit.BlockSyncEverySec <= 0 {
		c.Audit.BlockSyncEverySec = 300
	}
	if c.Audit.BlockSyncEverySec < 5 {
		c.Audit.BlockSyncEverySec = 5
	}
	if c.Audit.MaxBatch <= 0 {
		c.Audit.MaxBatch = 500
	}
	if c.Audit.LocalMaxMB <= 0 {
		c.Audit.LocalMaxMB = 10
	}
	if strings.TrimSpace(c.Audit.ReportPath) == "" {
		c.Audit.ReportPath = "/api/v2/plugin/access-audit/report"
	}
	if strings.TrimSpace(c.Audit.RulesPath) == "" {
		c.Audit.RulesPath = "/api/v2/plugin/access-audit/rules"
	}
	if strings.TrimSpace(c.Cert.Dir) == "" {
		c.Cert.Dir = "run/certs"
	}
	if strings.TrimSpace(c.Cert.HTTPListen) == "" {
		c.Cert.HTTPListen = ":80"
	}
	if c.Cert.RenewBeforeDays <= 0 {
		c.Cert.RenewBeforeDays = 30
	}
	if strings.TrimSpace(c.Upgrade.TriggerFile) == "" {
		c.Upgrade.TriggerFile = "/var/lib/velum/upgrade.want"
	}
	return nil
}

// Timeout 返回面板请求超时。
func (c *Conf) Timeout() time.Duration { return time.Duration(c.Node.Timeout) * time.Second }

// aliases 让 snake_case 写法和结构体上的 CamelCase 等价。
// 用户大多按 YAML 习惯写 api_host，而 mapstructure tag 是 ApiHost；
// viper 的 key 是小写但不做下划线折叠，所以这里显式搬一次。
var aliases = map[string]string{
	"log.level":                          "Log.Level",
	"log.output":                         "Log.Output",
	"node.api_host":                      "Node.ApiHost",
	"node.node_id":                       "Node.NodeID",
	"node.node_type":                     "Node.NodeType",
	"node.api_key":                       "Node.ApiKey",
	"node.timeout":                       "Node.Timeout",
	"node.retry":                         "Node.Retry",
	"node.pull_every":                    "Node.PullEvery",
	"node.ws_insecure":                   "Node.WsInsecure",
	"machine.enabled":                    "Machine.Enabled",
	"machine.api_host":                   "Machine.ApiHost",
	"machine.machine_id":                 "Machine.MachineID",
	"machine.node_ids":                   "Machine.NodeIDs",
	"machine.token":                      "Machine.Token",
	"machine.ws_insecure":                "Machine.WSInsecure",
	"api.listen":                         "API.Listen",
	"api.metrics":                        "API.Metrics",
	"api.token":                          "API.Token",
	"kernel.xray":                        "Kernel.Xray",
	"kernel.singbox":                     "Kernel.Singbox",
	"kernel.singbox_binary":              "Kernel.SingboxBinary",
	"kernel.singbox_dir":                 "Kernel.SingboxDir",
	"kernel.allow_private_targets":       "Kernel.AllowPrivateTargets",
	"kernel.strict_client_ver":           "Kernel.StrictClientVer",
	"kernel.reality_allow_legacy_x25519": "Kernel.RealityAllowLegacyX25519",
	"kernel.sniffing":                    "Kernel.Sniffing",
	"kernel.outbound_strategy":           "Kernel.OutboundStrategy",
	"gate.ipv6_prefix_len":               "Gate.IPv6PrefixLen",
	"gate.idle_grace_sec":                "Gate.IdleGraceSec",
	"gate.idle_evict_sec":                "Gate.IdleEvictSec",
	"gate.sync_remote_devices":           "Gate.SyncRemoteDevices",
	"gate.max_conns_per_user":            "Gate.MaxConnsPerUser",
	"gate.max_conns_per_node":            "Gate.MaxConnsPerNode",
	"audit.enabled":                      "Audit.Enabled",
	"audit.report_to_panel":              "Audit.ReportToPanel",
	"audit.report_path":                  "Audit.ReportPath",
	"audit.rules_path":                   "Audit.RulesPath",
	"audit.block_sync_every_sec":         "Audit.BlockSyncEverySec",
	"audit.flush_every_sec":              "Audit.FlushEverySec",
	"audit.max_batch":                    "Audit.MaxBatch",
	"audit.local_file":                   "Audit.LocalFile",
	"audit.local_max_mb":                 "Audit.LocalMaxMB",
	"cert.dir":                           "Cert.Dir",
	"cert.email":                         "Cert.Email",
	"cert.directory_url":                 "Cert.DirectoryURL",
	"cert.http_listen":                   "Cert.HTTPListen",
	"cert.renew_before_days":             "Cert.RenewBeforeDays",
	"cert.ech_server_keys":               "Cert.ECHServerKeys",
	"upgrade.enabled":                    "Upgrade.Enabled",
	"upgrade.trigger_file":               "Upgrade.TriggerFile",
}

func applyAliases(v *viper.Viper) {
	for from, to := range aliases {
		if v.IsSet(from) && !v.IsSet(to) {
			v.Set(to, v.Get(from))
		}
	}
}
