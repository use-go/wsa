# ADR-0003：以 mp4ff 与 gortsplib 替换旧媒体依赖

## 状态

已决策并实施本机代码迁移；2026-12-24。运行时验收结果见[迁移记录](../migrations/2026-12-24-mp4ff-gortsplib.md)。

## 背景

ADR-0002 曾决定保留 `nareix/joy4` 和 `panda-media/muxer-fmp4`，同时把真实媒体回归和替代库评估列为后续工作。本次根据新的技术决策执行替换：

- joy4 作者已建议使用 joy5，但本项目需要的 RTSP 协商、RTP 重组和媒体时间戳能力由持续维护的 gortsplib 直接提供。
- muxer-fmp4 长期停留在 2017 年伪版本，DASH 封装与 MPD 生成需要可验证的维护路径。
- 两个替代库均提供 MIT 许可证，发布版本和模块元数据可由 Go 工具链固定。

## 决策

### 1. 使用 `github.com/Eyevinn/mp4ff v0.65.0`

用于以下明确边界：

| 调用方 | 职责 |
|---|---|
| `e2e/mp4` | 读取普通 MP4 的 H.264 track、AVC Decoder Configuration Record、采样数据、DTS 和有符号 composition offset |
| `mediatype/h264` | 使用 `avc.ParseSPSNALUnit` 解析 SPS 宽高与 VUI 帧率，保持原 `ParseSPS` 返回签名；非法输入返回零值 |
| `dash/mp4Slicer` | 生成 AVC/AAC init segment 和带 `moof`/`mdat` 的 media segment |
| DASH 回归测试 | 由同一公开解析 API 重新解码生成的 box，检查采样、时间戳与轨道属性 |

WebSocket 主链路继续使用 `mediatype/mp4` 的现有实现。此次不合并两套 fMP4 封装，也不改写 RTSP 服务端的媒体输出。

### 2. 使用 `github.com/bluenviron/gortsplib/v5 v5.8.0`

`rtspcli.SocketChannel` 改为托管客户端，由库负责 URL/SDP 解析、DESCRIBE、SETUP、PLAY、TCP interleaved transport 和 RTP 接收。

项目保留的适配职责：

- 选择 H.264 与 MPEG-4 Audio 媒体；不支持其他编码。
- 重组 H.264 FU-A，将 Annex-B NALU 转成四字节长度前缀的 AVCC。
- 将 AAC RTP payload 解为裸 AU，不含 ADTS。
- 按各自 RTP clock rate 把整数刻度转换为 `time.Duration`；H.264 使用 `Decode2` 的 AU 时间戳校正延迟出队。
- 使用有界媒体队列和幂等 `Close`，把读取、错误和关闭统一为 `Packet`、`error`、`io.EOF`。

### 3. 删除不再使用的旧实现

删除 `rtspcli/RTSPClientProxy.go`、`rtspcli/stream.go` 和无调用方的 `rtspsrv/sdp/`，执行 `go mod tidy` 移除 joy4、muxer-fmp4 及其校验项。

WSP 的 `INIT` 仍受目标白名单保护，重复初始化与连接关闭会释放旧 RTSP 客户端。由于托管客户端与原始报文转发不能共用同一连接，`WRAP`/`Forward` 明确返回错误，不宣称支持 RTSP-over-WSP 播放。

## 架构影响

- DASH 输入契约保持 FLV AVC/AAC tag，输出仍是 init、m4s 和 MPD；MPD URL 与实际 HTTP 路由一致。
- 视频采用 1000 timescale，AAC 采用实际采样率；音视频分别维护序号和 `SegmentTimeline`。视频仅在关键帧且达到目标时长时切片，首帧之前的非关键帧被跳过，缓存与 MPD 时间线保留最近 5 片。
- `rtspcli.Packet` 不再暴露 joy4 的 `av.Packet`；新契约包含流索引、编码类型、AVCC/AU 字节、相对 PTS 和关键帧标志。
- RTSP 服务端 `rtspsrv` 未迁移到 gortsplib；它是独立边界。
- WSP 目标默认拒绝、管理接口鉴权和 WebSocket Origin 校验保持不变。

## 回滚与后续

回滚必须以 Git 变更集为单位恢复旧源码、`go.mod`/`go.sum` 和对应文档；单独把依赖版本改回旧值不能恢复已删除的适配层。

后续可分别评估 WebSocket fMP4 到 mp4ff 的收敛，以及 RTSP 服务端到 gortsplib 的迁移，均需要独立的协议与播放回归，不属于本决策的既成范围。

## 验证依据

- MP4 工具使用内存生成的 MP4 验证采样、关键帧、DTS 和负 composition offset。
- DASH 使用独立 box 解析和真实 HTTP 请求验证 init、分片、MPD 引用、错误输入及缓存边界。
- RTSP 使用本机回环 gortsplib server 验证 DESCRIBE、两个 SETUP、PLAY、FU-A、AAC、时间戳和关闭。
- WebSocket 使用生命周期测试验证重复 INIT 和 `doClose` 的映射及客户端清理，默认拒绝测试继续通过。

实际命令、真实文件端到端结果和未验证项目以迁移记录为准；本文不将单元测试等同于浏览器或真实摄像头验收。
