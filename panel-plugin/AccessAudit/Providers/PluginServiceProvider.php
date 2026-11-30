<?php

namespace Plugin\AccessAudit\Providers;

use Illuminate\Routing\Router;
use Illuminate\Support\ServiceProvider;
use Plugin\AccessAudit\Middleware\InjectAdminEntryMiddleware;
use Plugin\AccessAudit\Middleware\InjectClashMlkemMiddleware;

class PluginServiceProvider extends ServiceProvider
{
    public function boot(Router $router): void
    {
        // 1) 零侵入为 Clash/Mihomo REALITY 订阅追加 support-x25519mlkem768: true
        $router->pushMiddlewareToGroup('api', InjectClashMlkemMiddleware::class);
        $router->pushMiddlewareToGroup('web', InjectClashMlkemMiddleware::class);
        // 2) 零侵入为 Xboard 管理后台 SPA 注入「打开审计看板」快捷入口按钮
        $router->pushMiddlewareToGroup('web', InjectAdminEntryMiddleware::class);
    }
}
