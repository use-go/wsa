# websocket-streamserver (wsa)

用 Go 编写的进程内模块化流媒体服务单体：把 **RTMP 推流实时分发给 HTML5 浏览器播放**（WebSocket + fMP4 / MSE），并兼容 HLS、DASH、RTSP 服务端，提供管理后台与健康/指标端点。

## 特性

- **主链路**：RTMP 推流 → 进程内流路由 → WebSocket 浏览器播放（fMP4 / MSE）。
- **多协议**：RTMP、WebSocket、HLS、DASH、RTSP 服务端。
- **管理后台**：登录、流列表、黑白名单、按需回源拉流。
- **可观测性**：`/healthz`、`/metrics`（sources / sinks / dropped_frames / shutdowns）。
- **工程化**：`log/slog` 结构化日志、有界播放队列背压、并发安全流路由、优雅停止（SIGINT/SIGTERM）。
- **安全默认**：管理接口强制登录、WebSocket Origin 同源校验、WSP/RTSP 客户端代理默认拒绝（防 SSRF）、RTMP 消息长度上限。

## 快速开始

### 环境要求

- Go 1.21+（本机验证 1.27.x；CI 使用 1.27.5）

### 构建

```bash
go build ./...
```

### 启动

```bash
go run ./streamServer streamServer/config.json
# 或
go build -o wsa ./streamServer && ./wsa streamServer/config.json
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

- [架构介绍](docs/architecture.md)：总体结构、模块职责、核心链路、并发与背压、安全模型。
- [运维手册](docs/operations.md)：启动/停止、健康/指标、配置参考、故障排查。
- [架构研究与重构规划](docs/research/architecture-research.md)：重构前基线、风险清单、阶段规划与验收记录。
- [ADR-0001 依赖升级](docs/adr/0001-dependency-upgrade.md)、[ADR-0002 旧依赖与实验能力决策](docs/adr/0002-legacy-deps-decision.md)。

## 状态与边界

- 主链路（RTMP → WebSocket）为支持重点。
- RTSP 客户端代理 / WSP 为实验能力，**默认拒绝**，需显式 `websocket.AllowWSPTarget(host)` 放行。
- 旧媒体依赖（joy4、muxer-fmp4）按 ADR 保留，升级路径见 ADR-0002。

## License

BSD，见 [LICENSE](LICENSE)。
