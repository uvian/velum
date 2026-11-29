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
