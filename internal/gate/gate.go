package gate

import (
	"context"
	"errors"
	"net"
	"net/netip"
	"strings"
	"sync"
	"time"
)

// ErrDeviceLimit 表示超过设备数上限；被 dispatcher 捕获后直接断连，
// 面板侧的"在线设备"下一轮上报即消失，用户端表现为"连上即断"。
var ErrDeviceLimit = errors.New("usergate: device limit exceeded")

// ErrConnLimit 表示单用户活跃并发连接数超限（防 BT/多线程下载器耗尽端口与 FD）。
var ErrConnLimit = errors.New("usergate: per-user concurrent connection limit exceeded")

// ErrNodeConnLimit 表示整节点活跃并发连接总数超限（防多用户并发突刺打爆宿主机端口/FD）。
var ErrNodeConnLimit = errors.New("usergate: per-node concurrent connection limit exceeded")

// ErrUnknownUser 表示用户已从面板删除但内核里还在（热更新窗口期）。
var ErrUnknownUser = errors.New("usergate: user not found")

// Options 控制设备数统计、防激增与并发连接限制行为。零值项自动取安全默认值。
type Options struct {
	// IPv6PrefixLen 将 IPv6 源地址按前缀聚合为同一设备（默认 64，解决 RFC 8981 隐私地址轮换导致的设备数激增）。
	// 设为 128 则按单地址精确计数。
	IPv6PrefixLen int
	// IdleGrace 某 IP 的所有活跃连接关闭后保留在线状态的宽限期（默认 30s，替代旧版无脑 2 分钟残留）。
	IdleGrace time.Duration
	// IdleEvict 用户达到 device_limit 且新 IP 接入时，若存在活跃连接数为 0 且空闲超过该时长的旧 IP，
	// 则自动 LRU 驱逐最老空闲 IP 并放行新 IP（默认 15s，解决手机切 5G/Wi-Fi 或 CGNAT 换 IP 被误杀）。
	IdleEvict time.Duration
	// ActiveMaxStale 活跃连接计数未归零时的最长保活兜底（防止异常链路丢 Release 回调导致永久占位，默认 24h）。
	ActiveMaxStale time.Duration
	// RemoteTTL 跨节点全局设备快照（sync.devices）的有效期（默认 90s）。
	RemoteTTL time.Duration
	// SweepInterval 后台清扫周期（默认 30s）。
	SweepInterval time.Duration
	// MaxConnsPerUser 单用户在本节点允许的最大活跃并发连接数（0 = 不限）。
	MaxConnsPerUser int
	// MaxConnsPerNode 单节点允许的最大活跃并发连接总数（0 = 不限）。
	MaxConnsPerNode int
	// Now 可注入时钟（测试用）；nil 时使用 time.Now。
	Now func() time.Time
}

func defaultOptions(o Options) Options {
	if o.IPv6PrefixLen <= 0 {
		o.IPv6PrefixLen = 64
	}
	if o.IPv6PrefixLen > 128 {
		o.IPv6PrefixLen = 128
	}
	if o.IdleGrace <= 0 {
		o.IdleGrace = 30 * time.Second
	}
	if o.IdleEvict <= 0 {
		o.IdleEvict = 15 * time.Second
	}
	if o.ActiveMaxStale <= 0 {
		// usergate 已通过 defer done() 保证连接 1:1 释放；此处仅作极端兜底，避免长连接（SSH/WS/大下载）满 10 分钟被误驱逐。
		o.ActiveMaxStale = 24 * time.Hour
	}
	if o.RemoteTTL <= 0 {
		o.RemoteTTL = 90 * time.Second
	}
	if o.SweepInterval <= 0 {
		o.SweepInterval = 30 * time.Second
	}
	if o.Now == nil {
		o.Now = time.Now
	}
	return o
}

// NormalizeIP 把客户端源地址归一为稳定的设备标识：
//   - 剥离端口（如 "1.2.3.4:54321" / "[::1]:443"）
//   - 还原 IPv4-mapped IPv6（"::ffff:1.2.3.4" -> "1.2.3.4"）
//   - IPv6 按 ipv6PrefixLen（默认 /64）聚合，避免隐私临时地址轮换造成单机变多设备
func NormalizeIP(raw string, ipv6PrefixLen int) string {
	s := strings.TrimSpace(raw)
	if s == "" {
		return ""
	}
	if ap, err := netip.ParseAddrPort(s); err == nil {
		return formatAddr(ap.Addr(), ipv6PrefixLen)
	}
	if addr, err := netip.ParseAddr(s); err == nil {
		return formatAddr(addr, ipv6PrefixLen)
	}
	if host, _, err := net.SplitHostPort(s); err == nil {
		if addr, err := netip.ParseAddr(host); err == nil {
			return formatAddr(addr, ipv6PrefixLen)
		}
		return host
	}
	return strings.TrimPrefix(s, "::ffff:")
}

func formatAddr(addr netip.Addr, ipv6PrefixLen int) string {
	addr = addr.Unmap()
	if addr.Is4() {
		return addr.String()
	}
	if ipv6PrefixLen > 0 && ipv6PrefixLen < 128 {
		return netip.PrefixFrom(addr, ipv6PrefixLen).Masked().String()
	}
	return addr.String()
}

// Meta 是 xray 侧传入的最小身份信息。
type Meta struct {
	Tag   string // inbound tag，等于节点标识
	Email string // 我们构建配置时写入的 "uid.uuid"
	IP    string // 规范化后的设备 IP/前缀
}

// Limits 是单个用户在某节点上的有效限制。
type Limits struct {
	UID          int
	SpeedLimit   int // Mbps，0 = 不限
	DeviceLimit  int // 台，0 = 不限
	DynamicLimit int // Mbps，面板临时提速/降速
	ExpireAt     int64
}

// Gate 实现 vendored xray 里 app/usergate.Gate（含连接跟踪与释放）。
type Gate struct {
	opts Options

	mu              sync.Mutex
	maxConnsPerUser int
	maxConnsPerNode int
	nodes           map[string]*nodeLimits // tag -> 节点级限制
	nodeConns       map[string]int         // tag -> 当前节点活跃并发连接总数（O(1) 判定）
	users           map[string]*userState  // tag>email -> 状态
	byUID           map[string]string      // tag>uid -> tag>email 索引（供跨节点 sync.devices 快速查找）
	seenAt          map[string]time.Time   // tag>email -> 最近一次 Admit
	stop            chan struct{}
	once            sync.Once

	// onReject 在拒绝连接时回调（metrics 计数用），可为 nil。
	onReject func(err error)
	// onRateChange 在用户限速变更时回调（供 usergate 原地更新活跃令牌桶），可为 nil。
	onRateChange func(tag, email string, bytesPerSec int64)
}

type nodeLimits struct {
	speedLimit int // Mbps，节点级
}

type ipState struct {
	activeConns int
	lastSeen    time.Time
	lastClosed  time.Time
}

type userState struct {
	tag     string
	uid     int
	email   string
	limit   Limits
	ips     map[string]*ipState  // normalized ip -> 本地连接态
	remote  map[string]time.Time // normalized ip -> 跨节点同步到的其他节点在线 IP
	cleared map[string]time.Time // 最近本节点刚驱逐/过期的 IP，防 sync.devices 延迟回声复活
}

func (st *userState) activeConnsLocked() int {
	total := 0
	for _, is := range st.ips {
		total += is.activeConns
	}
	return total
}

func New() *Gate {
	return NewWithOptions(Options{})
}

func NewWithOptions(opts Options) *Gate {
	o := defaultOptions(opts)
	maxConns := o.MaxConnsPerUser
	if maxConns < 0 {
		maxConns = 0
	}
	maxNodeConns := o.MaxConnsPerNode
	if maxNodeConns < 0 {
		maxNodeConns = 0
	}
	g := &Gate{
		opts:            o,
		maxConnsPerUser: maxConns,
		maxConnsPerNode: maxNodeConns,
		nodes:           make(map[string]*nodeLimits),
		nodeConns:       make(map[string]int),
		users:           make(map[string]*userState),
		byUID:           make(map[string]string),
		seenAt:          make(map[string]time.Time),
		stop:            make(chan struct{}),
	}
	go g.sweeper()
	return g
}

// SetMaxConnsPerUser 热更新单用户最大活跃并发连接数（0 = 不限），支持 SIGHUP 不中断调整。
func (g *Gate) SetMaxConnsPerUser(n int) {
	if n < 0 {
		n = 0
	}
	g.mu.Lock()
	g.maxConnsPerUser = n
	g.mu.Unlock()
}

// SetMaxConnsPerNode 热更新单节点最大活跃并发连接总数（0 = 不限），支持 SIGHUP 不中断调整。
func (g *Gate) SetMaxConnsPerNode(n int) {
	if n < 0 {
		n = 0
	}
	g.mu.Lock()
	g.maxConnsPerNode = n
	g.mu.Unlock()
}

func (g *Gate) addNodeConnsLocked(tag string, delta int) {
	next := g.nodeConns[tag] + delta
	if next <= 0 {
		delete(g.nodeConns, tag)
		return
	}
	g.nodeConns[tag] = next
}

// OnReject 注册拒绝回调。只应设置一次（main 启动时），不做并发保护。
func (g *Gate) OnReject(fn func(error)) { g.onReject = fn }

// OnRateChange 注册限速变更回调，用于在面板修改限速后实时更新活跃连接的令牌桶。
func (g *Gate) OnRateChange(fn func(tag, email string, bytesPerSec int64)) { g.onRateChange = fn }

func (g *Gate) rejectHeld(err error) error {
	if g.onReject != nil {
		g.onReject(err)
	}
	return err
}

func (g *Gate) SetNodeLimit(tag string, mbps int) {
	g.mu.Lock()
	g.nodes[tag] = &nodeLimits{speedLimit: mbps}
	type change struct {
		email string
		rate  int64
	}
	var changes []change
	if g.onRateChange != nil {
		prefix := tag + ">"
		now := g.opts.Now()
		for k, st := range g.users {
			if strings.HasPrefix(k, prefix) {
				changes = append(changes, change{email: st.email, rate: g.effectiveRateLocked(tag, st, now)})
			}
		}
	}
	cb := g.onRateChange
	g.mu.Unlock()
	for _, c := range changes {
		cb(tag, c.email, c.rate)
	}
}

// LoadUsers 全量装载某节点的用户（启动与配置重载时调用）。
// 重载时保留同 email 用户的活跃 IP 状态，避免配置热重建时在线设备统计骤降/抖动。
func (g *Gate) LoadUsers(tag string, users []User) {
	g.mu.Lock()
	prefix := tag + ">"
	existing := make(map[string]*userState)
	for k, st := range g.users {
		if strings.HasPrefix(k, prefix) {
			existing[k] = st
			delete(g.users, k)
		}
	}
	for k := range g.byUID {
		if strings.HasPrefix(k, prefix) {
			delete(g.byUID, k)
		}
	}
	totalConns := 0
	for _, u := range users {
		k := key(tag, u.Email)
		if old, ok := existing[k]; ok && old.uid == u.UID {
			old.tag = tag
			old.limit.SpeedLimit = u.SpeedLimit
			old.limit.DeviceLimit = u.DeviceLimit
			g.users[k] = old
			totalConns += old.activeConnsLocked()
		} else {
			g.users[k] = newUserState(tag, u)
		}
		g.byUID[uidKey(tag, u.UID)] = k
	}
	if totalConns > 0 {
		g.nodeConns[tag] = totalConns
	} else {
		delete(g.nodeConns, tag)
	}
	g.mu.Unlock()
}

// RemoveNode 清理已停止节点的全部闸门状态与活跃限速桶（机器模式停掉节点时调用）。
func (g *Gate) RemoveNode(tag string) {
	var emails []string
	g.mu.Lock()
	delete(g.nodes, tag)
	delete(g.nodeConns, tag)
	prefix := tag + ">"
	for k, st := range g.users {
		if strings.HasPrefix(k, prefix) {
			emails = append(emails, st.email)
			delete(g.users, k)
		}
	}
	for k := range g.byUID {
		if strings.HasPrefix(k, prefix) {
			delete(g.byUID, k)
		}
	}
	for k := range g.seenAt {
		if strings.HasPrefix(k, prefix) {
			delete(g.seenAt, k)
		}
	}
	cb := g.onRateChange
	g.mu.Unlock()
	if cb != nil {
		for _, email := range emails {
			cb(tag, email, 0)
		}
	}
}

// UpdateUser 处理面板增删改（热更新）。
func (g *Gate) UpdateUser(tag string, added, deleted []User, modified []User) {
	type change struct {
		email string
		rate  int64
	}
	var changes []change

	g.mu.Lock()
	now := g.opts.Now()
	for _, u := range deleted {
		k := key(tag, u.Email)
		if st, ok := g.users[k]; ok {
			g.addNodeConnsLocked(tag, -st.activeConnsLocked())
		}
		delete(g.users, k)
		delete(g.seenAt, k)
		delete(g.byUID, uidKey(tag, u.UID))
		if g.onRateChange != nil {
			changes = append(changes, change{email: u.Email, rate: 0})
		}
	}
	for _, u := range modified {
		k := key(tag, u.Email)
		if st, ok := g.users[k]; ok {
			st.limit.SpeedLimit = u.SpeedLimit
			st.limit.DeviceLimit = u.DeviceLimit
			g.byUID[uidKey(tag, u.UID)] = k
			if g.onRateChange != nil {
				changes = append(changes, change{email: u.Email, rate: g.effectiveRateLocked(tag, st, now)})
			}
			continue
		}
		st := newUserState(tag, u)
		g.users[k] = st
		g.byUID[uidKey(tag, u.UID)] = k
		if g.onRateChange != nil {
			changes = append(changes, change{email: u.Email, rate: g.effectiveRateLocked(tag, st, now)})
		}
	}
	for _, u := range added {
		k := key(tag, u.Email)
		st := newUserState(tag, u)
		g.users[k] = st
		g.byUID[uidKey(tag, u.UID)] = k
	}
	cb := g.onRateChange
	g.mu.Unlock()

	for _, c := range changes {
		cb(tag, c.email, c.rate)
	}
}

// SetDynamicLimit 面板下发的临时限速（到期自动失效）。
func (g *Gate) SetDynamicLimit(tag, email string, mbps int, expire time.Time) {
	g.mu.Lock()
	var rate int64
	var ok bool
	var st *userState
	if st, ok = g.users[key(tag, email)]; ok {
		st.limit.DynamicLimit = mbps
		st.limit.ExpireAt = expire.Unix()
		rate = g.effectiveRateLocked(tag, st, g.opts.Now())
	}
	cb := g.onRateChange
	g.mu.Unlock()
	if ok && cb != nil {
		cb(tag, email, rate)
	}
}

// SyncRemoteDevices 融合面板多节点设备快照（来自 WS sync.devices）。
// 仅吸收「不在本节点活跃、也不在本节点近期刚驱逐名单」的他节点 IP，避免自回声打架。
func (g *Gate) SyncRemoteDevices(tag string, byUser map[int][]string) {
	if len(byUser) == 0 {
		return
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	now := g.opts.Now()

	for uid, rawIPs := range byUser {
		uk, ok := g.byUID[uidKey(tag, uid)]
		if !ok {
			continue
		}
		st, ok := g.users[uk]
		if !ok {
			continue
		}
		next := make(map[string]time.Time, len(rawIPs))
		for _, raw := range rawIPs {
			ip := NormalizeIP(raw, g.opts.IPv6PrefixLen)
			if ip == "" {
				continue
			}
			if _, local := st.ips[ip]; local {
				continue
			}
			if ts, cleared := st.cleared[ip]; cleared && now.Sub(ts) < 20*time.Second {
				continue
			}
			next[ip] = now
		}
		st.remote = next
	}
}

// Admit 是数据面热路径：做 IP 规范化、节点总并发/单用户并发连接数限流、活跃连接/宽限期设备数判定与空闲旧 IP LRU 驱逐。
func (g *Gate) Admit(_ context.Context, tag, email, rawIP string) error {
	ip := NormalizeIP(rawIP, g.opts.IPv6PrefixLen)

	g.mu.Lock()
	defer g.mu.Unlock()

	k := key(tag, email)
	st, ok := g.users[k]
	if !ok {
		return g.rejectHeld(ErrUnknownUser)
	}
	now := g.opts.Now()
	g.seenAt[k] = now

	if g.maxConnsPerNode > 0 && g.nodeConns[tag] >= g.maxConnsPerNode {
		return g.rejectHeld(ErrNodeConnLimit)
	}

	if g.maxConnsPerUser > 0 && st.activeConnsLocked() >= g.maxConnsPerUser {
		g.pruneUserLocked(st, now)
		if st.activeConnsLocked() >= g.maxConnsPerUser {
			return g.rejectHeld(ErrConnLimit)
		}
	}

	if ip == "" {
		return nil
	}

	dl := st.limit.DeviceLimit
	if dl <= 0 {
		g.touchIPLocked(st, ip, now)
		return nil
	}
	if _, known := st.ips[ip]; known {
		g.touchIPLocked(st, ip, now)
		return nil
	}

	g.pruneUserLocked(st, now)

	// 若该 IP 已在面板他节点快照中登记（同设备切换节点），直接承认并转为本地管理。
	if _, fromRemote := st.remote[ip]; fromRemote {
		delete(st.remote, ip)
		g.touchIPLocked(st, ip, now)
		return nil
	}

	live := len(st.ips) + len(st.remote)
	if live >= dl {
		// 优先 LRU 驱逐本节点上已无活跃连接且空闲超过 IdleEvict 的旧 IP，
		// 避免用户手机切 5G/Wi-Fi 或 CGNAT 轮换 IP 时被误杀。
		if evicted := g.evictOldestIdleLocked(st, now); evicted {
			live--
		}
	}
	if live >= dl {
		return g.rejectHeld(ErrDeviceLimit)
	}

	g.touchIPLocked(st, ip, now)
	return nil
}

// TrackConn 在连接真正进入数据面（usergate.Limit）时递增该 IP 与所属节点的活跃连接数。
// 与 Release 严格 1:1 配对（由 usergate.connFlag.once 保证）。
func (g *Gate) TrackConn(tag, email, rawIP string) {
	ip := NormalizeIP(rawIP, g.opts.IPv6PrefixLen)
	if ip == "" {
		return
	}
	g.mu.Lock()
	defer g.mu.Unlock()

	st, ok := g.users[key(tag, email)]
	if !ok {
		return
	}
	now := g.opts.Now()
	is := g.touchIPLocked(st, ip, now)
	is.activeConns++
	g.addNodeConnsLocked(tag, 1)
}

// Release 在连接关闭（EOF/错误）时递减该 IP 与所属节点的活跃连接数；归零后进入短宽限期 IdleGrace。
func (g *Gate) Release(tag, email, rawIP string) {
	ip := NormalizeIP(rawIP, g.opts.IPv6PrefixLen)
	if ip == "" {
		return
	}
	g.mu.Lock()
	defer g.mu.Unlock()

	st, ok := g.users[key(tag, email)]
	if !ok {
		return
	}
	is, ok := st.ips[ip]
	if !ok {
		return
	}
	now := g.opts.Now()
	if is.activeConns > 0 {
		is.activeConns--
		g.addNodeConnsLocked(tag, -1)
	}
	is.lastSeen = now
	if is.activeConns == 0 {
		is.lastClosed = now
	}
}

// Rate 返回用户在该节点的有效限速（字节/秒）；0 表示不限。
// 取节点级与用户级（含动态）中的非零最小值，与 v2node determineSpeedLimit 语义一致。
func (g *Gate) Rate(tag, email string) int64 {
	g.mu.Lock()
	defer g.mu.Unlock()

	st, ok := g.users[key(tag, email)]
	if !ok {
		return 0
	}
	return g.effectiveRateLocked(tag, st, g.opts.Now())
}

func (g *Gate) effectiveRateLocked(tag string, st *userState, now time.Time) int64 {
	mbps := 0
	if nl, ok := g.nodes[tag]; ok {
		mbps = nl.speedLimit
	}
	ul := st.limit.SpeedLimit
	if st.limit.ExpireAt != 0 && now.Unix() > st.limit.ExpireAt {
		st.limit.DynamicLimit = 0
		st.limit.ExpireAt = 0
	} else if st.limit.DynamicLimit > 0 {
		if ul == 0 || st.limit.DynamicLimit < ul {
			ul = st.limit.DynamicLimit
		}
	}
	mbps = minNonZero(mbps, ul)
	if mbps <= 0 {
		return 0
	}
	return int64(mbps) * 1000 * 1000 / 8
}

// Online 导出在线设备快照（供 alive 上报），同时清理已过宽限期的离线 IP。
func (g *Gate) Online(tag string) []Online {
	g.mu.Lock()
	defer g.mu.Unlock()
	now := g.opts.Now()
	prefix := tag + ">"
	out := make([]Online, 0, 64)
	for k, st := range g.users {
		if !strings.HasPrefix(k, prefix) {
			continue
		}
		g.pruneUserLocked(st, now)
		for ip := range st.ips {
			out = append(out, Online{UID: st.uid, IP: ip})
		}
	}
	return out
}

func (g *Gate) touchIPLocked(st *userState, ip string, now time.Time) *ipState {
	delete(st.cleared, ip)
	is, ok := st.ips[ip]
	if !ok {
		is = &ipState{}
		st.ips[ip] = is
	}
	is.lastSeen = now
	return is
}

func (g *Gate) pruneUserLocked(st *userState, now time.Time) {
	for ip, is := range st.ips {
		if is.activeConns > 0 {
			if now.Sub(is.lastSeen) > g.opts.ActiveMaxStale {
				g.addNodeConnsLocked(st.tag, -is.activeConns)
				delete(st.ips, ip)
				st.cleared[ip] = now
			}
			continue
		}
		idleSince := is.lastClosed
		if idleSince.IsZero() {
			idleSince = is.lastSeen
		}
		if now.Sub(idleSince) > g.opts.IdleGrace {
			delete(st.ips, ip)
			st.cleared[ip] = now
		}
	}
	for ip, ts := range st.remote {
		if now.Sub(ts) > g.opts.RemoteTTL {
			delete(st.remote, ip)
		}
	}
	for ip, ts := range st.cleared {
		if now.Sub(ts) > 2*time.Minute {
			delete(st.cleared, ip)
		}
	}
}

func (g *Gate) evictOldestIdleLocked(st *userState, now time.Time) bool {
	var victim string
	var oldest time.Time
	for ip, is := range st.ips {
		if is.activeConns > 0 {
			continue
		}
		idleSince := is.lastClosed
		if idleSince.IsZero() {
			idleSince = is.lastSeen
		}
		if now.Sub(idleSince) < g.opts.IdleEvict {
			continue
		}
		if victim == "" || idleSince.Before(oldest) {
			victim = ip
			oldest = idleSince
		}
	}
	if victim == "" {
		return false
	}
	delete(st.ips, victim)
	st.cleared[victim] = now
	return true
}

func newUserState(tag string, u User) *userState {
	return &userState{
		tag:   tag,
		uid:   u.UID,
		email: u.Email,
		limit: Limits{
			UID:         u.UID,
			SpeedLimit:  u.SpeedLimit,
			DeviceLimit: u.DeviceLimit,
		},
		ips:     make(map[string]*ipState, 4),
		remote:  make(map[string]time.Time),
		cleared: make(map[string]time.Time),
	}
}

type Online struct {
	UID int
	IP  string
}

type User struct {
	UID         int
	Email       string
	SpeedLimit  int
	DeviceLimit int
}

func key(tag, email string) string { return tag + ">" + email }

func uidKey(tag string, uid int) string {
	// 简单且无分配开销的整数转串拼接
	return tag + ">" + itoa(uid)
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	neg := n < 0
	if neg {
		n = -n
	}
	var buf [20]byte
	i := len(buf)
	for n > 0 {
		i--
		buf[i] = byte('0' + n%10)
		n /= 10
	}
	if neg {
		i--
		buf[i] = '-'
	}
	return string(buf[i:])
}

func minNonZero(a, b int) int {
	switch {
	case a == 0:
		return b
	case b == 0:
		return a
	case a < b:
		return a
	default:
		return b
	}
}

// Close 停掉后台清扫协程（进程退出与测试用）。
func (g *Gate) Close() {
	g.once.Do(func() { close(g.stop) })
}

func (g *Gate) sweeper() {
	t := time.NewTicker(g.opts.SweepInterval)
	defer t.Stop()
	for {
		select {
		case <-g.stop:
			return
		case <-t.C:
		}

		g.mu.Lock()
		now := g.opts.Now()
		for k, ts := range g.seenAt {
			if now.Sub(ts) > 10*time.Minute {
				delete(g.seenAt, k)
			}
		}
		for _, st := range g.users {
			g.pruneUserLocked(st, now)
		}
		g.mu.Unlock()
	}
}
