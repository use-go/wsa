package sdk

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gorilla/websocket"
)

func TestWebSocketPlayerReadsMediaSlices(t *testing.T) {
	played := make(chan string, 1)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		conn, err := (&websocket.Upgrader{CheckOrigin: func(*http.Request) bool { return true }}).Upgrade(w, req, nil)
		if err != nil {
			return
		}
		defer conn.Close()
		_, data, err := conn.ReadMessage()
		if err != nil {
			return
		}
		var command struct {
			Name string `json:"name"`
		}
		if json.Unmarshal(data[4:], &command) == nil {
			played <- command.Name
		}
		conn.WriteMessage(websocket.BinaryMessage, testControlFrame("status", "NetStream.Play.Start"))
		conn.WriteMessage(websocket.BinaryMessage, []byte{9, 1, 2, 3})
		conn.WriteMessage(websocket.BinaryMessage, []byte{8, 4, 5})
	}))
	defer server.Close()

	player, err := NewWebSocketPlayer(WebSocketConfig{
		URL: "ws" + strings.TrimPrefix(server.URL, "http"), Stream: "sdk-test", Origin: server.URL, ReadTimeout: 2 * time.Second,
	})
	if err != nil {
		t.Fatal(err)
	}
	defer player.Close()
	if got := <-played; got != "sdk-test" {
		t.Fatalf("played stream = %q", got)
	}
	video, err := player.ReadSlice()
	if err != nil {
		t.Fatal(err)
	}
	if video.Type != MediaVideo || !bytes.Equal(video.Data, []byte{1, 2, 3}) {
		t.Fatalf("video slice = %+v", video)
	}
	audio, err := player.ReadSlice()
	if err != nil {
		t.Fatal(err)
	}
	if audio.Type != MediaAudio || !bytes.Equal(audio.Data, []byte{4, 5}) {
		t.Fatalf("audio slice = %+v", audio)
	}
}

func TestWebSocketPlayerRejectsFailedPlay(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		conn, err := (&websocket.Upgrader{CheckOrigin: func(*http.Request) bool { return true }}).Upgrade(w, req, nil)
		if err != nil {
			return
		}
		defer conn.Close()
		if _, _, err := conn.ReadMessage(); err == nil {
			conn.WriteMessage(websocket.BinaryMessage, testControlFrame("error", "NetStream.Play.Failed"))
		}
	}))
	defer server.Close()
	player, err := NewWebSocketPlayer(WebSocketConfig{
		URL: "ws" + strings.TrimPrefix(server.URL, "http"), Origin: server.URL, ReadTimeout: time.Second,
	})
	if player != nil {
		player.Close()
		t.Fatal("expected failed play to close the player")
	}
	if err == nil || !strings.Contains(err.Error(), "NetStream.Play.Failed") {
		t.Fatalf("play error = %v", err)
	}
}

func TestWebSocketPlayerRejectsInvalidConfig(t *testing.T) {
	for _, config := range []WebSocketConfig{
		{URL: "http://127.0.0.1/ws/live"},
		{URL: "://bad"},
		{URL: "ws://127.0.0.1/ws/live", ReadTimeout: -time.Second},
	} {
		if player, err := NewWebSocketPlayer(config); err == nil {
			player.Close()
			t.Fatalf("NewWebSocketPlayer(%+v) succeeded, want error", config)
		}
	}
}

func testControlFrame(level, code string) []byte {
	payload := fmt.Sprintf(`{"level":%q,"code":%q,"req":1}`, level, code)
	return append([]byte{18, 0, 0, 0}, []byte(payload)...)
}
