<!DOCTYPE html>
<html lang="zh-CN">
<head>
<meta charset="UTF-8">
<meta name="viewport" content="width=device-width, initial-scale=1.0">
<title>用户访问审计看板 · Xboard AccessAudit</title>
<style>
  :root {
    --bg: #f8fafc; --card: #ffffff; --text: #0f172a; --muted: #64748b;
    --border: #e2e8f0; --primary: #2563eb; --danger: #dc2626; --danger-bg: #fef2f2;
    --ok: #16a34a; --ok-bg: #f0fdf4; --warn: #d97706; --warn-bg: #fffbeb;
  }
  @media (prefers-color-scheme: dark) {
    :root {
      --bg: #0b1120; --card: #111827; --text: #f1f5f9; --muted: #94a3b8;
      --border: #1e293b; --primary: #3b82f6; --danger: #f87171; --danger-bg: #450a0a;
      --ok: #4ade80; --ok-bg: #052e16; --warn: #fbbf24; --warn-bg: #451a03;
    }
  }
  * { box-sizing: border-box; }
  body { margin: 0; font-family: -apple-system, BlinkMacSystemFont, "Segoe UI", Roboto, sans-serif; background: var(--bg); color: var(--text); font-size: 14px; }
  .wrap { max-width: 1360px; margin: 0 auto; padding: 20px; }
  .header { display: flex; justify-content: space-between; align-items: center; flex-wrap: wrap; gap: 12px; margin-bottom: 18px; }
  .header h1 { margin: 0; font-size: 20px; font-weight: 700; }
  .header .sub { color: var(--muted); font-size: 13px; margin-top: 2px; }
  .toolbar { display: flex; gap: 8px; flex-wrap: wrap; align-items: center; }
  .card { background: var(--card); border: 1px solid var(--border); border-radius: 10px; padding: 16px; margin-bottom: 16px; }
  .kpis { display: grid; grid-template-columns: repeat(auto-fit, minmax(200px, 1fr)); gap: 12px; margin-bottom: 16px; }
  .kpi .label { color: var(--muted); font-size: 12px; }
  .kpi .val { font-size: 26px; font-weight: 700; margin-top: 4px; }
  .kpi.danger .val { color: var(--danger); }
  .grid2 { display: grid; grid-template-columns: repeat(auto-fit, minmax(320px, 1fr)); gap: 16px; margin-bottom: 16px; }
  .filters { display: flex; flex-wrap: wrap; gap: 10px; align-items: center; }
  input, select { background: var(--bg); color: var(--text); border: 1px solid var(--border); border-radius: 6px; padding: 7px 10px; font-size: 13px; }
  button { background: var(--primary); color: #fff; border: none; border-radius: 6px; padding: 7px 14px; font-size: 13px; font-weight: 600; cursor: pointer; }
  button.secondary { background: transparent; color: var(--text); border: 1px solid var(--border); }
  button.danger { background: var(--danger); }
  button:disabled { opacity: 0.5; cursor: not-allowed; }
  table { width: 100%; border-collapse: collapse; font-size: 13px; }
  th, td { padding: 9px 10px; border-bottom: 1px solid var(--border); text-align: left; vertical-align: middle; }
  th { color: var(--muted); font-weight: 600; white-space: nowrap; }
  tr.flagged { background: var(--danger-bg); }
  .badge { display: inline-block; padding: 2px 8px; border-radius: 999px; font-size: 11px; font-weight: 600; }
  .badge-danger { background: var(--danger-bg); color: var(--danger); border: 1px solid var(--danger); }
  .badge-ok { background: var(--ok-bg); color: var(--ok); }
  .badge-warn { background: var(--warn-bg); color: var(--warn); }
  .mono { font-family: ui-monospace, SFMono-Regular, Menlo, monospace; font-size: 12px; }
  .pager { display: flex; justify-content: space-between; align-items: center; margin-top: 12px; }
  .auth-box { max-width: 460px; margin: 60px auto; }
  .muted { color: var(--muted); }
  .clickable { color: var(--primary); cursor: pointer; text-decoration: underline; }
  .overflow { overflow-x: auto; }
</style>
</head>
<body>
<div class="wrap">
  <div id="authGate" class="card auth-box" style="display:none;">
    <h2 style="margin-top:0;">管理员鉴权</h2>
    <p class="muted">本页面复用 Xboard 管理员 Sanctum Token（优先自动读取同域浏览器已登录的管理员凭据）。如果未检测到登录态，请粘贴管理员 Bearer Token：</p>
    <div style="display:flex; gap:8px;">
      <input id="tokenInput" type="password" placeholder="粘贴管理员 Token（不含 Bearer 前缀也可）" style="flex:1;" />
      <button onclick="saveToken()">进入看板</button>
    </div>
    <p id="authErr" style="color:var(--danger); margin-bottom:0;"></p>
  </div>

  <div id="app" style="display:none;">
    <div class="header">
      <div>
        <h1>用户访问审计看板</h1>
        <div class="sub">分用户真实访问域名审计 · 违规命中标红 · 数据源：xboard-core → MariaDB</div>
      </div>
      <div class="toolbar">
        <select id="statsHours" onchange="loadStats()">
          <option value="6">近 6 小时统计</option>
          <option value="24" selected>近 24 小时统计</option>
          <option value="168">近 7 天统计</option>
        </select>
        <button class="secondary" onclick="refreshAll()">刷新</button>
        <button class="secondary" onclick="exportCSV()">导出 CSV</button>
        <button class="danger" onclick="purgeOld()">清理过期日志</button>
        <button class="secondary" onclick="clearToken()">切换凭据</button>
      </div>
    </div>

    <div class="kpis">
      <div class="card kpi"><div class="label">统计周期聚合记录数</div><div class="val" id="kpiRows">-</div></div>
      <div class="card kpi"><div class="label">累计请求命中次数</div><div class="val" id="kpiHits">-</div></div>
      <div class="card kpi"><div class="label">活跃用户数</div><div class="val" id="kpiUsers">-</div></div>
      <div class="card kpi danger"><div class="label">违规规则命中数</div><div class="val" id="kpiFlagged">-</div></div>
    </div>

    <div class="grid2">
      <div class="card">
        <h3 style="margin:0 0 10px 0; font-size:15px;">违规命中排行（Top 用户）</h3>
        <div class="overflow">
          <table>
            <thead><tr><th>用户</th><th>违规条数</th><th>累计命中</th></tr></thead>
            <tbody id="topFlaggedBody"><tr><td colspan="3" class="muted">加载中...</td></tr></tbody>
          </table>
        </div>
      </div>
      <div class="card">
        <h3 style="margin:0 0 10px 0; font-size:15px;">热门访问域名（Top 15）</h3>
        <div class="overflow">
          <table>
            <thead><tr><th>目标域名</th><th>用户数</th><th>总命中</th></tr></thead>
            <tbody id="topHostsBody"><tr><td colspan="3" class="muted">加载中...</td></tr></tbody>
          </table>
        </div>
      </div>
    </div>

    <div class="card">
      <div class="filters" style="margin-bottom:14px;">
        <input id="fEmail" placeholder="用户邮箱关键词" style="width:180px;" />
        <input id="fUid" type="number" placeholder="UID" style="width:90px;" />
        <input id="fNode" type="number" placeholder="节点 ID" style="width:90px;" />
        <input id="fHost" placeholder="目标域名（如 google.com）" style="width:220px;" />
        <select id="fAction">
          <option value="">全部动作</option>
          <option value="direct">direct (放行)</option>
          <option value="block">block (拦截)</option>
        </select>
        <label style="display:flex; align-items:center; gap:5px; cursor:pointer;">
          <input id="fFlagged" type="checkbox" /> 仅看违规命中
        </label>
        <button onclick="searchLogs(1)">查询</button>
        <button class="secondary" onclick="resetFilters()">重置</button>
      </div>

      <div class="overflow">
        <table>
          <thead>
            <tr>
              <th>时间</th>
              <th>用户</th>
              <th>节点</th>
              <th>源 IP (/64)</th>
              <th>目标域名 : 端口</th>
              <th>协议 / 动作</th>
              <th>次数</th>
              <th>审计状态</th>
            </tr>
          </thead>
          <tbody id="logsBody"><tr><td colspan="8" class="muted">加载中...</td></tr></tbody>
        </table>
      </div>

      <div class="pager">
        <div class="muted" id="pagerInfo">共 0 条</div>
        <div style="display:flex; gap:8px;">
          <button class="secondary" id="btnPrev" onclick="searchLogs(curPage - 1)">上一页</button>
          <button class="secondary" id="btnNext" onclick="searchLogs(curPage + 1)">下一页</button>
        </div>
      </div>
    </div>
  </div>
</div>

<script>
const API_BASE = '/api/v2/plugin/access-audit/admin';
let curPage = 1;
const pageSize = 50;

function extractTokenString(raw) {
  if (!raw || typeof raw !== 'string') return '';
  let v = raw.trim();
  if (!v) return '';
  if ((v.startsWith('{') && v.endsWith('}')) || (v.startsWith('"') && v.endsWith('"'))) {
    try {
      const parsed = JSON.parse(v);
      if (typeof parsed === 'string') {
        v = parsed.trim();
      } else if (parsed && typeof parsed === 'object') {
        // Xboard Admin 后台默认以 {"value":"Bearer ...","time":...,"expire":...} 存入 localStorage.XBOARD_ACCESS_TOKEN
        if (parsed.expire && typeof parsed.expire === 'number' && parsed.expire <= Date.now()) {
          return '';
        }
        const cand = parsed.value ?? parsed.auth_data ?? parsed.authData ?? parsed.access_token ?? parsed.token ?? (parsed.state && (parsed.state.auth_data ?? parsed.state.token));
        v = typeof cand === 'string' ? cand.trim() : '';
      }
    } catch {}
  }
  v = v.replace(/^Bearer\s+/i, '').trim();
  return v.length > 10 ? v : '';
}

function detectToken() {
  // 优先读取手动保存凭据，其次读取 Xboard 后台标准键 XBOARD_ACCESS_TOKEN（不要把用户订阅 token 误当管理员凭据）
  const keys = [
    'access_audit_admin_token',
    'XBOARD_ACCESS_TOKEN',
    'Xboard_access_token',
    'xboard_access_token',
    'auth_data',
    'authorization',
    'access_token',
  ];
  for (const store of [localStorage, sessionStorage]) {
    for (const k of keys) {
      let raw = null;
      try { raw = store.getItem(k); } catch {}
      const tok = extractTokenString(raw);
      if (tok) return tok;
    }
  }
  return '';
}

function authHeader() {
  const t = detectToken();
  return t ? { 'Authorization': 'Bearer ' + t } : {};
}

async function apiGet(path) {
  const res = await fetch(API_BASE + path, { headers: { ...authHeader(), 'Accept': 'application/json' } });
  if (res.status === 401 || res.status === 403) {
    showAuth('管理员鉴权失败（HTTP ' + res.status + '），请确认已登录 Xboard 后台或粘贴有效管理员 Token。');
    throw new Error('unauthorized');
  }
  if (!res.ok) throw new Error('HTTP ' + res.status);
  return res.json();
}

function showAuth(msg) {
  document.getElementById('app').style.display = 'none';
  document.getElementById('authGate').style.display = 'block';
  document.getElementById('authErr').textContent = msg || '';
}

function saveToken() {
  const raw = document.getElementById('tokenInput').value.trim().replace(/^Bearer\s+/i, '');
  if (!raw) return;
  localStorage.setItem('access_audit_admin_token', raw);
  boot();
}

function clearToken() {
  localStorage.removeItem('access_audit_admin_token');
  showAuth('');
}

function esc(s) {
  return String(s ?? '').replace(/[&<>"']/g, c => ({'&':'&amp;','<':'&lt;','>':'&gt;','"':'&quot;',"'":'&#39;'}[c]));
}

function fmtTime(ts) {
  if (!ts) return '-';
  const d = new Date(ts * 1000);
  const pad = n => String(n).padStart(2, '0');
  return `${d.getFullYear()}-${pad(d.getMonth()+1)}-${pad(d.getDate())} ${pad(d.getHours())}:${pad(d.getMinutes())}:${pad(d.getSeconds())}`;
}

function buildFilterQuery(page) {
  const p = new URLSearchParams();
  if (page) { p.set('page', page); p.set('page_size', pageSize); }
  const email = document.getElementById('fEmail').value.trim();
  const uid = document.getElementById('fUid').value.trim();
  const node = document.getElementById('fNode').value.trim();
  const host = document.getElementById('fHost').value.trim();
  const action = document.getElementById('fAction').value;
  const flagged = document.getElementById('fFlagged').checked;
  if (email) p.set('email', email);
  if (uid) p.set('user_id', uid);
  if (node) p.set('node_id', node);
  if (host) p.set('host', host);
  if (action) p.set('action', action);
  if (flagged) p.set('flagged', '1');
  return p.toString();
}

async function loadStats() {
  const hours = document.getElementById('statsHours').value;
  const res = await apiGet('/stats?hours=' + hours);
  const s = res.data.summary || {};
  document.getElementById('kpiRows').textContent = s.total_rows ?? 0;
  document.getElementById('kpiHits').textContent = s.total_hits ?? 0;
  document.getElementById('kpiUsers').textContent = s.active_users ?? 0;
  document.getElementById('kpiFlagged').textContent = s.flagged_rows ?? 0;

  const fu = res.data.top_flagged_users || [];
  document.getElementById('topFlaggedBody').innerHTML = fu.length
    ? fu.map(u => `<tr>
        <td><span class="clickable" data-filter-uid="${Number(u.user_id) || 0}">${esc(u.user_email || ('UID #' + u.user_id))}</span> <span class="muted">#${Number(u.user_id) || 0}</span></td>
        <td><span class="badge badge-danger">${Number(u.flagged_records) || 0}</span></td>
        <td>${Number(u.flagged_hits) || 0}</td>
      </tr>`).join('')
    : '<tr><td colspan="3" class="muted">暂无违规命中记录</td></tr>';

  const th = res.data.top_hosts || [];
  document.getElementById('topHostsBody').innerHTML = th.length
    ? th.map(h => `<tr class="${h.is_flagged ? 'flagged' : ''}">
        <td class="mono"><span class="clickable" data-filter-host="${esc(h.target_host)}">${esc(h.target_host)}</span></td>
        <td>${Number(h.user_count) || 0}</td>
        <td>${Number(h.total_hits) || 0}</td>
      </tr>`).join('')
    : '<tr><td colspan="3" class="muted">暂无访问记录</td></tr>';
}

async function searchLogs(page) {
  curPage = Math.max(1, page || 1);
  const res = await apiGet('/logs?' + buildFilterQuery(curPage));
  const list = res.data || [];
  const total = res.total || 0;
  const maxPage = Math.max(1, Math.ceil(total / pageSize));

  document.getElementById('logsBody').innerHTML = list.length
    ? list.map(r => `<tr class="${r.is_flagged ? 'flagged' : ''}">
        <td class="mono">${fmtTime(r.last_seen_at || r.created_at)}</td>
        <td><span class="clickable" data-filter-uid="${Number(r.user_id) || 0}">${esc(r.user_email || ('UID #' + r.user_id))}</span> <span class="muted">#${Number(r.user_id) || 0}</span></td>
        <td>${esc(r.node_name || ('Node #' + r.node_id))}</td>
        <td class="mono">${esc(r.src_ip)}</td>
        <td class="mono"><span class="clickable" data-filter-host="${esc(r.target_host)}">${esc(r.target_host)}</span>:${Number(r.target_port) || 0}</td>
        <td><span class="badge ${r.action === 'block' ? 'badge-warn' : 'badge-ok'}">${esc(r.network)} / ${esc(r.action)}</span></td>
        <td>${Number(r.hit_count) || 0}</td>
        <td>${r.is_flagged ? `<span class="badge badge-danger">违规: ${esc(r.matched_rule)}</span>` : '<span class="muted">正常</span>'}</td>
      </tr>`).join('')
    : '<tr><td colspan="8" class="muted">没有匹配的访问记录</td></tr>';

  document.getElementById('pagerInfo').textContent = `第 ${curPage} / ${maxPage} 页 · 共 ${total} 条`;
  document.getElementById('btnPrev').disabled = curPage <= 1;
  document.getElementById('btnNext').disabled = curPage >= maxPage;
}

function filterByUser(uid) {
  document.getElementById('fUid').value = uid;
  searchLogs(1);
}

function filterByHost(host) {
  document.getElementById('fHost').value = host;
  searchLogs(1);
}

// 统一事件委托，杜绝在 onclick 内联 JS 中拼接用户输入引发存储型 XSS
document.addEventListener('click', (e) => {
  const el = e.target.closest('[data-filter-uid], [data-filter-host]');
  if (!el) return;
  if (el.hasAttribute('data-filter-uid')) {
    filterByUser(el.getAttribute('data-filter-uid'));
  } else if (el.hasAttribute('data-filter-host')) {
    filterByHost(el.getAttribute('data-filter-host'));
  }
});

function resetFilters() {
  for (const id of ['fEmail', 'fUid', 'fNode', 'fHost']) document.getElementById(id).value = '';
  document.getElementById('fAction').value = '';
  document.getElementById('fFlagged').checked = false;
  searchLogs(1);
}

async function exportCSV() {
  const res = await fetch(API_BASE + '/export?' + buildFilterQuery(0), { headers: authHeader() });
  if (!res.ok) { alert('导出失败: HTTP ' + res.status); return; }
  const blob = await res.blob();
  const url = URL.createObjectURL(blob);
  const a = document.createElement('a');
  a.href = url;
  a.download = 'access-audit.csv';
  a.click();
  setTimeout(() => URL.revokeObjectURL(url), 1000);
}

async function purgeOld() {
  const days = prompt('请输入要保留的天数（将删除早于该天数的历史审计日志，至少 1 天）：', '14');
  if (days === null) return;
  const n = parseInt(days, 10);
  if (!Number.isFinite(n) || n < 1) { alert('天数必须为大于等于 1 的整数'); return; }
  const res = await fetch(API_BASE + '/purge', {
    method: 'POST',
    headers: { ...authHeader(), 'Content-Type': 'application/json', 'Accept': 'application/json' },
    body: JSON.stringify({ older_than_days: n })
  });
  if (!res.ok) { alert('清理失败: HTTP ' + res.status); return; }
  const data = await res.json();
  alert('已清理 ' + (data?.data?.deleted ?? 0) + ' 条历史记录');
  refreshAll();
}

async function refreshAll() {
  await Promise.all([loadStats(), searchLogs(curPage)]);
}

async function boot() {
  if (!detectToken()) {
    showAuth('');
    return;
  }
  document.getElementById('authGate').style.display = 'none';
  document.getElementById('app').style.display = 'block';
  try {
    await refreshAll();
  } catch (e) {
    if (e.message !== 'unauthorized') alert('加载失败：' + e.message);
  }
}

boot();
</script>
</body>
</html>
