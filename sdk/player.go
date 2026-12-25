package sdk

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/gorilla/websocket"
)

// DefaultWebSocketURL is the quickstart WebSocket application URL.
const DefaultWebSocketURL = "ws://127.0.0.1:18080/ws/live"

// WebSocketConfig configures a WebSocket player. Empty fields select quickstart defaults.
type WebSocketConfig struct {
	URL         string
	Stream      string
	Origin      string
	ReadTimeout time.Duration
}

// MediaType identifies the payload of a WebSocket media slice.
type MediaType uint8

const (
	MediaAudio MediaType = 8
	MediaVideo MediaType = 9
)

// MediaSlice contains an fMP4 init or media segment without its type byte.
type MediaSlice struct {
	Type MediaType
	Data []byte
}

// WebSocketPlayer reads fMP4 media slices from one WebSocket stream.
type WebSocketPlayer struct {
	conn        *websocket.Conn
	readTimeout time.Duration
	closeOnce   sync.Once
	closeErr    error
}

// NewWebSocketPlayer connects and waits for NetStream.Play.Start.
func NewWebSocketPlayer(config WebSocketConfig) (*WebSocketPlayer, error) {
	config, err := normalizeWebSocketConfig(config)
	if err != nil {
		return nil, err
	}
	header := http.Header{}
	header.Set("Origin", config.Origin)
	dialer := websocket.Dialer{HandshakeTimeout: config.ReadTimeout}
	conn, _, err := dialer.Dial(config.URL, header)
	if err != nil {
		return nil, fmt.Errorf("dial WebSocket: %w", err)
	}
	player := &WebSocketPlayer{conn: conn, readTimeout: config.ReadTimeout}
	connected := false
	defer func() {
		if !connected {
			conn.Close()
		}
	}()
	command, err := json.Marshal(map[string]any{
		"name": config.Stream, "start": -2, "len": 0, "reset": 0, "req": 1,
	})
	if err != nil {
		return nil, err
	}
	message := append([]byte{18, 0, 0, 1}, command...)
	if err := conn.WriteMessage(websocket.BinaryMessage, message); err != nil {
		return nil, fmt.Errorf("send WebSocket play: %w", err)
	}
	if err := player.waitForPlayStart(); err != nil {
		return nil, err
	}
	connected = true
	return player, nil
}

func normalizeWebSocketConfig(config WebSocketConfig) (WebSocketConfig, error) {
	if config.URL == "" {
		config.URL = DefaultWebSocketURL
	}
	if config.Stream == "" {
		config.Stream = DefaultStream
	}
	if config.ReadTimeout == 0 {
		config.ReadTimeout = 10 * time.Second
	}
	if config.ReadTimeout < 0 {
		return config, errors.New("WebSocket read timeout must be positive")
	}
	u, err := url.Parse(config.URL)
	if err != nil {
		return config, fmt.Errorf("parse WebSocket URL: %w", err)
	}
	if (u.Scheme != "ws" && u.Scheme != "wss") || u.Host == "" {
		return config, errors.New("WebSocket URL must use ws:// or wss://")
	}
	if strings.Contains(config.Stream, "/") {
		return config, errors.New("invalid stream name")
	}
	if config.Origin == "" {
		if u.Scheme == "wss" {
			config.Origin = "https://" + u.Host
		} else {
			config.Origin = "http://" + u.Host
		}
	}
	return config, nil
}

func (p *WebSocketPlayer) waitForPlayStart() error {
	for {
		_, data, err := p.readMessage()
		if err != nil {
			return err
		}
		if bytes.Contains(data, []byte("NetStream.Play.Start")) {
			return nil
		}
		if bytes.Contains(data, []byte("NetStream.Play.Failed")) {
			return errors.New("WebSocket play failed: NetStream.Play.Failed")
		}
	}
}

// ReadSlice returns the next audio or video fMP4 slice.
func (p *WebSocketPlayer) ReadSlice() (MediaSlice, error) {
	for {
		_, data, err := p.readMessage()
		if err != nil {
			return MediaSlice{}, err
		}
		if len(data) == 0 {
			continue
		}
		switch MediaType(data[0]) {
		case MediaAudio, MediaVideo:
			return MediaSlice{Type: MediaType(data[0]), Data: bytes.Clone(data[1:])}, nil
		default:
			if bytes.Contains(data, []byte("NetStream.Play.Failed")) {
				return MediaSlice{}, errors.New("WebSocket play failed: NetStream.Play.Failed")
			}
		}
	}
}

func (p *WebSocketPlayer) readMessage() (int, []byte, error) {
	if p == nil || p.conn == nil {
		return 0, nil, errors.New("WebSocket player is closed")
	}
	if err := p.conn.SetReadDeadline(time.Now().Add(p.readTimeout)); err != nil {
		return 0, nil, err
	}
	messageType, data, err := p.conn.ReadMessage()
	if err != nil {
		return 0, nil, fmt.Errorf("read WebSocket slice: %w", err)
	}
	return messageType, data, nil
}

// Close closes the underlying WebSocket. It is safe to call repeatedly.
func (p *WebSocketPlayer) Close() error {
	if p == nil {
		return nil
	}
	p.closeOnce.Do(func() {
		if p.conn != nil {
			p.closeErr = p.conn.Close()
		}
	})
	return p.closeErr
}
