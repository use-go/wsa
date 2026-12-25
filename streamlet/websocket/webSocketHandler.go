package websocket

import (
	"container/list"
	"encoding/json"
	"fmt"
	"sync"
	"time"

	"github.com/gorilla/websocket"

	"github.com/use-go/websocket-streamserver/logger"
	"github.com/use-go/websocket-streamserver/mediatype/flv"
	"github.com/use-go/websocket-streamserver/mediatype/mp4"
	"github.com/use-go/websocket-streamserver/wssapi"
)

const (
	wsHandler = "websocketHandler"

	// maxPlayCacheSize bounds the per-player FLV cache so a slow WebSocket
	// consumer cannot grow memory without limit.
	maxPlayCacheSize = 256
)

type websocketHandler struct {
	parent       wssapi.MsgHandler
	conn         *websocket.Conn
	app          string
	streamName   string
	playName     string
	pubName      string
	clientID     string
	isPlaying    bool
	mutexPlaying sync.RWMutex
	waitPlaying  *sync.WaitGroup
	stPlay       playInfo
	isPublish    bool
	mutexPublish sync.RWMutex
	hasSink      bool
	mutexbSink   sync.RWMutex
	hasSource    bool
	mutexbSource sync.RWMutex
	source       wssapi.MsgHandler
	sourceIdx    int
	lastCmd      int
	mutexWs      sync.Mutex
}

type playInfo struct {
	cache          *list.List
	mutexCache     sync.RWMutex
	audioHeader    *flv.FlvTag
	videoHeader    *flv.FlvTag
	metadata       *flv.FlvTag
	keyFrameWrited bool
	beginTime      uint32
}

func (websockHandler *websocketHandler) Init(msg *wssapi.Msg) (err error) {
	websockHandler.conn = msg.Param1.(*websocket.Conn)
	websockHandler.app = msg.Param2.(string)
	websockHandler.waitPlaying = new(sync.WaitGroup)
	websockHandler.lastCmd = WSCClose
	return
}

func (websockHandler *websocketHandler) Start(msg *wssapi.Msg) (err error) {
	return
}

func (websockHandler *websocketHandler) Stop(msg *wssapi.Msg) (err error) {
	websockHandler.doClose()
	return
}

func (websockHandler *websocketHandler) GetType() string {
	return wsHandler
}

func (websockHandler *websocketHandler) HandleTask(task wssapi.Task) (err error) {
	return
}

func (websockHandler *websocketHandler) ProcessMessage(msg *wssapi.Msg) (err error) {
	switch msg.Type {
	case wssapi.MsgGetSourceNotify:
		websockHandler.setHasSink(true)
	case wssapi.MsgGetSourceFailed:
		websockHandler.setHasSink(false)
		websockHandler.sendWsStatus(websockHandler.conn, WSStatusError, NetStreamPlayFailed, 0)
	case wssapi.MsgFlvTag:
		tag := msg.Param1.(*flv.FlvTag)
		err = websockHandler.appendFlvTag(tag)
	case wssapi.MsgPlayStart:
		websockHandler.startPlay()
	case wssapi.MsgPlayStop:
		websockHandler.stopPlay()
		logger.LOGT("play stop message")
	case wssapi.MsgPublishStart:
	case wssapi.MsgPublishStop:
	}
	return
}

// handle the binary message
func (websockHandler *websocketHandler) processWSMessage(data []byte) (err error) {
	if nil == data || len(data) < 4 {
		websockHandler.Stop(nil)
		return
	}
	msgType := int(data[0])
	switch msgType {
	case WSPktAudio:
	case WSPktVideo:
	case WSPktControl:
		logger.LOGD("recv control data: from" + websockHandler.conn.RemoteAddr().String())
		logger.LOGD(data)
		return websockHandler.rtmpControlMsg(data[1:])
	default:
		err = fmt.Errorf("msg type %d not supported from"+websockHandler.conn.RemoteAddr().String(), msgType)
		logger.LOGW("invalid binary data from" + websockHandler.conn.RemoteAddr().String())
		return
	}
	return
}

func (websockHandler *websocketHandler) SetParent(parent wssapi.MsgHandler) {
	websockHandler.parent = parent
}

func (websockHandler *playInfo) reset() {
	websockHandler.mutexCache.Lock()
	defer websockHandler.mutexCache.Unlock()
	websockHandler.cache = list.New()
	websockHandler.audioHeader = nil
	websockHandler.videoHeader = nil
	websockHandler.metadata = nil
	websockHandler.keyFrameWrited = false
	websockHandler.beginTime = 0
}

func (websockHandler *playInfo) addInitPkts() {
	websockHandler.mutexCache.Lock()
	defer websockHandler.mutexCache.Unlock()
	if websockHandler.audioHeader != nil {
		websockHandler.cache.PushBack(websockHandler.audioHeader)
	}
	if websockHandler.videoHeader != nil {
		websockHandler.cache.PushBack(websockHandler.videoHeader)
	}
	if websockHandler.metadata != nil {
		websockHandler.cache.PushBack(websockHandler.metadata)
	}
}

func (websockHandler *websocketHandler) getPlaying() bool {
	websockHandler.mutexPlaying.RLock()
	defer websockHandler.mutexPlaying.RUnlock()
	return websockHandler.isPlaying
}

func (websockHandler *websocketHandler) setPlaying(v bool) {
	websockHandler.mutexPlaying.Lock()
	websockHandler.isPlaying = v
	websockHandler.mutexPlaying.Unlock()
}

func (websockHandler *websocketHandler) getHasSink() bool {
	websockHandler.mutexbSink.RLock()
	defer websockHandler.mutexbSink.RUnlock()
	return websockHandler.hasSink
}

func (websockHandler *websocketHandler) setHasSink(v bool) {
	websockHandler.mutexbSink.Lock()
	websockHandler.hasSink = v
	websockHandler.mutexbSink.Unlock()
}

func (websockHandler *websocketHandler) getHasSource() bool {
	websockHandler.mutexbSource.RLock()
	defer websockHandler.mutexbSource.RUnlock()
	return websockHandler.hasSource
}

func (websockHandler *websocketHandler) setHasSource(v bool) {
	websockHandler.mutexbSource.Lock()
	websockHandler.hasSource = v
	websockHandler.mutexbSource.Unlock()
}

func (websockHandler *websocketHandler) startPlay() {
	websockHandler.stPlay.reset()
	websockHandler.setPlaying(true)
	websockHandler.waitPlaying.Add(1)
	go websockHandler.threadPlay()
}

func (websockHandler *websocketHandler) threadPlay() {
	defer func() {
		websockHandler.waitPlaying.Done()
		websockHandler.stPlay.reset()
	}()
	fmp4Creater := &mp4.FMP4Creater{}
	for websockHandler.getPlaying() {
		websockHandler.stPlay.mutexCache.Lock()
		if websockHandler.stPlay.cache == nil || websockHandler.stPlay.cache.Len() == 0 {
			websockHandler.stPlay.mutexCache.Unlock()
			time.Sleep(10 * time.Millisecond)
			continue
		}
		tag := websockHandler.stPlay.cache.Front().Value.(*flv.FlvTag)
		websockHandler.stPlay.cache.Remove(websockHandler.stPlay.cache.Front())
		websockHandler.stPlay.mutexCache.Unlock()
		if WSCPause == websockHandler.lastCmd {
			continue
		}
		if tag.TagType == flv.FlvTagScriptData {
			err := websockHandler.sendWsControl(websockHandler.conn, WSCOnMetaData, tag.Data)
			if err != nil {
				logger.LOGE(err.Error())
				websockHandler.setPlaying(false)
			}
			continue
		}
		slice := fmp4Creater.AddFlvTag(tag)
		if slice != nil {
			err := websockHandler.sendFmp4Slice(slice)
			if err != nil {
				logger.LOGE(err.Error())
				websockHandler.setPlaying(false)
			}
		}
	}
}

func (websockHandler *websocketHandler) stopPlay() {
	websockHandler.setPlaying(false)
	websockHandler.waitPlaying.Wait()
	websockHandler.stPlay.reset()
	websockHandler.sendWsStatus(websockHandler.conn, WSStatusStatus, NetStreamPlayStop, 0)
}

func (websockHandler *websocketHandler) stopPublish() {
	logger.LOGE("stop publish not code")
}

func (websockHandler *websocketHandler) sendWsControl(conn *websocket.Conn, ctrlType int, data []byte) (err error) {
	websockHandler.mutexWs.Lock()
	defer websockHandler.mutexWs.Unlock()
	dataSend := make([]byte, len(data)+4)
	dataSend[0] = WSPktControl
	dataSend[1] = byte((ctrlType >> 16) & 0xff)
	dataSend[2] = byte((ctrlType >> 8) & 0xff)
	dataSend[3] = byte((ctrlType >> 0) & 0xff)
	copy(dataSend[4:], data)
	return conn.WriteMessage(websocket.BinaryMessage, dataSend)
}

func (websockHandler *websocketHandler) sendWsStatus(conn *websocket.Conn, level, code string, req int) (err error) {
	websockHandler.mutexWs.Lock()
	defer websockHandler.mutexWs.Unlock()
	st := &stResult{Level: level, Code: code, Req: req}
	dataJSON, err := json.Marshal(st)
	if err != nil {
		logger.LOGE(err.Error())
		return
	}
	dataSend := make([]byte, len(dataJSON)+4)
	dataSend[0] = WSPktControl
	dataSend[1] = 0
	dataSend[2] = 0
	dataSend[3] = 0
	copy(dataSend[4:], dataJSON)
	err = conn.WriteMessage(websocket.BinaryMessage, dataSend)
	return
}
