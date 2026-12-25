# ADR-0001：依赖与协议升级（阶段 4 第一批）

## 状态

- 阶段 4 已实施：Go 1.21、Gorilla WebSocket 升级。
- 2026-12-24 当前基线：Go directive 1.26，构建工具链与 CI 固定 Go 1.26.12；joy4 已升级，见 ADR-0002。
- 以下阶段 4 的暂缓项与验证结果保留为历史决策记录；joy4、muxer-fmp4 与 RTSP 客户端的当前决策见 [ADR-0003](0003-mp4ff-gortsplib-migration.md)。

## 背景

仓库长期固定在 2017 年的伪版本依赖上（`go 1.13`、Gorilla WebSocket 2017、joy4 2017、muxer-fmp4 2017）。在阶段 0-3 完成、构建与测试全绿之后，开始逐项升级依赖。原则：**每次只升级一个依赖，构建 / 单测 / race / 协议 golden 全通过后才进入下一项。**

## 决策

### 1. Go directive：`1.13` → `1.21`（已实施）

- 版本：`go 1.21`（最低要求版本）。
- 理由：启用现代标准库能力（如阶段 5 的 `log/slog`），同时不强制使用最新工具链。
- 本机已验证工具链：Go 1.27.4；CI 应固定明确补丁版本。
- 回滚：`go.mod` 单行改回 `1.13` 即可，无源码改动。

### 2. Gorilla WebSocket：`v1.2.1-0.20171210035353-cdedf21e585d` → `v1.5.3`（已实施）

- 维护状态：社区主流维护库，`v1.5.3` 为稳定发布版本。
- 许可证：BSD-2-Clause（与原版本一致）。
- 影响范围：`websocket/webSocketService.go`、`webSocketHandler.go`、`streamStructs.go` 等用到的 `Upgrader`、`Conn`、消息类型常量。
- 兼容性：所用 API（`Upgrade`、`ReadMessage`/`WriteMessage`、`BinaryMessage`/`TextMessage` 等）跨版本稳定。
- 验证：`go build/vet/test/race ./...` 全通过。
- 后续：真实浏览器 MSE 播放的 close/ping/pong、ReadLimit 行为需在端到端验收中确认。
- 回滚：`go.mod` 中该行改回 2017 伪版本。

### 3. joy4（`github.com/nareix/joy4`）：暂缓升级

- 维护状态：模块查询仅给出 2020 伪版本，上游长期不活跃。
- 已知障碍：当前 `rtspsrv/sdp` 的 `av.CodecType` 类型与 joy4 新版存在不兼容；直接升级需连带改 SDP/RTSP 代码。
- 决策：**暂不升级**。先把 joy4 的使用限制在 RTSP client 边界（`rtspcli`、`rtspsrv/sdp`），后续通过 ADR 决定「保留 2020 伪版本 / fork / 替换为维护中的库」。
- 替代成本：高（涉及 SDP、RTP、RTSP client 全链路），需在真实客户端验收覆盖后再动。

### 4. panda-media/muxer-fmp4：暂缓

- 维护状态：模块查询未给出更新版本。
- 决策：先为 DASH 建立 golden 样本，再决定保留、fork 或替换；WebSocket 与 DASH 的 fMP4 实现仅在 golden 兼容后收敛。

### 5. RTSP client / WSP 实验能力：产品决策

- 决策：属于「完成并支持」或「移除实验代码」的产品选择，非纯技术升级项；在产品决策前保持默认拒绝。

## 阶段 4 结果

- 已实施：`go 1.21` + Gorilla WebSocket `v1.5.3`，全部本地检查通过。
- 待办：joy4、muxer-fmp4、RTSP client/WSP 的后续 ADR 与决策。

## 阶段 4 验证记录

| 命令 | 结果 |
|---|---|
| `go mod tidy` | 无差异，依赖自洽 |
| `go build ./...` | 通过 |
| `go vet ./...` | 通过 |
| `go test ./...` | 通过 |
| `go test -race ./...` | 通过 |

真实客户端（OBS/FFmpeg/浏览器）与线上验收未执行。
