# mp4ff / gortsplib 迁移记录

日期：2026-12-24。迁移起点：`7718e2b0a6c2fc4170ae06f194abccdd7cab3987`。本文记录基线之后的本机变更和验证；变更集本身未在该基线上提交。架构决策见 [ADR-0003](../adr/0003-mp4ff-gortsplib-migration.md)。

## 1. 结果与范围

`nareix/joy4` 和 `panda-media/muxer-fmp4` 已从 Go 源码、`go.mod`、`go.sum` 移除。当前直接媒体依赖为：

| 依赖 | 版本 | 用途 | 许可证 |
|---|---|---|---|
| `github.com/Eyevinn/mp4ff` | `v0.65.0` | MP4 解封装、DASH AVC/AAC init 与 media segment | MIT |
| `github.com/bluenviron/gortsplib/v5` | `v5.8.0` | RTSP 协商、TCP interleaved RTP 接收 | MIT |
| `github.com/bluenviron/mediacommon/v2` | `v2.11.0` | 测试媒体的 AAC AudioSpecificConfig | MIT |
| `github.com/pion/rtp` | `v1.10.6` | RTSP 回调中的 RTP packet | MIT |

依赖版本由仓库 `go.mod` 固定；许可证文本来自对应模块发布包的 `LICENSE`。

### 迁移边界

| 模块 | 当前实现 |
|---|---|
| `e2e/mp4` | 用 mp4ff 读取真实 MP4 的 H.264 采样、AVC 配置、DTS 和 composition offset |
| `dash` | 用 mp4ff 生成 init 与 media segment，项目维护切片、缓存和 MPD 时间线 |
| `rtspcli` | 用 gortsplib 协商 TCP 播放，解出 H.264 AVCC 和 AAC 裸 AU |
| `websocket` | 主链路继续使用项目 `mediatype/mp4`；本次只补 WSP 客户端生命周期 |
| `rtspsrv` | 继续使用项目自有 RTSP 服务端，没有迁移到 gortsplib |
| `rtspsrv/sdp` | 无调用方的旧解析实现及其测试已删除 |

## 2. 协议与数据契约

### DASH

输入仍是流路由发送的 FLV AVC/AAC tag；输出 HTTP 文件名保持 `video_video0_*`、`audio_audio0_*` 形式。

- AVC sequence header 必须含四字节 NALU 长度及非空 SPS/PPS；AAC 必须是 AAC-LC，不支持 SBR/PS。
- 视频从关键帧开始，关键帧且达到 1 秒目标时长时切片；前置非关键帧不输出。
- 视频 timescale 为 1000，AAC 使用实际采样率；B 帧的 composition offset 按有符号 24 位 FLV 值保留。
- 音视频分别生成 `moof` 序号、init、分片及 `SegmentTimeline`。缓存和 MPD 时间线最多保留最近 5 个视频分片。
- MPD `Media`、`Initialization`、`startNumber` 必须能够映射到实际 HTTP 路径；未创建媒体或分片已淘汰时返回 404。

### RTSP 客户端

旧的 joy4 `av.Packet` 替换为项目自有类型：

```go
type Packet struct {
    Stream   int
    Type     CodecType
    Data     []byte
    PTS      time.Duration
    KeyFrame bool
}
```

`Data` 对 H.264 使用四字节长度前缀 AVCC，对 AAC 使用裸 AU。`PTS` 是相对 `time.Duration`，不能解释为 joy4 的时间字段，也不能把 RTP 整数刻度直接当毫秒。

`Close` 幂等，关闭后 `ReadPacket` 返回 `io.EOF`。媒体队列有界；解码或队列错误通过读取路径返回。

`Forward`/`WRAP` 不再转发原始 RTSP 报文。WSP `INIT` 仍受默认拒绝的目标白名单约束，移除 gortsplib 不支持的 `#4cif` URL 片段；重复初始化关闭旧客户端，`doClose` 删除会话并关闭当前客户端。WSP 原始转发和浏览器播放不属于已支持能力。

## 3. 迁移中发现并修复的问题

1. **RTP 测试的共享序号导致假丢包。** H.264 与 AAC 是不同 SSRC，各自从独立序号开始。诊断统计曾显示 15 包全部进入、12 包被误判丢失；改为独立连续序号后丢包计数为 0。
2. **RTP 时钟单位误换算。** `PacketPTS` 返回每种媒体的时钟刻度，不是毫秒。AAC 在 44.1kHz 下曾出现 `4.41s` 而非 `100ms`；现按 `time.Second / clockRate` 转换，H.264 同时保留 `Decode2` 的 AU 时间戳差值。
3. **FU-A 完成包没有首次 PTS。** gortsplib 在 H.264 FU-A 起始包识别随机访问点，而完整 AU 在结束包产生。现先为每个 RTP 包刷新 PTS 基准，再解码，避免完整 AU 被静默丢弃。
4. **WSP 会话覆盖与退出泄漏。** 新增生命周期回归，重复 INIT 与 `doClose` 均删除对应映射并关闭客户端；临时白名单在测试结束后恢复，默认拒绝测试保持有效。
5. **DASH 无效 Source 触发 panic。** 真实 HTTP 验收日志定位到 Source 创建失败后仍继续调用空指针。`DASHSource.Init` 现在传播 Sink 注册错误，`DASHService.ServeHTTP` 对无效 Source 返回 400；回归覆盖注册失败和无效 Source，正常媒体路径不受影响。
6. **追加边界回归发现的缺陷。** 同一 RTP 多个 AAC AU 现在按 1024/960 采样帧长递增 PTS；RTSP 关闭后优先返回 EOF，不再随机返回排队媒体或错误；DASH 非法 URL 返回 400。WSP 无冒号 header 和解析失败不再 panic，host 必须是完整 IPv4，port 必须在 1–65535。对应测试位于各包的 `boundary_test.go`、`protocol_test.go` 和 `control_test.go`。
7. **SPS 解析迁移到现有 mp4ff/avc。** 在 joy5 复用评估后选择不复制其源码。`mediatype/h264.ParseSPS` 保持返回签名，改用 `avc.ParseSPSNALUnit`；修复裁剪方向、非法输入返回非零、输入切片被修改和零时间分母 panic。`sps_test.go` 覆盖已知样本、四方向裁剪、非法输入、输入不可变和除零边界，DASH 测试同时验证 1280×720、50fps 元数据。

## 4. 本机验证记录

工具链：官方 Go `1.26.12`，darwin/arm64。所有命令均在上述基线后的工作树上执行。

| 检查 | 实际结果 |
|---|---|
| `test -z "$(gofmt -l .)"` | 通过 |
| `go vet ./...` | 通过 |
| `go build ./...` | 通过 |
| `go test -timeout 60s ./...` | 通过 |
| `go test -race -timeout 120s ./...` | 通过，所有包无失败 |
| `go test -v -timeout 30s ./mediatype/h264` | SPS 已知样本、四方向裁剪、非法输入、不可变输入和除零边界均通过 |
| SPS 改造后真实媒体复验 | `E2E-MP4 PASS`、`DASH-HTTP PASS`；MPD 为 1280×720、29fps，init/segment 仍为 669/885,764 字节 |
| `go test -race -count=10 -timeout 30s ./rtspcli` | 通过 |
| `go test -race -count=3 -timeout 45s ./websocket ./rtspcli ./dash ./e2e/mp4` | 通过 |
| `govulncheck ./...` | `No vulnerabilities found` |
| 验收进程 SIGTERM | 正常结束，退出码 `0` |
| `go run ./e2e` | `metrics sources=1 sinks=1`、`E2E PASS` |
| `go run ./e2e/mp4 /tmp/sample.mp4` | 两次均输出 `published 300 video frames`、`E2E-MP4 PASS` |
| `python3 /tmp/wsa-migration-e2e/check-dash.py` | `DASH-HTTP PASS`；真实 MP4 视频 init 为 669 字节，分片为 885,764 字节；box 分别为 `ftyp+moov`、`styp+moof+mdat` |

追加边界回归前后，使用 `go test -cover ./dash ./rtspcli ./e2e/mp4 ./websocket ./wssapi` 测得语句覆盖率：

| 包 | 补充前 | 补充后 |
|---|---:|---:|
| `dash` | 69.6% | 76.8% |
| `rtspcli` | 75.9% | 81.4% |
| `e2e/mp4` | 14.9% | 22.0% |
| `websocket` | 16.6% | 17.6% |
| `wssapi` | 12.3% | 65.5% |

覆盖率用于定位未测分支，不代表网络播放、浏览器或真实 Provider 验收；`e2e/mp4` 和 `websocket` 的整体数字仍包含大量未触发的网络与播放流程。

DASH 验收使用同一 mp4ff 解封装代码的临时发布器，给订阅 250ms 建立窗口后以 5ms 帧间隔发送真实样本；实测 MPD 包含视频时间段 `t=0, d=8341`，其 init 和首个分片 URL 均返回 200。真实样本本次只发布视频，AAC init、AU、独立时间线和音频 HTTP 路径由合成媒体回归覆盖。临时发布器与 HTTP 检查脚本位于 `/tmp/wsa-migration-e2e/`，不属于仓库交付文件。

测试媒体说明：单元测试中的 MP4、AAC AU、H.264 NALU 与 RTP 包是程序生成的**合成测试数据**；端到端使用本机真实文件 `/tmp/sample.mp4`，经 RTMP 发布和 WebSocket 客户端接收。回环 RTSP server 验证协议实现，不冒充真实摄像头或外部服务验收。

## 5. 验证边界与回滚

- 尚未用真实浏览器 MSE 解码播放，不能仅凭收到 fMP4 字节认定画面、音视频同步及关闭交互全部正常。
- 尚未连接真实 RTSP 摄像头、鉴权服务或公网弱网；当前实测为 TCP、H.264/AAC 的本机回环。
- 尚未验证真实 DASH 播放器；HTTP 可下载与 MP4 box 正确不等于播放器兼容。
- WebSocket fMP4 与 RTSP 服务端仍保留自研实现，后续替换需要独立回归。

回滚应从基线 `7718e2b0a6c2fc4170ae06f194abccdd7cab3987` 恢复完整源码、测试与模块文件。仅恢复两个旧依赖版本不能恢复已删除的 SDP、RTP 和代理实现。回滚后需重新执行真实 MP4、DASH 与 RTSP 验收。
