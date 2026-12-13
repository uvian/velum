package singbox

import (
	"context"
	"fmt"
	"net"
	"os/exec"
	"strconv"
	"strings"
	"time"

	"github.com/xtls/xray-core/app/stats/command"
	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"
)

// singBoxQueryStatsMethod 是 sing-box experimental.v2ray_api 暴露的标准 V2Ray StatsService RPC 路径。
// 请求/响应 protobuf 线格式与 xray-core/app/stats/command.QueryStatsRequest/Response 完全一致（零新增依赖）。
const singBoxQueryStatsMethod = "/v2ray.core.app.stats.command.StatsService/QueryStats"

// probeV2RayAPI 检测本机 sing-box 二进制是否编译了 with_v2ray_api tag（测试可替换）。
var probeV2RayAPI = detectV2RayAPI

func detectV2RayAPI(binary string) bool {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, binary, "version").CombinedOutput()
	if err != nil {
		return false
	}
	return strings.Contains(string(out), "with_v2ray_api")
}

// allocLoopbackAddr 为当前 sing-box 节点分配一个临时空闲回环 TCP 地址供 experimental.v2ray_api 使用。
var allocLoopbackAddr = func() (string, error) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return "", err
	}
	addr := ln.Addr().String()
	_ = ln.Close()
	return addr, nil
}

// queryV2RayStats 通过 loopback gRPC 调用 sing-box 的 QueryStats(pattern="user>>>", reset=true)
// 拉取并重置自上次采样以来的每用户增量流量。
var queryV2RayStats = fetchV2RayStats

func fetchV2RayStats(ctx context.Context, addr string) (map[int][2]int64, error) {
	if strings.TrimSpace(addr) == "" {
		return nil, nil
	}
	qctx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()

	conn, err := grpc.NewClient(addr, grpc.WithTransportCredentials(insecure.NewCredentials()))
	if err != nil {
		return nil, fmt.Errorf("singbox stats dial %s: %w", addr, err)
	}
	defer conn.Close()

	var resp command.QueryStatsResponse
	err = conn.Invoke(qctx, singBoxQueryStatsMethod, &command.QueryStatsRequest{
		Pattern: "user>>>",
		Reset_:  true,
	}, &resp)
	if err != nil {
		return nil, fmt.Errorf("singbox QueryStats: %w", err)
	}
	if len(resp.Stat) == 0 {
		return nil, nil
	}
	out := make(map[int][2]int64)
	for _, s := range resp.Stat {
		if s == nil || s.Value <= 0 {
			continue
		}
		uid, isUp, ok := parseUserStatName(s.Name)
		if !ok {
			continue
		}
		cur := out[uid]
		if isUp {
			cur[0] += s.Value
		} else {
			cur[1] += s.Value
		}
		out[uid] = cur
	}
	if len(out) == 0 {
		return nil, nil
	}
	return out, nil
}

// parseUserStatName 解析 "user>>><uid>.<uuid>>>>traffic>>>(uplink|downlink)"。
func parseUserStatName(name string) (uid int, isUp bool, ok bool) {
	const prefix = "user>>>"
	if !strings.HasPrefix(name, prefix) {
		return 0, false, false
	}
	rest := name[len(prefix):]
	idx := strings.Index(rest, ">>>traffic>>>")
	if idx <= 0 {
		return 0, false, false
	}
	userKey := rest[:idx]
	dir := rest[idx+len(">>>traffic>>>"):]
	switch dir {
	case "uplink":
		isUp = true
	case "downlink":
		isUp = false
	default:
		return 0, false, false
	}
	dot := strings.IndexByte(userKey, '.')
	if dot <= 0 {
		return 0, false, false
	}
	id, err := strconv.Atoi(userKey[:dot])
	if err != nil || id <= 0 {
		return 0, false, false
	}
	return id, isUp, true
}
