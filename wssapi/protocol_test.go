package wssapi

import "testing"

func TestDecodeWSPCtrlMsgRejectsMalformedHeader(t *testing.T) {
	message, err := DecodeWSPCtrlMsg([]byte("WSP/1.1 INIT\r\nhost\r\n\r\n"))
	if err == nil || message != nil {
		t.Fatalf("malformed header = %#v, %v; want error", message, err)
	}
}

func TestDecodeWSPCtrlMsgPreservesWRAPPayload(t *testing.T) {
	payload := "OPTIONS rtsp://127.0.0.1/live RTSP/1.0\r\nCSeq: 1\r\n\r\n"
	message, err := DecodeWSPCtrlMsg([]byte("WSP/1.1 WRAP\r\nseq: 7\r\n\r\n" + payload))
	if err != nil {
		t.Fatal(err)
	}
	if message.MsgType != WSPWrap || message.Headers["seq"] != "7" || message.Payload != payload {
		t.Fatalf("unexpected WRAP message: %+v", message)
	}
}

func TestCheckHeaderValidation(t *testing.T) {
	for _, test := range []struct {
		name    string
		headers map[string]string
		want    bool
	}{
		{name: "valid", headers: map[string]string{"host": "127.0.0.1", "port": "554", "seq": "1"}, want: true},
		{name: "hostname", headers: map[string]string{"host": "localhost", "port": "554", "seq": "1"}},
		{name: "host suffix", headers: map[string]string{"host": "127.0.0.1.example", "port": "554", "seq": "1"}},
		{name: "out of range IP", headers: map[string]string{"host": "999.1.1.1", "port": "554", "seq": "1"}},
		{name: "missing port", headers: map[string]string{"host": "127.0.0.1", "seq": "1"}},
		{name: "zero port", headers: map[string]string{"host": "127.0.0.1", "port": "0", "seq": "1"}},
		{name: "port overflow", headers: map[string]string{"host": "127.0.0.1", "port": "65536", "seq": "1"}},
		{name: "missing sequence", headers: map[string]string{"host": "127.0.0.1", "port": "554"}},
		{name: "negative sequence", headers: map[string]string{"host": "127.0.0.1", "port": "554", "seq": "-1"}},
	} {
		t.Run(test.name, func(t *testing.T) {
			if got := CheckHeader(test.headers); got != test.want {
				t.Fatalf("CheckHeader(%v) = %v, want %v", test.headers, got, test.want)
			}
		})
	}
}

func TestBitReaderTruncatedInputAndCopy(t *testing.T) {
	reader := &BitReader{}
	reader.Init(nil)
	if got := reader.ReadBit(); got != -1 {
		t.Fatalf("ReadBit on empty input = %d, want -1", got)
	}
	if got := reader.Read32Bits(); got != 0 {
		t.Fatalf("Read32Bits on empty input = %d, want 0", got)
	}
	if got := reader.CopyBits(1); got != -1 {
		t.Fatalf("CopyBits on empty input = %d, want -1", got)
	}
	if got := reader.BitsLeft(); got != 0 {
		t.Fatalf("BitsLeft on empty input = %d, want 0", got)
	}
	input := []byte{0x80}
	reader.Init(input)
	input[0] = 0
	if got := reader.ReadBit(); got != 1 {
		t.Fatalf("ReadBit after caller mutation = %d, want copied value 1", got)
	}
	if got := reader.ReadBits(0); got != 0 {
		t.Fatalf("ReadBits(0) = %d, want 0", got)
	}
}
