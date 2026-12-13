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
    color-scheme: light;
    --header-height: 3.75rem;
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
    --donut-1: #2563eb;
    --donut-2: #0d9488;
    --donut-3: #d97706;
    --donut-4: #7c3aed;
    --donut-5: #e11d48;
    --donut-6: #0284c7;
    --donut-7: #16a34a;
    --donut-8: #ea580c;
    --donut-9: #4f46e5;
    --donut-10: #0891b2;
    --donut-11: #9333ea;
    --donut-12: #65a30d;
    --donut-other: #94a3b8;
    --shadow-sm: 0 1px 2px 0 rgb(15 23 42 / 0.05);
    --shadow: 0 1px 3px 0 rgb(15 23 42 / 0.08), 0 1px 2px -1px rgb(15 23 42 / 0.06);
    --shadow-lg: 0 10px 25px -5px rgb(15 23 42 / 0.12), 0 8px 10px -6px rgb(15 23 42 / 0.08);
  }

  .dark {
    color-scheme: dark;
    --background: 222.2 84% 4.9%;
    --surface: 222.2 47% 7.5%;
    --foreground: 210 40% 98%;
    --card: 222.2 84% 4.9%;
    --card-foreground: 210 40% 98%;
    --popover: 222.2 47% 7.5%;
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
    --donut-1: #60a5fa;
    --donut-2: #2dd4bf;
    --donut-3: #fbbf24;
    --donut-4: #a78bfa;
    --donut-5: #fb7185;
    --donut-6: #38bdf8;
    --donut-7: #4ade80;
    --donut-8: #fb923c;
    --donut-9: #818cf8;
    --donut-10: #22d3ee;
    --donut-11: #c084fc;
    --donut-12: #a3e635;
    --donut-other: #64748b;
    --shadow-sm: 0 1px 2px 0 rgb(0 0 0 / 0.35);
    --shadow: 0 1px 3px 0 rgb(0 0 0 / 0.45), 0 1px 2px -1px rgb(0 0 0 / 0.35);
    --shadow-lg: 0 12px 32px -4px rgb(0 0 0 / 0.65);
  }

  * { box-sizing: border-box; }
  html, body { height: 100%; }
  body {
    margin: 0;
    font-family: "Inter", -apple-system, BlinkMacSystemFont, "PingFang SC", "HarmonyOS Sans SC", "MiSans", "Source Han Sans SC", "Noto Sans SC", "Microsoft YaHei", sans-serif;
    background: hsl(var(--surface));
    color: hsl(var(--foreground));
    font-size: 14px;
    line-height: 1.5;
    -webkit-font-smoothing: antialiased;
    overflow-x: hidden;
  }

  .mono { font-family: "JetBrains Mono", "Cascadia Code", ui-monospace, SFMono-Regular, Menlo, Monaco, Consolas, monospace; }
  .num { font-variant-numeric: tabular-nums; }
  .muted { color: hsl(var(--muted-foreground)); }
  kbd {
    display: inline-flex; align-items: center; justify-content: center;
    min-width: 18px; height: 18px; padding: 0 5px;
    border-radius: 4px; font-size: 11px; font-family: inherit; font-weight: 500;
    background: hsl(var(--muted)); color: hsl(var(--muted-foreground));
    border: 1px solid hsl(var(--border));
  }

  /* 顶部导航栏 + 集成主视图 Tab 栏 */
  .topbar {
    position: sticky;
    top: 0;
    z-index: 40;
    background: hsl(var(--background) / 0.92);
    backdrop-filter: blur(12px);
    -webkit-backdrop-filter: blur(12px);
    border-bottom: 1px solid hsl(var(--border));
  }
  .topbar-inner {
    max-width: 1440px;
    min-height: var(--header-height);
    margin: 0 auto;
    padding: 8px 24px;
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: 12px;
    flex-wrap: wrap;
  }
  .brand { display: flex; align-items: center; gap: 11px; min-width: 0; flex-wrap: wrap; }
  .brand-icon {
    width: 34px; height: 34px;
    border-radius: var(--radius);
    background: hsl(var(--primary));
    color: hsl(var(--primary-foreground));
    display: inline-flex; align-items: center; justify-content: center;
    flex-shrink: 0;
    box-shadow: var(--shadow-sm);
  }
  .brand-title {
    font-size: 15px; font-weight: 600; letter-spacing: -0.01em; margin: 0;
    display: flex; align-items: center; gap: 7px; flex-wrap: wrap;
  }
  .topbar-actions { display: flex; align-items: center; gap: 7px; flex-wrap: wrap; }

  /* 全局节点筛选提示徽章 */
  .node-scope-pill {
    display: inline-flex; align-items: center; gap: 5px;
    padding: 2px 6px 2px 9px;
    border-radius: 9999px;
    font-size: 11.5px; font-weight: 500;
    background: hsl(var(--chart-total) / 0.12);
    color: hsl(var(--chart-total));
    border: 1px solid hsl(var(--chart-total) / 0.35);
    white-space: nowrap;
  }
  .node-scope-clear {
    display: inline-flex; align-items: center; justify-content: center;
    width: 16px; height: 16px; border-radius: 50%;
    border: none; background: transparent; color: inherit;
    cursor: pointer; font-size: 13px; line-height: 1; padding: 0;
    transition: background-color 0.12s;
  }
  .node-scope-clear:hover { background: hsl(var(--chart-total) / 0.2); }

  /* 顶层 Tab 导航栏 */
  .tabbar {
    border-top: 1px solid hsl(var(--border) / 0.65);
    background: hsl(var(--background) / 0.65);
  }
  .tabbar-inner {
    max-width: 1440px;
    margin: 0 auto;
    padding: 0 24px;
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: 12px;
  }
  .tab-list {
    display: flex;
    align-items: center;
    gap: 4px;
    overflow-x: auto;
    scrollbar-width: none;
  }
  .tab-list::-webkit-scrollbar { display: none; }
  .tab-btn {
    position: relative;
    display: inline-flex;
    align-items: center;
    gap: 7px;
    height: 42px;
    padding: 0 14px;
    border: none;
    background: transparent;
    color: hsl(var(--muted-foreground));
    font-size: 13.5px;
    font-weight: 500;
    font-family: inherit;
    cursor: pointer;
    white-space: nowrap;
    transition: color 0.15s, background-color 0.15s;
    border-radius: 6px 6px 0 0;
  }
  .tab-btn:hover { color: hsl(var(--foreground)); background: hsl(var(--accent) / 0.55); }
  .tab-btn:focus-visible { outline: 2px solid hsl(var(--ring)); outline-offset: -2px; }
  .tab-btn.is-active {
    color: hsl(var(--foreground));
    font-weight: 600;
  }
  .tab-btn.is-active::after {
    content: '';
    position: absolute;
    left: 8px;
    right: 8px;
    bottom: 0;
    height: 2px;
    border-radius: 2px 2px 0 0;
    background: hsl(var(--primary));
  }
  .tab-badge {
    display: inline-flex; align-items: center; justify-content: center;
    min-width: 18px; height: 18px; padding: 0 6px;
    border-radius: 9999px;
    font-size: 11px; font-weight: 600; line-height: 1;
    background: hsl(var(--muted));
    color: hsl(var(--muted-foreground));
  }
  .tab-btn.is-active .tab-badge {
    background: hsl(var(--primary) / 0.12);
    color: hsl(var(--foreground));
  }
  .tab-badge.is-danger {
    background: hsl(var(--rose-bg));
    color: hsl(var(--rose));
    border: 1px solid hsl(var(--rose) / 0.3);
  }
  .tabbar-meta {
    display: flex; align-items: center; gap: 8px;
    font-size: 12px; color: hsl(var(--muted-foreground));
    white-space: nowrap;
  }
  @media (max-width: 820px) { .tabbar-meta { display: none; } }

  /* Tab 面板 */
  .tab-panel { display: none; }
  .tab-panel.is-active { display: block; animation: tabFadeIn 0.14s ease-out; }
  @keyframes tabFadeIn { from { opacity: 0; transform: translateY(3px); } to { opacity: 1; transform: translateY(0); } }

  /* 上下文返回提示条（跨模块下钻） */
  .context-bar {
    display: none;
    align-items: center;
    justify-content: space-between;
    gap: 10px;
    flex-wrap: wrap;
    padding: 9px 14px;
    margin-bottom: 14px;
    border-radius: var(--radius);
    background: hsl(var(--card));
    border: 1px solid hsl(var(--chart-total) / 0.35);
    box-shadow: var(--shadow-sm);
    font-size: 13px;
  }
  .context-bar.is-visible { display: flex; }
  .context-bar-left { display: flex; align-items: center; gap: 10px; flex-wrap: wrap; min-width: 0; }
  .context-bar-right { display: flex; align-items: center; gap: 6px; }

  /* 下拉菜单 */
  .dropdown { position: relative; display: inline-flex; }
  .dropdown-menu {
    position: absolute;
    top: calc(100% + 6px);
    right: 0;
    min-width: 210px;
    padding: 5px;
    border-radius: var(--radius);
    background: hsl(var(--popover));
    color: hsl(var(--popover-foreground));
    border: 1px solid hsl(var(--border));
    box-shadow: var(--shadow-lg);
    z-index: 55;
    display: none;
    flex-direction: column;
    gap: 2px;
  }
  .dropdown.open .dropdown-menu { display: flex; animation: dropIn 0.12s ease-out; }
  @keyframes dropIn { from { opacity: 0; transform: translateY(-4px); } to { opacity: 1; transform: translateY(0); } }
  .menu-item {
    display: flex; align-items: center; justify-content: space-between; gap: 10px;
    width: 100%; padding: 8px 10px;
    border: none; border-radius: calc(var(--radius) - 2px);
    background: transparent; color: hsl(var(--popover-foreground));
    font-size: 13px; font-weight: 500; font-family: inherit;
    text-decoration: none; text-align: left; cursor: pointer;
    transition: background-color 0.12s, color 0.12s;
  }
  .menu-item:hover { background: hsl(var(--accent)); color: hsl(var(--accent-foreground)); }
  .menu-item-left { display: inline-flex; align-items: center; gap: 8px; min-width: 0; }
  .menu-item-danger { color: hsl(var(--rose)); }
  .menu-item-danger:hover { background: hsl(var(--rose-bg)); color: hsl(var(--rose)); }
  .menu-divider { height: 1px; background: hsl(var(--border)); margin: 4px 2px; }
  .menu-info {
    padding: 6px 10px;
    font-size: 11.5px;
    color: hsl(var(--muted-foreground));
    display: flex; flex-direction: column; gap: 2px;
  }

  /* 主容器 */
  .container { max-width: 1440px; margin: 0 auto; padding: 18px 24px 48px; }

  /* shadcn 卡片 */
  .card {
    background: hsl(var(--card));
    color: hsl(var(--card-foreground));
    border: 1px solid hsl(var(--border));
    border-radius: 0.75rem;
    box-shadow: var(--shadow-sm);
  }
  .card-head {
    padding: 15px 20px 12px;
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: 12px;
    flex-wrap: wrap;
  }
  .card-title { font-size: 15px; font-weight: 600; letter-spacing: -0.01em; margin: 0; display: flex; align-items: center; gap: 8px; flex-wrap: wrap; }
  .card-desc { font-size: 12px; color: hsl(var(--muted-foreground)); margin: 2px 0 0; }
  .card-body { padding: 0 20px 18px; }
  .section-gap { margin-bottom: 18px; }

  /* 按钮 */
  .btn, a.btn {
    display: inline-flex; align-items: center; justify-content: center; gap: 6px;
    height: 34px; padding: 0 12px;
    border-radius: calc(var(--radius) - 2px);
    font-size: 13px; font-weight: 500; font-family: inherit;
    white-space: nowrap; text-decoration: none; cursor: pointer;
    border: 1px solid transparent;
    transition: background-color 0.15s, color 0.15s, border-color 0.15s, opacity 0.15s, transform 0.1s;
  }
  .btn:active:not(:disabled) { transform: scale(0.98); }
  .btn:focus-visible, input:focus-visible, select:focus-visible {
    outline: 2px solid hsl(var(--ring));
    outline-offset: 1px;
  }
  .btn:disabled { opacity: 0.45; cursor: not-allowed; }
  .btn-sm { height: 30px; padding: 0 10px; font-size: 12px; }
  .btn-xs { height: 24px; padding: 0 8px; font-size: 11px; gap: 4px; }
  .btn-icon { width: 34px; padding: 0; }
  .btn-icon.btn-sm { width: 30px; }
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

  /* 分段切换器 */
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
    font-size: 12px; font-weight: 500; font-family: inherit; cursor: pointer;
    transition: all 0.15s;
    display: inline-flex; align-items: center; gap: 5px;
    white-space: nowrap;
  }
  .seg button.active {
    background: hsl(var(--background));
    color: hsl(var(--foreground));
    box-shadow: var(--shadow-sm);
  }

  /* 徽章 */
  .pill {
    display: inline-flex; align-items: center; gap: 5px;
    padding: 2px 8px;
    border-radius: 9999px;
    font-size: 11px; font-weight: 500;
    line-height: 1.45;
    border: 1px solid transparent;
    white-space: nowrap;
  }
  .pill-btn { cursor: pointer; transition: filter 0.12s, transform 0.1s; font-family: inherit; }
  .pill-btn:hover { filter: brightness(0.95); }
  .pill-muted { background: hsl(var(--secondary)); color: hsl(var(--secondary-foreground)); border-color: hsl(var(--border)); }
  .pill-ok { background: hsl(var(--emerald-bg)); color: hsl(var(--emerald)); border-color: hsl(var(--emerald) / 0.22); }
  .pill-warn { background: hsl(var(--amber-bg)); color: hsl(var(--amber)); border-color: hsl(var(--amber) / 0.28); }
  .pill-danger { background: hsl(var(--rose-bg)); color: hsl(var(--rose)); border-color: hsl(var(--rose) / 0.3); }
  .pill-info { background: hsl(var(--chart-total) / 0.12); color: hsl(var(--chart-total)); border-color: hsl(var(--chart-total) / 0.3); }

  .dot { width: 7px; height: 7px; border-radius: 50%; display: inline-block; flex-shrink: 0; }
  .dot-live { background: hsl(var(--emerald)); box-shadow: 0 0 0 3px hsl(var(--emerald) / 0.22); }
  .dot-off { background: hsl(var(--muted-foreground) / 0.5); }
  .dot-amber { background: hsl(var(--amber)); box-shadow: 0 0 0 3px hsl(var(--amber) / 0.22); }
  .dot-pulse { background: hsl(var(--rose)); box-shadow: 0 0 0 3px hsl(var(--rose) / 0.25); animation: pulseDot 1.8s infinite; }
  @keyframes pulseDot { 0%, 100% { box-shadow: 0 0 0 2px hsl(var(--rose) / 0.25); } 50% { box-shadow: 0 0 0 6px hsl(var(--rose) / 0.08); } }

  /* 异常告警横幅 */
  .anomaly-card {
    border-color: hsl(var(--rose) / 0.4);
    background: linear-gradient(135deg, hsl(var(--rose-bg) / 0.72), hsl(var(--card)) 55%);
    margin-bottom: 18px;
    overflow: hidden;
  }
  .anomaly-list { display: flex; flex-direction: column; gap: 8px; }
  .anomaly-item {
    display: flex; align-items: center; justify-content: space-between; gap: 12px; flex-wrap: wrap;
    padding: 9px 12px;
    border-radius: var(--radius);
    background: hsl(var(--background) / 0.85);
    border: 1px solid hsl(var(--border));
  }
  .anomaly-left { display: flex; align-items: center; gap: 8px; flex-wrap: wrap; min-width: 0; }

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

  .kpi-card {
    padding: 15px 17px 14px;
    position: relative;
    overflow: hidden;
    display: flex;
    flex-direction: column;
    transition: border-color 0.15s, box-shadow 0.15s, transform 0.15s, background-color 0.15s;
  }
  .kpi-card:hover { box-shadow: var(--shadow); }
  .kpi-card.is-focusable { cursor: pointer; }
  .kpi-card.is-focusable:hover { border-color: hsl(var(--muted-foreground) / 0.45); transform: translateY(-1px); }
  .kpi-card.is-focused.is-danger,
  .kpi-card.is-focused[data-kpi-focus="flagged"] {
    border-color: hsl(var(--rose));
    box-shadow: 0 0 0 2px hsl(var(--rose) / 0.22);
    background: hsl(var(--rose-bg) / 0.35);
  }
  .kpi-card.is-focused.is-warn,
  .kpi-card.is-focused[data-kpi-focus="blocked"] {
    border-color: hsl(var(--amber));
    box-shadow: 0 0 0 2px hsl(var(--amber) / 0.24);
    background: hsl(var(--amber-bg) / 0.35);
  }
  .kpi-top { display: flex; align-items: center; justify-content: space-between; margin-bottom: 8px; gap: 6px; }
  .kpi-label { font-size: 12px; font-weight: 500; color: hsl(var(--muted-foreground)); }
  .kpi-ico { color: hsl(var(--muted-foreground)); display: inline-flex; }
  .kpi-val { font-size: 26px; font-weight: 700; letter-spacing: -0.02em; line-height: 1.15; }
  .kpi-sub { font-size: 11.5px; color: hsl(var(--muted-foreground)); margin-top: 6px; }
  .kpi-meter { height: 3px; width: 100%; border-radius: 999px; background: hsl(var(--muted)); margin-top: 10px; overflow: hidden; }
  .kpi-meter-fill { height: 100%; width: 0; border-radius: 999px; transition: width 0.35s ease; }
  .kpi-footer {
    display: flex; align-items: center; justify-content: space-between; gap: 6px;
    margin-top: 8px; padding-top: 6px;
    border-top: 1px dashed hsl(var(--border) / 0.8);
    font-size: 11px;
  }
  .kpi-focus-hint { color: hsl(var(--muted-foreground)); }
  .kpi-card.is-focused .kpi-focus-hint { font-weight: 600; color: hsl(var(--foreground)); }
  .kpi-drill-link {
    border: none; background: transparent; padding: 2px 4px; margin: -2px -4px;
    border-radius: 4px;
    font-size: 11.5px; font-weight: 600; font-family: inherit;
    color: hsl(var(--chart-total));
    cursor: pointer; white-space: nowrap;
    transition: background-color 0.12s, color 0.12s;
  }
  .kpi-drill-link:hover { background: hsl(var(--chart-total) / 0.12); }
  .kpi-card.is-danger { border-top: 2px solid hsl(var(--rose)); }
  .kpi-card.is-danger .kpi-val, .kpi-card.is-danger .kpi-ico { color: hsl(var(--rose)); }
  .kpi-card.is-warn { border-top: 2px solid hsl(var(--amber)); }
  .kpi-card.is-warn .kpi-val, .kpi-card.is-warn .kpi-ico { color: hsl(var(--amber)); }

  /* 趋势图区域 */
  .chart-wrap { position: relative; width: 100%; height: 224px; user-select: none; }
  .chart-svg { width: 100%; height: 100%; display: block; overflow: visible; }
  .chart-legend { display: flex; align-items: center; gap: 8px; font-size: 12px; flex-wrap: wrap; }
  .legend-btn {
    display: inline-flex; align-items: center; gap: 6px;
    padding: 3px 9px; border-radius: 9999px;
    border: 1px solid hsl(var(--border));
    background: hsl(var(--background));
    color: hsl(var(--foreground));
    font-size: 12px; font-family: inherit; cursor: pointer;
    transition: opacity 0.15s, background-color 0.15s, border-color 0.15s;
  }
  .legend-btn:hover { background: hsl(var(--accent)); }
  .legend-btn.is-off { opacity: 0.4; text-decoration: line-through; }
  .legend-btn.is-focused { border-color: hsl(var(--primary)); box-shadow: 0 0 0 1px hsl(var(--primary) / 0.25); font-weight: 600; }
  .legend-swatch { width: 9px; height: 9px; border-radius: 3px; }
  .chart-tooltip {
    position: absolute;
    pointer-events: none;
    z-index: 20;
    min-width: 180px;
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
  .grid-2 { display: grid; grid-template-columns: repeat(2, minmax(0, 1fr)); gap: 18px; margin-bottom: 18px; align-items: start; }
  @media (max-width: 960px) { .grid-2 { grid-template-columns: 1fr; } }

  .rank-list { display: flex; flex-direction: column; gap: 8px; }
  .rank-item {
    display: grid;
    grid-template-columns: minmax(0, 1fr) auto;
    gap: 6px 10px;
    padding: 9px 12px;
    border-radius: var(--radius);
    border: 1px solid hsl(var(--border));
    background: hsl(var(--background));
    transition: background-color 0.12s, border-color 0.12s;
  }
  .rank-item:hover { background: hsl(var(--accent) / 0.55); }
  .rank-item.is-flagged { border-color: hsl(var(--rose) / 0.35); background: hsl(var(--rose-bg) / 0.45); }
  .rank-main { min-width: 0; display: flex; align-items: center; gap: 7px; }
  .rank-idx {
    min-width: 20px; height: 20px; padding: 0 5px;
    border-radius: 5px; font-size: 11px; font-weight: 600;
    background: hsl(var(--muted)); color: hsl(var(--muted-foreground));
    display: inline-flex; align-items: center; justify-content: center; flex-shrink: 0;
  }
  .rank-bar-track { grid-column: 1 / -1; height: 4px; border-radius: 999px; background: hsl(var(--muted)); overflow: hidden; }
  .rank-bar-fill { height: 100%; border-radius: 999px; background: hsl(var(--chart-total)); transition: width 0.25s ease; }
  .rank-item.is-flagged .rank-bar-fill { background: hsl(var(--rose)); }
  .rank-bar-fill.is-blocked { background: hsl(var(--amber)); }
  .rank-meta { display: flex; align-items: center; gap: 8px; font-size: 12px; color: hsl(var(--muted-foreground)); white-space: nowrap; }
  .truncate { overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }

  /* 筛选区 & 活跃条件芯片 */
  .filter-bar {
    display: flex; flex-direction: column; gap: 10px;
    padding: 13px 20px;
    border-top: 1px solid hsl(var(--border));
    border-bottom: 1px solid hsl(var(--border));
    background: hsl(var(--muted) / 0.28);
  }
  .filter-row { display: flex; flex-wrap: wrap; gap: 8px; align-items: center; }
  .custom-time-row {
    display: none;
    flex-wrap: wrap; gap: 8px; align-items: center;
    padding: 9px 12px;
    border-radius: var(--radius);
    background: hsl(var(--background));
    border: 1px dashed hsl(var(--border));
  }
  .custom-time-row.is-open { display: flex; }
  .chips-row { display: none; flex-wrap: wrap; gap: 6px; align-items: center; padding-top: 2px; }
  .chips-row.has-chips { display: flex; }
  .filter-chip {
    display: inline-flex; align-items: center; gap: 5px;
    padding: 2px 8px; border-radius: 9999px;
    font-size: 11.5px; font-weight: 500;
    background: hsl(var(--background));
    border: 1px solid hsl(var(--border));
    color: hsl(var(--foreground));
  }
  .filter-chip button {
    border: none; background: transparent; color: hsl(var(--muted-foreground));
    cursor: pointer; padding: 0 2px; font-size: 13px; line-height: 1;
  }
  .filter-chip button:hover { color: hsl(var(--rose)); }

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

  /* 数据表（吸顶表头 + 骨架屏 + 一键复制） */
  .table-wrap { overflow-x: auto; max-height: 680px; overflow-y: auto; }
  table { width: 100%; border-collapse: collapse; font-size: 13px; }
  thead th {
    position: sticky; top: 0; z-index: 5;
    padding: 10px 14px;
    text-align: left;
    font-size: 12px; font-weight: 500;
    color: hsl(var(--muted-foreground));
    background: hsl(var(--surface));
    border-bottom: 1px solid hsl(var(--border));
    white-space: nowrap;
  }
  tbody td {
    padding: 10px 14px;
    border-bottom: 1px solid hsl(var(--border));
    vertical-align: middle;
  }
  tbody tr { transition: background-color 0.12s; }
  tbody tr:hover { background: hsl(var(--muted) / 0.35); }
  tbody tr.row-flagged { background: hsl(var(--rose-bg) / 0.52); }
  tbody tr.row-flagged:hover { background: hsl(var(--rose-bg) / 0.82); }
  tbody tr:last-child td { border-bottom: none; }

  .time-rel {
    cursor: help;
    border-bottom: 1px dotted hsl(var(--muted-foreground) / 0.45);
    white-space: nowrap;
  }

  .clickable {
    color: hsl(var(--foreground));
    font-weight: 500;
    cursor: pointer;
    text-decoration: none;
    border-bottom: 1px dashed hsl(var(--muted-foreground) / 0.45);
    transition: color 0.12s, border-color 0.12s;
  }
  .clickable:hover { color: hsl(var(--chart-total)); border-color: hsl(var(--chart-total)); }

  .copy-btn {
    border: none; background: transparent; color: hsl(var(--muted-foreground));
    cursor: pointer; padding: 2px 4px; border-radius: 4px;
    display: inline-flex; align-items: center; opacity: 0.55;
    transition: opacity 0.12s, background-color 0.12s, color 0.12s;
    vertical-align: middle;
  }
  .copy-btn:hover { opacity: 1; background: hsl(var(--accent)); color: hsl(var(--foreground)); }

  /* 骨架屏加载动画 */
  .skel {
    height: 14px; border-radius: 4px;
    background: linear-gradient(90deg, hsl(var(--muted)) 25%, hsl(var(--accent)) 50%, hsl(var(--muted)) 75%);
    background-size: 200% 100%;
    animation: skelShimmer 1.2s ease-in-out infinite;
  }
  @keyframes skelShimmer { 0% { background-position: 200% 0; } 100% { background-position: -200% 0; } }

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

  /* 弹窗 */
  .modal-backdrop {
    position: fixed; inset: 0; z-index: 60;
    background: rgb(2 8 23 / 0.55);
    backdrop-filter: blur(3px);
    display: none; align-items: center; justify-content: center; padding: 20px;
  }
  .modal-backdrop.open { display: flex; }
  .modal-backdrop.is-confirm { z-index: 70; }
  .modal { width: 100%; max-width: 460px; padding: 22px; box-shadow: var(--shadow-lg); max-height: 88vh; display: flex; flex-direction: column; }
  .modal.modal-lg { max-width: 600px; }
  .modal.modal-xl { max-width: 760px; }
  .modal h3 { margin: 0 0 6px; font-size: 16px; font-weight: 600; }
  .modal-actions { display: flex; justify-content: flex-end; gap: 8px; margin-top: 18px; }
  .confirm-meta {
    margin-top: 12px;
    padding: 11px 13px;
    border-radius: var(--radius);
    background: hsl(var(--muted) / 0.55);
    border: 1px solid hsl(var(--border));
    display: flex; flex-direction: column; gap: 6px;
    font-size: 12.5px;
  }
  .confirm-meta-row {
    display: flex; align-items: baseline; justify-content: space-between; gap: 12px;
  }
  .radio-card {
    display: flex; align-items: flex-start; gap: 10px;
    padding: 10px 12px; border-radius: var(--radius);
    border: 1px solid hsl(var(--border));
    background: hsl(var(--background));
    cursor: pointer; margin-bottom: 8px;
    transition: border-color 0.15s, background-color 0.15s;
  }
  .radio-card:hover { background: hsl(var(--accent) / 0.5); }
  .radio-card input { margin-top: 3px; accent-color: hsl(var(--rose)); }
  .rules-scroll { overflow-y: auto; max-height: 320px; display: flex; flex-direction: column; gap: 6px; padding-right: 2px; }
  .rule-row {
    display: flex; align-items: center; justify-content: space-between; gap: 10px;
    padding: 8px 10px; border-radius: calc(var(--radius) - 2px);
    border: 1px solid hsl(var(--border)); background: hsl(var(--background));
    font-size: 12.5px;
  }

  /* Toast 提示 */
  .toast-stack {
    position: fixed; right: 20px; bottom: 20px; z-index: 80;
    display: flex; flex-direction: column; gap: 8px; pointer-events: none;
  }
  .toast {
    pointer-events: auto;
    min-width: 240px; max-width: 400px;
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

  /* 多节点集群 Bento 健康条 */
  .cluster-grid {
    display: grid;
    grid-template-columns: repeat(auto-fill, minmax(242px, 1fr));
    gap: 10px;
  }
  .node-bento {
    padding: 11px 13px;
    border-radius: var(--radius);
    border: 1px solid hsl(var(--border));
    background: hsl(var(--background));
    color: hsl(var(--foreground));
    font-family: inherit;
    display: flex; flex-direction: column; gap: 7px;
    cursor: pointer;
    transition: border-color 0.15s, background-color 0.15s, box-shadow 0.15s, transform 0.1s;
    text-align: left;
  }
  .node-bento:hover { border-color: hsl(var(--muted-foreground) / 0.45); box-shadow: var(--shadow-sm); transform: translateY(-1px); }
  .node-bento.is-active {
    border-color: hsl(var(--chart-total));
    background: hsl(var(--chart-total) / 0.08);
    box-shadow: 0 0 0 1px hsl(var(--chart-total) / 0.3);
  }
  .node-bento-top { display: flex; align-items: center; justify-content: space-between; gap: 6px; min-width: 0; }
  .node-bento-name { font-size: 13px; font-weight: 600; display: flex; align-items: center; gap: 6px; min-width: 0; }
  .node-bento-meta { display: flex; align-items: center; gap: 5px; flex-wrap: wrap; font-size: 11px; color: hsl(var(--muted-foreground)); }
  .node-bento-stats { display: grid; grid-template-columns: repeat(3, minmax(0, 1fr)); gap: 6px; padding-top: 4px; border-top: 1px solid hsl(var(--border)); font-size: 11.5px; }
  .node-bento-stat-lbl { font-size: 10.5px; color: hsl(var(--muted-foreground)); display: block; }

  /* 用户访问可视化画像 + 可搜索 Combobox */
  .ua-toolbar {
    display: flex; align-items: center; justify-content: space-between;
    gap: 12px; flex-wrap: wrap;
    padding: 13px 20px;
    border-top: 1px solid hsl(var(--border));
    border-bottom: 1px solid hsl(var(--border));
    background: hsl(var(--muted) / 0.28);
  }
  .combo-wrap {
    position: relative;
    flex: 1;
    min-width: 240px;
    max-width: 480px;
  }
  .combo-input-box {
    display: flex; align-items: center;
    height: 36px;
    background: hsl(var(--background));
    border: 1px solid hsl(var(--input));
    border-radius: calc(var(--radius) - 2px);
    padding: 0 8px 0 10px;
    gap: 7px;
    transition: border-color 0.15s, box-shadow 0.15s;
  }
  .combo-input-box:focus-within {
    border-color: hsl(var(--ring));
    box-shadow: 0 0 0 2px hsl(var(--ring) / 0.15);
  }
  .combo-input {
    flex: 1; min-width: 0; height: 100%;
    border: none !important; background: transparent !important;
    padding: 0 !important; outline: none !important;
    font-size: 13px; color: hsl(var(--foreground));
  }
  .combo-icon-btn {
    border: none; background: transparent;
    color: hsl(var(--muted-foreground));
    width: 22px; height: 22px; border-radius: 4px;
    display: inline-flex; align-items: center; justify-content: center;
    cursor: pointer; flex-shrink: 0;
    transition: background-color 0.12s, color 0.12s;
  }
  .combo-icon-btn:hover { background: hsl(var(--accent)); color: hsl(var(--foreground)); }
  .combo-dropdown {
    position: absolute;
    top: calc(100% + 5px);
    left: 0; right: 0;
    max-height: 300px;
    overflow-y: auto;
    padding: 5px;
    border-radius: var(--radius);
    background: hsl(var(--popover));
    color: hsl(var(--popover-foreground));
    border: 1px solid hsl(var(--border));
    box-shadow: var(--shadow-lg);
    z-index: 50;
    display: none;
    flex-direction: column;
    gap: 2px;
    scrollbar-width: thin;
  }
  .combo-wrap.is-open .combo-dropdown { display: flex; }
  .combo-item {
    display: flex; align-items: center; justify-content: space-between; gap: 10px;
    width: 100%; padding: 8px 10px;
    border: none; border-radius: calc(var(--radius) - 2px);
    background: transparent; color: hsl(var(--popover-foreground));
    font-size: 12.5px; font-family: inherit;
    text-align: left; cursor: pointer;
    transition: background-color 0.1s;
  }
  .combo-item:hover, .combo-item.is-active { background: hsl(var(--accent)); }
  .combo-item.is-selected { background: hsl(var(--chart-total) / 0.12); font-weight: 600; }
  .combo-item-main { display: flex; align-items: center; gap: 7px; min-width: 0; }
  .combo-item-meta { display: flex; align-items: center; gap: 6px; white-space: nowrap; font-size: 11.5px; color: hsl(var(--muted-foreground)); }
  .combo-empty { padding: 14px 10px; text-align: center; font-size: 12.5px; color: hsl(var(--muted-foreground)); }

  /* 画像空状态快捷推荐 */
  .profile-empty {
    padding: 24px 8px 12px;
    display: flex; flex-direction: column; align-items: center; gap: 18px;
  }
  .profile-empty-head {
    text-align: center; max-width: 520px;
  }
  .profile-empty-head h3 { margin: 8px 0 4px; font-size: 15px; font-weight: 600; color: hsl(var(--foreground)); }
  .profile-empty-head p { margin: 0; font-size: 12.5px; color: hsl(var(--muted-foreground)); }
  .quick-picks-grid {
    width: 100%;
    display: grid;
    grid-template-columns: repeat(2, minmax(0, 1fr));
    gap: 14px;
  }
  @media (max-width: 820px) { .quick-picks-grid { grid-template-columns: 1fr; } }
  .quick-picks-box {
    padding: 14px 16px;
    border-radius: var(--radius);
    border: 1px solid hsl(var(--border));
    background: hsl(var(--surface) / 0.65);
  }
  .quick-picks-title {
    font-size: 12.5px; font-weight: 600; margin-bottom: 10px;
    display: flex; align-items: center; justify-content: space-between; gap: 8px;
  }
  .quick-chips { display: flex; flex-wrap: wrap; gap: 8px; }
  .quick-user-chip {
    display: inline-flex; align-items: center; gap: 7px;
    max-width: 100%;
    padding: 6px 10px;
    border-radius: var(--radius);
    border: 1px solid hsl(var(--border));
    background: hsl(var(--background));
    color: hsl(var(--foreground));
    font-size: 12.5px; font-family: inherit;
    cursor: pointer;
    transition: border-color 0.14s, background-color 0.14s, transform 0.1s;
  }
  .quick-user-chip:hover {
    border-color: hsl(var(--chart-total));
    background: hsl(var(--accent));
    transform: translateY(-1px);
  }
  .quick-user-chip.is-risk {
    border-color: hsl(var(--rose) / 0.38);
    background: hsl(var(--rose-bg) / 0.45);
  }
  .quick-user-chip.is-risk:hover {
    border-color: hsl(var(--rose));
    background: hsl(var(--rose-bg) / 0.85);
  }

  .ua-summary-bar {
    display: grid; grid-template-columns: repeat(4, minmax(0, 1fr)); gap: 10px;
    margin-bottom: 14px;
  }
  @media (max-width: 820px) { .ua-summary-bar { grid-template-columns: repeat(2, minmax(0, 1fr)); } }
  .ua-mini-kpi {
    padding: 10px 12px; border-radius: var(--radius);
    border: 1px solid hsl(var(--border)); background: hsl(var(--background));
  }
  .ua-mini-kpi .lbl { font-size: 11px; color: hsl(var(--muted-foreground)); }
  .ua-mini-kpi .val { font-size: 19px; font-weight: 700; letter-spacing: -0.02em; margin-top: 2px; }
  .ua-viz-grid { display: grid; grid-template-columns: minmax(0, 1fr) minmax(0, 1fr); gap: 16px; align-items: stretch; }
  .ua-viz-grid.mode-donut { grid-template-columns: minmax(0, 1fr); }
  .ua-viz-grid.mode-bar { grid-template-columns: minmax(0, 1fr); }
  @media (max-width: 1080px) { .ua-viz-grid { grid-template-columns: 1fr; } }

  .donut-shell {
    display: grid; grid-template-columns: 224px minmax(0, 1fr); gap: 16px; align-items: center;
    padding: 16px; border-radius: var(--radius);
    border: 1px solid hsl(var(--border)); background: hsl(var(--background));
    position: relative; overflow: hidden; min-height: 296px; min-width: 0;
  }
  .ua-viz-grid.mode-donut .donut-shell { grid-template-columns: 244px minmax(0, 1fr); gap: 24px; }
  @media (max-width: 680px) {
    .donut-shell, .ua-viz-grid.mode-donut .donut-shell { grid-template-columns: 1fr; justify-items: center; }
  }
  .donut-stage {
    width: 220px; height: 220px; flex-shrink: 0;
    display: flex; align-items: center; justify-content: center;
    margin: 0 auto; position: relative;
  }
  .donut-svg { width: 220px; height: 220px; display: block; overflow: hidden; }
  /* 切勿在带 SVG transform 的元素上混用 CSS transform-origin / scale（会触发双倍原点偏移导致圆环飞出画布）；改为 stroke-width 平滑加粗 */
  .donut-arc { cursor: pointer; transition: opacity 0.16s ease, stroke-width 0.16s ease; }
  .donut-arc.is-dim { opacity: 0.28; }
  .donut-arc.is-hot { stroke-width: 30; }
  .donut-legend {
    display: flex; flex-direction: column; gap: 5px;
    min-width: 0; width: 100%; max-height: 262px;
    overflow-y: auto; padding-right: 6px;
    scrollbar-width: thin;
  }
  .donut-leg-row {
    display: grid; grid-template-columns: 10px minmax(0, 1fr) auto auto;
    align-items: center; gap: 8px;
    padding: 5px 8px; border-radius: 6px;
    font-size: 12px; cursor: pointer;
    transition: background-color 0.12s;
  }
  .donut-leg-row:hover, .donut-leg-row.is-hot { background: hsl(var(--accent)); }
  .donut-swatch { width: 10px; height: 10px; border-radius: 3px; flex-shrink: 0; }

  .bar-panel {
    padding: 16px; border-radius: var(--radius);
    border: 1px solid hsl(var(--border)); background: hsl(var(--background));
    display: flex; flex-direction: column; min-height: 296px; min-width: 0;
  }
  .hbar-list {
    display: flex; flex-direction: column; gap: 7px;
    max-height: 236px; overflow-y: auto; padding-right: 6px;
    scrollbar-width: thin;
  }
  .hbar-row {
    display: flex; flex-direction: column; gap: 6px;
    padding: 7px 10px; border-radius: 7px;
    background: hsl(var(--muted) / 0.28);
    border: 1px solid hsl(var(--border) / 0.55);
    transition: background-color 0.14s, border-color 0.14s;
  }
  .hbar-row:hover, .hbar-row.is-hot {
    background: hsl(var(--accent) / 0.72);
    border-color: hsl(var(--muted-foreground) / 0.3);
  }
  .hbar-head { display: flex; align-items: center; justify-content: space-between; gap: 8px; font-size: 12px; min-width: 0; }
  .hbar-track { height: 7px; border-radius: 999px; background: hsl(var(--muted)); overflow: hidden; }
  .hbar-fill { height: 100%; border-radius: 999px; transition: width 0.3s ease; }

  .ua-meta-strip {
    display: flex; align-items: center; justify-content: space-between;
    gap: 10px; flex-wrap: wrap;
    margin-top: 12px; padding-top: 12px;
    border-top: 1px solid hsl(var(--border));
    font-size: 12px;
  }
  .ua-chip-group { display: flex; align-items: center; gap: 6px; flex-wrap: wrap; }

  /* 升级中心弹窗 */
  .upg-section {
    padding: 13px 14px; border-radius: var(--radius);
    border: 1px solid hsl(var(--border)); background: hsl(var(--background));
    margin-bottom: 12px;
  }
  .upg-section-head { display: flex; align-items: center; justify-content: space-between; gap: 10px; flex-wrap: wrap; margin-bottom: 8px; }
  .upg-code {
    display: block; padding: 8px 10px; border-radius: 6px;
    background: hsl(var(--muted)); border: 1px solid hsl(var(--border));
    font-size: 11.5px; overflow-x: auto; white-space: pre;
  }

  .cell-inline {
    display: inline-flex;
    align-items: center;
    gap: 4px;
    white-space: nowrap;
  }

  /* 空状态 */
  .empty-state { padding: 36px 16px; text-align: center; color: hsl(var(--muted-foreground)); font-size: 13px; }

  @media (max-width: 820px) {
    .topbar-inner { padding: 8px 14px; }
    .tabbar-inner { padding: 0 10px; }
    .container { padding: 14px 14px 36px; }
    .card-head, .card-body, .filter-bar, .ua-toolbar, .pager { padding-left: 14px; padding-right: 14px; }
  }
  @media (max-width: 600px) {
    .tab-btn { padding: 0 8px; font-size: 12px; gap: 4px; }
    .tab-btn svg { width: 13px; height: 13px; }
    .tab-badge { padding: 0 5px; font-size: 10px; }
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
      <button type="button" class="btn btn-primary" id="btnSaveToken">进入看板</button>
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
        <h1 class="brand-title">
          <span>用户访问审计看板</span>
          <span class="pill pill-muted num" id="pluginVerPill">v1.5.0</span>
          <button type="button" class="pill pill-warn pill-btn" id="blockRulesBadge" style="display:none;" title="点击管理节点主动拦截规则">0 条拦截规则</button>
          <span class="node-scope-pill" id="topbarNodePill" style="display:none;">
            <span id="topbarNodeLabel">节点 #0</span>
            <button type="button" class="node-scope-clear" id="btnClearTopbarNode" aria-label="清除节点筛选" title="恢复查看全部节点">×</button>
          </span>
        </h1>
      </div>

      <div class="topbar-actions">
        <div class="seg" id="hoursSeg" role="group" aria-label="全局统计时间窗口">
          <button type="button" data-hours="6">6h</button>
          <button type="button" data-hours="24" class="active">24h</button>
          <button type="button" data-hours="168">7d</button>
        </div>

        <button type="button" class="btn btn-outline btn-sm" id="btnAutoRefresh" title="每 30 秒自动刷新统计与明细">
          <span class="dot dot-off" id="autoDot"></span>
          <span id="autoLabel">自动刷新</span>
        </button>

        <button type="button" class="btn btn-outline btn-sm" id="btnRefresh" title="立即强制刷新（快捷键 r）">
          <svg width="14" height="14" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><path d="M3 12a9 9 0 0 1 9-9 9.75 9.75 0 0 1 6.74 2.74L21 8"/><path d="M21 3v5h-5"/><path d="M21 12a9 9 0 0 1-9 9 9.75 9.75 0 0 1-6.74-2.74L3 16"/><path d="M8 16H3v5"/></svg>
          刷新
        </button>

        <!-- 运维管理下拉菜单（收纳拦截规则与升级中心） -->
        <div class="dropdown" id="opsMenuWrap">
          <button type="button" class="btn btn-outline btn-sm" id="btnOpsMenu" aria-haspopup="menu" aria-expanded="false">
            <span class="dot dot-off" id="upgradeDotTop" style="display:none;"></span>
            <span>运维管理</span>
            <svg width="13" height="13" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true"><path d="m6 9 6 6 6-6"/></svg>
          </button>
          <div class="dropdown-menu" role="menu" aria-labelledby="btnOpsMenu">
            <button type="button" class="menu-item" role="menuitem" id="btnOpenRules">
              <span class="menu-item-left">
                <svg width="14" height="14" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><circle cx="12" cy="12" r="10"/><path d="m4.9 4.9 14.2 14.2"/></svg>
                <span>拦截规则管理</span>
              </span>
              <span class="pill pill-muted num" id="opsRulesCount">0</span>
            </button>
            <button type="button" class="menu-item" role="menuitem" id="btnOpenUpgrade">
              <span class="menu-item-left">
                <svg width="14" height="14" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><path d="M12 19V5"/><path d="m5 12 7-7 7 7"/></svg>
                <span>版本与升级中心</span>
              </span>
              <span class="dot dot-off" id="upgradeDot"></span>
            </button>
          </div>
        </div>

        <button type="button" class="btn btn-outline btn-icon btn-sm" id="btnTheme" title="切换亮色 / 暗黑主题（与 Xboard 后台同步）" aria-label="切换主题">
          <svg id="icoSun" width="15" height="15" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round" style="display:none;"><circle cx="12" cy="12" r="4"/><path d="M12 2v2"/><path d="M12 20v2"/><path d="m4.93 4.93 1.41 1.41"/><path d="m17.66 17.66 1.41 1.41"/><path d="M2 12h2"/><path d="M20 12h2"/><path d="m6.34 17.66-1.41 1.41"/><path d="m19.07 4.93-1.41 1.41"/></svg>
          <svg id="icoMoon" width="15" height="15" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><path d="M12 3a6 6 0 0 0 9 9 9 9 0 1 1-9-9Z"/></svg>
        </button>

        <!-- 更多下拉菜单（低频与危险操作隔离） -->
        <div class="dropdown" id="moreMenuWrap">
          <button type="button" class="btn btn-outline btn-icon btn-sm" id="btnMoreMenu" aria-haspopup="menu" aria-expanded="false" aria-label="更多操作" title="更多操作">
            <svg width="15" height="15" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><circle cx="12" cy="12" r="1"/><circle cx="19" cy="12" r="1"/><circle cx="5" cy="12" r="1"/></svg>
          </button>
          <div class="dropdown-menu" role="menu" aria-labelledby="btnMoreMenu">
            <div class="menu-info" id="credSourceInfo" style="display:none;"></div>
            <div class="menu-divider" id="credSourceDivider" style="display:none;"></div>
            <a class="menu-item" role="menuitem" href="{{ $adminUrl ?? '/' }}">
              <span class="menu-item-left">
                <svg width="14" height="14" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><path d="m12 19-7-7 7-7"/><path d="M19 12H5"/></svg>
                <span>返回 Xboard 后台</span>
              </span>
            </a>
            <button type="button" class="menu-item" role="menuitem" id="btnSwitchToken">
              <span class="menu-item-left">
                <svg width="14" height="14" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><path d="m21 2-2 2m-7.61 7.61a5.5 5.5 0 1 1-7.778 7.778 5.5 5.5 0 0 1 7.777-7.777zm0 0L15.5 7.5m0 0 3 3L22 7l-3-3m-3.5 3.5L19 4"/></svg>
                <span>切换管理员凭据</span>
              </span>
            </button>
            <div class="menu-divider"></div>
            <button type="button" class="menu-item menu-item-danger" role="menuitem" id="btnOpenPurge">
              <span class="menu-item-left">
                <svg width="14" height="14" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><path d="M3 6h18"/><path d="M19 6v14c0 1-1 2-2 2H7c-1 0-2-1-2-2V6"/><path d="M8 6V4c0-1 1-2 2-2h4c1 0 2 1 2 2v2"/></svg>
                <span>清理历史日志</span>
              </span>
            </button>
          </div>
        </div>
      </div>
    </div>

    <!-- 顶层 3 视图 Tab 栏 -->
    <nav class="tabbar" aria-label="主视图切换">
      <div class="tabbar-inner">
        <div class="tab-list" id="mainTabList" role="tablist">
          <button type="button" class="tab-btn is-active" id="tab-overview" role="tab" aria-selected="true" aria-controls="panel-overview" data-tab="overview">
            <svg width="15" height="15" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><rect width="7" height="9" x="3" y="3" rx="1"/><rect width="7" height="5" x="14" y="3" rx="1"/><rect width="7" height="9" x="14" y="12" rx="1"/><rect width="7" height="5" x="3" y="16" rx="1"/></svg>
            <span>总览与趋势</span>
            <span class="tab-badge is-danger num" id="tabBadgeAnomaly" style="display:none;" title="异常预警用户数">0</span>
          </button>
          <button type="button" class="tab-btn" id="tab-profile" role="tab" aria-selected="false" aria-controls="panel-profile" data-tab="profile">
            <svg width="15" height="15" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><path d="M21.21 15.89A10 10 0 1 1 8 2.83"/><path d="M22 12A10 10 0 0 0 12 2v10z"/></svg>
            <span>用户画像</span>
            <span class="tab-badge num" id="tabBadgeProfile" style="display:none;">#0</span>
          </button>
          <button type="button" class="tab-btn" id="tab-logs" role="tab" aria-selected="false" aria-controls="panel-logs" data-tab="logs">
            <svg width="15" height="15" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><line x1="8" x2="21" y1="6" y2="6"/><line x1="8" x2="21" y1="12" y2="12"/><line x1="8" x2="21" y1="18" y2="18"/><line x1="3" x2="3.01" y1="6" y2="6"/><line x1="3" x2="3.01" y1="12" y2="12"/><line x1="3" x2="3.01" y1="18" y2="18"/></svg>
            <span>访问明细</span>
            <span class="tab-badge num" id="tabBadgeLogs">0</span>
          </button>
        </div>
        <div class="tabbar-meta">
          <span class="pill pill-ok" id="lastUpdatedBadge" style="display:none;">已同步</span>
          <span><kbd>1</kbd><kbd>2</kbd><kbd>3</kbd> 切视图 · <kbd>/</kbd> 搜域名 · <kbd>r</kbd> 刷新</span>
        </div>
      </div>
    </nav>
  </header>

  <main class="container">
    <!-- ================= TAB 1: 总览与趋势 ================= -->
    <div id="panel-overview" class="tab-panel is-active" role="tabpanel" aria-labelledby="tab-overview">
      <!-- 异常行为预警卡片（记忆收起状态至 localStorage） -->
      <section class="card anomaly-card" id="anomalyCard" style="display:none;">
        <div class="card-head" style="padding-bottom:10px;">
          <div>
            <h2 class="card-title">
              <span class="dot dot-pulse"></span>
              <span>异常行为预警</span>
              <span class="pill pill-danger num" id="anomalyCountBadge">0 人</span>
            </h2>
            <p class="card-desc">基于违规次数与近 1 小时突发访问频率自动检测（可在插件设置调整阈值）</p>
          </div>
          <button type="button" class="btn btn-ghost btn-sm" id="btnToggleAnomaly">收起</button>
        </div>
        <div class="card-body" id="anomalyBody">
          <div class="anomaly-list" id="anomalyList"></div>
        </div>
      </section>

      <!-- 多节点集群活跃视图 -->
      <section class="card section-gap" id="clusterCard" style="display:none;">
        <div class="card-head" style="padding-bottom:10px;">
          <div>
            <h2 class="card-title">
              <span>多节点集群状态</span>
              <span class="pill pill-ok num" id="clusterOnlineBadge">0 在线</span>
              <span class="pill pill-info" id="clusterNodeFilterBadge" style="display:none;"></span>
            </h2>
            <p class="card-desc">实时汇总各节点上报活性、版本、内核与违规占比；点击卡片可全局联动筛选总览、画像与明细</p>
          </div>
          <div style="display:flex; align-items:center; gap:6px;">
            <button type="button" class="btn btn-outline btn-xs" id="btnClearClusterNode" style="display:none;">查看全部节点</button>
            <button type="button" class="btn btn-ghost btn-xs" id="btnOpenUpgradeFromCluster">版本与集群升级</button>
          </div>
        </div>
        <div class="card-body">
          <div class="cluster-grid" id="clusterNodesGrid"></div>
        </div>
      </section>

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

        <div class="card kpi-card is-focusable" id="kpiFlaggedCard" data-kpi-focus="flagged" tabindex="0" role="button" aria-pressed="false" title="点击在趋势图中聚焦违规命中曲线">
          <div class="kpi-top">
            <span class="kpi-label">违规规则命中</span>
            <span class="kpi-ico"><svg width="16" height="16" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2"><path d="m21.73 18-8-14a2 2 0 0 0-3.48 0l-8 14A2 2 0 0 0 4 21h16a2 2 0 0 0 1.73-3Z"/><path d="M12 9v4"/><path d="M12 17h.01"/></svg></span>
          </div>
          <div class="kpi-val num" id="kpiFlagged">-</div>
          <div class="kpi-sub" id="kpiFlaggedSub">命中 violation_rules 的记录</div>
          <div class="kpi-meter"><div class="kpi-meter-fill" id="kpiFlaggedBar" style="background:hsl(var(--rose));"></div></div>
          <div class="kpi-footer">
            <span class="kpi-focus-hint" id="kpiFlaggedHint">点击聚焦趋势</span>
            <button type="button" class="kpi-drill-link" data-kpi-drill="flagged">查看明细 →</button>
          </div>
        </div>

        <div class="card kpi-card is-focusable" id="kpiBlockedCard" data-kpi-focus="blocked" tabindex="0" role="button" aria-pressed="false" title="点击在趋势图中聚焦主动拦截曲线">
          <div class="kpi-top">
            <span class="kpi-label">节点主动拦截</span>
            <span class="kpi-ico"><svg width="16" height="16" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2"><circle cx="12" cy="12" r="10"/><path d="m4.9 4.9 14.2 14.2"/></svg></span>
          </div>
          <div class="kpi-val num" id="kpiBlocked">-</div>
          <div class="kpi-sub" id="kpiBlockedSub">路由 action=block 阻断</div>
          <div class="kpi-meter"><div class="kpi-meter-fill" id="kpiBlockedBar" style="background:hsl(var(--amber));"></div></div>
          <div class="kpi-footer">
            <span class="kpi-focus-hint" id="kpiBlockedHint">点击聚焦趋势</span>
            <button type="button" class="kpi-drill-link" data-kpi-drill="block">查看明细 →</button>
          </div>
        </div>
      </section>

      <!-- 趋势图表 -->
      <section class="card section-gap">
        <div class="card-head">
          <div>
            <h2 class="card-title">
              <span>访问与拦截趋势</span>
              <button type="button" class="pill pill-info pill-btn" id="chartFocusBadge" style="display:none;" title="点击取消趋势图系列聚焦"></button>
            </h2>
            <p class="card-desc" id="chartSubtitle">按小时统计访问命中、违规命中与主动阻断变化</p>
          </div>
          <div class="chart-legend" id="chartLegend">
            <button type="button" class="legend-btn" data-series="total"><span class="legend-swatch" style="background:hsl(var(--chart-total));"></span>总命中</button>
            <button type="button" class="legend-btn" data-series="flagged"><span class="legend-swatch" style="background:hsl(var(--chart-flagged));"></span>违规命中</button>
            <button type="button" class="legend-btn" data-series="blocked"><span class="legend-swatch" style="background:hsl(var(--chart-blocked));"></span>主动拦截</button>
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
              <p class="card-desc">点击用户名下钻该用户违规明细，或点击「画像」切换至用户画像视图</p>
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
              <p class="card-desc">点击域名下钻访问明细，或点击右侧「封禁」一键下发节点拦截</p>
            </div>
          </div>
          <div class="card-body">
            <div class="rank-list" id="topHostsList">
              <div class="empty-state">加载中...</div>
            </div>
          </div>
        </div>
      </section>
    </div>

    <!-- ================= TAB 2: 用户画像 ================= -->
    <div id="panel-profile" class="tab-panel" role="tabpanel" aria-labelledby="tab-profile">
      <!-- 跨模块跳转返回条 -->
      <div class="context-bar" id="profileContextBar">
        <div class="context-bar-left">
          <button type="button" class="btn btn-outline btn-xs" id="btnProfileBack">← 返回上一视图</button>
          <span class="muted" id="profileContextText"></span>
        </div>
        <div class="context-bar-right">
          <button type="button" class="btn btn-ghost btn-xs" id="btnDismissProfileCtx" aria-label="关闭提示">×</button>
        </div>
      </div>

      <section class="card" id="userAnalyticsCard">
        <div class="card-head">
          <div>
            <h2 class="card-title">
              <span>用户访问可视化画像</span>
              <span class="pill pill-info" id="uaSelectedBadge" style="display:none;">未选择用户</span>
            </h2>
            <p class="card-desc">检索或点选活跃用户，以环形占比与柱状排行分析其访问地址分布、活跃节点与源 IP</p>
          </div>
          <div style="display:flex; align-items:center; gap:8px; flex-wrap:wrap;">
            <div class="seg" id="uaChartModeSeg" role="group" aria-label="图表视图模式">
              <button type="button" data-ua-mode="split" class="active">环形 + 柱状</button>
              <button type="button" data-ua-mode="donut">环形图</button>
              <button type="button" data-ua-mode="bar">柱状图</button>
            </div>
            <div class="seg" id="uaGroupBySeg" role="group" aria-label="域名归并粒度">
              <button type="button" data-ua-group="root_domain" class="active">主域名归并</button>
              <button type="button" data-ua-group="host">完整主机名</button>
            </div>
          </div>
        </div>

        <div class="ua-toolbar">
          <!-- 可搜索下拉组合框 Combobox -->
          <div class="combo-wrap" id="uaCombobox">
            <div class="combo-input-box">
              <svg width="14" height="14" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round" style="color:hsl(var(--muted-foreground)); flex-shrink:0;" aria-hidden="true"><circle cx="11" cy="11" r="8"/><path d="m21 21-4.3-4.3"/></svg>
              <input
                id="uaComboInput"
                class="combo-input"
                type="text"
                role="combobox"
                autocomplete="off"
                aria-autocomplete="list"
                aria-expanded="false"
                aria-controls="uaComboList"
                placeholder="搜索用户邮箱或输入 UID（支持 ↑↓ 方向键回车选择）..."
              />
              <button type="button" class="combo-icon-btn" id="uaComboClear" style="display:none;" aria-label="清空所选用户" title="清空选择">×</button>
              <button type="button" class="combo-icon-btn" id="uaComboToggle" aria-label="展开用户列表" title="展开活跃用户列表">
                <svg width="14" height="14" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><path d="m6 9 6 6 6-6"/></svg>
              </button>
            </div>
            <div class="combo-dropdown" id="uaComboList" role="listbox" aria-label="活跃用户候选项"></div>
          </div>

          <div style="display:flex; align-items:center; gap:8px; flex-wrap:wrap;">
            <button type="button" class="btn btn-primary btn-sm" id="btnUaDrillLogs" style="display:none;">
              <span>查看该用户明细</span>
              <span aria-hidden="true">→</span>
            </button>
          </div>
        </div>

        <div class="card-body" style="padding-top:16px;" id="uaBody">
          <!-- 空状态：直接渲染高危违规 / 高频活跃 Top 5 快捷芯片 -->
          <div id="uaEmptyState">
            <div class="profile-empty">
              <div class="profile-empty-head">
                <div class="brand-icon" style="margin:0 auto; width:38px; height:38px; background:hsl(var(--muted)); color:hsl(var(--foreground)); box-shadow:none;">
                  <svg width="18" height="18" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><path d="M21.21 15.89A10 10 0 1 1 8 2.83"/><path d="M22 12A10 10 0 0 0 12 2v10z"/></svg>
                </div>
                <h3 id="uaEmptyTitle">选择一位用户开始画像分析</h3>
                <p id="uaEmptyDesc">在上方搜索框输入邮箱/UID，或直接点选下方高危违规与高频活跃用户一键加载画像。</p>
                <div id="uaEmptyActionWrap" style="margin-top:10px; display:none;">
                  <button type="button" class="btn btn-outline btn-xs" id="btnUaResetSelection">清除当前用户选择</button>
                </div>
              </div>
              <div class="quick-picks-grid" id="uaQuickPicks"></div>
            </div>
          </div>

          <div id="uaContent" style="display:none;">
            <div class="ua-summary-bar">
              <div class="ua-mini-kpi">
                <div class="lbl">周期总访问命中</div>
                <div class="val num" id="uaKpiHits">0</div>
              </div>
              <div class="ua-mini-kpi">
                <div class="lbl">去重访问地址 / 归并数</div>
                <div class="val num" id="uaKpiHosts">0</div>
              </div>
              <div class="ua-mini-kpi">
                <div class="lbl">活跃节点数</div>
                <div class="val num" id="uaKpiNodes">0</div>
              </div>
              <div class="ua-mini-kpi">
                <div class="lbl">违规 / 拦截记录</div>
                <div class="val num" id="uaKpiRisk">0 / 0</div>
              </div>
            </div>

            <div class="ua-viz-grid" id="uaVizGrid">
              <div class="donut-shell" id="uaDonutPanel">
                <div class="donut-stage">
                  <svg class="donut-svg" id="uaDonutSvg" viewBox="0 0 220 220"></svg>
                </div>
                <div class="donut-legend" id="uaDonutLegend"></div>
              </div>
              <div class="bar-panel" id="uaBarPanel">
                <div style="display:flex; align-items:center; justify-content:space-between; margin-bottom:10px; gap:8px; flex-wrap:wrap;">
                  <strong style="font-size:13px;">访问地址柱状排行（Top 12）</strong>
                  <span class="muted" style="font-size:11.5px;">点击域名下钻日志，右侧可一键封禁</span>
                </div>
                <div class="hbar-list" id="uaBarList"></div>
              </div>
            </div>

            <div class="ua-meta-strip">
              <div class="ua-chip-group" id="uaNodePills"></div>
              <div class="ua-chip-group" id="uaIpPills"></div>
            </div>
          </div>
        </div>
      </section>
    </div>

    <!-- ================= TAB 3: 访问明细 ================= -->
    <div id="panel-logs" class="tab-panel" role="tabpanel" aria-labelledby="tab-logs">
      <!-- 跨模块下钻上下文返回条 -->
      <div class="context-bar" id="logsContextBar">
        <div class="context-bar-left">
          <button type="button" class="btn btn-outline btn-xs" id="btnLogsBack">← 返回总览</button>
          <span class="muted" id="logsContextText"></span>
        </div>
        <div class="context-bar-right">
          <button type="button" class="btn btn-ghost btn-xs" id="btnDismissLogsCtx" aria-label="关闭提示">×</button>
        </div>
      </div>

      <section class="card" id="logsCard">
        <div class="card-head">
          <div>
            <h2 class="card-title">
              <span>访问明细日志</span>
              <span class="pill pill-muted num" id="totalBadge">0 条</span>
            </h2>
            <p class="card-desc">全宽明细检索、分流过滤、一键复制与节点侧主动封禁处置</p>
          </div>
          <div style="display:flex; align-items:center; gap:8px; flex-wrap:wrap;">
            <div class="seg" id="triageSeg" role="group" aria-label="分流筛选视图">
              <button type="button" data-triage="all" class="active">全部</button>
              <button type="button" data-triage="flagged">仅违规</button>
              <button type="button" data-triage="block">仅拦截</button>
              <button type="button" data-triage="direct">放行</button>
            </div>
            <button type="button" class="btn btn-outline btn-sm" id="btnExport" title="按当前筛选条件导出 CSV">
              <svg width="14" height="14" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><path d="M21 15v4a2 2 0 0 1-2 2H5a2 2 0 0 1-2-2v-4"/><polyline points="7 10 12 15 17 10"/><line x1="12" x2="12" y1="15" y2="3"/></svg>
              导出 CSV
            </button>
          </div>
        </div>

        <div class="filter-bar">
          <div class="filter-row">
            <input id="fEmail" type="text" placeholder="用户邮箱关键词" style="width:190px; flex:1 1 160px; max-width:240px;" />
            <input id="fUid" type="number" placeholder="UID" style="width:92px;" />
            <input id="fNode" type="number" placeholder="节点 ID" style="width:96px;" />
            <input id="fHost" type="text" placeholder="目标域名（快捷键 / 聚焦）" style="width:230px; flex:1 1 190px; max-width:300px;" />
            <div style="margin-left:auto; display:flex; align-items:center; gap:8px; flex-wrap:wrap;">
              <button type="button" class="btn btn-primary btn-sm" id="btnSearch">查询</button>
              <button type="button" class="btn btn-outline btn-sm" id="btnReset">重置</button>
            </div>
          </div>

          <div class="filter-row" style="justify-content:space-between;">
            <div style="display:flex; align-items:center; gap:8px; flex-wrap:wrap;">
              <span class="pill pill-muted" id="logsTimeModeBadge">跟随全局时间窗：最近 24 小时</span>
              <button type="button" class="btn btn-ghost btn-xs" id="btnToggleCustomTime">自定义时间 ▾</button>
              <button type="button" class="btn btn-ghost btn-xs" id="btnUseGlobalTime" style="display:none;">恢复跟随全局时间窗</button>
            </div>
            <span class="muted" style="font-size:11.5px; display:inline-flex; align-items:center; gap:4px;">
              <kbd>/</kbd>搜域名 <kbd>Enter</kbd>查询 <kbd>Esc</kbd>关窗
            </span>
          </div>

          <div class="custom-time-row" id="customTimeRow">
            <span class="muted" style="font-size:12px;">自定义时间段：</span>
            <input id="fFrom" type="datetime-local" aria-label="开始时间" />
            <span class="muted" style="font-size:12px;">至</span>
            <input id="fTo" type="datetime-local" aria-label="结束时间" />
            <button type="button" class="btn btn-outline btn-sm" id="btnQuick1h">近 1 小时</button>
            <button type="button" class="btn btn-outline btn-sm" id="btnQuickToday">今日</button>
            <button type="button" class="btn btn-primary btn-sm" id="btnApplyCustomTime">应用</button>
          </div>

          <div class="chips-row" id="activeFilterChips"></div>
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
                <th style="text-align:right;">处置</th>
              </tr>
            </thead>
            <tbody id="logsBody">
              <tr><td colspan="9" class="empty-state">加载中...</td></tr>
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
    </div>
  </main>
</div>

<!-- 一键封禁域名确认弹窗 -->
<div class="modal-backdrop" id="blockModal" role="dialog" aria-modal="true" aria-labelledby="blockModalTitle">
  <div class="card modal">
    <h3 id="blockModalTitle">一键下发节点主动拦截</h3>
    <p class="muted" style="margin:0 0 12px; font-size:13px;">
      规则将写入插件 <code>block_rules</code>，所有已接入的 <code>Velum</code> 节点会在下个同步周期（默认 ≤ 5 分钟）通过 ETag/304 增量拉取并在路由层直接阻断（<code>action=block</code>）。
    </p>
    <div style="margin-bottom:10px; font-size:12.5px;">
      目标主机：<strong class="mono" id="blockTargetPreview">-</strong>
    </div>
    <div id="blockScopeGroup">
      <label class="radio-card" id="blockOptDomainCard">
        <input type="radio" name="blockScope" value="domain" checked />
        <div>
          <div style="font-weight:600; font-size:13px;">封禁域名及全部子域名（推荐）</div>
          <div class="muted mono" style="font-size:12px;" id="blockOptDomainText">domain:-</div>
        </div>
      </label>
      <label class="radio-card" id="blockOptFullCard">
        <input type="radio" name="blockScope" value="full" />
        <div>
          <div style="font-weight:600; font-size:13px;">仅精确封禁当前主机名</div>
          <div class="muted mono" style="font-size:12px;" id="blockOptFullText">full:-</div>
        </div>
      </label>
    </div>
    <div class="modal-actions">
      <button type="button" class="btn btn-outline btn-sm" data-close-modal="blockModal">取消</button>
      <button type="button" class="btn btn-danger btn-sm" id="btnConfirmBlock">确认下发封禁</button>
    </div>
  </div>
</div>

<!-- 主动拦截规则管理弹窗 -->
<div class="modal-backdrop" id="rulesModal" role="dialog" aria-modal="true" aria-labelledby="rulesModalTitle">
  <div class="card modal modal-lg">
    <div style="display:flex; align-items:center; justify-content:space-between; gap:10px; margin-bottom:6px;">
      <h3 id="rulesModalTitle" style="margin:0;">节点主动拦截规则管理</h3>
      <span class="pill pill-warn num" id="rulesModalCount">0 条生效</span>
    </div>
    <p class="muted" style="margin:0 0 12px; font-size:12.5px;">
      支持 <code>example.com</code> / <code>*.ads.com</code> / <code>full:a.com</code> / <code>keyword:xxx</code> / <code>regexp:^ad\.</code> / IP 与 CIDR。增删后立即保存至插件配置，节点按同步周期自动生效。
    </p>
    <div style="display:flex; gap:8px; margin-bottom:14px;">
      <input id="newRuleInput" type="text" placeholder="输入新拦截规则，如 *.ads.example.com 或 1.2.3.4/32" style="flex:1;" />
      <button type="button" class="btn btn-primary btn-sm" id="btnAddRule" style="height:34px;">添加规则</button>
    </div>

    <div style="font-size:12px; font-weight:600; margin-bottom:6px; color:hsl(var(--muted-foreground));">主动拦截规则（block_rules · 可在线增删）</div>
    <div class="rules-scroll" id="editableRulesList" style="margin-bottom:12px;">
      <div class="empty-state" style="padding:18px;">加载中...</div>
    </div>

    <div id="inheritedRulesWrap" style="display:none;">
      <div style="font-size:12px; font-weight:600; margin-bottom:6px; color:hsl(var(--muted-foreground));">继承自违规规则（violation_rules 的 block: 前缀 · 仅展示）</div>
      <div class="rules-scroll" id="inheritedRulesList" style="max-height:130px;"></div>
    </div>

    <div class="modal-actions">
      <button type="button" class="btn btn-outline btn-sm" data-close-modal="rulesModal">关闭</button>
    </div>
  </div>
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
      <button type="button" class="btn btn-outline btn-sm" data-close-modal="purgeModal">取消</button>
      <button type="button" class="btn btn-danger btn-sm" id="btnConfirmPurge">确认清理</button>
    </div>
  </div>
</div>

<!-- 版本与一键升级中心弹窗 -->
<div class="modal-backdrop" id="upgradeModal" role="dialog" aria-modal="true" aria-labelledby="upgradeModalTitle">
  <div class="card modal modal-xl">
    <div style="display:flex; align-items:center; justify-content:space-between; gap:10px; margin-bottom:10px; flex-wrap:wrap;">
      <div>
        <h3 id="upgradeModalTitle" style="margin:0;">版本与一键升级中心</h3>
        <div class="muted" style="font-size:12px; margin-top:2px;">仅跟踪评估通过的官方稳定 Release（强制 SHA-256 校验 · 自动备份与健康检查回滚）</div>
      </div>
      <div style="display:flex; gap:6px;">
        <button type="button" class="btn btn-outline btn-xs" id="btnCheckRelease">检查最新稳定版</button>
        <button type="button" class="btn btn-outline btn-xs" id="btnTestAlert">测试告警推送</button>
      </div>
    </div>

    <div style="overflow-y:auto; padding-right:2px;">
      <!-- 1) 面板插件升级 -->
      <div class="upg-section">
        <div class="upg-section-head">
          <div style="display:flex; align-items:center; gap:8px; flex-wrap:wrap;">
            <strong>面板插件（AccessAudit）</strong>
            <span class="pill pill-muted num" id="upgCurPluginVer">当前 -</span>
            <span class="pill pill-ok num" id="upgLatestTag">最新 -</span>
          </div>
          <div style="display:flex; align-items:center; gap:6px;">
            <a class="btn btn-ghost btn-xs" id="upgReleaseLink" href="https://github.com/uvian/velum/releases" target="_blank" rel="noopener">查看 Release</a>
            <button type="button" class="btn btn-primary btn-xs" id="btnUpgradePlugin">一键升级面板插件</button>
          </div>
        </div>
        <div class="muted" style="font-size:12px;" id="upgPluginHint">升级前自动校验 SHA256SUMS.txt、防护 Zip Slip 并将旧版备份至 storage 目录。</div>
        <div id="upgPluginFallback" style="display:none; margin-top:8px;"></div>
      </div>

      <!-- 2) 后端节点无感升级 -->
      <div class="upg-section">
        <div class="upg-section-head">
          <div style="display:flex; align-items:center; gap:8px; flex-wrap:wrap;">
            <strong>后端节点集群（Velum）</strong>
            <span class="pill pill-warn num" id="upgDesiredBadge" style="display:none;">目标版本: -</span>
          </div>
          <div style="display:flex; align-items:center; gap:6px; flex-wrap:wrap;">
            <input id="upgTargetVerInput" type="text" placeholder="如 v0.5.0" class="mono" style="width:110px; height:28px; font-size:12px;" />
            <button type="button" class="btn btn-primary btn-xs" id="btnDispatchNodeUpgrade">下发全集群无感升级</button>
            <button type="button" class="btn btn-outline btn-xs" id="btnClearNodeUpgrade">清除目标</button>
          </div>
        </div>
        <div class="muted" style="font-size:12px; margin-bottom:8px;">
          开启了特权分离守卫（<code>--enable-auto-upgrade</code>）的节点会在下个同步周期自动拉取对应稳定版、执行 SHA-256 与 <code>-smoke</code> 预检并平滑重启，若 10 秒内健康检查失败则自动回滚。
        </div>
        <div style="max-height:190px; overflow-y:auto; border:1px solid hsl(var(--border)); border-radius:6px;">
          <table>
            <thead>
              <tr>
                <th>节点</th>
                <th>当前版本</th>
                <th>内核 / 协议</th>
                <th>无感升级守卫</th>
                <th>状态</th>
              </tr>
            </thead>
            <tbody id="upgNodesBody">
              <tr><td colspan="5" class="empty-state" style="padding:16px;">暂无节点心跳数据</td></tr>
            </tbody>
          </table>
        </div>
        <div style="margin-top:8px; display:flex; align-items:center; justify-content:space-between; gap:8px; flex-wrap:wrap;">
          <span class="muted" style="font-size:11.5px;">尚未开启守卫的节点可执行一键开启命令（或手动 <code>--upgrade</code>）：</span>
          <button type="button" class="btn btn-outline btn-xs" id="btnCopyArmCmd">复制开启无感升级命令</button>
        </div>
      </div>

      <!-- 3) 告警通道状态 -->
      <div class="upg-section" style="margin-bottom:0;">
        <div class="upg-section-head" style="margin-bottom:4px;">
          <strong>告警推送通道</strong>
          <span class="muted" style="font-size:11.5px;" id="upgAlertStatus">-</span>
        </div>
        <div class="muted" style="font-size:12px;">支持 Telegram Bot 与企业微信 / 飞书 / Discord / Bark / 通用 Webhook（可在 Xboard 插件配置中填写地址后点击右上角「测试告警推送」）。</div>
      </div>
    </div>

    <div class="modal-actions">
      <button type="button" class="btn btn-outline btn-sm" data-close-modal="upgradeModal">关闭</button>
    </div>
  </div>
</div>

<!-- 统一操作确认弹窗（替代原生 window.confirm） -->
<div class="modal-backdrop is-confirm" id="confirmModal" role="dialog" aria-modal="true" aria-labelledby="confirmModalTitle">
  <div class="card modal">
    <h3 id="confirmModalTitle">确认操作</h3>
    <p class="muted" id="confirmModalDesc" style="margin:0; font-size:13px; line-height:1.55;"></p>
    <div class="confirm-meta" id="confirmModalMeta" style="display:none;"></div>
    <div class="modal-actions">
      <button type="button" class="btn btn-outline btn-sm" id="confirmCancelBtn">取消</button>
      <button type="button" class="btn btn-primary btn-sm" id="confirmOkBtn">确认执行</button>
    </div>
  </div>
</div>

<!-- Toast 通知栈 -->
<div class="toast-stack" id="toastStack"></div>

<script>
const API_BASE = '/api/v2/plugin/access-audit/admin';
const ANOMALY_COLLAPSE_KEY = 'access_audit_anomaly_collapsed';

// 顶层视图与筛选状态
let curTab = 'overview'; // 'overview' | 'profile' | 'logs'
let curPage = 1;
let curHours = 24;
let curNodeId = 0;
let curTriage = 'all'; // 'all' | 'flagged' | 'block' | 'direct'
let useCustomTime = false;
let pageSize = 50;
let autoTimer = null;

// 趋势图系列与 KPI 聚焦状态
let focusedSeries = null; // null | 'flagged' | 'blocked'
const chartSeriesVisible = { total: true, flagged: true, blocked: true };

// 跨模块下钻返回上下文
let logsReturnCtx = null;    // { fromTab: 'overview'|'profile', label: string }
let profileReturnCtx = null; // { fromTab: 'overview'|'logs', label: string }

// 数据缓存
let lastTimeline = [];
let lastStatsData = null;
let lastLogsData = [];
let logsAbortCtrl = null;
let pendingBlockHost = '';
let compiledBlockSet = new Set();
let rulesCache = { editable: [], inherited: [], compiled: [], count: 0 };

// 用户可视化画像、Combobox 与升级中心状态
let uaSelectedUid = 0;
let uaChartMode = 'split'; // 'split' | 'donut' | 'bar'
let uaGroupBy = 'root_domain'; // 'root_domain' | 'host'
let uaUsersCache = [];
let lastUserProfile = null;
let lastUpgradeStatus = null;

// Combobox 内部状态
let comboOpen = false;
let comboActiveIdx = -1;
let comboItems = [];

// 统一确认弹窗 Promise 句柄
let confirmResolver = null;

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
  if (curTab === 'overview' && lastTimeline.length) renderTrendChart(lastTimeline);
  if (lastUserProfile) renderUserProfileCharts(lastUserProfile);
}

function toggleTheme() {
  const next = getEffectiveDark() ? 'light' : 'dark';
  try { localStorage.setItem('vite-ui-theme', next); } catch {}
  applyThemeUI();
}

window.addEventListener('storage', (e) => {
  if (e.key === 'vite-ui-theme') applyThemeUI();
  if (e.key && TOKEN_KEYS.includes(e.key)) {
    if (!activeCredential || e.key === 'XBOARD_ACCESS_TOKEN') {
      activeCredential = null;
      credentialVerified = false;
    }
  }
});

/* ---------------- Toast、剪贴板、下拉菜单与统一确认弹窗 ---------------- */
function toast(msg, kind = 'ok') {
  const stack = document.getElementById('toastStack');
  const el = document.createElement('div');
  el.className = 'toast ' + (kind === 'err' ? 'toast-err' : 'toast-ok');
  el.textContent = msg;
  stack.appendChild(el);
  setTimeout(() => { el.style.opacity = '0'; el.style.transition = 'opacity 0.2s'; setTimeout(() => el.remove(), 220); }, 3200);
}

async function copyText(text) {
  if (!text) return;
  try {
    if (navigator.clipboard && navigator.clipboard.writeText) {
      await navigator.clipboard.writeText(text);
    } else {
      const ta = document.createElement('textarea');
      ta.value = text;
      ta.style.position = 'fixed';
      ta.style.opacity = '0';
      document.body.appendChild(ta);
      ta.select();
      document.execCommand('copy');
      ta.remove();
    }
    toast(`已复制：${text}`);
  } catch {
    toast('复制失败，请手动选中复制', 'err');
  }
}

function closeAllDropdowns() {
  for (const id of ['opsMenuWrap', 'moreMenuWrap']) {
    const wrap = document.getElementById(id);
    if (!wrap) continue;
    wrap.classList.remove('open');
    const trigger = wrap.querySelector('[aria-expanded]');
    if (trigger) trigger.setAttribute('aria-expanded', 'false');
  }
}

function toggleDropdown(wrapId) {
  const wrap = document.getElementById(wrapId);
  if (!wrap) return;
  const willOpen = !wrap.classList.contains('open');
  closeAllDropdowns();
  if (willOpen) {
    wrap.classList.add('open');
    const trigger = wrap.querySelector('[aria-expanded]');
    if (trigger) trigger.setAttribute('aria-expanded', 'true');
  }
}

function openConfirmModal({ title, desc, details = [], confirmText = '确认执行', danger = false }) {
  return new Promise((resolve) => {
    if (confirmResolver) {
      const prev = confirmResolver;
      confirmResolver = null;
      prev(false);
    }
    confirmResolver = resolve;
    document.getElementById('confirmModalTitle').textContent = title || '确认操作';
    document.getElementById('confirmModalDesc').textContent = desc || '';
    const metaEl = document.getElementById('confirmModalMeta');
    if (details && details.length) {
      metaEl.innerHTML = details.map(item => `
        <div class="confirm-meta-row">
          <span class="muted">${esc(item.label)}</span>
          <strong class="${item.mono ? 'mono' : ''}" style="text-align:right;">${esc(item.value)}</strong>
        </div>
      `).join('');
      metaEl.style.display = 'flex';
    } else {
      metaEl.innerHTML = '';
      metaEl.style.display = 'none';
    }
    const okBtn = document.getElementById('confirmOkBtn');
    okBtn.textContent = confirmText;
    okBtn.className = 'btn btn-sm ' + (danger ? 'btn-danger' : 'btn-primary');
    document.getElementById('confirmModal').classList.add('open');
    okBtn.focus();
  });
}

function closeConfirmModal(result) {
  const modal = document.getElementById('confirmModal');
  if (modal) modal.classList.remove('open');
  if (confirmResolver) {
    const r = confirmResolver;
    confirmResolver = null;
    r(!!result);
  }
}

/* ---------------- URL 查询参数双向持久化 ---------------- */
function restoreStateFromUrl() {
  try {
    const p = new URLSearchParams(window.location.search);
    const tab = p.get('tab');
    if (tab === 'overview' || tab === 'profile' || tab === 'logs') curTab = tab;

    const hours = Number(p.get('hours'));
    if (hours === 6 || hours === 24 || hours === 168) curHours = hours;

    const nodeId = Number(p.get('node_id'));
    if (Number.isInteger(nodeId) && nodeId > 0) curNodeId = nodeId;

    const uid = Number(p.get('uid'));
    if (Number.isInteger(uid) && uid > 0) uaSelectedUid = uid;

    const email = p.get('email') || '';
    const fUid = p.get('f_uid') || '';
    const host = p.get('host') || '';
    const triage = p.get('triage') || 'all';
    const page = Number(p.get('page'));

    if (email) document.getElementById('fEmail').value = email;
    if (/^\d+$/.test(fUid) && Number(fUid) > 0) document.getElementById('fUid').value = fUid;
    if (curNodeId > 0) document.getElementById('fNode').value = String(curNodeId);
    if (host) document.getElementById('fHost').value = host;
    if (triage === 'all' || triage === 'flagged' || triage === 'block' || triage === 'direct') curTriage = triage;
    if (Number.isInteger(page) && page >= 1) curPage = page;
  } catch {}
}

function syncStateToUrl() {
  try {
    const p = new URLSearchParams();
    if (curTab !== 'overview') p.set('tab', curTab);
    if (curHours !== 24) p.set('hours', String(curHours));
    if (curNodeId > 0) p.set('node_id', String(curNodeId));
    if (uaSelectedUid > 0) p.set('uid', String(uaSelectedUid));

    const email = document.getElementById('fEmail').value.trim();
    const fUid = document.getElementById('fUid').value.trim();
    const host = document.getElementById('fHost').value.trim();
    if (email) p.set('email', email);
    if (fUid) p.set('f_uid', fUid);
    if (host) p.set('host', host);
    if (curTriage !== 'all') p.set('triage', curTriage);
    if (curPage > 1) p.set('page', String(curPage));

    const qs = p.toString();
    const nextUrl = window.location.pathname + (qs ? '?' + qs : '') + window.location.hash;
    window.history.replaceState(null, '', nextUrl);
  } catch {}
}

/* ---------------- 顶层 Tab 视图与跨模块下钻 ---------------- */
function tabLabel(tab) {
  if (tab === 'profile') return '用户画像';
  if (tab === 'logs') return '访问明细';
  return '总览与趋势';
}

function renderContextBars() {
  const logsBar = document.getElementById('logsContextBar');
  const logsBtn = document.getElementById('btnLogsBack');
  const logsTxt = document.getElementById('logsContextText');
  if (logsReturnCtx) {
    logsBtn.textContent = `← 返回${tabLabel(logsReturnCtx.fromTab)}`;
    logsTxt.textContent = `当前由「${logsReturnCtx.label}」下钻查看`;
    logsBar.classList.add('is-visible');
  } else {
    logsBar.classList.remove('is-visible');
  }

  const profBar = document.getElementById('profileContextBar');
  const profBtn = document.getElementById('btnProfileBack');
  const profTxt = document.getElementById('profileContextText');
  if (profileReturnCtx) {
    profBtn.textContent = `← 返回${tabLabel(profileReturnCtx.fromTab)}`;
    profTxt.textContent = `当前由「${profileReturnCtx.label}」跳转至用户画像`;
    profBar.classList.add('is-visible');
  } else {
    profBar.classList.remove('is-visible');
  }
}

function switchTab(tab, opts = {}) {
  if (tab !== 'overview' && tab !== 'profile' && tab !== 'logs') return;
  curTab = tab;
  closeAllDropdowns();
  closeCombo();

  document.querySelectorAll('#mainTabList .tab-btn').forEach(btn => {
    const active = btn.getAttribute('data-tab') === tab;
    btn.classList.toggle('is-active', active);
    btn.setAttribute('aria-selected', active ? 'true' : 'false');
  });
  for (const name of ['overview', 'profile', 'logs']) {
    const panel = document.getElementById('panel-' + name);
    if (panel) panel.classList.toggle('is-active', name === tab);
  }

  if (tab === 'overview') {
    window.requestAnimationFrame(() => {
      if (lastTimeline.length) renderTrendChart(lastTimeline);
    });
  } else if (tab === 'profile') {
    renderProfileEmptyState();
    if (lastUserProfile && uaSelectedUid > 0) {
      applyUaChartMode();
    }
  }

  if (!opts.skipUrlSync) syncStateToUrl();
}

function drillToLogs({ uid, host, triage, sourceTab, sourceLabel, clearOthers = false }) {
  if (clearOthers) {
    document.getElementById('fEmail').value = '';
    document.getElementById('fUid').value = '';
    document.getElementById('fHost').value = '';
    curTriage = 'all';
  }
  if (uid !== undefined) document.getElementById('fUid').value = uid ? String(uid) : '';
  if (host !== undefined) document.getElementById('fHost').value = host || '';
  if (triage !== undefined) curTriage = triage;

  if (sourceTab && sourceTab !== 'logs') {
    logsReturnCtx = { fromTab: sourceTab, label: sourceLabel || tabLabel(sourceTab) };
  }
  renderContextBars();
  switchTab('logs');
  searchLogs(1).catch(err => {
    if (err.message !== 'unauthorized') toast('查询明细失败: ' + err.message, 'err');
  });
}

function drillToProfile(uid, sourceTab, sourceLabel) {
  const targetUid = Number(uid) || 0;
  if (targetUid <= 0) return;
  if (sourceTab && sourceTab !== 'profile') {
    profileReturnCtx = { fromTab: sourceTab, label: sourceLabel || tabLabel(sourceTab) };
  }
  renderContextBars();
  switchTab('profile');
  loadUserProfile(targetUid).catch(err => {
    if (err.message !== 'unauthorized') toast('加载用户画像失败: ' + err.message, 'err');
  });
}

/* ---------------- 鉴权凭据自动识别与回退 ---------------- */
const MANUAL_TOKEN_KEY = 'access_audit_admin_token';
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
  const info = document.getElementById('credSourceInfo');
  const div = document.getElementById('credSourceDivider');
  if (!info || !div) return;
  if (!activeCredential || !credentialVerified) {
    info.style.display = 'none';
    div.style.display = 'none';
    info.innerHTML = '';
    return;
  }
  const tagCls = activeCredential.isManual ? 'pill-warn' : 'pill-ok';
  const tagTxt = activeCredential.isManual ? '手动凭据' : '自动同步';
  info.innerHTML = `
    <span style="display:flex; align-items:center; justify-content:space-between; gap:6px;">
      <span>当前管理员凭据</span>
      <span class="pill ${tagCls}" style="font-size:10px;">${tagTxt}</span>
    </span>
    <span class="mono truncate" style="font-size:11px; color:hsl(var(--foreground));" title="${esc(activeCredential.label)}">${esc(activeCredential.key)}</span>
  `;
  info.style.display = 'flex';
  div.style.display = 'block';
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

function closeAllModals() {
  closeConfirmModal(false);
  for (const id of ['purgeModal', 'blockModal', 'rulesModal', 'upgradeModal']) {
    const el = document.getElementById(id);
    if (el) el.classList.remove('open');
  }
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
  closeAllModals();
  const clearedHint = clearedManual ? '（已自动清理失效的旧手动凭据 access_audit_admin_token）' : '';
  showAuth(`管理员鉴权失败（HTTP ${lastStatus}，已依次尝试：${triedLabels.join(' → ')}）${clearedHint}。请确认已登录 Xboard 后台，或重新粘贴有效管理员 Token。`);
  throw new Error('unauthorized');
}

async function apiGet(path, options = {}) {
  const res = await fetchWithAuth(API_BASE + path, {
    ...options,
    headers: { Accept: 'application/json', ...(options.headers || {}) },
  });
  if (!res.ok) throw new Error('HTTP ' + res.status);
  return res.json();
}

async function apiPost(path, body) {
  const res = await fetchWithAuth(API_BASE + path, {
    method: 'POST',
    headers: { 'Content-Type': 'application/json', Accept: 'application/json' },
    body: JSON.stringify(body),
  });
  const payload = await res.json().catch(() => ({}));
  if (!res.ok) throw new Error(payload.message || ('HTTP ' + res.status));
  return payload;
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
  closeAllDropdowns();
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

/* ---------------- 格式化、规则匹配与安全转义 ---------------- */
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

function fmtRelativeTime(ts) {
  if (!ts) return '-';
  const diff = Math.floor(Date.now() / 1000) - Number(ts);
  if (diff < 0) return '刚刚';
  if (diff < 45) return '刚刚';
  if (diff < 60) return `${diff} 秒前`;
  if (diff < 3600) return `${Math.floor(diff / 60)} 分钟前`;
  if (diff < 86400) return `${Math.floor(diff / 3600)} 小时前`;
  if (diff < 7 * 86400) return `${Math.floor(diff / 86400)} 天前`;
  const d = new Date(ts * 1000);
  const pad = n => String(n).padStart(2, '0');
  return `${pad(d.getMonth()+1)}-${pad(d.getDate())} ${pad(d.getHours())}:${pad(d.getMinutes())}`;
}

function fmtShortTime(ts, multiDay) {
  const d = new Date(ts * 1000);
  const pad = n => String(n).padStart(2, '0');
  if (multiDay) return `${pad(d.getMonth()+1)}-${pad(d.getDate())} ${pad(d.getHours())}:00`;
  return `${pad(d.getHours())}:${pad(d.getMinutes())}`;
}

function fmtHoursLabel(h) {
  if (h === 168) return '7d';
  return `${h}h`;
}

function fmtHoursLong(h) {
  if (h === 168) return '最近 7 天';
  return `最近 ${h} 小时`;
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

function isIPLiteral(host) {
  const h = String(host || '').trim().replace(/^\[|\]$/g, '');
  if (!h) return false;
  if (/^\d{1,3}(\.\d{1,3}){3}$/.test(h)) return true;
  if (h.includes(':')) return true;
  return false;
}

function isHostBlocked(host) {
  const h = String(host || '').trim().toLowerCase().replace(/^\[|\]$/g, '');
  if (!h || !compiledBlockSet.size) return false;
  if (compiledBlockSet.has(h) || compiledBlockSet.has('full:' + h) || compiledBlockSet.has('domain:' + h)) {
    return true;
  }
  const parts = h.split('.');
  for (let i = 1; i < parts.length - 1; i++) {
    const parent = parts.slice(i).join('.');
    if (compiledBlockSet.has('domain:' + parent)) return true;
  }
  return false;
}

function ruleKindLabel(norm) {
  if (norm.startsWith('domain:')) return '域名后缀';
  if (norm.startsWith('full:')) return '精确域名';
  if (norm.startsWith('keyword:')) return '关键词';
  if (norm.startsWith('regexp:')) return '正则';
  if (norm.startsWith('geosite:') || norm.startsWith('geoip:')) return 'Geo 集合';
  if (norm.includes('/')) return 'CIDR';
  return 'IP';
}

function fmtAgo(ts) {
  if (!ts) return '无心跳';
  const diff = Math.max(0, Math.floor(Date.now() / 1000) - Number(ts));
  if (diff < 60) return `${diff}s 前`;
  if (diff < 3600) return `${Math.floor(diff / 60)}m 前`;
  if (diff < 86400) return `${Math.floor(diff / 3600)}h 前`;
  return `${Math.floor(diff / 86400)}d 前`;
}

const COPY_ICON_SVG = '<svg width="12" height="12" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><rect width="14" height="14" x="8" y="8" rx="2"/><path d="M4 16c-1.1 0-2-.9-2-2V4c0-1.1.9-2 2-2h10c1.1 0 2 .9 2 2"/></svg>';

/* ---------------- KPI 聚焦与趋势图 ---------------- */
function applyKpiFocusUI() {
  const fCard = document.getElementById('kpiFlaggedCard');
  const bCard = document.getElementById('kpiBlockedCard');
  const fHint = document.getElementById('kpiFlaggedHint');
  const bHint = document.getElementById('kpiBlockedHint');
  const badge = document.getElementById('chartFocusBadge');

  const isFlagFocus = focusedSeries === 'flagged';
  const isBlockFocus = focusedSeries === 'blocked';
  fCard.classList.toggle('is-focused', isFlagFocus);
  fCard.setAttribute('aria-pressed', isFlagFocus ? 'true' : 'false');
  fHint.textContent = isFlagFocus ? '趋势图已聚焦 · 再点取消' : '点击聚焦趋势';

  bCard.classList.toggle('is-focused', isBlockFocus);
  bCard.setAttribute('aria-pressed', isBlockFocus ? 'true' : 'false');
  bHint.textContent = isBlockFocus ? '趋势图已聚焦 · 再点取消' : '点击聚焦趋势';

  document.querySelectorAll('#chartLegend button[data-series]').forEach(btn => {
    const key = btn.getAttribute('data-series');
    btn.classList.toggle('is-focused', focusedSeries === key);
    btn.classList.toggle('is-off', !chartSeriesVisible[key]);
  });

  if (focusedSeries) {
    badge.textContent = `已聚焦：${focusedSeries === 'flagged' ? '违规命中' : '主动拦截'} ×`;
    badge.style.display = 'inline-flex';
  } else {
    badge.style.display = 'none';
  }

  if (lastTimeline.length) renderTrendChart(lastTimeline);
}

function toggleKpiFocus(series) {
  if (focusedSeries === series) {
    focusedSeries = null;
  } else {
    focusedSeries = series;
    chartSeriesVisible[series] = true;
  }
  applyKpiFocusUI();
}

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
  const height = 224;
  const pad = { top: 14, right: 16, bottom: 28, left: 48 };
  const plotW = width - pad.left - pad.right;
  const plotH = height - pad.top - pad.bottom;

  let maxVal = 1;
  for (const p of points) {
    if (focusedSeries === 'flagged') {
      if (p.flagged_hits > maxVal) maxVal = p.flagged_hits;
    } else if (focusedSeries === 'blocked') {
      if (p.blocked_hits > maxVal) maxVal = p.blocked_hits;
    } else {
      if (chartSeriesVisible.total && p.total_hits > maxVal) maxVal = p.total_hits;
      if (chartSeriesVisible.flagged && p.flagged_hits > maxVal) maxVal = p.flagged_hits;
      if (chartSeriesVisible.blocked && p.blocked_hits > maxVal) maxVal = p.blocked_hits;
    }
  }
  const yMax = Math.max(4, Math.ceil(maxVal * 1.15));
  const stepX = points.length > 1 ? plotW / (points.length - 1) : plotW;
  const xOf = (i) => pad.left + (points.length > 1 ? i * stepX : plotW / 2);
  const yOf = (v) => pad.top + plotH - (Math.max(0, v) / yMax) * plotH;

  const multiDay = curHours > 24;
  const totalDim = focusedSeries ? 0.14 : 1;
  const flaggedOp = !focusedSeries ? 0.88 : (focusedSeries === 'flagged' ? 1 : 0.16);
  const blockedOp = !focusedSeries ? 0.88 : (focusedSeries === 'blocked' ? 1 : 0.16);

  let out = `<defs>
    <linearGradient id="areaTotalGrad" x1="0" y1="0" x2="0" y2="1">
      <stop offset="0%" stop-color="hsl(var(--chart-total))" stop-opacity="${focusedSeries ? '0.08' : '0.26'}"/>
      <stop offset="100%" stop-color="hsl(var(--chart-total))" stop-opacity="0.01"/>
    </linearGradient>
  </defs>`;

  for (let i = 0; i <= 4; i++) {
    const val = Math.round((yMax / 4) * i);
    const y = yOf(val);
    out += `<line x1="${pad.left}" y1="${y.toFixed(1)}" x2="${width - pad.right}" y2="${y.toFixed(1)}" stroke="hsl(var(--border))" stroke-dasharray="${i === 0 ? '' : '3 3'}" stroke-width="1"/>`;
    out += `<text x="${pad.left - 8}" y="${(y + 4).toFixed(1)}" text-anchor="end" fill="hsl(var(--muted-foreground))" font-size="11" class="num">${val >= 1000 ? (val / 1000).toFixed(1) + 'k' : val}</text>`;
  }

  if (chartSeriesVisible.total && !focusedSeries) {
    const linePts = points.map((p, i) => `${xOf(i).toFixed(1)},${yOf(p.total_hits).toFixed(1)}`);
    const areaPath = `M ${xOf(0).toFixed(1)},${(pad.top + plotH).toFixed(1)} L ${linePts.join(' L ')} L ${xOf(points.length - 1).toFixed(1)},${(pad.top + plotH).toFixed(1)} Z`;
    out += `<path d="${areaPath}" fill="url(#areaTotalGrad)" opacity="${totalDim}"/>`;
    out += `<polyline fill="none" stroke="hsl(var(--chart-total))" stroke-width="2" stroke-linejoin="round" stroke-linecap="round" points="${linePts.join(' ')}" opacity="${totalDim}"/>`;
  }

  const barW = Math.max(4, Math.min(focusedSeries ? 14 : 10, stepX * (focusedSeries ? 0.48 : 0.35)));
  for (let i = 0; i < points.length; i++) {
    const p = points[i];
    const cx = xOf(i);
    if (chartSeriesVisible.flagged && p.flagged_hits > 0 && (!focusedSeries || focusedSeries === 'flagged')) {
      const y = yOf(p.flagged_hits);
      const h = Math.max(2, pad.top + plotH - y);
      const x = focusedSeries === 'flagged' ? cx - barW / 2 : cx - barW;
      out += `<rect x="${x.toFixed(1)}" y="${y.toFixed(1)}" width="${barW.toFixed(1)}" height="${h.toFixed(1)}" rx="2" fill="hsl(var(--chart-flagged))" opacity="${flaggedOp}"/>`;
    }
    if (chartSeriesVisible.blocked && p.blocked_hits > 0 && (!focusedSeries || focusedSeries === 'blocked')) {
      const y = yOf(p.blocked_hits);
      const h = Math.max(2, pad.top + plotH - y);
      const x = focusedSeries === 'blocked' ? cx - barW / 2 : cx;
      out += `<rect x="${x.toFixed(1)}" y="${y.toFixed(1)}" width="${barW.toFixed(1)}" height="${h.toFixed(1)}" rx="2" fill="hsl(var(--chart-blocked))" opacity="${blockedOp}"/>`;
    }
  }

  // 当聚焦某一指标时叠加折线轮廓方便读趋势
  if (focusedSeries === 'flagged' || focusedSeries === 'blocked') {
    const prop = focusedSeries === 'flagged' ? 'flagged_hits' : 'blocked_hits';
    const color = focusedSeries === 'flagged' ? 'hsl(var(--chart-flagged))' : 'hsl(var(--chart-blocked))';
    const pts = points.map((p, i) => `${xOf(i).toFixed(1)},${yOf(p[prop]).toFixed(1)}`);
    out += `<polyline fill="none" stroke="${color}" stroke-width="2" stroke-linejoin="round" stroke-linecap="round" points="${pts.join(' ')}" opacity="0.9"/>`;
  }

  const tickCount = Math.min(7, points.length);
  const tickEvery = Math.max(1, Math.floor((points.length - 1) / Math.max(1, tickCount - 1)));
  for (let i = 0; i < points.length; i += tickEvery) {
    const x = xOf(i);
    out += `<text x="${x.toFixed(1)}" y="${height - 6}" text-anchor="middle" fill="hsl(var(--muted-foreground))" font-size="11" class="num">${esc(fmtShortTime(points[i].ts, multiDay))}</text>`;
  }

  const dotColor = focusedSeries === 'flagged'
    ? 'hsl(var(--chart-flagged))'
    : (focusedSeries === 'blocked' ? 'hsl(var(--chart-blocked))' : 'hsl(var(--chart-total))');
  out += `<line id="chartHoverLine" x1="0" y1="${pad.top}" x2="0" y2="${pad.top + plotH}" stroke="hsl(var(--muted-foreground))" stroke-dasharray="3 3" stroke-width="1" style="display:none;"/>`;
  out += `<circle id="chartHoverDot" cx="0" cy="0" r="4" fill="${dotColor}" stroke="hsl(var(--background))" stroke-width="2" style="display:none;"/>`;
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
    const valForDot = focusedSeries === 'flagged'
      ? p.flagged_hits
      : (focusedSeries === 'blocked' ? p.blocked_hits : (chartSeriesVisible.total ? p.total_hits : Math.max(p.flagged_hits, p.blocked_hits)));
    const cy = yOf(valForDot);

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
    const ttW = tooltip.offsetWidth || 185;
    const left = (cx + 14 + ttW > width) ? Math.max(8, cx - ttW - 14) : cx + 14;
    tooltip.style.left = left + 'px';
    tooltip.style.top = Math.max(6, Math.min(height - 115, cy - 20)) + 'px';
  });

  hitbox.addEventListener('mouseleave', () => {
    hoverLine.style.display = 'none';
    hoverDot.style.display = 'none';
    tooltip.style.display = 'none';
  });
}

/* ---------------- 主动拦截规则同步 & 渲染 ---------------- */
function applyRulesState(data) {
  rulesCache = data || { editable: [], inherited: [], compiled: [], count: 0 };
  compiledBlockSet = new Set((rulesCache.compiled || []).map(r => String(r).toLowerCase()));
  updateBlockRulesBadge(rulesCache.count || compiledBlockSet.size);
  renderRulesModalList();
  if (lastStatsData) renderTopHosts(lastStatsData.top_hosts || []);
  if (lastUserProfile) renderUserProfileCharts(lastUserProfile);
  if (lastLogsData.length) renderLogsRows(lastLogsData);
}

function updateBlockRulesBadge(count) {
  const brBadge = document.getElementById('blockRulesBadge');
  const modalCount = document.getElementById('rulesModalCount');
  const opsCount = document.getElementById('opsRulesCount');
  if (modalCount) modalCount.textContent = `${fmtNum(count)} 条生效`;
  if (opsCount) opsCount.textContent = fmtNum(count);
  if (!brBadge) return;
  if (count > 0) {
    brBadge.textContent = `${fmtNum(count)} 条拦截规则`;
    brBadge.style.display = 'inline-flex';
  } else {
    brBadge.style.display = 'none';
  }
}

async function loadBlockRules() {
  const res = await apiGet('/block-rules');
  applyRulesState(res.data || {});
}

function renderRulesModalList() {
  const editEl = document.getElementById('editableRulesList');
  const inhWrap = document.getElementById('inheritedRulesWrap');
  const inhEl = document.getElementById('inheritedRulesList');
  if (!editEl) return;

  const editable = rulesCache.editable || [];
  editEl.innerHTML = editable.length
    ? editable.map(item => `
        <div class="rule-row">
          <div style="display:flex; align-items:center; gap:8px; min-width:0;">
            <span class="pill pill-muted">${esc(ruleKindLabel(item.normalized))}</span>
            <span class="mono truncate" title="${esc(item.normalized)}">${esc(item.normalized)}</span>
          </div>
          <button type="button" class="btn btn-danger-outline btn-xs" data-remove-rule="${esc(item.normalized)}">移除</button>
        </div>
      `).join('')
    : '<div class="empty-state" style="padding:18px;">暂无自定义主动拦截规则，可在上方添加或直接在日志行点击「封禁」</div>';

  const inherited = rulesCache.inherited || [];
  if (inherited.length) {
    inhWrap.style.display = 'block';
    inhEl.innerHTML = inherited.map(item => `
      <div class="rule-row">
        <div style="display:flex; align-items:center; gap:8px; min-width:0;">
          <span class="pill pill-danger">违规联动</span>
          <span class="mono truncate" title="${esc(item.normalized)}">${esc(item.normalized)}</span>
        </div>
        <span class="muted" style="font-size:11px;">来自 violation_rules</span>
      </div>
    `).join('');
  } else {
    inhWrap.style.display = 'none';
    inhEl.innerHTML = '';
  }
}

function openBlockModal(host) {
  const cleanHost = String(host || '').trim().toLowerCase().replace(/^\[|\]$/g, '');
  if (!cleanHost) return;
  pendingBlockHost = cleanHost;
  document.getElementById('blockTargetPreview').textContent = cleanHost;

  const isIP = isIPLiteral(cleanHost);
  const optDomainCard = document.getElementById('blockOptDomainCard');
  const optFullCard = document.getElementById('blockOptFullCard');
  const radioDomain = optDomainCard.querySelector('input');
  const radioFull = optFullCard.querySelector('input');

  if (isIP) {
    document.getElementById('blockOptDomainText').textContent = cleanHost;
    optDomainCard.querySelector('div > div').textContent = '封禁该目标 IP 地址';
    optFullCard.style.display = 'none';
    radioDomain.checked = true;
  } else {
    optDomainCard.querySelector('div > div').textContent = '封禁域名及全部子域名（推荐）';
    document.getElementById('blockOptDomainText').textContent = `domain:${cleanHost}`;
    document.getElementById('blockOptFullText').textContent = `full:${cleanHost}`;
    optFullCard.style.display = 'flex';
    radioDomain.checked = true;
    radioFull.checked = false;
  }
  document.getElementById('blockModal').classList.add('open');
}

async function submitBlockRule(action, rule) {
  const res = await apiPost('/block-rules', { action, rule });
  const data = res.data || {};
  applyRulesState(data);
  toast(data.message || (action === 'add' ? '已添加拦截规则' : '已移除拦截规则'), data.inherited_only ? 'err' : 'ok');
  return data;
}

/* ---------------- 全局节点筛选与时间窗口同步 ---------------- */
function updateGlobalNodeBadges() {
  const topPill = document.getElementById('topbarNodePill');
  const topLbl = document.getElementById('topbarNodeLabel');
  const nodes = (lastStatsData && lastStatsData.nodes) || [];
  const matched = nodes.find(n => Number(n.node_id) === curNodeId);
  if (curNodeId > 0) {
    topLbl.textContent = matched ? `节点：${matched.node_name} (#${curNodeId})` : `节点 #${curNodeId}`;
    topPill.style.display = 'inline-flex';
  } else {
    topPill.style.display = 'none';
  }
  if (lastStatsData && lastStatsData.nodes) {
    renderClusterNodes(lastStatsData.nodes);
  }
}

function setGlobalNodeFilter(nodeId, opts = {}) {
  const nid = Math.max(0, Number(nodeId) || 0);
  const changed = curNodeId !== nid;
  curNodeId = nid;
  document.getElementById('fNode').value = curNodeId > 0 ? String(curNodeId) : '';
  updateGlobalNodeBadges();
  if (!opts.skipUrlSync) syncStateToUrl();

  if (opts.refresh !== false) {
    const tasks = [searchLogs(1)];
    if (changed || opts.forceStats) {
      tasks.push(loadStats(false), loadActiveUsers(false));
    }
    Promise.all(tasks).catch(e => {
      if (e.message !== 'unauthorized') toast('节点筛选失败: ' + e.message, 'err');
    });
  }
}

function updateLogsTimeUI() {
  const badge = document.getElementById('logsTimeModeBadge');
  const btnRestore = document.getElementById('btnUseGlobalTime');
  const btnToggle = document.getElementById('btnToggleCustomTime');
  const row = document.getElementById('customTimeRow');
  const isOpen = row.classList.contains('is-open');

  if (useCustomTime) {
    const fromVal = document.getElementById('fFrom').value;
    const toVal = document.getElementById('fTo').value;
    badge.className = 'pill pill-info';
    badge.textContent = `自定义时间：${fromVal ? fromVal.replace('T', ' ') : '不限'} ~ ${toVal ? toVal.replace('T', ' ') : '现在'}`;
    btnRestore.style.display = 'inline-flex';
  } else {
    badge.className = 'pill pill-muted';
    badge.textContent = `跟随全局时间窗：${fmtHoursLong(curHours)}`;
    btnRestore.style.display = 'none';
  }
  btnToggle.textContent = isOpen ? '收起自定义时间 ▴' : '自定义时间 ▾';
}

function syncHoursUI() {
  document.querySelectorAll('#hoursSeg button').forEach(b => {
    b.classList.toggle('active', Number(b.getAttribute('data-hours')) === curHours);
  });
  updateLogsTimeUI();
}

function syncTriageUI() {
  document.querySelectorAll('#triageSeg button').forEach(b => {
    b.classList.toggle('active', b.getAttribute('data-triage') === curTriage);
  });
}

function triageLabel(mode) {
  if (mode === 'flagged') return '仅违规';
  if (mode === 'block') return '仅拦截';
  if (mode === 'direct') return '仅放行';
  return '';
}

function renderActiveFilterChips() {
  const box = document.getElementById('activeFilterChips');
  if (!box) return;
  const chips = [];
  const addChip = (key, label) => chips.push(`<span class="filter-chip">${esc(label)}<button type="button" data-clear-filter="${key}" aria-label="清除筛选">×</button></span>`);

  const email = document.getElementById('fEmail').value.trim();
  const uid = document.getElementById('fUid').value.trim();
  const node = document.getElementById('fNode').value.trim();
  const host = document.getElementById('fHost').value.trim();
  const fromVal = document.getElementById('fFrom').value;
  const toVal = document.getElementById('fTo').value;

  if (email) addChip('fEmail', `邮箱: ${email}`);
  if (uid) addChip('fUid', `UID: #${uid}`);
  if (node) addChip('fNode', `节点: #${node}`);
  if (host) addChip('fHost', `域名: ${host}`);
  if (curTriage !== 'all') addChip('triage', `视图: ${triageLabel(curTriage)}`);
  if (useCustomTime && (fromVal || toVal)) {
    addChip('timeRange', `自定义时间: ${fromVal ? fromVal.replace('T', ' ') : '不限'} ~ ${toVal ? toVal.replace('T', ' ') : '现在'}`);
  }

  if (chips.length) {
    box.innerHTML = `<span class="muted" style="font-size:11.5px;">已启用筛选：</span>` + chips.join('') + `<button type="button" class="btn btn-ghost btn-xs" id="btnClearChips">清空全部</button>`;
    box.classList.add('has-chips');
  } else {
    box.innerHTML = '';
    box.classList.remove('has-chips');
  }
}

function buildFilterQuery(page) {
  const p = new URLSearchParams();
  if (page) { p.set('page', page); p.set('page_size', pageSize); }
  const email = document.getElementById('fEmail').value.trim();
  const uid = document.getElementById('fUid').value.trim();
  const node = document.getElementById('fNode').value.trim();
  const host = document.getElementById('fHost').value.trim();
  if (email) p.set('email', email);
  if (uid) p.set('user_id', uid);
  if (node) p.set('node_id', node);
  if (host) p.set('host', host);

  if (curTriage === 'flagged') {
    p.set('flagged', '1');
  } else if (curTriage === 'block') {
    p.set('action', 'block');
  } else if (curTriage === 'direct') {
    p.set('action', 'direct');
  }

  if (useCustomTime) {
    const fromTs = parseDatetimeLocalUnix('fFrom');
    const toTs = parseDatetimeLocalUnix('fTo');
    if (fromTs > 0) p.set('from', String(fromTs));
    if (toTs > 0) p.set('to', String(toTs));
  } else {
    const sinceTs = Math.floor(Date.now() / 1000) - curHours * 3600;
    p.set('from', String(sinceTs));
  }
  return p.toString();
}

/* ---------------- 多节点集群 Bento 渲染 ---------------- */
function renderClusterNodes(nodes) {
  const card = document.getElementById('clusterCard');
  const grid = document.getElementById('clusterNodesGrid');
  const onlineBadge = document.getElementById('clusterOnlineBadge');
  const filterBadge = document.getElementById('clusterNodeFilterBadge');
  const clearBtn = document.getElementById('btnClearClusterNode');
  if (!card || !grid) return;

  if (!nodes || !nodes.length) {
    card.style.display = 'none';
    grid.innerHTML = '';
    return;
  }

  const onlineCnt = nodes.filter(n => n.status === 'online').length;
  onlineBadge.textContent = `${onlineCnt} / ${nodes.length} 在线`;
  onlineBadge.className = 'pill num ' + (onlineCnt > 0 ? 'pill-ok' : 'pill-warn');

  if (curNodeId > 0) {
    const matched = nodes.find(n => Number(n.node_id) === curNodeId);
    filterBadge.textContent = `当前聚焦: ${matched ? matched.node_name : ('Node #' + curNodeId)}`;
    filterBadge.style.display = 'inline-flex';
    clearBtn.style.display = 'inline-flex';
  } else {
    filterBadge.style.display = 'none';
    clearBtn.style.display = 'none';
  }

  const latestTag = lastUpgradeStatus?.latest_release?.ok ? String(lastUpgradeStatus.latest_release.tag_name || '') : '';
  grid.innerHTML = nodes.map(n => {
    const nid = Number(n.node_id) || 0;
    const isActive = curNodeId === nid;
    const dotCls = n.status === 'online' ? 'dot-live' : (n.status === 'idle' ? 'dot-amber' : 'dot-off');
    const ver = n.agent_version ? (n.agent_version.startsWith('v') ? n.agent_version : 'v' + n.agent_version) : '';
    const isOutdated = !!(ver && latestTag && ver !== latestTag);
    const protoTag = n.protocol || (n.server_type ? `${n.server_type}${n.port ? '/' + n.port : ''}` : '');
    const violRate = Number(n.violation_rate || 0);
    return `<button type="button" class="node-bento ${isActive ? 'is-active' : ''}" data-select-cluster-node="${nid}">
      <div class="node-bento-top">
        <div class="node-bento-name">
          <span class="dot ${dotCls}"></span>
          <span class="truncate">${esc(n.node_name || ('Node #' + nid))}</span>
          <span class="muted mono" style="font-size:11px; font-weight:400;">#${nid}</span>
        </div>
        <span class="muted num" style="font-size:11px; white-space:nowrap;">${esc(fmtAgo(n.last_seen_at))}</span>
      </div>
      <div class="node-bento-meta">
        ${protoTag ? `<span class="pill pill-muted mono" style="font-size:10.5px;">${esc(protoTag)}</span>` : ''}
        ${ver ? `<span class="pill ${isOutdated ? 'pill-warn' : 'pill-ok'} mono" style="font-size:10.5px;">${esc(ver)}${isOutdated ? ' ↑' : ''}</span>` : ''}
        ${n.upgrade_cap === 'enabled' ? '<span class="pill pill-ok" style="font-size:10px;">无感升级</span>' : ''}
      </div>
      <div class="node-bento-stats num">
        <div><span class="node-bento-stat-lbl">访问命中</span><strong>${fmtNum(n.total_hits)}</strong></div>
        <div><span class="node-bento-stat-lbl">活跃用户</span><strong>${fmtNum(n.active_users)}</strong></div>
        <div><span class="node-bento-stat-lbl">违规 / 占比</span><strong style="${Number(n.flagged_rows) > 0 ? 'color:hsl(var(--rose));' : ''}">${fmtNum(n.flagged_rows)} (${violRate.toFixed(1)}%)</strong></div>
      </div>
    </button>`;
  }).join('');
  card.style.display = 'block';
}

/* ---------------- 用户访问可视化画像 + Combobox + 快捷空状态 ---------------- */
const DONUT_COLORS = [
  'var(--donut-1)', 'var(--donut-2)', 'var(--donut-3)', 'var(--donut-4)',
  'var(--donut-5)', 'var(--donut-6)', 'var(--donut-7)', 'var(--donut-8)',
  'var(--donut-9)', 'var(--donut-10)', 'var(--donut-11)', 'var(--donut-12)',
];

function applyUaChartMode() {
  const grid = document.getElementById('uaVizGrid');
  const donutP = document.getElementById('uaDonutPanel');
  const barP = document.getElementById('uaBarPanel');
  if (!grid || !donutP || !barP) return;
  grid.classList.remove('mode-donut', 'mode-bar');
  if (uaChartMode === 'donut') {
    grid.classList.add('mode-donut');
    donutP.style.display = 'grid';
    barP.style.display = 'none';
  } else if (uaChartMode === 'bar') {
    grid.classList.add('mode-bar');
    donutP.style.display = 'none';
    barP.style.display = 'block';
  } else {
    donutP.style.display = 'grid';
    barP.style.display = 'block';
  }
  document.querySelectorAll('#uaChartModeSeg button').forEach(b => {
    b.classList.toggle('active', b.getAttribute('data-ua-mode') === uaChartMode);
  });
  document.querySelectorAll('#uaGroupBySeg button').forEach(b => {
    b.classList.toggle('active', b.getAttribute('data-ua-group') === uaGroupBy);
  });
}

function updateProfileTabBadge() {
  const badge = document.getElementById('tabBadgeProfile');
  if (!badge) return;
  if (uaSelectedUid > 0) {
    badge.textContent = '#' + uaSelectedUid;
    badge.style.display = 'inline-flex';
  } else {
    badge.style.display = 'none';
  }
}

function syncComboInputDisplay() {
  const inp = document.getElementById('uaComboInput');
  const clr = document.getElementById('uaComboClear');
  if (!inp || !clr) return;
  if (uaSelectedUid > 0) {
    const found = uaUsersCache.find(u => Number(u.user_id) === uaSelectedUid);
    const email = (lastUserProfile && lastUserProfile.user && Number(lastUserProfile.user.user_id) === uaSelectedUid && lastUserProfile.user.email)
      || (found && found.user_email)
      || '';
    inp.value = email ? `${email} (#${uaSelectedUid})` : `UID #${uaSelectedUid}`;
    clr.style.display = 'inline-flex';
  } else {
    clr.style.display = inp.value ? 'inline-flex' : 'none';
  }
}

function openCombo() {
  comboOpen = true;
  const wrap = document.getElementById('uaCombobox');
  const inp = document.getElementById('uaComboInput');
  if (wrap) wrap.classList.add('is-open');
  if (inp) inp.setAttribute('aria-expanded', 'true');
  renderComboOptions();
}

function closeCombo() {
  comboOpen = false;
  comboActiveIdx = -1;
  const wrap = document.getElementById('uaCombobox');
  const inp = document.getElementById('uaComboInput');
  if (wrap) wrap.classList.remove('is-open');
  if (inp) inp.setAttribute('aria-expanded', 'false');
}

function renderComboOptions() {
  const listEl = document.getElementById('uaComboList');
  const inp = document.getElementById('uaComboInput');
  if (!listEl || !inp) return;

  const rawKw = inp.value.trim();
  const kw = rawKw.toLowerCase();
  // 如果当前输入框显示的是已选用户的格式化标签，展示全部候选项便于快速切换
  const selectedMatch = uaUsersCache.find(u => Number(u.user_id) === uaSelectedUid);
  const selectedFormatted = selectedMatch
    ? `${selectedMatch.user_email || ('UID #' + uaSelectedUid)} (#${uaSelectedUid})`.toLowerCase()
    : (uaSelectedUid > 0 ? `uid #${uaSelectedUid}` : '');
  const effectiveKw = (kw && kw === selectedFormatted) ? '' : kw;

  const filtered = (uaUsersCache || []).filter(u => {
    if (!effectiveKw) return true;
    const email = String(u.user_email || '').toLowerCase();
    return email.includes(effectiveKw) || String(u.user_id).includes(effectiveKw);
  });

  comboItems = filtered.slice(0, 50).map(u => ({
    uid: Number(u.user_id) || 0,
    email: u.user_email || '',
    total_hits: Number(u.total_hits || 0),
    distinct_hosts: Number(u.distinct_hosts || 0),
    flagged_rows: Number(u.flagged_rows || 0),
    isDirect: false,
  }));

  // 支持直接输入不在活跃 Top100 中的纯数字 UID
  if (/^\d+$/.test(effectiveKw)) {
    const directUid = Number(effectiveKw);
    if (directUid > 0 && !comboItems.some(item => item.uid === directUid)) {
      comboItems.push({
        uid: directUid,
        email: '',
        total_hits: 0,
        distinct_hosts: 0,
        flagged_rows: 0,
        isDirect: true,
      });
    }
  }

  if (comboActiveIdx >= comboItems.length) comboActiveIdx = comboItems.length - 1;
  if (comboActiveIdx < 0 && comboItems.length > 0) comboActiveIdx = 0;

  if (!comboItems.length) {
    listEl.innerHTML = '<div class="combo-empty">没有匹配的活跃用户，可直接输入纯数字 UID 按回车查询</div>';
    return;
  }

  listEl.innerHTML = comboItems.map((item, idx) => {
    const isAct = idx === comboActiveIdx;
    const isSel = item.uid === uaSelectedUid;
    if (item.isDirect) {
      return `<button type="button" role="option" aria-selected="${isSel ? 'true' : 'false'}" class="combo-item ${isAct ? 'is-active' : ''}" data-combo-uid="${item.uid}" data-combo-idx="${idx}">
        <span class="combo-item-main">
          <span class="pill pill-info">直接查询</span>
          <strong>UID #${item.uid}</strong>
        </span>
        <span class="combo-item-meta">回车加载画像</span>
      </button>`;
    }
    return `<button type="button" role="option" aria-selected="${isSel ? 'true' : 'false'}" class="combo-item ${isAct ? 'is-active' : ''} ${isSel ? 'is-selected' : ''}" data-combo-uid="${item.uid}" data-combo-idx="${idx}">
      <span class="combo-item-main">
        <span class="truncate">${esc(item.email || ('UID #' + item.uid))}</span>
        <span class="muted mono" style="font-size:11px;">#${item.uid}</span>
        ${item.flagged_rows > 0 ? `<span class="pill pill-danger num" style="font-size:10px;">违规 ${fmtNum(item.flagged_rows)}</span>` : ''}
      </span>
      <span class="combo-item-meta num">
        <span>${fmtNum(item.total_hits)} 次</span>
        <span>·</span>
        <span>${fmtNum(item.distinct_hosts)} 域</span>
      </span>
    </button>`;
  }).join('');
}

function keepComboItemVisible(idx) {
  const listEl = document.getElementById('uaComboList');
  if (!listEl || idx < 0) return;
  const item = listEl.querySelector(`[data-combo-idx="${idx}"]`);
  if (!item) return;
  const top = item.offsetTop;
  const bottom = top + item.offsetHeight;
  if (top < listEl.scrollTop) {
    listEl.scrollTop = top - 4;
  } else if (bottom > listEl.scrollTop + listEl.clientHeight) {
    listEl.scrollTop = bottom - listEl.clientHeight + 4;
  }
}

function renderProfileEmptyState(customTitle, customDesc, showResetBtn = false) {
  const titleEl = document.getElementById('uaEmptyTitle');
  const descEl = document.getElementById('uaEmptyDesc');
  const resetWrap = document.getElementById('uaEmptyActionWrap');
  const picksEl = document.getElementById('uaQuickPicks');
  if (!picksEl) return;

  if (titleEl) titleEl.textContent = customTitle || '选择一位用户开始画像分析';
  if (descEl) descEl.textContent = customDesc || '在上方搜索框输入邮箱或 UID，或直接点选下方高危违规与高频活跃用户一键加载画像。';
  if (resetWrap) resetWrap.style.display = showResetBtn ? 'block' : 'none';

  const flaggedTop = ((lastStatsData && lastStatsData.top_flagged_users) || []).slice(0, 5);
  const activeTop = (uaUsersCache || []).slice(0, 5);

  const flaggedHtml = flaggedTop.length
    ? flaggedTop.map(u => {
        const uid = Number(u.user_id) || 0;
        return `<button type="button" class="quick-user-chip is-risk" data-quick-profile-uid="${uid}">
          <span class="truncate" style="max-width:200px; font-weight:500;">${esc(u.user_email || ('UID #' + uid))}</span>
          <span class="muted mono" style="font-size:11px;">#${uid}</span>
          <span class="pill pill-danger num" style="font-size:10px;">${fmtNum(u.flagged_records)} 违规</span>
        </button>`;
      }).join('')
    : '<span class="muted" style="font-size:12px;">当前周期暂无违规命中用户</span>';

  const activeHtml = activeTop.length
    ? activeTop.map(u => {
        const uid = Number(u.user_id) || 0;
        return `<button type="button" class="quick-user-chip" data-quick-profile-uid="${uid}">
          <span class="truncate" style="max-width:200px; font-weight:500;">${esc(u.user_email || ('UID #' + uid))}</span>
          <span class="muted mono" style="font-size:11px;">#${uid}</span>
          <span class="pill pill-muted num" style="font-size:10px;">${fmtNum(u.total_hits)} 次</span>
        </button>`;
      }).join('')
    : '<span class="muted" style="font-size:12px;">当前周期暂无活跃用户数据</span>';

  picksEl.innerHTML = `
    <div class="quick-picks-box">
      <div class="quick-picks-title">
        <span style="color:hsl(var(--rose));">高危违规 Top 5</span>
        <span class="muted" style="font-size:11px; font-weight:400;">点击一键分析</span>
      </div>
      <div class="quick-chips">${flaggedHtml}</div>
    </div>
    <div class="quick-picks-box">
      <div class="quick-picks-title">
        <span>高频活跃 Top 5</span>
        <span class="muted" style="font-size:11px; font-weight:400;">点击一键分析</span>
      </div>
      <div class="quick-chips">${activeHtml}</div>
    </div>
  `;
}

function clearProfileSelection() {
  uaSelectedUid = 0;
  lastUserProfile = null;
  document.getElementById('uaComboInput').value = '';
  document.getElementById('uaComboClear').style.display = 'none';
  document.getElementById('uaSelectedBadge').style.display = 'none';
  document.getElementById('btnUaDrillLogs').style.display = 'none';
  document.getElementById('uaContent').style.display = 'none';
  document.getElementById('uaEmptyState').style.display = 'block';
  updateProfileTabBadge();
  renderProfileEmptyState();
  syncStateToUrl();
}

async function loadActiveUsers() {
  const qs = `?hours=${curHours}${curNodeId > 0 ? '&node_id=' + curNodeId : ''}&limit=100`;
  const res = await apiGet('/users' + qs);
  uaUsersCache = res.data || [];
  if (comboOpen) renderComboOptions();
  if (uaSelectedUid > 0) {
    await loadUserProfile(uaSelectedUid);
  } else {
    renderProfileEmptyState();
  }
}

async function loadUserProfile(uid) {
  const targetUid = Number(uid) || 0;
  if (targetUid <= 0) return;
  uaSelectedUid = targetUid;
  closeCombo();
  updateProfileTabBadge();
  syncComboInputDisplay();
  syncStateToUrl();

  const qs = `?user_id=${targetUid}&hours=${curHours}&group_by=${encodeURIComponent(uaGroupBy)}${curNodeId > 0 ? '&node_id=' + curNodeId : ''}`;
  const res = await apiGet('/user-profile' + qs);
  const data = res.data || null;
  lastUserProfile = data;
  syncComboInputDisplay();
  renderUserProfileCharts(data);
}

function renderUserProfileCharts(d) {
  const emptyEl = document.getElementById('uaEmptyState');
  const contentEl = document.getElementById('uaContent');
  const badge = document.getElementById('uaSelectedBadge');
  const drillBtn = document.getElementById('btnUaDrillLogs');

  if (!d || !d.summary || Number(d.summary.total_hits || 0) === 0) {
    emptyEl.style.display = 'block';
    contentEl.style.display = 'none';
    if (d && d.user) {
      const label = d.user.email || ('UID #' + d.user.user_id);
      renderProfileEmptyState(
        `用户 ${label} 暂无画像数据`,
        `在当前统计窗口（${fmtHoursLong(curHours)}${curNodeId > 0 ? ' · 节点 #' + curNodeId : ''}）内未检索到该用户的访问记录，可切换顶部时间窗或点选下方其他活跃用户。`,
        true
      );
      if (badge) {
        badge.textContent = `${label} (#${d.user.user_id})`;
        badge.style.display = 'inline-flex';
      }
      if (drillBtn) drillBtn.style.display = 'inline-flex';
    } else {
      renderProfileEmptyState();
      if (badge) badge.style.display = 'none';
      if (drillBtn) drillBtn.style.display = 'none';
    }
    return;
  }

  emptyEl.style.display = 'none';
  contentEl.style.display = 'block';
  if (badge) {
    badge.textContent = `${d.user.email || ('UID #' + d.user.user_id)} (#${d.user.user_id})`;
    badge.style.display = 'inline-flex';
  }
  if (drillBtn) drillBtn.style.display = 'inline-flex';

  const s = d.summary;
  document.getElementById('uaKpiHits').textContent = fmtNum(s.total_hits);
  document.getElementById('uaKpiHosts').textContent = uaGroupBy === 'root_domain'
    ? `${fmtNum(s.distinct_groups)} 域 / ${fmtNum(s.distinct_hosts)} 主机`
    : fmtNum(s.distinct_hosts);
  document.getElementById('uaKpiNodes').textContent = fmtNum(s.active_nodes);
  const riskEl = document.getElementById('uaKpiRisk');
  riskEl.textContent = `${fmtNum(s.flagged_rows)} / ${fmtNum(s.blocked_rows)}`;
  riskEl.style.color = (Number(s.flagged_rows) > 0) ? 'hsl(var(--rose))' : '';

  const slices = (d.top_hosts || []).map((item, idx) => ({
    host: item.host,
    hits: Number(item.hits || 0),
    share_pct: Number(item.share_pct || 0),
    is_flagged: !!item.is_flagged,
    blocked_hits: Number(item.blocked_hits || 0),
    sub_hosts: Number(item.sub_hosts || 1),
    color: DONUT_COLORS[idx % DONUT_COLORS.length],
    isOther: false,
  }));
  if (d.other && Number(d.other.hits || 0) > 0) {
    slices.push({
      host: d.other.host,
      hits: Number(d.other.hits || 0),
      share_pct: Number(d.other.share_pct || 0),
      is_flagged: false,
      blocked_hits: 0,
      sub_hosts: Number(d.other.count || 0),
      color: 'var(--donut-other)',
      isOther: true,
    });
  }

  renderUserDonut(slices, Number(s.total_hits || 0));
  renderUserBar(d.top_hosts || [], slices);
  applyUaChartMode();

  const nd = d.node_distribution || [];
  document.getElementById('uaNodePills').innerHTML = '<span class="muted" style="font-size:11.5px;">活跃节点：</span>' + (
    nd.length
      ? nd.map(n => `<button type="button" class="pill pill-muted pill-btn" data-select-cluster-node="${Number(n.node_id)}">${esc(n.node_name || ('Node #' + n.node_id))} · <strong class="num">${fmtNum(n.hits)}</strong></button>`).join('')
      : '<span class="muted">-</span>'
  );
  const ips = d.recent_ips || [];
  document.getElementById('uaIpPills').innerHTML = '<span class="muted" style="font-size:11.5px;">源 IP (/64)：</span>' + (
    ips.length
      ? ips.slice(0, 6).map(ip => `<span class="pill pill-muted mono" style="font-size:11px;">${esc(ip.src_ip)} (${fmtNum(ip.hits)})</span>`).join('')
      : '<span class="muted">-</span>'
  );
}

function renderUserDonut(slices, totalHits) {
  const svg = document.getElementById('uaDonutSvg');
  const legend = document.getElementById('uaDonutLegend');
  if (!svg || !legend) return;

  const cx = 110, cy = 110, r = 78, sw = 24;
  const circ = 2 * Math.PI * r;
  const rawLens = slices.map(sl => (totalHits > 0 && sl.hits > 0) ? (sl.hits / totalHits) * circ : 0);
  const minSlice = slices.length > 1 ? 3 : 0;
  const clamped = rawLens.map(l => (l > 0 ? Math.max(minSlice, l) : 0));
  const clampedSum = clamped.reduce((a, b) => a + b, 0);
  const lens = (clampedSum > circ && clampedSum > 0)
    ? clamped.map(l => (l / clampedSum) * circ)
    : clamped;

  let offset = 0;
  let slicesHtml = '';
  slices.forEach((sl, idx) => {
    const len = lens[idx] || 0;
    if (len <= 0) return;
    const gap = slices.length > 1 ? Math.min(2.0, len * 0.25) : 0;
    const dashLen = Math.max(0.8, len - gap);
    slicesHtml += `<circle class="donut-arc" data-slice-idx="${idx}" cx="${cx}" cy="${cy}" r="${r}" fill="none"
      stroke="${sl.color}" stroke-width="${sw}"
      stroke-dasharray="${dashLen.toFixed(2)} ${(circ - dashLen).toFixed(2)}"
      stroke-dashoffset="${(-offset).toFixed(2)}"/>`;
    offset += len;
  });

  // 在独立 <g> 上执行 -90° 旋转，子圆弧不设置任何 CSS transform / transform-origin，杜绝跨浏览器坐标偏移
  svg.innerHTML = `
    <circle cx="${cx}" cy="${cy}" r="${r}" fill="none" stroke="hsl(var(--muted))" stroke-width="${sw}"/>
    <g transform="rotate(-90 ${cx} ${cy})">${slicesHtml}</g>
    <text id="uaDonutCenterVal" x="${cx}" y="${cy - 4}" text-anchor="middle" fill="hsl(var(--foreground))" font-size="22" font-weight="700" class="num">${esc(fmtNum(totalHits))}</text>
    <text id="uaDonutCenterSub" x="${cx}" y="${cy + 15}" text-anchor="middle" fill="hsl(var(--muted-foreground))" font-size="11.5">总访问命中</text>
    <text id="uaDonutCenterHost" x="${cx}" y="${cy + 32}" text-anchor="middle" fill="hsl(var(--muted-foreground))" font-size="10"></text>
  `;

  legend.innerHTML = slices.map((sl, idx) => {
    const clickAttr = sl.isOther ? '' : `data-ua-drill-host="${esc(sl.host)}"`;
    const blkBtn = sl.isOther ? '' : (
      isHostBlocked(sl.host)
        ? '<span class="pill pill-warn" style="font-size:10px;">已封禁</span>'
        : `<button type="button" class="btn btn-danger-outline btn-xs" data-block-host="${esc(sl.host)}">封禁</button>`
    );
    return `<div class="donut-leg-row" data-slice-idx="${idx}" ${clickAttr}>
      <span class="donut-swatch" style="background:${sl.color};"></span>
      <span class="mono truncate" title="${esc(sl.host)}">${esc(sl.host)}${sl.is_flagged ? ' ⚠' : ''}</span>
      <span class="num muted" style="white-space:nowrap;">${sl.share_pct.toFixed(1)}% (${fmtNum(sl.hits)})</span>
      ${blkBtn}
    </div>`;
  }).join('');

  const setHot = (idx) => {
    const cVal = svg.getElementById('uaDonutCenterVal');
    const cSub = svg.getElementById('uaDonutCenterSub');
    const cHost = svg.getElementById('uaDonutCenterHost');
    svg.querySelectorAll('.donut-arc').forEach(a => {
      const ai = Number(a.getAttribute('data-slice-idx'));
      a.classList.toggle('is-hot', idx !== null && ai === idx);
      a.classList.toggle('is-dim', idx !== null && ai !== idx);
    });
    legend.querySelectorAll('.donut-leg-row').forEach(rEl => {
      const ri = Number(rEl.getAttribute('data-slice-idx'));
      rEl.classList.toggle('is-hot', idx !== null && ri === idx);
    });
    document.querySelectorAll('#uaBarList .hbar-row').forEach(bEl => {
      const bi = Number(bEl.getAttribute('data-slice-idx'));
      bEl.classList.toggle('is-hot', idx !== null && bi === idx);
    });
    if (idx === null || !slices[idx]) {
      if (cVal) cVal.textContent = fmtNum(totalHits);
      if (cSub) cSub.textContent = '总访问命中';
      if (cHost) cHost.textContent = '';
    } else {
      const sl = slices[idx];
      if (cVal) cVal.textContent = sl.share_pct.toFixed(1) + '%';
      if (cSub) cSub.textContent = `${fmtNum(sl.hits)} 次命中`;
      if (cHost) cHost.textContent = sl.host.length > 16 ? sl.host.slice(0, 15) + '…' : sl.host;
    }
  };

  svg.querySelectorAll('.donut-arc').forEach(arc => {
    const idx = Number(arc.getAttribute('data-slice-idx'));
    arc.addEventListener('mouseenter', () => setHot(idx));
    arc.addEventListener('mouseleave', () => setHot(null));
    arc.addEventListener('click', () => {
      const sl = slices[idx];
      if (sl && !sl.isOther) {
        const userLabel = lastUserProfile?.user?.email || ('UID #' + uaSelectedUid);
        drillToLogs({
          uid: uaSelectedUid,
          host: sl.host,
          triage: 'all',
          sourceTab: 'profile',
          sourceLabel: `用户画像 · ${userLabel} · ${sl.host}`,
          clearOthers: true,
        });
      }
    });
  });
  legend.querySelectorAll('.donut-leg-row').forEach(row => {
    const idx = Number(row.getAttribute('data-slice-idx'));
    row.addEventListener('mouseenter', () => setHot(idx));
    row.addEventListener('mouseleave', () => setHot(null));
  });
  svg._setHot = setHot;
}

function renderUserBar(topHosts, slices) {
  const listEl = document.getElementById('uaBarList');
  if (!listEl) return;
  if (!topHosts.length) {
    listEl.innerHTML = '<div class="empty-state" style="padding:18px;">暂无域名排行</div>';
    return;
  }
  const maxHits = topHosts.reduce((m, x) => Math.max(m, Number(x.hits || 0)), 1);
  listEl.innerHTML = topHosts.map((h, i) => {
    const hits = Number(h.hits || 0);
    const pctW = Math.max(3, Math.round((hits / maxHits) * 100));
    const color = slices[i] ? slices[i].color : 'hsl(var(--chart-total))';
    const alreadyInRules = isHostBlocked(h.host);
    const btn = alreadyInRules
      ? '<button type="button" class="pill pill-warn pill-btn" data-open-rules="1">已封禁</button>'
      : `<button type="button" class="btn btn-danger-outline btn-xs" data-block-host="${esc(h.host)}">封禁</button>`;
    return `<div class="hbar-row" data-slice-idx="${i}">
      <div class="hbar-head">
        <div style="display:flex; align-items:center; gap:6px; min-width:0;">
          <span class="rank-idx num">${i + 1}</span>
          <span class="clickable mono truncate" data-ua-drill-host="${esc(h.host)}" title="${esc(h.host)}">${esc(h.host)}</span>
          ${h.is_flagged ? '<span class="pill pill-danger">违规</span>' : ''}
          ${Number(h.blocked_hits) > 0 ? '<span class="pill pill-warn">拦截</span>' : ''}
        </div>
        <div style="display:flex; align-items:center; gap:8px; white-space:nowrap;" class="num">
          <span class="muted">${Number(h.share_pct || 0).toFixed(1)}%</span>
          <strong>${fmtNum(hits)} 次</strong>
          ${btn}
        </div>
      </div>
      <div class="hbar-track"><div class="hbar-fill" style="width:${pctW}%; background:${color};"></div></div>
    </div>`;
  }).join('');

  const svg = document.getElementById('uaDonutSvg');
  listEl.querySelectorAll('.hbar-row').forEach(row => {
    const idx = Number(row.getAttribute('data-slice-idx'));
    row.addEventListener('mouseenter', () => { if (svg && svg._setHot) svg._setHot(idx); });
    row.addEventListener('mouseleave', () => { if (svg && svg._setHot) svg._setHot(null); });
  });
}

/* ---------------- 版本与一键升级中心 ---------------- */
async function loadUpgradeStatus(forceRefresh = false) {
  const res = await apiGet('/upgrade-status' + (forceRefresh ? '?refresh=1' : ''));
  const d = res.data || {};
  lastUpgradeStatus = d;

  const pluginVer = d.plugin_version || '1.5.0';
  document.getElementById('pluginVerPill').textContent = 'v' + pluginVer;
  document.getElementById('upgCurPluginVer').textContent = `插件当前 v${pluginVer}`;

  const rel = d.latest_release || {};
  const latestEl = document.getElementById('upgLatestTag');
  const dot = document.getElementById('upgradeDot');
  const dotTop = document.getElementById('upgradeDotTop');
  const targetInput = document.getElementById('upgTargetVerInput');
  const link = document.getElementById('upgReleaseLink');

  if (rel.ok && rel.tag_name) {
    latestEl.textContent = `最新 Velum Release ${rel.tag_name}`;
    latestEl.className = 'pill pill-ok num';
    if (link && rel.html_url) link.href = rel.html_url;
    if (targetInput && !targetInput.value) targetInput.value = rel.tag_name;
    const anyOutdated = (d.nodes || []).some(n => {
      const nv = n.agent_version ? (n.agent_version.startsWith('v') ? n.agent_version : 'v' + n.agent_version) : '';
      return nv && nv !== rel.tag_name;
    });
    if (dot) dot.className = 'dot ' + (anyOutdated ? 'dot-amber' : 'dot-live');
    if (dotTop) {
      dotTop.className = 'dot ' + (anyOutdated ? 'dot-amber' : 'dot-live');
      dotTop.style.display = anyOutdated ? 'inline-block' : 'none';
    }
  } else {
    latestEl.textContent = rel.error ? `检查失败: ${rel.error}` : '未获取到最新 Release';
    latestEl.className = 'pill pill-warn';
    if (dot) dot.className = 'dot dot-off';
    if (dotTop) dotTop.style.display = 'none';
  }

  const hintEl = document.getElementById('upgPluginHint');
  if (!d.plugin_writable || !d.zip_supported) {
    hintEl.textContent = !d.zip_supported
      ? '提示：当前 PHP 未启用 zip 扩展，点击一键升级将给出离线命令与下载链接。'
      : '提示：当前插件目录为只读权限（如容器挂载），点击一键升级将给出手动更新命令与下载链接。';
  } else {
    hintEl.textContent = '目录可写且 ZipArchive 就绪：点击「一键升级面板插件」将自动验证 SHA256SUMS.txt、备份旧版并原地升级。';
  }

  const desiredBadge = document.getElementById('upgDesiredBadge');
  if (d.desired_node_version) {
    desiredBadge.textContent = `已下发目标: ${d.desired_node_version}`;
    desiredBadge.style.display = 'inline-flex';
  } else {
    desiredBadge.style.display = 'none';
  }

  const tbody = document.getElementById('upgNodesBody');
  const nodes = d.nodes || [];
  tbody.innerHTML = nodes.length
    ? nodes.map(n => {
        const ver = n.agent_version ? (n.agent_version.startsWith('v') ? n.agent_version : 'v' + n.agent_version) : '旧版 / 未知';
        const capHtml = n.upgrade_cap === 'enabled'
          ? '<span class="pill pill-ok">已开启</span>'
          : '<span class="pill pill-muted">未开启</span>';
        const stHtml = n.status === 'online'
          ? '<span class="pill pill-ok">在线</span>'
          : (n.status === 'idle' ? '<span class="pill pill-warn">空闲</span>' : '<span class="pill pill-muted">离线</span>');
        return `<tr>
          <td><strong>${esc(n.node_name)}</strong> <span class="muted mono">#${Number(n.node_id)}</span></td>
          <td class="mono">${esc(ver)}</td>
          <td class="mono" style="font-size:11.5px;">${esc([n.kernel, n.protocol].filter(Boolean).join(' · ') || '-')}</td>
          <td>${capHtml}</td>
          <td>${stHtml} <span class="muted" style="font-size:11px;">${esc(fmtAgo(n.last_seen_at))}</span></td>
        </tr>`;
      }).join('')
    : '<tr><td colspan="5" class="empty-state" style="padding:16px;">暂无节点心跳数据（节点升级到 v0.4.0+ 后自动上报版本与内核信息）</td></tr>';

  const ch = d.alert_channels || {};
  document.getElementById('upgAlertStatus').textContent =
    `Telegram: ${ch.telegram ? '已开启' : '未开启'} · Webhook: ${ch.webhook_configured ? ('已配置 (' + ch.webhook_type + ')') : '未配置'}`;

  if (lastStatsData && lastStatsData.nodes) {
    renderClusterNodes(lastStatsData.nodes);
  }
}

function openUpgradeModal() {
  closeAllDropdowns();
  document.getElementById('upgradeModal').classList.add('open');
  document.getElementById('upgPluginFallback').style.display = 'none';
  loadUpgradeStatus(false).catch(e => { if (e.message !== 'unauthorized') toast('获取版本信息失败: ' + e.message, 'err'); });
}

/* ---------------- 异常预警与排行榜渲染 ---------------- */
function applyAnomalyCollapsedUI() {
  let collapsed = false;
  try { collapsed = localStorage.getItem(ANOMALY_COLLAPSE_KEY) === '1'; } catch {}
  const body = document.getElementById('anomalyBody');
  const btn = document.getElementById('btnToggleAnomaly');
  if (body) body.style.display = collapsed ? 'none' : 'block';
  if (btn) btn.textContent = collapsed ? '展开' : '收起';
}

function renderAnomalyAlerts(alerts) {
  const card = document.getElementById('anomalyCard');
  const list = document.getElementById('anomalyList');
  const badge = document.getElementById('anomalyCountBadge');
  const tabBadge = document.getElementById('tabBadgeAnomaly');

  if (!alerts || !alerts.length) {
    card.style.display = 'none';
    list.innerHTML = '';
    if (tabBadge) tabBadge.style.display = 'none';
    return;
  }
  badge.textContent = `${alerts.length} 名异常用户`;
  if (tabBadge) {
    tabBadge.textContent = String(alerts.length);
    tabBadge.style.display = 'inline-flex';
  }
  list.innerHTML = alerts.map(a => {
    const uid = Number(a.user_id) || 0;
    const isHigh = a.severity === 'high';
    const userDisplay = a.user_email || ('UID #' + uid);
    const reasonsHtml = (a.reasons || []).map(r => `<span class="pill ${isHigh ? 'pill-danger' : 'pill-warn'}">${esc(r)}</span>`).join('');
    return `<div class="anomaly-item">
      <div class="anomaly-left">
        <span class="pill ${isHigh ? 'pill-danger' : 'pill-warn'}">${isHigh ? '高危' : '关注'}</span>
        <strong class="clickable" data-drill-uid="${uid}" data-drill-label="异常预警 · ${esc(userDisplay)}">${esc(userDisplay)}</strong>
        <span class="muted mono" style="font-size:11.5px;">#${uid}</span>
        ${reasonsHtml}
      </div>
      <div style="display:flex; gap:6px;">
        <button type="button" class="btn btn-outline btn-xs" data-profile-uid="${uid}" data-profile-source="异常行为预警">画像</button>
        <button type="button" class="btn btn-outline btn-xs" data-drill-uid="${uid}" data-drill-label="异常预警 · ${esc(userDisplay)}">查明细</button>
      </div>
    </div>`;
  }).join('');
  applyAnomalyCollapsedUI();
  card.style.display = 'block';
}

function renderTopHosts(th) {
  const maxHostHits = th.reduce((m, h) => Math.max(m, Number(h.total_hits || 0)), 1);
  document.getElementById('topHostsList').innerHTML = th.length
    ? th.map((h, i) => {
        const total = Number(h.total_hits) || 0;
        const pct = Math.max(4, Math.round((total / maxHostHits) * 100));
        const isFlagged = !!Number(h.is_flagged);
        const hasBlocked = !!Number(h.has_blocked);
        const alreadyInRules = isHostBlocked(h.target_host);
        const barCls = isFlagged ? '' : (hasBlocked ? ' is-blocked' : '');
        const actionBtn = alreadyInRules
          ? `<button type="button" class="pill pill-warn pill-btn" data-open-rules="1" title="已加入主动拦截规则，点击管理">已封禁</button>`
          : `<button type="button" class="btn btn-danger-outline btn-xs" data-block-host="${esc(h.target_host)}" title="一键下发节点主动拦截">封禁</button>`;
        return `<div class="rank-item ${isFlagged ? 'is-flagged' : ''}">
          <div class="rank-main">
            <span class="rank-idx num">${i + 1}</span>
            <span class="clickable mono truncate" style="font-size:12.5px;" data-drill-host="${esc(h.target_host)}">${esc(h.target_host)}</span>
            <button type="button" class="copy-btn" data-copy="${esc(h.target_host)}" title="复制域名">${COPY_ICON_SVG}</button>
            ${isFlagged ? '<span class="pill pill-danger">违规</span>' : ''}
            ${hasBlocked && !alreadyInRules ? '<span class="pill pill-warn">曾拦截</span>' : ''}
          </div>
          <div class="rank-meta num">
            <span>${fmtNum(h.user_count)} 人</span>
            <strong>${fmtNum(total)} 次</strong>
            ${actionBtn}
          </div>
          <div class="rank-bar-track"><div class="rank-bar-fill${barCls}" style="width:${pct}%;"></div></div>
        </div>`;
      }).join('')
    : '<div class="empty-state">周期内暂无访问域名记录</div>';
}

async function loadStats(forceFresh = false) {
  const qs = `?hours=${curHours}${curNodeId > 0 ? '&node_id=' + curNodeId : ''}${forceFresh ? '&nocache=1' : ''}`;
  const res = await apiGet('/stats' + qs);
  const d = res.data || {};
  lastStatsData = d;
  const s = d.summary || {};

  if (d.plugin_version) {
    document.getElementById('pluginVerPill').textContent = 'v' + d.plugin_version;
  }

  const rows = Number(s.total_rows || 0);
  const hits = Number(s.total_hits || 0);
  const users = Number(s.active_users || 0);
  const flagged = Number(s.flagged_rows || 0);
  const blocked = Number(s.blocked_rows || 0);
  const blockRuleCount = Number(d.active_block_rules || 0);

  document.getElementById('kpiRows').textContent = fmtNum(rows);
  document.getElementById('kpiRowsSub').textContent = `${fmtHoursLong(curHours)}入库行数${curNodeId > 0 ? ' (节点 #' + curNodeId + ')' : ''}`;
  document.getElementById('kpiHits').textContent = fmtNum(hits);
  document.getElementById('kpiUsers').textContent = fmtNum(users);
  document.getElementById('kpiFlagged').textContent = fmtNum(flagged);
  document.getElementById('kpiBlocked').textContent = fmtNum(blocked);

  const flaggedPct = rows > 0 ? Math.min(100, (flagged / rows) * 100) : 0;
  const blockedPct = rows > 0 ? Math.min(100, (blocked / rows) * 100) : 0;
  document.getElementById('kpiFlaggedCard').classList.toggle('is-danger', flagged > 0);
  document.getElementById('kpiBlockedCard').classList.toggle('is-warn', blocked > 0);
  document.getElementById('kpiFlaggedSub').textContent = rows > 0 ? `占聚合记录 ${flaggedPct.toFixed(1)}%` : '命中 violation_rules 的记录';
  document.getElementById('kpiBlockedSub').textContent = rows > 0 ? `占聚合记录 ${blockedPct.toFixed(1)}%` : '路由 action=block 阻断';
  document.getElementById('kpiFlaggedBar').style.width = `${flagged > 0 ? Math.max(4, flaggedPct) : 0}%`;
  document.getElementById('kpiBlockedBar').style.width = `${blocked > 0 ? Math.max(4, blockedPct) : 0}%`;

  updateBlockRulesBadge(blockRuleCount);
  renderAnomalyAlerts(d.anomaly_alerts || []);
  updateGlobalNodeBadges();

  const bucketSec = Number(d.bucket_seconds || 3600);
  const granLabel = bucketSec <= 900 ? '每 15 分钟' : (bucketSec <= 3600 ? '每小时' : '每 6 小时');
  document.getElementById('chartSubtitle').textContent = `${granLabel}分桶聚合 · 共 ${(d.timeline || []).length} 个时间片（点击 KPI 卡可聚焦系列，点击图例可开关指标）`;
  renderTrendChart(d.timeline || []);

  // Top 违规用户
  const fu = d.top_flagged_users || [];
  const maxFlaggedRec = fu.reduce((m, u) => Math.max(m, Number(u.flagged_records || 0)), 1);
  document.getElementById('topFlaggedList').innerHTML = fu.length
    ? fu.map((u, i) => {
        const uid = Number(u.user_id) || 0;
        const recs = Number(u.flagged_records) || 0;
        const pct = Math.max(4, Math.round((recs / maxFlaggedRec) * 100));
        const userDisplay = u.user_email || ('UID #' + uid);
        return `<div class="rank-item is-flagged">
          <div class="rank-main">
            <span class="rank-idx num">${i + 1}</span>
            <span class="clickable truncate" data-drill-uid="${uid}" data-drill-triage="flagged" data-drill-label="违规排行 · ${esc(userDisplay)}">${esc(userDisplay)}</span>
            <span class="muted mono" style="font-size:11px;">#${uid}</span>
            ${Number(u.node_count) >= 2 ? `<span class="pill pill-warn">跨 ${Number(u.node_count)} 节点</span>` : ''}
          </div>
          <div class="rank-meta num">
            <span class="pill pill-danger">${fmtNum(recs)} 条违规</span>
            <span>${fmtNum(u.flagged_hits)} 次</span>
            <button type="button" class="btn btn-outline btn-xs" data-profile-uid="${uid}" data-profile-source="违规用户排行">画像</button>
          </div>
          <div class="rank-bar-track"><div class="rank-bar-fill" style="width:${pct}%;"></div></div>
        </div>`;
      }).join('')
    : '<div class="empty-state">周期内暂无违规命中用户</div>';

  renderTopHosts(d.top_hosts || []);
  if (!uaSelectedUid) renderProfileEmptyState();
}

/* ---------------- 访问明细表格 ---------------- */
function renderLogsSkeleton() {
  const rows = [];
  for (let i = 0; i < 6; i++) {
    rows.push(`<tr>
      <td><div class="skel" style="width:86px;"></div></td>
      <td><div class="skel" style="width:140px;"></div></td>
      <td><div class="skel" style="width:72px;"></div></td>
      <td><div class="skel" style="width:96px;"></div></td>
      <td><div class="skel" style="width:170px;"></div></td>
      <td><div class="skel" style="width:86px;"></div></td>
      <td><div class="skel" style="width:36px;"></div></td>
      <td><div class="skel" style="width:68px;"></div></td>
      <td><div class="skel" style="width:48px; margin-left:auto;"></div></td>
    </tr>`);
  }
  document.getElementById('logsBody').innerHTML = rows.join('');
}

function renderLogsRows(list) {
  document.getElementById('logsBody').innerHTML = list.length
    ? list.map(r => {
        const uid = Number(r.user_id) || 0;
        const isBlock = r.action === 'block';
        const isFlag = !!r.is_flagged;
        const ts = Number(r.last_seen_at || r.created_at || 0);
        const exactTime = fmtTime(ts);
        const relTime = fmtRelativeTime(ts);
        const alreadyInRules = isHostBlocked(r.target_host);
        const disposeBtn = alreadyInRules
          ? `<button type="button" class="pill pill-warn pill-btn" data-open-rules="1" title="已在主动拦截列表">已封禁</button>`
          : `<button type="button" class="btn btn-danger-outline btn-xs" data-block-host="${esc(r.target_host)}" title="将该域名加入节点主动拦截">封禁</button>`;
        return `<tr class="${isFlag ? 'row-flagged' : ''}">
          <td class="num" style="white-space:nowrap; font-size:12.5px;">
            <span class="time-rel" title="${esc(exactTime)}">${esc(relTime)}</span>
          </td>
          <td>
            <span class="cell-inline">
              <span class="clickable" data-filter-uid="${uid}">${esc(r.user_email || ('UID #' + uid))}</span>
              <span class="muted mono" style="font-size:11px;">#${uid}</span>
              <button type="button" class="btn btn-ghost btn-xs" style="height:20px; padding:0 5px;" data-profile-uid="${uid}" data-profile-source="访问明细" title="在用户画像视图分析该用户">画像</button>
            </span>
          </td>
          <td style="white-space:nowrap;">${esc(r.node_name || ('Node #' + r.node_id))}</td>
          <td class="mono" style="font-size:12px; white-space:nowrap;">
            <span class="cell-inline">
              <span>${esc(r.src_ip || '-')}</span>
              ${r.src_ip ? `<button type="button" class="copy-btn" data-copy="${esc(r.src_ip)}" title="复制源 IP">${COPY_ICON_SVG}</button>` : ''}
            </span>
          </td>
          <td class="mono" style="font-size:12px;">
            <span class="cell-inline">
              <span class="clickable" data-filter-host="${esc(r.target_host)}">${esc(r.target_host)}</span><span class="muted">:${Number(r.target_port) || 0}</span>
              <button type="button" class="copy-btn" data-copy="${esc(r.target_host)}" title="复制目标域名">${COPY_ICON_SVG}</button>
            </span>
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
          <td style="text-align:right; white-space:nowrap;">${disposeBtn}</td>
        </tr>`;
      }).join('')
    : '<tr><td colspan="9" class="empty-state">没有匹配的访问记录</td></tr>';
}

async function searchLogs(page, opts = {}) {
  curPage = Math.max(1, page || 1);

  // 若用户在 #fNode 中修改了节点 ID，同步全局节点状态
  const rawNodeVal = document.getElementById('fNode').value.trim();
  const parsedNodeId = /^\d+$/.test(rawNodeVal) ? Number(rawNodeVal) : 0;
  if (parsedNodeId !== curNodeId) {
    curNodeId = parsedNodeId;
    updateGlobalNodeBadges();
    Promise.all([loadStats(false), loadActiveUsers()]).catch(() => {});
  }

  syncTriageUI();
  updateLogsTimeUI();
  renderActiveFilterChips();
  if (!opts.skipUrlSync) syncStateToUrl();

  if (logsAbortCtrl) {
    try { logsAbortCtrl.abort(); } catch {}
  }
  const ctrl = typeof AbortController !== 'undefined' ? new AbortController() : null;
  logsAbortCtrl = ctrl;
  if (!lastLogsData.length) renderLogsSkeleton();

  try {
    const res = await apiGet('/logs?' + buildFilterQuery(curPage), ctrl ? { signal: ctrl.signal } : {});
    if (ctrl && ctrl.signal.aborted) return;
    const list = res.data || [];
    lastLogsData = list;
    const total = Number(res.total || 0);
    const maxPage = Math.max(1, Math.ceil(total / pageSize));

    document.getElementById('totalBadge').textContent = `${fmtNum(total)} 条`;
    document.getElementById('tabBadgeLogs').textContent = total > 9999 ? '9999+' : fmtNum(total);
    renderLogsRows(list);

    document.getElementById('pagerInfo').textContent = `第 ${curPage} / ${maxPage} 页 · 共 ${fmtNum(total)} 条`;
    document.getElementById('btnPrev').disabled = curPage <= 1;
    document.getElementById('btnNext').disabled = curPage >= maxPage;

    const badge = document.getElementById('lastUpdatedBadge');
    const now = new Date();
    const pad = n => String(n).padStart(2, '0');
    badge.textContent = `更新于 ${pad(now.getHours())}:${pad(now.getMinutes())}:${pad(now.getSeconds())}`;
    badge.style.display = 'inline-flex';
  } catch (e) {
    if (e && e.name === 'AbortError') return;
    throw e;
  }
}

/* ---------------- 交互动作与事件绑定 ---------------- */
function setAutoRefresh(on) {
  stopAutoRefresh();
  const dot = document.getElementById('autoDot');
  const lbl = document.getElementById('autoLabel');
  if (on) {
    dot.className = 'dot dot-live';
    lbl.textContent = '30s 刷新中';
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
  await Promise.all([loadStats(forceFresh), loadBlockRules(), loadActiveUsers(), searchLogs(curPage, { skipUrlSync: true })]);
}

function applyTriage(mode) {
  if (mode !== 'all' && mode !== 'flagged' && mode !== 'block' && mode !== 'direct') return;
  curTriage = mode;
  searchLogs(1).catch(e => { if (e.message !== 'unauthorized') toast('查询失败: ' + e.message, 'err'); });
}

function resetFilters() {
  for (const id of ['fEmail', 'fUid', 'fNode', 'fHost', 'fFrom', 'fTo']) {
    document.getElementById(id).value = '';
  }
  curTriage = 'all';
  useCustomTime = false;
  document.getElementById('customTimeRow').classList.remove('is-open');
  logsReturnCtx = null;
  renderContextBars();

  const nodeWasSet = curNodeId > 0;
  curNodeId = 0;
  updateGlobalNodeBadges();
  updateLogsTimeUI();

  const tasks = [searchLogs(1)];
  if (nodeWasSet) {
    tasks.push(loadStats(false), loadActiveUsers());
  }
  Promise.all(tasks).catch(e => {
    if (e.message !== 'unauthorized') toast('重置查询失败: ' + e.message, 'err');
  });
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
    const data = await apiPost('/purge', { older_than_days: n });
    document.getElementById('purgeModal').classList.remove('open');
    toast(`已清理 ${fmtNum(data?.data?.deleted ?? 0)} 条过期审计记录`);
    await refreshAll(true);
  } catch (e) {
    if (e.message !== 'unauthorized') toast('清理请求失败: ' + e.message, 'err');
  } finally {
    btn.disabled = false;
  }
}

function openRulesModal() {
  closeAllDropdowns();
  document.getElementById('rulesModal').classList.add('open');
  loadBlockRules().catch(e => { if (e.message !== 'unauthorized') toast('加载拦截规则失败: ' + e.message, 'err'); });
}

// 统一事件委托：全程使用 data-* 属性派发，严禁内联事件属性
document.addEventListener('click', (e) => {
  // 点击外部自动收起下拉菜单与 Combobox
  if (!e.target.closest('.dropdown')) {
    closeAllDropdowns();
  }
  if (!e.target.closest('#uaCombobox')) {
    closeCombo();
  }

  // 顶层 Tab 切换
  const tabBtn = e.target.closest('#mainTabList .tab-btn[data-tab]');
  if (tabBtn) {
    switchTab(tabBtn.getAttribute('data-tab'));
    return;
  }

  // 一键复制
  const copyEl = e.target.closest('[data-copy]');
  if (copyEl) {
    e.stopPropagation();
    copyText(copyEl.getAttribute('data-copy'));
    return;
  }

  // 封禁弹窗
  const blockEl = e.target.closest('[data-block-host]');
  if (blockEl) {
    e.stopPropagation();
    openBlockModal(blockEl.getAttribute('data-block-host'));
    return;
  }

  // 打开规则弹窗
  const openRulesEl = e.target.closest('[data-open-rules]');
  if (openRulesEl) {
    e.stopPropagation();
    openRulesModal();
    return;
  }

  // 移除规则
  const removeRuleEl = e.target.closest('[data-remove-rule]');
  if (removeRuleEl) {
    const rule = removeRuleEl.getAttribute('data-remove-rule');
    removeRuleEl.disabled = true;
    submitBlockRule('remove', rule)
      .then(() => loadStats(true))
      .catch(err => { if (err.message !== 'unauthorized') toast('移除规则失败: ' + err.message, 'err'); })
      .finally(() => { removeRuleEl.disabled = false; });
    return;
  }

  // 关闭弹窗按钮
  const closeModalEl = e.target.closest('[data-close-modal]');
  if (closeModalEl) {
    const m = document.getElementById(closeModalEl.getAttribute('data-close-modal'));
    if (m) m.classList.remove('open');
    return;
  }

  // KPI 卡片显式「查看明细 →」下钻动作
  const kpiDrillEl = e.target.closest('[data-kpi-drill]');
  if (kpiDrillEl) {
    e.stopPropagation();
    const mode = kpiDrillEl.getAttribute('data-kpi-drill');
    drillToLogs({
      triage: mode,
      sourceTab: 'overview',
      sourceLabel: mode === 'flagged' ? '违规规则命中' : '节点主动拦截',
      clearOthers: true,
    });
    return;
  }

  // KPI 卡片点击：停留在总览，聚焦趋势图对应系列
  const kpiFocusEl = e.target.closest('[data-kpi-focus]');
  if (kpiFocusEl) {
    toggleKpiFocus(kpiFocusEl.getAttribute('data-kpi-focus'));
    return;
  }

  // 跨模块下钻至用户画像
  const profileEl = e.target.closest('[data-profile-uid]');
  if (profileEl) {
    e.stopPropagation();
    const srcLabel = profileEl.getAttribute('data-profile-source') || tabLabel(curTab);
    drillToProfile(profileEl.getAttribute('data-profile-uid'), curTab, srcLabel);
    return;
  }

  // 画像空状态快捷芯片点选
  const quickProfEl = e.target.closest('[data-quick-profile-uid]');
  if (quickProfEl) {
    loadUserProfile(quickProfEl.getAttribute('data-quick-profile-uid')).catch(err => {
      if (err.message !== 'unauthorized') toast('加载画像失败: ' + err.message, 'err');
    });
    return;
  }

  // Combobox 下拉项选择
  const comboItemEl = e.target.closest('[data-combo-uid]');
  if (comboItemEl) {
    e.stopPropagation();
    loadUserProfile(comboItemEl.getAttribute('data-combo-uid')).catch(err => {
      if (err.message !== 'unauthorized') toast('加载画像失败: ' + err.message, 'err');
    });
    return;
  }

  // 从总览下钻某用户明细
  const drillUidEl = e.target.closest('[data-drill-uid]');
  if (drillUidEl) {
    const uid = drillUidEl.getAttribute('data-drill-uid');
    const tri = drillUidEl.getAttribute('data-drill-triage') || 'all';
    const lbl = drillUidEl.getAttribute('data-drill-label') || ('UID #' + uid);
    drillToLogs({
      uid,
      triage: tri,
      sourceTab: curTab,
      sourceLabel: lbl,
      clearOthers: true,
    });
    return;
  }

  // 从总览热门域名下钻明细
  const drillHostEl = e.target.closest('[data-drill-host]');
  if (drillHostEl) {
    const host = drillHostEl.getAttribute('data-drill-host');
    drillToLogs({
      host,
      triage: 'all',
      sourceTab: curTab,
      sourceLabel: `热门域名 · ${host}`,
      clearOthers: true,
    });
    return;
  }

  // 从用户画像域名下钻明细
  const uaDrillEl = e.target.closest('[data-ua-drill-host]');
  if (uaDrillEl) {
    const host = uaDrillEl.getAttribute('data-ua-drill-host');
    const userLabel = lastUserProfile?.user?.email || ('UID #' + uaSelectedUid);
    drillToLogs({
      uid: uaSelectedUid,
      host,
      triage: 'all',
      sourceTab: 'profile',
      sourceLabel: `用户画像 · ${userLabel} · ${host}`,
      clearOthers: true,
    });
    return;
  }

  // 明细表内原地筛选用户/域名
  const filterEl = e.target.closest('[data-filter-uid], [data-filter-host]');
  if (filterEl) {
    if (filterEl.hasAttribute('data-filter-uid')) {
      document.getElementById('fUid').value = filterEl.getAttribute('data-filter-uid');
      searchLogs(1).catch(() => {});
    } else if (filterEl.hasAttribute('data-filter-host')) {
      document.getElementById('fHost').value = filterEl.getAttribute('data-filter-host');
      searchLogs(1).catch(() => {});
    }
    return;
  }

  // 清除单个筛选芯片（含节点双向同步）
  const clearChipEl = e.target.closest('[data-clear-filter]');
  if (clearChipEl) {
    const key = clearChipEl.getAttribute('data-clear-filter');
    if (key === 'fNode') {
      setGlobalNodeFilter(0);
      return;
    }
    if (key === 'timeRange') {
      document.getElementById('fFrom').value = '';
      document.getElementById('fTo').value = '';
      useCustomTime = false;
      document.getElementById('customTimeRow').classList.remove('is-open');
      updateLogsTimeUI();
    } else if (key === 'triage') {
      curTriage = 'all';
    } else {
      const inp = document.getElementById(key);
      if (inp) inp.value = '';
    }
    searchLogs(1).catch(() => {});
    return;
  }

  if (e.target.closest('#btnClearChips')) {
    resetFilters();
    return;
  }

  // 日志主分流切换器
  const triageBtn = e.target.closest('#triageSeg button[data-triage]');
  if (triageBtn) {
    applyTriage(triageBtn.getAttribute('data-triage'));
    return;
  }

  // 趋势图图例开关
  const legendBtn = e.target.closest('#chartLegend button[data-series]');
  if (legendBtn) {
    const key = legendBtn.getAttribute('data-series');
    if (focusedSeries === key) focusedSeries = null;
    chartSeriesVisible[key] = !chartSeriesVisible[key];
    applyKpiFocusUI();
    return;
  }

  // 清理天数预设
  const presetEl = e.target.closest('[data-purge-preset]');
  if (presetEl) {
    document.getElementById('purgeDaysInput').value = presetEl.getAttribute('data-purge-preset');
    return;
  }

  // 集群节点卡片 / 画像节点胶囊选择（全局联动）
  const clusterNodeEl = e.target.closest('[data-select-cluster-node]');
  if (clusterNodeEl) {
    e.stopPropagation();
    const nid = Number(clusterNodeEl.getAttribute('data-select-cluster-node')) || 0;
    setGlobalNodeFilter(curNodeId === nid ? 0 : nid);
    return;
  }

  // 画像图表模式与归并粒度
  const uaModeBtn = e.target.closest('#uaChartModeSeg button[data-ua-mode]');
  if (uaModeBtn) {
    uaChartMode = uaModeBtn.getAttribute('data-ua-mode') || 'split';
    applyUaChartMode();
    return;
  }

  const uaGroupBtn = e.target.closest('#uaGroupBySeg button[data-ua-group]');
  if (uaGroupBtn) {
    uaGroupBy = uaGroupBtn.getAttribute('data-ua-group') || 'root_domain';
    applyUaChartMode();
    if (uaSelectedUid > 0) {
      loadUserProfile(uaSelectedUid).catch(err => {
        if (err.message !== 'unauthorized') toast('切换归并粒度失败: ' + err.message, 'err');
      });
    }
    return;
  }

  // 全局时间窗口切换（同步统计、活跃用户，及跟随全局时间窗时的明细日志）
  const hourBtn = e.target.closest('#hoursSeg button[data-hours]');
  if (hourBtn) {
    curHours = Number(hourBtn.getAttribute('data-hours')) || 24;
    syncHoursUI();
    syncStateToUrl();
    const tasks = [loadStats(false), loadActiveUsers()];
    if (!useCustomTime) tasks.push(searchLogs(1, { skipUrlSync: true }));
    Promise.all(tasks).catch(err => {
      if (err.message !== 'unauthorized') toast('加载统计失败: ' + err.message, 'err');
    });
  }
});

// 弹窗遮罩点击关闭
for (const id of ['purgeModal', 'blockModal', 'rulesModal', 'upgradeModal']) {
  document.getElementById(id).addEventListener('click', (e) => {
    if (e.target.id === id) e.currentTarget.classList.remove('open');
  });
}
document.getElementById('confirmModal').addEventListener('click', (e) => {
  if (e.target.id === 'confirmModal') closeConfirmModal(false);
});
document.getElementById('confirmCancelBtn').addEventListener('click', () => closeConfirmModal(false));
document.getElementById('confirmOkBtn').addEventListener('click', () => closeConfirmModal(true));

// 顶栏下拉菜单触发器
document.getElementById('btnOpsMenu').addEventListener('click', (e) => {
  e.stopPropagation();
  toggleDropdown('opsMenuWrap');
});
document.getElementById('btnMoreMenu').addEventListener('click', (e) => {
  e.stopPropagation();
  toggleDropdown('moreMenuWrap');
});

// KPI 卡片键盘可访问性
for (const id of ['kpiFlaggedCard', 'kpiBlockedCard']) {
  document.getElementById(id).addEventListener('keydown', (e) => {
    if (e.target.closest('[data-kpi-drill]')) return;
    if (e.key === 'Enter' || e.key === ' ') {
      e.preventDefault();
      toggleKpiFocus(e.currentTarget.getAttribute('data-kpi-focus'));
    }
  });
}

// Tab 栏键盘左右方向键导航
document.getElementById('mainTabList').addEventListener('keydown', (e) => {
  if (e.key !== 'ArrowLeft' && e.key !== 'ArrowRight') return;
  const tabs = ['overview', 'profile', 'logs'];
  const idx = tabs.indexOf(curTab);
  const next = e.key === 'ArrowRight'
    ? tabs[(idx + 1) % tabs.length]
    : tabs[(idx - 1 + tabs.length) % tabs.length];
  e.preventDefault();
  switchTab(next);
  document.getElementById('tab-' + next)?.focus();
});

// 取消趋势图聚焦
document.getElementById('chartFocusBadge').addEventListener('click', () => {
  focusedSeries = null;
  applyKpiFocusUI();
});

// 上下文返回条动作
document.getElementById('btnLogsBack').addEventListener('click', () => {
  const dest = logsReturnCtx ? logsReturnCtx.fromTab : 'overview';
  logsReturnCtx = null;
  renderContextBars();
  switchTab(dest);
});
document.getElementById('btnDismissLogsCtx').addEventListener('click', () => {
  logsReturnCtx = null;
  renderContextBars();
});
document.getElementById('btnProfileBack').addEventListener('click', () => {
  const dest = profileReturnCtx ? profileReturnCtx.fromTab : 'overview';
  profileReturnCtx = null;
  renderContextBars();
  switchTab(dest);
});
document.getElementById('btnDismissProfileCtx').addEventListener('click', () => {
  profileReturnCtx = null;
  renderContextBars();
});

// 顶栏与菜单按钮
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
document.getElementById('btnOpenPurge').addEventListener('click', () => {
  closeAllDropdowns();
  document.getElementById('purgeModal').classList.add('open');
});
document.getElementById('btnConfirmPurge').addEventListener('click', executePurge);
document.getElementById('btnOpenRules').addEventListener('click', openRulesModal);
document.getElementById('blockRulesBadge').addEventListener('click', openRulesModal);
document.getElementById('btnOpenUpgrade').addEventListener('click', openUpgradeModal);
document.getElementById('btnOpenUpgradeFromCluster').addEventListener('click', openUpgradeModal);
document.getElementById('btnClearClusterNode').addEventListener('click', () => setGlobalNodeFilter(0));
document.getElementById('btnClearTopbarNode').addEventListener('click', () => setGlobalNodeFilter(0));

// 用户画像可搜索 Combobox 交互
const uaComboInput = document.getElementById('uaComboInput');
uaComboInput.addEventListener('focus', () => {
  openCombo();
  uaComboInput.select();
});
uaComboInput.addEventListener('input', () => {
  const val = uaComboInput.value.trim();
  document.getElementById('uaComboClear').style.display = (val || uaSelectedUid > 0) ? 'inline-flex' : 'none';
  comboActiveIdx = 0;
  if (!comboOpen) openCombo();
  else renderComboOptions();
});
uaComboInput.addEventListener('keydown', (e) => {
  if (e.key === 'ArrowDown') {
    e.preventDefault();
    if (!comboOpen) openCombo();
    if (comboItems.length) {
      comboActiveIdx = (comboActiveIdx + 1) % comboItems.length;
      renderComboOptions();
      keepComboItemVisible(comboActiveIdx);
    }
  } else if (e.key === 'ArrowUp') {
    e.preventDefault();
    if (!comboOpen) openCombo();
    if (comboItems.length) {
      comboActiveIdx = (comboActiveIdx - 1 + comboItems.length) % comboItems.length;
      renderComboOptions();
      keepComboItemVisible(comboActiveIdx);
    }
  } else if (e.key === 'Enter') {
    e.preventDefault();
    if (comboOpen && comboActiveIdx >= 0 && comboItems[comboActiveIdx]) {
      loadUserProfile(comboItems[comboActiveIdx].uid).catch(err => {
        if (err.message !== 'unauthorized') toast('加载画像失败: ' + err.message, 'err');
      });
    } else {
      const raw = uaComboInput.value.trim();
      if (/^\d+$/.test(raw) && Number(raw) > 0) {
        loadUserProfile(Number(raw)).catch(err => {
          if (err.message !== 'unauthorized') toast('加载画像失败: ' + err.message, 'err');
        });
      }
    }
  } else if (e.key === 'Escape') {
    closeCombo();
    syncComboInputDisplay();
    uaComboInput.blur();
  }
});
document.getElementById('uaComboToggle').addEventListener('click', (e) => {
  e.stopPropagation();
  if (comboOpen) closeCombo();
  else { openCombo(); uaComboInput.focus(); }
});
document.getElementById('uaComboClear').addEventListener('click', (e) => {
  e.stopPropagation();
  clearProfileSelection();
  uaComboInput.focus();
});
document.getElementById('btnUaResetSelection').addEventListener('click', clearProfileSelection);
document.getElementById('btnUaDrillLogs').addEventListener('click', () => {
  if (!uaSelectedUid) return;
  const userLabel = lastUserProfile?.user?.email || ('UID #' + uaSelectedUid);
  drillToLogs({
    uid: uaSelectedUid,
    triage: 'all',
    sourceTab: 'profile',
    sourceLabel: `用户画像 · ${userLabel}`,
    clearOthers: true,
  });
});

// 升级中心动作（统一自定义确认 Modal，无原生 confirm）
document.getElementById('btnCheckRelease').addEventListener('click', async (e) => {
  const btn = e.currentTarget;
  btn.disabled = true;
  try {
    await loadUpgradeStatus(true);
    toast('已检查 GitHub 最新稳定版 Release');
  } catch (err) {
    if (err.message !== 'unauthorized') toast('检查更新失败: ' + err.message, 'err');
  } finally {
    btn.disabled = false;
  }
});

document.getElementById('btnUpgradePlugin').addEventListener('click', async (e) => {
  const tag = lastUpgradeStatus?.latest_release?.tag_name || document.getElementById('upgTargetVerInput').value.trim();
  if (!tag) { toast('未检测到可用目标版本，请先点击「检查最新稳定版」', 'err'); return; }
  const curVer = lastUpgradeStatus?.plugin_version ? ('v' + lastUpgradeStatus.plugin_version) : '当前版本';
  const ok = await openConfirmModal({
    title: '确认升级面板插件（AccessAudit）',
    desc: '将从官方 GitHub Release 下载插件包、强制校验 SHA256SUMS.txt 并在备份旧版后执行原地替换。',
    details: [
      { label: '当前插件版本', value: curVer, mono: true },
      { label: '目标稳定版本', value: tag, mono: true },
      { label: '影响范围', value: '仅更新 AccessAudit 插件目录，不影响 Xboard 核心与审计数据' },
    ],
    confirmText: `确认升级至 ${tag}`,
    danger: false,
  });
  if (!ok) return;

  const btn = e.currentTarget;
  btn.disabled = true;
  const fb = document.getElementById('upgPluginFallback');
  fb.style.display = 'none';
  try {
    const res = await apiPost('/upgrade-plugin', { version: tag });
    toast(res.message || `插件已升级至 ${tag}`);
    await loadUpgradeStatus(true);
  } catch (err) {
    if (err.message !== 'unauthorized') {
      toast('自动升级未完成：' + err.message, 'err');
      const url = `https://github.com/uvian/velum/releases/download/${encodeURIComponent(tag)}/velum-plugin-AccessAudit.zip`;
      const cmd = `curl -fSL -o /tmp/velum-plugin-AccessAudit.zip ${url} && unzip -o /tmp/velum-plugin-AccessAudit.zip -d plugins/ && rm -f /tmp/velum-plugin-AccessAudit.zip`;
      fb.innerHTML = `<div class="muted" style="font-size:11.5px; margin-bottom:4px;">可直接在 Xboard 后台「插件管理」上传 <a href="${esc(url)}" target="_blank" rel="noopener">velum-plugin-AccessAudit.zip</a>，或在面板目录执行：</div><code class="upg-code mono">${esc(cmd)}</code>`;
      fb.style.display = 'block';
    }
  } finally {
    btn.disabled = false;
  }
});

document.getElementById('btnDispatchNodeUpgrade').addEventListener('click', async (e) => {
  const ver = document.getElementById('upgTargetVerInput').value.trim();
  if (!/^v\d+\.\d+\.\d+$/.test(ver)) { toast('版本号格式必须为 vX.Y.Z（如 v0.5.0）', 'err'); return; }
  const nodes = lastUpgradeStatus?.nodes || [];
  const armedCnt = nodes.filter(n => n.upgrade_cap === 'enabled').length;
  const ok = await openConfirmModal({
    title: '确认下发全集群节点无感升级',
    desc: '开启特权分离守卫的节点将在下个同步周期拉取目标版本，执行 SHA-256 与 -smoke 预检并平滑重启；若 10 秒内健康检查失败将自动回滚。',
    details: [
      { label: '目标节点版本', value: ver, mono: true },
      { label: '受影响节点', value: nodes.length ? `${armedCnt} / ${nodes.length} 个已开启无感升级守卫` : '全部已开启无感升级守卫的节点' },
      { label: '回滚策略', value: '预检失败或 10s 健康探活失败自动回退旧二进制' },
    ],
    confirmText: `确认下发 ${ver}`,
    danger: false,
  });
  if (!ok) return;

  const btn = e.currentTarget;
  btn.disabled = true;
  try {
    const res = await apiPost('/upgrade-nodes', { version: ver });
    toast(res?.data?.message || `已下发目标版本 ${ver}`);
    await loadUpgradeStatus(false);
  } catch (err) {
    if (err.message !== 'unauthorized') toast('下发失败: ' + err.message, 'err');
  } finally {
    btn.disabled = false;
  }
});

document.getElementById('btnClearNodeUpgrade').addEventListener('click', async (e) => {
  const btn = e.currentTarget;
  btn.disabled = true;
  try {
    const res = await apiPost('/upgrade-nodes', { version: '' });
    toast(res?.data?.message || '已清除节点目标升级版本');
    await loadUpgradeStatus(false);
  } catch (err) {
    if (err.message !== 'unauthorized') toast('操作失败: ' + err.message, 'err');
  } finally {
    btn.disabled = false;
  }
});

document.getElementById('btnCopyArmCmd').addEventListener('click', () => {
  copyText('curl -fsSL https://raw.githubusercontent.com/uvian/velum/main/scripts/install.sh | sudo bash -s -- --enable-auto-upgrade');
});

document.getElementById('btnTestAlert').addEventListener('click', async (e) => {
  const btn = e.currentTarget;
  btn.disabled = true;
  try {
    const res = await apiPost('/test-alert', {});
    toast(res.message || '告警测试推送成功');
  } catch (err) {
    if (err.message !== 'unauthorized') toast('告警测试失败: ' + err.message, 'err');
  } finally {
    btn.disabled = false;
  }
});

// 异常告警收起并持久化到 localStorage
document.getElementById('btnToggleAnomaly').addEventListener('click', () => {
  const body = document.getElementById('anomalyBody');
  const willCollapse = body.style.display !== 'none';
  try { localStorage.setItem(ANOMALY_COLLAPSE_KEY, willCollapse ? '1' : '0'); } catch {}
  applyAnomalyCollapsedUI();
});

// 封禁与规则管理弹窗
document.getElementById('btnConfirmBlock').addEventListener('click', async () => {
  if (!pendingBlockHost) return;
  const scope = document.querySelector('input[name="blockScope"]:checked')?.value || 'domain';
  const rule = isIPLiteral(pendingBlockHost)
    ? pendingBlockHost
    : (scope === 'full' ? `full:${pendingBlockHost}` : `domain:${pendingBlockHost}`);
  const btn = document.getElementById('btnConfirmBlock');
  btn.disabled = true;
  try {
    await submitBlockRule('add', rule);
    document.getElementById('blockModal').classList.remove('open');
    await loadStats(true);
  } catch (e) {
    if (e.message !== 'unauthorized') toast('下发封禁失败: ' + e.message, 'err');
  } finally {
    btn.disabled = false;
  }
});

async function handleAddRuleFromModal() {
  const inp = document.getElementById('newRuleInput');
  const rule = inp.value.trim();
  if (!rule) return;
  const btn = document.getElementById('btnAddRule');
  btn.disabled = true;
  try {
    await submitBlockRule('add', rule);
    inp.value = '';
    await loadStats(true);
  } catch (e) {
    if (e.message !== 'unauthorized') toast('添加规则失败: ' + e.message, 'err');
  } finally {
    btn.disabled = false;
  }
}
document.getElementById('btnAddRule').addEventListener('click', handleAddRuleFromModal);
document.getElementById('newRuleInput').addEventListener('keydown', (e) => { if (e.key === 'Enter') handleAddRuleFromModal(); });

// 明细日志查询与自定义时间控件
document.getElementById('btnSearch').addEventListener('click', () => searchLogs(1).catch(() => {}));
document.getElementById('btnReset').addEventListener('click', resetFilters);
document.getElementById('btnPrev').addEventListener('click', () => searchLogs(curPage - 1).catch(() => {}));
document.getElementById('btnNext').addEventListener('click', () => searchLogs(curPage + 1).catch(() => {}));
document.getElementById('pageSizeSel').addEventListener('change', (e) => {
  pageSize = Number(e.target.value) || 50;
  searchLogs(1).catch(() => {});
});

document.getElementById('btnToggleCustomTime').addEventListener('click', () => {
  document.getElementById('customTimeRow').classList.toggle('is-open');
  updateLogsTimeUI();
});
document.getElementById('btnUseGlobalTime').addEventListener('click', () => {
  document.getElementById('fFrom').value = '';
  document.getElementById('fTo').value = '';
  useCustomTime = false;
  document.getElementById('customTimeRow').classList.remove('is-open');
  updateLogsTimeUI();
  searchLogs(1).catch(() => {});
});
document.getElementById('btnApplyCustomTime').addEventListener('click', () => {
  const hasAny = !!(document.getElementById('fFrom').value || document.getElementById('fTo').value);
  useCustomTime = hasAny;
  updateLogsTimeUI();
  searchLogs(1).catch(() => {});
});
document.getElementById('btnQuick1h').addEventListener('click', () => {
  const now = new Date();
  document.getElementById('fFrom').value = toDatetimeLocalValue(new Date(now.getTime() - 3600 * 1000));
  document.getElementById('fTo').value = toDatetimeLocalValue(now);
  useCustomTime = true;
  updateLogsTimeUI();
  searchLogs(1).catch(() => {});
});
document.getElementById('btnQuickToday').addEventListener('click', () => {
  const now = new Date();
  const start = new Date(now.getFullYear(), now.getMonth(), now.getDate(), 0, 0, 0);
  document.getElementById('fFrom').value = toDatetimeLocalValue(start);
  document.getElementById('fTo').value = toDatetimeLocalValue(now);
  useCustomTime = true;
  updateLogsTimeUI();
  searchLogs(1).catch(() => {});
});

for (const id of ['fEmail', 'fUid', 'fNode', 'fHost']) {
  document.getElementById(id).addEventListener('keydown', (e) => { if (e.key === 'Enter') searchLogs(1).catch(() => {}); });
}

// 全局键盘快捷键：1/2/3 切换主视图，/ 切至明细并聚焦域名搜索，r 刷新，Esc 关闭弹窗/菜单
document.addEventListener('keydown', (e) => {
  if (e.key === 'Escape') {
    if (document.getElementById('confirmModal').classList.contains('open')) {
      closeConfirmModal(false);
      return;
    }
    closeAllDropdowns();
    closeCombo();
    closeAllModals();
    return;
  }
  const tag = (e.target && e.target.tagName || '').toLowerCase();
  if (tag === 'input' || tag === 'textarea' || tag === 'select' || e.metaKey || e.ctrlKey || e.altKey) return;
  if (document.getElementById('app').style.display === 'none') return;
  if (e.key === '1') {
    e.preventDefault();
    switchTab('overview');
  } else if (e.key === '2') {
    e.preventDefault();
    switchTab('profile');
  } else if (e.key === '3') {
    e.preventDefault();
    switchTab('logs');
  } else if (e.key === '/') {
    e.preventDefault();
    switchTab('logs');
    const fHost = document.getElementById('fHost');
    if (fHost) { fHost.focus(); fHost.select(); }
  } else if (e.key === 'r' || e.key === 'R') {
    e.preventDefault();
    refreshAll(true).then(() => toast('已刷新最新数据')).catch(() => {});
  }
});

// 图表自适应缩放
let resizeTimer = null;
const chartContainerEl = document.getElementById('chartContainer');
if (typeof ResizeObserver !== 'undefined' && chartContainerEl) {
  const ro = new ResizeObserver(() => {
    clearTimeout(resizeTimer);
    resizeTimer = setTimeout(() => {
      if (curTab === 'overview' && lastTimeline.length) renderTrendChart(lastTimeline);
    }, 80);
  });
  ro.observe(chartContainerEl);
} else {
  window.addEventListener('resize', () => {
    clearTimeout(resizeTimer);
    resizeTimer = setTimeout(() => {
      if (curTab === 'overview' && lastTimeline.length) renderTrendChart(lastTimeline);
    }, 120);
  });
}

async function boot() {
  restoreStateFromUrl();
  applyThemeUI();
  applyUaChartMode();
  syncHoursUI();
  syncTriageUI();
  applyAnomalyCollapsedUI();
  updateProfileTabBadge();
  switchTab(curTab, { skipUrlSync: true });

  if (!buildCandidateOrder().length) {
    showAuth('');
    return;
  }
  document.getElementById('authGate').style.display = 'none';
  document.getElementById('app').style.display = 'block';
  try {
    if (!credentialVerified) {
      await loadStats(false);
      await Promise.all([loadBlockRules(), loadActiveUsers(), searchLogs(curPage, { skipUrlSync: true })]);
    } else {
      await Promise.all([loadStats(false), loadBlockRules(), loadActiveUsers(), searchLogs(curPage, { skipUrlSync: true })]);
    }
    syncStateToUrl();
    loadUpgradeStatus(false).catch(() => {});
  } catch (e) {
    if (e.message !== 'unauthorized') toast('加载失败：' + e.message, 'err');
  }
}

boot();
</script>
</body>
</html>
