<?php

namespace Plugin\AccessAudit;

use App\Services\Plugin\AbstractPlugin;
use Illuminate\Console\Scheduling\Schedule;
use Illuminate\Support\Facades\DB;
use Illuminate\Support\Facades\Log;
use Illuminate\Support\Facades\Schema;

class Plugin extends AbstractPlugin
{
    public function boot(): void
    {
        // 路由、视图与中间件由 PluginManager + Providers\PluginServiceProvider 自动加载
    }

    public function schedule(Schedule $schedule): void
    {
        // 每日凌晨 03:30 分批清理过期访问审计日志，避免 MariaDB 大事务锁表
        $schedule->call(function () {
            if (!Schema::hasTable('v2_access_audit_logs')) {
                return;
            }
            $days = max(1, (int) \Plugin\AccessAudit\Services\AuditConfig::get('retention_days', 14));
            $cutoff = time() - ($days * 86400);
            $deletedTotal = 0;

            for ($round = 0; $round < 50; $round++) {
                $ids = DB::table('v2_access_audit_logs')
                    ->where('created_at', '<', $cutoff)
                    ->orderBy('id')
                    ->limit(5000)
                    ->pluck('id')
                    ->all();

                if (empty($ids)) {
                    break;
                }
                $deletedTotal += DB::table('v2_access_audit_logs')->whereIn('id', $ids)->delete();
            }

            if ($deletedTotal > 0) {
                Log::info('AccessAudit scheduled cleanup finished', [
                    'retention_days' => $days,
                    'deleted' => $deletedTotal,
                ]);
            }
        })->dailyAt('03:30')->name('access_audit_cleanup')->withoutOverlapping();
    }
}
