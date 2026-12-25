package rtspcli

import (
	"bytes"
	"errors"
	"io"
	"net"
	"sync"
	"testing"
	"time"

	"github.com/bluenviron/gortsplib/v5"
	"github.com/bluenviron/gortsplib/v5/pkg/base"
	"github.com/bluenviron/gortsplib/v5/pkg/description"
	"github.com/bluenviron/gortsplib/v5/pkg/format"
	"github.com/bluenviron/mediacommon/v2/pkg/codecs/mpeg4audio"
	"github.com/pion/rtp"
)

type testRTSPServer struct {
	stream    *gortsplib.ServerStream
	video     *description.Media
	audio     *description.Media
	closed    chan struct{}
	closeOnce sync.Once
	mu        sync.Mutex
	calls     []string
}

func (s *testRTSPServer) record(call string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.calls = append(s.calls, call)
}

func (s *testRTSPServer) OnDescribe(*gortsplib.ServerHandlerOnDescribeCtx) (*base.Response, *gortsplib.ServerStream, error) {
	s.record("DESCRIBE")
	return &base.Response{StatusCode: base.StatusOK}, s.stream, nil
}

func (s *testRTSPServer) OnSetup(*gortsplib.ServerHandlerOnSetupCtx) (*base.Response, *gortsplib.ServerStream, error) {
	s.record("SETUP")
	return &base.Response{StatusCode: base.StatusOK}, s.stream, nil
}

func (s *testRTSPServer) OnPlay(*gortsplib.ServerHandlerOnPlayCtx) (*base.Response, error) {
	s.record("PLAY")
	return &base.Response{StatusCode: base.StatusOK}, nil
}

func (s *testRTSPServer) OnSessionClose(*gortsplib.ServerHandlerOnSessionCloseCtx) {
	s.closeOnce.Do(func() { close(s.closed) })
}

func TestOpenReadsH264AndAACOverTCP(t *testing.T) {
	server, handler, address := startTestRTSPServer(t)
	defer server.Close()

	client, err := Open("rtsp://" + address + "/live")
	if err != nil {
		t.Fatal(err)
	}
	defer client.Close()
	decodeErrors := make(chan error, 16)
	client.client.OnDecodeError = func(err error) {
		decodeErrors <- err
	}
	if len(client.streams) != 2 {
		t.Fatalf("got %d supported streams, want 2", len(client.streams))
	}

	go func() {
		if err := sendTestPackets(handler); err != nil {
			t.Logf("send test RTP packets: %v", err)
		}
	}()
	var video, audio *Packet
	firstPTS := make(map[CodecType]time.Duration)
	lastPTS := make(map[CodecType]time.Duration)
	packetCounts := make(map[CodecType]int)
	for packetCounts[CodecH264] < 5 || packetCounts[CodecAAC] < 5 {
		packet, err := readTestPacket(t, client, handler, decodeErrors)
		if err != nil {
			t.Fatal(err)
		}
		if packet.PTS < 0 || packet.PTS > 500*time.Millisecond {
			t.Errorf("PTS = %v, want RTP-derived relative timestamp", packet.PTS)
		}
		if previous, ok := lastPTS[packet.Type]; ok && packet.PTS <= previous {
			t.Errorf("PTS for codec %d did not increase: %v -> %v", packet.Type, previous, packet.PTS)
		}
		if packetCounts[packet.Type] == 0 {
			firstPTS[packet.Type] = packet.PTS
		}
		lastPTS[packet.Type] = packet.PTS
		packetCounts[packet.Type]++
		switch packet.Type {
		case CodecH264:
			if video == nil {
				packetCopy := packet
				video = &packetCopy
			}
		case CodecAAC:
			if audio == nil {
				packetCopy := packet
				audio = &packetCopy
			}
		}
	}
	if !video.KeyFrame || !bytes.Equal(video.Data, []byte{0, 0, 0, 6, 0x65, 1, 2, 3, 4, 5}) {
		t.Errorf("unexpected H264 packet: %+v", video)
	}
	if !bytes.Equal(audio.Data, []byte{9, 8, 7}) {
		t.Errorf("unexpected AAC packet: %+v", audio)
	}
	for _, codec := range []CodecType{CodecH264, CodecAAC} {
		if elapsed := lastPTS[codec] - firstPTS[codec]; elapsed != 400*time.Millisecond {
			t.Errorf("PTS interval for codec %d = %v, want 400ms", codec, elapsed)
		}
	}
	handler.mu.Lock()
	calls := append([]string(nil), handler.calls...)
	handler.mu.Unlock()
	if len(calls) < 4 || calls[0] != "DESCRIBE" || calls[1] != "SETUP" || calls[2] != "SETUP" || calls[3] != "PLAY" {
		t.Errorf("RTSP methods = %v", calls)
	}

	if err := client.Close(); err != nil {
		t.Fatal(err)
	}
	if err := client.Close(); err != nil {
		t.Fatal(err)
	}
	select {
	case <-handler.closed:
	case <-time.After(3 * time.Second):
		t.Fatal("server session did not close")
	}
	if _, err := client.ReadPacket(); !errors.Is(err, io.EOF) {
		t.Fatalf("ReadPacket after Close = %v, want EOF", err)
	}
	if _, err := client.Forward("OPTIONS * RTSP/1.0\r\n\r\n"); err == nil {
		t.Fatal("raw forwarding must be disabled on a managed client")
	}
}

func readTestPacket(t *testing.T, client *SocketChannel, handler *testRTSPServer, decodeErrors <-chan error) (Packet, error) {
	t.Helper()
	type result struct {
		packet Packet
		err    error
	}
	results := make(chan result, 1)
	go func() {
		packet, err := client.ReadPacket()
		results <- result{packet: packet, err: err}
	}()
	select {
	case result := <-results:
		return result.packet, result.err
	case err := <-decodeErrors:
		t.Logf("RTSP decode error: %v", err)
	case <-time.After(5 * time.Second):
		t.Logf("RTSP client stats: %+v", client.client.Stats())
		t.Logf("RTSP server stats: %+v", handler.stream.Stats())
		for {
			select {
			case err := <-decodeErrors:
				t.Logf("RTSP decode error: %v", err)
			default:
				t.Fatal("timed out waiting for decoded media")
			}
		}
	}
	return Packet{}, nil
}

func startTestRTSPServer(t *testing.T, custom ...*description.Media) (*gortsplib.Server, *testRTSPServer, string) {
	t.Helper()
	video := &description.Media{Type: description.MediaTypeVideo, Formats: []format.Format{&format.H264{
		PayloadTyp: 96, PacketizationMode: 1,
		SPS: []byte{0x67, 0x64, 0, 0x20}, PPS: []byte{0x68, 0xb5, 0xdf, 0x20},
	}}}
	audio := &description.Media{Type: description.MediaTypeAudio, Formats: []format.Format{&format.MPEG4Audio{
		PayloadTyp: 97, ProfileLevelID: 1,
		Config: &mpeg4audio.AudioSpecificConfig{
			Type: mpeg4audio.ObjectTypeAACLC, SampleRate: 44100, ChannelConfig: 2,
		},
		SizeLength: 13, IndexLength: 3, IndexDeltaLength: 3,
	}}}
	medias := []*description.Media{video, audio}
	if len(custom) != 0 {
		medias = custom
		video = nil
		audio = nil
	}
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	handler := &testRTSPServer{video: video, audio: audio, closed: make(chan struct{})}
	server := &gortsplib.Server{
		Handler:              handler,
		RTSPAddress:          listener.Addr().String(),
		SenderReportPeriod:   10 * time.Millisecond,
		ReceiverReportPeriod: 10 * time.Millisecond,
		Listen: func(_, _ string) (net.Listener, error) {
			return listener, nil
		},
	}
	if err := server.Start(); err != nil {
		listener.Close()
		t.Fatal(err)
	}
	handler.stream = &gortsplib.ServerStream{
		Server: server,
		Desc:   &description.Session{Medias: medias},
	}
	if err := handler.stream.Initialize(); err != nil {
		server.Close()
		t.Fatal(err)
	}
	t.Cleanup(handler.stream.Close)
	return server, handler, listener.Addr().String()
}

func sendTestPackets(handler *testRTSPServer) error {
	for i := 0; i < 5; i++ {
		now := time.Now()
		videoSequence := uint16(i * 2)
		audioSequence := uint16(i)
		videoTimestamp := uint32(i+1) * 9000
		audioTimestamp := uint32(i+1) * 4410
		packets := []struct {
			media *description.Media
			pkt   *rtp.Packet
		}{
			{handler.video, &rtp.Packet{Header: rtp.Header{Version: 2, PayloadType: 96, SequenceNumber: videoSequence, Timestamp: videoTimestamp, SSRC: 1}, Payload: []byte{0x7c, 0x85, 1, 2, 3}}},
			{handler.video, &rtp.Packet{Header: rtp.Header{Version: 2, PayloadType: 96, SequenceNumber: videoSequence + 1, Timestamp: videoTimestamp, SSRC: 1, Marker: true}, Payload: []byte{0x7c, 0x45, 4, 5}}},
			{handler.audio, &rtp.Packet{Header: rtp.Header{Version: 2, PayloadType: 97, SequenceNumber: audioSequence, Timestamp: audioTimestamp, SSRC: 2, Marker: true}, Payload: []byte{0, 16, 0, 24, 9, 8, 7}}},
		}
		for _, item := range packets {
			if err := handler.stream.WritePacketRTPWithNTP(item.media, item.pkt, now); err != nil {
				return err
			}
		}
		time.Sleep(30 * time.Millisecond)
	}
	return nil
}
