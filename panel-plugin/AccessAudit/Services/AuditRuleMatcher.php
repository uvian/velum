<?php

namespace Plugin\AccessAudit\Services;

/**
 * 违规域名规则匹配器。
 * 每行一条规则（忽略空行和 # 注释）：
 *   - 精确/子域匹配：badsite.com（同时匹配 badsite.com 与 *.badsite.com）
 *   - 通配前缀：*.badsite.com
 *   - 关键词：keyword:gambling
 *   - 正则：regex:^bad[0-9]+\.example\.com$（限制长度与 PCRE 回溯上限防 ReDoS）
 */
class AuditRuleMatcher
{
    private const MAX_REGEX_LEN = 256;
    private const PCRE_BACKTRACK_LIMIT = '10000';
    private const PCRE_RECURSION_LIMIT = '100';

    /** @var array<int, array{type:string, pattern:string, raw:string}> */
    private array $rules = [];

    public function __construct(string $rawRules)
    {
        foreach (preg_split('/\r\n|\r|\n/', $rawRules) ?: [] as $line) {
            $line = trim($line);
            if ($line === '' || str_starts_with($line, '#')) {
                continue;
            }
            $rawLine = $line;
            if (stripos($line, 'block:') === 0) {
                $line = trim(substr($line, 6));
                if ($line === '') {
                    continue;
                }
            }
            $lower = strtolower($line);
            if (str_starts_with($lower, 'keyword:')) {
                $kw = trim(substr($lower, 8));
                if ($kw !== '') {
                    $this->rules[] = ['type' => 'keyword', 'pattern' => $kw, 'raw' => $rawLine];
                }
                continue;
            }
            if (str_starts_with($lower, 'regex:') || str_starts_with($lower, 'regexp:')) {
                $prefixLen = str_starts_with($lower, 'regexp:') ? 7 : 6;
                $expr = trim(substr($line, $prefixLen));
                if ($expr === '' || strlen($expr) > self::MAX_REGEX_LEN || str_contains($expr, "\0")) {
                    continue;
                }
                // 使用 ~ 作为分隔符并仅转义未被转义的 ~，避免破坏用户正则中的 \/
                $escaped = preg_replace('/(?<!\\\\)~/', '\\~', $expr);
                if ($escaped === null) {
                    continue;
                }
                $delimited = '~' . $escaped . '~i';
                if (@preg_match($delimited, '') !== false) {
                    $this->rules[] = ['type' => 'regex', 'pattern' => $delimited, 'raw' => $rawLine];
                }
                continue;
            }
            if (str_starts_with($lower, 'full:')) {
                $exact = rtrim(ltrim(trim(substr($lower, 5)), '.'), '.');
                if ($exact !== '') {
                    $this->rules[] = ['type' => 'full', 'pattern' => $exact, 'raw' => $rawLine];
                }
                continue;
            }
            if (str_starts_with($lower, 'domain:')) {
                $line = trim(substr($lower, 7));
                $lower = strtolower($line);
            }
            // 域名规则：剥离末尾点与 *. 前缀，统一小写
            $domain = rtrim(ltrim($lower, '*.'), '.');
            if ($domain !== '') {
                $this->rules[] = ['type' => 'domain', 'pattern' => $domain, 'raw' => $rawLine];
            }
        }
    }

    /**
     * 命中时返回命中的原始规则文本，未命中返回 null。
     */
    public function match(string $host): ?string
    {
        // 剥离 FQDN 末尾点（如 blocked.com.），防止尾部点绕过域名规则
        $h = rtrim(strtolower(trim($host)), '.');
        if ($h === '' || empty($this->rules)) {
            return null;
        }
        foreach ($this->rules as $r) {
            switch ($r['type']) {
                case 'full':
                    if ($h === $r['pattern']) {
                        return $r['raw'];
                    }
                    break;
                case 'domain':
                    if ($h === $r['pattern'] || str_ends_with($h, '.' . $r['pattern'])) {
                        return $r['raw'];
                    }
                    break;
                case 'keyword':
                    if (str_contains($h, $r['pattern'])) {
                        return $r['raw'];
                    }
                    break;
                case 'regex':
                    if ($this->safeRegexMatch($r['pattern'], $h)) {
                        return $r['raw'];
                    }
                    break;
            }
        }
        return null;
    }

    private function safeRegexMatch(string $pattern, string $subject): bool
    {
        $prevBacktrack = ini_get('pcre.backtrack_limit');
        $prevRecursion = ini_get('pcre.recursion_limit');
        @ini_set('pcre.backtrack_limit', self::PCRE_BACKTRACK_LIMIT);
        @ini_set('pcre.recursion_limit', self::PCRE_RECURSION_LIMIT);
        try {
            return @preg_match($pattern, $subject) === 1;
        } finally {
            if ($prevBacktrack !== false) {
                @ini_set('pcre.backtrack_limit', (string) $prevBacktrack);
            }
            if ($prevRecursion !== false) {
                @ini_set('pcre.recursion_limit', (string) $prevRecursion);
            }
        }
    }
}
