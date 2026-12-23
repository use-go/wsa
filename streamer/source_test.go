package streamer

import (
	"fmt"
	"sync"
	"testing"
	"time"

	"github.com/use-go/websocket-streamserver/mediatype/flv"
	"github.com/use-go/websocket-streamserver/wssapi"
)

type fakeSinker struct {
	tags []*flv.FlvTag
}

func (f *fakeSinker) Init(msg *wssapi.Msg) error        { return nil }
func (f *fakeSinker) Start(msg *wssapi.Msg) error       { return nil }
func (f *fakeSinker) Stop(msg *wssapi.Msg) error        { return nil }
func (f *fakeSinker) GetType() string                   { return "fakeSinker" }
func (f *fakeSinker) HandleTask(task wssapi.Task) error { return nil }
func (f *fakeSinker) ProcessMessage(msg *wssapi.Msg) error {
	if msg.Type == wssapi.MsgFlvTag {
		f.tags = append(f.tags, msg.Param1.(*flv.FlvTag))
	}
	return nil
}

// TestSourceForwardsFlvTagToSink characterizes the core RTMP -> WebSocket data
// plane: a published FLV tag flows from the source to every registered sink.
func TestSourceForwardsFlvTagToSink(t *testing.T) {
	src := &streamSource{}
	if err := src.Init(&wssapi.Msg{Param1: "live/test"}); err != nil {
		t.Fatalf("init source: %v", err)
	}
	src.SetProducer(true)

	sink := &fakeSinker{}
	if err := src.AddSink("sink-1", sink); err != nil {
		t.Fatalf("add sink: %v", err)
	}

	video := &flv.FlvTag{TagType: flv.FlvTagVideo, Timestamp: 1000, Data: []byte{0x17, 0x00, 0x00, 0x00}}
	if err := src.ProcessMessage(&wssapi.Msg{Type: wssapi.MsgFlvTag, Param1: video}); err != nil {
		t.Fatalf("process flv tag: %v", err)
	}

	if len(sink.tags) != 1 {
		t.Fatalf("expected 1 delivered tag, got %d", len(sink.tags))
	}
	if got := sink.tags[0].TagType; got != flv.FlvTagVideo {
		t.Fatalf("expected video tag, got type %d", got)
	}
}

type errorSinker struct{}

func (f *errorSinker) Init(msg *wssapi.Msg) error        { return nil }
func (f *errorSinker) Start(msg *wssapi.Msg) error       { return nil }
func (f *errorSinker) Stop(msg *wssapi.Msg) error        { return nil }
func (f *errorSinker) GetType() string                   { return "errorSinker" }
func (f *errorSinker) HandleTask(task wssapi.Task) error { return nil }
func (f *errorSinker) ProcessMessage(msg *wssapi.Msg) error {
	return fmt.Errorf("sink failure")
}

// TestSourceConcurrentForwardingAndSinkRemoval exercises concurrent map
// mutation (sink removal on error) against concurrent sink registration. It is
// intended to run under -race.
func TestSourceConcurrentForwardingAndSinkRemoval(t *testing.T) {
	src := &streamSource{}
	if err := src.Init(&wssapi.Msg{Param1: "live/race"}); err != nil {
		t.Fatalf("init source: %v", err)
	}
	src.SetProducer(true)

	stop := make(chan struct{})
	var wg sync.WaitGroup

	wg.Add(1)
	go func() {
		defer wg.Done()
		for {
			select {
			case <-stop:
				return
			default:
			}
			_ = src.ProcessMessage(&wssapi.Msg{
				Type:   wssapi.MsgFlvTag,
				Param1: &flv.FlvTag{TagType: flv.FlvTagVideo, Data: []byte{0x17, 0x00}},
			})
		}
	}()

	wg.Add(1)
	go func() {
		defer wg.Done()
		for i := 0; i < 200; i++ {
			_ = src.AddSink(fmt.Sprintf("sink-%d", i), &errorSinker{})
		}
	}()

	time.Sleep(100 * time.Millisecond)
	close(stop)
	wg.Wait()
}
