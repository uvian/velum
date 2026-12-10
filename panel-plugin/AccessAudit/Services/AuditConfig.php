<?php

namespace Plugin\AccessAudit\Services;

use App\Services\Plugin\PluginConfigService;
use Illuminate\Support\Facades\Log;

/**
 * 统一读取 Xboard 插件配置：
 * Xboard 的 PluginConfigService::getConfig() 返回的是含元数据的结构
 * `['key' => ['type' => ..., 'value' => <实际值>, ...]]`，
 * 本类负责安全解包为 `['key' => <实际值>]`，并正确处理布尔字符串（"false" => false）。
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
                if (is_array($v) && array_key_exists('value', $v)) {
                    $out[$k] = $v['value'];
                } else {
                    $out[$k] = $v;
                }
            }
            return $out;
        } catch (\Throwable $e) {
            Log::warning('AccessAudit: failed to load plugin config: ' . $e->getMessage());
            return [];
        }
    }

    public static function get(string $key, mixed $default = null): mixed
    {
        $all = self::all();
        return array_key_exists($key, $all) ? $all[$key] : $default;
    }

    /**
     * 安全解析布尔配置，避免 PHP 中 `(bool) "false" === true` 的陷阱。
     */
    public static function getBool(string $key, bool $default = false): bool
    {
        $val = self::get($key, $default);
        return self::toBool($val, $default);
    }

    public static function toBool(mixed $val, bool $default = false): bool
    {
        if (is_bool($val)) {
            return $val;
        }
        if (is_int($val) || is_float($val)) {
            return $val != 0;
        }
        if (is_string($val)) {
            $parsed = filter_var(trim($val), FILTER_VALIDATE_BOOLEAN, FILTER_NULL_ON_FAILURE);
            if ($parsed !== null) {
                return $parsed;
            }
        }
        return $default;
    }

    /**
     * 安全合并并持久化插件配置（PluginConfigService::updateConfig 会以全量键值对覆写 plugins.config）。
     *
     * @param array<string, mixed> $patch
     */
    public static function update(array $patch): bool
    {
        $service = app(PluginConfigService::class);
        $merged = array_merge(self::all(), $patch);
        return (bool) $service->updateConfig('access_audit', $merged);
    }
}
