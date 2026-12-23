# ADR-0002：旧媒体依赖与实验能力去留决策

## 状态

已决策（记录决定，非代码变更）。

## 背景

阶段 4 把 Go directive 与 Gorilla WebSocket 升级完成，但两个旧媒体依赖（joy4、muxer-fmp4）和实验性 RTSP client/WSP 的去留需要明确决策。本 ADR 在 ADR-0001「暂缓」基础上给出最终决定与理由。

## 决策

### 1. joy4（`github.com/nareix/joy4`）：**保留 2020 伪版本，限制在 RTSP 边界，暂不升级**

- 决定：保留当前 pinned 伪版本 `v0.0.0-20171103042016-bd41a3b90ff2`，不升级。
- 理由：
  - 上游长期不活跃，模块查询仅给出 2020 伪版本。
  - 升级会引入与当前 `rtspsrv/sdp` 的 `av.CodecType` 类型不兼容，需连带改 SDP/RTSP 链路。
  - 当前 joy4 仅用于 RTSP client/SDP 边界，主链路（RTMP→WebSocket）不依赖它。
- 后续：若做 RTSP 客户端增强，再评估替换为活跃维护的 RTSP/RTP 库，并在真实客户端验收覆盖后进行。

### 2. panda-media/muxer-fmp4：**保留当前版本，后续用 golden 收敛**

- 决定：保留当前 pinned 版本 `v0.0.0-20170927075719-c3ea7b6b8bea`，不移除、不升级。
- 理由：
  - 模块查询未给出更新版本。
  - DASH 与 WebSocket 的 fMP4 封装依赖它；直接替换有时序与兼容性风险。
- 后续：先为 DASH 建立 golden 样本，再决定 fork、替换或自研；WebSocket 与 DASH 的 fMP4 实现仅在 golden 兼容后收敛。

### 3. RTSP client / WSP 实验能力：**保持默认拒绝，留待产品决策**

- 决定：维持默认拒绝（`AllowWSPTarget` 未调用即不连接任何目标）。
- 理由：该链路实现未完成且存在 SSRF 风险；属「完成并支持」或「移除实验代码」的产品决策，非纯技术升级项。

## 影响

- 主链路（RTMP→WebSocket）不依赖 joy4 / muxer-fmp4 的升级，交付不受阻塞。
- 后续若产品决定补完 RTSP client/WSP，需重新评估 joy4 的替换与相关 ADR。

## 验证

- 本 ADR 为决策记录，无代码变更。
- 阶段 4 已实施部分（Go 1.21 + Gorilla v1.5.3）验证：`go build/vet/test/race ./...` 全通过。
