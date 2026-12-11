<?php

namespace Plugin\AccessAudit\Controllers;

use App\Http\Controllers\Controller;
use Illuminate\Http\JsonResponse;
use Illuminate\Http\Request;
use Illuminate\Support\Facades\Cache;
use Illuminate\Support\Facades\DB;
use Plugin\AccessAudit\Services\AlertDispatcher;
use Plugin\AccessAudit\Services\AuditBlockRules;
use Plugin\AccessAudit\Services\AuditConfig;
use Plugin\AccessAudit\Services\ReleaseUpgradeService;
use Symfony\Component\HttpFoundation\StreamedResponse;

class AdminAuditController extends Controller
{
    /**
     * 常见二级公共后缀（用于用户访问画像中的「主域名归并」模式）。
     */
    private const MULTI_LABEL_TLDS = [
        'co.uk', 'org.uk', 'ac.uk', 'gov.uk',
        'com.cn', 'net.cn', 'org.cn', 'gov.cn', 'edu.cn',
        'com.hk', 'org.hk', 'edu.hk', 'gov.hk',
        'com.tw', 'org.tw', 'edu.tw', 'gov.tw',
        'co.jp', 'ne.jp', 'or.jp', 'ac.jp', 'go.jp',
        'com.sg', 'com.au', 'co.kr', 'com.br', 'co.in', 'com.my',
    ];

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
     * 仪表盘汇总统计（30s 缓存，含多节点集群健康视图、跨节点异常预警、趋势图与 Top 榜单）。
     */
    public function stats(Request $request): JsonResponse
    {
        $hours = max(1, min(720, (int) $request->query('hours', 24)));
        $nodeId = $request->filled('node_id') ? max(0, (int) $request->query('node_id')) : 0;
        $nocache = filter_var($request->query('nocache', false), FILTER_VALIDATE_BOOLEAN);
        $cacheKey = "access_audit:stats:v3:{$hours}:n{$nodeId}";

        $compute = function () use ($hours, $nodeId): array {
            $now = time();
            $since = $now - $hours * 3600;

            $baseQ = DB::table('v2_access_audit_logs')->where('created_at', '>=', $since);
            if ($nodeId > 0) {
                $baseQ->where('node_id', $nodeId);
            }

            $summary = (clone $baseQ)
                ->selectRaw(
                    'COUNT(*) as total_rows, ' .
                    'COALESCE(SUM(hit_count), 0) as total_hits, ' .
                    'COUNT(DISTINCT user_id) as active_users, ' .
                    'COALESCE(SUM(CASE WHEN is_flagged = 1 THEN 1 ELSE 0 END), 0) as flagged_rows, ' .
                    "COALESCE(SUM(CASE WHEN action = 'block' THEN 1 ELSE 0 END), 0) as blocked_rows"
                )
                ->first();

            $topFlaggedQ = DB::table('v2_access_audit_logs as l')
                ->leftJoin('v2_user as u', 'u.id', '=', 'l.user_id')
                ->where('l.created_at', '>=', $since)
                ->where('l.is_flagged', 1);
            if ($nodeId > 0) {
                $topFlaggedQ->where('l.node_id', $nodeId);
            }
            $topFlaggedUsers = $topFlaggedQ
                ->groupBy('l.user_id', 'u.email')
                ->selectRaw('l.user_id, u.email as user_email, COUNT(*) as flagged_records, SUM(l.hit_count) as flagged_hits, COUNT(DISTINCT l.node_id) as node_count')
                ->orderByDesc('flagged_records')
                ->limit(10)
                ->get();

            $topHosts = (clone $baseQ)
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

            $rawTimeline = (clone $baseQ)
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
            $anomalyAlerts = $this->computeAnomalyAlerts($since, $now, $violThresh, $hitsThresh, $nodeId);
            $nodes = $this->computeClusterNodes($since, $now);

            return [
                'hours' => $hours,
                'node_id' => $nodeId,
                'bucket_seconds' => $bucketSec,
                'active_block_rules' => $activeBlockRules,
                'plugin_version' => ReleaseUpgradeService::installedPluginVersion(),
                'desired_node_version' => trim((string) ($cfg['desired_node_version'] ?? '')),
                'summary' => $summary,
                'nodes' => $nodes,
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
     * 活跃访问用户下拉检索列表（用于「用户访问可视化画像」选择器）。
     */
    public function users(Request $request): JsonResponse
    {
        $hours = max(1, min(720, (int) $request->query('hours', 24)));
        $nodeId = $request->filled('node_id') ? max(0, (int) $request->query('node_id')) : 0;
        $kw = trim((string) $request->query('q', ''));
        $limit = max(1, min(150, (int) $request->query('limit', 80)));
        $since = time() - $hours * 3600;

        $q = DB::table('v2_access_audit_logs as l')
            ->leftJoin('v2_user as u', 'u.id', '=', 'l.user_id')
            ->where('l.created_at', '>=', $since);
        if ($nodeId > 0) {
            $q->where('l.node_id', $nodeId);
        }
        if ($kw !== '') {
            if (ctype_digit($kw)) {
                $q->where(static function ($sub) use ($kw): void {
                    $sub->where('l.user_id', (int) $kw)
                        ->orWhere('u.email', 'like', '%' . self::escapeLike($kw) . '%');
                });
            } else {
                $q->where('u.email', 'like', '%' . self::escapeLike($kw) . '%');
            }
        }

        $rows = $q
            ->groupBy('l.user_id', 'u.email')
            ->selectRaw(
                'l.user_id, u.email as user_email, ' .
                'COALESCE(SUM(l.hit_count), 0) as total_hits, ' .
                'COUNT(DISTINCT l.target_host) as distinct_hosts, ' .
                'COUNT(DISTINCT l.node_id) as node_count, ' .
                'COALESCE(SUM(CASE WHEN l.is_flagged = 1 THEN 1 ELSE 0 END), 0) as flagged_rows, ' .
                "COALESCE(SUM(CASE WHEN l.action = 'block' THEN 1 ELSE 0 END), 0) as blocked_rows, " .
                'MAX(l.last_seen_at) as last_seen_at'
            )
            ->orderByDesc('total_hits')
            ->limit($limit)
            ->get();

        return response()->json(['data' => $rows, 'hours' => $hours]);
    }

    /**
     * 单用户访问地址聚合可视化画像（支持完整域名 host 或主域名归并 root_domain，供环形图与柱状图渲染）。
     */
    public function userProfile(Request $request): JsonResponse
    {
        $uid = (int) $request->query('user_id', 0);
        if ($uid <= 0 && $request->filled('email')) {
            $kw = self::escapeLike(trim((string) $request->query('email')));
            $uid = (int) (DB::table('v2_user')->where('email', 'like', '%' . $kw . '%')->value('id') ?? 0);
        }
        if ($uid <= 0) {
            return response()->json(['message' => '请指定有效的 user_id 或 email'], 422);
        }

        $hours = max(1, min(720, (int) $request->query('hours', 24)));
        $nodeId = $request->filled('node_id') ? max(0, (int) $request->query('node_id')) : 0;
        $groupBy = strtolower(trim((string) $request->query('group_by', 'host')));
        if (!in_array($groupBy, ['host', 'root_domain'], true)) {
            $groupBy = 'host';
        }

        $now = time();
        $since = $now - $hours * 3600;
        $userEmail = DB::table('v2_user')->where('id', $uid)->value('email');

        $base = DB::table('v2_access_audit_logs')
            ->where('user_id', $uid)
            ->where('created_at', '>=', $since);
        if ($nodeId > 0) {
            $base->where('node_id', $nodeId);
        }

        $summary = (clone $base)
            ->selectRaw(
                'COUNT(*) as total_rows, ' .
                'COALESCE(SUM(hit_count), 0) as total_hits, ' .
                'COUNT(DISTINCT target_host) as distinct_hosts, ' .
                'COUNT(DISTINCT node_id) as active_nodes, ' .
                'COALESCE(SUM(CASE WHEN is_flagged = 1 THEN 1 ELSE 0 END), 0) as flagged_rows, ' .
                'COALESCE(SUM(CASE WHEN is_flagged = 1 THEN hit_count ELSE 0 END), 0) as flagged_hits, ' .
                "COALESCE(SUM(CASE WHEN action = 'block' THEN 1 ELSE 0 END), 0) as blocked_rows, " .
                "COALESCE(SUM(CASE WHEN action = 'block' THEN hit_count ELSE 0 END), 0) as blocked_hits, " .
                'MIN(first_seen_at) as first_seen_at, ' .
                'MAX(last_seen_at) as last_seen_at'
            )
            ->first();

        $totalHits = (int) ($summary->total_hits ?? 0);

        // 先按 target_host 聚合（最多取前 500 个活跃主机），再按需在 PHP 侧归并为主域名
        $rawHosts = (clone $base)
            ->groupBy('target_host')
            ->selectRaw(
                'target_host, ' .
                'COUNT(*) as rows_cnt, ' .
                'COALESCE(SUM(hit_count), 0) as hits, ' .
                'MAX(is_flagged) as is_flagged, ' .
                "COALESCE(SUM(CASE WHEN action = 'block' THEN hit_count ELSE 0 END), 0) as blocked_hits, " .
                'MAX(last_seen_at) as last_seen_at'
            )
            ->orderByDesc('hits')
            ->limit(500)
            ->get();

        $buckets = [];
        foreach ($rawHosts as $r) {
            $host = strtolower(trim((string) $r->target_host));
            if ($host === '') {
                continue;
            }
            $key = $groupBy === 'root_domain' ? self::extractRootDomain($host) : $host;
            if (!isset($buckets[$key])) {
                $buckets[$key] = [
                    'host' => $key,
                    'hits' => 0,
                    'rows' => 0,
                    'sub_hosts' => 0,
                    'is_flagged' => false,
                    'blocked_hits' => 0,
                    'last_seen_at' => 0,
                ];
            }
            $buckets[$key]['hits'] += (int) $r->hits;
            $buckets[$key]['rows'] += (int) $r->rows_cnt;
            $buckets[$key]['sub_hosts'] += 1;
            if ((int) $r->is_flagged === 1) {
                $buckets[$key]['is_flagged'] = true;
            }
            $buckets[$key]['blocked_hits'] += (int) $r->blocked_hits;
            $ls = (int) $r->last_seen_at;
            if ($ls > $buckets[$key]['last_seen_at']) {
                $buckets[$key]['last_seen_at'] = $ls;
            }
        }

        $sorted = array_values($buckets);
        usort($sorted, static fn (array $a, array $b): int => $b['hits'] <=> $a['hits']);

        $topLimit = 12;
        $topList = array_slice($sorted, 0, $topLimit);
        $restList = array_slice($sorted, $topLimit);
        $topHitsSum = 0;
        foreach ($topList as &$item) {
            $topHitsSum += $item['hits'];
            $item['share_pct'] = $totalHits > 0 ? round(($item['hits'] / $totalHits) * 100, 1) : 0.0;
        }
        unset($item);

        $otherHits = max(0, $totalHits - $topHitsSum);
        $otherCount = count($restList);
        $other = null;
        if ($otherHits > 0 || $otherCount > 0) {
            $other = [
                'host' => $otherCount > 0 ? "其他 ({$otherCount} 个地址)" : '其他地址',
                'hits' => $otherHits,
                'count' => $otherCount,
                'share_pct' => $totalHits > 0 ? round(($otherHits / $totalHits) * 100, 1) : 0.0,
            ];
        }

        // 节点分布
        $nodeDist = DB::table('v2_access_audit_logs as l')
            ->leftJoin('v2_server as s', 's.id', '=', 'l.node_id')
            ->where('l.user_id', $uid)
            ->where('l.created_at', '>=', $since)
            ->groupBy('l.node_id', 's.name')
            ->selectRaw('l.node_id, s.name as node_name, COUNT(*) as rows_cnt, COALESCE(SUM(l.hit_count), 0) as hits, COALESCE(SUM(CASE WHEN l.is_flagged = 1 THEN 1 ELSE 0 END), 0) as flagged_rows')
            ->orderByDesc('hits')
            ->limit(20)
            ->get();

        // 近期源 IP (/64)
        $recentIps = (clone $base)
            ->where('src_ip', '!=', '')
            ->groupBy('src_ip')
            ->selectRaw('src_ip, COALESCE(SUM(hit_count), 0) as hits, MAX(last_seen_at) as last_seen_at')
            ->orderByDesc('last_seen_at')
            ->limit(10)
            ->get();

        // 用户活动时间轴
        $bucketSec = $hours <= 6 ? 900 : ($hours <= 48 ? 3600 : 21600);
        $driver = DB::connection()->getDriverName();
        $bucketExpr = $driver === 'sqlite'
            ? "(CAST(created_at / {$bucketSec} AS INTEGER) * {$bucketSec})"
            : "(FLOOR(created_at / {$bucketSec}) * {$bucketSec})";
        $rawTl = (clone $base)
            ->selectRaw("{$bucketExpr} as bucket_ts, COALESCE(SUM(hit_count), 0) as total_hits, COALESCE(SUM(CASE WHEN is_flagged = 1 THEN hit_count ELSE 0 END), 0) as flagged_hits")
            ->groupByRaw($bucketExpr)
            ->orderBy('bucket_ts')
            ->get();
        $tlMap = [];
        foreach ($rawTl as $r) {
            $tlMap[(int) $r->bucket_ts] = ['ts' => (int) $r->bucket_ts, 'total_hits' => (int) $r->total_hits, 'flagged_hits' => (int) $r->flagged_hits];
        }
        $timeline = [];
        $startBucket = intdiv($since, $bucketSec) * $bucketSec;
        $endBucket = intdiv($now, $bucketSec) * $bucketSec;
        for ($ts = $startBucket; $ts <= $endBucket; $ts += $bucketSec) {
            $timeline[] = $tlMap[$ts] ?? ['ts' => $ts, 'total_hits' => 0, 'flagged_hits' => 0];
        }

        $blockedHits = (int) ($summary->blocked_hits ?? 0);
        $flaggedHits = (int) ($summary->flagged_hits ?? 0);

        return response()->json([
            'data' => [
                'user' => ['user_id' => $uid, 'email' => $userEmail],
                'hours' => $hours,
                'node_id' => $nodeId,
                'group_by' => $groupBy,
                'summary' => [
                    'total_rows' => (int) ($summary->total_rows ?? 0),
                    'total_hits' => $totalHits,
                    'distinct_hosts' => (int) ($summary->distinct_hosts ?? 0),
                    'distinct_groups' => count($sorted),
                    'active_nodes' => (int) ($summary->active_nodes ?? 0),
                    'flagged_rows' => (int) ($summary->flagged_rows ?? 0),
                    'blocked_rows' => (int) ($summary->blocked_rows ?? 0),
                    'first_seen_at' => (int) ($summary->first_seen_at ?? 0),
                    'last_seen_at' => (int) ($summary->last_seen_at ?? 0),
                ],
                'action_breakdown' => [
                    'direct_hits' => max(0, $totalHits - $blockedHits),
                    'blocked_hits' => $blockedHits,
                    'flagged_hits' => $flaggedHits,
                ],
                'top_hosts' => $topList,
                'other' => $other,
                'node_distribution' => $nodeDist,
                'recent_ips' => $recentIps,
                'timeline' => $timeline,
            ],
        ]);
    }

    /**
     * 版本与升级中心状态（当前插件版本、最新稳定 Release、各节点上报版本与无感升级就绪度）。
     */
    public function upgradeStatus(Request $request): JsonResponse
    {
        $force = filter_var($request->query('refresh', false), FILTER_VALIDATE_BOOLEAN);
        $cfg = AuditConfig::all();
        $pluginVer = ReleaseUpgradeService::installedPluginVersion();
        $desiredNodeVer = trim((string) ($cfg['desired_node_version'] ?? ''));
        $latest = ReleaseUpgradeService::latestRelease($force);
        $nodes = $this->computeClusterNodes(time() - 86400, time());

        $pluginDir = ReleaseUpgradeService::pluginDir();
        return response()->json([
            'data' => [
                'repo' => ReleaseUpgradeService::REPO,
                'plugin_version' => $pluginVer,
                'plugin_writable' => is_dir($pluginDir) && is_writable($pluginDir),
                'zip_supported' => class_exists(\ZipArchive::class),
                'desired_node_version' => $desiredNodeVer,
                'latest_release' => $latest,
                'nodes' => $nodes,
                'alert_channels' => [
                    'telegram' => AuditConfig::toBool($cfg['alert_telegram'] ?? false, false),
                    'webhook_configured' => trim((string) ($cfg['alert_webhook_url'] ?? '')) !== '',
                    'webhook_type' => AlertDispatcher::resolveWebhookType(
                        (string) ($cfg['alert_webhook_type'] ?? 'auto'),
                        (string) ($cfg['alert_webhook_url'] ?? '')
                    ),
                ],
            ],
        ]);
    }

    /**
     * 下发或取消节点集群目标升级版本。
     */
    public function upgradeNodes(Request $request): JsonResponse
    {
        $ver = trim((string) $request->input('version', ''));
        try {
            $res = ReleaseUpgradeService::setDesiredNodeVersion($ver);
            self::forgetStatsCache();
            return response()->json(['data' => $res]);
        } catch (\InvalidArgumentException $e) {
            return response()->json(['message' => $e->getMessage()], 422);
        } catch (\Throwable $e) {
            return response()->json(['message' => '保存升级目标失败：' . $e->getMessage()], 500);
        }
    }

    /**
     * 一键升级面板 AccessAudit 插件（强制 SHA-256 + Zip Slip 防护 + 自动备份）。
     */
    public function upgradePlugin(Request $request): JsonResponse
    {
        $tag = trim((string) $request->input('version', ''));
        if ($tag === '') {
            $latest = ReleaseUpgradeService::latestRelease(true);
            $tag = trim((string) ($latest['tag_name'] ?? ''));
        }
        $res = ReleaseUpgradeService::upgradePlugin($tag);
        $status = !empty($res['ok']) ? 200 : 422;
        return response()->json(['data' => $res, 'message' => $res['message'] ?? ''], $status);
    }

    /**
     * 测试 Telegram 与 Webhook 告警通道连通性。
     */
    public function testAlert(): JsonResponse
    {
        $res = AlertDispatcher::sendTest(AuditConfig::all());
        return response()->json(['data' => $res, 'message' => $res['message'] ?? ''], !empty($res['ok']) ? 200 : 422);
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
     * 汇总集群所有节点活跃状态、版本与审计占比。
     *
     * @return array<int, array<string, mixed>>
     */
    private function computeClusterNodes(int $since, int $now): array
    {
        $auditRows = DB::table('v2_access_audit_logs')
            ->where('created_at', '>=', $since)
            ->groupBy('node_id')
            ->selectRaw(
                'node_id, ' .
                'COUNT(*) as total_rows, ' .
                'COALESCE(SUM(hit_count), 0) as total_hits, ' .
                'COUNT(DISTINCT user_id) as active_users, ' .
                'COALESCE(SUM(CASE WHEN is_flagged = 1 THEN 1 ELSE 0 END), 0) as flagged_rows, ' .
                "COALESCE(SUM(CASE WHEN action = 'block' THEN 1 ELSE 0 END), 0) as blocked_rows, " .
                'MAX(created_at) as last_report_at'
            )
            ->get()
            ->keyBy('node_id');

        $auditNodeIds = $auditRows->keys()->map(static fn ($v) => (int) $v)->all();
        $metaByNode = ReleaseUpgradeService::allNodeMeta($auditNodeIds);

        $allIds = array_values(array_unique(array_merge($auditNodeIds, array_keys($metaByNode))));
        $servers = [];
        if (!empty($allIds)) {
            try {
                $servers = DB::table('v2_server')
                    ->whereIn('id', $allIds)
                    ->get(['id', 'name', 'type', 'port'])
                    ->keyBy('id')
                    ->all();
            } catch (\Throwable) {
                $servers = [];
            }
        }

        $out = [];
        foreach ($allIds as $nid) {
            $ar = $auditRows->get($nid);
            $meta = $metaByNode[$nid] ?? [];
            $srv = $servers[$nid] ?? null;

            $rows = $ar ? (int) $ar->total_rows : 0;
            $hits = $ar ? (int) $ar->total_hits : 0;
            $users = $ar ? (int) $ar->active_users : 0;
            $flagged = $ar ? (int) $ar->flagged_rows : 0;
            $blocked = $ar ? (int) $ar->blocked_rows : 0;
            $lastReport = $ar ? (int) $ar->last_report_at : 0;
            $lastMeta = (int) ($meta['last_seen_at'] ?? 0);
            $lastSeen = max($lastReport, $lastMeta);

            $age = $lastSeen > 0 ? ($now - $lastSeen) : PHP_INT_MAX;
            $status = $age <= 600 ? 'online' : ($age <= 3600 ? 'idle' : 'stale');

            $out[] = [
                'node_id' => $nid,
                'node_name' => $srv && !empty($srv->name) ? (string) $srv->name : ('Node #' . $nid),
                'server_type' => $srv && !empty($srv->type) ? (string) $srv->type : '',
                'port' => $srv && isset($srv->port) ? (int) $srv->port : 0,
                'total_rows' => $rows,
                'total_hits' => $hits,
                'active_users' => $users,
                'flagged_rows' => $flagged,
                'blocked_rows' => $blocked,
                'violation_rate' => $rows > 0 ? round(($flagged / $rows) * 100, 1) : 0.0,
                'last_report_at' => $lastReport,
                'last_seen_at' => $lastSeen,
                'status' => $status,
                'agent_version' => (string) ($meta['agent_version'] ?? ''),
                'kernel' => (string) ($meta['kernel'] ?? ''),
                'protocol' => (string) ($meta['protocol'] ?? ''),
                'upgrade_cap' => (string) ($meta['upgrade_cap'] ?? 'disabled'),
            ];
        }

        usort($out, static function (array $a, array $b): int {
            $rank = ['online' => 3, 'idle' => 2, 'stale' => 1];
            $ra = $rank[$a['status']] ?? 0;
            $rb = $rank[$b['status']] ?? 0;
            if ($ra !== $rb) {
                return $rb <=> $ra;
            }
            if ($a['total_hits'] !== $b['total_hits']) {
                return $b['total_hits'] <=> $a['total_hits'];
            }
            return $a['node_id'] <=> $b['node_id'];
        });

        return $out;
    }

    /**
     * 异常行为检测（支持单节点与跨节点多机异常聚合升级）。
     *
     * @return array<int, array<string, mixed>>
     */
    private function computeAnomalyAlerts(int $since, int $now, int $violThresh, int $hitsThresh, int $nodeId = 0): array
    {
        if ($violThresh <= 0 && $hitsThresh <= 0) {
            return [];
        }

        $byUser = [];

        if ($violThresh > 0) {
            $violQ = DB::table('v2_access_audit_logs as l')
                ->leftJoin('v2_user as u', 'u.id', '=', 'l.user_id')
                ->where('l.created_at', '>=', $since)
                ->where('l.is_flagged', 1);
            if ($nodeId > 0) {
                $violQ->where('l.node_id', $nodeId);
            }
            $violRows = $violQ
                ->groupBy('l.user_id', 'u.email')
                ->selectRaw('l.user_id, u.email as user_email, COUNT(*) as flagged_records, COALESCE(SUM(l.hit_count), 0) as flagged_hits, COUNT(DISTINCT l.node_id) as node_count')
                ->havingRaw('COUNT(*) >= ?', [$violThresh])
                ->orderByDesc('flagged_records')
                ->limit(15)
                ->get();

            foreach ($violRows as $r) {
                $uid = (int) $r->user_id;
                $nc = (int) $r->node_count;
                $reasons = ["周期内命中违规 {$r->flagged_records} 条（≥{$violThresh}）"];
                if ($nc >= 2) {
                    $reasons[] = "跨 {$nc} 台节点并发触发违规";
                }
                $byUser[$uid] = [
                    'user_id' => $uid,
                    'user_email' => $r->user_email,
                    'severity' => 'high',
                    'flagged_records' => (int) $r->flagged_records,
                    'flagged_hits' => (int) $r->flagged_hits,
                    'burst_hits_1h' => 0,
                    'distinct_hosts_1h' => 0,
                    'node_count' => $nc,
                    'reasons' => $reasons,
                ];
            }
        }

        if ($hitsThresh > 0) {
            $burstSince = $now - 3600;
            $burstQ = DB::table('v2_access_audit_logs as l')
                ->leftJoin('v2_user as u', 'u.id', '=', 'l.user_id')
                ->where('l.created_at', '>=', $burstSince);
            if ($nodeId > 0) {
                $burstQ->where('l.node_id', $nodeId);
            }
            $burstRows = $burstQ
                ->groupBy('l.user_id', 'u.email')
                ->selectRaw('l.user_id, u.email as user_email, COALESCE(SUM(l.hit_count), 0) as burst_hits, COUNT(DISTINCT l.target_host) as distinct_hosts, COUNT(DISTINCT l.node_id) as node_count')
                ->havingRaw('COALESCE(SUM(l.hit_count), 0) >= ?', [$hitsThresh])
                ->orderByDesc('burst_hits')
                ->limit(15)
                ->get();

            foreach ($burstRows as $r) {
                $uid = (int) $r->user_id;
                $hits = (int) $r->burst_hits;
                $hosts = (int) $r->distinct_hosts;
                $nc = (int) $r->node_count;
                $reason = "近 1 小时高频访问 {$hits} 次（{$hosts} 个域名，≥{$hitsThresh}）";
                if (isset($byUser[$uid])) {
                    $byUser[$uid]['burst_hits_1h'] = $hits;
                    $byUser[$uid]['distinct_hosts_1h'] = $hosts;
                    $byUser[$uid]['node_count'] = max($byUser[$uid]['node_count'], $nc);
                    $byUser[$uid]['reasons'][] = $reason;
                } else {
                    $reasons = [$reason];
                    if ($nc >= 2) {
                        $reasons[] = "跨 {$nc} 台节点并发突发";
                    }
                    $byUser[$uid] = [
                        'user_id' => $uid,
                        'user_email' => $r->user_email,
                        'severity' => ($hits >= $hitsThresh * 3 || $nc >= 2) ? 'high' : 'medium',
                        'flagged_records' => 0,
                        'flagged_hits' => 0,
                        'burst_hits_1h' => $hits,
                        'distinct_hosts_1h' => $hosts,
                        'node_count' => $nc,
                        'reasons' => $reasons,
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
     * 把主机名归并为主域名（如 sub.a.googleapis.com -> googleapis.com，IP 字面量原样保留）。
     */
    public static function extractRootDomain(string $host): string
    {
        $h = strtolower(trim($host, " \t\n\r\0\x0B.[]"));
        if ($h === '' || filter_var($h, FILTER_VALIDATE_IP) !== false) {
            return $h;
        }
        if (substr_count($h, ':') === 1 && preg_match('/^(.+):[0-9]+$/', $h, $m)) {
            $h = trim($m[1], '.');
            if ($h === '' || filter_var($h, FILTER_VALIDATE_IP) !== false) {
                return $h;
            }
        }
        $parts = explode('.', $h);
        $cnt = count($parts);
        if ($cnt <= 2) {
            return $h;
        }
        $lastTwo = $parts[$cnt - 2] . '.' . $parts[$cnt - 1];
        if (in_array($lastTwo, self::MULTI_LABEL_TLDS, true) && $cnt >= 3) {
            return $parts[$cnt - 3] . '.' . $lastTwo;
        }
        return $lastTwo;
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
            Cache::forget("access_audit:stats:v3:{$h}:n0");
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
            fwrite($out, "\xEF\xBB\xBF");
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
            self::forgetStatsCache();
        }

        return response()->json(['data' => ['deleted' => $deleted, 'older_than_days' => $days]]);
    }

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
