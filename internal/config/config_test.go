package config

import (
	"os"
	"path/filepath"
	"testing"
)

func write(t *testing.T, body string) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), "config.yaml")
	if err := os.WriteFile(p, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	return p
}

// snake_case 是 YAML 里的常见写法，必须和结构体上的 CamelCase 等价。
func TestLoadAcceptsSnakeCase(t *testing.T) {
	p := write(t, `
log: {level: debug}
node:
  api_host: http://127.0.0.1:8099
  node_id: 7
  api_key: tok
  pull_every: 45
api: {listen: 127.0.0.1:8091, metrics: true}
kernel: {xray: true, singbox: false}
`)
	c, err := Load(p)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if c.Node.APIHost != "http://127.0.0.1:8099" || c.Node.NodeID != 7 || c.Node.APIKey != "tok" {
		t.Fatalf("node 段没解析到：%+v", c.Node)
	}
	if c.Node.PullEvery != 45 || c.Log.Level != "debug" {
		t.Fatalf("标量没解析到：%+v %+v", c.Node, c.Log)
	}
}

func TestLoadAcceptsCamelCase(t *testing.T) {
	p := write(t, `
Log: {Level: info}
Node: {ApiHost: http://p:1, NodeID: 1, ApiKey: t}
Kernel: {Xray: true}
`)
	c, err := Load(p)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if c.Node.NodeID != 1 || c.Node.APIHost != "http://p:1" {
		t.Fatalf("camel 写法没解析到：%+v", c.Node)
	}
}

func TestLoadRejectsEmptyAPIListen(t *testing.T) {
	p := write(t, `
Node: {ApiHost: http://p:1, NodeID: 1, ApiKey: t}
API: {Listen: ""}
Kernel: {Xray: true}
`)
	if _, err := Load(p); err == nil {
		t.Fatal("空 API.Listen 应该报错（等于 0.0.0.0:80）")
	}
}

func TestLoadMachineMode(t *testing.T) {
	p := write(t, `
machine:
  enabled: true
  api_host: http://p:1
  machine_id: 3
  node_ids: [1,2]
  token: t
kernel: {xray: true}
`)
	c, err := Load(p)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if !c.Machine.Enabled || c.Machine.MachineID != 3 || len(c.Machine.NodeIDs) != 2 {
		t.Fatalf("machine 段没解析到：%+v", c.Machine)
	}
}

func TestAliasAllowPrivateTargets(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "c.yaml")
	body := "node:\n  api_host: http://127.0.0.1:8099\n  node_id: 1\n  api_key: k\napi:\n  listen: 127.0.0.1:1\nkernel:\n  xray: true\n  allow_private_targets: true\n"
	if err := os.WriteFile(p, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	c, err := Load(p)
	if err != nil {
		t.Fatalf("load: %v", err)
	}
	if !c.Kernel.AllowPrivateTargets {
		t.Fatal("allow_private_targets 未映射到 Kernel.AllowPrivateTargets")
	}
}

func TestLoadFromEnvWithoutFile(t *testing.T) {
	t.Setenv("XBOARD_API_HOST", "https://ui.example.com")
	t.Setenv("XBOARD_API_KEY", "AR2uQpTT&Aw$aMkY#Uju")
	t.Setenv("XBOARD_NODE_ID", "40")
	t.Setenv("XBOARD_LOG_LEVEL", "warning")
	t.Setenv("XBOARD_REALITY_ALLOW_LEGACY_X25519", "true")
	t.Setenv("XBOARD_AUDIT_ENABLED", "true")
	t.Setenv("XBOARD_AUDIT_FLUSH_EVERY_SEC", "15")

	missing := filepath.Join(t.TempDir(), "does-not-exist.yaml")
	c, err := Load(missing)
	if err != nil {
		t.Fatalf("Load from env failed: %v", err)
	}
	if c.Node.APIHost != "https://ui.example.com" || c.Node.NodeID != 40 || c.Node.APIKey != "AR2uQpTT&Aw$aMkY#Uju" {
		t.Fatalf("unexpected node conf: %+v", c.Node)
	}
	if c.Log.Level != "warning" || !c.Kernel.RealityAllowLegacyX25519 || !c.Audit.Enabled || c.Audit.FlushEverySec != 15 {
		t.Fatalf("unexpected flags: log=%+v kernel=%+v audit=%+v", c.Log, c.Kernel, c.Audit)
	}
}

func TestLoadMachineModeFromEnv(t *testing.T) {
	t.Setenv("XBOARD_MACHINE_ENABLED", "true")
	t.Setenv("XBOARD_API_HOST", "https://ui.example.com")
	t.Setenv("XBOARD_API_KEY", "secret-tok")
	t.Setenv("XBOARD_MACHINE_ID", "5")
	t.Setenv("XBOARD_NODE_IDS", "40, 41,42")

	missing := filepath.Join(t.TempDir(), "no-config.yaml")
	c, err := Load(missing)
	if err != nil {
		t.Fatalf("Load machine from env failed: %v", err)
	}
	if !c.Machine.Enabled || c.Machine.MachineID != 5 || c.Machine.Token != "secret-tok" || len(c.Machine.NodeIDs) != 3 {
		t.Fatalf("unexpected machine conf: %+v", c.Machine)
	}
}

func TestEnvOverridesYAML(t *testing.T) {
	p := write(t, `
node:
  api_host: https://old.example.com
  node_id: 1
  api_key: old-key
kernel:
  xray: true
  reality_allow_legacy_x25519: false
`)
	t.Setenv("XBOARD_REALITY_ALLOW_LEGACY_X25519", "true")
	t.Setenv("XBOARD_AUDIT_ENABLED", "true")

	c, err := Load(p)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if c.Node.NodeID != 1 || !c.Kernel.RealityAllowLegacyX25519 || !c.Audit.Enabled {
		t.Fatalf("env override failed: node=%+v kernel=%+v audit=%+v", c.Node, c.Kernel, c.Audit)
	}
}

func TestGateMaxConnsAndCertConfig(t *testing.T) {
	p := write(t, `
node:
  api_host: https://panel.example.com
  node_id: 2
  api_key: secret
api:
  token: yaml-bearer-tok
gate:
  max_conns_per_user: 256
  max_conns_per_node: 4096
cert:
  dir: /var/lib/velum/certs
  email: ops@example.com
  http_listen: :8080
  renew_before_days: 20
  ech_server_keys: "@/etc/velum/ech.pem"
`)
	c, err := Load(p)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if c.API.Token != "yaml-bearer-tok" {
		t.Fatalf("expected API.Token=yaml-bearer-tok, got %q", c.API.Token)
	}
	if c.Gate.MaxConnsPerUser != 256 || c.Gate.MaxConnsPerNode != 4096 {
		t.Fatalf("expected MaxConnsPerUser=256 MaxConnsPerNode=4096, got %+v", c.Gate)
	}
	if c.Cert.Dir != "/var/lib/velum/certs" || c.Cert.Email != "ops@example.com" || c.Cert.HTTPListen != ":8080" || c.Cert.RenewBeforeDays != 20 || c.Cert.ECHServerKeys != "@/etc/velum/ech.pem" {
		t.Fatalf("unexpected cert conf: %+v", c.Cert)
	}

	t.Run("env overrides", func(t *testing.T) {
		t.Setenv("XBOARD_API_TOKEN", "env-bearer-tok")
		t.Setenv("XBOARD_GATE_MAX_CONNS_PER_USER", "512")
		t.Setenv("XBOARD_GATE_MAX_CONNS_PER_NODE", "8192")
		t.Setenv("XBOARD_CERT_EMAIL", "env@example.com")
		t.Setenv("XBOARD_CERT_ECH_SERVER_KEYS", "AAAA")
		c2, err := Load(p)
		if err != nil {
			t.Fatalf("Load with env: %v", err)
		}
		if c2.API.Token != "env-bearer-tok" || c2.Gate.MaxConnsPerUser != 512 || c2.Gate.MaxConnsPerNode != 8192 || c2.Cert.Email != "env@example.com" || c2.Cert.ECHServerKeys != "AAAA" {
			t.Fatalf("env override failed: api=%+v gate=%+v cert=%+v", c2.API, c2.Gate, c2.Cert)
		}
	})

	bad := write(t, `
node: {api_host: https://panel.example.com, node_id: 2, api_key: secret}
gate: {max_conns_per_user: -1}
`)
	if _, err := Load(bad); err == nil {
		t.Fatal("expected negative max_conns_per_user to fail validation")
	}

	badNode := write(t, `
node: {api_host: https://panel.example.com, node_id: 2, api_key: secret}
gate: {max_conns_per_node: -10}
`)
	if _, err := Load(badNode); err == nil {
		t.Fatal("expected negative max_conns_per_node to fail validation")
	}
}

func TestNodeTypeAndSingboxConfig(t *testing.T) {
	p := write(t, `
node:
  api_host: https://panel.example.com
  node_id: 8
  node_type: vless
  api_key: secret
kernel:
  xray: true
  singbox: true
`)
	c, err := Load(p)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if c.Node.NodeType != "vless" || !c.Kernel.Singbox {
		t.Fatalf("unexpected yaml parse: node=%+v kernel=%+v", c.Node, c.Kernel)
	}

	t.Setenv("XBOARD_NODE_TYPE", "hysteria")
	t.Setenv("XBOARD_KERNEL_SINGBOX", "false")
	t.Setenv("XBOARD_KERNEL_SINGBOX_BINARY", "/usr/local/bin/sing-box")
	c2, err := Load(p)
	if err != nil {
		t.Fatalf("Load env override: %v", err)
	}
	if c2.Node.NodeType != "hysteria" || c2.Kernel.Singbox || c2.Kernel.SingboxBinary != "/usr/local/bin/sing-box" {
		t.Fatalf("unexpected env override: node=%+v kernel=%+v", c2.Node, c2.Kernel)
	}
}

func TestUpgradeConfig(t *testing.T) {
	p := write(t, `
node:
  api_host: https://panel.example.com
  node_id: 1
  api_key: secret
upgrade:
  enabled: true
  trigger_file: /tmp/test-upgrade.want
`)
	c, err := Load(p)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if !c.Upgrade.Enabled || c.Upgrade.TriggerFile != "/tmp/test-upgrade.want" {
		t.Fatalf("unexpected upgrade conf: %+v", c.Upgrade)
	}
	t.Setenv("XBOARD_AUTO_UPGRADE", "false")
	t.Setenv("XBOARD_UPGRADE_TRIGGER_FILE", "/var/lib/velum/legacy.want")
	c2, err := Load(p)
	if err != nil {
		t.Fatalf("Load legacy env: %v", err)
	}
	if c2.Upgrade.Enabled || c2.Upgrade.TriggerFile != "/var/lib/velum/legacy.want" {
		t.Fatalf("unexpected legacy upgrade env override: %+v", c2.Upgrade)
	}

	// VELUM_* takes precedence over legacy XBOARD_*
	t.Setenv("VELUM_AUTO_UPGRADE", "true")
	t.Setenv("VELUM_UPGRADE_TRIGGER_FILE", "/var/lib/velum/custom.want")
	c3, err := Load(p)
	if err != nil {
		t.Fatalf("Load velum env: %v", err)
	}
	if !c3.Upgrade.Enabled || c3.Upgrade.TriggerFile != "/var/lib/velum/custom.want" {
		t.Fatalf("unexpected velum upgrade env override: %+v", c3.Upgrade)
	}
}
