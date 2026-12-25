# 开发者使用指南

## 目标与适用读者

面向第一次接触 streamlet 的 Go 开发者。先使用仓库内置配置跑通 RTMP 发布和 WebSocket 播放，再修改流名称、地址和媒体输入。无需创建配置文件，也无需下载媒体样本。

## 五分钟跑通

环境要求：Go 1.26+，能够监听本机 2935、18080、8888 端口。

在仓库根目录启动服务：

```bash
go run ./streamServer examples/quickstart/config.json
```

另开一个终端，在同一目录运行：

```bash
go run ./examples/quickstart
```

成功输出：

```text
QUICKSTART PASS video_slice=672 bytes (synthetic protocol sample)
```

这个样本用于验证协议链路，不用于展示真实画面。真实 H.264 MP4 发布见[教程 02](./tutorials/02-publish-mp4.md)。

## 默认地址

| 用途 | 默认值 |
|---|---|
| RTMP 应用 | `rtmp://127.0.0.1:2935/live` |
| WebSocket 应用 | `ws://127.0.0.1:18080/ws/live` |
| 流名称 | `demo`；quickstart 使用 `quickstart` |
| 健康检查 | `http://127.0.0.1:8888/healthz` |
| 进程指标 | `http://127.0.0.1:8888/metrics` |

`examples/quickstart/config.json` 已引用同目录的 RTMP、WebSocket、Backend 和 Streamer 配置。无需启用 RTSP、HLS 或 DASH 即可理解主链路。

## 使用 Go SDK

模块路径：`github.com/use-go/websocket-streamserver/sdk`。

### 发布 AVC

```go
publisher, err := sdk.NewRTMPPublisher(sdk.RTMPConfig{Stream: "demo"})
if err != nil {
    return err
}
defer publisher.Close()

samples := []sdk.AVCSample{{
    Data:     avccAccessUnit,
    DTS:      0,
    KeyFrame: true,
}}
if err := publisher.PublishAVC(avcDecoderConfig, samples); err != nil {
    return err
}
```

`avcDecoderConfig` 是 AVCDecoderConfigurationRecord，`avccAccessUnit` 是四字节长度前缀的 H.264 数据。SDK 会发送 AVC sequence header，再发送采样。

### 接收 fMP4

```go
player, err := sdk.NewWebSocketPlayer(sdk.WebSocketConfig{Stream: "demo"})
if err != nil {
    return err
}
defer player.Close()

slice, err := player.ReadSlice()
if err != nil {
    return err
}
fmt.Printf("type=%d bytes=%d", slice.Type, len(slice.Data))
```

播放器等待 `NetStream.Play.Start`，然后读取音视频 `MediaSlice`。初始化段和媒体段都按切片返回，调用方可以进一步写入文件或交给播放器。

完整 API 和约束见 [SDK 参考](./sdk.md)。

## 修改地址和流名称

```go
publisher, err := sdk.NewRTMPPublisher(sdk.RTMPConfig{
    URL:    "rtmp://127.0.0.1:2935/live",
    Stream: "my-stream",
})
player, err := sdk.NewWebSocketPlayer(sdk.WebSocketConfig{
    URL:    "ws://127.0.0.1:18080/ws/live",
    Stream: "my-stream",
    Origin: "http://127.0.0.1:18080",
})
```

服务端的 RTMP URL 由“应用地址 + 流名称”组成；WebSocket URL 同样由“应用地址 + 流名称”组成。播放同源浏览器客户端时，Origin host 必须与请求 Host 一致。

## 常见错误

| 现象 | 处理方式 |
|---|---|
| `dial RTMP ... connection refused` | 先启动 quickstart 服务，并确认 2935 可连接 |
| WebSocket 握手 403 | 检查 `Origin` 与请求 Host；原生客户端可不带 Origin，浏览器保持同源 |
| `NetStream.Play.Failed` | 检查流名称和 Source 是否已发布 |
| 读取超时 | 确认已发送 AVC sequence header 和至少一个采样，并检查服务端日志 |
| 端口被占用 | 修改 quickstart 子配置中的端口，同时修改 SDK URL |
| 没有画面 | quickstart 是合成协议样本；改用教程 02 的真实 H.264 MP4，并单独验证浏览器 MSE |

## 当前 SDK 边界

- 发布：H.264/AVC over RTMP。
- 播放：WebSocket 上的 fMP4 音视频切片。
- 暂不提供 AAC 发布、FLV 文件解析、RTMP 拉流、DASH/HLS 客户端或 RTSP 客户端 SDK。
- `RTMPPublisher` 和 `WebSocketPlayer` 都应由单个 goroutine 顺序调用，Close 可幂等调用。
- quickstart 的 Backend 账号仅用于本机演示；生产部署应使用独立配置和凭据。

## 下一步

按[教程系列](./tutorials/README.md)继续：真实 MP4 发布 → 浏览器 MSE → 生产配置与协议边界。
