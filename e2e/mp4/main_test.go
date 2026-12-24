package main

import (
	"bytes"
	"encoding/hex"
	"testing"
	"time"

	"github.com/Eyevinn/mp4ff/mp4"
)

func TestReadVideoTrackPreservesSamplesAndTimestamps(t *testing.T) {
	data := testMP4(t)
	track, err := readVideoTrack(bytes.NewReader(data))
	if err != nil {
		t.Fatal(err)
	}
	if len(track.Samples) != 2 {
		t.Fatalf("got %d samples, want 2", len(track.Samples))
	}
	if !track.Samples[0].IsKeyFrame || track.Samples[1].IsKeyFrame {
		t.Fatalf("unexpected keyframe flags: %+v", track.Samples)
	}
	if got := track.Samples[1].Time; got != 40*time.Millisecond {
		t.Errorf("second DTS = %v, want 40ms", got)
	}
	if got := track.Samples[0].CompositionTime; got != -10*time.Millisecond {
		t.Errorf("first composition time = %v, want -10ms", got)
	}
	if !bytes.Equal(track.Samples[0].Data, []byte{0, 0, 0, 1, 0x65}) {
		t.Errorf("first sample = %x", track.Samples[0].Data)
	}
	if len(track.Config) == 0 {
		t.Fatal("missing AVC decoder configuration")
	}
}

func testMP4(t *testing.T) []byte {
	t.Helper()
	sps, err := hex.DecodeString("67640020accac05005bb0169e0000003002000000c9c4c000432380008647c12401cb1c31380")
	if err != nil {
		t.Fatal(err)
	}
	pps, err := hex.DecodeString("68b5df20")
	if err != nil {
		t.Fatal(err)
	}
	init := mp4.CreateEmptyInit()
	trak := init.AddEmptyTrack(1000, "video", "und")
	if err := trak.SetAVCDescriptor("avc1", [][]byte{sps}, [][]byte{pps}, true); err != nil {
		t.Fatal(err)
	}
	stbl := trak.Mdia.Minf.Stbl
	stbl.Stts.SampleCount = []uint32{2}
	stbl.Stts.SampleTimeDelta = []uint32{40}
	stbl.Stsz.SampleNumber = 2
	stbl.Stsz.SampleSize = []uint32{5, 6}
	stbl.Stss = &mp4.StssBox{SampleNumber: []uint32{1}}
	stbl.AddChild(stbl.Stss)
	stbl.Ctts = &mp4.CttsBox{Version: 1, EndSampleNr: []uint32{0, 1, 2}, SampleOffset: []int32{-10, -10}}
	stbl.AddChild(stbl.Ctts)
	if err := stbl.Stsc.AddEntry(1, 2, 1); err != nil {
		t.Fatal(err)
	}
	var measure bytes.Buffer
	if err := init.Encode(&measure); err != nil {
		t.Fatal(err)
	}
	stbl.Stco.ChunkOffset = []uint32{uint32(measure.Len()) + 8}
	measure.Reset()
	if err := init.Encode(&measure); err != nil {
		t.Fatal(err)
	}
	stbl.Stco.ChunkOffset[0] = uint32(measure.Len()) + 8
	var buf bytes.Buffer
	if err := init.Encode(&buf); err != nil {
		t.Fatal(err)
	}
	payload := []byte{0, 0, 0, 1, 0x65, 0, 0, 0, 2, 0x41, 0x42}
	if err := (&mp4.MdatBox{Data: payload}).Encode(&buf); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}
