# 02：发布真实 H.264 MP4

## 目标

把本地 H.264 MP4 解封装为 AVC，经 RTMP 发布，再通过 WebSocket 接收真实视频的 fMP4 切片。

## 准备

- 已完成[教程 01](./01-quickstart.md)。
- 准备一个包含 H.264 视频 track 的 MP4 文件。
- 保持 quickstart 服务运行：

```bash
go run ./streamServer examples/quickstart/config.json
```

## 发布

在另一个终端执行：

```bash
go run ./e2e/mp4 /path/to/sample.mp4
```

使用真实样本的实测输出：

```text
published 300 video frames
received 1 fMP4 video slices
E2E-MP4 PASS
```

工具最多发布前 300 个视频采样，包含 decoder configuration record、DTS 和 composition offset。接收端验证 WebSocket 能取得 fMP4 视频切片。

## 代码阅读入口

`e2e/mp4/main.go` 分为三部分：

1. `readVideoTrack`：使用 mp4ff 查找 H.264 track，读取 AVC config、采样和时间戳。
2. `publish`、`sendVideo`：完成 RTMP 握手并发送 FLV AVC tag。
3. `playAndVerify`：通过 Gorilla WebSocket 播放并读取切片。

新的应用可以复用 `sdk.RTMPPublisher` 完成发布握手与采样发送，复用 `sdk.WebSocketPlayer` 接收切片；MP4 解封装逻辑可参考这个工具。

## 当前边界

- 此工具只发布 H.264 视频 track，不发布 AAC 音频。
- `E2E-MP4 PASS` 证明真实媒体字节通过主链路，不等于浏览器 MSE 已成功解码。
- 输入缺 moov、缺 H.264 track、零 timescale 或空 track 会返回错误。
- 真实浏览器播放和音视频同步需要后续独立验收。

下一步是浏览器 MSE 教程；在其实际验证完成前，先使用[开发者使用指南](../developer-guide.md)和 [SDK 参考](../sdk.md)集成自己的客户端。
