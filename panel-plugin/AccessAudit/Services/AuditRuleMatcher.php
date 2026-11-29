<?php

namespace Plugin\AccessAudit\Services;

/**
 * 违规域名规则匹配器：
 *   - 空行和 # 开头为注释
 *   - keyword:xxx   -> 子串匹配
 *   - regex:...     -> 正则匹配（自动防无效正则崩溃）
 *   - *.example.com -> 匹配 example.com 及其任意子域名
 *   - example.com   -> 精确匹配或后缀匹配（.example.com）
 */
class AuditRuleMatcher
{
    /** @var array<int, array{type: string, raw: string, pattern: string}> */
    private array $rules = [];

    public function __construct(string $rawRules)
    {
        $lines = preg_split('/\r\n|\r|\n/', $rawRules) ?: [];
        foreach ($lines as $line) {
            $trimmed = trim($line);
            if ($trimmed === '' || str_starts_with($trimmed, '#')) {
                continue;
            }
            if (str_starts_with($trimmed, 'keyword:')) {
                $kw = strtolower(trim(substr($trimmed, 8)));
                if ($kw !== '') {
                    $this->rules[] = ['type' => 'keyword', 'raw' => $trimmed, 'pattern' => $kw];
                }
                continue;
            }
            if (str_starts_with($trimmed, 'regex:')) {
                $expr = trim(substr($trimmed, 6));
                if ($expr !== '') {
                    $delimited = '/' . str_replace('/', '\/', $expr) . '/i';
                    if (@preg_match($delimited, '') !== false) {
                        $this->rules[] = ['type' => 'regex', 'raw' => $trimmed, 'pattern' => $delimited];
                    }
                }
                continue;
            }
            $domain = strtolower(ltrim($trimmed, '*.'));
            if ($domain !== '') {
                $this->rules[] = ['type' => 'domain', 'raw' => $trimmed, 'pattern' => $domain];
            }
        }
    }

    public function match(string $host): ?string
    {
        if (empty($this->rules) || $host === '') {
            return null;
        }
        $h = strtolower(trim($host));
        foreach ($this->rules as $r) {
            $hit = match ($r['type']) {
                'keyword' => str_contains($h, $r['pattern']),
                'regex' => preg_match($r['pattern'], $h) === 1,
                'domain' => $h === $r['pattern'] || str_ends_with($h, '.' . $r['pattern']),
                default => false,
            };
            if ($hit) {
                return mb_substr($r['raw'], 0, 128);
            }
        }
        return null;
    }
}
