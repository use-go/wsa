package dash

import (
	"bytes"
	"encoding/xml"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/use-go/websocket-streamserver/mediatype/flv"
	"github.com/use-go/websocket-streamserver/wssapi"
)

func TestSlicerRejectsInvalidConfiguration(t *testing.T) {
	header := testVideoHeader(t)
	for _, test := range []struct {
		name     string
		video    *flv.FlvTag
		cache    *FMP4Cache
		duration time.Duration
	}{
		{name: "missing AVC header", cache: NewFMP4Cache(5), duration: time.Second},
		{name: "missing cache", video: header, duration: time.Second},
		{name: "zero target duration", video: header, cache: NewFMP4Cache(5)},
	} {
		t.Run(test.name, func(t *testing.T) {
			if _, err := newMP4Slicer(test.video, nil, test.cache, test.duration); err == nil {
				t.Fatal("expected invalid configuration error")
			}
		})
	}
}

func TestSlicerRejectsInvalidTimestamps(t *testing.T) {
	slicer, err := newMP4Slicer(testVideoHeader(t), testAudioHeader(), NewFMP4Cache(5), time.Second)
	if err != nil {
		t.Fatal(err)
	}
	if err := slicer.AddH264Frame(testNALU(0x65), -1, 0); err == nil {
		t.Fatal("expected negative video DTS rejection")
	}
	if err := slicer.AddH264Frame(testNALU(0x65), 0, 0); err != nil {
		t.Fatal(err)
	}
	if err := slicer.AddH264Frame(testNALU(0x41), 0, 0); err == nil {
		t.Fatal("expected non-monotonic video DTS rejection")
	}
	if err := slicer.AddAACFrame([]byte{1}, 0); err != nil {
		t.Fatal(err)
	}
	if err := slicer.AddAACFrame([]byte{1}, 0); err == nil {
		t.Fatal("expected non-monotonic audio DTS rejection")
	}
	if err := slicer.AddAACFrame(nil, 1); err == nil {
		t.Fatal("expected empty AAC rejection")
	}
}

func TestSlicerSkipsInitialNonKeyFrame(t *testing.T) {
	cache := NewFMP4Cache(5)
	slicer, err := newMP4Slicer(testVideoHeader(t), nil, cache, 40*time.Millisecond)
	if err != nil {
		t.Fatal(err)
	}
	if err := slicer.AddH264Frame(testNALU(0x41), 0, 0); err != nil {
		t.Fatal(err)
	}
	if slicer.video != nil {
		t.Fatal("created a segment before the first keyframe")
	}
	for _, timestamp := range []int64{40, 80} {
		if err := slicer.AddH264Frame(testNALU(0x65), timestamp, 0); err != nil {
			t.Fatal(err)
		}
	}
	segment := decodeMP4(t, cacheVideoSegment(t, cache, 1))
	if got := segment.Segments[0].Fragments[0].Moof.Traf.Tfdt.BaseMediaDecodeTime(); got != 40 {
		t.Fatalf("first keyframe DTS = %d, want 40", got)
	}
}

func TestSlicerLimitsTimelineAndCacheToFiveSegments(t *testing.T) {
	cache := NewFMP4Cache(5)
	slicer, err := newMP4Slicer(testVideoHeader(t), nil, cache, 40*time.Millisecond)
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i <= 7; i++ {
		if err := slicer.AddH264Frame(testNALU(0x65), int64(i*40), 0); err != nil {
			t.Fatal(err)
		}
	}
	manifest, err := slicer.GetMPD()
	if err != nil {
		t.Fatal(err)
	}
	var doc MPD
	if err := xml.Unmarshal(manifest, &doc); err != nil {
		t.Fatal(err)
	}
	template := doc.Period[0].AdaptationSet[0].SegmentTemplate
	if len(template.SegmentTimeline.S) != 5 || template.StartNumber != "3" {
		t.Fatalf("timeline = %+v, startNumber = %s", template.SegmentTimeline, template.StartNumber)
	}
	if _, err := cache.GetVideoSegment(2); err == nil {
		t.Fatal("evicted segment is still available")
	}
	cacheVideoSegment(t, cache, 7)
}

func TestSlicerCopiesAACInput(t *testing.T) {
	cache := NewFMP4Cache(5)
	slicer, err := newMP4Slicer(testVideoHeader(t), testAudioHeader(), cache, 40*time.Millisecond)
	if err != nil {
		t.Fatal(err)
	}
	if err := slicer.AddH264Frame(testNALU(0x65), 0, 0); err != nil {
		t.Fatal(err)
	}
	payload := []byte{1, 2, 3}
	if err := slicer.AddAACFrame(payload, 0); err != nil {
		t.Fatal(err)
	}
	payload[0] = 99
	if err := slicer.AddH264Frame(testNALU(0x65), 40, 0); err != nil {
		t.Fatal(err)
	}
	segment := decodeMP4(t, cacheAudioSegment(t, cache, 1))
	if got := segment.Segments[0].Fragments[0].Mdat.Data; !bytes.Equal(got, []byte{1, 2, 3}) {
		t.Fatalf("cached AAC = %v, want original input", got)
	}
}

func TestFMP4CacheFIFOAndMissingData(t *testing.T) {
	cache := NewFMP4Cache(2)
	if _, err := cache.GetVideoHeader(); err == nil {
		t.Fatal("expected missing video header error")
	}
	if _, err := cache.GetAudioHeader(); err == nil {
		t.Fatal("expected missing audio header error")
	}
	header := []byte{1, 2}
	cache.VideoHeaderGenerated(header)
	header[0] = 9
	got, err := cache.GetVideoHeader()
	if err != nil || !bytes.Equal(got, []byte{1, 2}) {
		t.Fatalf("video header = %v, %v", got, err)
	}
	for i := int64(1); i <= 3; i++ {
		cache.VideoSegmentGenerated([]byte{byte(i)}, i, 0)
		cache.AudioSegmentGenerated([]byte{byte(i)}, i, 0)
	}
	if _, err := cache.GetVideoSegment(1); err == nil {
		t.Fatal("expected evicted video segment error")
	}
	if _, err := cache.GetAudioSegment(1); err == nil {
		t.Fatal("expected evicted audio segment error")
	}
	video, err := cache.GetVideoSegment(3)
	if err != nil || !bytes.Equal(video, []byte{3}) {
		t.Fatalf("latest video = %v, %v", video, err)
	}
	audio, err := cache.GetAudioSegment(3)
	if err != nil || !bytes.Equal(audio, []byte{3}) {
		t.Fatalf("latest audio = %v, %v", audio, err)
	}
	if _, err := cache.GetVideoSegment(99); err == nil {
		t.Fatal("expected missing video segment error")
	}
}

func TestDASHServiceRejectsMalformedURL(t *testing.T) {
	serviceConfig = DASHConfig{Route: "/DASH/"}
	service := &DASHService{}
	response := httptest.NewRecorder()
	service.ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/DASH/live/e2e/not-media", nil))
	if response.Code != http.StatusBadRequest {
		t.Fatalf("malformed URL status = %d, want 400", response.Code)
	}
}

func TestDASHSourceRejectsInvalidFLV(t *testing.T) {
	source := &DASHSource{}
	if err := source.addFlvTag(nil); err == nil {
		t.Fatal("expected nil FLV rejection")
	}
	if err := source.addFlvTag(&flv.FlvTag{TagType: flv.FlvTagAudio, Data: []byte{0xaf}}); err == nil {
		t.Fatal("expected short AAC rejection")
	}
	if err := source.addFlvTag(&flv.FlvTag{TagType: flv.FlvTagVideo, Data: []byte{0x17, 1}}); err == nil {
		t.Fatal("expected short AVC rejection")
	}
	if err := source.addFlvTag(&flv.FlvTag{TagType: flv.FlvTagVideo, Data: []byte{0x16, 1, 0, 0, 0}}); err == nil {
		t.Fatal("expected non-AVC video rejection")
	}
}

func TestDASHSourceStopIsIdempotent(t *testing.T) {
	source := &DASHSource{chSvr: make(chan bool), chValid: true}
	if err := source.Stop(nil); err != nil {
		t.Fatal(err)
	}
	if err := source.Stop(nil); err != nil {
		t.Fatal(err)
	}
	if _, ok := <-source.chSvr; ok {
		t.Fatal("source channel is still open")
	}
}

func TestDASHSourceIgnoresNonMediaMessage(t *testing.T) {
	source := &DASHSource{}
	if err := source.ProcessMessage(&wssapi.Msg{Type: "unknown"}); err != nil {
		t.Fatal(err)
	}
}
