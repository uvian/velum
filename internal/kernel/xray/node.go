package xray

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/uvian/velum/internal/panel"
	"github.com/xtls/xray-core/app/usergate"
	"github.com/xtls/xray-core/core"
	"github.com/xtls/xray-core/features/inbound"
	"github.com/xtls/xray-core/features/stats"
	"github.com/xtls/xray-core/proxy"
)

// Node 是 xray 内核的运行时封装，一个进程内每个节点一个 Node。
type Node struct {
	// lifecycleMu 串行化 Start / Reload / UpdateUsers / Close，防止并发重载或与热更新交错。
	lifecycleMu sync.Mutex

	mu       sync.RWMutex
	instance *core.Instance
	node     *panel.NodeConfig
	users    []panel.UserInfo
	gate     usergate.Gate
	tag      string
	// lastTraffic 保存当前实例上次采样到的累计流量（key=email），SampleTraffic 用它算增量。
	lastTraffic map[string][2]int64
	// pendingTraffic 暂存尚未被 SampleTraffic 消费的增量（含 Reload 切换、删用户/换 UUID、Close 前的残留流量）。
	pendingTraffic map[int][2]int64

	// startHook 仅用于测试注入启动行为（例如模拟无 SO_REUSEPORT 平台的 EADDRINUSE）。
	startHook func(*core.Instance) error
}

func NewNode(g usergate.Gate) *Node { return &Node{gate: g} }

func (n *Node) Name() string { return "xray" }

func (n *Node) startInstance(inst *core.Instance) error {
	if n.startHook != nil {
		return n.startHook(inst)
	}
	return inst.Start()
}

// Healthy 返回当前 xray 内核实例是否处于运行态。
func (n *Node) Healthy() bool {
	n.mu.RLock()
	defer n.mu.RUnlock()
	return n.instance != nil
}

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
	n.lifecycleMu.Lock()
	defer n.lifecycleMu.Unlock()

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
	if err := n.startInstance(inst); err != nil {
		_ = inst.Close()
		return fmt.Errorf("xray: start: %w", err)
	}
	n.mu.Lock()
	n.instance, n.node, n.users, n.tag = inst, node, append([]panel.UserInfo(nil), users...), node.Tag
	n.lastTraffic = nil
	n.mu.Unlock()
	return nil
}

// Reload 用新配置与最新用户集重建实例并原子替换。
//
//  1. 先 Build + core.New 校验新配置：非法配置绝不影响正在服务的旧实例。
//  2. 优先尝试「先起新、再关旧」（Linux/BSD/macOS 上 Xray 监听层已置 SO_REUSEPORT，可零中断切换）。
//  3. 若遇同端口占用（例如 Windows 或受限容器不支持 SO_REUSEPORT），先抢救旧实例残留流量并关闭旧实例释放端口，
//     再启动新实例；若新实例仍失败则自动回滚拉起旧配置，避免节点失联。
//  4. 无论哪条路径，旧实例尚未上报的增量流量都会先合入 pendingTraffic，下一次 SampleTraffic 完整带出。
func (n *Node) Reload(ctx context.Context, node *panel.NodeConfig, users []panel.UserInfo) error {
	n.lifecycleMu.Lock()
	defer n.lifecycleMu.Unlock()

	n.mu.RLock()
	old := n.instance
	oldNode := n.node
	oldUsers := append([]panel.UserInfo(nil), n.users...)
	if users == nil {
		users = oldUsers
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
	startErr := n.startInstance(inst)
	if startErr == nil {
		n.mu.Lock()
		n.harvestCurrentLocked()
		baseline := cloneTrafficMap(n.lastTraffic)
		prevUsers := n.users
		n.instance, n.node, n.users, n.tag = inst, node, append([]panel.UserInfo(nil), users...), node.Tag
		// 新实例 stats 计数器从 0 重新累计，必须清空旧基线避免首拍增量被截断为 0。
		n.lastTraffic = nil
		n.mu.Unlock()
		if old != nil {
			_ = old.Close()
			n.harvestResidualAfterClose(old, prevUsers, baseline)
		}
		return nil
	}

	_ = inst.Close()
	if old == nil || !isAddrInUse(startErr) {
		return startErr
	}

	// 同端口无法并发绑定（例如 Windows 或禁用 SO_REUSEPORT）：先采集并关闭旧实例释放端口，再启动新实例。
	n.mu.Lock()
	n.harvestCurrentLocked()
	baseline := cloneTrafficMap(n.lastTraffic)
	prevUsers := n.users
	n.instance = nil
	n.lastTraffic = nil
	n.mu.Unlock()

	_ = old.Close()
	n.harvestResidualAfterClose(old, prevUsers, baseline)

	var retryErr error
	var started *core.Instance
retryLoop:
	for attempt := 0; attempt < 5; attempt++ {
		if attempt > 0 {
			timer := time.NewTimer(time.Duration(attempt) * 40 * time.Millisecond)
			select {
			case <-ctx.Done():
				timer.Stop()
				retryErr = ctx.Err()
				break retryLoop
			case <-timer.C:
			}
		} else if err := ctx.Err(); err != nil {
			retryErr = err
			break retryLoop
		}
		nextInst, err := core.New(cfg)
		if err != nil {
			retryErr = err
			break
		}
		if err := n.startInstance(nextInst); err != nil {
			_ = nextInst.Close()
			retryErr = err
			if !isAddrInUse(err) {
				break
			}
			continue
		}
		started = nextInst
		retryErr = nil
		break
	}
	if started != nil {
		n.mu.Lock()
		n.instance, n.node, n.users, n.tag = started, node, append([]panel.UserInfo(nil), users...), node.Tag
		n.lastTraffic = nil
		n.mu.Unlock()
		return nil
	}

	// 新实例仍无法启动：尝试回滚到旧配置，尽量恢复服务。
	if oldNode != nil {
		if oldCfg, err := Build(oldNode, oldUsers); err == nil {
			if rbInst, err := core.New(oldCfg); err == nil {
				if err := n.startInstance(rbInst); err == nil {
					n.mu.Lock()
					n.instance, n.node, n.users, n.tag = rbInst, oldNode, oldUsers, oldNode.Tag
					n.lastTraffic = nil
					n.mu.Unlock()
					return fmt.Errorf("xray: reload failed (rolled back to previous config): %w", retryErr)
				}
				_ = rbInst.Close()
			}
		}
	}
	return fmt.Errorf("xray: reload failed: %w", retryErr)
}

func isAddrInUse(err error) bool {
	if err == nil {
		return false
	}
	if errors.Is(err, syscall.EADDRINUSE) {
		return true
	}
	msg := strings.ToLower(err.Error())
	return strings.Contains(msg, "address already in use") ||
		strings.Contains(msg, "only one usage of each socket address")
}

// UpdateUsers 走 inbound.Manager -> proxy.GetInbound -> proxy.UserManager 热更新：
// 加/删一个用户不必重启内核（重启会断所有在线连接）。
func (n *Node) UpdateUsers(ctx context.Context, added, deleted, modified []panel.UserInfo) error {
	n.lifecycleMu.Lock()
	defer n.lifecycleMu.Unlock()

	n.mu.RLock()
	inst, tag, node := n.instance, n.tag, n.node
	current := append([]panel.UserInfo(nil), n.users...)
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

	appliedDeleted := make([]panel.UserInfo, 0, len(deleted))
	appliedAdded := make([]panel.UserInfo, 0, len(added)+len(modified))
	commitPartial := func(mod []panel.UserInfo) {
		if len(appliedDeleted) == 0 && len(appliedAdded) == 0 && len(mod) == 0 {
			return
		}
		n.mu.Lock()
		n.users = mergeUsers(current, appliedAdded, appliedDeleted, mod)
		n.mu.Unlock()
	}

	// 1) 先删除（包含被移除用户与换了 UUID 的旧凭据），避免先加后删或重名冲突；
	//    立即通过 usergate.KickUser 中断存量连接，并在离开 n.users 前采集残留流量，防止计费丢失。
	for _, u := range deleted {
		email := Email(u)
		if _, present := existingEmails[email]; !present {
			continue
		}
		if err := um.RemoveUser(ctx, email); err != nil {
			commitPartial(nil)
			return fmt.Errorf("xray: RemoveUser %s: %w", email, err)
		}
		if kicked := usergate.KickUser(tag, email); kicked > 0 {
			notifyKicked(kicked)
		}
		usergate.Forget(tag, email)
		n.mu.Lock()
		n.harvestUserLocked(inst, u)
		n.mu.Unlock()
		delete(existingEmails, email)
		appliedDeleted = append(appliedDeleted, u)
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
			commitPartial(nil)
			return err
		}
		if err := um.AddUser(ctx, mu); err != nil {
			commitPartial(nil)
			return fmt.Errorf("xray: AddUser %s: %w", email, err)
		}
		existingEmails[email] = struct{}{}
		appliedAdded = append(appliedAdded, u)
	}

	// 同步本地用户快照，供下次 Reload 复用（否则热更过的用户会在重建时丢失）。
	commitPartial(modified)
	return nil
}

func (n *Node) Close() error {
	n.lifecycleMu.Lock()
	defer n.lifecycleMu.Unlock()

	n.mu.Lock()
	n.harvestCurrentLocked()
	baseline := cloneTrafficMap(n.lastTraffic)
	prevUsers := n.users
	tag := n.tag
	inst := n.instance
	n.instance = nil
	n.lastTraffic = nil
	n.mu.Unlock()

	if tag != "" {
		if kicked := usergate.KickNode(tag); kicked > 0 {
			notifyKicked(kicked)
		}
	}
	if inst == nil {
		return nil
	}
	err := inst.Close()
	n.harvestResidualAfterClose(inst, prevUsers, baseline)
	return err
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
