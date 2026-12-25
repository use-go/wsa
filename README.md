# open-go

本仓库的项目代码位于 [`streamlet/`](streamlet/) 目录（原 wsa / websocket-streamserver，Go 流媒体服务：RTMP 接入、WebSocket 播放、RTSP 拉流、DASH/HLS 输出）。

- 项目说明与快速入门：[streamlet/README.md](streamlet/README.md)
- 架构与迁移文档：[streamlet/docs/](streamlet/docs/)
- 开发者 SDK 与示例：[streamlet/sdk/](streamlet/sdk/)、[streamlet/examples/](streamlet/examples/)

常用命令（在 `streamlet/` 目录下执行）：

```bash
cd streamlet
go build ./...
go test ./...
go run ./streamServer examples/quickstart/config.json
```

CI 配置保留在仓库根目录 [`.github/workflows/ci.yml`](.github/workflows/ci.yml)，构建与测试的工作目录已指向 `streamlet/`。