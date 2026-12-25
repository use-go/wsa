# ADR-0005：Go module 路径随仓库更名为 github.com/use-go/streamlet

## 状态

已决策并实施；2026-12-25。取代 ADR-0004 中「module 路径保持不变」的条款。同日追加布局决策：代码移回仓库根目录，公开 `go get` 已可用（见「影响与已知边界」）。

## 背景

ADR-0004 定名 streamlet 时保留旧 module 路径 `github.com/use-go/websocket-streamserver`，理由是它是 SDK 的既有公共导入契约。随后 GitHub 仓库已由 `use-go/wsa` 更名 `use-go/streamlet`，用户明确决策 module 路径一并变更。

补充事实（实测）：`websocket-streamserver` 是仓库曾用名，GitHub 至今保留 git 级重定向（`git ls-remote https://github.com/use-go/websocket-streamserver.git` 仍指向当前 master）。本次变更后，旧导入路径即使经重定向取到代码，也会因 go.mod 声明的 module 路径不一致而被 Go 工具链拒绝，旧路径自此失效。

## 决策

- `go.mod` module 改为 `github.com/use-go/streamlet`。
- 全部内部导入（74 个 Go 文件）同步替换；SDK 导入路径变为 `github.com/use-go/streamlet/sdk`。
- 现行文档（README、开发者指南、SDK 参考）同步；历史研究与迁移文档保留旧路径作为沿革。

## 影响与已知边界

- 任何直接引用旧导入路径的外部代码需要改为 `github.com/use-go/streamlet/...`；旧路径因 module 声明不一致而失效。
- **公开 `go get` 已可用**：应用户决策，代码由 `streamlet/` 子目录移回仓库根目录（仓库本身已名 streamlet，子目录不再必要），`go.mod` 位于根目录，`go get github.com/use-go/streamlet/sdk` 可直接解析。曾评估的替代方案（保留子目录导致 `streamlet/streamlet` 双层导入路径、另建独立仓库）均被排除。
- CI 恢复根目录默认工作目录；仓库内构建、测试、quickstart 命令不变。

## 验证

- `gofmt`、`go vet ./...`、`go build ./...`、`go test ./...` 通过。
- quickstart 端到端：`QUICKSTART PASS video_slice=672 bytes`。
- GitHub Actions（Ubuntu + macOS）结果见提交对应运行。
- 公开 `go get` 实测（2026-12-25，仓库外临时模块）：`go get github.com/use-go/streamlet/sdk@latest` 解析到 `v0.0.0-20261225124844-9d361397a35d`，导入 `sdk` 包编译运行成功，输出默认地址与流名。