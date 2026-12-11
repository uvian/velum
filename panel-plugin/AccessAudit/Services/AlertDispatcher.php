<?php

namespace Plugin\AccessAudit\Services;

use App\Models\User;
use App\Services\TelegramService;
use Illuminate\Support\Facades\Cache;
use Illuminate\Support\Facades\Http;
use Illuminate\Support\Facades\Log;

/**
 * 多渠道违规访问告警分发器：
 * - Telegram（复用 Xboard 原生 TelegramService）
 * - Webhook（企业微信 / 飞书 / Discord / Bark / Generic JSON），内置 SSRF 内网地址阻断与 10 分钟去重。
 */
class AlertDispatcher
{
    /**
     * @param array<int, array{user_id:int, node_id:int, host:string, port:int, rule:string, hits:int}> $alerts
     * @param array<string, mixed> $cfg
     */
    public static function dispatch(array $alerts, array $cfg): void
    {
        if (empty($alerts)) {
            return;
        }
        $useTg = AuditConfig::toBool($cfg['alert_telegram'] ?? false, false) && class_exists(TelegramService::class);
        $webhookUrl = trim((string) ($cfg['alert_webhook_url'] ?? ''));
        $useWebhook = $webhookUrl !== '' && self::isSafeWebhookUrl($webhookUrl);
        if (!$useTg && !$useWebhook) {
            return;
        }

        $uids = array_values(array_unique(array_column($alerts, 'user_id')));
        $emails = [];
        try {
            $emails = User::query()
                ->whereIn('id', $uids)
                ->pluck('email', 'id')
                ->all();
        } catch (\Throwable $e) {
            Log::warning('AccessAudit: failed to batch-load user emails for alert: ' . $e->getMessage());
        }

        $tg = $useTg ? new TelegramService() : null;
        $whType = self::resolveWebhookType((string) ($cfg['alert_webhook_type'] ?? 'auto'), $webhookUrl);
        $whSecret = trim((string) ($cfg['alert_webhook_secret'] ?? ''));

        foreach ($alerts as $a) {
            $dedupKey = sprintf('access_audit:alert:%d:%s', $a['user_id'], md5($a['host']));
            if (!Cache::add($dedupKey, 1, 600)) {
                continue;
            }
            $email = (string) ($emails[$a['user_id']] ?? ('UID#' . $a['user_id']));
            $anyOk = false;

            if ($tg !== null) {
                $msg = sprintf(
                    "⚠️ <b>违规访问审计告警</b>\n用户：%s (ID: %d)\n节点：#%d\n目标：%s:%d（命中 %d 次）\n规则：%s",
                    htmlspecialchars($email, ENT_QUOTES, 'UTF-8'),
                    $a['user_id'],
                    $a['node_id'],
                    htmlspecialchars($a['host'], ENT_QUOTES, 'UTF-8'),
                    $a['port'],
                    $a['hits'],
                    htmlspecialchars($a['rule'], ENT_QUOTES, 'UTF-8')
                );
                try {
                    $tg->sendMessageWithAdmin($msg);
                    $anyOk = true;
                } catch (\Throwable $e) {
                    Log::warning('AccessAudit: Telegram alert failed: ' . $e->getMessage());
                }
            }

            if ($useWebhook) {
                try {
                    self::postWebhook($webhookUrl, $whType, $whSecret, [
                        'title' => '违规访问审计告警',
                        'user_email' => $email,
                        'user_id' => $a['user_id'],
                        'node_id' => $a['node_id'],
                        'target_host' => $a['host'],
                        'target_port' => $a['port'],
                        'hits' => $a['hits'],
                        'rule' => $a['rule'],
                        'time' => date('Y-m-d H:i:s'),
                    ]);
                    $anyOk = true;
                } catch (\Throwable $e) {
                    Log::warning('AccessAudit: Webhook alert failed: ' . $e->getMessage());
                }
            }

            if (!$anyOk) {
                Cache::forget($dedupKey);
            }
        }
    }

    /**
     * 向已配置的 Telegram / Webhook 发送一条连通性测试告警。
     *
     * @param array<string, mixed> $cfg
     * @return array<string, mixed>
     */
    public static function sendTest(array $cfg): array
    {
        $results = [];
        $useTg = AuditConfig::toBool($cfg['alert_telegram'] ?? false, false);
        $webhookUrl = trim((string) ($cfg['alert_webhook_url'] ?? ''));

        if ($useTg && class_exists(TelegramService::class)) {
            try {
                $tg = new TelegramService();
                $tg->sendMessageWithAdmin("✅ <b>AccessAudit 告警通道测试</b>\n时间：" . date('Y-m-d H:i:s') . "\n状态：Telegram 告警通道连通正常。");
                $results['telegram'] = ['ok' => true, 'message' => 'Telegram 推送成功'];
            } catch (\Throwable $e) {
                $results['telegram'] = ['ok' => false, 'message' => $e->getMessage()];
            }
        }

        if ($webhookUrl !== '') {
            if (!self::isSafeWebhookUrl($webhookUrl)) {
                $results['webhook'] = ['ok' => false, 'message' => 'Webhook 地址不合法或指向内网/回环地址（已拒绝以防 SSRF）'];
            } else {
                $whType = self::resolveWebhookType((string) ($cfg['alert_webhook_type'] ?? 'auto'), $webhookUrl);
                $whSecret = trim((string) ($cfg['alert_webhook_secret'] ?? ''));
                try {
                    self::postWebhook($webhookUrl, $whType, $whSecret, [
                        'title' => 'AccessAudit 告警通道测试',
                        'user_email' => 'admin@test',
                        'user_id' => 0,
                        'node_id' => 0,
                        'target_host' => 'test.access-audit.local',
                        'target_port' => 443,
                        'hits' => 1,
                        'rule' => 'connectivity-test',
                        'time' => date('Y-m-d H:i:s'),
                    ]);
                    $results['webhook'] = ['ok' => true, 'type' => $whType, 'message' => "Webhook ({$whType}) 推送成功"];
                } catch (\Throwable $e) {
                    $results['webhook'] = ['ok' => false, 'type' => $whType, 'message' => $e->getMessage()];
                }
            }
        }

        if (empty($results)) {
            return [
                'ok' => false,
                'message' => '尚未开启 Telegram 告警或填写 Webhook 地址，请先在 Xboard 插件配置中启用至少一项通道。',
                'channels' => $results,
            ];
        }

        $allOk = true;
        foreach ($results as $r) {
            if (empty($r['ok'])) {
                $allOk = false;
                break;
            }
        }
        return [
            'ok' => $allOk,
            'message' => $allOk ? '全部已启用告警通道测试推送成功' : '部分告警通道推送失败，请检查配置',
            'channels' => $results,
        ];
    }

    public static function resolveWebhookType(string $configured, string $url): string
    {
        $c = strtolower(trim($configured));
        if (in_array($c, ['wecom', 'feishu', 'discord', 'bark', 'generic'], true)) {
            return $c;
        }
        $host = strtolower((string) parse_url($url, PHP_URL_HOST));
        if (str_contains($host, 'qyapi.weixin.qq.com')) {
            return 'wecom';
        }
        if (str_contains($host, 'feishu.cn') || str_contains($host, 'larksuite.com')) {
            return 'feishu';
        }
        if (str_contains($host, 'discord.com') || str_contains($host, 'discordapp.com')) {
            return 'discord';
        }
        if (str_contains($host, 'day.app') || str_contains(strtolower($url), '/bark')) {
            return 'bark';
        }
        return 'generic';
    }

    /**
     * 严格校验 Webhook URL 防止 SSRF（仅允许公网 http/https，拦截回环、私网、链路本地与云元数据 IP）。
     */
    public static function isSafeWebhookUrl(string $url): bool
    {
        $parts = parse_url($url);
        if (!is_array($parts)) {
            return false;
        }
        $scheme = strtolower((string) ($parts['scheme'] ?? ''));
        $host = strtolower(trim((string) ($parts['host'] ?? ''), '[]'));
        if (!in_array($scheme, ['http', 'https'], true) || $host === '' || $host === 'localhost' || str_ends_with($host, '.local') || str_ends_with($host, '.internal')) {
            return false;
        }
        $ips = [];
        if (filter_var($host, FILTER_VALIDATE_IP) !== false) {
            $ips[] = $host;
        } else {
            $records = @dns_get_record($host, DNS_A | DNS_AAAA);
            if (is_array($records)) {
                foreach ($records as $rec) {
                    if (!empty($rec['ip']) && is_string($rec['ip'])) {
                        $ips[] = $rec['ip'];
                    } elseif (!empty($rec['ipv6']) && is_string($rec['ipv6'])) {
                        $ips[] = $rec['ipv6'];
                    }
                }
            }
            if (empty($ips)) {
                $resolved = @gethostbynamel($host);
                if (is_array($resolved)) {
                    $ips = $resolved;
                }
            }
        }
        if (empty($ips)) {
            return false;
        }
        foreach ($ips as $ip) {
            if (filter_var($ip, FILTER_VALIDATE_IP, FILTER_FLAG_NO_PRIV_RANGE | FILTER_FLAG_NO_RES_RANGE) === false) {
                return false;
            }
        }
        return true;
    }

    /**
     * @param array<string, mixed> $ev
     */
    private static function postWebhook(string $url, string $type, string $secret, array $ev): void
    {
        $plainText = sprintf(
            "[%s]\n用户：%s (ID: %d)\n节点：#%d\n目标：%s:%d（命中 %d 次）\n规则：%s\n时间：%s",
            $ev['title'],
            $ev['user_email'],
            $ev['user_id'],
            $ev['node_id'],
            $ev['target_host'],
            $ev['target_port'],
            $ev['hits'],
            $ev['rule'],
            $ev['time']
        );

        $headers = ['User-Agent' => 'Xboard-AccessAudit/1.3'];
        $body = [];

        switch ($type) {
            case 'wecom':
                $body = [
                    'msgtype' => 'markdown',
                    'markdown' => [
                        'content' => sprintf(
                            "### ⚠️ %s\n> 用户：**%s** (#%d)\n> 节点：**#%d**\n> 目标：`%s:%d`（命中 **%d** 次）\n> 规则：`%s`\n> 时间：%s",
                            $ev['title'],
                            $ev['user_email'],
                            $ev['user_id'],
                            $ev['node_id'],
                            $ev['target_host'],
                            $ev['target_port'],
                            $ev['hits'],
                            $ev['rule'],
                            $ev['time']
                        ),
                    ],
                ];
                break;

            case 'feishu':
                $body = [
                    'msg_type' => 'text',
                    'content' => ['text' => "⚠️ " . $plainText],
                ];
                if ($secret !== '') {
                    $ts = (string) time();
                    $body['timestamp'] = $ts;
                    $body['sign'] = base64_encode(hash_hmac('sha256', '', $ts . "\n" . $secret, true));
                }
                break;

            case 'discord':
                $body = [
                    'embeds' => [[
                        'title' => '⚠️ ' . $ev['title'],
                        'color' => 14753348,
                        'fields' => [
                            ['name' => '用户', 'value' => "{$ev['user_email']} (#{$ev['user_id']})", 'inline' => true],
                            ['name' => '节点', 'value' => "#{$ev['node_id']}", 'inline' => true],
                            ['name' => '目标', 'value' => "`{$ev['target_host']}:{$ev['target_port']}` ({$ev['hits']} 次)", 'inline' => false],
                            ['name' => '规则', 'value' => "`{$ev['rule']}`", 'inline' => true],
                            ['name' => '时间', 'value' => (string) $ev['time'], 'inline' => true],
                        ],
                    ]],
                ];
                break;

            case 'bark':
                $body = [
                    'title' => '⚠️ ' . $ev['title'],
                    'body' => "{$ev['user_email']} -> {$ev['target_host']}:{$ev['target_port']} (规则: {$ev['rule']}, {$ev['hits']}次)",
                    'group' => 'Xboard-AccessAudit',
                ];
                break;

            default:
                $body = [
                    'event' => 'access_audit.violation',
                    'data' => $ev,
                    'text' => $plainText,
                ];
                if ($secret !== '') {
                    $headers['Authorization'] = 'Bearer ' . $secret;
                }
                break;
        }

        $resp = Http::timeout(5)->withHeaders($headers)->post($url, $body);
        if (!$resp->successful()) {
            throw new \RuntimeException('HTTP ' . $resp->status() . ': ' . substr((string) $resp->body(), 0, 160));
        }
    }
}
