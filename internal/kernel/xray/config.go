package xray

import (
	"strings"
	"sync/atomic"
	"time"

	"github.com/xtls/reality"
	applog "github.com/xtls/xray-core/app/log"
	"github.com/xtls/xray-core/app/policy"
	"github.com/xtls/xray-core/infra/conf"
)

var (
	logLevelVal          atomic.Value // string
	outboundStrategyVal  atomic.Value // string
	defaultECHServerKeys atomic.Value // string
	onKickFn             atomic.Value // func(int)
	allowPrivateTargets  atomic.Bool
	strictClientVer      atomic.Bool
	sniffingEnabled      atomic.Bool
)

func init() {
	logLevelVal.Store("warning")
	outboundStrategyVal.Store("AsIs")
	defaultECHServerKeys.Store("")
}

// SetLogLevel 设置 xray 内核日志级别（debug/info/warning/error）。空值保持默认。
func SetLogLevel(level string) {
	if level != "" {
		logLevelVal.Store(level)
	}
}

func currentLogLevel() string {
	if v, ok := logLevelVal.Load().(string); ok && v != "" {
		return v
	}
	return "warning"
}

func logConfig(level string) *applog.Config {
	if level == "" {
		level = "warning"
	}
	cfg := &conf.LogConfig{LogLevel: level}
	// 默认关闭 Xray 每连接一条的 stdout 访问日志，防止 journald / Docker 日志被刷爆并泄露目标域名；
	// 仅在显式开启 debug 日志级别时放开（正常分用户审计走 usergate -> internal/audit 聚合管线）。
	if !strings.EqualFold(level, "debug") {
		cfg.AccessLog = "none"
	}
	return cfg.Build()
}

// SetOutboundStrategy 设置默认 direct 出站的 DomainStrategy（仅允许 Xray 支持的白名单值）。
func SetOutboundStrategy(strategy string) {
	switch strings.ToLower(strings.TrimSpace(strategy)) {
	case "", "asis":
		outboundStrategyVal.Store("AsIs")
	case "useip":
		outboundStrategyVal.Store("UseIP")
	case "useipv4":
		outboundStrategyVal.Store("UseIPv4")
	case "useipv6":
		outboundStrategyVal.Store("UseIPv6")
	case "useipv4v6":
		outboundStrategyVal.Store("UseIPv4v6")
	case "useipv6v4":
		outboundStrategyVal.Store("UseIPv6v4")
	}
}

func currentOutboundStrategy() string {
	if v, ok := outboundStrategyVal.Load().(string); ok && v != "" {
		return v
	}
	return "AsIs"
}

// policyConfig 是所有 inbound 共用的 level-0 策略。
//
// 四个数字来自 Xboard-Node 的生产取值（Handshake 4s / ConnIdle 120s），
// 不要随手改：Handshake 太大给了慢速握手探测更多时间，太小会误杀高延迟移动端。
func policyConfig() *policy.Config {
	return &policy.Config{
		Level: map[uint32]*policy.Policy{
			0: {
				Timeout: &policy.Policy_Timeout{
					Handshake:      second(4 * time.Second),
					ConnectionIdle: second(120 * time.Second),
					UplinkOnly:     second(2 * time.Second),
					DownlinkOnly:   second(4 * time.Second),
				},
				// 用户级上下行统计必须开：gate / usergate 的限速与面板流量上报都靠它。
				Stats: &policy.Policy_Stats{
					UserUplink:   true,
					UserDownlink: true,
				},
				Buffer: &policy.Policy_Buffer{Connection: 128},
			},
		},
	}
}

// second 是 policy 里唯一的时长单位（秒），向上取整避免 0 秒把连接直接掐掉。
func second(d time.Duration) *policy.Second {
	v := uint32((d + time.Second - 1) / time.Second)
	return &policy.Second{Value: v}
}

// SetAllowPrivateTargets 由配置决定是否放行私网目标。
func SetAllowPrivateTargets(v bool) { allowPrivateTargets.Store(v) }

// SetStrictClientVer 由配置决定 minClientVer 越界时是报错还是告警。
func SetStrictClientVer(v bool) { strictClientVer.Store(v) }

// SetRealityAllowLegacyX25519 控制 REALITY 是否允许缺少 X25519MLKEM768 的旧客户端回退独立 X25519。
func SetRealityAllowLegacyX25519(v bool) { reality.SetAllowLegacyX25519(v) }

// SetSniffing 开关入站域名嗅探（RouteOnly=true）。
func SetSniffing(v bool) { sniffingEnabled.Store(v) }

// SetDefaultECHServerKeys 设置非 REALITY TLS 节点的服务端 ECH 密钥兜底值（base64 或文件路径）。
func SetDefaultECHServerKeys(v string) { defaultECHServerKeys.Store(strings.TrimSpace(v)) }

func currentDefaultECHServerKeys() string {
	if v, ok := defaultECHServerKeys.Load().(string); ok {
		return v
	}
	return ""
}

// SetOnKick 注册存量连接被主动踢断时的计数回调（供 /metrics 统计）。
func SetOnKick(fn func(int)) {
	if fn == nil {
		fn = func(int) {}
	}
	onKickFn.Store(fn)
}

func notifyKicked(n int) {
	if n <= 0 {
		return
	}
	if fn, ok := onKickFn.Load().(func(int)); ok && fn != nil {
		fn(n)
	}
}
