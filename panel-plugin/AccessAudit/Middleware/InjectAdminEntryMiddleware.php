<?php

namespace Plugin\AccessAudit\Middleware;

use App\Models\Plugin as PluginModel;
use Closure;
use Illuminate\Http\Request;
use Plugin\AccessAudit\Services\AuditConfig;
use Symfony\Component\HttpFoundation\Response;

/**
 * 零修改官方 Xboard 源码，在管理后台 SPA 页面（admin.blade.php）中直接内联注入轻量脚本，
 * 自动在左侧导航栏与 AccessAudit 插件卡片上渲染「审计看板」一键跳转按钮。
 *
 * 采用内联 <script> 而非独立 .js 路由：常见 Nginx 配置（宝塔 / 1Panel / LNMP）带有
 * `location ~ .*\.(js|css)$` 静态文件拦截规则，会导致 PHP 动态 .js 路由直接返回 Nginx 404。
 */
class InjectAdminEntryMiddleware
{
    public const MARKER = 'data-access-audit-entry="1"';

    public function handle(Request $request, Closure $next): Response
    {
        /** @var Response $response */
        $response = $next($request);

        if (!$this->shouldProcess($request, $response)) {
            return $response;
        }

        $body = $response->getContent();
        if (!is_string($body) || $body === '') {
            return $response;
        }

        $patched = self::injectIntoAdminHtml($body);
        if ($patched !== $body) {
            $response->setContent($patched);
            if ($response->headers->has('Content-Length')) {
                $response->headers->set('Content-Length', (string) strlen($patched));
            }
        }

        return $response;
    }

    /**
     * 解析当前 Xboard 管理后台入口路径（兼容自定义 secure_path、旧版 frontend_admin_path 与默认 crc32b）。
     */
    public static function resolveAdminPath(): string
    {
        $fallback = hash('crc32b', (string) config('app.key', ''));
        if (function_exists('admin_setting')) {
            $path = admin_setting('secure_path', admin_setting('frontend_admin_path', $fallback));
            if (is_string($path) && trim($path, '/') !== '') {
                return trim($path, '/');
            }
        }
        return trim($fallback, '/');
    }

    /**
     * 纯函数注入逻辑（便于脱离完整 Laravel 环境做单元测试）。
     */
    public static function injectIntoAdminHtml(string $html): string
    {
        if (str_contains($html, self::MARKER)) {
            return $html;
        }
        // 双重指纹确认是 Xboard 管理后台 SPA（用户前台不含 secure_path），绝不误改其它页面
        if (!str_contains($html, 'window.settings') || !str_contains($html, 'secure_path')) {
            return $html;
        }
        $pos = strripos($html, '</body>');
        if ($pos === false) {
            return $html;
        }
        $tag = '<script ' . self::MARKER . '>' . "\n" . self::inlineScript() . "\n</script>";
        return substr($html, 0, $pos) . "\n" . $tag . "\n" . substr($html, $pos);
    }

    public static function inlineScript(): string
    {
        return <<<'JS'
(() => {
  if (window.__xboardAccessAuditEntryLoaded) return;
  window.__xboardAccessAuditEntryLoaded = true;

  const DASH_URL = '/plugin/access-audit/dashboard';
  const NAV_ATTR = 'data-access-audit-nav';
  const CARD_ATTR = 'data-access-audit-card-btn';
  const NEW_TAB_TITLE = '在新标签页打开访问审计看板';
  const SHIELD_SVG = '<svg xmlns="http://www.w3.org/2000/svg" width="18" height="18" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true"><path d="M20 13c0 5-3.5 7.5-7.66 8.95a1 1 0 0 1-.67-.01C7.5 20.5 4 18 4 13V6a1 1 0 0 1 1-1c2 0 4.5-1.2 6.24-2.72a1.17 1.17 0 0 1 1.52 0C14.51 3.81 17 5 19 5a1 1 0 0 1 1 1z"/><path d="m9 12 2 2 4-4"/></svg>';
  const SHIELD_SM_SVG = '<svg xmlns="http://www.w3.org/2000/svg" width="13" height="13" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true"><path d="M20 13c0 5-3.5 7.5-7.66 8.95a1 1 0 0 1-.67-.01C7.5 20.5 4 18 4 13V6a1 1 0 0 1 1-1c2 0 4.5-1.2 6.24-2.72a1.17 1.17 0 0 1 1.52 0C14.51 3.81 17 5 19 5a1 1 0 0 1 1 1z"/><path d="m9 12 2 2 4-4"/></svg>';
  const EXT_LINK_SVG = '<svg xmlns="http://www.w3.org/2000/svg" width="12" height="12" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true" style="opacity:0.65;flex-shrink:0;"><path d="M15 3h6v6"/><path d="M10 14 21 3"/><path d="M18 13v6a2 2 0 0 1-2 2H5a2 2 0 0 1-2-2V8a2 2 0 0 1 2-2h6"/></svg>';
  const EXT_LINK_SM_SVG = '<svg xmlns="http://www.w3.org/2000/svg" width="11" height="11" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true" style="opacity:0.75;flex-shrink:0;"><path d="M15 3h6v6"/><path d="M10 14 21 3"/><path d="M18 13v6a2 2 0 0 1-2 2H5a2 2 0 0 1-2-2V8a2 2 0 0 1 2-2h6"/></svg>';

  let mutating = false;
  let scheduled = false;

  function syncSidebarEntries() {
    const navs = document.querySelectorAll('#sidebar-menu nav, aside nav');
    for (const nav of navs) {
      const sidebar = nav.closest('#sidebar-menu') || nav.closest('aside');
      const collapsed = !!(sidebar && sidebar.getAttribute('data-collapsed') === 'true');
      let link = nav.querySelector('a[' + NAV_ATTR + ']');
      if (!link) {
        link = document.createElement('a');
        link.id = 'xboard-access-audit-nav-entry';
        link.setAttribute(NAV_ATTR, '1');
        link.href = DASH_URL;
        link.target = '_blank';
        link.rel = 'noopener';
        nav.appendChild(link);
      }
      const wantMode = collapsed ? 'collapsed' : 'expanded';
      if (link.getAttribute('data-mode') === wantMode) continue;
      link.setAttribute('data-mode', wantMode);
      link.target = '_blank';
      link.rel = 'noopener';
      if (collapsed) {
        link.className = 'inline-flex items-center justify-center whitespace-nowrap rounded-md text-sm font-medium transition-colors focus-visible:outline-none focus-visible:ring-1 focus-visible:ring-ring hover:bg-accent hover:text-accent-foreground h-9 w-9 mx-auto';
        link.title = NEW_TAB_TITLE;
        link.innerHTML = SHIELD_SVG;
      } else {
        link.className = 'inline-flex items-center whitespace-nowrap text-sm font-medium transition-colors focus-visible:outline-none focus-visible:ring-1 focus-visible:ring-ring hover:bg-accent hover:text-accent-foreground h-12 justify-start text-wrap rounded-none px-6 w-full';
        link.title = NEW_TAB_TITLE;
        link.innerHTML = '<div class="mr-2">' + SHIELD_SVG + '</div><span>访问审计看板</span><span class="ml-auto pl-2 inline-flex items-center">' + EXT_LINK_SVG + '</span>';
      }
    }
  }

  function syncPluginCardButton() {
    const candidates = [];
    for (const code of document.querySelectorAll('code')) {
      if ((code.textContent || '').trim() === 'access_audit') {
        candidates.push(code);
      }
    }
    if (!candidates.length) {
      for (const h of document.querySelectorAll('h3, h4')) {
        if ((h.textContent || '').includes('用户访问审计')) {
          candidates.push(h);
        }
      }
    }
    for (const el of candidates) {
      const card = el.closest('.rounded-xl') || el.closest('[class*="border"]');
      if (!card || card.querySelector('[' + CARD_ATTR + ']')) continue;
      let actions = card.querySelector('.flex.items-center.justify-end.gap-2') || card.querySelector('.flex.justify-end');
      if (!actions) {
        const anyBtn = card.querySelector('button');
        actions = anyBtn ? anyBtn.parentElement : null;
      }
      if (!actions) continue;

      const btn = document.createElement('a');
      btn.setAttribute(CARD_ATTR, '1');
      btn.href = DASH_URL;
      btn.target = '_blank';
      btn.rel = 'noopener';
      btn.title = NEW_TAB_TITLE;
      btn.className = 'inline-flex items-center justify-center gap-1 whitespace-nowrap rounded-md font-medium transition-colors focus-visible:outline-none focus-visible:ring-1 focus-visible:ring-ring bg-primary text-primary-foreground shadow hover:bg-primary/90 h-7 px-2.5 text-xs';
      btn.innerHTML = SHIELD_SM_SVG + '<span>审计看板</span>' + EXT_LINK_SM_SVG;
      actions.insertBefore(btn, actions.firstChild);
    }
  }

  function run() {
    scheduled = false;
    if (mutating) return;
    mutating = true;
    try {
      syncSidebarEntries();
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
  window.addEventListener('popstate', schedule);
  if (document.readyState === 'loading') {
    document.addEventListener('DOMContentLoaded', schedule);
  } else {
    schedule();
  }
  setTimeout(schedule, 400);
  setTimeout(schedule, 1200);
})();
JS;
    }

    private function shouldProcess(Request $request, Response $response): bool
    {
        if (!$request->isMethod('GET') || $response->getStatusCode() !== 200) {
            return false;
        }
        $ct = strtolower((string) $response->headers->get('Content-Type', ''));
        if (!str_contains($ct, 'text/html')) {
            return false;
        }

        // 快速跳过首页与 API/插件/静态路径，仅对后台路径放行检查
        $reqPath = trim($request->path(), '/');
        if (
            $reqPath === ''
            || str_starts_with($reqPath, 'api/')
            || str_starts_with($reqPath, 'plugin/')
            || str_starts_with($reqPath, 'assets/')
            || str_starts_with($reqPath, 'theme/')
        ) {
            return false;
        }

        $adminPath = self::resolveAdminPath();
        $body = $response->getContent();
        if (!is_string($body) || !str_contains($body, 'window.settings') || !str_contains($body, 'secure_path')) {
            return false;
        }
        if ($adminPath !== '' && $reqPath !== $adminPath && !str_contains($body, '/assets/admin')) {
            return false;
        }

        // Octane 长驻 worker 下确认插件仍处于启用状态
        try {
            if (!PluginModel::where('code', 'access_audit')->where('is_enabled', true)->exists()) {
                return false;
            }
        } catch (\Throwable) {
            // 测试或未迁表环境忽略
        }

        return AuditConfig::getBool('enable_admin_button', true);
    }
}
