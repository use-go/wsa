# 架构介绍

本项目（**streamlet**，前身 wsa / `websocket-streamserver`）是一个用 Go 编写的**进程内模块化流媒体服务单体**。核心目标是把 RTMP 推流实时分发给 HTML5 浏览器播放，同时兼容 HLS、DASH、RTSP 服务端，以及一个实验性的 WSP/RTSP 客户端代理。命名决策见 [ADR-0004](./adr/0004-naming-streamlet.md)。

> 本文描述**当前代码**的架构（含已落地的重构），用于帮助新读者快速建立整体认知。历史背景与阶段性风险评估见 [docs/research/architecture-research.md](./research/architecture-research.md)。

---

## 1. 一句话定位

**主链路：RTMP 推流 → 进程内流路由 → WebSocket 浏览器播放。**

从协议视角看，streamlet 是一座桥：一端是生产者协议（RTMP / RTSP，OBS、摄像头、FFmpeg 生态），另一端是浏览器原生播放能力（WebSocket-fMP4 / MSE、DASH、HLS），无需 Flash 或插件。

```
推流端（OBS / 摄像头 / FFmpeg）              播放端（浏览器）
        RTMP / RTSP  ──→  [ streamlet ]  ──→  WebSocket-fMP4 / DASH / HLS
        生产者协议                                浏览器原生可播，无需插件
```

「小溪」的定位是刻意的：单进程、零配置起步、模块边界清晰，不追求转码、录制、集群等完整媒体服务器能力；扩展以旁路模块（如未来的 AI 运维工具层）方式进行，媒体热路径保持确定性与零外部依赖。

围绕这条主链路，系统还提供 HLS / DASH / RTSP 服务端播放、Web 管理后台（登录、黑白名单、拉流），以及一个默认拒绝的实验性 RTSP-over-WSP 代理。

---

## 2. 总体结构

系统以「服务总线 + 各协议服务 + 流路由（streamer）」组织，所有组件运行在同一进程内：

```
                     OBS / FFmpeg（RTMP 推流）
                                │
                       ┌────────▼────────┐
                       │   RTMPService   │  rtmp/RTMPService.go
                       └────────┬────────┘
                                │  FLV tag（wssapi.Msg）
                                ▼
                  ┌──────────────────────────────┐
                  │     streamer（流路由）        │
                  │  sourceRegistry → streamSource│
                  │     → streamSink             │  streamer/
                  └───┬─────────┬─────────┬──────┘
              FLV tag │         │         │
        ┌─────────────┼─────────┼─────────┼──────────────┐
        ▼             ▼         ▼         ▼              ▼
  WebSocket        HLS        DASH      RTSP        （RTMP 播放）
  websocket/       hls/       dash/     rtspsrv/      rtmp/RTMPPlayer
        │
        ▼
   浏览器（fMP4 / MSE）
```

「全局消息总线」由 `wssapi` 提供，进程编排由 `process` 完成，HTTP 路由复用由 `httpmux` 完成。

---

## 3. 模块职责

| 包 / 目录 | 职责 |
|---|---|
| `streamServer/main.go` | 进程入口：初始化日志、启动服务、监听退出信号 |
| `process/process.go` | 编排：读取总配置、创建并启动各服务、统一 Stop |
| `wssapi/` | 消息定义（`Msg`）、`MsgHandler`/`Task` 接口、全局任务路由 `HandleTask` |
| `streamer/` | 流路由核心：`StreamerService`、`sourceRegistry`、`streamSource`、`streamSink` |
| `rtmp/` | RTMP 服务端：`RTMPService`、chunk 读写、publish/play 处理、AMF0 编解码 |
| `websocket/` | WebSocket 服务端：`WebSocketService`、连接处理、播放状态机、fMP4 切片 |
| `backend/` | 管理后台 HTTP 服务：登录、流管理、黑白名单 |
| `hls/` | HLS 服务端：`HLSService`、`HLSSource`、音频缓存 |
| `dash/` | DASH 服务端：`DASHService`、`DASHSource`，使用 mp4ff 生成 fMP4，生成对应 MPD |
| `rtspsrv/` | 项目自有 RTSP 服务端：监听、RTP/RTCP 与协议响应 |
| `rtspcli/` | 基于 gortsplib 的 H.264/AAC 客户端（实验性）；WSP 原始转发禁用 |
| `sdk/` | 面向开发者的最小 Go SDK：RTMP AVC 发布、WebSocket fMP4 播放 |
| `examples/quickstart/` | 零修改服务配置与发布/播放 Demo；教程位于 `docs/tutorials/` |
| `httpmux/` | 端口 → `http.ServeMux` 的路由复用表 |
| `mediatype/` | 媒体封装：flv、ts、mp4、fmp4、h264、aac、mp3、amf |
| `events/` | 任务类型：直播列表、RTMP 拉流、Source/Sink 事件 |
| `logger/`、`utils/`、`auth/` | 日志、通用工具、RTSP 鉴权辅助 |

---

## 4. 核心数据链路（RTMP → WebSocket）

### 4.1 推流

1. `RTMPService` 监听端口（默认配置 `2935`），`rtmpLoop` 接受连接并进入 `handleConnect`。
2. 握手后创建 `RTMPHandler`，发布端通过 `EveAddSource` 任务经总线到 `streamer.registry.addSource`，创建并激活一个 `streamSource`。
3. 每个收到的媒体包经 `sendFlvToSrc` 转成 `wssapi.Msg{Type: MsgFlvTag}`，送入 `streamSource.ProcessMessage`。

### 4.2 流路由

`streamSource` 持有元数据/音视频头/最近关键帧缓存，并在写锁保护下把 tag 转发给所有注册的 `streamSink`；转发失败会删除对应 sink。

### 4.3 浏览器播放

1. 浏览器连接 `ws://<host>:8080/ws/...`，`WebSocketService.ServeHTTP` 完成 Origin 校验与 Upgrade。
2. 播放命令 → `ctrlPlay` → `doPlay` → `registry.addSink`（源不存在时走 `pullStream` 异步拉流）。
3. 注册成功后，`streamSource` 通过 `MsgGetSourceNotify` 通知 `websocketHandler` 开始播放。
4. `websocketHandler.threadPlay` 从**有界缓存**取 tag，经 `FMP4Creater` 切成 fMP4 片，写回 WebSocket 供 MSE 播放。

### 4.4 DASH 封装

`DASHSource` 接收同一流路由分发的 FLV tag。`mp4Slicer` 校验 AVC/AAC sequence header 后，使用 mp4ff 创建独立 init segment；视频从关键帧开始，在关键帧且达到 1 秒目标时长时关闭当前 media segment。

视频使用 1000 timescale，AAC 使用实际采样率，二者分别维护 segment 序号。`FMP4Cache` 和 MPD `SegmentTimeline` 均保留最近 5 个完整视频分片；音频按视频边界分组。AVC composition offset 保留符号，不使用无符号转换破坏 B 帧时间戳。MPD 中的 `$Number$` 和 init 文件名与 HTTP 实际读取路径一致。

`mediatype/h264.ParseSPS` 使用 mp4ff/avc 解析 SPS，保持 `(width, height, fps int)` 返回签名；裁剪方向遵循宽高语义，VUI 时间分母为零或输入非法时返回零值，不修改输入切片。

### 4.5 RTSP 客户端与 WSP 边界

`rtspcli.Open` 通过 gortsplib 完成 DESCRIBE、受支持媒体的 SETUP 和 PLAY，固定 TCP interleaved transport。RTP 回调重组 H.264 FU-A 和 AAC AU，输出项目自定义 `Packet{Stream, Type, Data, PTS, KeyFrame}`；H.264 为 AVCC，AAC 为裸 AU。

每个 RTP 包先刷新时间戳基准再进入解码器，以便完整 AU 在 FU-A 结束包到达时仍能取得起始包的 PTS。整数时钟刻度按媒体采样率转成 `time.Duration`，而不是统一按毫秒解释。

WSP `INIT` 只建立受白名单约束的客户端映射；重复初始化会删除并关闭旧客户端，`doClose` 删除会话映射并关闭当前客户端。原始 RTSP `WRAP` 转发由 `Forward` 明确拒绝，避免与 gortsplib 托管连接争用。

### 4.6 开发者 SDK 与 quickstart

`sdk.RTMPPublisher` 复用项目 RTMP 实现，完成握手、connect、createStream、publish 和 `NetStream.Publish.Start` 等待，再发送 AVC 配置与采样。`sdk.WebSocketPlayer` 发送播放命令并等待 `NetStream.Play.Start`，把 WebSocket 数据解为 `MediaSlice`。默认地址与 `examples/quickstart/config.json` 一致，调用方只需指定流名称即可跑通。

quickstart 先建立 Source 和 Sink 再发布合成协议样本，避免订阅竞速；测试使用真实回环 RTMP 服务和 WebSocket 握手。`wssapi.SetHandler` 与 `HandleTask` 通过读写锁获取 handler 快照，避免客户端启动/关闭与全局任务路由之间的数据竞争；长期方向仍是实例化路由，减少全局状态。

---

## 5. 生命周期与优雅停止

- 启动：`process.Run` → `Init`（读配置）→ `createAllService` → `Start`。
- 停止：`streamServer/main.go` 监听 `SIGINT/SIGTERM` → `process.Shutdown` → 遍历各服务 `Stop`。
- HTTP 服务（`WebSocketService`、`BackendService`）：持有 `http.Server`，`Stop` 走 `Shutdown`（带超时优雅排空）。
- RTMP / RTSP：持有 `net.TCPListener`，`Stop` 关闭监听器，accept 循环随之退出。
- HLS / DASH：路由挂在共享 `httpmux`，由承载 HTTP 的 Server 统一关闭；其 `Stop` 目前为空实现。

---

## 6. 并发与背压模型

| 关注点 | 机制 |
|---|---|
| source 表 | `sourceRegistry` 单把互斥锁独占读写，注入到 `StreamerService` |
| `streamSource` | `mutexSink` 保护 `sinks` 与头部缓存；投递/删除在写锁下完成 |
| 播放生命周期 | `WaitGroup.Add(1)` 在启动 goroutine 之前调用；`isPlaying` 由 `mutexPlaying` 保护 |
| 状态标志 | `hasSink`/`hasSource` 分别由 `mutexbSink`/`mutexbSource` 保护 |
| 写串行化 | 所有 WebSocket 写操作经 `mutexWs` 串行 |
| 背压 | 播放缓存有界（`maxPlayCacheSize = 256`），满则丢弃最旧帧，防慢客户端撑爆内存 |
| WSP 会话表 | `channelMu` 保护 `channelIndex/channelSession/channelList` |

---

## 7. 安全特性

- **管理接口鉴权**：`/admin/stream/manage` 必须已登录且携带匹配的 `action_token`，否则拒绝。
- **Origin 校验**：WebSocket 升级仅允许同源 Origin；无 Origin 的原生客户端放行。
- **WSP 默认拒绝**：实验性 RTSP-over-WSP 代理不会连接任何目标，除非启动时调用 `websocket.AllowWSPTarget(host)` 显式放行（防 SSRF）。
- **RTMP 资源上限**：单条消息体 ≤ 8 MiB，单块读取 ≤ 1 MiB，避免对端长度驱动的大内存分配。
- **解析健壮性**：AMF0、位读取器、WSP 头解析均有越界/短输入防护。

---

## 8. 配置与运行

### 8.1 配置结构

入口配置 `streamServer/config.json` 指向各子配置文件：

```json
{
  "WebSocket": "WebSocketConfig.json",
  "Backend": "BackendConfig.json",
  "Streamer": "Streamer.json",
  "RTSP": "RTSPConfig.json",
  "LogPath": "Log"
}
```

各子配置示例（均位于 `streamServer/`）：

| 文件 | 关键字段 | 示例 |
|---|---|---|
| `RTMPConfig.json` | `Port`/`TimeoutSec`/`LivePath` | `2935` / `30` / `live` |
| `WebSocketConfig.json` | `Port`/`Route` | `8080` / `/ws/` |
| `BackendConfig.json` | `Port`/`Usr`/`Pwd` | `8888` / 用户名 / 口令 |
| `Streamer.json` | `upstreams` 等 | 见文件 |
| `RTSPConfig.json` | `port`/`timeoutSec` | `554` / `60` |
| `HLSConfig.json`、`DASHConfig.json` | `Port`/`Route` | 见文件 |

### 8.2 构建与运行

```bash
go build ./...
# 以 streamServer/config.json 为入口启动
go run ./streamServer streamServer/config.json
```

启动参数默认读 `config.json`，也可用命令行第一个参数指定路径（见 `process/process.go:loadConfig`）。

---

## 9. 测试与验证

```bash
go build ./...
go vet ./...
go test ./...
go test -race ./...
```

现有测试：

- `streamer/source_test.go`：Source 转发 FLV tag 到 Sink（数据面特征）+ 并发竞态测试。
- `streamer/registry_test.go`：registry 生命周期。
- `rtmp/rtmp_length_test.go`：超长消息拒绝。
- `rtmp/amf0_test.go`：畸形 AMF0 不 panic。
- `backend/adminStreamManageHandler_test.go`：未登录/错 token 拒绝。
- `websocket/checkOrigin_test.go`：跨站 Origin 拒绝。
- `websocket/wsp_ssrf_test.go`：未授权 WSP 目标拒绝。
- `websocket/wsp_lifecycle_test.go`：重复 INIT 与断开时删除映射并关闭客户端。
- `rtspcli/client_test.go`、`rtspcli/boundary_test.go`：本机回环 RTSP 协商、FU-A 与延迟出队、AAC 多 AU/帧长、PTS、队列上限、非法 URL、不支持的媒体及关闭优先 EOF。
- `e2e/mp4/main_test.go`、`e2e/mp4/boundary_test.go`：MP4 解封装、AVC 配置、采样数据、DTS、composition offset，以及缺 moov/track、零 timescale、空 track 和 FLV 头。
- `dash/slicer_test.go`、`DASHSource_test.go`、`http_test.go`、`boundary_test.go`：init/segment 解析、MPD URL、音视频时间线、输入校验、FIFO、缓存边界；经真实 `httptest` 服务验证 Source 注册、404/400 错误路径及 MPD 引用下载。
- `websocket/control_test.go`：畸形 WSP 消息与非法 INIT header 的错误返回。
- `sdk/` 测试：默认配置、AVC 输入校验、真实回环 RTMP Source 注册、WebSocket 播放/失败及全局 handler 并发。
- `wssapi/wsp_test.go`、`protocol_test.go`：WSP 文本消息、WRAP payload、IPv4/端口校验及 BitReader 边界。

---

## 10. 已知限制与方向

- **WSP 仍是实验能力**：默认拒绝目标，`WRAP` 原始转发不可用；gortsplib 客户端本地集成测试不等同于 WSP 浏览器播放支持。
- **HLS/DASH 的 `Stop` 为空实现**（依赖共享 HTTP Server 关闭）；DASH 只在视频关键帧边界输出完整切片。
- **媒体实现仍有独立边界**：WebSocket 使用 `mediatype/mp4`，RTSP 服务端使用 `rtspsrv`，二者没有随本次客户端/DASH 迁移而替换。
- 真实文件、HTTP 与运行时验收结果见[媒体依赖迁移记录](./migrations/2026-12-24-mp4ff-gortsplib.md)；浏览器 MSE 播放需要单独验证。
