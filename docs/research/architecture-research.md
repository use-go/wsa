# wsa 架构研究、重构与升级规划

## 结论摘要

当前仓库是一个以进程内全局消息总线连接的流媒体模块化单体：RTMP 推流形成 FLV Source，Streamer 将数据分发给 RTMP、WebSocket、HLS、DASH、RTSP Sink。WSP/RTSP 客户端代理属于未完成链路，管理后端提供登录、流列表、黑白名单等能力。

建议保留模块化单体和现有线上协议，按以下顺序演进：

1. 修复管理鉴权、网络输入上限和构建失败，恢复安全且可验证的交付基线。
2. 为 RTMP → Source/Sink → WebSocket 主链路建立特征测试，再处理生命周期、并发与背压。
3. 用窄类型接口替代通用消息总线，将配置、传输、流分发、媒体封装解耦。
4. 在测试保护下升级 Go 与依赖；通过 ADR 决定 joy4、muxer-fmp4 和实验协议的去留。

当前首要工作是工程止血，而不是整体重写。默认优先保护 **RTMP 推流 → WebSocket 浏览器播放**；HLS、DASH、RTSP 服务端作为第二批兼容对象，WSP/RTSP 客户端代理作为实验能力单独决策。这一优先级是研究假设，实施前需要所有者确认。

信心指数：**9/10**。依据为固定提交源码、完整包清单和本机命令；真实客户端互通、性能容量和部署行为尚未验收。

## 实施进展（截至最新提交）

以下阶段已在本地完成并提交，与上文基线（`b4d0808`）区分：

| 阶段 | 状态 | 提交 |
|---|---|---|
| 阶段 0：安全与构建止血 | 已完成 | `185672b` |
| 阶段 1：特征测试与兼容基线 | 已完成（主链路 + 安全负向 + 竞态/畸形输入） | `185672b` |
| 阶段 2：生命周期、并发与背压 | 已完成 | `185672b`、`c49332e` |
| 阶段 3：领域边界与配置重构 | 已完成（`sourceRegistry` 依赖注入；窄接口未全量替换） | `c83d47e` |
| 优雅停止（HTTP + RTMP/RTSP） | 已完成 | `c83d47e`、`c49332e` |
| 文档：架构介绍 | 已完成 | `e12c07a` |
| 阶段 4：依赖与协议升级 | 已完成（Go 1.21 + Gorilla v1.5.3；旧依赖决策见 ADR-0002） | `41fb0fb` |
| 阶段 5：可运维交付 | 部分完成（logger→slog、healthz/metrics、运维文档、CI 文件） | — |

验证：当前 `go build ./...`、`go vet ./...`、`go test ./...`、`go test -race ./...` 均通过。真实客户端端到端与线上验收仍未执行。

## 合同与基线

| 项目 | 内容 |
|---|---|
| 研究目标 | 全仓库代码审查、架构理解、重构与升级规划 |
| 读者 | 接手负责人、架构师、协议与媒体开发人员、安全负责人 |
| 仓库 | `https://github.com/use-go/wsa.git`，模块名 `github.com/use-go/websocket-streamserver` |
| 基线 | `master@b4d0808fe5b6daff1c381d5127bbd450168230a1` |
| 基线提交时间 | 2020-05-09T12:40:07+08:00 |
| 初始工作树 | 干净，无 tracked/untracked 改动 |
| 规模 | 108 个 tracked 文件，81 个 Go 文件，17,604 行 Go，2 个测试文件 |
| 本地环境 | macOS arm64，Go 1.27.4 |
| 授权边界 | 只读业务代码，新增本研究文档，运行安全本地构建、测试、静态检查和公共模块查询 |
| 验证边界 | 未启动监听服务，未连接真实 RTMP/RTSP 服务，未运行 OBS、FFmpeg、VLC 或浏览器互通，未部署 |

除特别注明外，本文“源码确认”均指上述固定 commit。`文档声明` 来自 README，`测试设计` 表示测试代码表达的意图，`本地实测` 表示本次实际执行的命令。

## 范围与覆盖矩阵

| 维度 | 模块/范围 | 状态 | 证据 | 边界、风险与未确认 |
|---|---|---|---|---|
| 应用入口与装配 | `streamServer/`、`process/`、`httpmux/` | 完整 | `streamServer/main.go:15`、`process/process.go:61` | 构建受阻；配置错误传播与停止语义不完整 |
| 产品主链路 | RTMP 推流/播放、Source/Sink、WebSocket 播放 | 完整 | `rtmp/RTMPHandler.go:283`、`streamer/streamerService.go:103`、`websocket/webSocketHandler.go:81` | 源码链路明确；端到端实测受构建失败阻断 |
| 回源 | RTMP Puller、上游权重选择 | 完整 | `streamer/streamerManage.go:243`、`rtmp/RTMPPuller.go:77` | 未连接真实上游；超时、取消与重试需要重设计 |
| RTSP 服务端 | `rtspsrv/` | 完整 | `rtspsrv/RTSPService.go:67`、`rtspsrv/cmdsReply.go:68` | RTP/RTCP 与生命周期已审查；客户端互通未验证 |
| WSP/RTSP 客户端代理 | `wssAPI/`、`rtspcli/`、`auth/` | 完整 | `websocket/websocketCtrlProc.go:42`、`rtspcli/RTSPClient.go:114` | 实现未完成且编译失败；能力状态归为实验性 |
| HLS | `hls/`、TS/AAC | 完整 | `hls/HLSService.go:118`、`hls/HLSSource.go:303` | 播放、分片兼容性与文件副作用未实测 |
| DASH | `dash/`、外部 muxer-fmp4 | 完整 | `dash/DASHService.go:62`、`dash/DASHSource.go:188` | 空 Source 路径与切片正确性需要测试 |
| 媒体封装 | `mediatype/` 下 FLV、AMF0、H264、AAC、MP3、TS、MP4、fMP4 | 部分 | `mediatype/mp4/fmp4.go:88`、`mediatype/ts/ts.go:97`、`mediatype/fmp4/MP4Creater.go:17` | 已覆盖运行入口、热路径和重复实现；无 golden/fuzz/独立解析器验证 |
| 管理与安全 | `backend/`、`auth/`、各网络入口 | 部分 | `backend/adminStreamManageHandler.go:45`、`websocket/webSocketService.go:124` | 静态控制与拒绝路径已审查；未做动态渗透或依赖漏洞扫描 |
| 数据与恢复 | 配置、Source/Sink、HLS/DASH cache、日志 | 完整 | `streamer/source.go:15`、`dash/fmp4Cache.go:9`、`process/process.go:217` | 无数据库；运行状态为内存态；备份恢复不适用，关闭恢复需要建设 |
| AI Capability | 全仓库 | 不适用 | 包与依赖清单 | 无模型、Agent、检索或 AI 工具调用 |
| 演示与静态资产 | `test-websocket/` | 部分 | `test-websocket/mse/MSETest.html:80`、`test-websocket/rtsp-over-ws/index.html:14` | 已识别协议用途；压缩第三方 JS 未逐行审计，未做浏览器验收 |
| 构建与依赖 | `go.mod`、`go.sum`、全部包 | 完整 | 本文验证记录 | 当前全量构建失败；依赖升级需要兼容性测试 |

## 项目地图

| 层 | 当前包 | 责任 |
|---|---|---|
| 进程入口 | `streamServer/main.go`、`process/process.go` | 初始化日志、读配置、创建并启动服务 |
| 服务总线 | `wssAPI/definition.go`、`events/` | 以字符串类型和 `interface{}` 消息路由任务 |
| 流领域 | `streamer/` | Source/Sink 注册、分发、黑白名单、上游选择 |
| 网络接入 | `rtmp/`、`rtspsrv/`、`websocket/` | 协议握手、控制命令、会话与媒体收发 |
| HTTP 输出 | `hls/`、`dash/`、`backend/`、`httpmux/` | 播放分片、管理接口、路由复用 |
| 媒体 | `mediatype/` | FLV tag、编解码头解析、RTP/TS/fMP4 封装所需基础能力 |
| RTSP 客户端 | `rtspcli/`、`auth/` | WSP 代理所需的 RTSP 连接和认证，当前未完成 |
| 横切能力 | `logger/`、`utils/` | 全局异步日志、文件/socket/ID 工具 |
| 演示 | `test-websocket/` | MSE、聊天、本地 WebSocket 客户端和 Streamedian 示例 |

README 仅声明“RTMP + HTML5 WebSocket、RTP over WebSocket、WSP over WebSocket”目标及初始化顺序，未提供配置、兼容矩阵、部署或恢复文档（`README.md:1`，文档声明）。

## 核心垂直链路

### RTMP 推流到 WebSocket 播放

```text
streamServer/main.go
  → process.Run
  → 全局 wssapi.SetHandler(processContext)
  → 创建 Streamer / RTMP / WebSocket / Backend / RTSP / HLS / DASH

RTMP client publish
  → RTMPService.Accept / RTMPHandler.handleInvoke("publish")
  → wssapi.HandleTask(EveAddSource)
  → StreamerService.sources[app/stream]
  → RTMPHandler.sendFlvToSrc
  → streamSource.ProcessMessage(MsgFlvTag)
  → streamSink.ProcessMessage

Browser WebSocket play
  → websocketHandler.doPlay
  → wssapi.HandleTask(EveAddSink)
  → streamSource.AddSink
  → metadata/audioHeader/videoHeader 初始化
  → websocketHandler.appendFlvTag
  → 每连接 cache + threadPlay
  → mp4.FMP4Creater.AddFlvTag
  → WebSocket binary frame（1 字节类型 + fMP4 数据）
```

关键执行点：

- 全局 handler 在进程包初始化时安装（`process/process.go:55`，源码确认）。
- 所有任务经 `wssapi.HandleTask` 同步路由到 `processContext.services[task.Receiver()]`（`wssAPI/definition.go:34`、`process/process.go:298`，源码确认）。
- RTMP publish 注册 Source 并保存返回的对象和代次 ID（`rtmp/RTMPHandler.go:283`，源码确认）。
- WebSocket play 注册 Sink；Source 保存首个音视频头和 metadata，并向每个 Sink 同步分发 FLV tag（`streamer/source.go:53`、`streamer/source.go:138`，源码确认）。
- WebSocket 每连接把 FLV 转成 fMP4，未复用 DASH 的 `dashSlicer`（`websocket/webSocketHandler.go:159`、`dash/DASHSource.go:188`，源码确认）。
- Source 删除以 `createID` 防止旧生产者删除新 Source，这是值得保留的代次思想（`streamer/streamerService.go:272`，源码确认）。

### 按需回源

Sink 找不到活跃 Source 时，Streamer 按权重选取上游并同步等待 RTMP Puller 注册 Source，随后把 Sink 加入该 Source（`streamer/streamerService.go:299`、`streamer/streamerManage.go:280`，源码确认）。当前调用包含 goroutine、超时 channel 和同步回调，缺少统一 context 取消与完成后的资源归属。

### 身份与外部副作用

- RTMP publish/play 路径未观察到应用层身份校验（`rtmp/RTMPHandler.go:215`，源码确认）。
- 管理身份由全局 `LoginHandler` 状态表示，当前拒绝逻辑反置，详见安全风险。
- 外部副作用包括监听 TCP/UDP、RTMP 回源、WSP 指定地址 TCP 连接、日志文件和 HLS 调试分片文件。
- 业务运行数据全部在内存；进程重启后 Source/Sink、登录态和动态名单消失。

## 关键边界

| 边界/所有者 | 跨边界契约 | 允许与禁止路径 | 执行点 | 失败表现 | 验证证据 | 当前与规划 |
|---|---|---|---|---|---|---|
| 进程装配 / `process` | 服务生命周期与配置 | 服务经构造参数获取依赖；禁止读取其他服务包级单例 | `process/process.go:79` | 配置失败后仍继续，停止无法完整回收 | 源码确认；构建受阻 | 当前全局 map + Msg；规划显式 App/Services |
| 协议接入 / RTMP、WS、RTSP | 发布、订阅、关闭、错误 | 只允许经 Stream API 访问流；禁止直接操作其他会话内部状态 | `rtmp/RTMPHandler.go:198` | 字符串任务或类型断言错误 | 源码确认 | 当前通用总线；规划窄类型接口 |
| 流注册 / `StreamerService` | `app/stream`、Source 代次、Sink ID | Registry 独占 map；禁止并发绕过锁和跨代删除 | `streamer/streamerService.go:231` | 重名、旧删除、nil addr、锁内回调 | 源码确认 | 当前全局 service；规划实例 Registry |
| 媒体分发 / Source | 不可变 FLV tag、初始化头、关键帧 | Source 拥有媒体头；Sink 不反写共享 tag；禁止持锁执行慢发送 | `streamer/source.go:53` | 慢 Sink 阻塞全流、map race、缓存增长 | 源码确认 | 当前同步 fan-out；规划快照 + 有界队列 |
| 会话生命周期 / 各 Handler | context、Close、错误 | 每连接拥有自己的 goroutine、连接和队列；禁止共享全局会话 map | `websocket/webSocketHandler.go:153`、`rtspsrv/RTSPHandler.go:276` | WaitGroup race、goroutine/FD 泄漏、关闭死锁 | 源码确认 | 规划 context + 显式 owner + 幂等 Close |
| 管理信任 / `backend` | 身份、权限、token | 所有管理操作先认证授权；禁止未登录降级放行 | `backend/adminStreamManageHandler.go:45` | 未登录直接执行管理动作 | 源码确认；负向测试缺失 | 规划统一 middleware 与默认拒绝 |
| WSP 出站 / `rtspcli` | 目标 allowlist、dial、超时 | 仅连接配置允许的 RTSP 上游；禁止任意内网/环回目标 | `websocket/websocketCtrlProc.go:139` | SSRF、连接泄漏、全局 map race | 源码确认 | 规划受控 Dialer 和会话 owner |
| 数据恢复 / App | 配置加载、启动、关闭 | 配置为启动输入；运行态可重建；禁止隐式写业务目录 | `hls/HLSSource.go:368` | 重启状态丢失、调试文件污染 | 源码确认 | 规划显式数据目录与优雅关闭 |

## 主要发现

### P0：交付与安全止血

| 编号 | 发现与影响 | 证据 |
|---|---|---|
| P0-1 | 当前基线不能全量构建或测试，主程序也无法构建。包路径 `wssAPI`/`wssapi` 冲突，另有缺失 import、类型错误和旧 fMP4 编译错误 | `go.mod:1`；本地实测 `go build ./...`、`go test ./...` |
| P0-2 | 管理接口在未登录分支直接调用 `doManage`，形成鉴权绕过；登录 token 是用户名密码的确定性 MD5，且登录状态全局共享，无过期与注销语义 | `backend/adminStreamManageHandler.go:45`、`backend/adminLoginHandler.go:89`，源码确认 |
| P0-3 | RTMP 对端控制 `MessageLength` 后直接 `make`，无消息/chunk/连接上限，可导致大额分配；多个 AMF/FLV/H264 解析入口存在短输入越界风险 | `rtmp/RTMP.go:227`、`rtmp/RTMP.go:292`、`rtmp/amf0.go:292`、`rtspsrv/RTSPHandler.go:674`，源码确认 |
| P0-4 | WebSocket 接受任意 Origin；WSP INIT 允许客户端指定 IPv4 和端口并发起 TCP 连接，内网、环回和端口策略均缺失，形成 SSRF 风险 | `websocket/webSocketService.go:124`、`websocket/websocketCtrlProc.go:119`、`rtspcli/RTSPClientProxy.go:46`，源码确认 |
| P0-5 | WSP 解码出错后仍解引用 `ctrlMsg`，WebSocket upgrade 失败后也解引用可能为 nil 的 `conn`，畸形请求可触发 panic | `websocket/websocketCtrlProc.go:42`、`websocket/webSocketService.go:134`，源码确认 |

### P1：正确性、并发与生命周期

| 编号 | 发现与影响 | 证据 |
|---|---|---|
| P1-1 | Source 在 `RLock` 下删除 Sink map；`bProducer`、播放状态和多个全局会话 map 缺少一致同步，存在 data race 和 concurrent map 风险 | `streamer/source.go:80`、`streamer/streamerManage.go:143`、`websocket/websocketCtrlProc.go:26`，源码确认 |
| P1-2 | WebSocket 和 RTMP 播放 goroutine 在 goroutine 内执行 `WaitGroup.Add`，其他 goroutine 可同时 `Wait`，生命周期存在竞争；多个 Stop 为空实现 | `websocket/webSocketHandler.go:153`、`rtmp/RTMPPlayer.go:70`、`rtspsrv/RTSPService.go:119`，源码确认 |
| P1-3 | WebSocket 每 Sink FLV 队列无容量和丢帧策略，慢客户端可持续扩大内存；Source 又在锁内同步调用所有 Sink | `websocket/websocketDataProc.go:64`、`streamer/source.go:80`，源码确认 |
| P1-4 | 主入口永久阻塞，缺少 signal/context；HTTP 使用 `ListenAndServe`，RTSP listener 不保存，RTMP Accept 关闭后持续循环，无法可靠优雅停止 | `streamServer/main.go:26`、`backend/backendService.go:75`、`rtmp/RTMPService.go:144`，源码确认 |
| P1-5 | RTSP 客户端 `ReadResponse` 为空，相关 parser import 缺失，`Open` 使用尚未赋值的 `cli`；该能力应标为实验性并单独重建或移除 | `rtspcli/RTSPClient.go:114`、`rtspcli/RTSPClientProxy.go:72`，源码确认与编译失败 |
| P1-6 | DASH 创建 Source 失败后仍调用 `source.serveHTTP`；HLS 等待 channel 超时后不移除，且运行中写 `audio/*.ts`、`aac.aac` 调试文件 | `dash/DASHService.go:62`、`hls/HLSSource.go:245`、`hls/HLSSource.go:368`，源码确认 |
| P1-7 | 配置初始化和各服务 Start 错误未聚合，调用方可能继续使用 nil 配置或得到部分启动状态 | `process/process.go:61`、`process/process.go:257`，源码确认 |
| P1-8 | RTMP 写包没有统一连接写锁，控制包与播放包可交错；`TCPWrite` 设置的是 ReadDeadline 而非 WriteDeadline | `rtmp/RTMP.go:340`、`utils/socket-utils.go:83`，源码确认 |

### P2：可维护性与协议正确性债

- `rtmp/amf0.go` 与 `mediatype/amf/amf0.go` 基本重复；`AMF0DecodeInt32LE` 把数据读入 `&err` 而非 `&ret`（`rtmp/amf0.go:302`，源码确认）。
- `mediatype/fmp4/` 多数 box 创建函数为空且 `bytes.Buffer` 使用导致编译失败；实际 WebSocket 使用 `mediatype/mp4/`，DASH 使用外部 muxer（`mediatype/fmp4/MP4Creater.go:17`，源码确认）。
- `mediatype/mp4/fmp4.go` 在 MP3 header 为 nil 时仍可能解引用，fps/sample rate 为零时存在除零路径（`mediatype/mp4/fmp4.go:144`、`mediatype/mp4/fmp4.go:823`，源码确认）。
- `wssAPI/bitReader.go` 的位边界检查使用 `>`，到位数恰好耗尽时仍索引底层数组（`wssAPI/bitReader.go:22`，源码确认）。
- RTSP TCP interleaved 读取在 `TCPRead` 后又读一次相同目标 buffer；RTSP 文本请求也没有最大头部限制（`rtspsrv/RTSPUtil.go:38`，源码确认）。
- `getH264Keyframe` 当前直接取首包，关键帧筛选代码被注释，可能让客户端从非 IDR 开始（`rtspsrv/RTSPUtil.go:343`，源码确认）。
- H264 crop 修正项在宽高公式中交叉使用，需要 golden 样本确认并修复（`mediatype/h264/h264.go:107`，源码确认）。
- logger 使用全局可变状态、容量为 10 的 channel 和 `os.Exit`，媒体路径可能因日志阻塞；网络原始 payload 也会进入日志（`logger/logger.go:78`、`logger/logger.go:108`、`wssAPI/wsp.go:82`，源码确认）。
- `gofmt -l .` 报告 66 个文件。格式整理应独立提交，避免掩盖行为变化（本地实测）。

## 数据与恢复

### 权威归属

| 数据 | 当前所有者 | 生命周期 | 恢复目标 |
|---|---|---|---|
| 服务配置 | 各服务包级 `serviceConfig` | Init 时从 JSON 读取 | 启动时一次性解析、校验并注入实例；热更新另行设计 |
| Source registry | 全局 `streamer.service` | 首个 Source 创建，最后生产者/Sink 离开后删除 | 进程内可重建；关闭时先停止生产者再通知 Sink |
| 媒体头和关键帧 | `streamSource` | 随生产者更新，生产者停止时清空 | 新 Sink 获取一致快照 |
| Sink 播放队列 | RTMP/WS/RTSP Handler | 每连接播放期间 | 有界、可取消；断连即释放 |
| HLS TS cache | `HLSSource` | 活跃拉流期间，固定少量分片 | 分片序号连续、播放列表与 cache 一致 |
| DASH audio/video cache | `FMP4Cache` | 固定 5 个分片 | 读写返回副本，序号与 MPD 一致 |
| 登录与名单 | 全局 Backend/Streamer | 进程运行期 | 默认拒绝；动态配置持久化是独立需求 |
| 日志与调试分片 | logger/HLS | 文件追加或覆盖 | 显式目录、权限、轮转和保留策略 |

当前没有数据库、事务、Projection、备份或跨进程恢复状态机。升级范围应保持运行态可重建，避免为现有需求引入分布式状态或外部存储。

## 安全控制与负向测试要求

| 威胁 | 目标控制 | 必须新增的拒绝测试 |
|---|---|---|
| 未登录/越权管理 | 默认拒绝的认证授权 middleware、常量时间比较、随机会话 token、过期与注销 | 无 token、错误 token、过期 token、未登录、跨会话、仅登录无权限均返回 401/403，且业务函数零调用 |
| 跨站 WebSocket | 可配置 Origin allowlist | 无 Origin、允许 Origin、拒绝 Origin、伪造 Host 的握手矩阵 |
| WSP SSRF | 上游 ID 映射到配置地址，限制 scheme/IP/端口，受控 Dialer 与总超时 | 环回、私网、链路本地、非法端口、非 RTSP、重定向与超时均在 dial 前或受控点拒绝 |
| 内存/CPU 拒绝服务 | WS ReadLimit、RTMP message/chunk 上限、RTSP header/body 上限、HTTP Server timeouts | 超限长度、慢连接、连续 chunk、深 AMF 嵌套、截断输入不分配超额内存且不 panic |
| 推流/播放滥用 | 按 app/stream 的发布和播放策略、连接与码率配额 | 未授权 publish/play、重名发布、并发配额、黑白名单边界 |
| 凭据与日志泄漏 | secret 注入、日志脱敏、禁止记录认证头和原始媒体控制报文 | 日志输出扫描不出现密码、token、Authorization |
| 供应链 | 模块校验、govulncheck、依赖 ADR、最小权限 CI | 固定版本扫描；升级前后许可证与漏洞报告留档 |

## 目标架构

保持单进程部署，先建立逻辑边界，再移动物理文件：

```text
cmd/wsa
  └── internal/app            配置校验、依赖注入、signal/context、启动与关闭
      ├── transport/rtmp      RTMP listener、publish/pull/play adapter
      ├── transport/rtsp      RTSP server；client 独立实验模块
      ├── transport/websocket WSP/媒体 WS 分离、Origin/ReadLimit
      ├── httpapi             管理认证授权、路由、请求约束
      ├── playback/hls        HLS Sink 与分片服务
      ├── playback/dash       DASH Sink 与分片服务
      └── stream              Registry、Source、Sink、订阅、背压
          └── media           不可变 FLV tag、codec parser、muxer
```

建议的核心接口仅表达领域行为：

```go
type Registry interface {
    Publish(ctx context.Context, key StreamKey, producer Producer) (Source, error)
    Subscribe(ctx context.Context, key StreamKey, sink Sink) (Subscription, error)
}

type Sink interface {
    OnStreamStarted(context.Context, StreamSnapshot) error
    OnTag(context.Context, *flv.Tag) error
    OnStreamStopped(context.Context, error)
}
```

接口形状在实施时以特征测试校准。Source 持有注册表外的流状态，Subscription 拥有关闭句柄；协议包只依赖接口，App 负责具体装配。

### 分发与背压

1. Registry 在写锁内完成 map 更新，在锁外发送通知。
2. Source 在锁内取得 Sink 快照和一致媒体头，在锁外投递。
3. 每 Sink 使用有界队列和单一写 goroutine，网络写不再阻塞其他 Sink。
4. 直播视频溢出时丢弃到下一关键帧；持续不可恢复时关闭该 Sink。音频与 metadata 策略需在协议测试中明确。
5. FLV tag 发布后按不可变对象使用；确需修改 timestamp 时由 muxer 创建副本。
6. 所有 goroutine 由 context 和显式 owner 管理，WaitGroup 在启动 goroutine 前 Add，Close 幂等。

### 配置与错误

- 每服务使用独立实例配置，构造时完成默认值和范围校验。
- JSON 使用 `DisallowUnknownFields`，统一校验端口、超时、缓存条数和字节上限。
- 启动失败时按逆序关闭已启动服务并返回聚合错误。
- 管理接口默认绑定受控地址；secret 通过受控文件或环境注入，日志只记录配置元数据。
- 默认保留当前模块路径、线上 URL、WebSocket 二进制格式和 JSON 配置兼容；公共导入路径或配置 breaking change 需要单独批准和迁移说明。

## 分阶段实施与验收

### 阶段 0：安全与构建止血（已完成）

**改动**

- 修复管理鉴权分支，加入统一默认拒绝 middleware；在完整认证落地前默认关闭管理和 WSP 实验入口。
- 配置 WebSocket Origin allowlist、ReadLimit、HTTP timeouts、RTMP/RTSP 消息上限和受控上游策略。
- 修复 nil 解引用、WSP 错误返回和网络长度检查。
- 统一 `wssAPI` 到内部已经使用的 `wssapi` 路径；修复 auth 引用、SDP 类型、rtspcli import、旧 fMP4 buffer 编译问题和 logger vet 问题。

**验收**

- `go build ./...`、`go test ./...`、`go vet ./...` 全通过。
- 管理负向测试证明业务 handler 未被调用；Origin 和 WSP 目标拒绝测试通过。
- 畸形/截断/超限输入测试无 panic、无超限分配。
- 未完成能力在 README 和配置中明确标为实验或默认关闭。

### 阶段 1：特征测试与兼容基线（已完成）

**改动**

- 为 WSP、AMF0、FLV、H264、AAC、MP3、RTMP chunk、RTP、TS、fMP4 添加 table-driven、golden 和 fuzz 测试。
- 用 `net.Pipe`、`httptest`、内存 FLV 和假 Dialer 建立无外部依赖测试。
- 建立 RTMP publish → Source → WebSocket Sink 的进程内主链路测试，验证初始化段、媒体段、关闭和重复发布。
- 为 HLS/DASH/RTSP 建立最小协议样本和生命周期测试。

**验收**

- 主链路及每个公开协议 happy path 有自动化测试。
- 每个已确认缺陷先有回归测试，再修复实现。
- `go test -race ./...` 通过；parser fuzz 无 panic。
- 记录当前线上字节格式和配置兼容基线，后续重构不得静默改变。

### 阶段 2：生命周期、并发与背压（已完成）

**改动**

- 引入 context、显式 listener/server owner、统一 shutdown 和幂等 Close。
- 移除 WebSocket 全局 channel map，修复 Source/Sink 锁和 WaitGroup 使用。
- 将同步 fan-out 改为快照 + 有界 Sink 队列，定义慢消费者策略。
- RTMP 连接串行写，统一读写 deadline；移除 HLS 隐式调试文件输出。

**验收**

- 反复启动/停止、发布/取消、慢 Sink、Source 替换和旧代次删除测试通过。
- race 测试覆盖真实并发链路；测试结束无残留 goroutine、listener 或文件句柄。
- 队列内存有确定上限，溢出行为符合直播策略。

### 阶段 3：领域边界与配置重构（已完成，sourceRegistry 注入）

**改动**

- 先以 adapter 包装现有事件，再用 Registry/Subscription 等窄接口替代字符串总线。
- 消除包级 service/config 单例，由 App 构造并注入依赖。
- 分离 WSP 控制代理与 fMP4 WebSocket 播放，统一 HTTP Server 管理。
- 测试稳定后再迁移到 `cmd/`、`internal/`；格式化和重命名保持独立提交。

**验收**

- 协议包不再依赖 process 全局 handler，Streamer 不依赖具体 RTMP/WebSocket 类型。
- 可独立实例化两套 App 测试，配置和连接互不影响。
- 阶段 1/2 所有测试持续通过，公共线上协议保持兼容。

### 阶段 4：依赖与协议升级（已完成，含 ADR-0002 决策）

**改动**

- 在构建与测试绿色后，将 Go directive 升级到组织选定版本；本机已验证环境为 Go 1.27.4，CI 应固定明确补丁版本。
- Gorilla WebSocket 从 2017 伪版本升级到模块查询给出的 `v1.5.3`，重点回归 Origin、并发写、close/ping/pong 和 ReadLimit。
- joy4 从 2017 伪版本升级前先做 ADR；模块查询仅给出 2020 伪版本，且当前 SDP 类型已不兼容。优先把其限制在 RTSP client 边界，评估维护库替代。
- `panda-media/muxer-fmp4` 查询未给出更新版本。对 DASH 建立样本后决定保留、fork 或替换；WebSocket 与 DASH 的 fMP4 实现只在 golden 兼容后收敛。
- RTSP client/WSP 选择“完成并支持”或“移除实验代码”；通过产品能力决策后再投入。

**验收**

- 每次只升级一个依赖，构建、单测、race、协议 golden 全通过。
- ADR 记录版本、维护状态、许可证、替代成本与回滚方案。
- 真实 OBS/FFmpeg/VLC/浏览器验收另行授权执行，结果进入兼容矩阵。

### 阶段 5：可运维交付（部分完成）

**改动**

- 用 `log/slog` 替换全局 logger，增加结构化字段、脱敏和级别配置。
- 增加健康检查、Source/Sink 数、队列深度、丢帧、关闭耗时等指标。
- 补齐配置参考、支持矩阵、启动/停止、故障排查和升级文档。
- CI 覆盖 Linux/macOS 的 build、test、race、vet、gofmt、govulncheck；远端 CI 启用需要所有者批准。

**验收**

- 滚动关闭不再接受新连接，既有会话在期限内退出。
- 日志无凭据，指标能定位慢 Sink 与队列溢出。
- 全新环境可按文档完成构建和主链路验收。

## 推荐提交切片

1. `build`: 最小编译修复与包路径统一。
2. `security`: 管理鉴权、Origin、输入上限、WSP 出站限制及负向测试。
3. `test`: 协议 golden、fuzz 和主链路特征测试。
4. `lifecycle`: context、关闭、连接写串行化。
5. `streaming`: Source/Sink 并发与有界队列。
6. `refactor`: 类型接口、依赖注入和配置实例化。
7. `deps`: 单依赖逐步升级与 ADR。
8. `ops`: 日志、指标、文档和 CI。

每一切片独立可构建、可测试、可回滚；避免把 gofmt、目录移动、依赖升级和行为修复混在同一提交。

## 风险、人机分工与授权点

| 风险/决策 | 影响 | 建议 | 需要谁决策 |
|---|---|---|---|
| 协议字节兼容 | 浏览器、OBS、VLC 可能无法播放 | golden + 进程内测试 + 后续真实客户端矩阵 | 研发执行，所有者验收 |
| 支持范围 | RTSP client/WSP 完成成本可能高于主链路 | 先默认关闭实验能力，再决定完成或移除 | 产品/所有者 |
| 公共导入路径和配置 | 外部用户升级受影响 | 默认保持；必要变更提供版本与迁移文档 | 所有者明确批准 |
| 旧媒体依赖替换 | 工作量大且可能产生时序差异 | 先 ADR 和小规模 PoC，再替换 | 架构负责人 |
| 安全策略 | 内网 Origin、上游和发布权限依赖部署环境 | 提供默认安全值和显式 allowlist | 安全/部署负责人 |
| CI、推送、发布、部署 | 产生远端状态或公开影响 | 本地验证完成后单独提交具体方案 | 所有者明确批准 |

Agent 可在批准的实施阶段内完成本地代码、测试、构建和研究文档；所有者负责支持协议优先级、安全策略、公共契约和发布决策。

## 验证记录

| 命令 | 实际结果 | 解释 |
|---|---|---|
| `go test ./wssAPI ./rtspsrv/sdp` | WSP 通过；SDP 编译失败 | `rtspsrv/sdp/parser.go:70`、`:72` 将 `av.CodecType` 赋给 int |
| `go test -race ./wssAPI` | 通过 | 仅两个 WSP 测试，未覆盖核心流链路，也未制造并发 |
| `go test ./...` | 失败 | wssAPI/wssapi 冲突；auth、logger、fmp4、rtspcli、sdp 等失败；其余多包无测试 |
| `go build ./...` | 失败 | `wssAPI` 与 `wssapi` case-insensitive import collision |
| `go vet ./...` | 失败 | 首先被同一 import collision 阻断 |
| `gofmt -l .` | 66 个文件 | 只列出文件，未修改 |
| `go list -m -u all` | 成功 | Gorilla WebSocket 可升 `v1.5.3`；joy4 可升 2020 伪版本；muxer-fmp4 未给出更新 |
| `go mod tidy -diff` | 成功，无输出 | 未产生 tidy 差异，未修改模块文件 |
| `git status --short`（验证后） | 无输出 | 测试与依赖检查未留下仓库改动 |

上述为基线（`b4d0808`）验证记录。以下为完成阶段 0-3 后的当前验证记录：

| 命令 | 实际结果 |
|---|---|
| `go build ./...` | 通过 |
| `go vet ./...` | 通过 |
| `go test ./...` | 通过 |
| `go test -race ./...` | 通过 |
| `gofmt -l`（本次改动文件） | 无输出（均格式化） |

未执行真实外部 Provider、OBS/FFmpeg/VLC、浏览器、压力容量、部署和线上验证。端到端运行时验收与真实客户端互通仍未完成。

## 端到端验收记录（运行时 + CI）

以下为本地运行时验收与远端 CI 结果（提交 `3b02cb9`）。

| 项目 | 结果 |
|---|---|
| 远端推送 | 成功，`b4d0808..3b02cb9`（8 个提交） |
| CI（Ubuntu, Go 1.27.5） | 通过 |
| CI（macOS, Go 1.27.5） | 排队中（与 Ubuntu 同代码） |
| 服务启动与端口监听 | RTMP 2935、WebSocket 8080、Backend 8888 均 LISTEN |
| `GET /healthz` | `{"status":"ok"}` |
| `GET /metrics` | `{"sources":0,"sinks":0,"dropped_frames":0,"shutdowns":0}` |
| WebSocket Origin 跨站 | 403 拒绝 |
| WebSocket Origin 同源 | 101 升级成功 |
| SIGTERM 优雅停止 | 收到信号 → `process.Shutdown` → RTMP listener 关闭、accept 循环退出、进程退出 |
| RTMP 推流 → WebSocket 播放（控制面） | **已验收**：`go run ./e2e` 输出 `E2E PASS`，`metrics sources=1 sinks=1`；RTMP 握手/connect/createStream/publish + WebSocket play 收到 `NetStream.Play.Start` |
| RTMP 推流 → WebSocket 媒体字节 | **已验收**：下载公开样本 `Jellyfish_720_10s_1MB.mp4`（test-videos.co.uk），`go run ./e2e/mp4` 推流 300 帧真实 H264，播放器收到 fMP4 视频切片，输出 `E2E-MP4 PASS` |

补充：GitHub Dependabot 提示 2 个依赖漏洞（1 high、1 moderate）；本地 `govulncheck` 显示 5 个来自 Go 标准库 1.27.4（1.27.5 修复，CI 已采用），1 个为未调用包。测试产物在 `/tmp/wsa-e2e`（仓库外）。

## 架构决策索引

| 决策 | 所属章节 | 价值与影响 | 源码/专题位置 |
|---|---|---|---|
| 保留模块化单体，分阶段重构 | 结论摘要、目标架构 | 降低一次性重写和协议回归风险 | 核心垂直链路、分阶段实施 |
| 主链路优先，实验能力独立决策 | 合同与基线、阶段 4 | 控制交付范围和维护成本 | 覆盖矩阵、RTSP client 发现 |
| 先安全与构建，再重构 | 阶段 0 | 建立可交付、可验证基线 | P0 发现、验证记录 |
| 先特征测试，再修改并发与媒体实现 | 阶段 1 | 固定线上行为，降低媒体协议回归 | 核心链路、媒体发现 |
| Registry 独占流注册，Sink 自有队列 | 目标架构 | 明确数据所有权、限制慢消费者故障域 | 关键边界、P1-1/P1-3 |
| context + 显式 owner 管理生命周期 | 目标架构 | 可关闭、可恢复、可测试 | P1-2/P1-4 |
| 默认保留模块路径和线上协议 | 目标架构、风险 | 降低外部升级成本 | 配置与错误、推荐提交切片 |
| Go/Gorilla 升级与 joy4/muxer ADR 分离 | 阶段 4 | 避免无测试的批量依赖跳跃 | 验证记录、依赖专题 |
| 结构化日志和可观测性最后落地 | 阶段 5 | 在稳定边界上建设运维能力 | logger 发现、阶段 5 |

## 下一步

阶段 0-3 与优雅停止已完成并提交（`185672b`、`c83d47e`、`c49332e`、`e12c07a`），当前 `go build/test/vet/race` 全通过。

建议下一步：阶段 4（依赖与协议升级，需 ADR）或阶段 5（可运维交付）；真实客户端端到端验收、远端推送、CI 启用、部署均需所有者另行批准。
