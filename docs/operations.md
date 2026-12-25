# 运维手册

本文面向部署与运维，说明启动、停止、健康检查、指标、配置参考与故障排查。架构说明见 [architecture.md](./architecture.md)。

## 1. 启动与停止

### 构建

```bash
go build ./...
```

### 启动

```bash
go run ./streamServer streamServer/config.json
# 或先构建再运行二进制，参数为入口配置文件路径

# 面向开发者的内置 quickstart（RTMP + WebSocket + Backend）
go run ./streamServer examples/quickstart/config.json
```

quickstart 使用 RTMP 2935、WebSocket 18080、Backend 8888；`streamServer/config.json` 中的 WebSocket 默认端口是 8080。两套配置的启用服务和端口应分别核对。

入口配置默认为 `config.json`，也可用命令行第一个参数指定路径（`process/process.go:loadConfig`）。

### 停止

进程监听 `SIGINT`（Ctrl+C）与 `SIGTERM`，收到后执行 `process.Shutdown`：

- HTTP 服务（WebSocket、Backend）：`http.Server.Shutdown` 优雅排空。
- RTMP / RTSP：关闭 `net.TCPListener`，accept 循环退出。

## 2. 健康检查与指标

Backend 服务（默认 `:8888`）暴露：

| 端点 | 说明 |
|---|---|
| `GET /healthz` | 存活检查，返回 `{"status":"ok"}` |
| `GET /metrics` | 进程指标（JSON） |

`/metrics` 字段：

| 字段 | 含义 |
|---|---|
| `sources` | 当前活动 Source 数 |
| `sinks` | 当前活动 Sink 数 |
| `dropped_frames` | 播放缓存溢出丢弃的帧数（背压计数） |
| `shutdowns` | 已执行的优雅停止次数 |

示例：

```bash
curl -s http://127.0.0.1:8888/healthz
curl -s http://127.0.0.1:8888/metrics
```

## 3. 配置参考

入口 `streamServer/config.json` 指向各子配置（均位于 `streamServer/`）：

```json
{
  "WebSocket": "WebSocketConfig.json",
  "Backend": "BackendConfig.json",
  "Streamer": "Streamer.json",
  "RTSP": "RTSPConfig.json",
  "LogPath": "Log"
}
```

| 文件 | 字段 | 说明 |
|---|---|---|
| `RTMPConfig.json` | `Port` / `TimeoutSec` / `LivePath` / `CacheCount` | RTMP 监听、超时、应用名、缓存 |
| `WebSocketConfig.json` | `Port` / `Route` | WebSocket 端口与路由前缀 |
| `BackendConfig.json` | `Port` / `Usr` / `Pwd` | 管理后台端口与登录凭据 |
| `Streamer.json` | `upstreams` 等 | 回源上游配置 |
| `RTSPConfig.json` | `port` / `timeoutSec` | RTSP 监听与超时 |
| `HLSConfig.json` | `Port` / `Route` / `ICO` | HLS 端口、路由、图标 |
| `DASHConfig.json` | `Port` / `Route` | DASH 端口与路由 |

## 4. 安全默认

- 管理接口 `/admin/stream/manage` 必须登录并携带匹配的 `action_token`。
- WebSocket 仅允许同源 Origin；原生无 Origin 客户端放行。
- WSP/RTSP 客户端代理默认拒绝连接；如需启用，启动时调用 `websocket.AllowWSPTarget(host)` 显式放行。
- RTSP 客户端固定 TCP，支持 H.264/AAC；`WRAP` 原始报文转发不可用，不能把 WSP INIT 成功视为已协商媒体播放。
- RTMP 单条消息 ≤ 8 MiB、单块读取 ≤ 1 MiB。

## 5. 支持矩阵

| 能力 | 状态 |
|---|---|
| RTMP 推流 → WebSocket（fMP4/MSE） | 支持（主链路） |
| HLS / DASH 服务端 | 支持 |
| RTSP 服务端 | 支持 |
| RTSP 客户端代理 / WSP | 实验性，默认拒绝 |
| Go 1.26+、Gorilla WebSocket v1.5.3、mp4ff v0.65.0、gortsplib/v5 v5.8.0 | 见 `go.mod`、`docs/adr/0003`、媒体依赖迁移记录 |

## 6. 故障排查

| 现象 | 排查 |
|---|---|
| 启动失败 / 端口占用 | 检查各服务端口是否冲突；查看启动日志 |
| 浏览器无法播放 | 确认 Origin 同源、推流已建立、`/metrics` 的 `sources` > 0 |
| DASH 返回 404 | 确认已收到有效 AVC sequence header；音频分片还需 AAC sequence header；过期分片只保留最近 5 片 |
| RTSP 无媒体包 | 确认上游提供 H.264/AAC、TCP 可连通；客户端等待可用于时间戳同步的随机访问单元 |
| 内存持续上涨 | 观察 `dropped_frames` 是否增长（背压生效）；检查慢客户端 |
| 进程无法停止 | 确认发送 SIGINT/SIGTERM；HTTP 服务有 5 秒优雅排空 |
| 管理接口 401/403 | 先登录 `/admin/login` 获取 token，再携带 `action_token` |

## 7. 验证

```bash
go build ./...
go vet ./...
go test ./...
go test -race ./...
```

CI 工作流见 `.github/workflows/ci.yml`（本地已创建；远端启用需所有者批准并推送）。
