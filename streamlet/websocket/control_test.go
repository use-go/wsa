package websocket

import (
	"testing"

	"github.com/use-go/websocket-streamserver/wssapi"
)

func TestProcessWSCtrlMessageRejectsMalformedInput(t *testing.T) {
	handler := &websocketHandler{}
	for _, data := range [][]byte{
		nil,
		[]byte("bad"),
		[]byte("bad\r\n\r\n"),
		[]byte("WSP/1.1 INIT\r\nhost\r\n\r\n"),
	} {
		if err := handler.ProcessWSCtrlMessage(data); err == nil {
			t.Fatalf("ProcessWSCtrlMessage(%q) returned nil error", data)
		}
	}
}

func TestProcWSPInitRejectsInvalidHeader(t *testing.T) {
	handler := &websocketHandler{}
	message := &wssapi.WSPMessage{Headers: map[string]string{
		"host": "127.0.0.1", "port": "0", "seq": "1",
	}}
	if err := handler.procWSPCInit(message); err == nil {
		t.Fatal("expected invalid WSP port rejection")
	}
}
