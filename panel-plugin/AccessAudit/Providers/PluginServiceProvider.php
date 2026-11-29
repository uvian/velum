<?php

namespace Plugin\AccessAudit\Providers;

use Illuminate\Routing\Router;
use Illuminate\Support\ServiceProvider;
use Plugin\AccessAudit\Middleware\InjectClashMlkemMiddleware;

class PluginServiceProvider extends ServiceProvider
{
    public function boot(Router $router): void
    {
        // 零侵入挂载到 api / web 中间件组，仅在 Clash 订阅响应含 reality-opts 时追加 support-x25519mlkem768: true
        $router->pushMiddlewareToGroup('api', InjectClashMlkemMiddleware::class);
        $router->pushMiddlewareToGroup('web', InjectClashMlkemMiddleware::class);
    }
}
