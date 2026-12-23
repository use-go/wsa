package observability

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestRecorderCountersAndMetrics(t *testing.T) {
	var r Recorder
	r.AddSource(1)
	r.AddSource(2)
	r.AddSink(1)
	r.AddDropped(5)
	r.AddShutdown(1)

	snap := r.Snapshot()
	if snap.Sources != 3 || snap.Sinks != 1 || snap.DroppedFrames != 5 || snap.Shutdowns != 1 {
		t.Fatalf("unexpected snapshot: %+v", snap)
	}

	rec := httptest.NewRecorder()
	r.Metrics(rec, httptest.NewRequest(http.MethodGet, "/metrics", nil))
	body := rec.Body.String()
	for _, want := range []string{`"sources":3`, `"sinks":1`, `"dropped_frames":5`, `"shutdowns":1`} {
		if !contains(body, want) {
			t.Fatalf("expected %q in metrics body %q", want, body)
		}
	}
}

func TestHealthz(t *testing.T) {
	rec := httptest.NewRecorder()
	Healthz(rec, httptest.NewRequest(http.MethodGet, "/healthz", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d", rec.Code)
	}
	if rec.Body.String() != `{"status":"ok"}` {
		t.Fatalf("unexpected healthz body: %q", rec.Body.String())
	}
}

func contains(s, sub string) bool {
	for i := 0; i+len(sub) <= len(s); i++ {
		if s[i:i+len(sub)] == sub {
			return true
		}
	}
	return false
}
