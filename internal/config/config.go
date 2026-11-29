package config

import (
	"fmt"
	"os"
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
}

type LogConf struct {
	Level  string `mapstructure:"Level"`
	Output string `mapstructure:"Output"`
}

type NodeConf struct {
	APIHost   string `mapstructure:"ApiHost"`
	NodeID    int    `mapstructure:"NodeID"`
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
}

// GateConf 控制设备数限制与防激增参数。
type GateConf struct {
	// IPv6PrefixLen 将 IPv6 客户端源地址按前缀聚合为一台设备（默认 64，防止 RFC 8981 隐私地址轮换造成设备数暴涨）。
	IPv6PrefixLen int `mapstructure:"IPv6PrefixLen"`
	// IdleGraceSec 某 IP 所有连接关闭后保留在线状态的短宽限期（秒，默认 30）。
	IdleGraceSec int `mapstructure:"IdleGraceSec"`
	// IdleEvictSec 达到设备上限且新 IP 接入时，空闲超过该秒数的无活跃连接旧 IP 可被 LRU 驱逐（秒，默认 15）。
	IdleEvictSec int `mapstructure:"IdleEvictSec"`
	// SyncRemoteDevices 是否融合面板 WS 推来的跨节点 sync.devices 快照（默认 true）。
	SyncRemoteDevices bool `mapstructure:"SyncRemoteDevices"`
}

// AuditConf 控制节点侧分用户访问审计采集与上报。
type AuditConf struct {
	Enabled       bool   `mapstructure:"Enabled"`       // 总开关（默认 false，建议配合 Xboard AccessAudit 插件开启）
	ReportToPanel bool   `mapstructure:"ReportToPanel"` // 是否批量 gzip 上报到 Xboard 插件 API（默认 true）
	ReportPath    string `mapstructure:"ReportPath"`    // 默认 /api/v2/plugin/access-audit/report
	FlushEverySec int    `mapstructure:"FlushEverySec"` // 聚合上报间隔秒数（默认 30，下限 5）
	MaxBatch      int    `mapstructure:"MaxBatch"`      // 单批最大记录数（默认 500）
	LocalFile     string `mapstructure:"LocalFile"`     // 可选本地滚动 JSONL 日志路径（空则不写盘）
	LocalMaxMB    int    `mapstructure:"LocalMaxMB"`    // 本地 JSONL 单文件上限 MB（默认 10）
}

func defaults() *Conf {
	return &Conf{
		Log:    LogConf{Level: "info"},
		Node:   NodeConf{Timeout: 15, Retry: 3, PullEvery: 60},
		API:    APIConf{Listen: "127.0.0.1:8090", Metrics: true},
		Kernel: KernelConf{Xray: true, SingboxBinary: "sing-box", SingboxDir: "run/singbox"},
		Gate: GateConf{
			IPv6PrefixLen:     64,
			IdleGraceSec:      30,
			IdleEvictSec:      15,
			SyncRemoteDevices: true,
		},
		Audit: AuditConf{
			Enabled:       false,
			ReportToPanel: true,
			ReportPath:    "/api/v2/plugin/access-audit/report",
			FlushEverySec: 30,
			MaxBatch:      500,
			LocalMaxMB:    10,
		},
	}
}

// Load 读取 YAML 并做最小校验。缺项填默认值，不向调用方索要信息。
func Load(path string) (*Conf, error) {
	c := defaults()
	f, err := os.Open(path)
	if err != nil {
		return nil, fmt.Errorf("open config: %w", err)
	}
	defer f.Close()

	v := viper.New()
	v.SetConfigFile(path)
	if err := v.ReadInConfig(); err != nil {
		return nil, fmt.Errorf("read config: %w", err)
	}
	applyAliases(v)
	if err := v.Unmarshal(c); err != nil {
		return nil, fmt.Errorf("unmarshal config: %w", err)
	}
	if err := c.validate(); err != nil {
		return nil, err
	}
	return c, nil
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
	if !c.Kernel.Xray && !c.Kernel.Singbox {
		return fmt.Errorf("at least one kernel must be enabled")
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
	if c.Audit.FlushEverySec <= 0 {
		c.Audit.FlushEverySec = 30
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
	"kernel.xray":                        "Kernel.Xray",
	"kernel.singbox":                     "Kernel.Singbox",
	"kernel.singbox_binary":              "Kernel.SingboxBinary",
	"kernel.singbox_dir":                 "Kernel.SingboxDir",
	"kernel.allow_private_targets":       "Kernel.AllowPrivateTargets",
	"kernel.strict_client_ver":           "Kernel.StrictClientVer",
	"kernel.reality_allow_legacy_x25519": "Kernel.RealityAllowLegacyX25519",
	"kernel.sniffing":                    "Kernel.Sniffing",
	"gate.ipv6_prefix_len":               "Gate.IPv6PrefixLen",
	"gate.idle_grace_sec":                "Gate.IdleGraceSec",
	"gate.idle_evict_sec":                "Gate.IdleEvictSec",
	"gate.sync_remote_devices":           "Gate.SyncRemoteDevices",
	"audit.enabled":                      "Audit.Enabled",
	"audit.report_to_panel":              "Audit.ReportToPanel",
	"audit.report_path":                  "Audit.ReportPath",
	"audit.flush_every_sec":              "Audit.FlushEverySec",
	"audit.max_batch":                    "Audit.MaxBatch",
	"audit.local_file":                   "Audit.LocalFile",
	"audit.local_max_mb":                 "Audit.LocalMaxMB",
}

func applyAliases(v *viper.Viper) {
	for from, to := range aliases {
		if v.IsSet(from) && !v.IsSet(to) {
			v.Set(to, v.Get(from))
		}
	}
}
