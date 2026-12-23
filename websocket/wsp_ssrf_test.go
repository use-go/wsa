package websocket

import "testing"

func TestInitChannelDeniesUnlistedTarget(t *testing.T) {
	h := &websocketHandler{}
	if _, err := h.initChannel(map[string]string{"host": "8.8.8.8", "port": "554"}); err == nil {
		t.Fatal("expected initChannel to refuse an unlisted WSP target")
	}
}

func TestIsWSPTargetAllowedDefaultsFalse(t *testing.T) {
	if isWSPTargetAllowed("127.0.0.1") {
		t.Fatal("expected WSP targets to be denied by default")
	}
}
