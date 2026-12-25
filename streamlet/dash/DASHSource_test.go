package dash

import (
	"testing"

	"github.com/use-go/websocket-streamserver/mediatype/flv"
	"github.com/use-go/websocket-streamserver/wssapi"
)

func TestDASHSourceInitReportsRegistrationError(t *testing.T) {
	wssapi.SetHandler(nil)
	source := &DASHSource{}
	err := source.Init(&wssapi.Msg{Param1: "live/e2e", Param2: make(chan bool, 1)})
	if err == nil {
		t.Fatal("expected sink registration error")
	}
}

func TestDASHSourceRejectsTruncatedVideo(t *testing.T) {
	source := &DASHSource{}
	if err := source.ProcessMessage(&wssapi.Msg{Type: wssapi.MsgFlvTag, Param1: testVideoHeader(t)}); err != nil {
		t.Fatal(err)
	}
	err := source.ProcessMessage(&wssapi.Msg{Type: wssapi.MsgFlvTag, Param1: &flv.FlvTag{
		TagType: flv.FlvTagVideo,
		Data:    []byte{0x17, 1, 0, 0, 0, 0, 0, 0, 2, 0x65},
	}})
	if err == nil {
		t.Fatal("expected malformed video error")
	}
}

func TestDASHSourcePreservesSignedCompositionTime(t *testing.T) {
	source := &DASHSource{}
	for _, tag := range []*flv.FlvTag{
		testVideoHeader(t),
		{TagType: flv.FlvTagVideo, Timestamp: 100, Data: append([]byte{0x17, 1, 0xff, 0xff, 0xf6}, testNALU(0x65)...)}} {
		if err := source.ProcessMessage(&wssapi.Msg{Type: wssapi.MsgFlvTag, Param1: tag}); err != nil {
			t.Fatal(err)
		}
	}
	segment := source.slicer.video.Fragments[0].Moof.Traf.Trun.Samples[0]
	if segment.CompositionTimeOffset != -10 {
		t.Fatalf("composition time = %d, want -10", segment.CompositionTimeOffset)
	}
}
