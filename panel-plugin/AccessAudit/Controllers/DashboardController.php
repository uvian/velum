<?php

namespace Plugin\AccessAudit\Controllers;

use App\Http\Controllers\Controller;
use Illuminate\Http\Response;
use Plugin\AccessAudit\Middleware\InjectAdminEntryMiddleware;

class DashboardController extends Controller
{
    public function index(): Response
    {
        $adminPath = InjectAdminEntryMiddleware::resolveAdminPath();
        $adminUrl = $adminPath !== '' ? '/' . $adminPath : '/';

        return response()
            ->view('AccessAudit::dashboard', ['adminUrl' => $adminUrl])
            ->header('X-Frame-Options', 'DENY')
            ->header('X-Content-Type-Options', 'nosniff')
            ->header('Referrer-Policy', 'same-origin');
    }

    /**
     * 轻量原生 DOM 注入脚本：在 Xboard Admin 左侧导航与 AccessAudit 插件卡片添加「访问审计看板」一键跳转按钮。
     * 仅使用 Xboard 后台已加载的 shadcn/ui Tailwind 工具类，零外部依赖、自适应暗黑模式与侧边栏折叠状态。
     */
    public function adminEntryScript(): Response
    {
        $js = <<<'JS'
(() => {
  if (window.__xboardAccessAuditEntryLoaded) return;
  window.__xboardAccessAuditEntryLoaded = true;

  const DASH_URL = '/plugin/access-audit/dashboard';
  const NAV_ID = 'xboard-access-audit-nav-entry';
  const CARD_ATTR = 'data-access-audit-card-btn';
  const SHIELD_SVG = '<svg xmlns="http://www.w3.org/2000/svg" width="18" height="18" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true"><path d="M20 13c0 5-3.5 7.5-7.66 8.95a1 1 0 0 1-.67-.01C7.5 20.5 4 18 4 13V6a1 1 0 0 1 1-1c2 0 4.5-1.2 6.24-2.72a1.17 1.17 0 0 1 1.52 0C14.51 3.81 17 5 19 5a1 1 0 0 1 1 1z"/><path d="m9 12 2 2 4-4"/></svg>';
  const SHIELD_SM_SVG = '<svg xmlns="http://www.w3.org/2000/svg" width="13" height="13" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true"><path d="M20 13c0 5-3.5 7.5-7.66 8.95a1 1 0 0 1-.67-.01C7.5 20.5 4 18 4 13V6a1 1 0 0 1 1-1c2 0 4.5-1.2 6.24-2.72a1.17 1.17 0 0 1 1.52 0C14.51 3.81 17 5 19 5a1 1 0 0 1 1 1z"/><path d="m9 12 2 2 4-4"/></svg>';
  const EXT_SVG = '<svg xmlns="http://www.w3.org/2000/svg" width="12" height="12" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round" style="margin-left:auto;opacity:0.55;" aria-hidden="true"><path d="M15 3h6v6"/><path d="M10 14 21 3"/><path d="M18 13v6a2 2 0 0 1-2 2H5a2 2 0 0 1-2-2V8a2 2 0 0 1 2-2h6"/></svg>';

  let mutating = false;
  let scheduled = false;

  function syncSidebarEntry() {
    const sidebar = document.getElementById('sidebar-menu');
    if (!sidebar) return;
    const nav = sidebar.querySelector('nav');
    if (!nav) return;

    const collapsed = sidebar.getAttribute('data-collapsed') === 'true';
    let link = document.getElementById(NAV_ID);
    if (!link) {
      link = document.createElement('a');
      link.id = NAV_ID;
      link.href = DASH_URL;
      link.target = '_blank';
      link.rel = 'noopener';
      nav.appendChild(link);
    }

    const wantMode = collapsed ? 'collapsed' : 'expanded';
    if (link.getAttribute('data-mode') === wantMode) return;

    link.setAttribute('data-mode', wantMode);
    if (collapsed) {
      link.className = 'inline-flex items-center justify-center whitespace-nowrap rounded-md text-sm font-medium transition-colors focus-visible:outline-none focus-visible:ring-1 focus-visible:ring-ring hover:bg-accent hover:text-accent-foreground h-9 w-9 mx-auto';
      link.title = '访问审计看板';
      link.innerHTML = SHIELD_SVG;
    } else {
      link.className = 'inline-flex items-center whitespace-nowrap text-sm font-medium transition-colors focus-visible:outline-none focus-visible:ring-1 focus-visible:ring-ring hover:bg-accent hover:text-accent-foreground h-12 justify-start text-wrap rounded-none px-6 w-full';
      link.title = '打开用户访问审计看板';
      link.innerHTML = '<div class="mr-2">' + SHIELD_SVG + '</div><span>访问审计看板</span>' + EXT_SVG;
    }
  }

  function syncPluginCardButton() {
    const codes = document.querySelectorAll('code');
    for (const code of codes) {
      if ((code.textContent || '').trim() !== 'access_audit') continue;
      const card = code.closest('.rounded-xl') || code.closest('[class*="border"]');
      if (!card) continue;
      const actions = card.querySelector('.flex.items-center.justify-end.gap-2') || card.querySelector('.flex.justify-end');
      if (!actions || actions.querySelector('[' + CARD_ATTR + ']')) continue;

      const btn = document.createElement('a');
      btn.setAttribute(CARD_ATTR, '1');
      btn.href = DASH_URL;
      btn.target = '_blank';
      btn.rel = 'noopener';
      btn.className = 'inline-flex items-center justify-center gap-1 whitespace-nowrap rounded-md font-medium transition-colors focus-visible:outline-none focus-visible:ring-1 focus-visible:ring-ring bg-primary text-primary-foreground shadow hover:bg-primary/90 h-7 px-2.5 text-xs';
      btn.innerHTML = SHIELD_SM_SVG + '<span>审计看板</span>';
      actions.insertBefore(btn, actions.firstChild);
    }
  }

  function run() {
    scheduled = false;
    if (mutating) return;
    mutating = true;
    try {
      syncSidebarEntry();
      syncPluginCardButton();
    } finally {
      mutating = false;
    }
  }

  function schedule() {
    if (mutating || scheduled) return;
    scheduled = true;
    window.requestAnimationFrame(run);
  }

  const root = document.getElementById('root') || document.body;
  if (root && typeof MutationObserver !== 'undefined') {
    const observer = new MutationObserver(schedule);
    observer.observe(root, { childList: true, subtree: true, attributes: true, attributeFilter: ['data-collapsed'] });
  }
  window.addEventListener('hashchange', schedule);
  if (document.readyState === 'loading') {
    document.addEventListener('DOMContentLoaded', schedule);
  } else {
    schedule();
  }
})();
JS;

        return response($js, 200)
            ->header('Content-Type', 'application/javascript; charset=UTF-8')
            ->header('Cache-Control', 'public, max-age=300')
            ->header('X-Content-Type-Options', 'nosniff');
    }
}
