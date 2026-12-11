package xray

import (
	"encoding/json"
	"fmt"
	"strings"

	"github.com/uvian/velum/internal/panel"
	"github.com/xtls/xray-core/app/dispatcher"
	"github.com/xtls/xray-core/app/proxyman"
	"github.com/xtls/xray-core/app/stats"
	xnet "github.com/xtls/xray-core/common/net"
	"github.com/xtls/xray-core/common/serial"
	"github.com/xtls/xray-core/core"
	"github.com/xtls/xray-core/infra/conf"
	"github.com/xtls/xray-core/proxy/shadowsocks"
	"github.com/xtls/xray-core/proxy/shadowsocks_2022"
)

// Build 把面板的扁平 NodeConfig 翻译成 xray 的 core.Config。
//
// 装配走上游 infra/conf（InboundDetourConfig / OutboundDetourConfig / StreamConfig），
// 而不是手搓 proto：v26 把传输与安全配置统一改成 TypedMessage 列表，字段级 API 变动频繁，
// conf 这层是上游自己维护的 JSON→proto 翻译器，跟着它升级成本最低，也仍然保有编译期检查。
//
// 安全默认集中在 buildStream / buildTLS / buildReality：面板下发什么都绕不过去
// （MPTCP 关闭、REALITY 前置校验、已删传输拦截、minClientVer 拒发）。
func Build(node *panel.NodeConfig, users []panel.UserInfo) (*core.Config, error) {
	if node == nil {
		return nil, fmt.Errorf("xray: empty node config")
	}
	inbound, err := buildInbound(node, users)
	if err != nil {
		return nil, err
	}
	custom, err := buildCustomOutbounds(node)
	if err != nil {
		return nil, err
	}
	allowPrivate := allowPrivateTargets.Load()
	outbound, err := buildOutbounds(allowPrivate, custom)
	if err != nil {
		return nil, err
	}
	known := map[string]bool{outboundTagDirect: true, outboundTagBlock: true}
	for _, ob := range custom {
		known[ob.Tag] = true
	}
	// 路由必须在出站确定之后编译：规则里的 outboundTag 要能对上真实存在的出站。
	routerCfg, err := buildRouting(node, known, allowPrivate)
	if err != nil {
		return nil, err
	}

	apps := []*serial.TypedMessage{
		serial.ToTypedMessage(logConfig(currentLogLevel())),
		serial.ToTypedMessage(&proxyman.InboundConfig{}),
		serial.ToTypedMessage(&proxyman.OutboundConfig{}),
		serial.ToTypedMessage(policyConfig()),
		serial.ToTypedMessage(&stats.Config{}),
		// 关键：必须显式塞 dispatcher 的 Config，vendored xray 的 usergate 钩子才会被实例化。
		serial.ToTypedMessage(&dispatcher.Config{}),
	}
	if routerCfg != nil {
		// 面板 routes / custom_routes 只有注册 router 才会生效；没配就不注册，少一个攻击面。
		rc, err := routerCfg.Build()
		if err != nil {
			return nil, fmt.Errorf("xray: build router: %w", err)
		}
		apps = append(apps, serial.ToTypedMessage(rc))
	}
	return &core.Config{
		App:      apps,
		Inbound:  []*core.InboundHandlerConfig{inbound},
		Outbound: outbound,
	}, nil
}

func buildInbound(node *panel.NodeConfig, users []panel.UserInfo) (*core.InboundHandlerConfig, error) {
	port := node.ServerPort
	if port <= 0 || port > 65535 {
		return nil, fmt.Errorf("xray: invalid server_port %d", port)
	}
	// 提前校验传输，避免把 h2 这类已删传输交给上游后只得到一条含混的错误。
	if _, err := normalizeNetwork(node.Network); err != nil {
		return nil, err
	}

	settings, err := buildSettings(node, users)
	if err != nil {
		return nil, err
	}
	raw, err := json.Marshal(settings)
	if err != nil {
		return nil, fmt.Errorf("xray: marshal settings: %w", err)
	}
	stream, err := buildStream(node)
	if err != nil {
		return nil, err
	}

	ic := &conf.InboundDetourConfig{
		Protocol: node.Protocol,
		// 只监听单端口；面板的 listen_ip 固定 0.0.0.0，这里不跟随，
		// 需要指定地址时走 conf.yaml 的高级覆盖（M3）。
		PortList:      &conf.PortList{Range: []conf.PortRange{{From: uint32(port), To: uint32(port)}}},
		Tag:           node.Tag,
		Settings:      (*json.RawMessage)(&raw),
		StreamSetting: stream,
	}
	if sniffingEnabled.Load() {
		// RouteOnly=true：仅提取 SNI/Host 供路由和访问审计使用，绝不改写实际出站目标 IP。
		ic.SniffingConfig = &conf.SniffingConfig{
			Enabled:      true,
			DestOverride: conf.StringList{"http", "tls", "quic"},
			RouteOnly:    true,
		}
	}
	handler, err := ic.Build()
	if err != nil {
		return nil, fmt.Errorf("xray: build inbound %s: %w", node.Protocol, err)
	}
	// 上游 infra/conf/shadowsocks.go 在 len(users)==0 时会把 SS-2022 退化为单用户 ServerConfig
	// （既不实现 proxy.UserManager 导致后续无法热更，又会允许持有 server_key 的任意连接进入）；
	// 强制改写为 0 用户的 MultiUserServerConfig，保持拒绝未授权连接且支持无重启热增用户。
	if node.Protocol == "shadowsocks" && isSS2022(node.Cipher) && len(users) == 0 {
		handler.ProxySettings = serial.ToTypedMessage(&shadowsocks_2022.MultiUserServerConfig{
			Method:  strings.ToLower(strings.TrimSpace(node.Cipher)),
			Key:     strings.TrimSpace(node.ServerKey),
			Network: []xnet.Network{xnet.Network_TCP, xnet.Network_UDP},
		})
	}
	return handler, nil
}

// buildSettings 产出各协议的 settings JSON。accounts.go 只负责热更用户时的 protocol.User，
// 这里负责启动配置，两者共用 Email() 作为账号主键。
func buildSettings(node *panel.NodeConfig, users []panel.UserInfo) (map[string]any, error) {
	switch node.Protocol {
	case "vless":
		return buildVLESS(node, users)
	case "vmess":
		return buildVMess(node, users)
	case "trojan":
		return buildTrojan(users), nil
	case "shadowsocks":
		return buildShadowsocks(node, users)
	default:
		// anytls / tuic / hysteria2 由 sing-box 内核接管，不在这里硬凑。
		return nil, fmt.Errorf("xray: protocol %q is not handled by the xray kernel", node.Protocol)
	}
}

func buildVLESS(n *panel.NodeConfig, users []panel.UserInfo) (map[string]any, error) {
	clients := make([]any, 0, len(users))
	for _, u := range users {
		c := map[string]any{"id": u.UUID, "email": Email(u), "level": 0}
		if n.Flow != "" {
			// 面板只应下发 "xtls-rprx-vision"；别的值上游会在 inbound 启动时拒。
			c["flow"] = n.Flow
		}
		clients = append(clients, c)
	}
	// 面板的 decryption 来自 encryption.decryption；未启用时是 null -> 空串。
	// Xray v26.x 的 VLESS 后量子加密完整语法为 "mlkem768x25519plus.<native|xorpub|random>.<sec>s.<keys...>"，
	// 放行该前缀后交由上游 VLessInboundConfig.Build() 做精确模式与密钥长度校验。
	decryption := "none"
	dec := strings.TrimSpace(n.Decryption)
	switch {
	case dec == "", dec == "none":
	case strings.HasPrefix(dec, "mlkem768x25519plus."):
		decryption = dec
	default:
		return nil, fmt.Errorf("vless: unsupported decryption %q (expect \"none\" or \"mlkem768x25519plus.<mode>.<sec>s.<keys>\")", n.Decryption)
	}
	return map[string]any{
		"clients":    clients,
		"decryption": decryption,
	}, nil
}

// buildVMess：注意面板 master 的 vmess 分支只下发 tls/tls_settings/multiplex，
// 根本没有 cipher 键（ServerService.php 的 vmess 组装 + Server.php 的 schema 都没有），
// 所以 n.Cipher 恒为空、security 走 0（auto）。保留读取是为了兼容自建面板的旧下发。
func buildVMess(n *panel.NodeConfig, users []panel.UserInfo) (map[string]any, error) {
	clients := make([]any, 0, len(users))
	for _, u := range users {
		c := map[string]any{"id": u.UUID, "email": Email(u), "level": 0}
		if n.Cipher != "" {
			c["security"] = n.Cipher
		}
		clients = append(clients, c)
	}
	return map[string]any{"clients": clients}, nil
}

func buildTrojan(users []panel.UserInfo) map[string]any {
	clients := make([]any, 0, len(users))
	for _, u := range users {
		clients = append(clients, map[string]any{"password": u.UUID, "email": Email(u), "level": 0})
	}
	return map[string]any{"clients": clients}
}

func buildShadowsocks(n *panel.NodeConfig, users []panel.UserInfo) (map[string]any, error) {
	cipher := strings.ToLower(strings.TrimSpace(n.Cipher))
	if cipher == "" {
		return nil, fmt.Errorf("shadowsocks: cipher required")
	}

	if isSS2022(cipher) {
		method, err := shadowsocks_2022.GetCipherMethod(cipher)
		if err != nil {
			return nil, fmt.Errorf("shadowsocks: unsupported cipher %q", n.Cipher)
		}
		if method.IsChaCha {
			return nil, fmt.Errorf("shadowsocks-2022: cipher %q does not support multi-user in Xray-core; please use 2022-blake3-aes-128-gcm, 2022-blake3-aes-256-gcm, or classic chacha20-ietf-poly1305", cipher)
		}
		serverKey := strings.TrimSpace(n.ServerKey)
		if serverKey == "" {
			return nil, fmt.Errorf("shadowsocks-2022: server_key required for %s", cipher)
		}
		if _, err := shadowsocks_2022.ParseKey(serverKey, method.KeySaltLength); err != nil {
			return nil, fmt.Errorf("shadowsocks-2022: invalid server_key for %s (expect %d-byte base64 key): %w", cipher, method.KeySaltLength, err)
		}
		clients := make([]any, 0, len(users))
		for _, u := range users {
			userKey, err := ss2022UserKey(cipher, u.UUID)
			if err != nil {
				return nil, fmt.Errorf("shadowsocks-2022: user %d: %w", u.ID, err)
			}
			// shadowsocks-2022 多用户：Xray 严格要求 client 上不带 method 字段，
			// password 为按官方 Xboard Helper::uuidToBase64 派生的 16/32B 用户 PSK。
			clients = append(clients, map[string]any{
				"email":    Email(u),
				"password": userKey,
				"level":    0,
			})
		}
		return map[string]any{
			"method":   cipher,
			"password": serverKey,
			"network":  "tcp,udp",
			"clients":  clients,
		}, nil
	}

	// 经典 AEAD Shadowsocks（aes-128-gcm / aes-256-gcm / chacha20-ietf-poly1305 / xchacha20-ietf-poly1305）：
	// 官方 Xboard 下发的 server_key 恒为 null，绝不可要求 server_key；
	// 且 Xray v26 多用户分支（infra/conf/shadowsocks.go）从每个 client 的 method 字段读取加密方式，
	// 传非 nil 的 clients 数组（即使 0 用户也序列化为 []）即可稳定进入多用户模式并支持热增删。
	if ssCipherType(cipher) == shadowsocks.CipherType_UNKNOWN {
		return nil, fmt.Errorf("shadowsocks: unsupported cipher %q (supported: aes-128-gcm, aes-256-gcm, chacha20-ietf-poly1305, xchacha20-ietf-poly1305, 2022-blake3-aes-128-gcm, 2022-blake3-aes-256-gcm)", n.Cipher)
	}
	clients := make([]any, 0, len(users))
	for _, u := range users {
		clients = append(clients, map[string]any{
			"method":   cipher,
			"password": u.UUID,
			"email":    Email(u),
			"level":    0,
		})
	}
	return map[string]any{
		"network": "tcp,udp",
		"clients": clients,
	}, nil
}

// buildOutbounds 只放必要项：默认直出 + block。
// 出站不做策略精调——节点是服务端，路由交给面板的 routes/custom_routes（M3）。
//
// 唯一例外是 finalRules：xray v26 的 freedom 对 vless/vmess/trojan/shadowsocks
// 等入站默认套一条「禁止私网目标」的规则（proxy/freedom/freedom.go getDefaultFinalRule），
// 目的是防止节点被当成内网跳板。需要访问内网的运维必须显式允许。
// privateTargets 覆盖 freedom 的内置私网拦截规则所覆盖的地址段。
// 用显式 CIDR 而不是 "geoip:private"：上游的私网匹配器是代码里的常量，
// 没有暴露成可引用的 matcher 名字，写名字只会得到 "failed to load IP" 之类的错误。
var privateTargets = []string{
	"0.0.0.0/8", "127.0.0.0/8", "10.0.0.0/8", "172.16.0.0/12", "192.168.0.0/16",
	"169.254.0.0/16", "100.64.0.0/10",
	"::/128", "::1/128", "fc00::/7", "fe80::/10",
}

// freedomSettings 返回 freedom 的 settings JSON。
// allowPrivate 为真时插一条 action=allow 的 finalRule：finalRules 在默认规则之前
// 被匹配（matchFinalRule 先遍历 h.finalRules 再落到 defaultRule），所以这条会把
// 内置的「禁止私网」遮掉；这也是上游唯一留出的放行口子。
func freedomSettings(allowPrivate bool) string {
	if !allowPrivate {
		return `{}`
	}
	b, _ := json.Marshal(map[string]any{
		"finalRules": []map[string]any{{
			"action":  "allow",
			"network": "tcp,udp",
			"ip":      privateTargets,
		}},
	})
	return string(b)
}

func buildOutbounds(allowPrivate bool, custom []*conf.OutboundDetourConfig) ([]*core.OutboundHandlerConfig, error) {
	// 默认使用 AsIs 让 Go net.Dialer（Happy Eyeballs v2）自适应纯 IPv4 / 纯 IPv6 / 双栈宿主机，
	// 也允许通过 kernel.outbound_strategy 切换 UseIPv4 / UseIPv6 / UseIPv4v6 等策略。
	out := make([]*core.OutboundHandlerConfig, 0, 2+len(custom))
	for _, spec := range []struct {
		tag      string
		protocol string
		settings string
		sockopt  *conf.SocketConfig
	}{
		{tag: outboundTagDirect, protocol: "freedom", settings: freedomSettings(allowPrivate), sockopt: &conf.SocketConfig{DomainStrategy: currentOutboundStrategy()}},
		{tag: outboundTagBlock, protocol: "blackhole", settings: `{}`},
	} {
		raw := json.RawMessage(spec.settings)
		oc := &conf.OutboundDetourConfig{Protocol: spec.protocol, Tag: spec.tag, Settings: &raw}
		if spec.sockopt != nil {
			oc.StreamSetting = &conf.StreamConfig{SocketSettings: spec.sockopt}
		}
		h, err := oc.Build()
		if err != nil {
			return nil, fmt.Errorf("xray: build outbound %s: %w", spec.tag, err)
		}
		out = append(out, h)
	}
	// direct / block 之后才是面板的自定义出站：顺序决定"未命中任何规则时走第一个出站"，
	// 也就是默认仍然直连，运维加的出站不会意外变成默认出口。
	for _, oc := range custom {
		h, err := oc.Build()
		if err != nil {
			return nil, fmt.Errorf("xray: build custom outbound %s: %w", oc.Tag, err)
		}
		out = append(out, h)
	}
	return out, nil
}
