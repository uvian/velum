<?php

namespace Plugin\AccessAudit;

use App\Services\Plugin\AbstractPlugin;
use Illuminate\Console\Scheduling\Schedule;
use Illuminate\Support\Facades\DB;
use Illuminate\Support\Facades\Log;
use Plugin\AccessAudit\Services\AuditConfig;

class Plugin extends AbstractPlugin
{
    public function boot(): void
    {
        // 中间件由 Providers\PluginServiceProvider 统一挂载，路由与视图由 Xboard PluginManager 自动加载。
    }

    /**
     * 每日凌晨按 created_at 索引分批清理过期审计日志（小批次 + 时间上限保护，避免 MariaDB 锁表或积压膨胀）。
     */
    public function schedule(Schedule $schedule): void
    {
        $schedule->call(function (): void {
            $days = max(1, (int) AuditConfig::get('retention_days', 14));
            $cutoff = time() - $days * 86400;
            $deleted = 0;
            $deadline = microtime(true) + 60.0;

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
                usleep(20000); // 20ms 退让，降低与并发上报写入的 InnoDB 锁竞争
            }

            if ($deleted > 0) {
                Log::info("AccessAudit: purged {$deleted} expired audit rows older than {$days} days");
            }
        })->dailyAt('03:30')->name('access-audit:purge-expired')->withoutOverlapping();
    }
}
