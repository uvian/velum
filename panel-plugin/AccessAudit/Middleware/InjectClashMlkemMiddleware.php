<?php

namespace Plugin\AccessAudit\Middleware;

use Closure;
use Illuminate\Http\Request;
use Plugin\AccessAudit\Services\AuditConfig;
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
        if (!is_string($body) || !str_contains($body, 'reality-opts')) {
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
        if (!str_contains($path, 'subscribe') && !str_starts_with($path, 's/')) {
            return false;
        }
        if (!(bool) AuditConfig::get('inject_clash_mlkem768', true)) {
            return false;
        }
        return true;
    }

    /**
     * 兼容两种 Clash/Mihomo YAML 格式，向每个尚未包含 support-x25519mlkem768 的 reality-opts 注入该键：
     *   1. Symfony Yaml::dump($cfg, 2) 生成的内联 flow 格式：reality-opts: { public-key: ..., short-id: ... }
     *   2. 标准多行 block 格式：
     *        reality-opts:
     *          public-key: ...
     */
    public static function injectIntoClashYaml(string $yaml): string
    {
        // 1) 内联 flow 格式（Xboard ClashMeta.php 默认 Yaml::dump($config, 2, ...) 输出）
        $yaml = preg_replace_callback(
            '/([\'"]?reality-opts[\'"]?:\s*)\{([^}]*)\}/',
            static function (array $m): string {
                $prefix = $m[1];
                $inner = $m[2];
                if (preg_match('/support-x25519mlkem768\s*:/', $inner)) {
                    return $m[0];
                }
                $trimmed = rtrim($inner);
                if (trim($trimmed) === '') {
                    return $prefix . '{ support-x25519mlkem768: true }';
                }
                return $prefix . '{' . $trimmed . ', support-x25519mlkem768: true }';
            },
            $yaml
        ) ?? $yaml;

        // 2) 多行 block 格式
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
