<?php

namespace Plugin\AccessAudit\Middleware;

use App\Models\Plugin as PluginModel;
use Closure;
use Illuminate\Http\Request;
use Plugin\AccessAudit\Services\AuditConfig;
use Symfony\Component\HttpFoundation\Response;

/**
 * 零修改官方 Xboard 源码，提供两层后量子订阅增强：
 *   1. Clash / Mihomo YAML：自动为 REALITY 节点补齐 `support-x25519mlkem768: true`，
 *      使新版 Mihomo 能直连 Xray-core v26.9.9+ 严格模式服务端。
 *   2. 按客户端 User-Agent 精准注入后量子参数（`pqv` ML-DSA-65 公钥 / `encryption` VLESS Post-Quantum Encryption）：
 *      仅对支持后量子特性的现代客户端（v2rayN/v2rayNG/Shadowrocket/Hiddify/Happ/NekoBox/Streisand/Karing/Mihomo）生效，
 *      老客户端保持原订阅零破坏。
 */
class InjectClashMlkemMiddleware
{
    /** @var array<int, string> 支持 VLESS pqv / VLESS Encryption URI 的现代客户端 UA 关键词 */
    private const PQC_URI_UA_TOKENS = [
        'v2rayn',
        'v2rayng',
        'shadowrocket',
        'hiddify',
        'happ',
        'nekobox',
        'nekoray',
        'streisand',
        'karing',
        'xray',
    ];

    /** @var array<int, string> 支持 ClashMeta / Mihomo 后量子特性的现代客户端 UA 关键词 */
    private const PQC_CLASH_UA_TOKENS = [
        'mihomo',
        'clash-verge',
        'clash.meta',
        'clashmeta',
        'flclash',
        'stash',
        'karing',
        'hiddify',
    ];

    public function handle(Request $request, Closure $next): Response
    {
        /** @var Response $response */
        $response = $next($request);

        if (!$this->isSubscribeCandidate($request, $response)) {
            return $response;
        }

        $body = $response->getContent();
        if (!is_string($body) || $body === '') {
            return $response;
        }

        $cfg = AuditConfig::all();
        $ua = (string) $request->header('User-Agent', '');
        $patched = self::enhanceSubscription($body, $ua, $cfg);

        if ($patched !== $body) {
            $response->setContent($patched);
            if ($response->headers->has('Content-Length')) {
                $response->headers->set('Content-Length', (string) strlen($patched));
            }
        }

        return $response;
    }

    /**
     * 纯函数入口（便于脱离 Laravel 单元测试）：按配置与客户端 UA 执行订阅增强。
     *
     * @param array<string, mixed> $cfg
     */
    public static function enhanceSubscription(string $body, string $userAgent, array $cfg): string
    {
        $injectClashMlkem = AuditConfig::toBool($cfg['inject_clash_mlkem768'] ?? true, true);
        $injectPqcUri = AuditConfig::toBool($cfg['inject_pqc_vless_uri'] ?? false, false);
        $overrides = $injectPqcUri
            ? self::parsePqcOverrides((string) ($cfg['pqc_subscription_overrides'] ?? ''))
            : [];

        $patched = $body;

        // 1) Clash / Mihomo YAML 订阅
        if (str_contains($patched, 'reality-opts') || str_contains($patched, 'proxies:')) {
            if ($injectClashMlkem && str_contains($patched, 'reality-opts')) {
                $patched = self::injectIntoClashYaml($patched);
            }
            if (!empty($overrides) && self::isModernClashPqcClient($userAgent)) {
                $patched = self::injectPqcIntoClashYaml($patched, $overrides);
            }
            return $patched;
        }

        // 2) 明文或 Base64 编码的 VLESS URI 订阅（仅针对 PQC 现代客户端 UA）
        if (!empty($overrides) && self::isModernPqcUriClient($userAgent)) {
            $patched = self::injectPqcIntoUriSubscription($patched, $overrides);
        }

        return $patched;
    }

    public static function isModernPqcUriClient(string $userAgent): bool
    {
        $ua = strtolower(trim($userAgent));
        if ($ua === '') {
            return false;
        }
        foreach (self::PQC_URI_UA_TOKENS as $tok) {
            if (str_contains($ua, $tok)) {
                return true;
            }
        }
        return false;
    }

    public static function isModernClashPqcClient(string $userAgent): bool
    {
        $ua = strtolower(trim($userAgent));
        if ($ua === '') {
            return false;
        }
        foreach (self::PQC_CLASH_UA_TOKENS as $tok) {
            if (str_contains($ua, $tok)) {
                return true;
            }
        }
        return false;
    }

    /**
     * 解析 `pqc_subscription_overrides` 多行规则：
     *   <match> | pqv=<mldsa65Verify> | enc=<vlessEncryption>
     *
     * @return array<int, array{match: string, pqv: string, enc: string}>
     */
    public static function parsePqcOverrides(string $raw): array
    {
        $out = [];
        foreach (preg_split('/\r\n|\r|\n/', $raw) ?: [] as $line) {
            $line = trim($line);
            if ($line === '' || str_starts_with($line, '#')) {
                continue;
            }
            $parts = array_map('trim', explode('|', $line));
            if (count($parts) < 2 || $parts[0] === '') {
                continue;
            }
            $rule = ['match' => $parts[0], 'pqv' => '', 'enc' => ''];
            for ($i = 1; $i < count($parts); $i++) {
                $seg = $parts[$i];
                if (stripos($seg, 'pqv=') === 0) {
                    $rule['pqv'] = trim(substr($seg, 4));
                } elseif (stripos($seg, 'enc=') === 0) {
                    $rule['enc'] = trim(substr($seg, 4));
                } elseif (stripos($seg, 'encryption=') === 0) {
                    $rule['enc'] = trim(substr($seg, 11));
                }
            }
            if ($rule['pqv'] !== '' || $rule['enc'] !== '') {
                $out[] = $rule;
            }
        }
        return $out;
    }

    /**
     * @param array<int, array{match: string, pqv: string, enc: string}> $overrides
     */
    public static function injectPqcIntoUriSubscription(string $body, array $overrides): string
    {
        if (str_contains($body, 'vless://')) {
            return self::rewriteVlessLines($body, $overrides);
        }

        $trimmed = trim($body);
        if ($trimmed === '' || str_contains($trimmed, '://') || !preg_match('/^[A-Za-z0-9+\/=\r\n]+$/', $trimmed)) {
            return $body;
        }
        $decoded = base64_decode($trimmed, true);
        if ($decoded === false || !str_contains($decoded, 'vless://')) {
            return $body;
        }
        $rewritten = self::rewriteVlessLines($decoded, $overrides);
        if ($rewritten === $decoded) {
            return $body;
        }
        return base64_encode($rewritten);
    }

    /**
     * @param array<int, array{match: string, pqv: string, enc: string}> $overrides
     */
    private static function rewriteVlessLines(string $text, array $overrides): string
    {
        $eol = str_contains($text, "\r\n") ? "\r\n" : "\n";
        $lines = explode($eol, $text);
        $changedAny = false;

        foreach ($lines as $idx => $line) {
            $trimmed = trim($line);
            if (!str_starts_with(strtolower($trimmed), 'vless://')) {
                continue;
            }
            $rewritten = self::rewriteSingleVlessUri($trimmed, $overrides);
            if ($rewritten !== $trimmed) {
                $lines[$idx] = $rewritten;
                $changedAny = true;
            }
        }

        return $changedAny ? implode($eol, $lines) : $text;
    }

    /**
     * @param array<int, array{match: string, pqv: string, enc: string}> $overrides
     */
    private static function rewriteSingleVlessUri(string $uri, array $overrides): string
    {
        $hashPos = strpos($uri, '#');
        $fragment = $hashPos !== false ? substr($uri, $hashPos + 1) : '';
        $beforeHash = $hashPos !== false ? substr($uri, 0, $hashPos) : $uri;

        $qPos = strpos($beforeHash, '?');
        $base = $qPos !== false ? substr($beforeHash, 0, $qPos) : $beforeHash;
        $queryStr = $qPos !== false ? substr($beforeHash, $qPos + 1) : '';

        $params = [];
        if ($queryStr !== '') {
            parse_str($queryStr, $params);
        }

        $haystack = strtolower(rawurldecode($fragment) . ' ' . $base . ' ' . (string) ($params['sni'] ?? ''));
        $matched = self::matchOverride($haystack, $overrides);
        if ($matched === null) {
            return $uri;
        }

        $changed = false;
        $security = strtolower((string) ($params['security'] ?? ''));
        if ($matched['pqv'] !== '' && $security === 'reality' && empty($params['pqv'])) {
            $params['pqv'] = $matched['pqv'];
            $changed = true;
        }
        if ($matched['enc'] !== '') {
            $curEnc = strtolower(trim((string) ($params['encryption'] ?? '')));
            if ($curEnc === '' || $curEnc === 'none') {
                $params['encryption'] = $matched['enc'];
                $changed = true;
            }
        }
        if (!$changed) {
            return $uri;
        }

        $newQuery = http_build_query($params, '', '&', PHP_QUERY_RFC3986);
        return $base . '?' . $newQuery . ($hashPos !== false ? '#' . $fragment : '');
    }

    /**
     * 为 ClashMeta / Mihomo YAML 中的匹配 VLESS 节点注入 `encryption`（VLESS Post-Quantum Encryption）。
     *
     * @param array<int, array{match: string, pqv: string, enc: string}> $overrides
     */
    public static function injectPqcIntoClashYaml(string $yaml, array $overrides): string
    {
        return preg_replace_callback(
            '/^(\s*-\s*\{)([^\r\n]+)(\}\s*)$/m',
            static function (array $m) use ($overrides): string {
                $inner = $m[2];
                if (!preg_match('/\btype\s*:\s*[\'"]?vless[\'"]?\b/i', $inner)) {
                    return $m[0];
                }
                $matched = self::matchOverride(strtolower($inner), $overrides);
                if ($matched === null || $matched['enc'] === '') {
                    return $m[0];
                }
                $safeEnc = str_replace(['"', '\\', "\r", "\n"], '', $matched['enc']);
                if (preg_match('/\bencryption\s*:\s*[\'"]?none[\'"]?/i', $inner)) {
                    $inner = preg_replace('/\bencryption\s*:\s*[\'"]?none[\'"]?/i', 'encryption: "' . $safeEnc . '"', $inner, 1) ?? $inner;
                    return $m[1] . $inner . $m[3];
                }
                if (preg_match('/\bencryption\s*:/i', $inner)) {
                    return $m[0];
                }
                return $m[1] . rtrim($inner, " \t,") . ', encryption: "' . $safeEnc . '" ' . $m[3];
            },
            $yaml
        ) ?? $yaml;
    }

    /**
     * @param array<int, array{match: string, pqv: string, enc: string}> $overrides
     * @return array{match: string, pqv: string, enc: string}|null
     */
    private static function matchOverride(string $haystackLower, array $overrides): ?array
    {
        foreach ($overrides as $rule) {
            if ($rule['match'] === '*' || str_contains($haystackLower, strtolower($rule['match']))) {
                return $rule;
            }
        }
        return null;
    }

    private function isSubscribeCandidate(Request $request, Response $response): bool
    {
        if ($response->getStatusCode() !== 200) {
            return false;
        }
        $path = trim($request->path(), '/');
        if (!str_contains($path, 'subscribe') && !str_starts_with($path, 's/')) {
            return false;
        }
        // 绝不处理 JSON / HTML / 二进制响应，防止误伤 JSON API 响应体
        $ct = strtolower((string) $response->headers->get('Content-Type', ''));
        if ($ct !== '' && (str_contains($ct, 'json') || str_contains($ct, 'html') || str_contains($ct, 'octet-stream'))) {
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
                $trimmed = rtrim($inner, " \t\r\n,");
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
                $trimmedNext = trim($next);
                if ($trimmedNext === '' || str_starts_with($trimmedNext, '#')) {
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
