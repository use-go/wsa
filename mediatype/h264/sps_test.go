package h264

import (
	"bytes"
	"encoding/hex"
	"math/bits"
	"testing"
)

func TestParseSPSKnownStreams(t *testing.T) {
	for _, test := range []struct {
		name   string
		hexSPS string
		width  int
		height int
		fps    int
	}{
		{
			name:   "1280x720 50fps",
			hexSPS: "67640020accac05005bb0169e0000003002000000c9c4c000432380008647c12401cb1c31380",
			width:  1280, height: 720, fps: 50,
		},
		{
			name:   "320x180 crop bottom 30fps",
			hexSPS: "6764000dacd941419f9e10000003001000000303c0f1429960",
			width:  320, height: 180, fps: 30,
		},
	} {
		t.Run(test.name, func(t *testing.T) {
			data := decodeTestSPS(t, test.hexSPS)
			width, height, fps := ParseSPS(data)
			if width != test.width || height != test.height || fps != test.fps {
				t.Fatalf("ParseSPS = (%d, %d, %d), want (%d, %d, %d)", width, height, fps, test.width, test.height, test.fps)
			}
		})
	}
}

func TestParseSPSCroppingDirections(t *testing.T) {
	data := makeTestSPS(true, nil)
	width, height, fps := ParseSPS(data)
	if width != 1268 || height != 712 || fps != 0 {
		t.Fatalf("ParseSPS with left/right/top/bottom crops = (%d, %d, %d), want (1268, 712, 0)", width, height, fps)
	}
}

func TestParseSPSRejectsInvalidInput(t *testing.T) {
	valid := decodeTestSPS(t, "67640020accac05005bb0169e0000003002000000c9c4c000432380008647c12401cb1c31380")
	for _, test := range []struct {
		name string
		data []byte
	}{
		{name: "empty"},
		{name: "NAL header only", data: []byte{0x67}},
		{name: "wrong NAL type", data: []byte{0x65, 1, 2, 3}},
		{name: "truncated SPS", data: valid[:10]},
	} {
		t.Run(test.name, func(t *testing.T) {
			width, height, fps := ParseSPS(test.data)
			if width != 0 || height != 0 || fps != 0 {
				t.Fatalf("invalid SPS = (%d, %d, %d), want zero values", width, height, fps)
			}
		})
	}
}

func TestParseSPSDoesNotMutateInput(t *testing.T) {
	data := decodeTestSPS(t, "67640020accac05005bb0169e0000003002000000c9c4c000432380008647c12401cb1c31380")
	original := bytes.Clone(data)
	ParseSPS(data)
	if !bytes.Equal(data, original) {
		t.Fatal("ParseSPS modified its input buffer")
	}
}

func TestParseSPSZeroTimingDivisor(t *testing.T) {
	data := makeTestSPS(false, &testSPSTiming{numUnitsInTick: 0, timeScale: 1000})
	width, height, fps := ParseSPS(data)
	if width != 1280 || height != 720 || fps != 0 {
		t.Fatalf("zero timing divisor = (%d, %d, %d), want (1280, 720, 0)", width, height, fps)
	}
}

type testSPSTiming struct {
	numUnitsInTick uint32
	timeScale      uint32
}

type testBitWriter struct {
	data []byte
	cur  uint
}

func (w *testBitWriter) writeBit(value uint32) {
	if w.cur%8 == 0 {
		w.data = append(w.data, 0)
	}
	if value&1 != 0 {
		w.data[len(w.data)-1] |= byte(1 << (7 - w.cur%8))
	}
	w.cur++
}

func (w *testBitWriter) writeBits(value uint32, count uint) {
	for i := count; i > 0; i-- {
		w.writeBit(value >> (i - 1))
	}
}

func (w *testBitWriter) writeUE(value uint32) {
	encoded := value + 1
	length := uint(bits.Len32(encoded))
	w.writeBits(0, length-1)
	w.writeBits(encoded, length)
}

func makeTestSPS(crop bool, timing *testSPSTiming) []byte {
	writer := &testBitWriter{}
	writer.writeBits(0x67, 8)
	writer.writeBits(66, 8)
	writer.writeBits(0, 8)
	writer.writeBits(30, 8)
	writer.writeUE(0)
	writer.writeUE(0)
	writer.writeUE(0)
	writer.writeUE(0)
	writer.writeUE(0)
	writer.writeUE(0)
	writer.writeUE(79)
	writer.writeUE(44)
	writer.writeBit(1)
	writer.writeBit(0)
	if crop {
		writer.writeBit(1)
		writer.writeUE(2)
		writer.writeUE(4)
		writer.writeUE(1)
		writer.writeUE(3)
	} else {
		writer.writeBit(0)
	}
	if timing == nil {
		writer.writeBit(0)
	} else {
		writer.writeBit(1)
		writer.writeBit(0)
		writer.writeBit(0)
		writer.writeBit(0)
		writer.writeBit(0)
		writer.writeBit(1)
		writer.writeBits(timing.numUnitsInTick, 32)
		writer.writeBits(timing.timeScale, 32)
		writer.writeBit(0)
		writer.writeBit(0)
		writer.writeBit(0)
		writer.writeBit(0)
		writer.writeBit(0)
	}
	writer.writeBit(1)
	return escapeTestRBSP(writer.data)
}

func escapeTestRBSP(data []byte) []byte {
	result := []byte{data[0]}
	zeroCount := 0
	for _, value := range data[1:] {
		if zeroCount >= 2 && value <= 3 {
			result = append(result, 3)
			zeroCount = 0
		}
		result = append(result, value)
		if value == 0 {
			zeroCount++
		} else {
			zeroCount = 0
		}
	}
	return result
}

func decodeTestSPS(t *testing.T, value string) []byte {
	t.Helper()
	data, err := hex.DecodeString(value)
	if err != nil {
		t.Fatal(err)
	}
	return data
}
