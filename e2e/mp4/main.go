// Command e2e-mp4 demuxes a local H264 MP4 file, publishes it over RTMP to a
// running wsa server, and verifies the WebSocket player receives fMP4 media
// slices. Usage:
//
//	go run ./e2e/mp4 /tmp/sample.mp4
package main

import (
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"time"

	"github.com/gorilla/websocket"
	"github.com/nareix/joy4/av"
	"github.com/nareix/joy4/codec/h264parser"
	"github.com/nareix/joy4/format/mp4"
	"github.com/use-go/websocket-streamserver/rtmp"
)

const (
	rtmpAddr = "127.0.0.1:2935"
	wsURL    = "ws://127.0.0.1:18080/ws/live"
	app      = "live"
	stream   = "e2e"
)

func main() {
	if len(os.Args) < 2 {
		fmt.Println("usage: go run ./e2e/mp4 <sample.mp4>")
		os.Exit(2)
	}
	if err := run(os.Args[1]); err != nil {
		fmt.Println("E2E-MP4 FAIL:", err)
		os.Exit(1)
	}
	fmt.Println("E2E-MP4 PASS")
}

func run(path string) error {
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()

	demuxer := mp4.NewDemuxer(f)
	streams, err := demuxer.Streams()
	if err != nil {
		return fmt.Errorf("demux streams: %w", err)
	}
	videoIdx := -1
	var videoCodec h264parser.CodecData
	for i, s := range streams {
		if s.Type() == av.H264 {
			videoIdx = i
			videoCodec = s.(h264parser.CodecData)
			break
		}
	}
	if videoIdx < 0 {
		return fmt.Errorf("no H264 stream in %s", path)
	}

	r, err := publish()
	if err != nil {
		return fmt.Errorf("rtmp publish: %w", err)
	}
	defer r.Conn.Close()

	// send AVC decoder config first (becomes the video header on the server)
	configTag := append([]byte{0x17, 0x00, 0x00, 0x00, 0x00}, videoCodec.AVCDecoderConfRecordBytes()...)
	if err := sendVideo(r, configTag, 0); err != nil {
		return err
	}

	// stream a few seconds of real frames
	sent := 0
	for sent < 300 {
		pkt, err := demuxer.ReadPacket()
		if err == io.EOF {
			break
		}
		if err != nil {
			return fmt.Errorf("read packet: %w", err)
		}
		if int(pkt.Idx) != videoIdx {
			continue
		}
		tag := videoTagData(pkt)
		ts := uint32(pkt.Time / time.Millisecond)
		if err := sendVideo(r, tag, ts); err != nil {
			return err
		}
		sent++
	}
	fmt.Printf("published %d video frames\n", sent)

	return playAndVerify()
}

func videoTagData(pkt av.Packet) []byte {
	frameType := byte(2)
	if pkt.IsKeyFrame {
		frameType = 1
	}
	b0 := (frameType << 4) | 7 // H264
	ct := uint32(pkt.CompositionTime / time.Millisecond)
	out := []byte{b0, 0x01, byte(ct >> 16), byte(ct >> 8), byte(ct)}
	return append(out, pkt.Data...)
}

func sendVideo(r *rtmp.RTMP, tag []byte, ts uint32) error {
	pkt := &rtmp.RTMPPacket{
		ChunkStreamID:   rtmp.RTMP_channel_AV,
		Fmt:             0,
		MessageTypeID:   rtmp.RTMP_PACKET_TYPE_VIDEO,
		MessageStreamID: r.StreamID,
		Body:            tag,
		MessageLength:   uint32(len(tag)),
		TimeStamp:       ts,
	}
	return r.SendPacket(pkt, true)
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
	if _, err := conn.Write(append([]byte{3}, make([]byte, 1536)...)); err != nil {
		return err
	}
	buf := make([]byte, 1+1536+1536)
	if _, err := io.ReadFull(conn, buf); err != nil {
		return err
	}
	_, err := conn.Write(buf[1 : 1+1536])
	return err
}

func readInvoke(r *rtmp.RTMP) (*rtmp.AMF0Object, error) {
	deadline := time.Now().Add(8 * time.Second)
	for time.Now().Before(deadline) {
		pkt, err := r.ReadPacket()
		if err != nil {
			return nil, err
		}
		if pkt == nil || pkt.MessageTypeID != rtmp.RTMP_PACKET_TYPE_INVOKE {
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
	pkt := &rtmp.RTMPPacket{
		ChunkStreamID:   rtmp.RTMP_channel_AV,
		Fmt:             0,
		MessageTypeID:   rtmp.RTMP_PACKET_TYPE_INVOKE,
		MessageStreamID: r.StreamID,
	}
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

func playAndVerify() error {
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

	conn.SetReadDeadline(time.Now().Add(15 * time.Second))
	videoSlices := 0
	for {
		_, data, err := conn.ReadMessage()
		if err != nil {
			if videoSlices > 0 {
				fmt.Printf("received %d fMP4 video slices\n", videoSlices)
				return nil
			}
			return fmt.Errorf("no fMP4 media slices received: %w", err)
		}
		if len(data) >= 4 && (data[0] == 9 || data[0] == 8) {
			videoSlices++
			if videoSlices >= 2 {
				fmt.Printf("received %d fMP4 video slices\n", videoSlices)
				return nil
			}
		}
	}
}
