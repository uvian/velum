<!DOCTYPE html>
<html lang="zh-CN">
<head>
<meta charset="UTF-8">
<meta name="viewport" content="width=device-width, initial-scale=1.0">
<meta name="theme-color" content="#ffffff" id="metaThemeColor">
<title>用户访问审计看板 · Xboard AccessAudit</title>
<script>
// 首帧前同步 Xboard 后台 vite-ui-theme，彻底消除暗黑模式切换闪烁
(() => {
  try {
    const saved = localStorage.getItem('vite-ui-theme') || 'system';
    const isDark = saved === 'dark' || (saved === 'system' && window.matchMedia && window.matchMedia('(prefers-color-scheme: dark)').matches);
    document.documentElement.classList.toggle('dark', isDark);
    document.documentElement.classList.toggle('light', !isDark);
    const meta = document.getElementById('metaThemeColor');
    if (meta) meta.setAttribute('content', isDark ? '#020817' : '#ffffff');
  } catch {}
})();
</script>
<style>
  /* 严格对齐 cedar2025/xboard-admin-dist 的 shadcn/ui Slate 色彩令牌与圆角规范 */
  :root {
    --header-height: 4rem;
    --background: 0 0% 100%;
    --surface: 210 40% 98%;
    --foreground: 222.2 84% 4.9%;
    --card: 0 0% 100%;
    --card-foreground: 222.2 84% 4.9%;
    --popover: 0 0% 100%;
    --popover-foreground: 222.2 84% 4.9%;
    --primary: 222.2 47.4% 11.2%;
    --primary-foreground: 210 40% 98%;
    --secondary: 210 40% 96.1%;
    --secondary-foreground: 222.2 47.4% 11.2%;
    --muted: 210 40% 96.1%;
    --muted-foreground: 215.4 16.3% 46.9%;
    --accent: 210 40% 96.1%;
    --accent-foreground: 222.2 47.4% 11.2%;
    --destructive: 0 84.2% 60.2%;
    --destructive-foreground: 210 40% 98%;
    --border: 214.3 31.8% 91.4%;
    --input: 214.3 31.8% 91.4%;
    --ring: 222.2 84% 4.9%;
    --radius: 0.5rem;

    --emerald: 158 64% 38%;
    --emerald-bg: 152 81% 96%;
    --amber: 32 95% 44%;
    --amber-bg: 48 96% 94%;
    --rose: 347 77% 50%;
    --rose-bg: 356 100% 97%;
    --chart-total: 221 83% 53%;
    --chart-flagged: 347 77% 50%;
    --chart-blocked: 32 95% 44%;
    --shadow-sm: 0 1px 2px 0 rgb(15 23 42 / 0.05);
    --shadow: 0 1px 3px 0 rgb(15 23 42 / 0.08), 0 1px 2px -1px rgb(15 23 42 / 0.06);
    --shadow-lg: 0 10px 25px -5px rgb(15 23 42 / 0.12), 0 8px 10px -6px rgb(15 23 42 / 0.08);
  }

  .dark {
    --background: 222.2 84% 4.9%;
    --surface: 222.2 47% 7.5%;
    --foreground: 210 40% 98%;
    --card: 222.2 84% 4.9%;
    --card-foreground: 210 40% 98%;
    --popover: 222.2 84% 4.9%;
    --popover-foreground: 210 40% 98%;
    --primary: 210 40% 98%;
    --primary-foreground: 222.2 47.4% 11.2%;
    --secondary: 217.2 32.6% 17.5%;
    --secondary-foreground: 210 40% 98%;
    --muted: 217.2 32.6% 17.5%;
    --muted-foreground: 215 20.2% 65.1%;
    --accent: 217.2 32.6% 17.5%;
    --accent-foreground: 210 40% 98%;
    --destructive: 0 62.8% 50.6%;
    --destructive-foreground: 210 40% 98%;
    --border: 217.2 32.6% 17.5%;
    --input: 217.2 32.6% 17.5%;
    --ring: 212.7 26.8% 83.9%;

    --emerald: 156 72% 52%;
    --emerald-bg: 162 84% 10%;
    --amber: 38 92% 56%;
    --amber-bg: 32 81% 12%;
    --rose: 351 95% 71%;
    --rose-bg: 345 75% 13%;
    --chart-total: 217 91% 65%;
    --chart-flagged: 351 95% 71%;
    --chart-blocked: 38 92% 56%;
    --shadow-sm: 0 1px 2px 0 rgb(0 0 0 / 0.35);
    --shadow: 0 1px 3px 0 rgb(0 0 0 / 0.45), 0 1px 2px -1px rgb(0 0 0 / 0.35);
    --shadow-lg: 0 10px 30px -5px rgb(0 0 0 / 0.6);
  }

  * { box-sizing: border-box; }
  html, body { height: 100%; }
  body {
    margin: 0;
    font-family: ui-sans-serif, system-ui, -apple-system, BlinkMacSystemFont, "Segoe UI", Roboto, sans-serif, "Apple Color Emoji", "Segoe UI Emoji";
    background: hsl(var(--surface));
    color: hsl(var(--foreground));
    font-size: 14px;
    line-height: 1.5;
    -webkit-font-smoothing: antialiased;
  }

  .mono { font-family: ui-monospace, SFMono-Regular, Menlo, Monaco, Consolas, "Liberation Mono", monospace; }
  .num { font-variant-numeric: tabular-nums; }
  .muted { color: hsl(var(--muted-foreground)); }

  /* 顶部导航栏（对齐 Xboard Admin 4rem 顶栏） */
  .topbar {
    position: sticky;
    top: 0;
    z-index: 40;
    height: var(--header-height);
    background: hsl(var(--background) / 0.88);
    backdrop-filter: blur(10px);
    -webkit-backdrop-filter: blur(10px);
    border-bottom: 1px solid hsl(var(--border));
  }
  .topbar-inner {
    max-width: 1440px;
    height: 100%;
    margin: 0 auto;
    padding: 0 24px;
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: 16px;
  }
  .brand { display: flex; align-items: center; gap: 12px; min-width: 0; }
  .brand-icon {
    width: 36px; height: 36px;
    border-radius: var(--radius);
    background: hsl(var(--primary));
    color: hsl(var(--primary-foreground));
    display: inline-flex; align-items: center; justify-content: center;
    flex-shrink: 0;
    box-shadow: var(--shadow-sm);
  }
  .brand-title { font-size: 16px; font-weight: 600; letter-spacing: -0.01em; margin: 0; display: flex; align-items: center; gap: 8px; flex-wrap: wrap; }
  .brand-sub { font-size: 12px; color: hsl(var(--muted-foreground)); margin-top: 1px; white-space: nowrap; overflow: hidden; text-overflow: ellipsis; }
  .topbar-actions { display: flex; align-items: center; gap: 8px; flex-wrap: wrap; }

  /* 主容器 */
  .container { max-width: 1440px; margin: 0 auto; padding: 20px 24px 40px; }

  /* shadcn 卡片 */
  .card {
    background: hsl(var(--card));
    color: hsl(var(--card-foreground));
    border: 1px solid hsl(var(--border));
    border-radius: 0.75rem;
    box-shadow: var(--shadow-sm);
  }
  .card-head {
    padding: 16px 20px 12px;
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: 12px;
    flex-wrap: wrap;
  }
  .card-title { font-size: 15px; font-weight: 600; letter-spacing: -0.01em; margin: 0; display: flex; align-items: center; gap: 8px; }
  .card-desc { font-size: 12px; color: hsl(var(--muted-foreground)); margin: 2px 0 0; }
  .card-body { padding: 0 20px 18px; }
  .section-gap { margin-bottom: 18px; }

  /* 按钮（shadcn Button variants） */
  .btn, a.btn {
    display: inline-flex; align-items: center; justify-content: center; gap: 6px;
    height: 34px; padding: 0 12px;
    border-radius: calc(var(--radius) - 2px);
    font-size: 13px; font-weight: 500;
    white-space: nowrap; text-decoration: none; cursor: pointer;
    border: 1px solid transparent;
    transition: background-color 0.15s, color 0.15s, border-color 0.15s, opacity 0.15s;
  }
  .btn:focus-visible, input:focus-visible, select:focus-visible {
    outline: 2px solid hsl(var(--ring));
    outline-offset: 1px;
  }
  .btn:disabled { opacity: 0.45; cursor: not-allowed; }
  .btn-sm { height: 30px; padding: 0 10px; font-size: 12px; }
  .btn-icon { width: 34px; padding: 0; }
  .btn-primary {
    background: hsl(var(--primary));
    color: hsl(var(--primary-foreground));
    box-shadow: var(--shadow-sm);
  }
  .btn-primary:hover:not(:disabled) { opacity: 0.9; }
  .btn-outline {
    background: hsl(var(--background));
    color: hsl(var(--foreground));
    border-color: hsl(var(--input));
    box-shadow: var(--shadow-sm);
  }
  .btn-outline:hover:not(:disabled) { background: hsl(var(--accent)); color: hsl(var(--accent-foreground)); }
  .btn-ghost { background: transparent; color: hsl(var(--foreground)); }
  .btn-ghost:hover:not(:disabled) { background: hsl(var(--accent)); }
  .btn-danger-outline {
    background: hsl(var(--background));
    color: hsl(var(--rose));
    border-color: hsl(var(--rose) / 0.35);
  }
  .btn-danger-outline:hover:not(:disabled) { background: hsl(var(--rose-bg)); }
  .btn-danger {
    background: hsl(var(--destructive));
    color: hsl(var(--destructive-foreground));
  }
  .btn-danger:hover:not(:disabled) { opacity: 0.9; }

  /* 分段切换器（时间窗口） */
  .seg {
    display: inline-flex; align-items: center;
    background: hsl(var(--muted));
    padding: 3px;
    border-radius: var(--radius);
    border: 1px solid hsl(var(--border));
  }
  .seg button {
    height: 26px; padding: 0 10px; border: none; border-radius: calc(var(--radius) - 3px);
    background: transparent; color: hsl(var(--muted-foreground));
    font-size: 12px; font-weight: 500; cursor: pointer;
    transition: all 0.15s;
  }
  .seg button.active {
    background: hsl(var(--background));
    color: hsl(var(--foreground));
    box-shadow: var(--shadow-sm);
  }

  /* 状态小点 & 徽章 */
  .pill {
    display: inline-flex; align-items: center; gap: 5px;
    padding: 2px 8px;
    border-radius: 9999px;
    font-size: 11px; font-weight: 500;
    line-height: 1.4;
    border: 1px solid transparent;
    white-space: nowrap;
  }
  .pill-muted { background: hsl(var(--secondary)); color: hsl(var(--secondary-foreground)); border-color: hsl(var(--border)); }
  .pill-ok { background: hsl(var(--emerald-bg)); color: hsl(var(--emerald)); border-color: hsl(var(--emerald) / 0.22); }
  .pill-warn { background: hsl(var(--amber-bg)); color: hsl(var(--amber)); border-color: hsl(var(--amber) / 0.28); }
  .pill-danger { background: hsl(var(--rose-bg)); color: hsl(var(--rose)); border-color: hsl(var(--rose) / 0.3); }

  .dot { width: 7px; height: 7px; border-radius: 50%; display: inline-block; }
  .dot-live { background: hsl(var(--emerald)); box-shadow: 0 0 0 3px hsl(var(--emerald) / 0.22); }
  .dot-off { background: hsl(var(--muted-foreground) / 0.5); }

  /* KPI 5 列卡片 */
  .kpi-grid {
    display: grid;
    grid-template-columns: repeat(5, minmax(0, 1fr));
    gap: 14px;
    margin-bottom: 18px;
  }
  @media (max-width: 1180px) { .kpi-grid { grid-template-columns: repeat(3, minmax(0, 1fr)); } }
  @media (max-width: 720px)  { .kpi-grid { grid-template-columns: repeat(2, minmax(0, 1fr)); } }
  @media (max-width: 460px)  { .kpi-grid { grid-template-columns: 1fr; } }

  .kpi-card { padding: 16px 18px; position: relative; transition: border-color 0.15s, box-shadow 0.15s; }
  .kpi-card:hover { box-shadow: var(--shadow); }
  .kpi-top { display: flex; align-items: center; justify-content: space-between; margin-bottom: 8px; }
  .kpi-label { font-size: 12px; font-weight: 500; color: hsl(var(--muted-foreground)); }
  .kpi-ico { color: hsl(var(--muted-foreground)); display: inline-flex; }
  .kpi-val { font-size: 26px; font-weight: 700; letter-spacing: -0.02em; line-height: 1.15; }
  .kpi-sub { font-size: 11px; color: hsl(var(--muted-foreground)); margin-top: 6px; }
  .kpi-card.is-danger .kpi-val { color: hsl(var(--rose)); }
  .kpi-card.is-danger .kpi-ico { color: hsl(var(--rose)); }
  .kpi-card.is-warn .kpi-val { color: hsl(var(--amber)); }
  .kpi-card.is-warn .kpi-ico { color: hsl(var(--amber)); }

  /* 趋势图区域 */
  .chart-wrap { position: relative; width: 100%; height: 220px; user-select: none; }
  .chart-svg { width: 100%; height: 100%; display: block; overflow: visible; }
  .chart-legend { display: flex; align-items: center; gap: 14px; font-size: 12px; color: hsl(var(--muted-foreground)); flex-wrap: wrap; }
  .legend-item { display: inline-flex; align-items: center; gap: 6px; }
  .legend-swatch { width: 10px; height: 10px; border-radius: 3px; }
  .chart-tooltip {
    position: absolute;
    pointer-events: none;
    z-index: 20;
    min-width: 175px;
    padding: 10px 12px;
    border-radius: var(--radius);
    background: hsl(var(--popover));
    color: hsl(var(--popover-foreground));
    border: 1px solid hsl(var(--border));
    box-shadow: var(--shadow-lg);
    font-size: 12px;
    display: none;
  }
  .tt-time { font-weight: 600; margin-bottom: 6px; padding-bottom: 5px; border-bottom: 1px solid hsl(var(--border)); }
  .tt-row { display: flex; justify-content: space-between; align-items: center; gap: 12px; margin-top: 3px; }

  /* 两列洞察面板 */
  .grid-2 { display: grid; grid-template-columns: repeat(2, minmax(0, 1fr)); gap: 18px; margin-bottom: 18px; }
  @media (max-width: 960px) { .grid-2 { grid-template-columns: 1fr; } }

  .rank-list { display: flex; flex-direction: column; gap: 8px; }
  .rank-item {
    display: grid;
    grid-template-columns: minmax(0, 1fr) auto;
    gap: 6px 12px;
    padding: 9px 12px;
    border-radius: var(--radius);
    border: 1px solid hsl(var(--border));
    background: hsl(var(--background));
    transition: background-color 0.12s, border-color 0.12s;
  }
  .rank-item:hover { background: hsl(var(--accent) / 0.55); }
  .rank-item.is-flagged { border-color: hsl(var(--rose) / 0.35); background: hsl(var(--rose-bg) / 0.45); }
  .rank-main { min-width: 0; display: flex; align-items: center; gap: 8px; }
  .rank-bar-track { grid-column: 1 / -1; height: 4px; border-radius: 999px; background: hsl(var(--muted)); overflow: hidden; }
  .rank-bar-fill { height: 100%; border-radius: 999px; background: hsl(var(--chart-total)); transition: width 0.25s ease; }
  .rank-item.is-flagged .rank-bar-fill { background: hsl(var(--rose)); }
  .rank-bar-fill.is-blocked { background: hsl(var(--amber)); }
  .rank-meta { display: flex; align-items: center; gap: 8px; font-size: 12px; color: hsl(var(--muted-foreground)); white-space: nowrap; }
  .truncate { overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }

  /* 筛选区 */
  .filter-bar {
    display: flex; flex-direction: column; gap: 10px;
    padding: 14px 20px;
    border-top: 1px solid hsl(var(--border));
    border-bottom: 1px solid hsl(var(--border));
    background: hsl(var(--muted) / 0.3);
  }
  .filter-row { display: flex; flex-wrap: wrap; gap: 8px; align-items: center; }
  input[type="text"], input[type="number"], input[type="password"], input[type="datetime-local"], select {
    height: 34px;
    background: hsl(var(--background));
    color: hsl(var(--foreground));
    border: 1px solid hsl(var(--input));
    border-radius: calc(var(--radius) - 2px);
    padding: 0 10px;
    font-size: 13px;
    font-family: inherit;
    transition: border-color 0.15s;
  }
  input::placeholder { color: hsl(var(--muted-foreground)); }
  .check-pill {
    display: inline-flex; align-items: center; gap: 6px;
    height: 34px; padding: 0 11px;
    border: 1px solid hsl(var(--input));
    border-radius: calc(var(--radius) - 2px);
    background: hsl(var(--background));
    font-size: 13px; cursor: pointer; user-select: none;
  }
  .check-pill input { accent-color: hsl(var(--rose)); width: 14px; height: 14px; margin: 0; }
  .check-pill.checked { border-color: hsl(var(--rose) / 0.5); background: hsl(var(--rose-bg)); color: hsl(var(--rose)); font-weight: 500; }

  /* 数据表 */
  .table-wrap { overflow-x: auto; }
  table { width: 100%; border-collapse: collapse; font-size: 13px; }
  thead th {
    padding: 10px 14px;
    text-align: left;
    font-size: 12px; font-weight: 500;
    color: hsl(var(--muted-foreground));
    background: hsl(var(--muted) / 0.45);
    border-bottom: 1px solid hsl(var(--border));
    white-space: nowrap;
  }
  tbody td {
    padding: 11px 14px;
    border-bottom: 1px solid hsl(var(--border));
    vertical-align: middle;
  }
  tbody tr { transition: background-color 0.12s; }
  tbody tr:hover { background: hsl(var(--muted) / 0.35); }
  tbody tr.row-flagged { background: hsl(var(--rose-bg) / 0.55); }
  tbody tr.row-flagged:hover { background: hsl(var(--rose-bg) / 0.85); }
  tbody tr:last-child td { border-bottom: none; }

  .clickable {
    color: hsl(var(--foreground));
    font-weight: 500;
    cursor: pointer;
    text-decoration: none;
    border-bottom: 1px dashed hsl(var(--muted-foreground) / 0.5);
    transition: color 0.12s, border-color 0.12s;
  }
  .clickable:hover { color: hsl(var(--chart-total)); border-color: hsl(var(--chart-total)); }

  /* 分页栏 */
  .pager {
    padding: 12px 20px;
    border-top: 1px solid hsl(var(--border));
    display: flex; align-items: center; justify-content: space-between;
    flex-wrap: wrap; gap: 12px;
    font-size: 13px;
  }
  .pager-right { display: flex; align-items: center; gap: 8px; }

  /* 鉴权门禁卡片 */
  .auth-shell {
    min-height: 100vh;
    display: flex; align-items: center; justify-content: center;
    padding: 24px;
  }
  .auth-card { width: 100%; max-width: 460px; padding: 28px; box-shadow: var(--shadow-lg); }
  .auth-card h2 { margin: 12px 0 6px; font-size: 20px; font-weight: 600; letter-spacing: -0.02em; }

  /* 弹窗（替代浏览器 prompt/alert） */
  .modal-backdrop {
    position: fixed; inset: 0; z-index: 60;
    background: rgb(2 8 23 / 0.55);
    backdrop-filter: blur(3px);
    display: none; align-items: center; justify-content: center; padding: 20px;
  }
  .modal-backdrop.open { display: flex; }
  .modal { width: 100%; max-width: 440px; padding: 22px; box-shadow: var(--shadow-lg); }
  .modal h3 { margin: 0 0 6px; font-size: 16px; font-weight: 600; }
  .modal-actions { display: flex; justify-content: flex-end; gap: 8px; margin-top: 18px; }

  /* Toast 提示 */
  .toast-stack {
    position: fixed; right: 20px; bottom: 20px; z-index: 70;
    display: flex; flex-direction: column; gap: 8px; pointer-events: none;
  }
  .toast {
    pointer-events: auto;
    min-width: 240px; max-width: 380px;
    padding: 11px 14px;
    border-radius: var(--radius);
    background: hsl(var(--popover));
    color: hsl(var(--popover-foreground));
    border: 1px solid hsl(var(--border));
    box-shadow: var(--shadow-lg);
    font-size: 13px;
    display: flex; align-items: center; gap: 10px;
    animation: toastIn 0.18s ease-out;
  }
  .toast.toast-err { border-color: hsl(var(--rose) / 0.45); color: hsl(var(--rose)); }
  .toast.toast-ok { border-color: hsl(var(--emerald) / 0.45); }
  @keyframes toastIn { from { opacity: 0; transform: translateY(8px); } to { opacity: 1; transform: translateY(0); } }

  /* 空状态 */
  .empty-state { padding: 36px 16px; text-align: center; color: hsl(var(--muted-foreground)); font-size: 13px; }

  @media (max-width: 820px) {
    .topbar { height: auto; padding: 10px 0; }
    .topbar-inner { padding: 0 14px; flex-wrap: wrap; }
    .container { padding: 14px 14px 32px; }
  }
</style>
</head>
<body>

<!-- 管理员鉴权门禁 -->
<div id="authGate" class="auth-shell" style="display:none;">
  <div class="card auth-card">
    <div class="brand-icon" style="width:42px;height:42px;">
      <svg width="20" height="20" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><path d="M20 13c0 5-3.5 7.5-7.66 8.95a1 1 0 0 1-.67-.01C7.5 20.5 4 18 4 13V6a1 1 0 0 1 1-1c2 0 4.5-1.2 6.24-2.72a1.17 1.17 0 0 1 1.52 0C14.51 3.81 17 5 19 5a1 1 0 0 1 1 1z"/><path d="m9 12 2 2 4-4"/></svg>
    </div>
    <h2>管理员鉴权</h2>
    <p class="muted" style="margin:0 0 10px; font-size:13px;">
      看板优先复用同域 Xboard 管理后台的实时 Sanctum Token（<code>XBOARD_ACCESS_TOKEN</code>），遇 401/403 会自动清理失效旧凭据并依次尝试候选键。若尚未登录，请先打开 Xboard 后台登录，或手动粘贴管理员 Bearer Token：
    </p>
    <p class="muted" style="margin:0 0 14px; font-size:12px;">
      提示：使用 Firefox 容器扩展时，请在与 Xboard 管理后台相同的容器标签页内打开本看板，以便直接读取同容器凭据。
    </p>
    <div style="display:flex; gap:8px; margin-bottom:12px;">
      <input id="tokenInput" type="password" placeholder="粘贴管理员 Token（可不带 Bearer 前缀）" style="flex:1;" />
      <button class="btn btn-primary" id="btnSaveToken">进入看板</button>
    </div>
    <div style="display:flex; justify-content:space-between; align-items:center; gap:8px; flex-wrap:wrap;">
      <div style="display:flex; gap:8px; flex-wrap:wrap;">
        <a class="btn btn-outline btn-sm" href="{{ $adminUrl ?? '/' }}">前往 Xboard 管理后台登录</a>
        <button type="button" class="btn btn-ghost btn-sm" id="btnRetryAuto">重新自动识别</button>
      </div>
    </div>
    <div id="authErr" style="margin-top:10px; font-size:12px; color:hsl(var(--rose)); line-height:1.5;"></div>
  </div>
</div>

<!-- 主看板 -->
<div id="app" style="display:none;">
  <header class="topbar">
    <div class="topbar-inner">
      <div class="brand">
        <div class="brand-icon" aria-hidden="true">
          <svg width="18" height="18" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><path d="M20 13c0 5-3.5 7.5-7.66 8.95a1 1 0 0 1-.67-.01C7.5 20.5 4 18 4 13V6a1 1 0 0 1 1-1c2 0 4.5-1.2 6.24-2.72a1.17 1.17 0 0 1 1.52 0C14.51 3.81 17 5 19 5a1 1 0 0 1 1 1z"/><path d="m9 12 2 2 4-4"/></svg>
        </div>
        <div style="min-width:0;">
          <h1 class="brand-title">
            <span>用户访问审计看板</span>
            <span class="pill pill-muted">AccessAudit</span>
            <span class="pill pill-ok" id="credSourceBadge" style="display:none;" title="当前命中的管理员凭据来源"></span>
            <span class="pill pill-warn" id="blockRulesBadge" style="display:none;">0 条主动拦截规则</span>
          </h1>
          <div class="brand-sub">xboard-core 域名嗅探聚合 · 违规标红与节点主动拦截闭环</div>
        </div>
      </div>

      <div class="topbar-actions">
        <a class="btn btn-outline btn-sm" href="{{ $adminUrl ?? '/' }}">
          <svg width="14" height="14" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><path d="m12 19-7-7 7-7"/><path d="M19 12H5"/></svg>
          返回 Xboard 后台
        </a>

        <div class="seg" id="hoursSeg" role="group" aria-label="统计时间窗口">
          <button type="button" data-hours="6">6h</button>
          <button type="button" data-hours="24" class="active">24h</button>
          <button type="button" data-hours="168">7d</button>
        </div>

        <button class="btn btn-outline btn-sm" id="btnAutoRefresh" title="每 30 秒自动刷新统计与明细">
          <span class="dot dot-off" id="autoDot"></span>
          <span id="autoLabel">自动刷新</span>
        </button>

        <button class="btn btn-outline btn-sm" id="btnRefresh" title="立即强制刷新（跳过 30s 缓存）">
          <svg width="14" height="14" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><path d="M3 12a9 9 0 0 1 9-9 9.75 9.75 0 0 1 6.74 2.74L21 8"/><path d="M21 3v5h-5"/><path d="M21 12a9 9 0 0 1-9 9 9.75 9.75 0 0 1-6.74-2.74L3 16"/><path d="M8 16H3v5"/></svg>
          刷新
        </button>

        <button class="btn btn-outline btn-sm" id="btnExport">
          <svg width="14" height="14" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><path d="M21 15v4a2 2 0 0 1-2 2H5a2 2 0 0 1-2-2v-4"/><polyline points="7 10 12 15 17 10"/><line x1="12" x2="12" y1="15" y2="3"/></svg>
          导出 CSV
        </button>

        <button class="btn btn-danger-outline btn-sm" id="btnOpenPurge">清理日志</button>

        <button class="btn btn-outline btn-icon btn-sm" id="btnTheme" title="切换亮色 / 暗黑主题（与 Xboard 后台同步）" aria-label="切换主题">
          <svg id="icoSun" width="15" height="15" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round" style="display:none;"><circle cx="12" cy="12" r="4"/><path d="M12 2v2"/><path d="M12 20v2"/><path d="m4.93 4.93 1.41 1.41"/><path d="m17.66 17.66 1.41 1.41"/><path d="M2 12h2"/><path d="M20 12h2"/><path d="m6.34 17.66-1.41 1.41"/><path d="m19.07 4.93-1.41 1.41"/></svg>
          <svg id="icoMoon" width="15" height="15" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><path d="M12 3a6 6 0 0 0 9 9 9 9 0 1 1-9-9Z"/></svg>
        </button>

        <button class="btn btn-ghost btn-sm" id="btnSwitchToken" title="切换管理员凭据">切换凭据</button>
      </div>
    </div>
  </header>

  <main class="container">
    <!-- KPI 概览 -->
    <section class="kpi-grid">
      <div class="card kpi-card">
        <div class="kpi-top">
          <span class="kpi-label">周期聚合记录</span>
          <span class="kpi-ico"><svg width="16" height="16" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2"><ellipse cx="12" cy="5" rx="9" ry="3"/><path d="M3 5V19A9 3 0 0 0 21 19V5"/><path d="M3 12A9 3 0 0 0 21 12"/></svg></span>
        </div>
        <div class="kpi-val num" id="kpiRows">-</div>
        <div class="kpi-sub" id="kpiRowsSub">最近 24 小时入库行数</div>
      </div>

      <div class="card kpi-card">
        <div class="kpi-top">
          <span class="kpi-label">累计访问命中</span>
          <span class="kpi-ico"><svg width="16" height="16" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2"><path d="M22 12h-2.48a2 2 0 0 0-1.93 1.46l-2.35 8.36a.25.25 0 0 1-.48 0L9.24 2.18a.25.25 0 0 0-.48 0l-2.35 8.36A2 2 0 0 1 4.49 12H2"/></svg></span>
        </div>
        <div class="kpi-val num" id="kpiHits">-</div>
        <div class="kpi-sub">经窗口聚合还原的连接总次数</div>
      </div>

      <div class="card kpi-card">
        <div class="kpi-top">
          <span class="kpi-label">活跃访问用户</span>
          <span class="kpi-ico"><svg width="16" height="16" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2"><path d="M16 21v-2a4 4 0 0 0-4-4H6a4 4 0 0 0-4 4v2"/><circle cx="9" cy="7" r="4"/><path d="M22 21v-2a4 4 0 0 0-3-3.87"/><path d="M16 3.13a4 4 0 0 1 0 7.75"/></svg></span>
        </div>
        <div class="kpi-val num" id="kpiUsers">-</div>
        <div class="kpi-sub">周期内去重用户数</div>
      </div>

      <div class="card kpi-card" id="kpiFlaggedCard">
        <div class="kpi-top">
          <span class="kpi-label">违规规则命中</span>
          <span class="kpi-ico"><svg width="16" height="16" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2"><path d="m21.73 18-8-14a2 2 0 0 0-3.48 0l-8 14A2 2 0 0 0 4 21h16a2 2 0 0 0 1.73-3Z"/><path d="M12 9v4"/><path d="M12 17h.01"/></svg></span>
        </div>
        <div class="kpi-val num" id="kpiFlagged">-</div>
        <div class="kpi-sub" id="kpiFlaggedSub">命中 violation_rules 的记录</div>
      </div>

      <div class="card kpi-card" id="kpiBlockedCard">
        <div class="kpi-top">
          <span class="kpi-label">节点主动拦截</span>
          <span class="kpi-ico"><svg width="16" height="16" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2"><circle cx="12" cy="12" r="10"/><path d="m4.9 4.9 14.2 14.2"/></svg></span>
        </div>
        <div class="kpi-val num" id="kpiBlocked">-</div>
        <div class="kpi-sub" id="kpiBlockedSub">Xray 路由 action=block 阻断</div>
      </div>
    </section>

    <!-- 趋势图表（纯原生 SVG，零外部 CDN 依赖） -->
    <section class="card section-gap">
      <div class="card-head">
        <div>
          <h2 class="card-title">访问与拦截趋势</h2>
          <p class="card-desc" id="chartSubtitle">按小时统计访问命中、违规命中与主动阻断变化</p>
        </div>
        <div class="chart-legend">
          <span class="legend-item"><span class="legend-swatch" style="background:hsl(var(--chart-total));"></span>总命中</span>
          <span class="legend-item"><span class="legend-swatch" style="background:hsl(var(--chart-flagged));"></span>违规命中</span>
          <span class="legend-item"><span class="legend-swatch" style="background:hsl(var(--chart-blocked));"></span>主动拦截</span>
        </div>
      </div>
      <div class="card-body">
        <div class="chart-wrap" id="chartContainer">
          <svg class="chart-svg" id="trendSvg" preserveAspectRatio="none"></svg>
          <div class="chart-tooltip" id="chartTooltip"></div>
        </div>
      </div>
    </section>

    <!-- 排行榜 -->
    <section class="grid-2">
      <div class="card">
        <div class="card-head">
          <div>
            <h2 class="card-title">违规命中排行（Top 用户）</h2>
            <p class="card-desc">点击用户名可直接下钻筛选该用户的明细日志</p>
          </div>
        </div>
        <div class="card-body">
          <div class="rank-list" id="topFlaggedList">
            <div class="empty-state">加载中...</div>
          </div>
        </div>
      </div>

      <div class="card">
        <div class="card-head">
          <div>
            <h2 class="card-title">热门访问域名（Top 15）</h2>
            <p class="card-desc">点击域名可直接定位访问过该域名的全部用户</p>
          </div>
        </div>
        <div class="card-body">
          <div class="rank-list" id="topHostsList">
            <div class="empty-state">加载中...</div>
          </div>
        </div>
      </div>
    </section>

    <!-- 明细查询表 -->
    <section class="card">
      <div class="card-head">
        <div>
          <h2 class="card-title">
            <span>访问明细日志</span>
            <span class="pill pill-muted num" id="totalBadge">0 条</span>
          </h2>
          <p class="card-desc">支持按邮箱、UID、节点、域名、动作及精确时间区间组合筛选</p>
        </div>
        <div style="display:flex; align-items:center; gap:8px;">
          <span class="pill pill-ok" id="lastUpdatedBadge" style="display:none;">已同步</span>
        </div>
      </div>

      <div class="filter-bar">
        <div class="filter-row">
          <input id="fEmail" type="text" placeholder="用户邮箱关键词" style="width:190px;" />
          <input id="fUid" type="number" placeholder="UID" style="width:88px;" />
          <input id="fNode" type="number" placeholder="节点 ID" style="width:94px;" />
          <input id="fHost" type="text" placeholder="目标域名（如 example.com）" style="width:220px;" />
          <select id="fAction" aria-label="出站动作">
            <option value="">全部动作</option>
            <option value="direct">direct（放行）</option>
            <option value="block">block（拦截）</option>
          </select>
          <label class="check-pill" id="fFlaggedLabel">
            <input id="fFlagged" type="checkbox" /> 仅看违规命中
          </label>
        </div>
        <div class="filter-row">
          <span class="muted" style="font-size:12px;">时间范围：</span>
          <input id="fFrom" type="datetime-local" aria-label="开始时间" />
          <span class="muted" style="font-size:12px;">至</span>
          <input id="fTo" type="datetime-local" aria-label="结束时间" />
          <button type="button" class="btn btn-outline btn-sm" id="btnQuick1h">近 1 小时</button>
          <button type="button" class="btn btn-outline btn-sm" id="btnQuickToday">今日</button>
          <div style="margin-left:auto; display:flex; gap:8px;">
            <button type="button" class="btn btn-primary btn-sm" id="btnSearch">查询</button>
            <button type="button" class="btn btn-outline btn-sm" id="btnReset">重置</button>
          </div>
        </div>
      </div>

      <div class="table-wrap">
        <table>
          <thead>
            <tr>
              <th>最后访问时间</th>
              <th>用户</th>
              <th>节点</th>
              <th>源 IP (/64)</th>
              <th>目标域名 : 端口</th>
              <th>协议 / 动作</th>
              <th>次数</th>
              <th>审计状态</th>
            </tr>
          </thead>
          <tbody id="logsBody">
            <tr><td colspan="8" class="empty-state">加载中...</td></tr>
          </tbody>
        </table>
      </div>

      <div class="pager">
        <div class="muted num" id="pagerInfo">共 0 条</div>
        <div class="pager-right">
          <select id="pageSizeSel" aria-label="每页条数" style="height:30px; font-size:12px;">
            <option value="25">25 条/页</option>
            <option value="50" selected>50 条/页</option>
            <option value="100">100 条/页</option>
          </select>
          <button type="button" class="btn btn-outline btn-sm" id="btnPrev">上一页</button>
          <button type="button" class="btn btn-outline btn-sm" id="btnNext">下一页</button>
        </div>
      </div>
    </section>
  </main>
</div>

<!-- 清理日志弹窗 -->
<div class="modal-backdrop" id="purgeModal" role="dialog" aria-modal="true" aria-labelledby="purgeModalTitle">
  <div class="card modal">
    <h3 id="purgeModalTitle">清理历史审计日志</h3>
    <p class="muted" style="margin:0 0 14px; font-size:13px;">将按索引分批删除早于指定保留天数的历史记录（至少保留 1 天），不会锁表影响节点上报。</p>
    <div style="display:flex; gap:6px; margin-bottom:12px;">
      <button type="button" class="btn btn-outline btn-sm" data-purge-preset="7">保留 7 天</button>
      <button type="button" class="btn btn-outline btn-sm" data-purge-preset="14">保留 14 天</button>
      <button type="button" class="btn btn-outline btn-sm" data-purge-preset="30">保留 30 天</button>
    </div>
    <label style="display:block; font-size:12px; font-weight:500; margin-bottom:6px;" for="purgeDaysInput">保留天数（≥ 1）</label>
    <input id="purgeDaysInput" type="number" min="1" value="14" style="width:100%;" />
    <div class="modal-actions">
      <button type="button" class="btn btn-outline btn-sm" id="btnCancelPurge">取消</button>
      <button type="button" class="btn btn-danger btn-sm" id="btnConfirmPurge">确认清理</button>
    </div>
  </div>
</div>

<!-- Toast 通知栈 -->
<div class="toast-stack" id="toastStack"></div>

<script>
const API_BASE = '/api/v2/plugin/access-audit/admin';
let curPage = 1;
let curHours = 24;
let pageSize = 50;
let autoTimer = null;
let lastTimeline = [];

/* ---------------- 主题同步（与 Xboard 后台 vite-ui-theme 完全一致） ---------------- */
function getEffectiveDark() {
  const saved = localStorage.getItem('vite-ui-theme') || 'system';
  if (saved === 'dark') return true;
  if (saved === 'light') return false;
  return !!(window.matchMedia && window.matchMedia('(prefers-color-scheme: dark)').matches);
}

function applyThemeUI() {
  const isDark = getEffectiveDark();
  document.documentElement.classList.toggle('dark', isDark);
  document.documentElement.classList.toggle('light', !isDark);
  const meta = document.getElementById('metaThemeColor');
  if (meta) meta.setAttribute('content', isDark ? '#020817' : '#ffffff');
  document.getElementById('icoSun').style.display = isDark ? 'block' : 'none';
  document.getElementById('icoMoon').style.display = isDark ? 'none' : 'block';
  if (lastTimeline.length) renderTrendChart(lastTimeline);
}

function toggleTheme() {
  const next = getEffectiveDark() ? 'light' : 'dark';
  try { localStorage.setItem('vite-ui-theme', next); } catch {}
  applyThemeUI();
}

window.addEventListener('storage', (e) => {
  if (e.key === 'vite-ui-theme') applyThemeUI();
  if (e.key && TOKEN_KEYS.includes(e.key)) {
    // 后台在同容器重新登录后，主动失效内存中的旧凭据缓存，确保下次请求优先选用最新 XBOARD_ACCESS_TOKEN
    if (!activeCredential || e.key === 'XBOARD_ACCESS_TOKEN') {
      activeCredential = null;
      credentialVerified = false;
    }
  }
});

/* ---------------- Toast 提示 ---------------- */
function toast(msg, kind = 'ok') {
  const stack = document.getElementById('toastStack');
  const el = document.createElement('div');
  el.className = 'toast ' + (kind === 'err' ? 'toast-err' : 'toast-ok');
  el.textContent = msg;
  stack.appendChild(el);
  setTimeout(() => { el.style.opacity = '0'; el.style.transition = 'opacity 0.2s'; setTimeout(() => el.remove(), 220); }, 3200);
}

/* ---------------- 鉴权凭据自动识别与回退 ---------------- */
const MANUAL_TOKEN_KEY = 'access_audit_admin_token';
// 严格按优先级排序：实时 Xboard 后台凭据永远优先于历史手动凭据，防止残留旧键盖过当前会话
const TOKEN_KEYS = [
  'XBOARD_ACCESS_TOKEN',
  'Xboard_access_token',
  'xboard_access_token',
  'auth_data',
  'authorization',
  'access_token',
  MANUAL_TOKEN_KEY,
];

let activeCredential = null;
let credentialVerified = false;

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
        if (typeof parsed.expire === 'number' && parsed.expire > 0) {
          const expMs = parsed.expire < 1e12 ? parsed.expire * 1000 : parsed.expire;
          if (expMs <= Date.now()) return '';
        }
        const cand = parsed.value ?? parsed.auth_data ?? parsed.authData ?? parsed.access_token ?? parsed.token ?? (parsed.state && (parsed.state.auth_data ?? parsed.state.token));
        v = typeof cand === 'string' ? cand.trim() : '';
      }
    } catch {}
  }
  v = v.replace(/^Bearer\s+/i, '').trim();
  return v.length > 10 ? v : '';
}

function getStorageEntries() {
  const stores = [];
  try { if (typeof localStorage !== 'undefined' && localStorage) stores.push(['localStorage', localStorage]); } catch {}
  try { if (typeof sessionStorage !== 'undefined' && sessionStorage) stores.push(['sessionStorage', sessionStorage]); } catch {}
  return stores;
}

function collectTokenCandidates() {
  const out = [];
  const seen = new Set();
  const stores = getStorageEntries();
  for (const k of TOKEN_KEYS) {
    for (const [storageName, store] of stores) {
      let raw = null;
      try { raw = store.getItem(k); } catch {}
      const tok = extractTokenString(raw);
      if (!tok || seen.has(tok)) continue;
      seen.add(tok);
      out.push({
        token: tok,
        key: k,
        storageName,
        label: `${storageName} · ${k}`,
        isManual: k === MANUAL_TOKEN_KEY,
      });
    }
  }
  return out;
}

function buildCandidateOrder() {
  const out = [];
  const seen = new Set();
  if (activeCredential && activeCredential.token) {
    seen.add(activeCredential.token);
    out.push(activeCredential);
  }
  for (const cand of collectTokenCandidates()) {
    if (seen.has(cand.token)) continue;
    seen.add(cand.token);
    out.push(cand);
  }
  return out;
}

function setActiveCredential(cred, verified = false) {
  activeCredential = cred || null;
  credentialVerified = !!(activeCredential && verified);
  const badge = document.getElementById('credSourceBadge');
  if (!badge) return;
  if (!activeCredential || !credentialVerified) {
    badge.style.display = 'none';
    badge.textContent = '';
    return;
  }
  badge.className = 'pill ' + (activeCredential.isManual ? 'pill-warn' : 'pill-ok');
  badge.textContent = activeCredential.isManual
    ? `凭据: 手动 (${activeCredential.key})`
    : `凭据: ${activeCredential.key}`;
  badge.title = `当前命中的管理员凭据来源：${activeCredential.label}`;
  badge.style.display = 'inline-flex';
}

function clearManualTokenIfMatches(failedToken) {
  let cleared = false;
  for (const [, store] of getStorageEntries()) {
    try {
      const raw = store.getItem(MANUAL_TOKEN_KEY);
      if (raw !== null) {
        const extracted = extractTokenString(raw);
        if (!failedToken || !extracted || extracted === failedToken) {
          store.removeItem(MANUAL_TOKEN_KEY);
          cleared = true;
        }
      }
    } catch {}
  }
  return cleared;
}

async function fetchWithAuth(url, options = {}) {
  const candidates = buildCandidateOrder();
  if (!candidates.length) {
    stopAutoRefresh();
    setActiveCredential(null);
    showAuth('未检测到可用管理员凭据，请先登录 Xboard 后台或手动粘贴管理员 Token。');
    throw new Error('unauthorized');
  }

  let lastStatus = 0;
  let clearedManual = false;
  const triedLabels = [];

  for (const cand of candidates) {
    triedLabels.push(cand.label);
    const headers = { ...(options.headers || {}), Authorization: 'Bearer ' + cand.token };
    const res = await fetch(url, { ...options, headers });
    if (res.status !== 401 && res.status !== 403) {
      setActiveCredential(cand, true);
      if (clearedManual) {
        toast(`已自动清理失效的旧手动凭据，当前使用 ${cand.label}`);
      }
      return res;
    }
    lastStatus = res.status;
    if (activeCredential && activeCredential.token === cand.token) {
      setActiveCredential(null);
    }
    if (clearManualTokenIfMatches(cand.token)) {
      clearedManual = true;
    }
  }

  stopAutoRefresh();
  setActiveCredential(null);
  const modal = document.getElementById('purgeModal');
  if (modal) modal.classList.remove('open');
  const clearedHint = clearedManual ? '（已自动清理失效的旧手动凭据 access_audit_admin_token）' : '';
  showAuth(`管理员鉴权失败（HTTP ${lastStatus}，已依次尝试：${triedLabels.join(' → ')}）${clearedHint}。请确认已登录 Xboard 后台，或重新粘贴有效管理员 Token。`);
  throw new Error('unauthorized');
}

async function apiGet(path) {
  const res = await fetchWithAuth(API_BASE + path, { headers: { Accept: 'application/json' } });
  if (!res.ok) throw new Error('HTTP ' + res.status);
  return res.json();
}

function showAuth(msg) {
  document.getElementById('app').style.display = 'none';
  document.getElementById('authGate').style.display = 'flex';
  document.getElementById('authErr').textContent = msg || '';
}

function saveToken() {
  const raw = document.getElementById('tokenInput').value.trim().replace(/^Bearer\s+/i, '').trim();
  if (!raw) return;
  try { localStorage.setItem(MANUAL_TOKEN_KEY, raw); } catch {}
  setActiveCredential({
    token: raw,
    key: MANUAL_TOKEN_KEY,
    storageName: 'localStorage',
    label: `localStorage · ${MANUAL_TOKEN_KEY}`,
    isManual: true,
  });
  boot();
}

function clearToken() {
  stopAutoRefresh();
  clearManualTokenIfMatches('');
  setActiveCredential(null);
  const input = document.getElementById('tokenInput');
  if (input) input.value = '';
  showAuth('');
}

function retryAutoDetect() {
  setActiveCredential(null);
  if (!collectTokenCandidates().length) {
    showAuth('未在当前浏览器容器检测到可用凭据（XBOARD_ACCESS_TOKEN），请先在同容器登录 Xboard 管理后台或手动粘贴 Token。');
    return;
  }
  boot();
}

/* ---------------- 格式化与安全转义 ---------------- */
function esc(s) {
  return String(s ?? '').replace(/[&<>"']/g, c => ({'&':'&amp;','<':'&lt;','>':'&gt;','"':'&quot;',"'":'&#39;'}[c]));
}

function fmtNum(n) {
  return Number(n || 0).toLocaleString('zh-CN');
}

function fmtTime(ts) {
  if (!ts) return '-';
  const d = new Date(ts * 1000);
  const pad = n => String(n).padStart(2, '0');
  return `${d.getFullYear()}-${pad(d.getMonth()+1)}-${pad(d.getDate())} ${pad(d.getHours())}:${pad(d.getMinutes())}:${pad(d.getSeconds())}`;
}

function fmtShortTime(ts, multiDay) {
  const d = new Date(ts * 1000);
  const pad = n => String(n).padStart(2, '0');
  if (multiDay) return `${pad(d.getMonth()+1)}-${pad(d.getDate())} ${pad(d.getHours())}:00`;
  return `${pad(d.getHours())}:${pad(d.getMinutes())}`;
}

function toDatetimeLocalValue(date) {
  const pad = n => String(n).padStart(2, '0');
  return `${date.getFullYear()}-${pad(date.getMonth()+1)}-${pad(date.getDate())}T${pad(date.getHours())}:${pad(date.getMinutes())}`;
}

function parseDatetimeLocalUnix(id) {
  const val = document.getElementById(id).value;
  if (!val) return 0;
  const ms = Date.parse(val);
  return Number.isFinite(ms) ? Math.floor(ms / 1000) : 0;
}

/* ---------------- 原生 SVG 交互趋势图 ---------------- */
function renderTrendChart(points) {
  lastTimeline = points || [];
  const svg = document.getElementById('trendSvg');
  const container = document.getElementById('chartContainer');
  const tooltip = document.getElementById('chartTooltip');
  tooltip.style.display = 'none';

  if (!points || points.length === 0) {
    svg.innerHTML = '<text x="50%" y="50%" text-anchor="middle" fill="hsl(var(--muted-foreground))" font-size="13">当前统计周期暂无趋势数据</text>';
    return;
  }

  const width = Math.max(container.clientWidth || 720, 320);
  const height = 220;
  const pad = { top: 14, right: 16, bottom: 28, left: 46 };
  const plotW = width - pad.left - pad.right;
  const plotH = height - pad.top - pad.bottom;

  let maxVal = 1;
  for (const p of points) {
    if (p.total_hits > maxVal) maxVal = p.total_hits;
  }
  // 顶部留 12% 余量并取整刻度
  const yMax = Math.max(4, Math.ceil(maxVal * 1.12));
  const stepX = points.length > 1 ? plotW / (points.length - 1) : plotW;
  const xOf = (i) => pad.left + (points.length > 1 ? i * stepX : plotW / 2);
  const yOf = (v) => pad.top + plotH - (Math.max(0, v) / yMax) * plotH;

  const multiDay = curHours > 24;
  let out = `<defs>
    <linearGradient id="areaTotalGrad" x1="0" y1="0" x2="0" y2="1">
      <stop offset="0%" stop-color="hsl(var(--chart-total))" stop-opacity="0.26"/>
      <stop offset="100%" stop-color="hsl(var(--chart-total))" stop-opacity="0.01"/>
    </linearGradient>
  </defs>`;

  // 水平网格线（4 条）
  for (let i = 0; i <= 4; i++) {
    const val = Math.round((yMax / 4) * i);
    const y = yOf(val);
    out += `<line x1="${pad.left}" y1="${y.toFixed(1)}" x2="${width - pad.right}" y2="${y.toFixed(1)}" stroke="hsl(var(--border))" stroke-dasharray="${i === 0 ? '' : '3 3'}" stroke-width="1"/>`;
    out += `<text x="${pad.left - 8}" y="${(y + 4).toFixed(1)}" text-anchor="end" fill="hsl(var(--muted-foreground))" font-size="11" class="num">${val >= 1000 ? (val / 1000).toFixed(1) + 'k' : val}</text>`;
  }

  // 总命中面积 + 折线
  const linePts = points.map((p, i) => `${xOf(i).toFixed(1)},${yOf(p.total_hits).toFixed(1)}`);
  const areaPath = `M ${xOf(0).toFixed(1)},${(pad.top + plotH).toFixed(1)} L ${linePts.join(' L ')} L ${xOf(points.length - 1).toFixed(1)},${(pad.top + plotH).toFixed(1)} Z`;
  out += `<path d="${areaPath}" fill="url(#areaTotalGrad)"/>`;
  out += `<polyline fill="none" stroke="hsl(var(--chart-total))" stroke-width="2" stroke-linejoin="round" stroke-linecap="round" points="${linePts.join(' ')}"/>`;

  // 违规 / 拦截叠加柱
  const barW = Math.max(3, Math.min(10, stepX * 0.35));
  for (let i = 0; i < points.length; i++) {
    const p = points[i];
    const cx = xOf(i);
    if (p.flagged_hits > 0) {
      const y = yOf(p.flagged_hits);
      const h = Math.max(2, pad.top + plotH - y);
      out += `<rect x="${(cx - barW).toFixed(1)}" y="${y.toFixed(1)}" width="${barW.toFixed(1)}" height="${h.toFixed(1)}" rx="2" fill="hsl(var(--chart-flagged))" opacity="0.85"/>`;
    }
    if (p.blocked_hits > 0) {
      const y = yOf(p.blocked_hits);
      const h = Math.max(2, pad.top + plotH - y);
      out += `<rect x="${cx.toFixed(1)}" y="${y.toFixed(1)}" width="${barW.toFixed(1)}" height="${h.toFixed(1)}" rx="2" fill="hsl(var(--chart-blocked))" opacity="0.85"/>`;
    }
  }

  // X 轴稀疏刻度（最多 7 个）
  const tickCount = Math.min(7, points.length);
  const tickEvery = Math.max(1, Math.floor((points.length - 1) / Math.max(1, tickCount - 1)));
  for (let i = 0; i < points.length; i += tickEvery) {
    const x = xOf(i);
    out += `<text x="${x.toFixed(1)}" y="${height - 6}" text-anchor="middle" fill="hsl(var(--muted-foreground))" font-size="11" class="num">${esc(fmtShortTime(points[i].ts, multiDay))}</text>`;
  }

  // 交互准线 & 高亮点
  out += `<line id="chartHoverLine" x1="0" y1="${pad.top}" x2="0" y2="${pad.top + plotH}" stroke="hsl(var(--muted-foreground))" stroke-dasharray="3 3" stroke-width="1" style="display:none;"/>`;
  out += `<circle id="chartHoverDot" cx="0" cy="0" r="4" fill="hsl(var(--chart-total))" stroke="hsl(var(--background))" stroke-width="2" style="display:none;"/>`;
  out += `<rect id="chartHitbox" x="${pad.left}" y="${pad.top}" width="${plotW}" height="${plotH}" fill="transparent" style="cursor:crosshair;"/>`;

  svg.setAttribute('viewBox', `0 0 ${width} ${height}`);
  svg.innerHTML = out;

  const hitbox = svg.getElementById('chartHitbox');
  const hoverLine = svg.getElementById('chartHoverLine');
  const hoverDot = svg.getElementById('chartHoverDot');

  hitbox.addEventListener('mousemove', (e) => {
    const rect = svg.getBoundingClientRect();
    const relX = e.clientX - rect.left;
    const idx = Math.max(0, Math.min(points.length - 1, Math.round((relX - pad.left) / Math.max(1, stepX))));
    const p = points[idx];
    const cx = xOf(idx);
    const cy = yOf(p.total_hits);

    hoverLine.setAttribute('x1', cx.toFixed(1));
    hoverLine.setAttribute('x2', cx.toFixed(1));
    hoverLine.style.display = 'block';
    hoverDot.setAttribute('cx', cx.toFixed(1));
    hoverDot.setAttribute('cy', cy.toFixed(1));
    hoverDot.style.display = 'block';

    tooltip.innerHTML = `
      <div class="tt-time num">${esc(fmtTime(p.ts))}</div>
      <div class="tt-row"><span class="muted">总访问命中</span><strong class="num">${fmtNum(p.total_hits)}</strong></div>
      <div class="tt-row"><span style="color:hsl(var(--rose));">违规命中</span><strong class="num" style="color:hsl(var(--rose));">${fmtNum(p.flagged_hits)}</strong></div>
      <div class="tt-row"><span style="color:hsl(var(--amber));">节点拦截</span><strong class="num" style="color:hsl(var(--amber));">${fmtNum(p.blocked_hits)}</strong></div>
    `;
    tooltip.style.display = 'block';
    const ttW = tooltip.offsetWidth || 180;
    const left = (cx + 14 + ttW > width) ? Math.max(8, cx - ttW - 14) : cx + 14;
    tooltip.style.left = left + 'px';
    tooltip.style.top = Math.max(6, Math.min(height - 110, cy - 20)) + 'px';
  });

  hitbox.addEventListener('mouseleave', () => {
    hoverLine.style.display = 'none';
    hoverDot.style.display = 'none';
    tooltip.style.display = 'none';
  });
}

/* ---------------- 数据加载 ---------------- */
function buildFilterQuery(page) {
  const p = new URLSearchParams();
  if (page) { p.set('page', page); p.set('page_size', pageSize); }
  const email = document.getElementById('fEmail').value.trim();
  const uid = document.getElementById('fUid').value.trim();
  const node = document.getElementById('fNode').value.trim();
  const host = document.getElementById('fHost').value.trim();
  const action = document.getElementById('fAction').value;
  const flagged = document.getElementById('fFlagged').checked;
  const fromTs = parseDatetimeLocalUnix('fFrom');
  const toTs = parseDatetimeLocalUnix('fTo');
  if (email) p.set('email', email);
  if (uid) p.set('user_id', uid);
  if (node) p.set('node_id', node);
  if (host) p.set('host', host);
  if (action) p.set('action', action);
  if (flagged) p.set('flagged', '1');
  if (fromTs > 0) p.set('from', String(fromTs));
  if (toTs > 0) p.set('to', String(toTs));
  return p.toString();
}

async function loadStats(forceFresh = false) {
  const qs = `?hours=${curHours}${forceFresh ? '&nocache=1' : ''}`;
  const res = await apiGet('/stats' + qs);
  const d = res.data || {};
  const s = d.summary || {};

  const rows = Number(s.total_rows || 0);
  const hits = Number(s.total_hits || 0);
  const users = Number(s.active_users || 0);
  const flagged = Number(s.flagged_rows || 0);
  const blocked = Number(s.blocked_rows || 0);
  const blockRuleCount = Number(d.active_block_rules || 0);

  document.getElementById('kpiRows').textContent = fmtNum(rows);
  document.getElementById('kpiRowsSub').textContent = `最近 ${curHours === 168 ? '7 天' : curHours + ' 小时'}入库行数`;
  document.getElementById('kpiHits').textContent = fmtNum(hits);
  document.getElementById('kpiUsers').textContent = fmtNum(users);
  document.getElementById('kpiFlagged').textContent = fmtNum(flagged);
  document.getElementById('kpiBlocked').textContent = fmtNum(blocked);

  document.getElementById('kpiFlaggedCard').classList.toggle('is-danger', flagged > 0);
  document.getElementById('kpiBlockedCard').classList.toggle('is-warn', blocked > 0);
  document.getElementById('kpiFlaggedSub').textContent = rows > 0 ? `占聚合记录 ${((flagged / rows) * 100).toFixed(1)}%` : '命中 violation_rules 的记录';
  document.getElementById('kpiBlockedSub').textContent = rows > 0 ? `占聚合记录 ${((blocked / rows) * 100).toFixed(1)}%` : 'Xray 路由 action=block 阻断';

  const brBadge = document.getElementById('blockRulesBadge');
  if (blockRuleCount > 0) {
    brBadge.textContent = `${fmtNum(blockRuleCount)} 条主动拦截规则生效中`;
    brBadge.style.display = 'inline-flex';
  } else {
    brBadge.style.display = 'none';
  }

  const bucketSec = Number(d.bucket_seconds || 3600);
  const granLabel = bucketSec <= 900 ? '每 15 分钟' : (bucketSec <= 3600 ? '每小时' : '每 6 小时');
  document.getElementById('chartSubtitle').textContent = `${granLabel}分桶聚合 · 共 ${(d.timeline || []).length} 个时间片`;
  renderTrendChart(d.timeline || []);

  // Top 违规用户
  const fu = d.top_flagged_users || [];
  const maxFlaggedRec = fu.reduce((m, u) => Math.max(m, Number(u.flagged_records || 0)), 1);
  document.getElementById('topFlaggedList').innerHTML = fu.length
    ? fu.map(u => {
        const uid = Number(u.user_id) || 0;
        const recs = Number(u.flagged_records) || 0;
        const pct = Math.max(4, Math.round((recs / maxFlaggedRec) * 100));
        return `<div class="rank-item is-flagged">
          <div class="rank-main">
            <span class="clickable truncate" data-filter-uid="${uid}">${esc(u.user_email || ('UID #' + uid))}</span>
            <span class="muted mono" style="font-size:11px;">#${uid}</span>
          </div>
          <div class="rank-meta num">
            <span class="pill pill-danger">${fmtNum(recs)} 条违规</span>
            <span>${fmtNum(u.flagged_hits)} 次</span>
          </div>
          <div class="rank-bar-track"><div class="rank-bar-fill" style="width:${pct}%;"></div></div>
        </div>`;
      }).join('')
    : '<div class="empty-state">周期内暂无违规命中用户</div>';

  // Top 访问域名
  const th = d.top_hosts || [];
  const maxHostHits = th.reduce((m, h) => Math.max(m, Number(h.total_hits || 0)), 1);
  document.getElementById('topHostsList').innerHTML = th.length
    ? th.map(h => {
        const total = Number(h.total_hits) || 0;
        const pct = Math.max(4, Math.round((total / maxHostHits) * 100));
        const isFlagged = !!Number(h.is_flagged);
        const hasBlocked = !!Number(h.has_blocked);
        const barCls = isFlagged ? '' : (hasBlocked ? ' is-blocked' : '');
        return `<div class="rank-item ${isFlagged ? 'is-flagged' : ''}">
          <div class="rank-main">
            <span class="clickable mono truncate" style="font-size:12.5px;" data-filter-host="${esc(h.target_host)}">${esc(h.target_host)}</span>
            ${isFlagged ? '<span class="pill pill-danger">违规</span>' : ''}
            ${hasBlocked ? '<span class="pill pill-warn">已拦截</span>' : ''}
          </div>
          <div class="rank-meta num">
            <span>${fmtNum(h.user_count)} 人</span>
            <strong>${fmtNum(total)} 次</strong>
          </div>
          <div class="rank-bar-track"><div class="rank-bar-fill${barCls}" style="width:${pct}%;"></div></div>
        </div>`;
      }).join('')
    : '<div class="empty-state">周期内暂无访问域名记录</div>';
}

async function searchLogs(page) {
  curPage = Math.max(1, page || 1);
  const res = await apiGet('/logs?' + buildFilterQuery(curPage));
  const list = res.data || [];
  const total = Number(res.total || 0);
  const maxPage = Math.max(1, Math.ceil(total / pageSize));

  document.getElementById('totalBadge').textContent = `${fmtNum(total)} 条`;
  document.getElementById('logsBody').innerHTML = list.length
    ? list.map(r => {
        const uid = Number(r.user_id) || 0;
        const isBlock = r.action === 'block';
        const isFlag = !!r.is_flagged;
        return `<tr class="${isFlag ? 'row-flagged' : ''}">
          <td class="mono num" style="white-space:nowrap; font-size:12px;">${fmtTime(r.last_seen_at || r.created_at)}</td>
          <td>
            <span class="clickable" data-filter-uid="${uid}">${esc(r.user_email || ('UID #' + uid))}</span>
            <span class="muted mono" style="font-size:11px; margin-left:4px;">#${uid}</span>
          </td>
          <td style="white-space:nowrap;">${esc(r.node_name || ('Node #' + r.node_id))}</td>
          <td class="mono" style="font-size:12px;">${esc(r.src_ip || '-')}</td>
          <td class="mono" style="font-size:12px;">
            <span class="clickable" data-filter-host="${esc(r.target_host)}">${esc(r.target_host)}</span><span class="muted">:${Number(r.target_port) || 0}</span>
          </td>
          <td>
            <span class="pill ${isBlock ? 'pill-warn' : 'pill-ok'}">${esc(String(r.network || 'tcp').toUpperCase())} · ${esc(r.action || 'direct')}</span>
          </td>
          <td class="num" style="font-weight:600;">${fmtNum(r.hit_count)}</td>
          <td>
            ${isFlag
              ? `<span class="pill pill-danger">违规: ${esc(r.matched_rule)}</span>`
              : (isBlock ? '<span class="pill pill-warn">路由阻断</span>' : '<span class="muted" style="font-size:12px;">正常</span>')}
          </td>
        </tr>`;
      }).join('')
    : '<tr><td colspan="8" class="empty-state">没有匹配的访问记录</td></tr>';

  document.getElementById('pagerInfo').textContent = `第 ${curPage} / ${maxPage} 页 · 共 ${fmtNum(total)} 条`;
  document.getElementById('btnPrev').disabled = curPage <= 1;
  document.getElementById('btnNext').disabled = curPage >= maxPage;

  const badge = document.getElementById('lastUpdatedBadge');
  const now = new Date();
  const pad = n => String(n).padStart(2, '0');
  badge.textContent = `更新于 ${pad(now.getHours())}:${pad(now.getMinutes())}:${pad(now.getSeconds())}`;
  badge.style.display = 'inline-flex';
}

/* ---------------- 交互与事件绑定 ---------------- */
function setAutoRefresh(on) {
  stopAutoRefresh();
  const dot = document.getElementById('autoDot');
  const lbl = document.getElementById('autoLabel');
  if (on) {
    dot.className = 'dot dot-live';
    lbl.textContent = '30s 自动刷新';
    autoTimer = setInterval(() => { refreshAll(false).catch(() => {}); }, 30000);
  } else {
    dot.className = 'dot dot-off';
    lbl.textContent = '自动刷新';
  }
}

function stopAutoRefresh() {
  if (autoTimer) { clearInterval(autoTimer); autoTimer = null; }
}

async function refreshAll(forceFresh = false) {
  await Promise.all([loadStats(forceFresh), searchLogs(curPage)]);
}

function resetFilters() {
  for (const id of ['fEmail', 'fUid', 'fNode', 'fHost', 'fFrom', 'fTo']) document.getElementById(id).value = '';
  document.getElementById('fAction').value = '';
  document.getElementById('fFlagged').checked = false;
  document.getElementById('fFlaggedLabel').classList.remove('checked');
  searchLogs(1);
}

async function exportCSV() {
  try {
    const res = await fetchWithAuth(API_BASE + '/export?' + buildFilterQuery(0));
    if (!res.ok) { toast('导出失败: HTTP ' + res.status, 'err'); return; }
    const blob = await res.blob();
    const url = URL.createObjectURL(blob);
    const a = document.createElement('a');
    a.href = url;
    a.download = 'access-audit.csv';
    a.click();
    setTimeout(() => URL.revokeObjectURL(url), 1000);
    toast('已开始下载 CSV 文件');
  } catch (e) {
    if (e.message !== 'unauthorized') toast('导出异常: ' + e.message, 'err');
  }
}

async function executePurge() {
  const n = parseInt(document.getElementById('purgeDaysInput').value, 10);
  if (!Number.isFinite(n) || n < 1) { toast('保留天数必须为 ≥ 1 的整数', 'err'); return; }
  const btn = document.getElementById('btnConfirmPurge');
  btn.disabled = true;
  try {
    const res = await fetchWithAuth(API_BASE + '/purge', {
      method: 'POST',
      headers: { 'Content-Type': 'application/json', 'Accept': 'application/json' },
      body: JSON.stringify({ older_than_days: n })
    });
    if (!res.ok) { toast('清理失败: HTTP ' + res.status, 'err'); return; }
    const data = await res.json();
    document.getElementById('purgeModal').classList.remove('open');
    toast(`已清理 ${fmtNum(data?.data?.deleted ?? 0)} 条过期审计记录`);
    await refreshAll(true);
  } catch (e) {
    if (e.message !== 'unauthorized') toast('清理请求失败: ' + e.message, 'err');
  } finally {
    btn.disabled = false;
  }
}

// 统一事件委托：杜绝内联 onclick 拼接动态值引发存储型 XSS
document.addEventListener('click', (e) => {
  const filterEl = e.target.closest('[data-filter-uid], [data-filter-host]');
  if (filterEl) {
    if (filterEl.hasAttribute('data-filter-uid')) {
      document.getElementById('fUid').value = filterEl.getAttribute('data-filter-uid');
      searchLogs(1);
    } else if (filterEl.hasAttribute('data-filter-host')) {
      document.getElementById('fHost').value = filterEl.getAttribute('data-filter-host');
      searchLogs(1);
    }
    return;
  }
  const presetEl = e.target.closest('[data-purge-preset]');
  if (presetEl) {
    document.getElementById('purgeDaysInput').value = presetEl.getAttribute('data-purge-preset');
    return;
  }
  const hourBtn = e.target.closest('#hoursSeg button[data-hours]');
  if (hourBtn) {
    curHours = Number(hourBtn.getAttribute('data-hours')) || 24;
    document.querySelectorAll('#hoursSeg button').forEach(b => b.classList.toggle('active', b === hourBtn));
    loadStats(false).catch(err => { if (err.message !== 'unauthorized') toast('加载统计失败: ' + err.message, 'err'); });
  }
});

document.getElementById('btnSaveToken').addEventListener('click', saveToken);
document.getElementById('btnRetryAuto').addEventListener('click', retryAutoDetect);
document.getElementById('tokenInput').addEventListener('keydown', (e) => { if (e.key === 'Enter') saveToken(); });
document.getElementById('btnSwitchToken').addEventListener('click', clearToken);
document.getElementById('btnTheme').addEventListener('click', toggleTheme);
document.getElementById('btnRefresh').addEventListener('click', () => {
  refreshAll(true).then(() => toast('已刷新最新数据')).catch(e => { if (e.message !== 'unauthorized') toast('刷新失败: ' + e.message, 'err'); });
});
document.getElementById('btnAutoRefresh').addEventListener('click', () => setAutoRefresh(!autoTimer));
document.getElementById('btnExport').addEventListener('click', exportCSV);
document.getElementById('btnOpenPurge').addEventListener('click', () => document.getElementById('purgeModal').classList.add('open'));
document.getElementById('btnCancelPurge').addEventListener('click', () => document.getElementById('purgeModal').classList.remove('open'));
document.getElementById('purgeModal').addEventListener('click', (e) => { if (e.target.id === 'purgeModal') e.currentTarget.classList.remove('open'); });
document.getElementById('btnConfirmPurge').addEventListener('click', executePurge);

document.getElementById('btnSearch').addEventListener('click', () => searchLogs(1));
document.getElementById('btnReset').addEventListener('click', resetFilters);
document.getElementById('btnPrev').addEventListener('click', () => searchLogs(curPage - 1));
document.getElementById('btnNext').addEventListener('click', () => searchLogs(curPage + 1));
document.getElementById('pageSizeSel').addEventListener('change', (e) => {
  pageSize = Number(e.target.value) || 50;
  searchLogs(1);
});
document.getElementById('fFlagged').addEventListener('change', (e) => {
  document.getElementById('fFlaggedLabel').classList.toggle('checked', e.target.checked);
  searchLogs(1);
});
document.getElementById('btnQuick1h').addEventListener('click', () => {
  const now = new Date();
  document.getElementById('fFrom').value = toDatetimeLocalValue(new Date(now.getTime() - 3600 * 1000));
  document.getElementById('fTo').value = toDatetimeLocalValue(now);
  searchLogs(1);
});
document.getElementById('btnQuickToday').addEventListener('click', () => {
  const now = new Date();
  const start = new Date(now.getFullYear(), now.getMonth(), now.getDate(), 0, 0, 0);
  document.getElementById('fFrom').value = toDatetimeLocalValue(start);
  document.getElementById('fTo').value = toDatetimeLocalValue(now);
  searchLogs(1);
});

for (const id of ['fEmail', 'fUid', 'fNode', 'fHost']) {
  document.getElementById(id).addEventListener('keydown', (e) => { if (e.key === 'Enter') searchLogs(1); });
}

let resizeTimer = null;
window.addEventListener('resize', () => {
  clearTimeout(resizeTimer);
  resizeTimer = setTimeout(() => { if (lastTimeline.length) renderTrendChart(lastTimeline); }, 120);
});

async function boot() {
  applyThemeUI();
  if (!buildCandidateOrder().length) {
    showAuth('');
    return;
  }
  document.getElementById('authGate').style.display = 'none';
  document.getElementById('app').style.display = 'block';
  try {
    // 未确认有效凭据前先串行探测一次 stats，避免并行触发重复的 401/403 候选回退
    if (!credentialVerified) {
      await loadStats(false);
      await searchLogs(curPage);
    } else {
      await refreshAll(false);
    }
  } catch (e) {
    if (e.message !== 'unauthorized') toast('加载失败：' + e.message, 'err');
  }
}

boot();
</script>
</body>
</html>
