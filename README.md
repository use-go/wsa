# streamlet

一条小溪：轻量、单进程、零配置就能跑起来的 Go 流媒体服务。把 **RTMP 推流实时分发给 HTML5 浏览器播放**（WebSocket + fMP4 / MSE），并兼容 HLS、DASH、RTSP 服务端，提供管理后台与健康/指标端点。

> 命名：本项目前身为 wsa（websocket-streamserver），2026-12-25 定名 **streamlet**（小溪流），取轻量、开发者友好之意。GitHub 仓库已更名 `use-go/streamlet`，Go module 路径同步为 `github.com/use-go/streamlet`（见 [ADR-0005](docs/adr/0005-module-path.md)）；命名决策见 [ADR-0004](docs/adr/0004-naming-streamlet.md)。

## 定位：RTMP in. Browser out.

```
推流端（OBS / 摄像头 / FFmpeg）              播放端（浏览器）
        RTMP / RTSP  ──→  [ streamlet ]  ──→  WebSocket-fMP4 / DASH / HLS
        生产者协议                                浏览器原生可播，无需插件
```

streamlet 桥接的两端是「生产者协议」与「浏览器原生播放能力」：推流侧沿用成熟的 RTMP/RTSP 生态，播放侧不依赖 Flash 或任何插件。

## 特性

- **主链路**：RTMP 推流 → 进程内流路由 → WebSocket 浏览器播放（fMP4 / MSE）。
- **多协议**：RTMP、WebSocket、HLS、DASH、RTSP 服务端。
- **管理后台**：登录、流列表、黑白名单、按需回源拉流。
- **可观测性**：`/healthz`、`/metrics`（sources / sinks / dropped_frames / shutdowns）。
- **工程化**：Go 1.26+、`log/slog` 结构化日志、有界播放队列背压、并发安全流路由、优雅停止（SIGINT/SIGTERM）。
- **媒体依赖**：DASH、H.264 SPS 解析与 MP4 验证工具使用 mp4ff v0.65.0；H.264/AAC RTSP 客户端使用 gortsplib/v5 v5.8.0。
- **安全默认**：管理接口强制登录、WebSocket Origin 同源校验、WSP/RTSP 客户端代理默认拒绝（防 SSRF）、RTMP 消息长度上限。
- **开发者入口**：零修改 quickstart、Go SDK（RTMP 发布 / WebSocket 播放）、两篇实测入门教程。
- **AI 工具层**：独立进程 MCP Server（`cmd/streamlet-mcp`），AI Agent 经 stdio 查询健康、指标、流列表并做规则化诊断；全部只读，核心零 LLM 依赖。

## 快速开始

### 环境要求

- Go 1.26+（本机验证 1.26.12；CI 使用 1.26.12）

### 零修改配置跑通

启动内置 quickstart 服务：

```bash
go run ./streamServer examples/quickstart/config.json
```

另开终端运行 Go SDK 客户端：

```bash
go run ./examples/quickstart
# 输出：QUICKSTART PASS video_slice=672 bytes (synthetic protocol sample)
```

该样本验证协议链路，不用于展示真实画面。详见[开发者使用指南](docs/developer-guide.md)、[SDK 参考](docs/sdk.md)和[入门教程](docs/tutorials/README.md)。

### 构建

```bash
go build ./...
```

### 启动

```bash
go run ./streamServer streamServer/config.json
# 或
go build -o streamlet ./streamServer && ./streamlet streamServer/config.json
```

入口配置默认为 `config.json`，也可用命令行第一个参数指定路径。各子配置文件位于 `streamServer/`。

### 默认端口

| 服务 | 端口 | 说明 |
|---|---|---|
| RTMP | 2935 | 推流入口（`rtmp://<host>:2935/live/<stream>`） |
| WebSocket | 8080 | 播放（`ws://<host>:8080/ws/live`） |
| Backend | 8888 | 管理后台、`/healthz`、`/metrics` |

## 播放链路（RTMP → WebSocket）

1. 用 OBS / FFmpeg 推流：`rtmp://<host>:2935/live/<stream>`。
2. 浏览器通过 WebSocket + MSE 播放对应流。
3. 也可用本仓库的端到端客户端验证（见下）。

## 健康检查与指标

```bash
curl -s http://127.0.0.1:8888/healthz
curl -s http://127.0.0.1:8888/metrics
```

`/metrics` 返回当前 `sources`、`sinks`、`dropped_frames`、`shutdowns`。

## 测试与验证

```bash
go build ./...
go vet ./...
go test ./...
go test -race ./...
```

端到端验收（Go 客户端，RTMP 推流 + WebSocket 播放 + 指标校验）：

```bash
# 先用测试配置启动服务，然后：
go run ./e2e
# 输出：metrics sources=1 sinks=1 / E2E PASS

# 真实媒体字节验收（MP4 H264 样本 → fMP4 切片）：
go run ./e2e/mp4 /path/to/sample.mp4
# 输出：E2E-MP4 PASS
```

CI 见 `.github/workflows/ci.yml`（gofmt、vet、build、test、race、govulncheck，Linux + macOS）。

## 文档

- [开发者使用指南](docs/developer-guide.md)：零修改配置启动、地址与流名称、错误排查。
- [Go SDK 参考](docs/sdk.md)：RTMP 发布、WebSocket 播放、类型、超时和并发约束。
- [入门教程系列](docs/tutorials/README.md)：quickstart、真实 MP4，以及后续浏览器与部署教程。
- [架构介绍](docs/architecture.md)：总体结构、模块职责、核心链路、并发与背压、安全模型。
- [AI 工具层（MCP）](docs/ai-mcp.md)：Agent 接入、工具清单、诊断规则与安全边界。
- [运维手册](docs/operations.md)：启动/停止、健康/指标、配置参考、故障排查。
- [媒体依赖迁移记录](docs/migrations/2026-12-24-mp4ff-gortsplib.md)：替换范围、数据契约、验证结果、未验证边界与回滚方法。
- [架构研究与重构规划](docs/research/architecture-research.md)：重构前基线、风险清单、阶段规划与历史验收记录。
- [ADR-0001 依赖升级](docs/adr/0001-dependency-upgrade.md)、[ADR-0002 旧依赖决策（历史）](docs/adr/0002-legacy-deps-decision.md)、[ADR-0003 媒体依赖替换](docs/adr/0003-mp4ff-gortsplib-migration.md)、[ADR-0004 定名 streamlet](docs/adr/0004-naming-streamlet.md)、[ADR-0005 module 路径更名](docs/adr/0005-module-path.md)、[ADR-0006 MCP 工具层](docs/adr/0006-mcp-tool-layer.md)。

## 状态与边界

- 主链路（RTMP → WebSocket）为支持重点，fMP4 仍由项目自有 `mediatype/mp4` 生成。
- DASH 使用 mp4ff 生成 H.264/AAC init 与 media segment；按关键帧切片，MPD 使用最近 5 片的音视频时间线。
- RTSP 客户端支持 TCP 上的 H.264/AAC 解码；`WRAP` 原始报文转发不可用。WSP 仍为实验能力，**默认拒绝**，需显式 `websocket.AllowWSPTarget(host)` 放行。
- 旧 joy4、muxer-fmp4 依赖及无调用方的旧 SDP 解析代码已移除；迁移边界见 ADR-0003。

## License

BSD，见 [LICENSE](LICENSE)。
