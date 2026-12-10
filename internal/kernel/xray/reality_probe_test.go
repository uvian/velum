package xray

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"math/big"
	"net"
	"testing"
	"time"

	"github.com/xboard-ng/xboard-core/internal/panel"
)

func TestProbeRealityDestNonRealityNotApplicable(t *testing.T) {
	res := ProbeRealityDest(context.Background(), &panel.NodeConfig{Protocol: "vless", TLS: panel.SecurityNone})
	if res.Applicable {
		t.Fatalf("non-REALITY node should not be applicable: %+v", res)
	}
}

func TestProbeRealityTargetUnreachableFailsGracefully(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := ln.Addr().String()
	_ = ln.Close()

	res := probeRealityTarget(context.Background(), addr, "example.com", nil)
	if !res.Applicable || res.OK {
		t.Fatalf("expected unreachable probe failure, got %+v", res)
	}
}

func TestLogConfigDisablesAccessLogUnlessDebug(t *testing.T) {
	warnCfg := logConfig("warning")
	if warnCfg.AccessLogType.String() != "None" {
		t.Fatalf("expected AccessLogType=None for warning level, got %s", warnCfg.AccessLogType.String())
	}
	infoCfg := logConfig("info")
	if infoCfg.AccessLogType.String() != "None" {
		t.Fatalf("expected AccessLogType=None for info level, got %s", infoCfg.AccessLogType.String())
	}
	debugCfg := logConfig("debug")
	if debugCfg.AccessLogType.String() != "Console" {
		t.Fatalf("expected AccessLogType=Console for debug level, got %s", debugCfg.AccessLogType.String())
	}
}

func TestProbeRealityTargetTLS12Rejected(t *testing.T) {
	priv, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	tmpl := &x509.Certificate{
		SerialNumber: big.NewInt(1),
		Subject:      pkix.Name{CommonName: "127.0.0.1"},
		NotBefore:    time.Now().Add(-time.Hour),
		NotAfter:     time.Now().Add(time.Hour),
		IPAddresses:  []net.IP{net.ParseIP("127.0.0.1")},
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &priv.PublicKey, priv)
	if err != nil {
		t.Fatal(err)
	}
	cert := tls.Certificate{Certificate: [][]byte{der}, PrivateKey: priv}
	ln, err := tls.Listen("tcp", "127.0.0.1:0", &tls.Config{
		Certificates: []tls.Certificate{cert},
		MaxVersion:   tls.VersionTLS12,
	})
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			go func(conn net.Conn) {
				defer conn.Close()
				_ = conn.(*tls.Conn).Handshake()
			}(c)
		}
	}()

	res := probeRealityTarget(context.Background(), ln.Addr().String(), "127.0.0.1", nil)
	if res.OK {
		t.Fatalf("TLS 1.2-only server must fail TLS 1.3 probe: %+v", res)
	}
}

func TestProbeRealityTargetPQCAndCertChainSize(t *testing.T) {
	priv, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	tmpl := &x509.Certificate{
		SerialNumber: big.NewInt(2),
		Subject:      pkix.Name{CommonName: "127.0.0.1"},
		NotBefore:    time.Now().Add(-time.Hour),
		NotAfter:     time.Now().Add(time.Hour),
		IPAddresses:  []net.IP{net.ParseIP("127.0.0.1")},
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &priv.PublicKey, priv)
	if err != nil {
		t.Fatal(err)
	}
	pool := x509.NewCertPool()
	parsed, err := x509.ParseCertificate(der)
	if err != nil {
		t.Fatal(err)
	}
	pool.AddCert(parsed)
	cert := tls.Certificate{Certificate: [][]byte{der}, PrivateKey: priv}

	startServer := func(t *testing.T, curves []tls.CurveID) string {
		t.Helper()
		ln, err := tls.Listen("tcp", "127.0.0.1:0", &tls.Config{
			Certificates:     []tls.Certificate{cert},
			MinVersion:       tls.VersionTLS13,
			NextProtos:       []string{"h2"},
			CurvePreferences: curves,
		})
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = ln.Close() })
		go func() {
			for {
				c, err := ln.Accept()
				if err != nil {
					return
				}
				go func(conn net.Conn) {
					defer conn.Close()
					_ = conn.(*tls.Conn).Handshake()
				}(c)
			}
		}()
		return ln.Addr().String()
	}

	t.Run("PQC X25519MLKEM768 negotiated", func(t *testing.T) {
		addr := startServer(t, []tls.CurveID{tls.X25519MLKEM768, tls.X25519})
		res := probeRealityTarget(context.Background(), addr, "127.0.0.1", &tls.Config{RootCAs: pool})
		if !res.OK {
			t.Fatalf("expected OK probe, got %+v", res)
		}
		if res.ALPN != "h2" || !res.PQCSupported || res.Curve != "X25519MLKEM768" {
			t.Fatalf("expected h2 + X25519MLKEM768, got %+v", res)
		}
		if res.CertChainBytes != len(der) {
			t.Fatalf("expected CertChainBytes=%d, got %d", len(der), res.CertChainBytes)
		}
		if res.MLDSA65Safe {
			t.Fatalf("small self-signed cert (%dB) must not be marked MLDSA65Safe", res.CertChainBytes)
		}
	})

	t.Run("Classical X25519 only", func(t *testing.T) {
		addr := startServer(t, []tls.CurveID{tls.X25519})
		res := probeRealityTarget(context.Background(), addr, "127.0.0.1", &tls.Config{RootCAs: pool})
		if !res.OK {
			t.Fatalf("expected OK probe, got %+v", res)
		}
		if res.PQCSupported || res.Curve != "X25519" {
			t.Fatalf("expected non-PQC X25519, got %+v", res)
		}
	})
}
