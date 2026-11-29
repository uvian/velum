<?php

namespace Plugin\AccessAudit\Middleware;

use App\Services\Plugin\PluginConfigService;
use Closure;
use Illuminate\Http\Request;
use Symfony\Component\HttpFoundation\Response;

/**
 * 零修改官方 Xboard 源码，为 Clash / Mihomo 订阅中的 REALITY 节点自动补齐
 * `support-x25519mlkem768: true`，使新版 Mihomo 能直连 Xray-core v26.9.9+ 严格模式服务端。
 */
class InjectClashMlkemMiddleware
{
    public function handle(Request $request, Closure $next): Response
    {
        /** @var Response $response */
        $response = $next($request);

        if (!$this->shouldProcess($request, $response)) {
            return $response;
        }

        $body = $response->getContent();
        if (!is_string($body) || !str_contains($body, 'reality-opts:')) {
            return $response;
        }

        $patched = self::injectIntoClashYaml($body);
        if ($patched !== $body) {
            $response->setContent($patched);
            if ($response->headers->has('Content-Length')) {
                $response->headers->set('Content-Length', (string) strlen($patched));
            }
        }

        return $response;
    }

    private function shouldProcess(Request $request, Response $response): bool
    {
        if ($response->getStatusCode() !== 200) {
            return false;
        }
        $path = trim($request->path(), '/');
        if (!str_ends_with($path, 'client/subscribe')) {
            return false;
        }
        try {
            $cfg = app(PluginConfigService::class)->getConfig('access_audit');
            if (array_key_exists('inject_clash_mlkem768', $cfg) && !$cfg['inject_clash_mlkem768']) {
                return false;
            }
        } catch (\Throwable) {
            // 插件尚未初始化配置时保持默认开启
        }
        return true;
    }

    /**
     * 逐行扫描 YAML，向每个尚未包含 support-x25519mlkem768 的 reality-opts 块追加该键。
     */
    public static function injectIntoClashYaml(string $yaml): string
    {
        $eol = str_contains($yaml, "\r\n") ? "\r\n" : "\n";
        $lines = explode($eol, $yaml);
        $count = count($lines);
        $out = [];

        for ($i = 0; $i < $count; $i++) {
            $line = $lines[$i];
            $out[] = $line;

            if (!preg_match('/^(\s*)reality-opts:\s*$/', $line, $m)) {
                continue;
            }
            $baseIndent = strlen($m[1]);
            $childIndent = null;
            $hasKey = false;
            $j = $i + 1;

            while ($j < $count) {
                $next = $lines[$j];
                if (trim($next) === '') {
                    $j++;
                    continue;
                }
                $indent = strlen($next) - strlen(ltrim($next, " \t"));
                if ($indent <= $baseIndent) {
                    break;
                }
                if ($childIndent === null) {
                    $childIndent = substr($next, 0, $indent);
                }
                if (preg_match('/^\s*support-x25519mlkem768\s*:/', $next)) {
                    $hasKey = true;
                }
                $j++;
            }

            if (!$hasKey) {
                $indentStr = $childIndent ?? ($m[1] . '  ');
                $out[] = $indentStr . 'support-x25519mlkem768: true';
            }
        }

        return implode($eol, $out);
    }
}
