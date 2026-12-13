<?php

use Illuminate\Database\Migrations\Migration;
use Illuminate\Database\Schema\Blueprint;
use Illuminate\Support\Facades\DB;
use Illuminate\Support\Facades\Schema;

return new class extends Migration
{
    public function up(): void
    {
        if (!Schema::hasTable('v2_access_audit_logs')) {
            return;
        }

        if ($this->hasIndex('v2_access_audit_logs', 'idx_audit_action_time')) {
            return;
        }

        Schema::table('v2_access_audit_logs', function (Blueprint $table) {
            // 加速看板按动作（例如仅查 action='block' 主动拦截记录）+ 时间窗口的分页检索与导出
            $table->index(['action', 'created_at'], 'idx_audit_action_time');
        });
    }

    public function down(): void
    {
        if (!Schema::hasTable('v2_access_audit_logs')) {
            return;
        }

        if (!$this->hasIndex('v2_access_audit_logs', 'idx_audit_action_time')) {
            return;
        }

        Schema::table('v2_access_audit_logs', function (Blueprint $table) {
            $table->dropIndex('idx_audit_action_time');
        });
    }

    private function hasIndex(string $table, string $indexName): bool
    {
        $driver = DB::connection()->getDriverName();
        if (in_array($driver, ['mysql', 'mariadb'], true)) {
            $rows = DB::select('SHOW INDEX FROM `' . $table . '` WHERE Key_name = ?', [$indexName]);
            return !empty($rows);
        }
        if ($driver === 'sqlite') {
            $rows = DB::select("PRAGMA index_list('{$table}')");
            foreach ($rows as $r) {
                if (($r->name ?? '') === $indexName) {
                    return true;
                }
            }
            return false;
        }
        return false;
    }
};
