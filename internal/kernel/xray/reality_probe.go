package xray

import (
	"context"
	"crypto/tls"
	"fmt"
	"net"
	"time"

	"github.com/xboard-ng/xboard-core/internal/panel"
)

// MinMLDSA65CertChainBytes 是 Xray-core 文档建议开启 REALITY ML-DSA-65 抗量子签名时
// 伪装目标站点证书链最小总字节数（后量子签名体积较大，过小证书会破坏伪装包长特征）。
const MinMLDSA65CertChainBytes = 3500

// RealityProbeResult 记录 REALITY dest 伪装站点的 TLS 1.3 + h2 + 后量子协商与证书体量健康探测结果。
type RealityProbeResult struct {
	Applicable     bool
	Dest           string
	ServerName     string
	OK             bool
	RTT            time.Duration
	ALPN           string
	Curve          string
	PQCSupported   bool
	CertChainBytes int
	HasMLDSA65     bool
	MLDSA65Safe    bool
	Detail         string
}

// ProbeRealityDest 主动探测 REALITY 节点的 dest 回落站点：
// 验证 TCP 连通性、TLS 1.3 握手、服务端证书有效性、ALPN h2 协商、
// 混合后量子 X25519MLKEM768 支持、证书链字节数（ML-DSA-65 >= 3500B 护栏）以及 RTT。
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
	res := probeRealityTarget(ctx, dest, names[0], nil)
	res.HasMLDSA65 = rs.Mldsa65Seed != ""
	if res.OK && res.HasMLDSA65 && !res.MLDSA65Safe {
		res.Detail = fmt.Sprintf("%s; WARNING: mldsa65Seed enabled but dest cert chain is %dB (< %dB recommended)",
			res.Detail, res.CertChainBytes, MinMLDSA65CertChainBytes)
	}
	return res
}

func probeRealityTarget(ctx context.Context, dest, serverName string, cfgOverride *tls.Config) RealityProbeResult {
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
	tlsCfg := &tls.Config{
		ServerName: serverName,
		MinVersion: tls.VersionTLS13,
		NextProtos: []string{"h2", "http/1.1"},
	}
	if cfgOverride != nil {
		tlsCfg = cfgOverride.Clone()
		if tlsCfg.ServerName == "" {
			tlsCfg.ServerName = serverName
		}
		if tlsCfg.MinVersion == 0 {
			tlsCfg.MinVersion = tls.VersionTLS13
		}
		if len(tlsCfg.NextProtos) == 0 {
			tlsCfg.NextProtos = []string{"h2", "http/1.1"}
		}
	}
	tlsConn := tls.Client(rawConn, tlsCfg)
	defer tlsConn.Close()

	if err := tlsConn.HandshakeContext(pctx); err != nil {
		res.RTT = time.Since(start)
		res.Detail = fmt.Sprintf("tls1.3 handshake failed: %v", err)
		return res
	}
	res.RTT = time.Since(start)
	cs := tlsConn.ConnectionState()
	res.ALPN = cs.NegotiatedProtocol
	res.Curve = curveName(cs.CurveID)
	res.PQCSupported = cs.CurveID == tls.X25519MLKEM768
	for _, cert := range cs.PeerCertificates {
		res.CertChainBytes += len(cert.Raw)
	}
	res.MLDSA65Safe = res.CertChainBytes >= MinMLDSA65CertChainBytes

	if cs.Version != tls.VersionTLS13 {
		res.Detail = fmt.Sprintf("negotiated TLS version 0x%x != TLS 1.3", cs.Version)
		return res
	}
	res.OK = true
	if res.ALPN != "h2" {
		res.Detail = fmt.Sprintf("tls1.3 ok (curve=%s cert=%dB) but ALPN=%q (h2 recommended for REALITY)", res.Curve, res.CertChainBytes, res.ALPN)
	} else {
		res.Detail = fmt.Sprintf("tls1.3 + h2 ok (curve=%s cert=%dB)", res.Curve, res.CertChainBytes)
	}
	return res
}

func curveName(id tls.CurveID) string {
	switch id {
	case tls.X25519MLKEM768:
		return "X25519MLKEM768"
	case tls.X25519:
		return "X25519"
	case tls.CurveP256:
		return "P-256"
	case tls.CurveP384:
		return "P-384"
	case tls.CurveP521:
		return "P-521"
	case 0:
		return "unknown"
	default:
		return fmt.Sprintf("CurveID(0x%x)", uint16(id))
	}
}
