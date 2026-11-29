package xray

import (
	"fmt"
	"strings"

	"github.com/xboard-ng/xboard-core/internal/panel"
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

// buildMemoryUser 把面板用户翻译成 xray proxy.UserManager 所需的 *protocol.MemoryUser。
// 注意 VLESS 必须透传 node.Flow（例如 xtls-rprx-vision），SS-2022 必须构造 shadowsocks_2022.Account。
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
		if strings.HasPrefix(strings.ToLower(node.Cipher), "2022-") {
			user.Account = serial.ToTypedMessage(&shadowsocks_2022.Account{Key: u.UUID})
		} else {
			user.Account = serial.ToTypedMessage(&shadowsocks.Account{Password: u.UUID})
		}
	default:
		return nil, fmt.Errorf("xray: hot update not implemented for protocol %q", node.Protocol)
	}
	return user.ToMemoryUser()
}
