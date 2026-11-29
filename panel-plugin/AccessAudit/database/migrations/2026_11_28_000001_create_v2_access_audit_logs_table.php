<?php

use Illuminate\Database\Migrations\Migration;
use Illuminate\Database\Schema\Blueprint;
use Illuminate\Support\Facades\DB;
use Illuminate\Support\Facades\Schema;

return new class extends Migration
{
    public function up(): void
    {
        if (Schema::hasTable('v2_access_audit_logs')) {
            return;
        }

        Schema::create('v2_access_audit_logs', function (Blueprint $table) {
            $table->engine = 'InnoDB';
            $table->charset = 'utf8mb4';
            $table->collation = 'utf8mb4_unicode_ci';

            $table->bigIncrements('id');
            $table->unsignedInteger('node_id');
            $table->unsignedInteger('user_id');
            $table->string('src_ip', 64)->default('');
            $table->string('target_host', 255);
            $table->unsignedSmallInteger('target_port')->default(0);
            $table->string('network', 8)->default('tcp');
            $table->string('action', 16)->default('direct');
            $table->unsignedInteger('hit_count')->default(1);
            $table->boolean('is_flagged')->default(false);
            $table->string('matched_rule', 128)->nullable();
            $table->unsignedInteger('first_seen_at');
            $table->unsignedInteger('last_seen_at');
            $table->unsignedInteger('created_at');

            $table->index(['user_id', 'created_at'], 'idx_audit_user_time');
            $table->index(['is_flagged', 'created_at'], 'idx_audit_flagged_time');
            $table->index(['node_id', 'created_at'], 'idx_audit_node_time');
            $table->index(['created_at'], 'idx_audit_created_at');
        });

        // MariaDB/MySQL 上使用前缀索引加速域名反查同时避免 utf8mb4 索引长度超限；SQLite 走普通索引。
        $driver = DB::connection()->getDriverName();
        if (in_array($driver, ['mysql', 'mariadb'], true)) {
            DB::statement('CREATE INDEX idx_audit_host_time ON v2_access_audit_logs (target_host(128), created_at)');
        } else {
            Schema::table('v2_access_audit_logs', function (Blueprint $table) {
                $table->index(['target_host', 'created_at'], 'idx_audit_host_time');
            });
        }
    }

    public function down(): void
    {
        Schema::dropIfExists('v2_access_audit_logs');
    }
};
