# AI 工具层：streamlet MCP Server

让 AI Agent（Claude、Kimi 及任何支持 MCP 的客户端）通过标准 [Model Context Protocol](https://modelcontextprotocol.io) 查询 streamlet 的流状态与指标，并做规则化诊断。核心服务零 LLM 依赖；本工具层为**独立进程、全部只读、默认不接触媒体热路径**。

## 架构与边界

```
AI Agent（MCP client）
        │  stdio（JSON-RPC，无网络端口）
        ▼
streamlet-mcp（cmd/streamlet-mcp）
        │  loopback HTTP（只读）
        ▼
streamlet backend（/healthz、/metrics、/admin/stream/manage）
```

- 独立进程：MCP server 崩溃或误配置不影响流媒体转发。
- 全部只读：不提供启停流、黑白名单等写操作（后续 P2 需人工审批设计）。
- 规则化诊断：`diagnose_stream` 是纯规则实现，不调用任何 LLM，不产生模型调用成本。
- 依赖：官方 `github.com/modelcontextprotocol/go-sdk` v1.9.1。决策见 [ADR-0006](adr/0006-mcp-tool-layer.md)。

## 工具

| Tool | 说明 | 需要凭证 |
|---|---|---|
| `stream_health` | 服务存活（backend `/healthz`） | 否 |
| `stream_metrics` | sources / sinks / dropped_frames / shutdowns | 否 |
| `list_streams` | 当前直播流（流名、播放端数量、推流端 IP） | 是 |
| `diagnose_stream` | 规则化诊断：backend 不可达、无源、无播放端、丢帧、关闭次数，输出问题清单与建议 | 否 |

诊断规则：`no_source`（warning）、`no_player`（info）、`dropped_frames`（warning）、`shutdowns`（info）、`backend_unreachable`（critical）、`metrics_unavailable`（warning）。

## 启动

先启动 streamlet（例如 quickstart）：

```bash
go run ./streamServer examples/quickstart/config.json
```

构建 MCP server：

```bash
go build -o streamlet-mcp ./cmd/streamlet-mcp
```

环境变量：

| 变量 | 默认值 | 说明 |
|---|---|---|
| `STREAMLET_BACKEND_ADDR` | `http://127.0.0.1:8888` | backend 地址 |
| `STREAMLET_ADMIN_TOKEN` | 空 | `list_streams` 所需管理 token；未配置时该工具返回明确错误，其余工具不受影响 |

管理 token 通过 backend `/admin/login` 获取（quickstart 账号 `admin`/`admin`，仅用于本机测试）。stdout 承载 MCP 协议，日志只写 stderr。

## Agent 客户端接入

MCP 客户端以子进程方式 spawn server。Claude Desktop 配置示例：

```json
{
  "mcpServers": {
    "streamlet": {
      "command": "/path/to/streamlet-mcp",
      "env": {
        "STREAMLET_BACKEND_ADDR": "http://127.0.0.1:8888",
        "STREAMLET_ADMIN_TOKEN": "替换为实际 token"
      }
    }
  }
}
```

接入后可直接对 Agent 说：「看看 streamlet 是否健康」「当前有哪些流在播」「诊断一下流媒体服务有没有问题」。Agent 会调用对应工具并基于结构化结果回答。

## 验证

- 单元测试：`mcp/` 覆盖健康/指标/流列表成功与失败路径、鉴权拒绝、全部诊断规则，以及 MCP initialize / tools.list / tools.call 握手（内存传输）。
- 端到端实测（2026-12-25）：真实 quickstart 服务 + 编译二进制 + 子进程 stdio 握手，`stream_health`、`stream_metrics`、`diagnose_stream` 均返回正确结构化结果（`E2E-MCP PASS`）。
- 未验证边界：真实 Claude/Kimi 客户端接入、写操作（P2）、远程 HTTP/SSE 传输。