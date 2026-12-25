package mcp

import (
	"context"
	"fmt"

	sdkmcp "github.com/modelcontextprotocol/go-sdk/mcp"
)

type HealthResult struct {
	Status string `json:"status"`
}

type MetricsResult struct {
	Sources       int64 `json:"sources"`
	Sinks         int64 `json:"sinks"`
	DroppedFrames int64 `json:"dropped_frames"`
	Shutdowns     int64 `json:"shutdowns"`
}

type StreamInfo struct {
	StreamName  string
	PlayerCount int
	IP          string
}

type StreamsResult struct {
	Streams []StreamInfo `json:"streams"`
}

type Issue struct {
	Code       string `json:"code"`
	Severity   string `json:"severity"`
	Detail     string `json:"detail"`
	Suggestion string `json:"suggestion"`
}

type DiagnoseResult struct {
	Healthy bool    `json:"healthy"`
	Issues  []Issue `json:"issues"`
}

type emptyInput struct{}

// NewServer 创建只读 MCP 服务：健康、指标、流列表与规则化诊断，不依赖任何 LLM。
func NewServer(client *BackendClient) *sdkmcp.Server {
	server := sdkmcp.NewServer(&sdkmcp.Implementation{Name: "streamlet", Version: "0.1.0"}, nil)

	sdkmcp.AddTool(server, &sdkmcp.Tool{
		Name:        "stream_health",
		Description: "查询 streamlet 流媒体服务存活状态（backend /healthz）。",
	}, func(ctx context.Context, _ *sdkmcp.CallToolRequest, _ emptyInput) (*sdkmcp.CallToolResult, HealthResult, error) {
		out, err := client.Health(ctx)
		return nil, out, err
	})

	sdkmcp.AddTool(server, &sdkmcp.Tool{
		Name:        "stream_metrics",
		Description: "查询 streamlet 指标：sources（推流源）、sinks（播放端）、dropped_frames（累计丢帧）、shutdowns（累计关闭）。",
	}, func(ctx context.Context, _ *sdkmcp.CallToolRequest, _ emptyInput) (*sdkmcp.CallToolResult, MetricsResult, error) {
		out, err := client.Metrics(ctx)
		return nil, out, err
	})

	sdkmcp.AddTool(server, &sdkmcp.Tool{
		Name:        "list_streams",
		Description: "列出 streamlet 当前直播流（流名、播放端数量、推流端 IP）。需要 STREAMLET_ADMIN_TOKEN 管理凭证。",
	}, func(ctx context.Context, _ *sdkmcp.CallToolRequest, _ emptyInput) (*sdkmcp.CallToolResult, StreamsResult, error) {
		streams, err := client.ListStreams(ctx)
		if err != nil {
			return nil, StreamsResult{}, err
		}
		if streams == nil {
			streams = []StreamInfo{}
		}
		return nil, StreamsResult{Streams: streams}, nil
	})

	sdkmcp.AddTool(server, &sdkmcp.Tool{
		Name:        "diagnose_stream",
		Description: "对 streamlet 做规则化诊断：组合健康与指标，输出问题清单与处理建议（纯规则，不调用 LLM）。",
	}, func(ctx context.Context, _ *sdkmcp.CallToolRequest, _ emptyInput) (*sdkmcp.CallToolResult, DiagnoseResult, error) {
		return nil, diagnose(ctx, client), nil
	})

	return server
}

func diagnose(ctx context.Context, client *BackendClient) DiagnoseResult {
	issues := []Issue{}
	if _, err := client.Health(ctx); err != nil {
		issues = append(issues, Issue{
			Code:       "backend_unreachable",
			Severity:   "critical",
			Detail:     fmt.Sprintf("backend 健康检查失败: %v", err),
			Suggestion: "确认 streamlet 进程已启动，检查 STREAMLET_BACKEND_ADDR 与端口配置。",
		})
		return DiagnoseResult{Healthy: false, Issues: issues}
	}

	metrics, err := client.Metrics(ctx)
	if err != nil {
		issues = append(issues, Issue{
			Code:       "metrics_unavailable",
			Severity:   "warning",
			Detail:     fmt.Sprintf("指标读取失败: %v", err),
			Suggestion: "健康检查通过但指标不可用，检查 backend 版本是否提供 /metrics。",
		})
		return DiagnoseResult{Healthy: false, Issues: issues}
	}

	if metrics.Sources == 0 {
		issues = append(issues, Issue{
			Code:       "no_source",
			Severity:   "warning",
			Detail:     "当前没有推流源（sources=0）。",
			Suggestion: "确认 OBS/FFmpeg 推流地址 rtmp://<host>:2935/live/<stream>，或检查按需回源配置。",
		})
	}
	if metrics.Sources > 0 && metrics.Sinks == 0 {
		issues = append(issues, Issue{
			Code:       "no_player",
			Severity:   "info",
			Detail:     fmt.Sprintf("有 %d 个推流源但没有播放端（sinks=0）。", metrics.Sources),
			Suggestion: "属正常状态；若预期有观众，检查 WebSocket 播放地址与流名是否匹配。",
		})
	}
	if metrics.DroppedFrames > 0 {
		issues = append(issues, Issue{
			Code:       "dropped_frames",
			Severity:   "warning",
			Detail:     fmt.Sprintf("累计丢帧 %d 帧（dropped_frames=%d）。", metrics.DroppedFrames, metrics.DroppedFrames),
			Suggestion: "播放端消费慢于生产触发背压丢帧，检查播放端网络与解码性能；必要时降低码率。",
		})
	}
	if metrics.Shutdowns > 0 {
		issues = append(issues, Issue{
			Code:       "shutdowns",
			Severity:   "info",
			Detail:     fmt.Sprintf("累计发生 %d 次流关闭（shutdowns=%d）。", metrics.Shutdowns, metrics.Shutdowns),
			Suggestion: "结合服务日志确认关闭原因（推流端断开、主动停流或异常）。",
		})
	}
	return DiagnoseResult{Healthy: len(issues) == 0, Issues: issues}
}
