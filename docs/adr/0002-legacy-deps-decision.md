# ADR-0002：旧媒体依赖与实验能力去留决策

## 状态

已被 [ADR-0003](0003-mp4ff-gortsplib-migration.md) 取代；2026-12-24。本文保留当时的保留决策，当前依赖与实现以 ADR-0003 为准。

## 背景

阶段 4 把 Go directive 与 Gorilla WebSocket 升级完成，但两个旧媒体依赖（joy4、muxer-fmp4）和实验性 RTSP client/WSP 的去留需要明确决策。本 ADR 在 ADR-0001「暂缓」基础上给出最终决定与理由。

## 决策

### 1. joy4（`github.com/nareix/joy4`）：**升级到 2020 伪版本，限制在 RTSP 与测试边界**

- 决定：从 `v0.0.0-20171103042016-bd41a3b90ff2` 升级到 `v0.0.0-20200507095837-05a4ffbb5369`。
- 理由：
  - 模块查询确认该 2020 伪版本为当前最新版本，上游仍长期不活跃。
  - 当前代码与新版 joy4 的隔离构建和测试未复现此前记录的 `av.CodecType` 不兼容，无需修改 SDP/RTSP 源码。
  - joy4 用于 RTSP client/SDP 与 `e2e/mp4` 测试工具；主链路（RTMP→WebSocket）不依赖它。
- 后续：作者虽推荐 joy5，但 joy5 同样长期无提交且未见许可证，不作为迁移目标。RTSP 客户端增强时优先验证 gortsplib，并通过真实客户端验收。

### 2. panda-media/muxer-fmp4：**保留当前版本，后续用 golden 收敛**

- 决定：保留当前 pinned 版本 `v0.0.0-20170927075719-c3ea7b6b8bea`，不移除、不升级。
- 理由：
  - 模块查询未给出更新版本。
  - DASH 的 fMP4 切片与 MPD 依赖它；WebSocket 使用项目自身的 fMP4 代码。直接替换 DASH 封装有时间戳、分片与播放兼容性风险。
  - 上游根目录未见 LICENSE，需补充存量使用的许可证审查。
- 后续：先为 DASH 建立 H.264/AAC golden 样本与浏览器播放验收，再评估 mp4ff；许可证问题解决前不扩大使用范围。

### 3. RTSP client / WSP 实验能力：**保持默认拒绝，留待产品决策**

- 决定：维持默认拒绝（`AllowWSPTarget` 未调用即不连接任何目标）。
- 理由：该链路实现未完成且存在 SSRF 风险；属「完成并支持」或「移除实验代码」的产品决策，非纯技术升级项。

## 影响

- 主链路（RTMP→WebSocket）不依赖 joy4 / muxer-fmp4，本次升级不改变媒体协议契约。
- DASH 仍依赖 muxer-fmp4；RTSP client/WSP 若转正式能力，应单独评审 gortsplib 替代方案。

## 验证

- 阶段 4 历史验证（Go 1.21 + Gorilla v1.5.3）：`go build/vet/test/race ./...` 全通过。
- 2026-12-24 当前验证：使用官方 Go 1.26.12（darwin/arm64，SHA-256 校验）与 joy4 2020 伪版本，`gofmt`、`go vet ./...`、`go build ./...`、`go test ./...`、`go test -race ./...` 全部通过，`govulncheck ./...` 报告 `No vulnerabilities found`。
- 本机端到端验证：控制面客户端输出 `metrics sources=1 sinks=1`、`E2E PASS`；真实 H.264 MP4 样本输出 `published 300 video frames`、`received 1 fMP4 video slices`、`E2E-MP4 PASS`；SIGTERM 优雅停止退出码为 0。
- 浏览器 MSE 解码、真实 RTSP 客户端和 DASH 播放未在本轮验证。
