// Package observability provides lightweight, lock-free process metrics and
// HTTP handlers for health checks and metrics scraping.
package observability

import (
	"encoding/json"
	"net/http"
	"sync/atomic"
)

// Recorder holds process-level counters, safe for concurrent use.
type Recorder struct {
	sources       int64
	sinks         int64
	droppedFrames int64
	shutdowns     int64
}

// Default is the process-wide recorder.
var Default Recorder

func (r *Recorder) AddSource(delta int64)   { atomic.AddInt64(&r.sources, delta) }
func (r *Recorder) AddSink(delta int64)     { atomic.AddInt64(&r.sinks, delta) }
func (r *Recorder) AddDropped(delta int64)  { atomic.AddInt64(&r.droppedFrames, delta) }
func (r *Recorder) AddShutdown(delta int64) { atomic.AddInt64(&r.shutdowns, delta) }

// Snapshot is a point-in-time copy of the counters.
type Snapshot struct {
	Sources       int64 `json:"sources"`
	Sinks         int64 `json:"sinks"`
	DroppedFrames int64 `json:"dropped_frames"`
	Shutdowns     int64 `json:"shutdowns"`
}

func (r *Recorder) Snapshot() Snapshot {
	return Snapshot{
		Sources:       atomic.LoadInt64(&r.sources),
		Sinks:         atomic.LoadInt64(&r.sinks),
		DroppedFrames: atomic.LoadInt64(&r.droppedFrames),
		Shutdowns:     atomic.LoadInt64(&r.shutdowns),
	}
}

// Healthz reports a simple liveness response.
func Healthz(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	_, _ = w.Write([]byte(`{"status":"ok"}`))
}

// Metrics writes the current counters as JSON.
func (r *Recorder) Metrics(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(r.Snapshot())
}

// Metrics serves the process-wide recorder.
func Metrics(w http.ResponseWriter, req *http.Request) {
	Default.Metrics(w, req)
}
