package streamer

import (
	"errors"
	"fmt"
	"net"
	"sync"

	"github.com/use-go/websocket-streamserver/logger"
	"github.com/use-go/websocket-streamserver/mediatype/flv"
	"github.com/use-go/websocket-streamserver/observability"
	"github.com/use-go/websocket-streamserver/utils"
	"github.com/use-go/websocket-streamserver/wssapi"
)

type streamSource struct {
	parent       wssapi.MsgHandler
	addr         net.Addr
	bProducer    bool
	mutexSink    sync.RWMutex
	sinks        map[string]*streamSink
	streamName   string
	metadata     *flv.FlvTag
	audioHeader  *flv.FlvTag
	videoHeader  *flv.FlvTag
	lastKeyFrame *flv.FlvTag
	createID     int64
	mutexID      sync.RWMutex
	dataProducer wssapi.MsgHandler
}

func (source *streamSource) Init(msg *wssapi.Msg) (err error) {
	source.sinks = make(map[string]*streamSink)
	source.streamName = msg.Param1.(string)
	return
}

func (source *streamSource) Start(msg *wssapi.Msg) (err error) {
	return
}

func (source *streamSource) Stop(msg *wssapi.Msg) (err error) {
	return
}

func (source *streamSource) GetType() string {
	return streamTypeSource
}

func (source *streamSource) HandleTask(task wssapi.Task) (err error) {
	return
}

func (source *streamSource) ProcessMessage(msg *wssapi.Msg) (err error) {
	switch msg.Type {
	case wssapi.MsgFlvTag:
		tag := msg.Param1.(*flv.FlvTag)
		source.mutexSink.Lock()
		defer source.mutexSink.Unlock()
		if !source.bProducer {
			return errors.New("src may closed or invalid")
		}
		switch tag.TagType {
		case flv.FlvTagAudio:
			if source.audioHeader == nil {
				source.audioHeader = tag.Copy()
				source.audioHeader.Timestamp = 0
			}
		case flv.FlvTagVideo:
			if source.videoHeader == nil {
				source.videoHeader = tag.Copy()
				source.videoHeader.Timestamp = 0
			}
			if (tag.Data[0] >> 4) == 1 {
				source.lastKeyFrame = tag.Copy()
			}

		case flv.FlvTagScriptData:
			if source.metadata == nil {
				source.metadata = tag.Copy()
			}
		}
		for k, v := range source.sinks {
			err = v.ProcessMessage(msg)
			if err != nil {
				logger.LOGE("send msg to sink failed,delete it:" + k)
				delete(source.sinks, k)
				observability.Default.AddSink(-1)
				v.Stop(nil)
				err = nil //这不是源的锅
			}
		}
		return
	default:
		logger.LOGW(fmt.Sprintf("msg type %s not processed", msg.Type))
	}
	return
}

func (source *streamSource) HasProducer() bool {
	source.mutexSink.RLock()
	defer source.mutexSink.RUnlock()
	return source.bProducer
}

func (source *streamSource) SetProducer(status bool) (remove bool) {
	source.mutexSink.Lock()
	if status == source.bProducer {
		source.mutexSink.Unlock()
		return
	}
	source.bProducer = status
	if !source.bProducer {
		producer := source.dataProducer
		source.dataProducer = nil
		source.clearCacheLocked()
		sinks := make([]*streamSink, 0, len(source.sinks))
		for _, v := range source.sinks {
			sinks = append(sinks, v)
		}
		remove = len(source.sinks) == 0
		source.mutexSink.Unlock()

		//通知生产者
		if utils.InterfaceValid(producer) {
			logger.LOGD("force closed")
			msg := &wssapi.Msg{Type: wssapi.MsgSourceClosedForce}
			producer.ProcessMessage(msg)
		}
		//notify sinks stop
		for _, v := range sinks {
			v.Stop(nil)
		}
		return
	}
	//notify sinks start
	sinks := make([]*streamSink, 0, len(source.sinks))
	for _, v := range source.sinks {
		sinks = append(sinks, v)
	}
	source.mutexSink.Unlock()
	for _, v := range sinks {
		v.Start(nil)
	}
	return
}

func (source *streamSource) AddSink(id string, sinker wssapi.MsgHandler) (err error) {
	source.mutexSink.Lock()
	defer source.mutexSink.Unlock()
	logger.LOGT(source.streamName + " add sink:" + id)
	_, exist := source.sinks[id]
	if true == exist {
		return errors.New("sink " + id + " exist")
	}
	sink := &streamSink{}
	msg := &wssapi.Msg{}
	msg.Param1 = id
	msg.Param2 = sinker
	err = sink.Init(msg)
	if err != nil {
		logger.LOGE("sink init failed")
		return
	}

	source.sinks[id] = sink
	if source.bProducer {
		err = sink.Start(nil)
		if source.metadata != nil {
			msg.Param1 = source.metadata
			msg.Type = wssapi.MsgFlvTag
			sink.ProcessMessage(msg)
		}
		if source.audioHeader != nil {
			msg.Param1 = source.audioHeader
			msg.Type = wssapi.MsgFlvTag
			sink.ProcessMessage(msg)
		}
		if source.videoHeader != nil {
			msg.Param1 = source.videoHeader
			msg.Type = wssapi.MsgFlvTag
			sink.ProcessMessage(msg)
		}
		if source.lastKeyFrame != nil {
			msg.Param1 = source.lastKeyFrame
			msg.Type = wssapi.MsgFlvTag
			logger.LOGD("not send last keyframe")
			//			sink.ProcessMessage(msg)
		}
	}
	return
}

func (source *streamSource) clearCacheLocked() {
	logger.LOGT("clear cache")
	source.metadata = nil
	source.audioHeader = nil
	source.videoHeader = nil
	source.lastKeyFrame = nil
}

func (source *streamSource) SetParent(parent wssapi.MsgHandler) {
	source.parent = parent
}
