// Command e2e-client is a standalone end-to-end client for wsa. It publishes an
// RTMP stream to a running server, plays it back over WebSocket, and checks the
// metrics endpoint. Run it against a server started with the e2e config:
//
//	go run ./e2e
package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"time"

	"github.com/gorilla/websocket"
	"github.com/use-go/websocket-streamserver/rtmp"
)

const (
	rtmpAddr   = "127.0.0.1:2935"
	wsURL      = "ws://127.0.0.1:18080/ws/live"
	metricsURL = "http://127.0.0.1:8888/metrics"
	app        = "live"
	stream     = "e2e"
)

func main() {
	if err := run(); err != nil {
		fmt.Println("E2E FAIL:", err)
		os.Exit(1)
	}
	fmt.Println("E2E PASS")
}

func run() error {
	r, err := publish()
	if err != nil {
		return fmt.Errorf("rtmp publish: %w", err)
	}
	defer r.Conn.Close()

	if err := play(); err != nil {
		return fmt.Errorf("websocket play: %w", err)
	}

	return checkMetrics()
}

func publish() (*rtmp.RTMP, error) {
	conn, err := net.DialTimeout("tcp", rtmpAddr, 5*time.Second)
	if err != nil {
		return nil, err
	}
	r := &rtmp.RTMP{}
	r.Init(conn)
	r.Link.App = app
	r.Link.Path = stream
	r.Link.TcUrl = "rtmp://" + rtmpAddr + "/" + app

	if err := handshake(conn); err != nil {
		return nil, err
	}
	if err := r.Connect(true); err != nil {
		return nil, err
	}
	if err := waitInvokeResult(r); err != nil {
		return nil, err
	}
	if err := r.CreateStream(); err != nil {
		return nil, err
	}
	streamID, err := waitStreamID(r)
	if err != nil {
		return nil, err
	}
	r.StreamID = streamID
	if err := sendPublish(r); err != nil {
		return nil, err
	}
	return r, nil
}

func handshake(conn net.Conn) error {
	c0 := []byte{3}
	c1 := make([]byte, 1536)
	if _, err := conn.Write(append(c0, c1...)); err != nil {
		return err
	}
	s0s1s2 := make([]byte, 1+1536+1536)
	if _, err := io.ReadFull(conn, s0s1s2); err != nil {
		return err
	}
	// C2 echoes S1
	if _, err := conn.Write(s0s1s2[1 : 1+1536]); err != nil {
		return err
	}
	return nil
}

// readInvoke reads packets until an INVOKE/_result arrives and returns its
// decoded AMF0 object.
func readInvoke(r *rtmp.RTMP) (*rtmp.AMF0Object, error) {
	deadline := time.Now().Add(8 * time.Second)
	for time.Now().Before(deadline) {
		pkt, err := r.ReadPacket()
		if err != nil {
			return nil, err
		}
		if pkt == nil {
			continue
		}
		if pkt.MessageTypeID != rtmp.RTMP_PACKET_TYPE_INVOKE {
			continue
		}
		obj, err := rtmp.AMF0DecodeObj(pkt.Body)
		if err != nil {
			return nil, err
		}
		if obj != nil && obj.Props.Len() > 0 {
			return obj, nil
		}
	}
	return nil, fmt.Errorf("timeout waiting for invoke result")
}

func waitInvokeResult(r *rtmp.RTMP) error {
	_, err := readInvoke(r)
	return err
}

func waitStreamID(r *rtmp.RTMP) (uint32, error) {
	obj, err := readInvoke(r)
	if err != nil {
		return 0, err
	}
	prop := obj.AMF0GetPropByIndex(3)
	if prop == nil {
		return 0, fmt.Errorf("createStream result missing stream id")
	}
	return uint32(prop.Value.NumValue), nil
}

func sendPublish(r *rtmp.RTMP) error {
	pkt := &rtmp.RTMPPacket{}
	pkt.ChunkStreamID = rtmp.RTMP_channel_AV
	pkt.Fmt = 0
	pkt.MessageTypeID = rtmp.RTMP_PACKET_TYPE_INVOKE
	pkt.MessageStreamID = r.StreamID

	encoder := &rtmp.AMF0Encoder{}
	encoder.Init()
	encoder.EncodeString("publish")
	r.NumInvokes++
	encoder.EncodeNumber(float64(r.NumInvokes))
	encoder.AppendByte(rtmp.TAMF0Null)
	encoder.EncodeString(r.Link.Path)
	encoder.EncodeString("live")

	body, err := encoder.GetData()
	if err != nil {
		return err
	}
	pkt.Body = body
	pkt.MessageLength = uint32(len(body))
	return r.SendPacket(pkt, true)
}

func play() error {
	dialer := websocket.Dialer{}
	header := http.Header{}
	header.Set("Origin", "http://127.0.0.1:18080")
	conn, _, err := dialer.Dial(wsURL, header)
	if err != nil {
		return err
	}
	defer conn.Close()

	playMsg := append([]byte{18, 0, 0, 1},
		[]byte(`{"name":"`+stream+`","start":-2,"len":0,"reset":0,"req":1}`)...)
	if err := conn.WriteMessage(websocket.BinaryMessage, playMsg); err != nil {
		return err
	}

	conn.SetReadDeadline(time.Now().Add(8 * time.Second))
	for {
		_, data, err := conn.ReadMessage()
		if err != nil {
			return err
		}
		if len(data) >= 4 && data[0] == 18 && bytes.Contains(data, []byte("NetStream.Play.Start")) {
			return nil
		}
	}
}

func checkMetrics() error {
	resp, err := http.Get(metricsURL)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	var m struct {
		Sources int64 `json:"sources"`
		Sinks   int64 `json:"sinks"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&m); err != nil {
		return err
	}
	if m.Sources < 1 || m.Sinks < 1 {
		return fmt.Errorf("metrics sources=%d sinks=%d, want >=1", m.Sources, m.Sinks)
	}
	fmt.Printf("metrics sources=%d sinks=%d\n", m.Sources, m.Sinks)
	return nil
}
