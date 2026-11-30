<?php

namespace Plugin\AccessAudit\Services;

/**
 * 将插件配置中的 `block_rules`（以及 `violation_rules` 中带 `block:` 前缀的条目）
 * 编译为规范化、去重、排序后的 Xray 路由拦截规则列表，供 xboard-core 定时增量拉取。
 */
class AuditBlockRules
{
    private const MAX_RULES = 5000;
    private const MAX_RULE_LEN = 256;

    /**
     * @param array<string, mixed> $cfg
     * @return array<int, string>
     */
    public static function compile(array $cfg): array
    {
        $rawCandidates = [];

        $blockText = (string) ($cfg['block_rules'] ?? '');
        foreach (preg_split('/\r\n|\r|\n/', $blockText) ?: [] as $line) {
            $line = trim($line);
            if ($line === '' || str_starts_with($line, '#')) {
                continue;
            }
            if (stripos($line, 'block:') === 0) {
                $line = trim(substr($line, 6));
            }
            if ($line !== '') {
                $rawCandidates[] = $line;
            }
        }

        // 同时支持在 violation_rules 里用 `block:` 前缀一处配置（既标红告警又节点阻断）
        $violationText = (string) ($cfg['violation_rules'] ?? '');
        foreach (preg_split('/\r\n|\r|\n/', $violationText) ?: [] as $line) {
            $line = trim($line);
            if ($line === '' || str_starts_with($line, '#')) {
                continue;
            }
            if (stripos($line, 'block:') === 0) {
                $body = trim(substr($line, 6));
                if ($body !== '') {
                    $rawCandidates[] = $body;
                }
            }
        }

        $set = [];
        foreach ($rawCandidates as $item) {
            $norm = self::normalizeRule($item);
            if ($norm !== null) {
                $set[$norm] = true;
                if (count($set) >= self::MAX_RULES) {
                    break;
                }
            }
        }

        $out = array_keys($set);
        sort($out, SORT_STRING);
        return $out;
    }

    /**
     * @param array<int, string> $rules
     */
    public static function etag(array $rules): string
    {
        $encoded = json_encode($rules, JSON_UNESCAPED_SLASHES | JSON_UNESCAPED_UNICODE);
        return '"' . sha1($encoded === false ? '' : $encoded) . '"';
    }

    public static function normalizeRule(string $raw): ?string
    {
        $item = trim($raw);
        if ($item === '' || strlen($item) > self::MAX_RULE_LEN || preg_match('/[\x00-\x1F\x7F]/', $item)) {
            return null;
        }

        $lower = strtolower($item);

        // regex: 自动归一到 Xray 语法 regexp:
        if (str_starts_with($lower, 'regex:')) {
            $expr = trim(substr($item, 6));
            return $expr !== '' ? 'regexp:' . $expr : null;
        }
        if (str_starts_with($lower, 'regexp:')) {
            $expr = trim(substr($item, 7));
            return $expr !== '' ? 'regexp:' . $expr : null;
        }
        if (str_starts_with($lower, 'keyword:')) {
            $kw = trim(substr($lower, 8));
            return $kw !== '' ? 'keyword:' . $kw : null;
        }
        if (str_starts_with($lower, 'full:')) {
            $dom = rtrim(ltrim(trim(substr($lower, 5)), '.'), '.');
            return $dom !== '' ? 'full:' . $dom : null;
        }
        if (str_starts_with($lower, 'domain:')) {
            $dom = rtrim(ltrim(trim(substr($lower, 7)), '*.'), '.');
            return $dom !== '' ? 'domain:' . $dom : null;
        }
        if (str_starts_with($lower, 'geosite:')) {
            $tag = trim(substr($lower, 8));
            return $tag !== '' ? 'geosite:' . $tag : null;
        }
        if (str_starts_with($lower, 'geoip:')) {
            $tag = trim(substr($lower, 6));
            return $tag !== '' ? 'geoip:' . $tag : null;
        }

        // CIDR（IPv4/IPv6）
        if (str_contains($item, '/')) {
            $parts = explode('/', $item, 2);
            if (count($parts) === 2 && filter_var($parts[0], FILTER_VALIDATE_IP) !== false && ctype_digit($parts[1])) {
                $prefix = (int) $parts[1];
                $maxPrefix = str_contains($parts[0], ':') ? 128 : 32;
                if ($prefix >= 0 && $prefix <= $maxPrefix) {
                    return strtolower($parts[0]) . '/' . $prefix;
                }
            }
            return null;
        }

        // 纯 IP
        $bare = trim($item, '[]');
        if (filter_var($bare, FILTER_VALIDATE_IP) !== false) {
            return strtolower($bare);
        }

        // 普通域名 / 通配后缀（*.example.com / example.com）
        $dom = rtrim(ltrim($lower, '*.'), '.');
        if ($dom === '' || preg_match('/\s/', $dom)) {
            return null;
        }
        return 'domain:' . $dom;
    }
}
