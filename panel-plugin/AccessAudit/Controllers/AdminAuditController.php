<?php

namespace Plugin\AccessAudit\Controllers;

use App\Http\Controllers\Controller;
use Illuminate\Http\JsonResponse;
use Illuminate\Http\Request;
use Illuminate\Support\Facades\Cache;
use Illuminate\Support\Facades\DB;
use Plugin\AccessAudit\Services\AuditBlockRules;
use Plugin\AccessAudit\Services\AuditConfig;
use Symfony\Component\HttpFoundation\StreamedResponse;

class AdminAuditController extends Controller
{
    /**
     * 分页检索访问审计日志（支持按用户/邮箱/节点/域名/动作/时间段/仅违规筛选）。
     */
    public function logs(Request $request): JsonResponse
    {
        $page = max(1, (int) $request->query('page', 1));
        $pageSize = max(1, min(200, (int) $request->query('page_size', 50)));

        $countQuery = $this->buildQuery($request, $request->filled('email'), false);
        $total = $countQuery->count();

        $query = $this->buildQuery($request, true, true);
        $items = $query
            ->select([
                'l.id',
                'l.node_id',
                'l.user_id',
                'l.src_ip',
                'l.target_host',
                'l.target_port',
                'l.network',
                'l.action',
                'l.hit_count',
                'l.is_flagged',
                'l.matched_rule',
                'l.first_seen_at',
                'l.last_seen_at',
                'l.created_at',
                'u.email as user_email',
                's.name as node_name',
            ])
            ->orderByDesc('l.id')
            ->forPage($page, $pageSize)
            ->get();

        return response()->json([
            'data' => $items,
            'total' => $total,
            'page' => $page,
            'page_size' => $pageSize,
        ]);
    }

    /**
     * 仪表盘汇总统计（30s 缓存，含拦截数、生效封禁规则数、时间轴趋势与 Top 榜单）。
     */
    public function stats(Request $request): JsonResponse
    {
        $hours = max(1, min(720, (int) $request->query('hours', 24)));
        $nocache = filter_var($request->query('nocache', false), FILTER_VALIDATE_BOOLEAN);
        $cacheKey = "access_audit:stats:v2:{$hours}";

        $compute = function () use ($hours): array {
            $now = time();
            $since = $now - $hours * 3600;

            $summary = DB::table('v2_access_audit_logs')
                ->where('created_at', '>=', $since)
                ->selectRaw(
                    'COUNT(*) as total_rows, ' .
                    'COALESCE(SUM(hit_count), 0) as total_hits, ' .
                    'COUNT(DISTINCT user_id) as active_users, ' .
                    'COALESCE(SUM(CASE WHEN is_flagged = 1 THEN 1 ELSE 0 END), 0) as flagged_rows, ' .
                    "COALESCE(SUM(CASE WHEN action = 'block' THEN 1 ELSE 0 END), 0) as blocked_rows"
                )
                ->first();

            $topFlaggedUsers = DB::table('v2_access_audit_logs as l')
                ->leftJoin('v2_user as u', 'u.id', '=', 'l.user_id')
                ->where('l.created_at', '>=', $since)
                ->where('l.is_flagged', 1)
                ->groupBy('l.user_id', 'u.email')
                ->selectRaw('l.user_id, u.email as user_email, COUNT(*) as flagged_records, SUM(l.hit_count) as flagged_hits')
                ->orderByDesc('flagged_records')
                ->limit(10)
                ->get();

            $topHosts = DB::table('v2_access_audit_logs')
                ->where('created_at', '>=', $since)
                ->groupBy('target_host')
                ->selectRaw("target_host, SUM(hit_count) as total_hits, COUNT(DISTINCT user_id) as user_count, MAX(is_flagged) as is_flagged, MAX(CASE WHEN action = 'block' THEN 1 ELSE 0 END) as has_blocked")
                ->orderByDesc('total_hits')
                ->limit(15)
                ->get();

            $bucketSec = $hours <= 6 ? 900 : ($hours <= 48 ? 3600 : 21600);
            $driver = DB::connection()->getDriverName();
            $bucketExpr = $driver === 'sqlite'
                ? "(CAST(created_at / {$bucketSec} AS INTEGER) * {$bucketSec})"
                : "(FLOOR(created_at / {$bucketSec}) * {$bucketSec})";

            $rawTimeline = DB::table('v2_access_audit_logs')
                ->where('created_at', '>=', $since)
                ->selectRaw(
                    "{$bucketExpr} as bucket_ts, " .
                    'COALESCE(SUM(hit_count), 0) as total_hits, ' .
                    'COALESCE(SUM(CASE WHEN is_flagged = 1 THEN hit_count ELSE 0 END), 0) as flagged_hits, ' .
                    "COALESCE(SUM(CASE WHEN action = 'block' THEN hit_count ELSE 0 END), 0) as blocked_hits"
                )
                ->groupByRaw($bucketExpr)
                ->orderBy('bucket_ts')
                ->get();

            $byBucket = [];
            foreach ($rawTimeline as $row) {
                $byBucket[(int) $row->bucket_ts] = [
                    'ts' => (int) $row->bucket_ts,
                    'total_hits' => (int) $row->total_hits,
                    'flagged_hits' => (int) $row->flagged_hits,
                    'blocked_hits' => (int) $row->blocked_hits,
                ];
            }

            $startBucket = intdiv($since, $bucketSec) * $bucketSec;
            $endBucket = intdiv($now, $bucketSec) * $bucketSec;
            $timeline = [];
            for ($ts = $startBucket; $ts <= $endBucket; $ts += $bucketSec) {
                $timeline[] = $byBucket[$ts] ?? [
                    'ts' => $ts,
                    'total_hits' => 0,
                    'flagged_hits' => 0,
                    'blocked_hits' => 0,
                ];
            }

            $cfg = AuditConfig::all();
            $compiledBlockRules = AuditBlockRules::compile($cfg);
            $activeBlockRules = count($compiledBlockRules);

            $violThresh = max(0, (int) ($cfg['anomaly_threshold_violations'] ?? 5));
            $hitsThresh = max(0, (int) ($cfg['anomaly_threshold_hits'] ?? 500));
            $anomalyAlerts = $this->computeAnomalyAlerts($since, $now, $violThresh, $hitsThresh);

            return [
                'hours' => $hours,
                'bucket_seconds' => $bucketSec,
                'active_block_rules' => $activeBlockRules,
                'summary' => $summary,
                'timeline' => $timeline,
                'top_flagged_users' => $topFlaggedUsers,
                'top_hosts' => $topHosts,
                'anomaly_alerts' => $anomalyAlerts,
            ];
        };

        if ($nocache) {
            $data = $compute();
            Cache::put($cacheKey, $data, 30);
        } else {
            $data = Cache::remember($cacheKey, 30, $compute);
        }

        return response()->json(['data' => $data]);
    }

    /**
     * 读取当前节点主动拦截规则（可编辑的 block_rules、来自 violation_rules 的继承规则与最终编译结果）。
     */
    public function blockRules(): JsonResponse
    {
        return response()->json(['data' => self::buildBlockRulesPayload(AuditConfig::all())]);
    }

    /**
     * 在审计看板内一键新增或移除节点主动拦截规则（写入插件 block_rules 配置，xboard-core 按周期增量同步生效）。
     */
    public function updateBlockRules(Request $request): JsonResponse
    {
        $action = strtolower(trim((string) $request->input('action', '')));
        $rawRule = trim((string) $request->input('rule', ''));
        if (!in_array($action, ['add', 'remove'], true)) {
            return response()->json(['message' => '无效的 action，仅支持 add 或 remove'], 422);
        }
        $norm = AuditBlockRules::normalizeRule($rawRule);
        if ($norm === null) {
            return response()->json(['message' => '规则格式不合法（支持域名、*.后缀、full:精确、keyword:关键词、regexp:正则、IP/CIDR）'], 422);
        }

        $cfg = AuditConfig::all();
        $rawText = (string) ($cfg['block_rules'] ?? '');
        $lines = preg_split('/\r\n|\r|\n/', $rawText) ?: [];

        $changed = false;
        $inheritedOnly = false;
        $newLines = [];

        if ($action === 'add') {
            $exists = false;
            foreach ($lines as $line) {
                $trimmed = trim($line);
                if ($trimmed === '') {
                    continue;
                }
                $newLines[] = $line;
                if (!str_starts_with($trimmed, '#')) {
                    $clean = stripos($trimmed, 'block:') === 0 ? trim(substr($trimmed, 6)) : $trimmed;
                    if (AuditBlockRules::normalizeRule($clean) === $norm) {
                        $exists = true;
                    }
                }
            }
            if (!$exists) {
                $newLines[] = $norm;
                $changed = true;
            }
        } else {
            foreach ($lines as $line) {
                $trimmed = trim($line);
                if ($trimmed === '') {
                    continue;
                }
                if (!str_starts_with($trimmed, '#')) {
                    $clean = stripos($trimmed, 'block:') === 0 ? trim(substr($trimmed, 6)) : $trimmed;
                    if ($clean === $rawRule || AuditBlockRules::normalizeRule($clean) === $norm) {
                        $changed = true;
                        continue;
                    }
                }
                $newLines[] = $line;
            }
            if (!$changed) {
                $payloadBefore = self::buildBlockRulesPayload($cfg);
                foreach ($payloadBefore['inherited'] as $inh) {
                    if ($inh['normalized'] === $norm) {
                        $inheritedOnly = true;
                        break;
                    }
                }
            }
        }

        if ($changed) {
            try {
                AuditConfig::update(['block_rules' => implode("\n", $newLines)]);
            } catch (\Throwable $e) {
                return response()->json(['message' => '保存插件配置失败：' . $e->getMessage()], 500);
            }
            self::forgetStatsCache();
        }

        $afterCfg = AuditConfig::all();
        $payload = self::buildBlockRulesPayload($afterCfg);
        $payload['changed'] = $changed;
        $payload['rule'] = $norm;
        $payload['inherited_only'] = $inheritedOnly;
        $payload['message'] = match (true) {
            $action === 'add' && $changed => "已加入主动拦截规则：{$norm}",
            $action === 'add' && !$changed => "规则已存在：{$norm}",
            $action === 'remove' && $changed => "已移除主动拦截规则：{$norm}",
            $inheritedOnly => "规则 {$norm} 来自违规规则（violation_rules 的 block: 前缀），请在插件配置中修改",
            default => "未找到对应规则：{$norm}",
        };

        return response()->json(['data' => $payload]);
    }

    /**
     * @return array<int, array<string, mixed>>
     */
    private function computeAnomalyAlerts(int $since, int $now, int $violThresh, int $hitsThresh): array
    {
        if ($violThresh <= 0 && $hitsThresh <= 0) {
            return [];
        }

        $byUser = [];

        if ($violThresh > 0) {
            $violRows = DB::table('v2_access_audit_logs as l')
                ->leftJoin('v2_user as u', 'u.id', '=', 'l.user_id')
                ->where('l.created_at', '>=', $since)
                ->where('l.is_flagged', 1)
                ->groupBy('l.user_id', 'u.email')
                ->selectRaw('l.user_id, u.email as user_email, COUNT(*) as flagged_records, COALESCE(SUM(l.hit_count), 0) as flagged_hits')
                ->havingRaw('COUNT(*) >= ?', [$violThresh])
                ->orderByDesc('flagged_records')
                ->limit(15)
                ->get();

            foreach ($violRows as $r) {
                $uid = (int) $r->user_id;
                $byUser[$uid] = [
                    'user_id' => $uid,
                    'user_email' => $r->user_email,
                    'severity' => 'high',
                    'flagged_records' => (int) $r->flagged_records,
                    'flagged_hits' => (int) $r->flagged_hits,
                    'burst_hits_1h' => 0,
                    'distinct_hosts_1h' => 0,
                    'reasons' => ["周期内命中违规 {$r->flagged_records} 条（≥{$violThresh}）"],
                ];
            }
        }

        if ($hitsThresh > 0) {
            $burstSince = $now - 3600;
            $burstRows = DB::table('v2_access_audit_logs as l')
                ->leftJoin('v2_user as u', 'u.id', '=', 'l.user_id')
                ->where('l.created_at', '>=', $burstSince)
                ->groupBy('l.user_id', 'u.email')
                ->selectRaw('l.user_id, u.email as user_email, COALESCE(SUM(l.hit_count), 0) as burst_hits, COUNT(DISTINCT l.target_host) as distinct_hosts')
                ->havingRaw('COALESCE(SUM(l.hit_count), 0) >= ?', [$hitsThresh])
                ->orderByDesc('burst_hits')
                ->limit(15)
                ->get();

            foreach ($burstRows as $r) {
                $uid = (int) $r->user_id;
                $hits = (int) $r->burst_hits;
                $hosts = (int) $r->distinct_hosts;
                $reason = "近 1 小时高频访问 {$hits} 次（{$hosts} 个域名，≥{$hitsThresh}）";
                if (isset($byUser[$uid])) {
                    $byUser[$uid]['burst_hits_1h'] = $hits;
                    $byUser[$uid]['distinct_hosts_1h'] = $hosts;
                    $byUser[$uid]['reasons'][] = $reason;
                } else {
                    $byUser[$uid] = [
                        'user_id' => $uid,
                        'user_email' => $r->user_email,
                        'severity' => $hits >= $hitsThresh * 3 ? 'high' : 'medium',
                        'flagged_records' => 0,
                        'flagged_hits' => 0,
                        'burst_hits_1h' => $hits,
                        'distinct_hosts_1h' => $hosts,
                        'reasons' => [$reason],
                    ];
                }
            }
        }

        $list = array_values($byUser);
        usort($list, static function (array $a, array $b): int {
            $sevA = $a['severity'] === 'high' ? 2 : 1;
            $sevB = $b['severity'] === 'high' ? 2 : 1;
            if ($sevA !== $sevB) {
                return $sevB <=> $sevA;
            }
            if ($a['flagged_records'] !== $b['flagged_records']) {
                return $b['flagged_records'] <=> $a['flagged_records'];
            }
            return $b['burst_hits_1h'] <=> $a['burst_hits_1h'];
        });

        return array_slice($list, 0, 10);
    }

    /**
     * @param array<string, mixed> $cfg
     * @return array<string, mixed>
     */
    private static function buildBlockRulesPayload(array $cfg): array
    {
        $editable = [];
        $seenEditable = [];
        foreach (preg_split('/\r\n|\r|\n/', (string) ($cfg['block_rules'] ?? '')) ?: [] as $line) {
            $trimmed = trim($line);
            if ($trimmed === '' || str_starts_with($trimmed, '#')) {
                continue;
            }
            $clean = stripos($trimmed, 'block:') === 0 ? trim(substr($trimmed, 6)) : $trimmed;
            $norm = AuditBlockRules::normalizeRule($clean);
            if ($norm !== null && !isset($seenEditable[$norm])) {
                $seenEditable[$norm] = true;
                $editable[] = ['raw' => $clean, 'normalized' => $norm];
            }
        }

        $inherited = [];
        $seenInherited = [];
        foreach (preg_split('/\r\n|\r|\n/', (string) ($cfg['violation_rules'] ?? '')) ?: [] as $line) {
            $trimmed = trim($line);
            if ($trimmed === '' || str_starts_with($trimmed, '#')) {
                continue;
            }
            if (stripos($trimmed, 'block:') === 0) {
                $clean = trim(substr($trimmed, 6));
                $norm = AuditBlockRules::normalizeRule($clean);
                if ($norm !== null && !isset($seenInherited[$norm])) {
                    $seenInherited[$norm] = true;
                    $inherited[] = ['raw' => $clean, 'normalized' => $norm];
                }
            }
        }

        $compiled = AuditBlockRules::compile($cfg);

        return [
            'editable' => $editable,
            'inherited' => $inherited,
            'compiled' => $compiled,
            'count' => count($compiled),
        ];
    }

    private static function forgetStatsCache(): void
    {
        foreach ([6, 24, 168] as $h) {
            Cache::forget("access_audit:stats:v2:{$h}");
        }
    }

    /**
     * 导出当前筛选条件的 CSV（最多 20,000 行，chunkById 兼容 Octane 长驻连接，防御 Excel 公式注入）。
     */
    public function export(Request $request): StreamedResponse
    {
        $query = $this->buildQuery($request, true, true)
            ->select([
                'l.id',
                'l.created_at',
                'l.user_id',
                'u.email as user_email',
                'l.node_id',
                's.name as node_name',
                'l.src_ip',
                'l.target_host',
                'l.target_port',
                'l.network',
                'l.action',
                'l.hit_count',
                'l.is_flagged',
                'l.matched_rule',
            ]);

        $filename = 'access-audit-' . date('Ymd-His') . '.csv';

        return response()->streamDownload(static function () use ($query): void {
            $out = fopen('php://output', 'w');
            if ($out === false) {
                return;
            }
            fwrite($out, "\xEF\xBB\xBF"); // UTF-8 BOM，Excel 直接打开不乱码
            fputcsv($out, ['ID', '时间', 'UID', '邮箱', '节点ID', '节点名', '源IP', '目标域名', '端口', '协议', '动作', '次数', '违规', '命中规则']);

            $written = 0;
            $lastId = PHP_INT_MAX;
            while ($written < 20000) {
                $batchSize = min(500, 20000 - $written);
                $rows = (clone $query)
                    ->where('l.id', '<', $lastId)
                    ->orderByDesc('l.id')
                    ->limit($batchSize)
                    ->get();
                if ($rows->isEmpty()) {
                    break;
                }
                foreach ($rows as $row) {
                    $lastId = (int) $row->id;
                    fputcsv($out, [
                        $row->id,
                        date('Y-m-d H:i:s', (int) $row->created_at),
                        $row->user_id,
                        self::csvSafe($row->user_email ?? ''),
                        $row->node_id,
                        self::csvSafe($row->node_name ?? ''),
                        self::csvSafe($row->src_ip ?? ''),
                        self::csvSafe($row->target_host ?? ''),
                        $row->target_port,
                        self::csvSafe($row->network ?? ''),
                        self::csvSafe($row->action ?? ''),
                        $row->hit_count,
                        $row->is_flagged ? 'YES' : 'NO',
                        self::csvSafe($row->matched_rule ?? ''),
                    ]);
                    $written++;
                }
            }
            fclose($out);
        }, $filename, ['Content-Type' => 'text/csv; charset=UTF-8']);
    }

    /**
     * 手动清理 N 天前的历史审计日志（至少保留 1 天，防误删全表；按 created_at 索引分批小事务删除）。
     */
    public function purge(Request $request): JsonResponse
    {
        $defaultDays = max(1, (int) AuditConfig::get('retention_days', 14));
        $days = max(1, (int) $request->input('older_than_days', $defaultDays));
        $cutoff = time() - $days * 86400;

        $deleted = 0;
        $deadline = microtime(true) + 15.0;
        while (microtime(true) < $deadline) {
            $ids = DB::table('v2_access_audit_logs')
                ->where('created_at', '<', $cutoff)
                ->orderBy('created_at')
                ->orderBy('id')
                ->limit(1000)
                ->pluck('id')
                ->all();
            if (empty($ids)) {
                break;
            }
            $deleted += DB::table('v2_access_audit_logs')->whereIn('id', $ids)->delete();
            if (count($ids) < 1000) {
                break;
            }
        }

        if ($deleted > 0) {
            foreach ([6, 24, 168] as $h) {
                Cache::forget("access_audit:stats:v2:{$h}");
            }
        }

        return response()->json(['data' => ['deleted' => $deleted, 'older_than_days' => $days]]);
    }

    /**
     * 防御 Excel / LibreOffice CSV 公式注入（=, +, -, @, TAB, CR）。
     */
    private static function csvSafe(mixed $v): string
    {
        $s = (string) $v;
        if ($s !== '' && preg_match('/^[\s]*[=+\-@\t\r]/', $s)) {
            return "'" . $s;
        }
        return $s;
    }

    private static function escapeLike(string $s): string
    {
        return str_replace(['\\', '%', '_'], ['\\\\', '\\%', '\\_'], $s);
    }

    private function buildQuery(Request $request, bool $joinUser = true, bool $joinServer = true)
    {
        $q = DB::table('v2_access_audit_logs as l');
        if ($joinUser) {
            $q->leftJoin('v2_user as u', 'u.id', '=', 'l.user_id');
        }
        if ($joinServer) {
            $q->leftJoin('v2_server as s', 's.id', '=', 'l.node_id');
        }

        if ($request->filled('user_id')) {
            $q->where('l.user_id', (int) $request->query('user_id'));
        }
        if ($request->filled('email')) {
            $kw = self::escapeLike(trim((string) $request->query('email')));
            $q->where('u.email', 'like', '%' . $kw . '%');
        }
        if ($request->filled('node_id')) {
            $q->where('l.node_id', (int) $request->query('node_id'));
        }
        if ($request->filled('host')) {
            $kw = self::escapeLike(strtolower(trim((string) $request->query('host'))));
            $q->where('l.target_host', 'like', '%' . $kw . '%');
        }
        if ($request->filled('action')) {
            $q->where('l.action', strtolower(trim((string) $request->query('action'))));
        }
        if (filter_var($request->query('flagged', false), FILTER_VALIDATE_BOOLEAN)) {
            $q->where('l.is_flagged', 1);
        }
        if ($request->filled('from')) {
            $q->where('l.created_at', '>=', (int) $request->query('from'));
        }
        if ($request->filled('to')) {
            $q->where('l.created_at', '<=', (int) $request->query('to'));
        }

        return $q;
    }
}
