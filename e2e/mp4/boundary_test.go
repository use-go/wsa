package main

import (
	"bytes"
	"testing"
	"time"

	"github.com/Eyevinn/mp4ff/mp4"
)

func TestReadVideoTrackRejectsInvalidContainers(t *testing.T) {
	for _, test := range []struct {
		name string
		data func(*testing.T) []byte
	}{
		{name: "not MP4", data: func(*testing.T) []byte { return []byte("not an MP4") }},
		{name: "missing moov", data: func(t *testing.T) []byte {
			var buf bytes.Buffer
			if err := (&mp4.MdatBox{Data: []byte{1, 2, 3}}).Encode(&buf); err != nil {
				t.Fatal(err)
			}
			return buf.Bytes()
		}},
		{name: "missing H264 track", data: func(t *testing.T) []byte {
			var buf bytes.Buffer
			if err := mp4.CreateEmptyInit().Encode(&buf); err != nil {
				t.Fatal(err)
			}
			return buf.Bytes()
		}},
		{name: "zero timescale", data: func(t *testing.T) []byte {
			return rewriteTestMP4(t, func(file *mp4.File) {
				file.Moov.Trak.Mdia.Mdhd.Timescale = 0
			})
		}},
		{name: "empty track", data: func(t *testing.T) []byte {
			return rewriteTestMP4(t, func(file *mp4.File) {
				file.Moov.Trak.Mdia.Minf.Stbl.Stsz.SampleNumber = 0
				file.Moov.Trak.Mdia.Minf.Stbl.Stsz.SampleSize = nil
			})
		}},
	} {
		t.Run(test.name, func(t *testing.T) {
			if _, err := readVideoTrack(bytes.NewReader(test.data(t))); err == nil {
				t.Fatal("expected invalid MP4 rejection")
			}
		})
	}
}

func TestVideoTagDataPreservesFrameTypeAndSignedCompositionTime(t *testing.T) {
	tag := videoTagData(videoPacket{Data: []byte{1, 2}, CompositionTime: -10 * time.Millisecond})
	if !bytes.Equal(tag[:5], []byte{0x27, 1, 0xff, 0xff, 0xf6}) || !bytes.Equal(tag[5:], []byte{1, 2}) {
		t.Fatalf("non-keyframe FLV tag = %x", tag)
	}
	if got := videoTagData(videoPacket{IsKeyFrame: true})[0]; got != 0x17 {
		t.Fatalf("keyframe marker = %x, want 0x17", got)
	}
}

func rewriteTestMP4(t *testing.T, mutate func(*mp4.File)) []byte {
	t.Helper()
	file, err := mp4.DecodeFile(bytes.NewReader(testMP4(t)))
	if err != nil {
		t.Fatal(err)
	}
	mutate(file)
	var buf bytes.Buffer
	if err := file.Encode(&buf); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}
