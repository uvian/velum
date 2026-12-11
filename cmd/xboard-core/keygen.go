package main

import (
	"crypto/ecdh"
	"crypto/mldsa"
	"crypto/mlkem"
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"strings"
)

type pqcKeyBundle struct {
	RealityX25519 struct {
		PrivateKey string `json:"private_key"`
		PublicKey  string `json:"public_key"`
		ShortID    string `json:"short_id"`
	} `json:"reality_x25519"`
	RealityMLDSA65 struct {
		Seed   string `json:"mldsa65_seed"`
		Verify string `json:"mldsa65_verify_pqv"`
	} `json:"reality_mldsa65"`
	VLESSEncryptionPQ struct {
		Decryption string `json:"decryption"`
		Encryption string `json:"encryption"`
	} `json:"vless_encryption_mlkem768"`
	AccessAuditOverride string `json:"access_audit_pqc_override"`
}

func generatePQCKeyBundle(nodeMatch string) (*pqcKeyBundle, error) {
	if strings.TrimSpace(nodeMatch) == "" {
		nodeMatch = "*"
	}
	var out pqcKeyBundle

	// 1) REALITY X25519（与 Xray-core `xray x25519` 逐字节对齐：RawURLEncoding + Curve25519 clamping）
	priv := make([]byte, 32)
	if _, err := rand.Read(priv); err != nil {
		return nil, fmt.Errorf("rand x25519: %w", err)
	}
	priv[0] &= 248
	priv[31] &= 127
	priv[31] |= 64
	xKey, err := ecdh.X25519().NewPrivateKey(priv)
	if err != nil {
		return nil, fmt.Errorf("x25519 key: %w", err)
	}
	sid := make([]byte, 8)
	if _, err := rand.Read(sid); err != nil {
		return nil, fmt.Errorf("rand short_id: %w", err)
	}
	out.RealityX25519.PrivateKey = base64.RawURLEncoding.EncodeToString(priv)
	out.RealityX25519.PublicKey = base64.RawURLEncoding.EncodeToString(xKey.PublicKey().Bytes())
	out.RealityX25519.ShortID = hex.EncodeToString(sid)

	// 2) REALITY ML-DSA-65（后量子防伪装签名，对应 Xray `xray mldsa65`）
	var dsaSeed [32]byte
	if _, err := rand.Read(dsaSeed[:]); err != nil {
		return nil, fmt.Errorf("rand mldsa65: %w", err)
	}
	dsaKey, err := mldsa.NewPrivateKey(mldsa.MLDSA65(), dsaSeed[:])
	if err != nil {
		return nil, fmt.Errorf("mldsa65 key: %w", err)
	}
	out.RealityMLDSA65.Seed = base64.RawURLEncoding.EncodeToString(dsaSeed[:])
	out.RealityMLDSA65.Verify = base64.RawURLEncoding.EncodeToString(dsaKey.PublicKey().Bytes())

	// 3) VLESS Encryption Post-Quantum（ML-KEM-768 认证 + 后量子临时密钥交换，对应 Xray `xray vlessenc`）
	var kemSeed [64]byte
	if _, err := rand.Read(kemSeed[:]); err != nil {
		return nil, fmt.Errorf("rand mlkem768: %w", err)
	}
	kemKey, err := mlkem.NewDecapsulationKey768(kemSeed[:])
	if err != nil {
		return nil, fmt.Errorf("mlkem768 key: %w", err)
	}
	serverKeyPQ := base64.RawURLEncoding.EncodeToString(kemSeed[:])
	clientKeyPQ := base64.RawURLEncoding.EncodeToString(kemKey.EncapsulationKey().Bytes())
	out.VLESSEncryptionPQ.Decryption = "mlkem768x25519plus.native.600s." + serverKeyPQ
	out.VLESSEncryptionPQ.Encryption = "mlkem768x25519plus.native.0rtt." + clientKeyPQ

	out.AccessAuditOverride = fmt.Sprintf("%s | pqv=%s | enc=%s",
		strings.TrimSpace(nodeMatch), out.RealityMLDSA65.Verify, out.VLESSEncryptionPQ.Encryption)
	return &out, nil
}

// runKeygenPQC 一键生成 Xray-core v26.x 后量子密钥套装（REALITY X25519 + ML-DSA-65 + VLESS ML-KEM-768），
// 并直接输出可直接粘贴到 Xboard 节点与 AccessAudit 插件 pqc_subscription_overrides 的配置片段。
func runKeygenPQC(args []string, out io.Writer) error {
	filtered := make([]string, 0, len(args))
	for _, a := range args {
		if a == "-keygen-pqc" || a == "--keygen-pqc" {
			continue
		}
		filtered = append(filtered, a)
	}
	fs := flag.NewFlagSet("keygen-pqc", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	var (
		asJSON    bool
		nodeMatch string
	)
	fs.BoolVar(&asJSON, "json", false, "output JSON")
	fs.StringVar(&nodeMatch, "node-match", "*", "node name or host keyword for AccessAudit pqc_subscription_overrides")
	if err := fs.Parse(filtered); err != nil {
		return fmt.Errorf("keygen-pqc flags: %w", err)
	}

	b, err := generatePQCKeyBundle(nodeMatch)
	if err != nil {
		return err
	}
	if asJSON {
		enc := json.NewEncoder(out)
		enc.SetEscapeHTML(false)
		enc.SetIndent("", "  ")
		return enc.Encode(b)
	}

	fmt.Fprintln(out, "=== xboard-core 后量子（PQC）密钥套装（对齐 Xray-core v26.x） ===")
	fmt.Fprintln(out)
	fmt.Fprintln(out, "[1] REALITY X25519 基础密钥对（填入 Xboard 节点 REALITY 配置）")
	fmt.Fprintf(out, "  private_key : %s\n", b.RealityX25519.PrivateKey)
	fmt.Fprintf(out, "  public_key  : %s\n", b.RealityX25519.PublicKey)
	fmt.Fprintf(out, "  short_id    : %s\n", b.RealityX25519.ShortID)
	fmt.Fprintln(out)
	fmt.Fprintln(out, "[2] REALITY ML-DSA-65 后量子防伪装签名（注意：伪装 dest 证书链需 >= 3500B）")
	fmt.Fprintf(out, "  mldsa65Seed (服务端): %s\n", b.RealityMLDSA65.Seed)
	fmt.Fprintf(out, "  pqv / Verify (客户端): %s\n", b.RealityMLDSA65.Verify)
	fmt.Fprintln(out)
	fmt.Fprintln(out, "[3] VLESS Encryption 后量子加密（ML-KEM-768 认证 + 后量子密钥交换）")
	fmt.Fprintf(out, "  decryption (服务端): %s\n", b.VLESSEncryptionPQ.Decryption)
	fmt.Fprintf(out, "  encryption (客户端): %s\n", b.VLESSEncryptionPQ.Encryption)
	fmt.Fprintln(out)
	fmt.Fprintln(out, "[4] AccessAudit 插件「节点后量子订阅覆写规则（pqc_subscription_overrides）」可直接粘贴：")
	fmt.Fprintf(out, "  %s\n", b.AccessAuditOverride)
	return nil
}
