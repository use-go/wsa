# Go SDK 参考

包路径：`github.com/use-go/streamlet/sdk`。

安装：

```bash
go get github.com/use-go/streamlet/sdk
```

当前 SDK 覆盖两个最小场景：RTMP 发布 H.264/AVC，以及 WebSocket 接收 fMP4。API 以当前仓库提交为准，后续变更应通过开发者文档和迁移记录说明。

## 默认值

| 常量 | 值 |
|---|---|
| `DefaultRTMPURL` | `rtmp://127.0.0.1:2935/live` |
| `DefaultWebSocketURL` | `ws://127.0.0.1:18080/ws/live` |
| `DefaultStream` | `demo` |
| RTMP 拨号超时 | 5 秒 |
| RTMP 命令超时 | 10 秒 |
| WebSocket 读取超时 | 10 秒 |

空 `URL`、空 `Stream` 和零超时使用默认值。负超时、非法 URL、URL 中的用户信息、query 和 fragment 会返回错误。

## RTMPPublisher

### `NewRTMPPublisher(config RTMPConfig)`

依次完成 TCP 连接、RTMP 握手、connect、createStream、publish，并等待 `NetStream.Publish.Start`。任一阶段失败都会关闭已建立的连接。

```go
type RTMPConfig struct {
    URL            string
    Stream         string
    DialTimeout    time.Duration
    CommandTimeout time.Duration
}
```

### `PublishAVC(config []byte, samples []AVCSample)`

先发送 AVC decoder configuration record，再发送每个采样。输入要求：

- config 非空，至少一个采样；
- 每个采样的 `Data` 非空，使用 AVCC 四字节长度前缀；
- DTS 非负且单调不减；
- `CompositionTime` 使用 `time.Duration`，可以为负，用于 B 帧 PTS-DTS 偏移；
- `KeyFrame` 决定 FLV 关键帧标记。

```go
type AVCSample struct {
    Data            []byte
    DTS             time.Duration
    CompositionTime time.Duration
    KeyFrame        bool
}
```

### `Close() error`

关闭底层连接，可重复调用。关闭后不能继续发布。

## WebSocketPlayer

### `NewWebSocketPlayer(config WebSocketConfig)`

完成 WebSocket 握手并发送 play 命令，等待 `NetStream.Play.Start`。`NetStream.Play.Failed` 会作为错误返回，不会静默等待到超时。

```go
type WebSocketConfig struct {
    URL         string
    Stream      string
    Origin      string
    ReadTimeout time.Duration
}
```

空 `Origin` 根据 WebSocket host 自动生成：`ws` 对应 `http`，`wss` 对应 `https`。

### `ReadSlice() (MediaSlice, error)`

返回下一个音视频切片，跳过控制消息。返回的数据不包含首字节类型标记。

```go
type MediaType uint8

const (
    MediaAudio MediaType = 8
    MediaVideo MediaType = 9
)

type MediaSlice struct {
    Type MediaType
    Data []byte
}
```

`Data` 可以是 init segment，也可以是 media segment；调用方需要按 fMP4 顺序处理，不能假定每个切片都是独立可播放文件。

### `Close() error`

关闭底层 WebSocket，可重复调用。

## 并发与错误处理

- 每个 Publisher/Player 实例由单个 goroutine 顺序使用；不要并发调用 `PublishAVC` 或 `ReadSlice`。
- 所有构造函数、读取和发送错误都应检查。
- 使用 `defer Close()` 管理连接；读取超时后应检查上游流、服务端日志和网络状态。
- SDK 的同步调用适合入门和小型客户端，不提供后台重连、自动重试、离线队列或生产级流量控制。

## 不在当前 SDK 内

AAC 发布、FLV 文件输入、RTMP 拉流、DASH/HLS 客户端、RTSP 客户端、认证、重连和浏览器 MSE 封装，需要各自独立的 API 与验证。现有命令行工具 `e2e/mp4` 可作为真实 H.264 文件发布示例。
