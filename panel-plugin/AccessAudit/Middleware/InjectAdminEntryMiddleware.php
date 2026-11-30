<?php

namespace Plugin\AccessAudit\Middleware;

use App\Models\Plugin as PluginModel;
use Closure;
use Illuminate\Http\Request;
use Plugin\AccessAudit\Services\AuditConfig;
use Symfony\Component\HttpFoundation\Response;

/**
 * 零修改官方 Xboard 源码，在管理后台 SPA 页面（admin.blade.php）中注入轻量入口脚本，
 * 自动在左侧导航栏与 AccessAudit 插件卡片上渲染「打开审计看板」一键跳转按钮。
 */
class InjectAdminEntryMiddleware
{
    public const MARKER = 'data-access-audit-entry="1"';
    public const SCRIPT_TAG = '<script defer data-access-audit-entry="1" src="/plugin/access-audit/admin-entry.js?v=1.1.0"></script>';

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
        // 双重指纹确认是 Xboard 管理后台 SPA，绝不误改用户前端或其它页面
        if (!str_contains($html, 'window.settings') || !str_contains($html, 'secure_path')) {
            return $html;
        }
        $pos = strripos($html, '</body>');
        if ($pos === false) {
            return $html;
        }
        return substr($html, 0, $pos) . "\n" . self::SCRIPT_TAG . "\n" . substr($html, $pos);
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

        $reqPath = trim($request->path(), '/');
        $adminPath = self::resolveAdminPath();
        if ($adminPath === '' || $reqPath !== $adminPath) {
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
