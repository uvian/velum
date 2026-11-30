package xray

import (
	"context"
	"crypto/tls"
	"fmt"
	"net"
	"time"

	"github.com/xboard-ng/xboard-core/internal/panel"
)

// RealityProbeResult 记录 REALITY dest 伪装站点的 TLS 1.3 + h2 健康探测结果。
type RealityProbeResult struct {
	Applicable bool
	Dest       string
	ServerName string
	OK         bool
	RTT        time.Duration
	ALPN       string
	Detail     string
}

// ProbeRealityDest 主动探测 REALITY 节点的 dest 回落站点：
// 验证 TCP 连通性、TLS 1.3 握手、服务端证书有效性、ALPN h2 协商以及 RTT。
// 该函数绝不阻塞节点数据面，供后台启动与定期（每 6h）巡检使用。
func ProbeRealityDest(ctx context.Context, node *panel.NodeConfig) RealityProbeResult {
	if node == nil || node.TLS != panel.SecurityReality {
		return RealityProbeResult{Applicable: false}
	}
	rs, err := node.Reality()
	if err != nil {
		return RealityProbeResult{Applicable: true, OK: false, Detail: fmt.Sprintf("parse reality_settings: %v", err)}
	}
	names := rs.EffectiveServerNames()
	if len(names) == 0 {
		return RealityProbeResult{Applicable: true, OK: false, Detail: "empty server_names"}
	}
	dest := rs.Dest
	if dest == "" {
		port := rs.ServerPort.Int()
		if port == 0 {
			port = 443
		}
		dest = fmt.Sprintf("%s:%d", names[0], port)
	}
	if _, _, err := net.SplitHostPort(dest); err != nil {
		dest = net.JoinHostPort(dest, "443")
	}
	return probeRealityTarget(ctx, dest, names[0])
}

func probeRealityTarget(ctx context.Context, dest, serverName string) RealityProbeResult {
	res := RealityProbeResult{
		Applicable: true,
		Dest:       dest,
		ServerName: serverName,
	}
	pctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()

	start := time.Now()
	dialer := &net.Dialer{Timeout: 5 * time.Second}
	rawConn, err := dialer.DialContext(pctx, "tcp", dest)
	if err != nil {
		res.RTT = time.Since(start)
		res.Detail = fmt.Sprintf("tcp dial failed: %v", err)
		return res
	}
	tlsConn := tls.Client(rawConn, &tls.Config{
		ServerName: serverName,
		MinVersion: tls.VersionTLS13,
		NextProtos: []string{"h2", "http/1.1"},
	})
	defer tlsConn.Close()

	if err := tlsConn.HandshakeContext(pctx); err != nil {
		res.RTT = time.Since(start)
		res.Detail = fmt.Sprintf("tls1.3 handshake failed: %v", err)
		return res
	}
	res.RTT = time.Since(start)
	cs := tlsConn.ConnectionState()
	res.ALPN = cs.NegotiatedProtocol
	if cs.Version != tls.VersionTLS13 {
		res.Detail = fmt.Sprintf("negotiated TLS version 0x%x != TLS 1.3", cs.Version)
		return res
	}
	res.OK = true
	if res.ALPN != "h2" {
		res.Detail = fmt.Sprintf("tls1.3 ok but ALPN=%q (h2 recommended for REALITY)", res.ALPN)
	} else {
		res.Detail = "tls1.3 + h2 ok"
	}
	return res
}
