<?php

use Illuminate\Support\Facades\Route;
use Plugin\AccessAudit\Controllers\DashboardController;

// 管理员访问审计可视化页面（HTML 外壳不含敏感数据，全部数据经由 Sanctum admin API 鉴权拉取）
Route::get('/plugin/access-audit/dashboard', [DashboardController::class, 'index']);

// 管理后台快捷入口注入脚本（在左侧菜单与本插件卡片注入「打开审计看板」按钮）
Route::get('/plugin/access-audit/admin-entry.js', [DashboardController::class, 'adminEntryScript']);
