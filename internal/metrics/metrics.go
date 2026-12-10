package metrics

import (
	"fmt"
	"net/http"
	"strings"
	"sync/atomic"
	"time"
)

// Registry 是最小可用的指标集合，刻意不引入 prometheus 依赖：
// 输出格式就是 Prometheus 文本协议，抓取端无需任何适配。
type Registry struct {
	started              time.Time
	version              atomic.Value // string
	Reloads              atomic.Int64
	ReloadErrors         atomic.Int64
	GateRejects          atomic.Int64
	ConnLimitRejects     atomic.Int64
	NodeConnLimitRejects atomic.Int64
	KickedConns          atomic.Int64
	ActiveConns          atomic.Int64
	Users                atomic.Int64
	LastPullOK           atomic.Int64 // unix 秒
	KernelRestarts       atomic.Int64
	AuditSent            atomic.Int64
	AuditDropped         atomic.Int64
	AuditBlockRules      atomic.Int64
	RealityDestOK        atomic.Int64 // -1 未探测 / 0 异常 / 1 正常
	RealityDestRTTMs     atomic.Int64
	RealityDestPQC       atomic.Int64 // -1 未探测 / 0 仅经典曲线 / 1 协商 X25519MLKEM768
	RealityDestCertBytes atomic.Int64 // 0 未探测 / >0 伪装目标证书链总字节数
	CertExpiryTimestamp  atomic.Int64 // 0 未启用 / >0 托管 TLS 证书过期 Unix 秒
}

func New() *Registry {
	r := &Registry{started: time.Now()}
	r.RealityDestOK.Store(-1)
	r.RealityDestPQC.Store(-1)
	return r
}

// SetVersion 记录二进制版本号以暴露 xboard_core_build_info 指标。
func (r *Registry) SetVersion(v string) {
	if v != "" {
		r.version.Store(v)
	}
}

func escapeLabel(s string) string {
	s = strings.ReplaceAll(s, `\`, `\\`)
	s = strings.ReplaceAll(s, `"`, `\"`)
	s = strings.ReplaceAll(s, "\n", `\n`)
	return s
}

func (r *Registry) Handler() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/plain; version=0.0.4")
		if v, ok := r.version.Load().(string); ok && v != "" {
			fmt.Fprintf(w, "# HELP xboard_core_build_info Build version metadata.\n# TYPE xboard_core_build_info gauge\nxboard_core_build_info{version=\"%s\"} 1\n", escapeLabel(v))
		}
		fmt.Fprintf(w, "# HELP xboard_core_uptime_seconds Process uptime.\n# TYPE xboard_core_uptime_seconds gauge\nxboard_core_uptime_seconds %d\n", int64(time.Since(r.started).Seconds()))
		for _, m := range []struct {
			name, help string
			v          int64
		}{
			{"xboard_core_config_reloads_total", "Config reload attempts.", r.Reloads.Load()},
			{"xboard_core_config_reload_errors_total", "Config reload failures.", r.ReloadErrors.Load()},
			{"xboard_core_gate_rejects_total", "Connections rejected by user gate (device/connection limit or unknown user).", r.GateRejects.Load()},
			{"xboard_core_conn_limit_rejects_total", "Connections rejected by per-user concurrent connection limit.", r.ConnLimitRejects.Load()},
			{"xboard_core_node_conn_limit_rejects_total", "Connections rejected by per-node concurrent connection limit.", r.NodeConnLimitRejects.Load()},
			{"xboard_core_kicked_conns_total", "Active connections immediately revoked on user removal or node shutdown.", r.KickedConns.Load()},
			{"xboard_core_active_conns", "Connections currently held by the xray usergate hook.", r.ActiveConns.Load()},
			{"xboard_core_users", "Users loaded in kernel.", r.Users.Load()},
			{"xboard_core_last_pull_ok_timestamp", "Last successful panel pull.", r.LastPullOK.Load()},
			{"xboard_core_kernel_restarts_total", "Kernel instance restarts.", r.KernelRestarts.Load()},
			{"xboard_core_audit_sent_total", "Aggregated access audit records reported to panel.", r.AuditSent.Load()},
			{"xboard_core_audit_dropped_total", "Access audit events or batches dropped under backpressure.", r.AuditDropped.Load()},
			{"xboard_core_audit_block_rules", "Active domain/IP block rules synced from AccessAudit plugin.", r.AuditBlockRules.Load()},
		} {
			fmt.Fprintf(w, "# HELP %s %s\n# TYPE %s gauge\n%s %d\n", m.name, m.help, m.name, m.name, m.v)
		}
		if ok := r.RealityDestOK.Load(); ok >= 0 {
			fmt.Fprintf(w, "# HELP xboard_core_reality_dest_ok Whether REALITY dest TLS 1.3 health probe succeeded (1=ok, 0=degraded).\n# TYPE xboard_core_reality_dest_ok gauge\nxboard_core_reality_dest_ok %d\n", ok)
			fmt.Fprintf(w, "# HELP xboard_core_reality_dest_rtt_ms REALITY dest TLS 1.3 handshake RTT in milliseconds.\n# TYPE xboard_core_reality_dest_rtt_ms gauge\nxboard_core_reality_dest_rtt_ms %d\n", r.RealityDestRTTMs.Load())
		}
		if pqc := r.RealityDestPQC.Load(); pqc >= 0 {
			fmt.Fprintf(w, "# HELP xboard_core_reality_dest_pqc Whether REALITY dest negotiated hybrid post-quantum X25519MLKEM768 (1=yes, 0=no).\n# TYPE xboard_core_reality_dest_pqc gauge\nxboard_core_reality_dest_pqc %d\n", pqc)
		}
		if cb := r.RealityDestCertBytes.Load(); cb > 0 {
			fmt.Fprintf(w, "# HELP xboard_core_reality_dest_cert_bytes REALITY dest certificate chain total DER bytes (>=3500 recommended for ML-DSA-65).\n# TYPE xboard_core_reality_dest_cert_bytes gauge\nxboard_core_reality_dest_cert_bytes %d\n", cb)
		}
		if exp := r.CertExpiryTimestamp.Load(); exp > 0 {
			fmt.Fprintf(w, "# HELP xboard_core_cert_expiry_timestamp Managed TLS certificate expiration unix timestamp.\n# TYPE xboard_core_cert_expiry_timestamp gauge\nxboard_core_cert_expiry_timestamp %d\n", exp)
		}
	})
}
