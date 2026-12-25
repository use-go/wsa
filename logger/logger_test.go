package logger

import (
	"bytes"
	"strings"
	"sync"
	"testing"
	"time"
)

type syncBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *syncBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

func (b *syncBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

func TestLogLevelGatingAndOutput(t *testing.T) {
	var buf syncBuffer
	SetOutput(&buf)
	OutputInCmd(false)
	SetLogLevel(LOG_LEVEL_INFO)
	SetFlags(0)

	LOGD("debug-hidden")
	LOGI("info-visible")

	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if strings.Contains(buf.String(), "info-visible") {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}

	out := buf.String()
	if !strings.Contains(out, "info-visible") {
		t.Fatalf("expected info-visible in log output: %q", out)
	}
	if strings.Contains(out, "debug-hidden") {
		t.Fatalf("expected debug-hidden to be gated out: %q", out)
	}
}
