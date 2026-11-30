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

	res := probeRealityTarget(context.Background(), addr, "example.com")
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

	res := probeRealityTarget(context.Background(), ln.Addr().String(), "127.0.0.1")
	if res.OK {
		t.Fatalf("TLS 1.2-only server must fail TLS 1.3 probe: %+v", res)
	}
}
