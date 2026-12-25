# ADR-0004：项目定名 streamlet

## 状态

已决策；2026-12-25。品牌与文档已切换，仓库目录与站点路径同步迁移。

## 背景

项目长期以 wsa（websocket-streamserver）为名。该名称描述的是早期实现形态（WebSocket 流服务器），存在三个问题：

- 缩写无含义，新开发者无法从名字推断用途，不利于被发现和记忆。
- 名称绑定单一协议（WebSocket），而系统实际覆盖 RTMP 接入、RTSP 拉流、DASH/HLS 分发。
- 与产品定位不符：系统的核心动作是「RTMP in. Browser out.」的协议桥接与轻量分发，而非通用 WebSocket 服务。

## 决策

定名 **streamlet**（英文原意：小溪流），全部小写。

理由：

- 表意诚实：轻量、单进程、零配置起步，与「简单流媒体服务器」的实际体量名实相符，避免 Server 之名超出当前能力（无转码、录制、集群）。
- 查重干净：2026-12-25 GitHub 检索无流媒体领域同名项目（最大同名仓库 ★10，为桌面应用/博客，领域不同）。
- 不锁死未来：AI 运维、内容智能等旁路扩展与「小溪」定位兼容。
- 中英文开发者发音、拼写友好，适合作目录名、包名与域名。

### 候选与排除

| 候选 | 排除原因 |
|---|---|
| streambridge | 表意准确，但 GitHub 存在同领域同名项目（suoten/streambridge，RTSP/RTMP → WebSocket 网关），直接混淆 |
| gostream | ★174 的 Go Java Streams 移植库占用，Go 生态内混淆 |
| brook / rill | 分别被 ★15k 网络工具、★3k BI 工具与 ★1.9k Go 并发库占用 |
| streamkit / streamgate | 可用备选，但「工具包」「网关」气质偏离轻量服务器定位 |

### 不变的契约

- ~~Go module 路径 `github.com/use-go/websocket-streamserver` **保持不变**~~：已被 [ADR-0005](./0005-module-path.md) 取代（2026-12-25 用户决策，module 路径随仓库一并更名）。
- 历史文档（架构研究、迁移记录、ADR-0001~0003）中的 wsa 名称保留，作为历史沿革证据。

## 影响

- 仓库目录：`streambridge/` → `streamlet/`（open-go 仓库内）；根 README 与 CI `working-directory` 同步。
- 现行文档（README、架构介绍、开发者指南、教程）品牌切换为 streamlet，并保留「前身 wsa」沿革说明。
- arch.wiki 站点：文档与研究板块的项目路径由 `/docs/wsa/`、`/research/wsa/` 迁至 `/docs/streamlet/`、`/research/streamlet/`，旧路径保留别名。
- 二进制构建示例由 `go build -o wsa` 改为 `go build -o streamlet`；入口目录 `streamServer/` 与配置文件名不变。

## 验证

- 改名后 `go build ./...`、`go vet ./...`、`go test ./...` 通过；quickstart 端到端冒烟 `QUICKSTART PASS`。
- 站点生产构建与旧路径别名重定向验收（见站点仓库提交记录）。