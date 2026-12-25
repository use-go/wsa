package websocket

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/gorilla/websocket"

	"github.com/use-go/websocket-streamserver/httpmux"
	"github.com/use-go/websocket-streamserver/logger"
	"github.com/use-go/websocket-streamserver/utils"
	"github.com/use-go/websocket-streamserver/wssapi"
)

// WebSocketService to handle webservice business
type WebSocketService struct {
	parent wssapi.MsgHandler
	mu     sync.Mutex
	server *http.Server
}

// WebSocketConfig to store webservice configuration information
type WebSocketConfig struct {
	Port  int    `json:"Port"`
	Route string `json:"Route"`
}

var wsService *WebSocketService
var serviceConfig WebSocketConfig
var serviceAddrWithPort string

// Init interface implemention to init current websocket
func (websockService *WebSocketService) Init(msg *wssapi.Msg) (err error) {

	if msg == nil || msg.Param1 == nil {
		logger.LOGE("init Websocket service failed,param from json file :nil")
		return errors.New("invalid param")
	}
	fileName := msg.Param1.(string)
	// Fill the serviceConfig from config file
	err = websockService.loadConfigFile(fileName)
	if err != nil {
		logger.LOGE(err.Error())
		return errors.New("load websocket config failed")
	}
	wsService = websockService
	serviceAddrWithPort = ":" + strconv.Itoa(serviceConfig.Port)
	httpmux.AddRoute(serviceAddrWithPort, serviceConfig.Route, websockService.ServeHTTP)

	return
}

// Start interface implemention
func (websockService *WebSocketService) Start(msg *wssapi.Msg) (err error) {

	serverMux, err := httpmux.GetPortServe(serviceAddrWithPort)
	if err != nil {
		logger.LOGE(err.Error())
		return errors.New("Somthing error when retrive httpMux of websocket")
	}

	websockService.mu.Lock()
	websockService.server = &http.Server{Addr: serviceAddrWithPort, Handler: serverMux}
	server := websockService.server
	websockService.mu.Unlock()

	go func() {
		for {
			err := server.ListenAndServe()
			if err != nil {
				if err == http.ErrServerClosed {
					return
				}
				logger.LOGE(err.Error())
				continue
			}
		}
	}()

	return
}

// Stop interface implemention
func (websockService *WebSocketService) Stop(msg *wssapi.Msg) (err error) {
	websockService.mu.Lock()
	server := websockService.server
	websockService.mu.Unlock()
	if server == nil {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	return server.Shutdown(ctx)
}

// GetType interface implemention
func (websockService *WebSocketService) GetType() string {
	return wssapi.OBJWebSocketServer
}

// HandleTask interface implemention
func (websockService *WebSocketService) HandleTask(task wssapi.Task) (err error) {

	// defer func() {
	// 	conn.Close()
	// 	logger.LOGD("close websocket connection :" + conn.RemoteAddr().String())
	// }()
	return
}

// ProcessMessage interface implemention
func (websockService *WebSocketService) ProcessMessage(msg *wssapi.Msg) (err error) {
	return
}

// loadConfigFile from FS to config Current Service
func (websockService *WebSocketService) loadConfigFile(fileName string) (err error) {
	data, err := utils.ReadFileAll(fileName)
	if err != nil {
		return
	}
	err = json.Unmarshal(data, &serviceConfig)
	if err != nil {
		return
	}

	return
}

func (websockService *WebSocketService) ServeHTTP(w http.ResponseWriter, req *http.Request) {
	path := req.URL.Path
	path = strings.TrimPrefix(path, serviceConfig.Route)
	path = strings.TrimPrefix(path, "/")
	path = strings.TrimSuffix(path, "/")
	//logger.LOGT(path)
	upgrader := websocket.Upgrader{
		ReadBufferSize:  1024,
		WriteBufferSize: 1024,
		CheckOrigin:     checkOrigin,
	}

	//sub Protocol Negotiation
	subProtocol := req.Header.Get("Sec-Websocket-Protocol")
	respHeader := http.Header{"Sec-Websocket-Protocol": []string{subProtocol}}

	conn, err := upgrader.Upgrade(w, req, respHeader)
	if err != nil {
		logger.LOGE("webSocket handshake failed with error " + err.Error() + " from remote :" + req.RemoteAddr)
		return
	}
	//remmber to close the websocket connetction
	// defer func() {
	// 	conn.Close()
	// 	logger.LOGD("close websocket connection :" + conn.RemoteAddr().String())
	// }()

	//new connection came here
	logger.LOGT(fmt.Sprintf("new websocket client connected: %s", conn.RemoteAddr().String()))
	go websockService.handleConn(conn, req, path)

}

func (websockService *WebSocketService) handleConn(conn *websocket.Conn, req *http.Request, path string) {
	handler := &websocketHandler{}
	msg := &wssapi.Msg{}
	msg.Param1 = conn
	msg.Param2 = path
	handler.Init(msg)
	//close the handling proc
	defer func() {
		handler.processWSMessage(nil)
	}()

	//main Handling proc
	for {
		messageType, data, err := conn.ReadMessage()
		if err != nil {
			logger.LOGE(err.Error())
			return
		}
		switch messageType {
		case websocket.TextMessage:
			//err = conn.WriteMessage(websocket.TextMessage, data)
			err = handler.ProcessWSCtrlMessage(data)
			if err != nil {
				logger.LOGI("websocket control msg error : " + err.Error() + " target :" + conn.RemoteAddr().String())
				return
			}
		case websocket.BinaryMessage:
			err = handler.processWSMessage(data)
			if err != nil {
				logger.LOGE(err.Error())
				logger.LOGE("websocket binary error in connection :" + conn.RemoteAddr().String())
				return
			}
		case websocket.CloseMessage:
			err = errors.New("websocket closed by client:" + conn.RemoteAddr().String())
			return
		case websocket.PingMessage:
			//conn.WriteMessage(websocket.PongMessage, []byte(""))
			conn.WriteMessage(websocket.PongMessage, []byte("pongMessage"))
		case websocket.PongMessage:
			//the below line can be removed
			logger.LOGD("pong message received from connection :" + conn.RemoteAddr().String())
		default:
		}
	}
}

// checkOrigin allows requests without an Origin header (non-browser clients)
// and, for browser clients, requires the Origin host to match the request Host.
func checkOrigin(req *http.Request) bool {
	origin := req.Header.Get("Origin")
	if origin == "" {
		return true
	}
	u, err := url.Parse(origin)
	if err != nil || u.Hostname() == "" {
		return false
	}
	reqHost := req.Host
	if host, _, err := net.SplitHostPort(reqHost); err == nil {
		reqHost = host
	}
	return strings.EqualFold(u.Hostname(), reqHost)
}

// SetParent handler for websocketservice
func (websockService *WebSocketService) SetParent(parent wssapi.MsgHandler) {
	websockService.parent = parent
}
