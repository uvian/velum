<?php

namespace Plugin\AccessAudit\Controllers;

use App\Http\Controllers\Controller;
use Illuminate\Http\JsonResponse;
use Illuminate\Http\Request;
use Illuminate\Support\Facades\DB;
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
     * 仪表盘汇总统计（最近 N 小时总记录、总命中、违规数、Top 违规用户、Top 访问域名）。
     */
    public function stats(Request $request): JsonResponse
    {
        $hours = max(1, min(720, (int) $request->query('hours', 24)));
        $since = time() - $hours * 3600;

        $summary = DB::table('v2_access_audit_logs')
            ->where('created_at', '>=', $since)
            ->selectRaw('COUNT(*) as total_rows, COALESCE(SUM(hit_count), 0) as total_hits, COUNT(DISTINCT user_id) as active_users, COALESCE(SUM(CASE WHEN is_flagged = 1 THEN 1 ELSE 0 END), 0) as flagged_rows')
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
            ->selectRaw('target_host, SUM(hit_count) as total_hits, COUNT(DISTINCT user_id) as user_count, MAX(is_flagged) as is_flagged')
            ->orderByDesc('total_hits')
            ->limit(15)
            ->get();

        return response()->json([
            'data' => [
                'hours' => $hours,
                'summary' => $summary,
                'top_flagged_users' => $topFlaggedUsers,
                'top_hosts' => $topHosts,
            ],
        ]);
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
