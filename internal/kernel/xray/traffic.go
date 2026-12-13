package xray

import (
	"github.com/uvian/velum/internal/panel"
	"github.com/xtls/xray-core/core"
	"github.com/xtls/xray-core/features/stats"
)

// SampleTraffic 返回「自上次采样以来」每个用户 id 的增量流量（含 Reload/删用户/换 UUID 前抢救出的残留流量）。
//
// xray 的 stats 计数是累计值，直接上报会让面板重复计费，所以这里对同一
// email 保存上一次读数并做差；内核重启后计数归零，差值为负时按 0 处理。
// 全过程持 n.mu 写锁（内存计数读取耗时微秒级），彻底消除与 Reload/UpdateUsers 交错导致的基线错乱。
func (n *Node) SampleTraffic() map[int][2]int64 {
	n.mu.Lock()
	defer n.mu.Unlock()

	n.harvestCurrentLocked()
	if len(n.pendingTraffic) == 0 {
		return nil
	}
	out := n.pendingTraffic
	n.pendingTraffic = nil
	return out
}

// harvestCurrentLocked 采集当前运行实例全部用户的增量并合入 pendingTraffic（调用方须持有 n.mu 写锁）。
func (n *Node) harvestCurrentLocked() {
	if n.instance == nil {
		return
	}
	sm, _ := n.instance.GetFeature(stats.ManagerType()).(stats.Manager)
	if sm == nil {
		return
	}
	if n.lastTraffic == nil {
		n.lastTraffic = make(map[string][2]int64, len(n.users))
	}
	for _, u := range n.users {
		n.harvestUserWithStatsLocked(sm, u)
	}
}

// harvestUserLocked 在删除用户或轮换 UUID 前抢救单个用户的未采样增量（调用方须持有 n.mu 写锁）。
// 注意保留该 email 在 lastTraffic 中的最新累计读数：若同一 email 随后被重新加回同一 Xray 实例，
// 不会把旧累计值再次计费。
func (n *Node) harvestUserLocked(inst *core.Instance, u panel.UserInfo) {
	if inst == nil {
		return
	}
	sm, _ := inst.GetFeature(stats.ManagerType()).(stats.Manager)
	if sm == nil {
		return
	}
	if n.lastTraffic == nil {
		n.lastTraffic = make(map[string][2]int64)
	}
	n.harvestUserWithStatsLocked(sm, u)
}

func (n *Node) harvestUserWithStatsLocked(sm stats.Manager, u panel.UserInfo) {
	email := Email(u)
	up := counterValue(sm, "user>>>"+email+">>>traffic>>>uplink")
	down := counterValue(sm, "user>>>"+email+">>>traffic>>>downlink")

	prev := n.lastTraffic[email]
	n.lastTraffic[email] = [2]int64{up, down}

	du, dd := up-prev[0], down-prev[1]
	if du < 0 {
		du = 0
	}
	if dd < 0 {
		dd = 0
	}
	if du == 0 && dd == 0 {
		return
	}
	n.addPendingLocked(u.ID, du, dd)
}

// harvestResidualAfterClose 捕获旧实例从交换到 Close() 完成之间的最后一小段尾部流量。
func (n *Node) harvestResidualAfterClose(old *core.Instance, users []panel.UserInfo, baseline map[string][2]int64) {
	if old == nil || len(users) == 0 {
		return
	}
	sm, _ := old.GetFeature(stats.ManagerType()).(stats.Manager)
	if sm == nil {
		return
	}
	var tail map[int][2]int64
	for _, u := range users {
		email := Email(u)
		up := counterValue(sm, "user>>>"+email+">>>traffic>>>uplink")
		down := counterValue(sm, "user>>>"+email+">>>traffic>>>downlink")
		prev := baseline[email]
		du, dd := up-prev[0], down-prev[1]
		if du < 0 {
			du = 0
		}
		if dd < 0 {
			dd = 0
		}
		if du == 0 && dd == 0 {
			continue
		}
		if tail == nil {
			tail = make(map[int][2]int64)
		}
		cur := tail[u.ID]
		tail[u.ID] = [2]int64{cur[0] + du, cur[1] + dd}
	}
	if len(tail) == 0 {
		return
	}
	n.mu.Lock()
	for uid, d := range tail {
		n.addPendingLocked(uid, d[0], d[1])
	}
	n.mu.Unlock()
}

func (n *Node) addPendingLocked(uid int, du, dd int64) {
	if n.pendingTraffic == nil {
		n.pendingTraffic = make(map[int][2]int64)
	}
	cur := n.pendingTraffic[uid]
	n.pendingTraffic[uid] = [2]int64{cur[0] + du, cur[1] + dd}
}

func cloneTrafficMap(src map[string][2]int64) map[string][2]int64 {
	if len(src) == 0 {
		return nil
	}
	dst := make(map[string][2]int64, len(src))
	for k, v := range src {
		dst[k] = v
	}
	return dst
}

func counterValue(sm stats.Manager, name string) int64 {
	c := sm.GetCounter(name)
	if c == nil {
		return 0
	}
	return c.Value()
}
