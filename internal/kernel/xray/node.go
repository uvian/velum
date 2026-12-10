package xray

import (
	"context"
	"fmt"
	"sync"

	"github.com/xboard-ng/xboard-core/internal/panel"
	"github.com/xtls/xray-core/app/usergate"
	"github.com/xtls/xray-core/core"
	"github.com/xtls/xray-core/features/inbound"
	"github.com/xtls/xray-core/features/stats"
	"github.com/xtls/xray-core/proxy"
)

// Node 是 xray 内核的运行时封装，一个进程内每个节点一个 Node。
type Node struct {
	mu       sync.RWMutex
	instance *core.Instance
	node     *panel.NodeConfig
	users    []panel.UserInfo
	gate     usergate.Gate
	tag      string
	// lastTraffic 保存上次采样到的累计流量，SampleTraffic 用它算增量。
	lastTraffic map[string][2]int64
}

func NewNode(g usergate.Gate) *Node { return &Node{gate: g} }

func (n *Node) Name() string { return "xray" }

// Supported 只声明 xray 真正独占的协议；anytls/tuic/hysteria2 交给 sing-box 内核，
// 这样就不必背 wyx2685/xray-core fork 里那 6900 行协议补丁。
func (n *Node) Supported(protocol string) bool {
	switch protocol {
	case "vless", "vmess", "trojan", "shadowsocks":
		return true
	}
	return false
}

func (n *Node) Start(ctx context.Context, node *panel.NodeConfig, users []panel.UserInfo) error {
	if n.gate != nil {
		// dispatcher 的 usergate 钩子只可能有一个 Gate，多节点进程共用同一个 Gate 实例。
		usergate.Install(n.gate)
	}
	cfg, err := Build(node, users)
	if err != nil {
		return err
	}
	inst, err := core.New(cfg)
	if err != nil {
		return fmt.Errorf("xray: build instance: %w", err)
	}
	if err := inst.Start(); err != nil {
		_ = inst.Close()
		return fmt.Errorf("xray: start: %w", err)
	}
	n.mu.Lock()
	n.instance, n.node, n.users, n.tag = inst, node, users, node.Tag
	n.lastTraffic = nil
	n.mu.Unlock()
	return nil
}

// Reload 用新配置与最新用户集重建实例并原子替换。xray 不支持原地改结构型配置，
// 所以这里是「先起新、再关旧」：新实例 Start 成功前，旧实例继续服务现有连接。
func (n *Node) Reload(ctx context.Context, node *panel.NodeConfig, users []panel.UserInfo) error {
	n.mu.RLock()
	old := n.instance
	if users == nil {
		users = n.users
	}
	n.mu.RUnlock()

	cfg, err := Build(node, users)
	if err != nil {
		return err
	}
	inst, err := core.New(cfg)
	if err != nil {
		return err
	}
	if err := inst.Start(); err != nil {
		_ = inst.Close()
		return err
	}
	n.mu.Lock()
	n.instance, n.node, n.users, n.tag = inst, node, append([]panel.UserInfo(nil), users...), node.Tag
	// 新实例 stats 计数器从 0 重新累计，必须清空旧基线避免首拍增量被截断为 0。
	n.lastTraffic = nil
	n.mu.Unlock()
	if old != nil {
		_ = old.Close()
	}
	return nil
}

// UpdateUsers 走 inbound.Manager -> proxy.GetInbound -> proxy.UserManager 热更新：
// 加/删一个用户不必重启内核（重启会断所有在线连接）。
func (n *Node) UpdateUsers(ctx context.Context, added, deleted, modified []panel.UserInfo) error {
	n.mu.RLock()
	inst, tag, node, current := n.instance, n.tag, n.node, n.users
	n.mu.RUnlock()
	if inst == nil || node == nil {
		return fmt.Errorf("xray: not started")
	}
	ihm, ok := inst.GetFeature(inbound.ManagerType()).(inbound.Manager)
	if !ok {
		return fmt.Errorf("xray: inbound manager unavailable")
	}
	handler, err := ihm.GetHandler(ctx, tag)
	if err != nil {
		return fmt.Errorf("xray: inbound %q: %w", tag, err)
	}
	gi, ok := handler.(proxy.GetInbound)
	if !ok {
		return fmt.Errorf("xray: inbound %q does not expose proxy.GetInbound", tag)
	}
	um, ok := gi.GetInbound().(proxy.UserManager)
	if !ok {
		return fmt.Errorf("xray: inbound %q does not support proxy.UserManager hot update", tag)
	}

	existingEmails := make(map[string]struct{}, len(current))
	for _, u := range current {
		existingEmails[Email(u)] = struct{}{}
	}

	// 1) 先删除（包含被移除用户与换了 UUID 的旧凭据），避免先加后删或重名冲突；
	//    并立即通过 usergate.KickUser 中断该用户的全部存量长连接，消除到期/封禁后的继续跑流窗口。
	for _, u := range deleted {
		email := Email(u)
		if _, present := existingEmails[email]; !present {
			continue
		}
		if err := um.RemoveUser(ctx, email); err != nil {
			return fmt.Errorf("xray: RemoveUser %s: %w", email, err)
		}
		if kicked := usergate.KickUser(tag, email); kicked > 0 {
			notifyKicked(kicked)
		}
		usergate.Forget(tag, email)
		delete(existingEmails, email)
	}

	// 2) 添加新用户（以及 UUID 变化后的新凭据）；仅改限速/设备数的 modified 用户 email 未变，
	//    Xray 侧无需重复 AddUser（否则校验器会报 User already exists）。
	upsert := make([]panel.UserInfo, 0, len(added)+len(modified))
	upsert = append(upsert, added...)
	upsert = append(upsert, modified...)
	for _, u := range upsert {
		email := Email(u)
		if _, present := existingEmails[email]; present {
			continue
		}
		mu, err := buildMemoryUser(node, u)
		if err != nil {
			return err
		}
		if err := um.AddUser(ctx, mu); err != nil {
			return fmt.Errorf("xray: AddUser %s: %w", email, err)
		}
		existingEmails[email] = struct{}{}
	}

	// 同步本地用户快照，供下次 Reload 复用（否则热更过的用户会在重建时丢失）。
	n.mu.Lock()
	n.users = mergeUsers(current, added, deleted, modified)
	n.mu.Unlock()
	return nil
}

func (n *Node) Close() error {
	n.mu.Lock()
	tag := n.tag
	inst := n.instance
	n.instance = nil
	n.mu.Unlock()
	if tag != "" {
		if kicked := usergate.KickNode(tag); kicked > 0 {
			notifyKicked(kicked)
		}
	}
	if inst == nil {
		return nil
	}
	return inst.Close()
}

// Stats 暴露 stats.Manager 供 traffic.Collector 读取 per-user 计数。
func (n *Node) Stats() stats.Manager {
	n.mu.RLock()
	defer n.mu.RUnlock()
	if n.instance == nil {
		return nil
	}
	sm, _ := n.instance.GetFeature(stats.ManagerType()).(stats.Manager)
	return sm
}

func mergeUsers(cur, added, deleted, modified []panel.UserInfo) []panel.UserInfo {
	byUUID := make(map[string]panel.UserInfo, len(cur)+len(added)+len(modified))
	for _, u := range cur {
		byUUID[u.UUID] = u
	}
	for _, u := range deleted {
		delete(byUUID, u.UUID)
	}
	for _, u := range append(append([]panel.UserInfo{}, added...), modified...) {
		byUUID[u.UUID] = u
	}
	out := make([]panel.UserInfo, 0, len(byUUID))
	for _, u := range byUUID {
		out = append(out, u)
	}
	return out
}

// ActiveConns 返回 usergate 当前托管的链路数（只有 xray 内核有这个概念）。
//
// 这个数字的价值是"可观测性即安全"：设备数/限速闸门是靠 vendored 补丁挂在
// dispatcher 上的，一旦补丁在某次重 vendor 后失效，连接会照常建立、日志也照常安静，
// 只有这个计数会掉回 0 —— 把它暴露到 /metrics 和面板上报里，故障才有信号。
func ActiveConns() int64 { return usergate.ActiveConns() }

// UpdateUserRate 原地更新某用户在 xray 侧活跃连接令牌桶的速率（供 Gate.OnRateChange 回调）。
func UpdateUserRate(tag, email string, bytesPerSec int64) {
	usergate.UpdateRate(tag, email, bytesPerSec)
}

// KickUser 立即中断某用户在指定节点上的全部活跃连接。
func KickUser(tag, email string) int { return usergate.KickUser(tag, email) }

// KickNode 立即中断指定节点的全部活跃连接。
func KickNode(tag string) int { return usergate.KickNode(tag) }

// InstallAuditor 注入访问审计采集器到 vendored xray dispatcher。
func InstallAuditor(a usergate.Auditor) { usergate.InstallAuditor(a) }
