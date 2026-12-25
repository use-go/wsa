# 示例目录

| 示例 | 启动方式 | 验证内容 |
|---|---|---|
| `quickstart/` | `go run ./examples/quickstart` | Go SDK 发布合成 AVC 协议样本，读取 fMP4 并检查指标 |
| `../e2e/` | `go run ./e2e` | RTMP 发布、WebSocket 播放控制面和指标 |
| `../e2e/mp4/` | `go run ./e2e/mp4 /path/to/sample.mp4` | 真实 H.264 MP4 解封装、发布和 fMP4 接收 |

所有示例都依赖先启动服务。推荐直接使用：

```bash
go run ./streamServer examples/quickstart/config.json
```

quickstart 使用本机 2935、18080、8888 端口；媒体说明与排查见[教程 01](../docs/tutorials/01-quickstart.md)。
