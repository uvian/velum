<?php

namespace Plugin\AccessAudit\Controllers;

use App\Http\Controllers\Controller;
use Illuminate\Http\JsonResponse;
use Illuminate\Http\Request;
use Illuminate\Http\Response;
use Illuminate\Support\Facades\DB;
use Plugin\AccessAudit\Services\AlertDispatcher;
use Plugin\AccessAudit\Services\AuditBlockRules;
use Plugin\AccessAudit\Services\AuditConfig;
use Plugin\AccessAudit\Services\AuditRuleMatcher;
use Plugin\AccessAudit\Services\ReleaseUpgradeService;

class ReportController extends Controller
{
    private const MAX_COMPRESSED_BYTES = 1048576;   // 1 MiB
    private const MAX_DECOMPRESSED_BYTES = 4194304; // 4 MiB
    private const MAX_UINT32 = 4294967295;

    /**
     * 向 Velum 下发规范化后的主动封禁规则与可选目标升级版本（支持 ETag / 304 Not Modified）。
     */
    public function rules(Request $request): JsonResponse|Response
    {
        $authedNodeId = self::resolveAuthedNodeId($request);
        self::captureNodeMeta($request, $authedNodeId);

        $cfg = AuditConfig::all();
        $rules = AuditBlockRules::compile($cfg);
        $desiredVersion = trim((string) ($cfg['desired_node_version'] ?? ''));
        if (!ReleaseUpgradeService::isValidSemverTag($desiredVersion)) {
            $desiredVersion = '';
        }

        $baseEtag = AuditBlockRules::etag($rules);
        $etag = $desiredVersion === ''
            ? $baseEtag
            : '"' . sha1($baseEtag . '|ver=' . $desiredVersion) . '"';

        $inm = trim((string) $request->header('If-None-Match', ''));
        if ($inm !== '' && ($inm === $etag || $inm === 'W/' . $etag)) {
            return response('', 304)
                ->header('ETag', $etag)
                ->header('Cache-Control', 'no-cache');
        }

        return response()
            ->json([
                'rules' => $rules,
                'count' => count($rules),
                'desired_version' => $desiredVersion,
                'etag' => trim($etag, '"'),
            ])
            ->header('ETag', $etag)
            ->header('Cache-Control', 'no-cache');
    }

    /**
     * 接收 Velum 批量上报的分用户访问审计日志（支持 gzip 压缩）。
     * 已挂载 Xboard 原生 server.v2 中间件，鉴权失败自动拦截。
     */
    public function store(Request $request): JsonResponse
    {
        $authedNodeId = self::resolveAuthedNodeId($request);
        self::captureNodeMeta($request, $authedNodeId);

        $cfg = AuditConfig::all();
        if (!AuditConfig::toBool($cfg['enabled'] ?? true, true)) {
            return response()->json(['data' => ['accepted' => 0, 'flagged' => 0, 'disabled' => true]]);
        }

        $payload = $this->decodeBody($request);
        if (!is_array($payload) || !isset($payload['records']) || !is_array($payload['records'])) {
            return response()->json(['message' => 'invalid audit payload'], 422);
        }

        $maxBatch = max(1, min(5000, (int) ($cfg['max_batch_size'] ?? 1000)));
        $records = array_slice($payload['records'], 0, $maxBatch);
        if (empty($records)) {
            return response()->json(['data' => ['accepted' => 0, 'flagged' => 0]]);
        }

        $matcher = new AuditRuleMatcher((string) ($cfg['violation_rules'] ?? ''));
        $hasAlertChannel = AuditConfig::toBool($cfg['alert_telegram'] ?? false, false)
            || trim((string) ($cfg['alert_webhook_url'] ?? '')) !== '';
        $now = time();

        $rows = [];
        $flaggedAlerts = [];

        foreach ($records as $item) {
            if (!is_array($item)) {
                continue;
            }
            $uid = self::clampUint32($item['user_id'] ?? 0);
            $host = self::sanitizeString((string) ($item['target_host'] ?? ''), 255);
            if ($uid <= 0 || $host === '') {
                continue;
            }

            // 单节点鉴权强制绑定到认证出的真实 node_id，防止跨节点伪造
            if ($authedNodeId > 0) {
                $nodeId = self::clampUint32($authedNodeId);
            } else {
                $nodeId = self::clampUint32($item['node_id'] ?? 0);
            }

            $port = max(0, min(65535, (int) ($item['target_port'] ?? 0)));
            $hitCount = max(1, self::clampUint32($item['hit_count'] ?? 1));
            $firstSeen = self::normalizeUnixTs($item['first_seen_at'] ?? $now, $now);
            $lastSeen = self::normalizeUnixTs($item['last_seen_at'] ?? $firstSeen, $firstSeen);
            if ($lastSeen < $firstSeen) {
                $lastSeen = $firstSeen;
            }

            $matchedRule = $matcher->match($host);
            $isFlagged = $matchedRule !== null;

            $rows[] = [
                'node_id' => $nodeId,
                'user_id' => $uid,
                'src_ip' => self::sanitizeString((string) ($item['src_ip'] ?? ''), 64),
                'target_host' => $host,
                'target_port' => $port,
                'network' => self::sanitizeString(strtolower((string) ($item['network'] ?? 'tcp')), 8) ?: 'tcp',
                'action' => self::sanitizeString(strtolower((string) ($item['action'] ?? 'direct')), 16) ?: 'direct',
                'hit_count' => $hitCount,
                'is_flagged' => $isFlagged,
                'matched_rule' => $matchedRule !== null ? self::sanitizeString($matchedRule, 128) : null,
                'first_seen_at' => $firstSeen,
                'last_seen_at' => $lastSeen,
                'created_at' => $now,
            ];

            if ($isFlagged && $hasAlertChannel) {
                $flaggedAlerts[] = [
                    'user_id' => $uid,
                    'node_id' => $nodeId,
                    'host' => $host,
                    'port' => $port,
                    'rule' => $matchedRule,
                    'hits' => $hitCount,
                ];
            }
        }

        if (empty($rows)) {
            return response()->json(['data' => ['accepted' => 0, 'flagged' => 0]]);
        }

        // 分块写入 MariaDB/InnoDB，带 3 次死锁自动重试
        DB::transaction(static function () use ($rows): void {
            foreach (array_chunk($rows, 200) as $chunk) {
                DB::table('v2_access_audit_logs')->insert($chunk);
            }
        }, 3);

        if (!empty($flaggedAlerts)) {
            // 在响应返回给节点之后异步发送 Telegram/Webhook 告警，避免慢网络阻塞节点上报或引发重试重复入库
            $alerts = array_slice($flaggedAlerts, 0, 10);
            app()->terminating(static function () use ($alerts, $cfg): void {
                AlertDispatcher::dispatch($alerts, $cfg);
            });
        }

        return response()->json([
            'data' => [
                'accepted' => count($rows),
                'flagged' => count($flaggedAlerts),
            ],
        ]);
    }

    private static function resolveAuthedNodeId(Request $request): int
    {
        $node = $request->attributes->get('node_info');
        $authedNodeId = is_object($node) && isset($node->id) ? (int) $node->id : 0;

        // 当节点显式携带 node_type（用于绕开 Xboard 历史迁移 code 与新节点 id 跨协议撞号）时，
        // 按 (node_id, node_type) 精确定位真实节点 ID，确保审计日志与心跳元信息归属正确。
        $reqNodeType = trim((string) $request->input('node_type', ''));
        $reqNodeId = $request->input('node_id');
        if ($reqNodeType !== '' && $reqNodeId !== null && $reqNodeId !== '' && class_exists(\App\Services\ServerService::class)) {
            try {
                $resolved = \App\Services\ServerService::getServer($reqNodeId, $reqNodeType);
                if (is_object($resolved) && isset($resolved->id)) {
                    $authedNodeId = (int) $resolved->id;
                }
            } catch (\Throwable) {
            }
        }
        return $authedNodeId;
    }

    private static function captureNodeMeta(Request $request, int $nodeId): void
    {
        if ($nodeId <= 0) {
            return;
        }
        $ver = trim((string) ($request->header('X-Velum-Version') ?: $request->header('X-Xboard-Core-Version', '')));
        $kern = trim((string) ($request->header('X-Velum-Kernel') ?: $request->header('X-Xboard-Core-Kernel', '')));
        $proto = trim((string) ($request->header('X-Velum-Protocol') ?: $request->header('X-Xboard-Core-Protocol', '')));
        $cap = trim((string) ($request->header('X-Velum-Upgrade-Cap') ?: $request->header('X-Xboard-Core-Upgrade-Cap', '')));
        if ($ver === '' && $kern === '' && $proto === '') {
            return;
        }
        ReleaseUpgradeService::recordNodeMeta($nodeId, [
            'agent_version' => $ver,
            'kernel' => $kern,
            'protocol' => $proto,
            'upgrade_cap' => $cap,
        ]);
    }

    /**
     * 解码请求体（兼容 gzip 压缩与普通 JSON），限制解压上限防 Gzip Bomb OOM。
     */
    private function decodeBody(Request $request): ?array
    {
        $encoding = strtolower((string) $request->header('Content-Encoding', ''));
        $raw = $request->getContent();
        if (!is_string($raw) || $raw === '') {
            $all = $request->all();
            return is_array($all) ? $all : null;
        }
        if (str_contains($encoding, 'gzip')) {
            if (strlen($raw) > self::MAX_COMPRESSED_BYTES) {
                return null;
            }
            $decoded = @gzdecode($raw, self::MAX_DECOMPRESSED_BYTES);
            if ($decoded === false) {
                return null;
            }
            $raw = $decoded;
        } elseif (strlen($raw) > self::MAX_DECOMPRESSED_BYTES) {
            return null;
        }

        $data = json_decode($raw, true);
        return is_array($data) ? $data : null;
    }

    private static function clampUint32(mixed $v): int
    {
        $n = (int) $v;
        if ($n < 0) {
            return 0;
        }
        return $n > self::MAX_UINT32 ? self::MAX_UINT32 : $n;
    }

    private static function normalizeUnixTs(mixed $v, int $fallback): int
    {
        $n = (int) $v;
        if ($n <= 0) {
            return $fallback;
        }
        // 容忍毫秒时间戳（> 1000亿自动转为秒）
        if ($n > 100000000000) {
            $n = intdiv($n, 1000);
        }
        return $n > self::MAX_UINT32 ? self::MAX_UINT32 : $n;
    }

    /**
     * 清理非法 UTF-8 字节与 ASCII 控制字符，并按字节安全截断（不会把多字节 UTF-8 截断成乱码）。
     */
    private static function sanitizeString(string $s, int $maxBytes): string
    {
        if (function_exists('mb_scrub')) {
            $s = mb_scrub($s, 'UTF-8');
        }
        $s = preg_replace('/[\x00-\x1F\x7F]+/', '', trim($s)) ?? '';
        if ($s === '') {
            return '';
        }
        if (function_exists('mb_strcut')) {
            return mb_strcut($s, 0, $maxBytes, 'UTF-8');
        }
        return substr($s, 0, $maxBytes);
    }
}
