<?php

namespace Plugin\AccessAudit\Controllers;

use App\Http\Controllers\Controller;
use App\Models\User;
use App\Services\Plugin\PluginConfigService;
use App\Services\TelegramService;
use Illuminate\Http\JsonResponse;
use Illuminate\Http\Request;
use Illuminate\Support\Facades\Cache;
use Illuminate\Support\Facades\DB;
use Illuminate\Support\Facades\Log;
use Plugin\AccessAudit\Services\AuditRuleMatcher;

class ReportController extends Controller
{
    public function store(Request $request): JsonResponse
    {
        $cfg = $this->pluginConfig();
        if (array_key_exists('enabled', $cfg) && !$cfg['enabled']) {
            return response()->json(['data' => true, 'accepted' => 0]);
        }

        $payload = $this->decodePayload($request);
        if (!is_array($payload) || !isset($payload['records']) || !is_array($payload['records'])) {
            return response()->json(['message' => 'invalid records payload'], 422);
        }

        $node = $request->attributes->get('node_info');
        $fallbackNodeId = $node ? (int) $node->id : (int) $request->input('node_id', 0);
        $maxBatch = max(1, min(5000, (int) ($cfg['max_batch_size'] ?? 1000)));
        $matcher = new AuditRuleMatcher((string) ($cfg['violation_rules'] ?? ''));
        $alertTelegram = (bool) ($cfg['alert_telegram'] ?? false);

        $now = time();
        $rows = [];
        $flaggedAlerts = [];

        foreach (array_slice($payload['records'], 0, $maxBatch) as $item) {
            if (!is_array($item)) {
                continue;
            }
            $uid = (int) ($item['user_id'] ?? 0);
            $host = strtolower(trim((string) ($item['target_host'] ?? '')));
            if ($uid <= 0 || $host === '') {
                continue;
            }
            $nodeId = (int) ($item['node_id'] ?? 0);
            if ($nodeId <= 0) {
                $nodeId = $fallbackNodeId;
            }
            $host = substr($host, 0, 255);
            $matchedRule = $matcher->match($host);
            $isFlagged = $matchedRule !== null;

            $firstSeen = (int) ($item['first_seen_at'] ?? $now);
            $lastSeen = (int) ($item['last_seen_at'] ?? $firstSeen);
            if ($firstSeen <= 0) {
                $firstSeen = $now;
            }
            if ($lastSeen < $firstSeen) {
                $lastSeen = $firstSeen;
            }

            $rows[] = [
                'node_id' => max(0, $nodeId),
                'user_id' => $uid,
                'src_ip' => substr((string) ($item['src_ip'] ?? ''), 0, 64),
                'target_host' => $host,
                'target_port' => max(0, min(65535, (int) ($item['target_port'] ?? 0))),
                'network' => substr(strtolower((string) ($item['network'] ?? 'tcp')), 0, 8),
                'action' => substr(strtolower((string) ($item['action'] ?? 'direct')), 0, 16),
                'hit_count' => max(1, (int) ($item['hit_count'] ?? 1)),
                'is_flagged' => $isFlagged,
                'matched_rule' => $matchedRule,
                'first_seen_at' => $firstSeen,
                'last_seen_at' => $lastSeen,
                'created_at' => $now,
            ];

            if ($isFlagged && $alertTelegram) {
                $flaggedAlerts["{$uid}:{$host}"] = [
                    'uid' => $uid,
                    'node_id' => $nodeId,
                    'host' => $host,
                    'rule' => $matchedRule,
                    'src_ip' => substr((string) ($item['src_ip'] ?? ''), 0, 64),
                ];
            }
        }

        if (!empty($rows)) {
            DB::transaction(function () use ($rows) {
                foreach (array_chunk($rows, 500) as $chunk) {
                    DB::table('v2_access_audit_logs')->insert($chunk);
                }
            });
        }

        if (!empty($flaggedAlerts)) {
            $this->dispatchTelegramAlerts($flaggedAlerts);
        }

        return response()->json([
            'data' => true,
            'accepted' => count($rows),
        ]);
    }

    private function decodePayload(Request $request): ?array
    {
        $encoding = strtolower((string) $request->header('Content-Encoding', ''));
        if ($encoding === 'gzip') {
            $raw = $request->getContent();
            if (!is_string($raw) || $raw === '') {
                return null;
            }
            $decoded = @gzdecode($raw);
            if ($decoded === false) {
                return null;
            }
            $json = json_decode($decoded, true);
            return is_array($json) ? $json : null;
        }
        $data = $request->json()->all();
        if (!empty($data)) {
            return $data;
        }
        return $request->all();
    }

    private function pluginConfig(): array
    {
        try {
            return app(PluginConfigService::class)->getConfig('access_audit');
        } catch (\Throwable) {
            return [];
        }
    }

    private function dispatchTelegramAlerts(array $alerts): void
    {
        try {
            if (!class_exists(TelegramService::class)) {
                return;
            }
            $tg = new TelegramService();
            foreach (array_slice($alerts, 0, 10) as $key => $a) {
                $dedupKey = 'access_audit:tg:' . md5($key);
                if (!Cache::add($dedupKey, 1, 600)) {
                    continue;
                }
                $email = User::query()->where('id', $a['uid'])->value('email') ?? ('UID#' . $a['uid']);
                $msg = sprintf(
                    "⚠️ 访问审计违规告警\n用户：%s (UID %d)\n节点：#%d\n目标：%s\n源 IP：%s\n命中规则：%s",
                    $email,
                    $a['uid'],
                    $a['node_id'],
                    $a['host'],
                    $a['src_ip'],
                    $a['rule']
                );
                $tg->sendMessageWithAdmin($msg);
            }
        } catch (\Throwable $e) {
            Log::warning('AccessAudit telegram alert failed', ['err' => $e->getMessage()]);
        }
    }
}
