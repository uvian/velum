package xray

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/xboard-ng/xboard-core/internal/gate"
	"github.com/xtls/xray-core/app/usergate"
	"github.com/xtls/xray-core/common/buf"
	xnet "github.com/xtls/xray-core/common/net"
	"github.com/xtls/xray-core/common/protocol"
	"github.com/xtls/xray-core/common/session"
	"github.com/xtls/xray-core/transport"
)

type discardWriter struct {
	bytes atomic.Int64
}

func (w *discardWriter) WriteMultiBuffer(mb buf.MultiBuffer) error {
	w.bytes.Add(int64(mb.Len()))
	buf.ReleaseMulti(mb)
	return nil
}

func (w *discardWriter) Close() error { return nil }
func (w *discardWriter) Interrupt()   {}

// 验证高并发多路流共享同一用户的令牌桶限速精度（无饥饿）与单用户并发连接上限（MaxConnsPerUser）联动，
// 以及全部连接关闭后 usergate.ActiveConns 严格归零。
func TestMultiStreamRateLimitAccuracyAndConnLimit(t *testing.T) {
	const (
		tag         = "node-stress-rl"
		email       = "1.user-rl"
		speedMbps   = 4 // 4 Mbps = 500,000 B/s
		maxConns    = 8
		streamChunk = 4 * 1024 // <= buf.Size (8 KiB)
	)
	g := gate.NewWithOptions(gate.Options{MaxConnsPerUser: maxConns})
	defer g.Close()
	g.LoadUsers(tag, []gate.User{{UID: 1, Email: email, SpeedLimit: speedMbps, DeviceLimit: 4}})

	usergate.Install(g)
	defer usergate.Install(nil)
	defer usergate.Forget(tag, email)

	makeCtx := func(ip string) context.Context {
		return session.ContextWithInbound(context.Background(), &session.Inbound{
			Tag:    tag,
			Source: xnet.Destination{Address: xnet.ParseAddress(ip), Port: 40000, Network: xnet.Network_TCP},
			User:   &protocol.MemoryUser{Email: email},
		})
	}

	// 建立 maxConns 条并发流，第 maxConns+1 条必须被 ErrConnLimit 拒绝
	type stream struct {
		ctx  context.Context
		link *transport.Link
		done func()
		w    *discardWriter
	}
	streams := make([]stream, 0, maxConns)
	for i := 0; i < maxConns; i++ {
		sctx := makeCtx(fmt.Sprintf("198.51.100.%d", (i%2)+1))
		if err := usergate.Admit(sctx); err != nil {
			t.Fatalf("stream %d admit failed: %v", i, err)
		}
		dw := &discardWriter{}
		link := &transport.Link{Writer: dw}
		done := usergate.Limit(sctx, link)
		streams = append(streams, stream{ctx: sctx, link: link, done: done, w: dw})
	}

	if err := usergate.Admit(makeCtx("198.51.100.1")); !errors.Is(err, gate.ErrConnLimit) {
		for _, s := range streams {
			s.done()
		}
		t.Fatalf("expected ErrConnLimit on stream %d, got %v", maxConns+1, err)
	}

	// 先完全消费掉初始 1s burst（500 KB），进入稳态区间后再测量多路并发限速精度
	warmupPayload := make([]byte, streamChunk)
	for streams[0].w.bytes.Load() < 520*1024 {
		b := buf.New()
		_, _ = b.Write(warmupPayload)
		if err := streams[0].link.Writer.WriteMultiBuffer(buf.MultiBuffer{b}); err != nil {
			break
		}
	}
	for _, s := range streams {
		s.w.bytes.Store(0)
	}

	// 8 路并发持续写入 800ms：验证稳态汇总吞吐精准受限于 speedMbps 且所有流均无饥饿
	runCtx, cancel := context.WithTimeout(context.Background(), 800*time.Millisecond)
	defer cancel()

	start := time.Now()
	var wg sync.WaitGroup
	for i := range streams {
		wg.Add(1)
		go func(s stream) {
			defer wg.Done()
			payload := make([]byte, streamChunk)
			for runCtx.Err() == nil {
				b := buf.New()
				_, _ = b.Write(payload)
				if err := s.link.Writer.WriteMultiBuffer(buf.MultiBuffer{b}); err != nil {
					break
				}
			}
		}(streams[i])
	}
	wg.Wait()
	elapsed := time.Since(start)

	var totalBytes int64
	activeStreams := 0
	for _, s := range streams {
		n := s.w.bytes.Load()
		totalBytes += n
		if n > 0 {
			activeStreams++
		}
		s.done()
	}

	if got := usergate.ActiveConns(); got != 0 {
		t.Fatalf("expected usergate.ActiveConns()=0 after cleanup, got %d", got)
	}
	if activeStreams < maxConns {
		t.Fatalf("rate limiter starvation detected: only %d/%d streams made progress", activeStreams, maxConns)
	}
	// 目标稳态速率 500 KB/s，允许合理调度误差（0.80x ~ 1.25x）
	actualBps := float64(totalBytes) / elapsed.Seconds()
	targetBps := float64(speedMbps) * 1000 * 1000 / 8
	t.Logf("8-stream rate accuracy: actual=%.0f B/s target=%.0f B/s ratio=%.2f active_streams=%d/%d elapsed=%v",
		actualBps, targetBps, actualBps/targetBps, activeStreams, maxConns, elapsed)
	if actualBps < targetBps*0.80 || actualBps > targetBps*1.25 {
		t.Fatalf("aggregate rate out of bounds: got %.0f B/s (target %.0f B/s, bytes=%d, elapsed=%v)",
			actualBps, targetBps, totalBytes, elapsed)
	}
}
