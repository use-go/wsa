package sdk

import (
	"bytes"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net"
	"os"
	"testing"
	"time"

	"github.com/Eyevinn/mp4ff/mp4"
	"github.com/use-go/websocket-streamserver/events/eStreamerEvent"
	"github.com/use-go/websocket-streamserver/rtmp"
	"github.com/use-go/websocket-streamserver/streamer"
	"github.com/use-go/websocket-streamserver/wssapi"
)

func TestRTMPPublisherRejectsInvalidConfig(t *testing.T) {
	for _, config := range []RTMPConfig{
		{URL: "http://127.0.0.1/live"},
		{URL: "://bad"},
		{URL: "rtmp://127.0.0.1"},
		{URL: "rtmp://user:secret@127.0.0.1/live"},
		{Stream: "bad/name"},
		{DialTimeout: -time.Second},
		{CommandTimeout: -time.Second},
	} {
		if publisher, err := NewRTMPPublisher(config); err == nil {
			publisher.Close()
			t.Fatalf("NewRTMPPublisher(%+v) succeeded, want error", config)
		}
	}
}

func TestAVCVideoTagData(t *testing.T) {
	got := avcVideoTagData(AVCSample{Data: []byte{1, 2}, CompositionTime: -10 * time.Millisecond})
	want := []byte{0x27, 1, 0xff, 0xff, 0xf6, 1, 2}
	if !bytes.Equal(got, want) {
		t.Fatalf("video tag = %x, want %x", got, want)
	}
	if got := avcVideoTagData(AVCSample{KeyFrame: true})[0]; got != 0x17 {
		t.Fatalf("keyframe marker = %x, want 0x17", got)
	}
}

func TestPublishAVCRejectsInvalidSamples(t *testing.T) {
	publisher := &RTMPPublisher{}
	config := testAVCConfig(t)
	for _, test := range []struct {
		name    string
		config  []byte
		samples []AVCSample
	}{
		{name: "missing config", samples: []AVCSample{{Data: []byte{1}}}},
		{name: "no samples", config: config},
		{name: "empty sample", config: config, samples: []AVCSample{{}}},
		{name: "negative DTS", config: config, samples: []AVCSample{{Data: []byte{1}, DTS: -1}}},
		{name: "non-monotonic DTS", config: config, samples: []AVCSample{{Data: []byte{1}, DTS: 40 * time.Millisecond}, {Data: []byte{1}}}},
	} {
		t.Run(test.name, func(t *testing.T) {
			if err := publisher.PublishAVC(test.config, test.samples); err == nil {
				t.Fatal("expected invalid AVC input error")
			}
		})
	}
}

func TestRTMPPublisherPublishesSource(t *testing.T) {
	router := &streamer.StreamerService{}
	if err := router.Init(nil); err != nil {
		t.Fatal(err)
	}
	wssapi.SetHandler(router)
	t.Cleanup(func() { wssapi.SetHandler(nil) })
	port := reserveTCPPort(t)
	configPath := writeRTMPTestConfig(t, port)
	service := &rtmp.RTMPService{}
	if err := service.Init(&wssapi.Msg{Param1: configPath}); err != nil {
		t.Fatal(err)
	}
	if err := service.Start(nil); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { service.Stop(nil) })

	publisher, err := NewRTMPPublisher(RTMPConfig{
		URL: fmt.Sprintf("rtmp://127.0.0.1:%d/live", port), Stream: "sdk-test", CommandTimeout: 3 * time.Second,
	})
	if err != nil {
		t.Fatal(err)
	}
	defer publisher.Close()
	samples := []AVCSample{
		{Data: []byte{0, 0, 0, 1, 0x65}, KeyFrame: true},
		{Data: []byte{0, 0, 0, 1, 0x65}, DTS: 40 * time.Millisecond, KeyFrame: true},
	}
	if err := publisher.PublishAVC(testAVCConfig(t), samples); err != nil {
		t.Fatal(err)
	}

	deadline := time.Now().Add(2 * time.Second)
	for {
		source := &eStreamerEvent.EveGetSource{StreamName: "live/sdk-test"}
		if err := wssapi.HandleTask(source); err == nil && source.SrcObj != nil && source.HasProducer {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("published source was not registered")
		}
		time.Sleep(5 * time.Millisecond)
	}
}

func reserveTCPPort(t *testing.T) int {
	t.Helper()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	port := listener.Addr().(*net.TCPAddr).Port
	if err := listener.Close(); err != nil {
		t.Fatal(err)
	}
	return port
}

func writeRTMPTestConfig(t *testing.T, port int) string {
	t.Helper()
	data, err := json.Marshal(map[string]any{"Port": port, "TimeoutSec": 3, "LivePath": "live"})
	if err != nil {
		t.Fatal(err)
	}
	path := t.TempDir() + "/RTMPConfig.json"
	if err := os.WriteFile(path, data, 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func testAVCConfig(t *testing.T) []byte {
	t.Helper()
	sps, err := hex.DecodeString("67640020accac05005bb0169e0000003002000000c9c4c000432380008647c12401cb1c31380")
	if err != nil {
		t.Fatal(err)
	}
	avcC, err := mp4.CreateAvcC([][]byte{sps}, [][]byte{{0x68, 0xb5, 0xdf, 0x20}}, true)
	if err != nil {
		t.Fatal(err)
	}
	var config bytes.Buffer
	if err := avcC.DecConfRec.Encode(&config); err != nil {
		t.Fatal(err)
	}
	return config.Bytes()
}
