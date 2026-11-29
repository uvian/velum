<?php

namespace Plugin\AccessAudit\Controllers;

use App\Http\Controllers\Controller;
use App\Services\Plugin\PluginConfigService;
use Illuminate\Database\Query\Builder;
use Illuminate\Http\JsonResponse;
use Illuminate\Http\Request;
use Illuminate\Support\Facades\DB;
use Symfony\Component\HttpFoundation\StreamedResponse;

class AdminAuditController extends Controller
{
    public function logs(Request $request): JsonResponse
    {
        $page = max(1, (int) $request->query('page', 1));
        $pageSize = max(10, min(200, (int) $request->query('page_size', 50)));

        $query = $this->filteredQuery($request);
        $total = (clone $query)->count();

        $items = $query
            ->select([
                'l.id',
                'l.node_id',
                'l.user_id',
                'u.email as user_email',
                's.name as node_name',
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
            ])
            ->orderByDesc('l.id')
            ->offset(($page - 1) * $pageSize)
            ->limit($pageSize)
            ->get();

        return response()->json([
            'data' => $items,
            'total' => $total,
            'page' => $page,
            'page_size' => $pageSize,
        ]);
    }

    public function stats(Request $request): JsonResponse
    {
        $hours = max(1, min(720, (int) $request->query('hours', 24)));
        $since = time() - ($hours * 3600);

        $summary = DB::table('v2_access_audit_logs')
            ->where('created_at', '>=', $since)
            ->selectRaw('COUNT(*) as total_rows, COALESCE(SUM(hit_count), 0) as total_hits, COALESCE(SUM(CASE WHEN is_flagged = 1 THEN 1 ELSE 0 END), 0) as flagged_rows, COUNT(DISTINCT user_id) as active_users')
            ->first();

        $topFlaggedUsers = DB::table('v2_access_audit_logs as l')
            ->leftJoin('v2_user as u', 'u.id', '=', 'l.user_id')
            ->where('l.created_at', '>=', $since)
            ->where('l.is_flagged', true)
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

    public function export(Request $request): StreamedResponse
    {
        $query = $this->filteredQuery($request)
            ->select([
                'l.id', 'l.created_at', 'l.node_id', 's.name as node_name',
                'l.user_id', 'u.email as user_email', 'l.src_ip',
                'l.target_host', 'l.target_port', 'l.network', 'l.action',
                'l.hit_count', 'l.is_flagged', 'l.matched_rule',
            ])
            ->orderByDesc('l.id')
            ->limit(20000);

        $filename = 'access-audit-' . date('Ymd-His') . '.csv';

        return response()->streamDownload(function () use ($query) {
            $out = fopen('php://output', 'w');
            if ($out === false) {
                return;
            }
            fwrite($out, "\xEF\xBB\xBF");
            fputcsv($out, ['ID', 'Time', 'NodeID', 'NodeName', 'UserID', 'Email', 'SourceIP', 'Host', 'Port', 'Network', 'Action', 'Hits', 'Flagged', 'Rule']);
            foreach ($query->cursor() as $row) {
                fputcsv($out, [
                    $row->id,
                    date('Y-m-d H:i:s', (int) $row->created_at),
                    $row->node_id,
                    $row->node_name ?? '',
                    $row->user_id,
                    $row->user_email ?? '',
                    $row->src_ip,
                    $row->target_host,
                    $row->target_port,
                    $row->network,
                    $row->action,
                    $row->hit_count,
                    $row->is_flagged ? 'YES' : 'NO',
                    $row->matched_rule ?? '',
                ]);
            }
            fclose($out);
        }, $filename, ['Content-Type' => 'text/csv; charset=UTF-8']);
    }

    public function purge(Request $request): JsonResponse
    {
        $defaultDays = 14;
        try {
            $cfg = app(PluginConfigService::class)->getConfig('access_audit');
            $defaultDays = max(1, (int) ($cfg['retention_days'] ?? 14));
        } catch (\Throwable) {
        }

        $days = max(0, (int) $request->input('older_than_days', $defaultDays));
        $cutoff = time() - ($days * 86400);
        $deleted = 0;

        for ($i = 0; $i < 20; $i++) {
            $ids = DB::table('v2_access_audit_logs')
                ->where('created_at', '<', $cutoff)
                ->orderBy('id')
                ->limit(5000)
                ->pluck('id')
                ->all();
            if (empty($ids)) {
                break;
            }
            $deleted += DB::table('v2_access_audit_logs')->whereIn('id', $ids)->delete();
        }

        return response()->json([
            'data' => ['deleted' => $deleted, 'older_than_days' => $days],
        ]);
    }

    private function filteredQuery(Request $request): Builder
    {
        $q = DB::table('v2_access_audit_logs as l')
            ->leftJoin('v2_user as u', 'u.id', '=', 'l.user_id')
            ->leftJoin('v2_server as s', 's.id', '=', 'l.node_id');

        if ($uid = (int) $request->query('user_id', 0)) {
            $q->where('l.user_id', $uid);
        }
        if ($email = trim((string) $request->query('email', ''))) {
            $q->where('u.email', 'like', '%' . $email . '%');
        }
        if ($nodeId = (int) $request->query('node_id', 0)) {
            $q->where('l.node_id', $nodeId);
        }
        if ($host = trim((string) $request->query('host', ''))) {
            $q->where('l.target_host', 'like', '%' . strtolower($host) . '%');
        }
        if ($action = trim((string) $request->query('action', ''))) {
            $q->where('l.action', strtolower($action));
        }
        if ($request->query('flagged') === '1' || $request->query('flagged') === 'true') {
            $q->where('l.is_flagged', true);
        }
        if ($start = (int) $request->query('start_at', 0)) {
            $q->where('l.created_at', '>=', $start);
        }
        if ($end = (int) $request->query('end_at', 0)) {
            $q->where('l.created_at', '<=', $end);
        }

        return $q;
    }
}
