# 01：零修改配置跑通

## 目标

启动 streamlet，使用 Go SDK 发布一个合成 AVC 协议样本，通过 WebSocket 接收 fMP4，并检查 Source/Sink 指标。无需编辑配置或下载媒体文件。

## 启动服务

在仓库根目录执行：

```bash
go run ./streamServer examples/quickstart/config.json
```

这个命令启用 RTMP、WebSocket、Streamer 和 Backend。保留终端运行。

## 运行客户端

另开终端，在同一目录执行：

```bash
go run ./examples/quickstart
```

实测输出：

```text
QUICKSTART PASS video_slice=672 bytes (synthetic protocol sample)
```

这里的 672 字节是 init segment，证明 RTMP publish、Source/Sink、AVC 初始化头和 WebSocket fMP4 输出已连通。它是合成协议样本，不是用于展示画面的完整视频。

## 检查服务

```bash
curl http://127.0.0.1:8888/healthz
curl http://127.0.0.1:8888/metrics
```

健康检查返回 `{"status":"ok"}`。客户端播放期间，`sources` 和 `sinks` 应至少为 1。

## 代码做了什么

`examples/quickstart/main.go` 的顺序是：

1. `NewRTMPPublisher` 完成发布握手并等待 `NetStream.Publish.Start`。
2. `NewWebSocketPlayer` 注册播放并等待 `NetStream.Play.Start`。
3. `PublishAVC` 发送 decoder configuration record 和两个关键帧采样。
4. `ReadSlice` 读取视频 fMP4 切片。
5. 检查 `/metrics`，验证 Source 与 Sink 都存在。

SDK 使用说明见[开发者使用指南](../developer-guide.md)，完整类型见 [SDK 参考](../sdk.md)。

## 失败排查

- RTMP 连接失败：确认服务已启动且 2935 未被占用。
- WebSocket 失败：确认 18080 可访问、Origin 与 Host 一致。
- 播放超时：确认发送了 AVC config 和采样，并查看服务端日志。
- 端口冲突：修改 `examples/quickstart/` 中的端口配置，同时修改 SDK 默认地址。

## 下一步

[02：发布真实 H.264 MP4](./02-publish-mp4.md)。
