package dash

import (
	"bytes"
	"encoding/hex"
	"encoding/xml"
	"testing"
	"time"

	"github.com/Eyevinn/mp4ff/mp4"
	"github.com/use-go/websocket-streamserver/mediatype/flv"
)

func TestSlicerGeneratesDecodableSegmentsAndConsistentMPD(t *testing.T) {
	cache := NewFMP4Cache(5)
	slicer, err := newMP4Slicer(testVideoHeader(t), testAudioHeader(), cache, 40*time.Millisecond)
	if err != nil {
		t.Fatal(err)
	}
	videoInit := decodeMP4(t, cacheVideoHeader(t, cache))
	sps := testSPS(t)
	if !bytes.Equal(videoInit.Moov.Trak.Mdia.Minf.Stbl.Stsd.AvcX.AvcC.SPSnalus[0], sps) {
		t.Error("AVC configuration does not preserve SPS")
	}
	audioInit := decodeMP4(t, cacheAudioHeader(t, cache))
	audioEntry := audioInit.Moov.Trak.Mdia.Minf.Stbl.Stsd.Mp4a
	if audioEntry.ChannelCount != 2 || audioEntry.SampleRate != 44100 {
		t.Fatalf("unexpected AAC sample entry: %+v", audioEntry)
	}
	var descriptor bytes.Buffer
	if err := audioEntry.Esds.Encode(&descriptor); err != nil {
		t.Fatal(err)
	}
	if !bytes.Contains(descriptor.Bytes(), []byte{0x12, 0x10}) {
		t.Error("AAC AudioSpecificConfig not preserved")
	}

	if err := slicer.AddH264Frame(testNALU(0x65), 0, 10); err != nil {
		t.Fatal(err)
	}
	if err := slicer.AddAACFrame([]byte{1, 2}, 0); err != nil {
		t.Fatal(err)
	}
	if err := slicer.AddH264Frame(testNALU(0x41), 40, -10); err != nil {
		t.Fatal(err)
	}
	if err := slicer.AddAACFrame([]byte{3, 4}, 23); err != nil {
		t.Fatal(err)
	}
	if err := slicer.AddH264Frame(testNALU(0x65), 80, 0); err != nil {
		t.Fatal(err)
	}

	videoSegment := decodeMP4(t, cacheVideoSegment(t, cache, 1))
	videoFragment := videoSegment.Segments[0].Fragments[0]
	if got := videoFragment.Moof.Traf.Tfdt.BaseMediaDecodeTime(); got != 0 {
		t.Errorf("video base DTS = %d", got)
	}
	if got := videoFragment.Moof.Traf.Trun.Samples; len(got) != 2 || got[0].Dur != 40 || got[1].Dur != 40 || got[0].CompositionTimeOffset != 10 || got[1].CompositionTimeOffset != -10 || !mp4.IsSyncSampleFlags(got[0].Flags) || mp4.IsSyncSampleFlags(got[1].Flags) {
		t.Errorf("unexpected video samples: %+v", got)
	}
	audioSegment := decodeMP4(t, cacheAudioSegment(t, cache, 1))
	audioFragment := audioSegment.Segments[0].Fragments[0]
	if got := audioFragment.Moof.Traf.Tfdt.BaseMediaDecodeTime(); got != 0 {
		t.Errorf("audio base DTS = %d", got)
	}
	if got := audioFragment.Moof.Traf.Trun.Samples; len(got) != 2 || got[0].Dur != 1024 || got[1].Dur != 1024 {
		t.Errorf("unexpected audio samples: %+v", got)
	}

	manifest, err := slicer.GetMPD()
	if err != nil {
		t.Fatal(err)
	}
	var doc MPD
	if err := xml.Unmarshal(manifest, &doc); err != nil {
		t.Fatal(err)
	}
	if len(doc.Period) != 1 || len(doc.Period[0].AdaptationSet) != 2 {
		t.Fatalf("MPD must have one period with audio and video: %s", manifest)
	}
	videoTemplate := doc.Period[0].AdaptationSet[0].SegmentTemplate
	if videoTemplate.Media != "video_video0_$Number$_mp4.m4s" || videoTemplate.Initialization != "video_video0_init_mp4.m4s" || videoTemplate.StartNumber != "1" {
		t.Errorf("inconsistent video template: %+v", videoTemplate)
	}
	if len(videoTemplate.SegmentTimeline.S) != 1 || videoTemplate.SegmentTimeline.S[0].T != "0" || videoTemplate.SegmentTimeline.S[0].D != "80" {
		t.Errorf("inconsistent video timeline: %+v", videoTemplate.SegmentTimeline)
	}
	representation := doc.Period[0].AdaptationSet[0].Representation[0]
	if representation.Width != "1280" || representation.Height != "720" || representation.FrameRate != "50" {
		t.Errorf("SPS metadata = %sx%s at %sfps, want 1280x720 at 50fps", representation.Width, representation.Height, representation.FrameRate)
	}
}

func TestSlicerRejectsTruncatedH264Sample(t *testing.T) {
	slicer, err := newMP4Slicer(testVideoHeader(t), nil, NewFMP4Cache(5), time.Second)
	if err != nil {
		t.Fatal(err)
	}
	if err := slicer.AddH264Frame([]byte{0, 0, 0, 2, 0x65}, 0, 0); err == nil {
		t.Fatal("expected truncated NALU error")
	}
}

func testVideoHeader(t *testing.T) *flv.FlvTag {
	t.Helper()
	avcC, err := mp4.CreateAvcC([][]byte{testSPS(t)}, [][]byte{{0x68, 0xb5, 0xdf, 0x20}}, true)
	if err != nil {
		t.Fatal(err)
	}
	var config bytes.Buffer
	if err := avcC.DecConfRec.Encode(&config); err != nil {
		t.Fatal(err)
	}
	return &flv.FlvTag{TagType: flv.FlvTagVideo, Data: append([]byte{0x17, 0, 0, 0, 0}, config.Bytes()...)}
}

func testAudioHeader() *flv.FlvTag {
	return &flv.FlvTag{TagType: flv.FlvTagAudio, Data: []byte{0xaf, 0, 0x12, 0x10}}
}

func testSPS(t *testing.T) []byte {
	t.Helper()
	sps, err := hex.DecodeString("67640020accac05005bb0169e0000003002000000c9c4c000432380008647c12401cb1c31380")
	if err != nil {
		t.Fatal(err)
	}
	return sps
}

func testNALU(kind byte) []byte {
	return []byte{0, 0, 0, 1, kind}
}

func decodeMP4(t *testing.T, data []byte) *mp4.File {
	t.Helper()
	parsed, err := mp4.DecodeFile(bytes.NewReader(data))
	if err != nil {
		t.Fatal(err)
	}
	return parsed
}

func cacheVideoHeader(t *testing.T, cache *FMP4Cache) []byte {
	t.Helper()
	data, err := cache.GetVideoHeader()
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func cacheAudioHeader(t *testing.T, cache *FMP4Cache) []byte {
	t.Helper()
	data, err := cache.GetAudioHeader()
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func cacheVideoSegment(t *testing.T, cache *FMP4Cache, id int64) []byte {
	t.Helper()
	data, err := cache.GetVideoSegment(id)
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func cacheAudioSegment(t *testing.T, cache *FMP4Cache, id int64) []byte {
	t.Helper()
	data, err := cache.GetAudioSegment(id)
	if err != nil {
		t.Fatal(err)
	}
	return data
}
