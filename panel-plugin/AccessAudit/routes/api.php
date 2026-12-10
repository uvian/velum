<?php

use Illuminate\Support\Facades\Route;
use Plugin\AccessAudit\Controllers\AdminAuditController;
use Plugin\AccessAudit\Controllers\ReportController;

// 节点批量上报与主动封禁规则拉取接口：挂载 Xboard 原生 server.v2 中间件，自动复用 server_token / machine_id 鉴权
Route::prefix('api/v2/plugin/access-audit')
    ->middleware('server.v2')
    ->group(function () {
        Route::post('/report', [ReportController::class, 'store']);
        Route::get('/rules', [ReportController::class, 'rules']);
    });

// 管理员审计查询与导出接口：挂载 Xboard 原生 admin 中间件（Sanctum Bearer 管理员鉴权）
Route::prefix('api/v2/plugin/access-audit/admin')
    ->middleware('admin')
    ->group(function () {
        Route::get('/logs', [AdminAuditController::class, 'logs']);
        Route::get('/stats', [AdminAuditController::class, 'stats']);
        Route::get('/export', [AdminAuditController::class, 'export']);
        Route::post('/purge', [AdminAuditController::class, 'purge']);
        Route::get('/block-rules', [AdminAuditController::class, 'blockRules']);
        Route::post('/block-rules', [AdminAuditController::class, 'updateBlockRules']);
    });
