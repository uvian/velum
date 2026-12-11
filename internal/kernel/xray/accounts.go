package xray

import (
	"encoding/base64"
	"fmt"
	"strings"

	"github.com/uvian/velum/internal/panel"
	"github.com/xtls/xray-core/common/protocol"
	"github.com/xtls/xray-core/common/serial"
	"github.com/xtls/xray-core/proxy/shadowsocks"
	"github.com/xtls/xray-core/proxy/shadowsocks_2022"
	"github.com/xtls/xray-core/proxy/trojan"
	"github.com/xtls/xray-core/proxy/vless"
	"github.com/xtls/xray-core/proxy/vmess"
)

// Email 是 xray 侧的账号标识，也是 usergate 的回调键。
//
// 用 "<uid>.<uuid>" 而不是裸 uuid：面板的 uid 与 uuid 一一对应，但 uuid 可换，
// 拼起来既能反解出 uid（上报流量用），又能在 uuid 变更时自然形成新用户。
func Email(u panel.UserInfo) string { return fmt.Sprintf("%d.%s", u.ID, u.UUID) }

func isSS2022(cipher string) bool {
	return strings.HasPrefix(strings.ToLower(strings.TrimSpace(cipher)), "2022-")
}

// ssCipherType 把面板下发的经典 Shadowsocks 加密方法名映射为 Xray 的 CipherType（与 infra/conf/shadowsocks.go 对齐）。
func ssCipherType(cipher string) shadowsocks.CipherType {
	switch strings.ToLower(strings.TrimSpace(cipher)) {
	case "aes-128-gcm", "aead_aes_128_gcm":
		return shadowsocks.CipherType_AES_128_GCM
	case "aes-256-gcm", "aead_aes_256_gcm":
		return shadowsocks.CipherType_AES_256_GCM
	case "chacha20-poly1305", "aead_chacha20_poly1305", "chacha20-ietf-poly1305":
		return shadowsocks.CipherType_CHACHA20_POLY1305
	case "xchacha20-poly1305", "aead_xchacha20_poly1305", "xchacha20-ietf-poly1305":
		return shadowsocks.CipherType_XCHACHA20_POLY1305
	default:
		return shadowsocks.CipherType_UNKNOWN
	}
}

// ss2022UserKey 把面板用户 UUID 转为 Shadowsocks-2022 多用户 PSK（与官方 Xboard Helper::uuidToBase64 对齐）：
//   - 若传入值本身已是合法且解码后长度恰好等于密钥长度（16/32B）的标准 base64，则原样透传；
//   - 否则截取 UUID 前 16/32 字节做标准 base64（与 Xboard Server::generateServerPassword 逐字节一致）。
func ss2022UserKey(cipher, rawUUID string) (string, error) {
	c := strings.ToLower(strings.TrimSpace(cipher))
	method, err := shadowsocks_2022.GetCipherMethod(c)
	if err != nil {
		return "", fmt.Errorf("shadowsocks: unsupported cipher %q", cipher)
	}
	if method.IsChaCha {
		return "", fmt.Errorf("shadowsocks-2022: cipher %q does not support multi-user in Xray-core; please use 2022-blake3-aes-128-gcm, 2022-blake3-aes-256-gcm, or classic chacha20-ietf-poly1305", c)
	}
	trimmed := strings.TrimSpace(rawUUID)
	if trimmed == "" {
		return "", fmt.Errorf("shadowsocks-2022: empty user uuid")
	}
	if decoded, err := base64.StdEncoding.DecodeString(trimmed); err == nil && len(decoded) == method.KeySaltLength {
		return trimmed, nil
	}
	if len(trimmed) < method.KeySaltLength {
		return "", fmt.Errorf("shadowsocks-2022: user key length %d < required %d bytes for %s", len(trimmed), method.KeySaltLength, method.Name)
	}
	return base64.StdEncoding.EncodeToString([]byte(trimmed[:method.KeySaltLength])), nil
}

// buildMemoryUser 把面板用户翻译成 xray proxy.UserManager 所需的 *protocol.MemoryUser。
// 注意 VLESS 必须透传 node.Flow（例如 xtls-rprx-vision），
// 经典 Shadowsocks 必须携带 CipherType，SS-2022 必须构造 shadowsocks_2022.Account 并按 Xboard 规则派生用户 PSK。
func buildMemoryUser(node *panel.NodeConfig, u panel.UserInfo) (*protocol.MemoryUser, error) {
	user := &protocol.User{Email: Email(u), Level: 0}
	switch node.Protocol {
	case "vless":
		user.Account = serial.ToTypedMessage(&vless.Account{Id: u.UUID, Flow: node.Flow})
	case "vmess":
		user.Account = serial.ToTypedMessage(&vmess.Account{Id: u.UUID})
	case "trojan":
		user.Account = serial.ToTypedMessage(&trojan.Account{Password: u.UUID})
	case "shadowsocks":
		if isSS2022(node.Cipher) {
			key, err := ss2022UserKey(node.Cipher, u.UUID)
			if err != nil {
				return nil, fmt.Errorf("xray: user %d: %w", u.ID, err)
			}
			user.Account = serial.ToTypedMessage(&shadowsocks_2022.Account{Key: key})
		} else {
			ct := ssCipherType(node.Cipher)
			if ct == shadowsocks.CipherType_UNKNOWN {
				return nil, fmt.Errorf("xray: unsupported shadowsocks cipher %q", node.Cipher)
			}
			user.Account = serial.ToTypedMessage(&shadowsocks.Account{
				Password:   u.UUID,
				CipherType: ct,
			})
		}
	default:
		return nil, fmt.Errorf("xray: hot update not implemented for protocol %q", node.Protocol)
	}
	return user.ToMemoryUser()
}
