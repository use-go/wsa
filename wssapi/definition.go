package wssapi

import (
	"container/list"
	"errors"
	"sync"
)

// Task type of the msg
type Task interface {
	Receiver() string
	Type() string
}

// Msg type content of the websocket
type Msg struct {
	Type    string // MSG Type to handle different Event
	Version string
	Param1  interface{}
	Param2  interface{}
	Params  *list.List
}

// MsgHandler : interface for websocket msg
type MsgHandler interface {
	Init(msg *Msg) error
	Start(msg *Msg) error
	Stop(msg *Msg) error
	GetType() string
	HandleTask(task Task) error
	ProcessMessage(msg *Msg) error
	//	SetParent(parent MsgHandler)
}

var (
	handler   MsgHandler
	handlerMu sync.RWMutex
)

// SetHandler to associate the action handler for some object
func SetHandler(hdlr MsgHandler) {
	handlerMu.Lock()
	defer handlerMu.Unlock()
	handler = hdlr
}

// HandleTask to deal Task from service bus
func HandleTask(task Task) error {
	handlerMu.RLock()
	current := handler
	handlerMu.RUnlock()
	if current != nil {
		return current.HandleTask(task)
	}
	return errors.New("service process not ready")
}

// Server Type
const (
	OBJProcess         = "HostProcess"
	OBJRTMPServer      = "RTMPServer"
	OBJWebSocketServer = "WebsocketServer"
	OBJBackendServer   = "BackendServer"
	OBJStreamerServer  = "StreamerServer"
	OBJRTSPServer      = "RTSPServer"
	OBJHLSServer       = "HLSServer"
	OBJDASHServer      = `DASHServer`
)

// MSG Type to handle different Event
const (
	MsgFlvTag            = "MSG.NetStream.Type.FLVTag"
	MsgGetSourceNotify   = "MSG.NetStream.GetSource.Notify.Async"
	MsgGetSourceFailed   = "MSG.NetStream.GetSource.Failed"
	MsgSourceClosedForce = "MSG.NetStream.SourceClosed.Force"
	MsgPublishStart      = "MSG.NetStream.Publish.Start"
	MsgPublishStop       = "MSG.NetStream.Publish.Stop"
	MsgPlayStart         = "MSG.NetStream.Play.Start"
	MsgPlayStop          = "MSG.NetStream.Play.Stop"
)
