package websocket

import (
	"errors"
	"io"
	"testing"
	"time"

	gorilla "github.com/gorilla/websocket"
	"github.com/use-go/websocket-streamserver/rtspcli"
)

func TestWSPChannelLifecycle(t *testing.T) {
	wspTargetsMu.Lock()
	targetWasAllowed := allowedWSPTargets["127.0.0.1"]
	wspTargetsMu.Unlock()
	AllowWSPTarget("127.0.0.1")
	handler := &websocketHandler{conn: &gorilla.Conn{}}
	t.Cleanup(func() {
		closeWSPChannel(handler.conn)
		wspTargetsMu.Lock()
		defer wspTargetsMu.Unlock()
		if targetWasAllowed {
			allowedWSPTargets["127.0.0.1"] = true
		} else {
			delete(allowedWSPTargets, "127.0.0.1")
		}
	})
	headers := map[string]string{"host": "127.0.0.1", "port": "8554"}

	firstID, err := handler.initChannel(headers)
	if err != nil {
		t.Fatal(err)
	}
	first := registeredWSPChannel(t, handler)

	secondID, err := handler.initChannel(headers)
	if err != nil {
		t.Fatal(err)
	}
	if secondID == firstID {
		t.Fatal("reinitialization reused a channel ID")
	}
	assertWSPChannelClosed(t, first)
	second := registeredWSPChannel(t, handler)

	if err := handler.doClose(); err != nil {
		t.Fatal(err)
	}
	assertWSPChannelClosed(t, second)
	channelMu.Lock()
	defer channelMu.Unlock()
	if len(channelSession) != 0 || len(channelList) != 0 {
		t.Fatalf("sessions remain after close: %d, sockets: %d", len(channelSession), len(channelList))
	}
}

func registeredWSPChannel(t *testing.T, handler *websocketHandler) *rtspcli.SocketChannel {
	t.Helper()
	channelMu.Lock()
	defer channelMu.Unlock()
	client := channelList[handler.conn]
	if client == nil {
		t.Fatal("WebSocket has no registered RTSP client")
	}
	return client
}

func assertWSPChannelClosed(t *testing.T, client *rtspcli.SocketChannel) {
	t.Helper()
	result := make(chan error, 1)
	go func() {
		_, err := client.ReadPacket()
		result <- err
	}()
	select {
	case err := <-result:
		if !errors.Is(err, io.EOF) {
			t.Fatalf("ReadPacket after close = %v, want EOF", err)
		}
	case <-time.After(time.Second):
		t.Fatal("RTSP client was not closed")
	}
}
