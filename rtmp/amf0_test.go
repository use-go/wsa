package rtmp

import "testing"

func TestAMF0DecodeMalformedDoesNotPanic(t *testing.T) {
	if _, err := AMF0DecodeInt24(nil); err == nil {
		t.Fatal("expected error for empty int24")
	}
	if _, err := AMF0DecodeInt24([]byte{0x01}); err == nil {
		t.Fatal("expected error for short int24")
	}
	if _, err := AMF0DecodeBoolean(nil); err == nil {
		t.Fatal("expected error for empty boolean")
	}
	if _, err := AMF0DecodeString([]byte{0x00}); err == nil {
		t.Fatal("expected error for short string")
	}
	if _, err := AMFDecodeLongString([]byte{0x00, 0x00}); err == nil {
		t.Fatal("expected error for short long string")
	}

	// A single boolean marker with no value used to panic with an index out of
	// range; it must now return an error instead.
	if _, err := AMF0DecodeObj([]byte{0x01}); err == nil {
		t.Fatal("expected error for truncated amf0 object")
	}
}
