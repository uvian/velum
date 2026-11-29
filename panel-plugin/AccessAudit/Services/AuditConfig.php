<?php

namespace Plugin\AccessAudit\Services;

use App\Services\Plugin\PluginConfigService;

/**
 * 统一读取 AccessAudit 插件配置。
 * Xboard 的 PluginConfigService::getConfig() 返回的是带元信息的数组
 * ['key' => ['type' => ..., 'value' => <实际值>]]，这里统一解包出标量值。
 */
class AuditConfig
{
    public static function all(): array
    {
        try {
            $raw = app(PluginConfigService::class)->getConfig('access_audit');
            if (!is_array($raw)) {
                return [];
            }
            $out = [];
            foreach ($raw as $k => $v) {
                $out[$k] = (is_array($v) && array_key_exists('value', $v)) ? $v['value'] : $v;
            }
            return $out;
        } catch (\Throwable) {
            return [];
        }
    }

    public static function get(string $key, mixed $default = null): mixed
    {
        $all = self::all();
        return array_key_exists($key, $all) ? $all[$key] : $default;
    }
}
