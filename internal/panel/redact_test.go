package panel

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

type syncBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *syncBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

func (b *syncBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

// 面板把 node token 放在 query 上（ServerV2 只读 input('token')），
// 任何拼了 URL 的错误都会顺手把令牌写进日志。
func TestScrubRemovesSecrets(t *testing.T) {
	in := `Get "https://panel.example/api/v2/server/config?node_id=1&token=s3cr3t-value": dial tcp: i/o timeout`
	out := scrub(in)
	if strings.Contains(out, "s3cr3t-value") {
		t.Fatalf("token 没被清洗：%s", out)
	}
	if !strings.Contains(out, "token=<redacted>") {
		t.Fatalf("期望 token=<redacted>，实际 %s", out)
	}
	if !strings.Contains(out, "node_id=1") {
		t.Fatalf("不该顺手删掉 node_id：%s", out)
	}
}

func TestScrubRemovesMachineIDAndAPIKey(t *testing.T) {
	out := scrub("machine_id=abc123 api_key=k-999 done")
	if strings.Contains(out, "abc123") || strings.Contains(out, "k-999") {
		t.Fatalf("机器模式凭据泄漏：%s", out)
	}
}

func TestRedactURLKeepsCause(t *testing.T) {
	err := &url.Error{Op: "Get", URL: "https://p/api?token=abc", Err: errors.New("dial tcp: i/o timeout")}
	out := redact(err).Error()
	if strings.Contains(out, "abc") {
		t.Fatalf("token 泄漏：%s", out)
	}
	if !strings.Contains(out, "<redacted-url>") || !strings.Contains(out, "timeout") {
		t.Fatalf("应保留操作与底层原因：%s", out)
	}
}

func TestRedactPlainErrorIsScrubbed(t *testing.T) {
	out := redact(errors.New("panel 401: /api/v2/server/config?token=zzz")).Error()
	if strings.Contains(out, "zzz") {
		t.Fatalf("非 url.Error 也要清洗：%s", out)
	}
}

func TestRedactNil(t *testing.T) {
	if redact(nil) != nil {
		t.Fatal("nil 应原样返回 nil")
	}
}

func TestRedactedRestyLoggerLevels(t *testing.T) {
	var buf syncBuffer
	cli := &Client{token: "tok/with+special=val", machid: "mach-secret-99"}
	rl := &redactedRestyLogger{
		client: cli,
		log:    slog.New(slog.NewTextHandler(&buf, &slog.HandlerOptions{Level: slog.LevelDebug})),
	}

	rl.Warnf(`Get "https://panel.example/api/v2/server/config?machine_id=%s&node_id=7&token=%s": context deadline exceeded, Attempt 1`,
		url.QueryEscape(cli.machid), url.QueryEscape(cli.token))
	rl.Errorf(`panel echoed secret %s and api_key=raw-api-key-77`, cli.token)
	rl.Debugf(`debug request url https://panel.example/?token=dbg-secret-88`)

	out := buf.String()
	for _, secret := range []string{cli.token, url.QueryEscape(cli.token), cli.machid, "raw-api-key-77", "dbg-secret-88"} {
		if strings.Contains(out, secret) {
			t.Fatalf("resty 日志泄露密钥 %q：%s", secret, out)
		}
	}
	for _, want := range []string{"level=WARN", "level=ERROR", "level=DEBUG", "token=<redacted>", "machine_id=<redacted>", "Attempt 1"} {
		if !strings.Contains(out, want) {
			t.Fatalf("期望日志包含 %q，实际：%s", want, out)
		}
	}
}

// 真实触发 go-resty 内部重试：首轮超时触发 resty WARN 日志，次轮 200 成功。
// 验证 New() 默认安装的 logger 拦截了 resty 重试日志，且零明文 token 泄露。
func TestRestyRetryLogsRedactToken(t *testing.T) {
	var buf syncBuffer
	prev := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&buf, &slog.HandlerOptions{Level: slog.LevelDebug})))
	t.Cleanup(func() { slog.SetDefault(prev) })

	const secretToken = "super-secret-panel-token-42"
	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if calls.Add(1) == 1 {
			// 阻塞超过客户端超时，稳定触发 go-resty 的重试与 r.log.Warnf。
			select {
			case <-r.Context().Done():
			case <-time.After(500 * time.Millisecond):
			}
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"protocol":"vless","listen_ip":"0.0.0.0","server_port":443,"network":"tcp","base_config":{"pull_interval":60,"push_interval":60}}`))
	}))
	defer srv.Close()

	c := New(srv.URL, 7, secretToken, 60*time.Millisecond)
	c.http.SetRetryWaitTime(5 * time.Millisecond)

	node, changed, err := c.Config(context.Background())
	if err != nil {
		t.Fatalf("期望重试后成功，实际失败：%v", err)
	}
	if !changed || node == nil || node.Protocol != "vless" {
		t.Fatalf("unexpected node: changed=%v node=%+v", changed, node)
	}
	if calls.Load() < 2 {
		t.Fatalf("期望至少发生 1 次重试，实际请求次数=%d", calls.Load())
	}

	logs := buf.String()
	if !strings.Contains(logs, "Attempt 1") {
		t.Fatalf("期望捕获到 resty 重试日志（Attempt 1），实际：%s", logs)
	}
	if !strings.Contains(logs, "token=<redacted>") {
		t.Fatalf("期望重试日志包含脱敏占位 token=<redacted>，实际：%s", logs)
	}
	if strings.Contains(logs, secretToken) {
		t.Fatalf("重试日志泄露了明文 token：%s", logs)
	}
}

// 重试全部耗尽时，go-resty 会同时输出 WARN 和 ERROR 日志，外层 Config 返回 redact(err)。
// 验证机器模式下 token 与 machine_id 在日志与返回错误中均零明文泄露。
func TestRestyRetryExhaustedRedactsMachineAndToken(t *testing.T) {
	var buf syncBuffer
	prev := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&buf, &slog.HandlerOptions{Level: slog.LevelDebug})))
	t.Cleanup(func() { slog.SetDefault(prev) })

	// 监听一个临时本地端口并立即关闭，确保连接立即被拒绝并走完 resty 全部重试。
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	addr := ln.Addr().String()
	_ = ln.Close()

	const secretToken = "machine-secret-tok-999"
	const secretMachine = "mach-id-xyz-888"

	c := NewMachine("http://"+addr, secretMachine, 9, secretToken, 200*time.Millisecond)
	c.http.SetRetryWaitTime(5 * time.Millisecond)

	_, _, err = c.Config(context.Background())
	if err == nil {
		t.Fatal("期望连接被拒时返回错误")
	}

	logs := buf.String()
	if !strings.Contains(logs, "level=WARN") || !strings.Contains(logs, "level=ERROR") {
		t.Fatalf("期望同时捕获 resty WARN 与 ERROR 重试日志，实际：%s", logs)
	}
	for _, secret := range []string{secretToken, secretMachine} {
		if strings.Contains(logs, secret) {
			t.Fatalf("resty 日志泄露密钥 %q：%s", secret, logs)
		}
		if strings.Contains(err.Error(), secret) {
			t.Fatalf("返回错误泄露密钥 %q：%s", secret, err.Error())
		}
	}
	if !strings.Contains(logs, "token=<redacted>") || !strings.Contains(logs, "machine_id=<redacted>") {
		t.Fatalf("期望日志包含脱敏标记，实际：%s", logs)
	}
}
