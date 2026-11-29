package xray

import (
	"sync/atomic"
	"time"

	"github.com/xtls/reality"
	applog "github.com/xtls/xray-core/app/log"
	"github.com/xtls/xray-core/app/policy"
	"github.com/xtls/xray-core/infra/conf"
)

var (
	logLevelVal         atomic.Value // string
	allowPrivateTargets atomic.Bool
	strictClientVer     atomic.Bool
	sniffingEnabled     atomic.Bool
)

func init() {
	logLevelVal.Store("warning")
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
	return (&conf.LogConfig{LogLevel: level}).Build()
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
