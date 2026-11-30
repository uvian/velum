package audit

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestAggregationAndFlushOnClose(t *testing.T) {
	var mu sync.Mutex
	var got []Record

	c := New(Config{
		Enabled:       true,
		ReportToPanel: true,
		FlushInterval: time.Hour, // 测试靠 Close() 立即冲刷
	})
	c.RegisterNode("node-7", 7, func(_ context.Context, recs []Record) error {
		mu.Lock()
		got = append(got, recs...)
		mu.Unlock()
		return nil
	})

	base := time.Date(2026, 11, 28, 12, 0, 0, 0, time.UTC)
	for i := 0; i < 5; i++ {
		c.Record(Event{
			Tag:      "node-7",
			Email:    "42.uuid-abc",
			SrcIP:    "240e:1111:2222:3333::" + string(rune('1'+i)),
			DestHost: "Example.COM",
			DestPort: 443,
			Network:  "tcp",
			Action:   "direct",
			Time:     base.Add(time.Duration(i) * time.Second),
		})
	}
	c.Record(Event{
		Tag:      "node-7",
		Email:    "42.uuid-abc",
		SrcIP:    "::ffff:198.51.100.7",
		DestHost: "blocked.bad.test",
		DestPort: 443,
		Network:  "tcp",
		Action:   "block",
		Time:     base.Add(10 * time.Second),
	})

	c.Close()

	mu.Lock()
	defer mu.Unlock()
	if len(got) != 2 {
		t.Fatalf("want 2 aggregated records, got %d: %+v", len(got), got)
	}
	var exampleRec, blockedRec *Record
	for i := range got {
		switch got[i].TargetHost {
		case "example.com":
			exampleRec = &got[i]
		case "blocked.bad.test":
			blockedRec = &got[i]
		}
	}
	if exampleRec == nil || exampleRec.HitCount != 5 || exampleRec.UserID != 42 || exampleRec.NodeID != 7 {
		t.Fatalf("unexpected exampleRec: %+v", exampleRec)
	}
	if exampleRec.SrcIP != "240e:1111:2222:3333::/64" {
		t.Fatalf("expected /64 normalized IPv6, got %q", exampleRec.SrcIP)
	}
	if blockedRec == nil || blockedRec.Action != "block" || blockedRec.SrcIP != "198.51.100.7" {
		t.Fatalf("unexpected blockedRec: %+v", blockedRec)
	}
	if c.Sent() != 2 {
		t.Fatalf("want Sent=2, got %d", c.Sent())
	}
}

func TestLocalRotationAndRecentHTTP(t *testing.T) {
	dir := t.TempDir()
	logPath := filepath.Join(dir, "audit.jsonl")

	c := New(Config{
		Enabled:       true,
		ReportToPanel: false,
		FlushInterval: time.Hour,
		LocalFile:     logPath,
		LocalMaxBytes: 128, // 小阈值触发轮转
	})
	c.RegisterNode("node-1", 1, nil)
	c.Record(Event{Tag: "node-1", Email: "10.u1", SrcIP: "1.1.1.1", DestHost: "alpha.example", DestPort: 443, Network: "tcp", Action: "direct"})
	c.Record(Event{Tag: "node-1", Email: "11.u2", SrcIP: "2.2.2.2", DestHost: "beta.example", DestPort: 80, Network: "tcp", Action: "block"})
	c.Close()

	data, err := os.ReadFile(logPath)
	if err != nil {
		t.Fatalf("read local log: %v", err)
	}
	if !strings.Contains(string(data), "alpha.example") || !strings.Contains(string(data), "beta.example") {
		t.Fatalf("local jsonl missing records: %s", string(data))
	}

	req := httptest.NewRequest(http.MethodGet, "/audit/recent?uid=11&host=beta", nil)
	rec := httptest.NewRecorder()
	c.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("status=%d", rec.Code)
	}
	var resp struct {
		Records []Record `json:"records"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if len(resp.Records) != 1 || resp.Records[0].UserID != 11 || resp.Records[0].TargetHost != "beta.example" {
		t.Fatalf("unexpected HTTP records: %+v", resp.Records)
	}
}

func TestBackoffOnNotFound(t *testing.T) {
	calls := 0
	c := New(Config{
		Enabled:       true,
		ReportToPanel: true,
		FlushInterval: 100 * time.Millisecond,
	})
	// 强行允许测试里的短周期（绕过 normalizeConfig 的 5s 下限只靠直接 flush）
	c.RegisterNode("node-1", 1, func(_ context.Context, _ []Record) error {
		calls++
		return ErrEndpointNotFound
	})
	pending := map[aggKey]*Record{
		{nodeID: 1, uid: 1, host: "a.com"}: {NodeID: 1, UserID: 1, TargetHost: "a.com", HitCount: 1},
	}
	c.flush(pending)
	pending[aggKey{nodeID: 1, uid: 1, host: "b.com"}] = &Record{NodeID: 1, UserID: 1, TargetHost: "b.com", HitCount: 1}
	c.flush(pending)
	c.Close()

	if calls != 1 {
		t.Fatalf("expected 404 backoff to skip second call, calls=%d", calls)
	}
}

func TestSlowPanelDoesNotBlockIngestionOrHangClose(t *testing.T) {
	started := make(chan struct{}, 1)
	c := New(Config{
		Enabled:       true,
		ReportToPanel: true,
		FlushInterval: time.Hour,
	})
	c.RegisterNode("node-slow", 9, func(ctx context.Context, _ []Record) error {
		select {
		case started <- struct{}{}:
		default:
		}
		<-ctx.Done()
		return ctx.Err()
	})
	pending := map[aggKey]*Record{
		{nodeID: 9, uid: 1, host: "slow.example"}: {NodeID: 9, UserID: 1, TargetHost: "slow.example", HitCount: 1},
	}
	t0 := time.Now()
	c.flush(pending)
	if time.Since(t0) > 200*time.Millisecond {
		t.Fatalf("flush blocked on slow HTTP reporter: %v", time.Since(t0))
	}
	select {
	case <-started:
	case <-time.After(time.Second):
		t.Fatal("async sender did not start")
	}
	// 慢面板阻塞上报期间，Record 仍必须零阻塞入队。
	for i := 0; i < 100; i++ {
		c.Record(Event{Tag: "node-slow", Email: "1.u", SrcIP: "1.1.1.1", DestHost: "ok.example", DestPort: 443})
	}
	closeStart := time.Now()
	c.Close()
	if dt := time.Since(closeStart); dt > closeDrainTimeout+time.Second {
		t.Fatalf("Close() exceeded bounded drain timeout: %v", dt)
	}
}
