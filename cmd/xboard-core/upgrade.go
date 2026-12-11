package main

import (
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"
)

var strictSemverRe = regexp.MustCompile(`^v([0-9]+)\.([0-9]+)\.([0-9]+)$`)

// parseSemver 解析严格稳定版本号（vX.Y.Z 或 X.Y.Z），拒绝预发布/含特殊字符的输入。
func parseSemver(raw string) ([3]int, string, bool) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return [3]int{}, "", false
	}
	if !strings.HasPrefix(s, "v") {
		s = "v" + s
	}
	m := strictSemverRe.FindStringSubmatch(s)
	if m == nil {
		return [3]int{}, "", false
	}
	maj, err1 := strconv.Atoi(m[1])
	min, err2 := strconv.Atoi(m[2])
	pat, err3 := strconv.Atoi(m[3])
	if err1 != nil || err2 != nil || err3 != nil {
		return [3]int{}, "", false
	}
	return [3]int{maj, min, pat}, s, true
}

// isNewerVersion 仅当 target 与 current 均为合法稳定 semver 且 target > current 时返回 true。
func isNewerVersion(current, target string) (string, bool) {
	cur, _, ok1 := parseSemver(current)
	tgt, norm, ok2 := parseSemver(target)
	if !ok1 || !ok2 {
		return "", false
	}
	for i := 0; i < 3; i++ {
		if tgt[i] > cur[i] {
			return norm, true
		}
		if tgt[i] < cur[i] {
			return "", false
		}
	}
	return "", false
}

// upgradeTrigger 管理非特权节点进程向 root systemd path 单元（xboard-core-updater.path）递交升级信号：
// 只写严格校验过的 "vX.Y.Z\n"，带同版本冷却时间防止重复触发，且保持最小权限隔离。
type upgradeTrigger struct {
	mu           sync.Mutex
	lastVersion  string
	lastIssuedAt time.Time
	cooldown     time.Duration
}

func newUpgradeTrigger() *upgradeTrigger {
	return &upgradeTrigger{cooldown: 10 * time.Minute}
}

func (u *upgradeTrigger) maybeRequest(enabled bool, triggerFile, currentVer, desiredVer string) (bool, error) {
	if !enabled {
		return false, nil
	}
	desired := strings.TrimSpace(desiredVer)
	if desired == "" {
		return false, nil
	}
	// 严格只接受带 v 前缀的稳定版 vX.Y.Z
	if !strictSemverRe.MatchString(desired) {
		slog.Warn("ignoring invalid desired_version from panel", "desired", desired)
		return false, nil
	}
	norm, newer := isNewerVersion(currentVer, desired)
	if !newer {
		return false, nil
	}
	path := strings.TrimSpace(triggerFile)
	if path == "" {
		return false, fmt.Errorf("upgrade trigger file path is empty")
	}

	u.mu.Lock()
	if u.lastVersion == norm && time.Since(u.lastIssuedAt) < u.cooldown {
		u.mu.Unlock()
		return false, nil
	}
	u.lastVersion = norm
	u.lastIssuedAt = time.Now()
	u.mu.Unlock()

	if dir := filepath.Dir(path); dir != "" && dir != "." {
		if err := os.MkdirAll(dir, 0o750); err != nil {
			return false, fmt.Errorf("mkdir upgrade trigger dir: %w", err)
		}
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, []byte(norm+"\n"), 0o640); err != nil {
		return false, fmt.Errorf("write upgrade trigger tmp: %w", err)
	}
	if err := os.Rename(tmp, path); err != nil {
		_ = os.Remove(tmp)
		return false, fmt.Errorf("rename upgrade trigger: %w", err)
	}
	slog.Warn("panel requested seamless node upgrade; trigger written for xboard-core-updater",
		"current", currentVer, "target", norm, "trigger_file", path)
	return true, nil
}
