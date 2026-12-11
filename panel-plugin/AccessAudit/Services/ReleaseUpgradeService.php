<?php

namespace Plugin\AccessAudit\Services;

use Illuminate\Support\Facades\Artisan;
use Illuminate\Support\Facades\Cache;
use Illuminate\Support\Facades\DB;
use Illuminate\Support\Facades\Http;
use Illuminate\Support\Facades\Log;

/**
 * 版本检测、节点集群心跳元信息缓存、看板一键升级插件（强制 SHA-256 + Zip Slip 防护 + 备份）与节点无感升级下发服务。
 */
class ReleaseUpgradeService
{
    public const REPO = 'uvian/velum';
    private const CACHE_LATEST_KEY = 'access_audit:release:latest:v1';
    private const CACHE_KNOWN_NODES_KEY = 'access_audit:known_node_ids';
    private const CACHE_NODE_META_PREFIX = 'access_audit:node_meta:';

    public static function pluginDir(): string
    {
        return dirname(__DIR__);
    }

    public static function installedPluginVersion(): string
    {
        $cfgPath = self::pluginDir() . '/config.json';
        if (is_file($cfgPath)) {
            $raw = @file_get_contents($cfgPath);
            if (is_string($raw)) {
                $decoded = json_decode($raw, true);
                if (is_array($decoded) && !empty($decoded['version'])) {
                    return (string) $decoded['version'];
                }
            }
        }
        return '1.4.0';
    }

    public static function isValidSemverTag(string $tag): bool
    {
        return (bool) preg_match('/^v[0-9]+\.[0-9]+\.[0-9]+$/', trim($tag));
    }

    /**
     * 记录节点在 /rules 或 /report 请求头中携带的运行版本、内核、协议与自动升级能力。
     *
     * @param array<string, mixed> $meta
     */
    public static function recordNodeMeta(int $nodeId, array $meta): void
    {
        if ($nodeId <= 0) {
            return;
        }
        $clean = [
            'node_id' => $nodeId,
            'agent_version' => self::cleanHeader((string) ($meta['agent_version'] ?? ''), 32),
            'kernel' => self::cleanHeader((string) ($meta['kernel'] ?? ''), 64),
            'protocol' => self::cleanHeader((string) ($meta['protocol'] ?? ''), 64),
            'upgrade_cap' => ($meta['upgrade_cap'] ?? '') === 'enabled' ? 'enabled' : 'disabled',
            'last_seen_at' => time(),
        ];
        try {
            Cache::put(self::CACHE_NODE_META_PREFIX . $nodeId, $clean, 86400);
            $known = Cache::get(self::CACHE_KNOWN_NODES_KEY, []);
            if (!is_array($known)) {
                $known = [];
            }
            if (!in_array($nodeId, $known, true)) {
                $known[] = $nodeId;
                Cache::put(self::CACHE_KNOWN_NODES_KEY, array_values($known), 86400 * 7);
            }
        } catch (\Throwable) {
            // 缓存不可用时不阻断主流程
        }
    }

    /**
     * @return array<int, array<string, mixed>>
     */
    public static function allNodeMeta(array $extraNodeIds = []): array
    {
        $ids = $extraNodeIds;
        try {
            $known = Cache::get(self::CACHE_KNOWN_NODES_KEY, []);
            if (is_array($known)) {
                $ids = array_merge($ids, $known);
            }
        } catch (\Throwable) {
        }
        $ids = array_values(array_unique(array_filter(array_map('intval', $ids), static fn (int $i): bool => $i > 0)));
        $out = [];
        foreach ($ids as $id) {
            try {
                $m = Cache::get(self::CACHE_NODE_META_PREFIX . $id);
                if (is_array($m)) {
                    $out[$id] = $m;
                }
            } catch (\Throwable) {
            }
        }
        return $out;
    }

    /**
     * 获取最新稳定版 GitHub Release（仅正式版，自动跳过 pre-release/draft，缓存 15 分钟）。
     *
     * @return array<string, mixed>
     */
    public static function latestRelease(bool $forceRefresh = false): array
    {
        if (!$forceRefresh) {
            $cached = Cache::get(self::CACHE_LATEST_KEY);
            if (is_array($cached)) {
                return $cached;
            }
        }
        $apiUrl = 'https://api.github.com/repos/' . self::REPO . '/releases/latest';
        try {
            $resp = Http::timeout(10)
                ->withHeaders([
                    'Accept' => 'application/vnd.github+json',
                    'User-Agent' => 'Xboard-AccessAudit/' . self::installedPluginVersion(),
                ])
                ->get($apiUrl);

            if (!$resp->successful()) {
                return [
                    'ok' => false,
                    'error' => 'GitHub API HTTP ' . $resp->status(),
                    'checked_at' => time(),
                ];
            }
            $data = $resp->json();
            if (!is_array($data) || empty($data['tag_name'])) {
                return ['ok' => false, 'error' => '无效的 Release 响应', 'checked_at' => time()];
            }
            $tag = trim((string) $data['tag_name']);
            $assets = [];
            foreach (($data['assets'] ?? []) as $a) {
                if (is_array($a) && !empty($a['name'])) {
                    $assets[] = [
                        'name' => (string) $a['name'],
                        'size' => (int) ($a['size'] ?? 0),
                        'url' => (string) ($a['browser_download_url'] ?? ''),
                    ];
                }
            }
            $body = trim((string) ($data['body'] ?? ''));
            if (strlen($body) > 1600) {
                $body = substr($body, 0, 1600) . "\n...";
            }
            $out = [
                'ok' => true,
                'repo' => self::REPO,
                'tag_name' => $tag,
                'name' => (string) ($data['name'] ?? $tag),
                'prerelease' => (bool) ($data['prerelease'] ?? false),
                'published_at' => (string) ($data['published_at'] ?? ''),
                'html_url' => (string) ($data['html_url'] ?? ('https://github.com/' . self::REPO . '/releases/tag/' . $tag)),
                'notes' => $body,
                'assets' => $assets,
                'checked_at' => time(),
            ];
            Cache::put(self::CACHE_LATEST_KEY, $out, 900);
            return $out;
        } catch (\Throwable $e) {
            return [
                'ok' => false,
                'error' => $e->getMessage(),
                'checked_at' => time(),
            ];
        }
    }

    /**
     * 下发或清空节点集群的期望升级版本（严格只允许空串或 vX.Y.Z）。
     *
     * @return array<string, mixed>
     */
    public static function setDesiredNodeVersion(string $version): array
    {
        $v = trim($version);
        if ($v !== '' && !self::isValidSemverTag($v)) {
            throw new \InvalidArgumentException('版本号格式必须为 vX.Y.Z（如 v0.4.0）或留空取消');
        }
        AuditConfig::update(['desired_node_version' => $v]);
        return [
            'desired_node_version' => $v,
            'message' => $v !== ''
                ? "已向节点集群下发目标版本 {$v}：开启了无感升级守卫的节点将在下个同步周期（≤5 分钟）自动完成 SHA256 校验、-smoke 自检与平滑升级。"
                : '已清除节点目标升级版本。',
        ];
    }

    /**
     * 从官方 GitHub Release 一键升级本插件（强校验 SHA256SUMS.txt + Zip Slip 防护 + 升级前自动备份）。
     *
     * @return array<string, mixed>
     */
    public static function upgradePlugin(string $tag): array
    {
        $tag = trim($tag);
        if (!self::isValidSemverTag($tag)) {
            return ['ok' => false, 'message' => '非法版本号：仅接受正式稳定版本 vX.Y.Z'];
        }

        $zipName = 'velum-plugin-AccessAudit.zip';
        $legacyZipName = 'xboard-plugin-AccessAudit.zip';
        $directZipUrl = 'https://github.com/' . self::REPO . '/releases/download/' . $tag . '/' . $zipName;
        $directSumUrl = 'https://github.com/' . self::REPO . '/releases/download/' . $tag . '/SHA256SUMS.txt';
        $fallbackCmd = sprintf(
            'curl -fSL -o /tmp/%s %s && unzip -o /tmp/%s -d plugins/ && rm -f /tmp/%s',
            $zipName,
            $directZipUrl,
            $zipName,
            $zipName
        );

        if (!class_exists(\ZipArchive::class)) {
            return [
                'ok' => false,
                'message' => '当前 PHP 环境未安装 zip 扩展（ZipArchive），请在 Xboard 后台「插件管理」手动上传 zip 覆盖升级。',
                'download_url' => $directZipUrl,
                'fallback_cmd' => $fallbackCmd,
            ];
        }

        $pluginDir = self::pluginDir();
        if (!is_dir($pluginDir) || !is_writable($pluginDir)) {
            return [
                'ok' => false,
                'message' => "插件目录 {$pluginDir} 不可写（常见于只读容器或权限归属 root），请通过后台「插件管理」上传升级或执行下方命令。",
                'download_url' => $directZipUrl,
                'fallback_cmd' => $fallbackCmd,
            ];
        }

        $mirror = trim((string) AuditConfig::get('release_mirror_url', ''));
        $sumUrl = self::applyMirror($directSumUrl, $mirror);

        $tmpDir = rtrim(sys_get_temp_dir(), '/') . '/access-audit-upg-' . bin2hex(random_bytes(6));
        if (!@mkdir($tmpDir, 0700, true)) {
            return ['ok' => false, 'message' => '创建临时目录失败', 'download_url' => $directZipUrl, 'fallback_cmd' => $fallbackCmd];
        }

        try {
            $sumBody = null;
            $sumStatus = 0;
            try {
                $directResp = Http::timeout(10)->withHeaders(['User-Agent' => 'Velum-AccessAudit/1.4'])->get($directSumUrl);
                $sumStatus = $directResp->status();
                if ($directResp->successful()) {
                    $sumBody = (string) $directResp->body();
                }
            } catch (\Throwable) {
                $sumBody = null;
            }
            if ($sumBody === null && $sumUrl !== $directSumUrl) {
                $mirrorResp = Http::timeout(20)->withHeaders(['User-Agent' => 'Velum-AccessAudit/1.4'])->get($sumUrl);
                $sumStatus = $mirrorResp->status();
                if ($mirrorResp->successful()) {
                    $sumBody = (string) $mirrorResp->body();
                }
            }
            if ($sumBody === null) {
                return ['ok' => false, 'message' => '下载 SHA256SUMS.txt 失败（HTTP ' . $sumStatus . '），拒绝未校验升级', 'download_url' => $directZipUrl, 'fallback_cmd' => $fallbackCmd];
            }
            $expectedHash = self::extractChecksum($sumBody, $zipName);
            if ($expectedHash === null) {
                $legacyHash = self::extractChecksum($sumBody, $legacyZipName);
                if ($legacyHash !== null) {
                    $zipName = $legacyZipName;
                    $expectedHash = $legacyHash;
                    $directZipUrl = 'https://github.com/' . self::REPO . '/releases/download/' . $tag . '/' . $zipName;
                }
            }
            if ($expectedHash === null) {
                return ['ok' => false, 'message' => "SHA256SUMS.txt 中未找到 {$zipName} 的校验值", 'download_url' => $directZipUrl, 'fallback_cmd' => $fallbackCmd];
            }

            $zipPath = $tmpDir . '/' . $zipName;
            $zipUrl = self::applyMirror($directZipUrl, $mirror);
            $zipResp = Http::timeout(45)->withHeaders(['User-Agent' => 'Velum-AccessAudit/1.4'])->sink($zipPath)->get($zipUrl);
            if (!$zipResp->successful() || !is_file($zipPath)) {
                return ['ok' => false, 'message' => '下载插件包失败（HTTP ' . $zipResp->status() . '）', 'download_url' => $directZipUrl, 'fallback_cmd' => $fallbackCmd];
            }

            $actualHash = hash_file('sha256', $zipPath);
            if (!is_string($actualHash) || !hash_equals(strtolower($expectedHash), strtolower($actualHash))) {
                return ['ok' => false, 'message' => 'SHA-256 校验失败！已中止升级以保护面板安全。', 'download_url' => $directZipUrl];
            }

            $stageDir = $tmpDir . '/stage';
            @mkdir($stageDir, 0700, true);
            $za = new \ZipArchive();
            if ($za->open($zipPath) !== true) {
                return ['ok' => false, 'message' => '打开插件压缩包失败', 'download_url' => $directZipUrl];
            }
            // 严格 Zip Slip 与符号链接防护
            for ($i = 0; $i < $za->numFiles; $i++) {
                $stat = $za->statIndex($i);
                $name = (string) ($stat['name'] ?? '');
                if ($name === '' || str_contains($name, "\0") || str_contains($name, '..') || str_starts_with($name, '/') || !str_starts_with($name, 'AccessAudit/')) {
                    $za->close();
                    return ['ok' => false, 'message' => '插件包路径校验不通过（拒绝异常路径）'];
                }
                $opsys = (int) ($stat['opsys'] ?? 0);
                $extAttr = (int) ($stat['external_attributes'] ?? 0);
                if ($opsys === \ZipArchive::OPSYS_UNIX && (($extAttr >> 16) & 0170000) === 0120000) {
                    $za->close();
                    return ['ok' => false, 'message' => '插件包包含符号链接，已拒绝解压'];
                }
            }
            if (!$za->extractTo($stageDir)) {
                $za->close();
                return ['ok' => false, 'message' => '解压插件包失败'];
            }
            $za->close();

            $srcPlugin = $stageDir . '/AccessAudit';
            if (!is_file($srcPlugin . '/Plugin.php') || !is_file($srcPlugin . '/config.json')) {
                return ['ok' => false, 'message' => '解压后的插件结构不完整（缺少 Plugin.php 或 config.json）'];
            }
            $newCfg = json_decode((string) file_get_contents($srcPlugin . '/config.json'), true);
            if (!is_array($newCfg) || ($newCfg['code'] ?? '') !== 'access_audit') {
                return ['ok' => false, 'message' => '新包 config.json 插件标识校验失败'];
            }
            $newPluginVer = (string) ($newCfg['version'] ?? $tag);

            // 升级前自动备份原插件目录到 storage
            $backupDir = storage_path('app/access-audit-backups/backup-' . date('Ymd-His'));
            @mkdir($backupDir, 0750, true);
            self::copyDir($pluginDir, $backupDir);

            // 覆盖同步新版本文件
            self::copyDir($srcPlugin, $pluginDir);

            // 同步更新 Xboard plugins 表版本号（若存在）
            try {
                DB::table('v2_plugins')->where('code', 'access_audit')->update(['version' => $newPluginVer]);
            } catch (\Throwable) {
            }

            if (function_exists('opcache_reset')) {
                @opcache_reset();
            }
            try {
                Artisan::call('view:clear');
            } catch (\Throwable) {
            }
            Cache::forget(self::CACHE_LATEST_KEY);

            Log::info("AccessAudit: upgraded plugin in-place to {$tag} (plugin v{$newPluginVer}, sha256={$actualHash})");

            return [
                'ok' => true,
                'upgraded_to' => $tag,
                'plugin_version' => $newPluginVer,
                'sha256' => substr($actualHash, 0, 16) . '...',
                'backup_dir' => $backupDir,
                'message' => "插件已通过 SHA-256 校验并成功升级至 {$tag}（AccessAudit v{$newPluginVer}）。若面板使用 Octane，建议重启一次面板容器以刷新常驻内存。",
            ];
        } catch (\Throwable $e) {
            Log::error('AccessAudit: plugin upgrade failed: ' . $e->getMessage());
            return [
                'ok' => false,
                'message' => '插件升级写入失败：' . $e->getMessage(),
                'download_url' => $directZipUrl,
                'fallback_cmd' => $fallbackCmd,
            ];
        } finally {
            self::removeDir($tmpDir);
        }
    }

    private static function applyMirror(string $directUrl, string $mirror): string
    {
        if ($mirror === '') {
            return $directUrl;
        }
        $p = parse_url($mirror);
        if (!is_array($p) || !in_array(strtolower((string) ($p['scheme'] ?? '')), ['http', 'https'], true)) {
            return $directUrl;
        }
        if (!AlertDispatcher::isSafeWebhookUrl($mirror)) {
            return $directUrl;
        }
        return rtrim($mirror, '/') . '/' . ltrim($directUrl, '/');
    }

    private static function extractChecksum(string $sumBody, string $filename): ?string
    {
        foreach (preg_split('/\r\n|\r|\n/', $sumBody) ?: [] as $line) {
            if (preg_match('/^([0-9a-fA-F]{64})\s+\*?' . preg_quote($filename, '/') . '$/', trim($line), $m)) {
                return strtolower($m[1]);
            }
        }
        return null;
    }

    private static function copyDir(string $src, string $dst): void
    {
        if (!is_dir($dst) && !@mkdir($dst, 0755, true) && !is_dir($dst)) {
            throw new \RuntimeException("无法创建目录：{$dst}");
        }
        $it = new \RecursiveIteratorIterator(
            new \RecursiveDirectoryIterator($src, \FilesystemIterator::SKIP_DOTS),
            \RecursiveIteratorIterator::SELF_FIRST
        );
        foreach ($it as $item) {
            $rel = substr($item->getPathname(), strlen($src) + 1);
            $target = $dst . '/' . $rel;
            if ($item->isDir()) {
                if (!is_dir($target) && !@mkdir($target, 0755, true) && !is_dir($target)) {
                    throw new \RuntimeException("无法创建目录：{$target}");
                }
            } else {
                $parent = dirname($target);
                if (!is_dir($parent) && !@mkdir($parent, 0755, true) && !is_dir($parent)) {
                    throw new \RuntimeException("无法创建目录：{$parent}");
                }
                if (!@copy($item->getPathname(), $target)) {
                    throw new \RuntimeException("写入文件失败：{$rel}");
                }
            }
        }
    }

    private static function removeDir(string $dir): void
    {
        if (!is_dir($dir)) {
            return;
        }
        $it = new \RecursiveIteratorIterator(
            new \RecursiveDirectoryIterator($dir, \FilesystemIterator::SKIP_DOTS),
            \RecursiveIteratorIterator::CHILD_FIRST
        );
        foreach ($it as $item) {
            if ($item->isDir()) {
                @rmdir($item->getPathname());
            } else {
                @unlink($item->getPathname());
            }
        }
        @rmdir($dir);
    }

    private static function cleanHeader(string $s, int $maxLen): string
    {
        $s = preg_replace('/[\x00-\x1F\x7F]+/', '', trim($s)) ?? '';
        return substr($s, 0, $maxLen);
    }
}
