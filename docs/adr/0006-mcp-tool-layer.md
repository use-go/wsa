# ADR-0006：AI 能力以 MCP 工具层接入（P1 只读）

## 状态

已决策并实施；2026-12-25。方案经用户批准。

## 背景

计划为 streamlet 增加现代 AI Agent 能力。作为垂直领域流媒体服务，正确姿势是让 AI 能理解和操作系统，而非在核心内置通用 Agent 框架或 LLM 依赖。媒体热路径（RTMP 解包、fMP4 切片、WebSocket 分发）必须保持确定性与零 AI 依赖。

## 决策

1. **接入标准 MCP 协议**：新增 `mcp/` 包与 `cmd/streamlet-mcp` 独立进程，Agent 经 stdio 调用工具；不新开网络端口。
2. **使用官方 SDK**：`github.com/modelcontextprotocol/go-sdk` v1.9.1（Go 团队与 MCP 共同维护，稳定 1.x），不采用第三方实现。
3. **P1 全部只读**：`stream_health`、`stream_metrics`、`list_streams`、`diagnose_stream`。数据经 loopback 读 backend 只读端点与管理接口，不修改 streamer 公共 API，不碰媒体热路径。
4. **诊断为纯规则**：`diagnose_stream` 组合健康与指标输出问题清单，不调用 LLM，无模型成本。
5. **凭证显式注入**：`list_streams` 需要 `STREAMLET_ADMIN_TOKEN` 环境变量；未配置返回明确错误，不静默降级、不读取本地凭证文件。

## 影响

- 新增独立进程与依赖，主程序 `streamServer` 不引入 MCP 代码路径；MCP server 故障域与核心隔离。
- 写操作（启停流、黑白名单）留待 P2，需要人工审批设计；进程内 registry 直读、HTTP/SSE 传输、AI 运维 Agent 另行评估。
- v0.1.0 之后的首个能力增量，发版时按 minor 处理。

## 验证

- `mcp/` 单元与握手测试全部通过；既有全量测试与 quickstart 不受影响。
- 真实 quickstart 服务 + 二进制子进程 stdio 端到端 `E2E-MCP PASS`。
- 真实 Claude/Kimi 客户端接入未验证，使用方式见 [docs/ai-mcp.md](../ai-mcp.md)。