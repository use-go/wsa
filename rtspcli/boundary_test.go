package rtspcli

import (
	"bytes"
	"errors"
	"io"
	"strings"
	"testing"
	"time"

	"github.com/bluenviron/gortsplib/v5/pkg/description"
	"github.com/bluenviron/gortsplib/v5/pkg/format"
	"github.com/pion/rtp"
)

func TestConnectRejectsInvalidURLs(t *testing.T) {
	for _, uri := range []string{
		"://bad-url",
		"http://127.0.0.1/live",
		"rtsp://127.0.0.1/live#4cif",
	} {
		t.Run(uri, func(t *testing.T) {
			client, err := Connect(uri)
			if err == nil {
				client.Close()
				t.Fatal("expected URL rejection")
			}
		})
	}
}

func TestOpenRejectsUnsupportedMedia(t *testing.T) {
	media := &description.Media{Type: description.MediaTypeAudio, Formats: []format.Format{&format.Generic{
		PayloadTyp: 0, RTPMa: "PCMU/8000", ClockRat: 8000,
	}}}
	server, _, address := startTestRTSPServer(t, media)
	defer server.Close()
	client, err := Open("rtsp://" + address + "/live")
	if client != nil {
		client.Close()
		t.Fatal("expected unsupported media to close the client")
	}
	if err == nil || !strings.Contains(err.Error(), "no supported") {
		t.Fatalf("Open error = %v, want unsupported media", err)
	}
}

func TestAACMultiAUAdvancesPTS(t *testing.T) {
	for _, test := range []struct {
		name           string
		frameLength960 bool
		step           time.Duration
	}{
		{name: "1024 samples", step: 1024 * time.Second / 44100},
		{name: "960 samples", frameLength960: true, step: 960 * time.Second / 44100},
	} {
		t.Run(test.name, func(t *testing.T) {
			server, handler, address := startTestRTSPServer(t)
			defer server.Close()
			handler.audio.Formats[0].(*format.MPEG4Audio).Config.FrameLengthFlag = test.frameLength960
			client, err := Open("rtsp://" + address + "/live")
			if err != nil {
				t.Fatal(err)
			}
			defer client.Close()
			if err := handler.stream.WritePacketRTPWithNTP(handler.audio, &rtp.Packet{
				Header: rtp.Header{
					Version: 2, PayloadType: 97, SequenceNumber: 10, Timestamp: 4410, SSRC: 2, Marker: true,
				},
				Payload: []byte{0, 32, 0, 24, 0, 24, 9, 8, 7, 6, 5, 4},
			}, time.Now()); err != nil {
				t.Fatal(err)
			}
			first, err := readTestPacket(t, client, handler, nil)
			if err != nil {
				t.Fatal(err)
			}
			second, err := readTestPacket(t, client, handler, nil)
			if err != nil {
				t.Fatal(err)
			}
			if first.PTS != 0 || second.PTS != test.step {
				t.Fatalf("multi-AU PTS = %v, %v; want 0, %v", first.PTS, second.PTS, test.step)
			}
			if !bytes.Equal(first.Data, []byte{9, 8, 7}) || !bytes.Equal(second.Data, []byte{6, 5, 4}) {
				t.Fatalf("unexpected AU payloads: %x, %x", first.Data, second.Data)
			}
		})
	}
}

func TestH264DelayedAUUsesOriginalTimestamp(t *testing.T) {
	server, handler, address := startTestRTSPServer(t)
	defer server.Close()
	client, err := Open("rtsp://" + address + "/live")
	if err != nil {
		t.Fatal(err)
	}
	defer client.Close()
	packets := []*rtp.Packet{
		{Header: rtp.Header{Version: 2, PayloadType: 96, SequenceNumber: 0, Timestamp: 9000, SSRC: 1}, Payload: []byte{0x7c, 0x85, 1, 2, 3}},
		{Header: rtp.Header{Version: 2, PayloadType: 96, SequenceNumber: 1, Timestamp: 9000, SSRC: 1}, Payload: []byte{0x7c, 0x45, 4, 5}},
		{Header: rtp.Header{Version: 2, PayloadType: 96, SequenceNumber: 2, Timestamp: 18000, SSRC: 1}, Payload: []byte{0x7c, 0x85, 6, 7, 8}},
		{Header: rtp.Header{Version: 2, PayloadType: 96, SequenceNumber: 3, Timestamp: 18000, SSRC: 1, Marker: true}, Payload: []byte{0x7c, 0x45, 9, 10}},
		{Header: rtp.Header{Version: 2, PayloadType: 96, SequenceNumber: 4, Timestamp: 27000, SSRC: 1}, Payload: []byte{0x7c, 0x85, 11, 12}},
		{Header: rtp.Header{Version: 2, PayloadType: 96, SequenceNumber: 5, Timestamp: 27000, SSRC: 1, Marker: true}, Payload: []byte{0x7c, 0x45, 13, 14}},
	}
	for _, packet := range packets {
		if err := handler.stream.WritePacketRTPWithNTP(handler.video, packet, time.Now()); err != nil {
			t.Fatal(err)
		}
	}
	first, err := readTestPacket(t, client, handler, nil)
	if err != nil {
		t.Fatal(err)
	}
	second, err := readTestPacket(t, client, handler, nil)
	if err != nil {
		t.Fatal(err)
	}
	if first.PTS != 0 || second.PTS != 100*time.Millisecond {
		t.Fatalf("delayed AU PTS = %v, %v; want 0, 100ms", first.PTS, second.PTS)
	}
	if !bytes.Equal(first.Data, []byte{0, 0, 0, 6, 0x65, 1, 2, 3, 4, 5}) {
		t.Fatalf("first AU = %x", first.Data)
	}
}

func TestReadPacketAfterCloseDiscardsPendingResults(t *testing.T) {
	for i := 0; i < 64; i++ {
		client := &SocketChannel{
			packets: make(chan Packet, 1),
			errors:  make(chan error, 1),
			done:    make(chan struct{}),
		}
		client.packets <- Packet{Type: CodecH264, Data: []byte{1}}
		client.errors <- errors.New("late callback")
		client.Close()
		if _, err := client.ReadPacket(); !errors.Is(err, io.EOF) {
			t.Fatalf("ReadPacket after Close with pending results = %v, want EOF", err)
		}
	}
}

func TestPacketQueueIsBounded(t *testing.T) {
	client := &SocketChannel{
		packets: make(chan Packet, 64),
		errors:  make(chan error, 1),
		done:    make(chan struct{}),
	}
	defer client.Close()
	for i := 0; i < 64; i++ {
		client.enqueue(Packet{Type: CodecH264})
	}
	client.enqueue(Packet{Type: CodecAAC})
	select {
	case err := <-client.errors:
		if !strings.Contains(err.Error(), "queue is full") {
			t.Fatalf("queue error = %v", err)
		}
	default:
		t.Fatal("expected a bounded queue error")
	}
	if len(client.packets) != 64 {
		t.Fatalf("queued packets = %d, want 64", len(client.packets))
	}
}

func TestAnnexBToAVCC(t *testing.T) {
	got := annexBToAVCC([][]byte{{0x65, 1, 2}, {0x41, 3}})
	want := []byte{0, 0, 0, 3, 0x65, 1, 2, 0, 0, 0, 2, 0x41, 3}
	if !bytes.Equal(got, want) {
		t.Fatalf("AVCC = %x, want %x", got, want)
	}
	if got := annexBToAVCC(nil); len(got) != 0 {
		t.Fatalf("empty AVCC = %x", got)
	}
}
