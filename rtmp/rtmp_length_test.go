package rtmp

import (
	"net"
	"testing"
)

func TestReadChunkRejectsOversizedMessage(t *testing.T) {
	client, server := net.Pipe()
	defer client.Close()
	defer server.Close()

	rtmp := &RTMP{}
	rtmp.Init(server)

	go func() {
		// basic header: fmt 0, chunk stream id 2
		// message header (fmt 0): timestamp(3) + length(3) + type(1) + stream id(4)
		buf := []byte{
			0x02,             // fmt 0, csid 2
			0x00, 0x00, 0x00, // timestamp
			0xff, 0xff, 0xff, // message length = 0xFFFFFF (exceeds limit)
			0x08,                   // message type audio
			0x01, 0x00, 0x00, 0x00, // stream id (little endian)
		}
		_, _ = client.Write(buf)
	}()

	if _, err := rtmp.ReadChunk(); err == nil {
		t.Fatal("expected error for oversized message length, got nil")
	}
}
