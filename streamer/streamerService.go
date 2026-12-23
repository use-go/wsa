package streamer

import (
	"container/list"
	"encoding/json"
	"errors"
	"sync"

	"github.com/use-go/websocket-streamserver/events/eLiveListCtrl"
	"github.com/use-go/websocket-streamserver/events/eStreamerEvent"
	"github.com/use-go/websocket-streamserver/logger"
	"github.com/use-go/websocket-streamserver/utils"
	"github.com/use-go/websocket-streamserver/wssapi"
)

const (
	streamTypeSource = "streamSource"
	streamTypeSink   = "streamSink"
)

// StreamerService for Datatranformation
type StreamerService struct {
	parent         wssapi.MsgHandler
	registry       *sourceRegistry
	mutexBlackList sync.RWMutex
	blacks         map[string]string
	mutexWhiteList sync.RWMutex
	whites         map[string]string
	blackOn        bool
	whiteOn        bool
	mutexUpStream  sync.RWMutex
	upApps         *list.List
	upAppIdx       int
}

// StreamerConfig for StreamerService
type StreamerConfig struct {
	Upstreams           []eLiveListCtrl.EveSetUpStreamApp `json:"upstreams"`
	UpstreamTimeoutSec  int                               `json:"upstreamsTimeoutSec"`
	MediaDataTimeoutSec int                               `json:"mediaDataTimeoutSec"`
}

var service *StreamerService
var serviceConfig StreamerConfig

// Init Streamer
func (streamer *StreamerService) Init(msg *wssapi.Msg) (err error) {
	streamer.registry = newSourceRegistry(streamer.pullStream)
	streamer.blacks = make(map[string]string)
	streamer.whites = make(map[string]string)
	streamer.upApps = list.New()
	service = streamer
	streamer.blackOn = false
	streamer.whiteOn = false
	if msg != nil {
		fileName := msg.Param1.(string)
		err = streamer.loadConfigFile(fileName)
	}
	if err != nil {
		streamer.badIni()
	}
	// init the upstreamer
	for _, v := range serviceConfig.Upstreams {
		streamer.InitUpstream(v)
	}
	return
}

func (streamer *StreamerService) loadConfigFile(fileName string) (err error) {
	data, err := utils.ReadFileAll(fileName)
	if err != nil {
		logger.LOGE(err.Error())
		return
	}
	err = json.Unmarshal(data, &serviceConfig)
	if err != nil {
		logger.LOGE(err.Error())
		return
	}
	return
}

// Start func
func (streamer *StreamerService) Start(msg *wssapi.Msg) (err error) {
	return
}

// Stop func
func (streamer *StreamerService) Stop(msg *wssapi.Msg) (err error) {
	return
}

// GetType : Get current Server Type to Identity which server it is
func (streamer *StreamerService) GetType() string {
	return wssapi.OBJStreamerServer
}

// HandleTask func
func (streamer *StreamerService) HandleTask(task wssapi.Task) (err error) {

	if task == nil || task.Receiver() != streamer.GetType() {
		logger.LOGE("bad stask")
		return errors.New("invalid task")
	}
	switch task.Type() {
	case eStreamerEvent.AddSource:
		taskAddsrc, ok := task.(*eStreamerEvent.EveAddSource)
		if false == ok {
			return errors.New("invalid param")
		}
		if !streamer.checkStreamAddAble(taskAddsrc.StreamName) {
			return errors.New("bad name")
		}
		taskAddsrc.SrcObj, taskAddsrc.ID, err = streamer.registry.addSource(taskAddsrc.StreamName, taskAddsrc.Producer, taskAddsrc.RemoteIp)

		return
	case eStreamerEvent.GetSource:
		taskGetSrc, ok := task.(*eStreamerEvent.EveGetSource)
		if false == ok {
			return errors.New("invalid param")
		}
		src, ok := streamer.registry.get(taskGetSrc.StreamName)
		if false == ok {
			return errors.New("not found:" + taskGetSrc.StreamName)
		}
		taskGetSrc.SrcObj = src
		taskGetSrc.HasProducer = src.HasProducer()

		logger.LOGT(taskGetSrc.StreamName)
		//id zero
		return
	case eStreamerEvent.DelSource:
		taskDelSrc, ok := task.(*eStreamerEvent.EveDelSource)
		if false == ok {
			return errors.New("invalid param")
		}
		err = streamer.registry.delSource(taskDelSrc.StreamName, taskDelSrc.ID)
		return
	case eStreamerEvent.AddSink:
		taskAddSink, ok := task.(*eStreamerEvent.EveAddSink)
		if false == ok {
			return errors.New("invalid param")
		}
		err = streamer.registry.addSink(taskAddSink)
		return
	case eStreamerEvent.DelSink:
		taskDelSink, ok := task.(*eStreamerEvent.EveDelSink)
		if false == ok {
			return errors.New("invalid param")
		}
		err = streamer.registry.delSink(taskDelSink.StreamName, taskDelSink.SinkId)
		return
	case eLiveListCtrl.EnableBlackList:
		taskEnableBlack, ok := task.(*eLiveListCtrl.EveEnableBlackList)
		if false == ok {
			return errors.New("invalid param")
		}
		err = enableBlackList(taskEnableBlack.Enable)
		return
	case eLiveListCtrl.EnableWhiteList:
		taskEnableWhite, ok := task.(*eLiveListCtrl.EveEnableWhiteList)
		if false == ok {
			return errors.New("invalid param")
		}
		err = enableWhiteList(taskEnableWhite.Enable)
	case eLiveListCtrl.SetBlackList:
		taskSetBlackList, ok := task.(*eLiveListCtrl.EveSetBlackList)
		if false == ok {
			return errors.New("invalid param")
		}
		if taskSetBlackList.Add == true {
			err = addBlackList(taskSetBlackList.Names)
		} else {
			err = delBlackList(taskSetBlackList.Names)
		}
		return
	case eLiveListCtrl.SetWhiteList:
		taskSetWhite, ok := task.(*eLiveListCtrl.EveSetWhiteList)
		if false == ok {
			return errors.New("invalid param")
		}
		if taskSetWhite.Add {
			err = addWhiteList(taskSetWhite.Names)
		} else {
			err = delWhiteList(taskSetWhite.Names)
		}
		return
	case eLiveListCtrl.GetLiveList:
		taskGetLiveList, ok := task.(*eLiveListCtrl.EveGetLiveList)
		if false == ok {
			return errors.New("invalid param")
		}
		taskGetLiveList.Lives, err = getLiveList()
		return
	case eLiveListCtrl.GetLivePlayerCount:
		taskGetLivePlayerCount, ok := task.(*eLiveListCtrl.EveGetLivePlayerCount)
		if false == ok {
			return errors.New("invalid param")
		}
		taskGetLivePlayerCount.Count, err = getPlayerCount(taskGetLivePlayerCount.LiveName)
		return
	case eLiveListCtrl.SetUpStreamApp:
		taskSetUpStream, ok := task.(*eLiveListCtrl.EveSetUpStreamApp)
		if false == ok {
			return errors.New("invalid param set upstream")
		}
		if taskSetUpStream.Add {
			err = streamer.addUpstream(taskSetUpStream)
		} else {
			err = streamer.delUpstream(taskSetUpStream)
		}
		return
	default:
		return errors.New("invalid task type:" + task.Type())
	}
	return
}

// ProcessMessage of streamer
func (streamer *StreamerService) ProcessMessage(msg *wssapi.Msg) (err error) {
	return
}
