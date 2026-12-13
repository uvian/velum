#!/usr/bin/env php
<?php

declare(strict_types=1);

require_once __DIR__ . '/../panel-plugin/AccessAudit/Services/AlertDispatcher.php';
require_once __DIR__ . '/../panel-plugin/AccessAudit/Services/AuditBlockRules.php';
require_once __DIR__ . '/../panel-plugin/AccessAudit/Services/AuditRuleMatcher.php';

use Plugin\AccessAudit\Services\AlertDispatcher;
use Plugin\AccessAudit\Services\AuditBlockRules;
use Plugin\AccessAudit\Services\AuditRuleMatcher;

$failures = 0;

function assertTrue(bool $cond, string $msg): void
{
    global $failures;
    if (!$cond) {
        fwrite(STDERR, "FAIL: {$msg}\n");
        $failures++;
    }
}

function assertSame(mixed $want, mixed $got, string $msg): void
{
    global $failures;
    if ($want !== $got) {
        fwrite(STDERR, sprintf("FAIL: %s (want=%s got=%s)\n", $msg, var_export($want, true), var_export($got, true)));
        $failures++;
    }
}

// 1) isPublicIp 拦截所有私网、回环、链路本地、CGNAT/阿里云 IMDS、IPv4-mapped IPv6 与保留段
$blockedIps = [
    '0.0.0.0',
    '0.1.2.3',
    '10.0.0.1',
    '100.64.0.1',
    '100.100.100.200', // 阿里云 IMDS
    '100.127.255.254',
    '127.0.0.1',
    '127.255.255.254',
    '169.254.169.254', // AWS/GCP/Azure IMDS
    '172.16.0.1',
    '172.31.255.254',
    '192.0.0.1',
    '192.0.2.1',
    '192.168.1.1',
    '198.18.0.1',
    '224.0.0.1',
    '240.0.0.1',
    '255.255.255.255',
    '::',
    '::1',
    '::ffff:127.0.0.1',
    '::ffff:169.254.169.254',
    '::ffff:100.100.100.200',
    '::ffff:10.0.0.1',
    '64:ff9b::127.0.0.1',
    'fc00::1',
    'fd12:3456::1',
    'fe80::1',
    'ff02::1',
    '2001:db8::1',
    'not-an-ip',
];
foreach ($blockedIps as $ip) {
    assertSame(false, AlertDispatcher::isPublicIp($ip), "isPublicIp({$ip}) must be false");
}

$publicIps = [
    '1.1.1.1',
    '8.8.8.8',
    '93.184.216.34',
    '100.63.255.255',
    '100.128.0.1',
    '2606:4700:4700::1111',
    '::ffff:1.1.1.1',
];
foreach ($publicIps as $ip) {
    assertSame(true, AlertDispatcher::isPublicIp($ip), "isPublicIp({$ip}) must be true");
}

// 2) resolveSafeWebhookTarget 拦截非法 scheme、userinfo、localhost.、双记录投毒
$badUrls = [
    'file:///etc/passwd',
    'gopher://127.0.0.1:6379/_INFO',
    'http://127.0.0.1/hook',
    'http://100.100.100.200/latest/meta-data/',
    'http://169.254.169.254/latest/meta-data/',
    'http://[::ffff:127.0.0.1]/hook',
    'http://localhost./hook',
    'http://sub.localhost/hook',
    'http://metadata.google.internal/computeMetadata/v1/',
    'https://user:pass@hooks.example.com/webhook',
    'https://hooks.example.com:99999/webhook',
];
foreach ($badUrls as $u) {
    $res = AlertDispatcher::resolveSafeWebhookTarget($u, static fn (string $h): array => ['1.1.1.1']);
    assertSame(null, $res, "resolveSafeWebhookTarget({$u}) must reject");
}

// 双记录投毒（同时返回公网 IP 与内网 IP）：必须整条拒绝
$poisoned = AlertDispatcher::resolveSafeWebhookTarget(
    'https://rebind.example.com/hook',
    static fn (string $h): array => ['1.1.1.1', '127.0.0.1']
);
assertSame(null, $poisoned, 'dual-record DNS poisoning must be rejected');

// 3) 合法公网域名返回固定解析目标并生成禁重定向 + CURLOPT_RESOLVE 选项
$target = AlertDispatcher::resolveSafeWebhookTarget(
    'https://open.feishu.cn/open-apis/bot/v2/hook/abc',
    static fn (string $h): array => ['2606:4700:4700::1111', '93.184.216.34']
);
assertTrue(is_array($target), 'valid public webhook target must resolve');
assertSame('open.feishu.cn', $target['host'], 'host must match');
assertSame(443, $target['port'], 'https default port must be 443');
assertSame(['93.184.216.34', '2606:4700:4700::1111'], $target['ips'], 'IPv4 should be ordered before IPv6');
assertSame(false, $target['is_ip'], 'domain target is_ip must be false');

$opts = AlertDispatcher::buildSafeHttpOptions($target);
assertSame(false, $opts['allow_redirects'], 'allow_redirects must be false');
assertSame(false, $opts['curl'][CURLOPT_FOLLOWLOCATION], 'CURLOPT_FOLLOWLOCATION must be false');
assertSame(0, $opts['curl'][CURLOPT_MAXREDIRS], 'CURLOPT_MAXREDIRS must be 0');
assertSame(0, $opts['curl'][CURLOPT_REDIR_PROTOCOLS], 'CURLOPT_REDIR_PROTOCOLS must be 0');
assertTrue(!empty($opts['curl'][CURLOPT_RESOLVE]), 'CURLOPT_RESOLVE must pin validated IPs');
assertTrue(
    str_starts_with($opts['curl'][CURLOPT_RESOLVE][0], 'open.feishu.cn:443:93.184.216.34'),
    'CURLOPT_RESOLVE entry must pin host:port:ip'
);

// 公网字面 IP 不重复写 CURLOPT_RESOLVE，但依然禁用重定向
$ipTarget = AlertDispatcher::resolveSafeWebhookTarget('https://1.1.1.1:8443/hook');
assertTrue(is_array($ipTarget) && $ipTarget['is_ip'] === true, 'public literal IP should pass');
$ipOpts = AlertDispatcher::buildSafeHttpOptions($ipTarget);
assertSame(false, $ipOpts['allow_redirects'], 'literal IP must still disable redirects');
assertTrue(!isset($ipOpts['curl'][CURLOPT_RESOLVE]), 'literal IP does not need CURLOPT_RESOLVE');

// 4) 顺带校验规则编译与匹配器基础契约
$rules = AuditBlockRules::compile([
    'block_rules' => "*.bad.com\n10.0.0.0/8\n# comment\n",
    'violation_rules' => "block:full:evil.org\n",
]);
assertSame(['10.0.0.0/8', 'domain:bad.com', 'full:evil.org'], $rules, 'AuditBlockRules::compile');

$matcher = new AuditRuleMatcher("bad.com\nfull:exact.org\nkeyword:gamble\n");
assertSame('bad.com', $matcher->match('sub.bad.com.'), 'trailing-dot FQDN must still match');
assertSame('full:exact.org', $matcher->match('exact.org'), 'full rule match');
assertSame(null, $matcher->match('sub.exact.org'), 'full rule must not match subdomain');

// 5) 校验 InjectAdminEntryMiddleware 新标签页注入与幂等性
require_once __DIR__ . '/../panel-plugin/AccessAudit/Middleware/InjectAdminEntryMiddleware.php';
$adminHtml = '<!DOCTYPE html><html><head><script>window.settings={secure_path:"admin"};</script></head><body><div id="root"></div></body></html>';
$injected = \Plugin\AccessAudit\Middleware\InjectAdminEntryMiddleware::injectIntoAdminHtml($adminHtml);
assertTrue(str_contains($injected, 'data-access-audit-entry="1"'), 'injected HTML must contain marker');
assertTrue(str_contains($injected, 'xboard-access-audit-nav-entry'), 'injected script must contain nav entry id');
assertTrue(str_contains($injected, '/plugin/access-audit/dashboard'), 'injected script must link to dashboard');
assertTrue(str_contains($injected, "target = '_blank'"), 'injected links must open in a new tab');
assertTrue(str_contains($injected, "rel = 'noopener'"), 'injected links must set rel=noopener');
assertTrue(str_contains($injected, '在新标签页打开访问审计看板'), 'injected links must set descriptive title');
assertTrue(str_contains($injected, 'EXT_LINK_SVG'), 'injected script must include external-link SVG icon');
assertSame($injected, \Plugin\AccessAudit\Middleware\InjectAdminEntryMiddleware::injectIntoAdminHtml($injected), 'injectIntoAdminHtml must be idempotent');

$userHtml = '<!DOCTYPE html><html><head><script>window.settings={title:"User"};</script></head><body></body></html>';
assertSame($userHtml, \Plugin\AccessAudit\Middleware\InjectAdminEntryMiddleware::injectIntoAdminHtml($userHtml), 'non-admin HTML must not be modified');

// 6) 校验 dashboard.blade.php 结构、零内联事件、零外链 CDN、零 scrollIntoView 与零原生 confirm
$dashHtml = file_get_contents(__DIR__ . '/../panel-plugin/AccessAudit/resources/views/dashboard.blade.php');
assertTrue(is_string($dashHtml) && $dashHtml !== '', 'dashboard.blade.php must be readable');
assertSame(0, preg_match('/\s(onclick|onchange|oninput)\s*=/i', $dashHtml), 'dashboard must not contain inline event handlers');
assertSame(0, preg_match('/scrollIntoView/i', $dashHtml), 'dashboard must not call scrollIntoView');
assertSame(0, preg_match('/\bconfirm\s*\(/i', $dashHtml), 'dashboard must not call native confirm()');
assertSame(0, preg_match('/<(script|link)[^>]+(src|href)\s*=\s*["\']https?:\/\//i', $dashHtml), 'dashboard must not reference external CDNs');
foreach (['id="panel-overview"', 'id="panel-profile"', 'id="panel-logs"', 'id="uaCombobox"', 'id="confirmModal"', 'URLSearchParams', 'history.replaceState'] as $needle) {
    assertTrue(str_contains($dashHtml, $needle), "dashboard must contain {$needle}");
}

if ($failures > 0) {
    fwrite(STDERR, "AccessAudit PHP tests failed: {$failures} error(s)\n");
    exit(1);
}
echo "AccessAudit PHP unit tests ok\n";
