package streamer

import (
	"testing"

	"github.com/use-go/websocket-streamserver/events/eStreamerEvent"
)

type fakeAddr string

func (a fakeAddr) Network() string { return "tcp" }
func (a fakeAddr) String() string  { return string(a) }

func TestSourceRegistryLifecycle(t *testing.T) {
	r := newSourceRegistry(nil)
	producer := &fakeSinker{}

	srcIface, id, err := r.addSource("live/a", producer, fakeAddr("127.0.0.1:1935"))
	if err != nil {
		t.Fatalf("addSource: %v", err)
	}
	if srcIface == nil || id != 1 {
		t.Fatalf("unexpected addSource result src=%v id=%d", srcIface, id)
	}
	if got, ok := r.get("live/a"); !ok || got != srcIface.(*streamSource) {
		t.Fatalf("get after addSource mismatch")
	}
	if r.count() != 1 {
		t.Fatalf("count = %d, want 1", r.count())
	}

	sink := &fakeSinker{}
	if err := r.addSink(&eStreamerEvent.EveAddSink{StreamName: "live/a", SinkId: "s1", Sinker: sink}); err != nil {
		t.Fatalf("addSink: %v", err)
	}
	got, _ := r.get("live/a")
	got.mutexSink.RLock()
	n := len(got.sinks)
	got.mutexSink.RUnlock()
	if n != 1 {
		t.Fatalf("sink count = %d, want 1", n)
	}

	if err := r.delSink("live/a", "s1"); err != nil {
		t.Fatalf("delSink: %v", err)
	}
	if err := r.delSource("live/a", id); err != nil {
		t.Fatalf("delSource: %v", err)
	}
	if r.count() != 0 {
		t.Fatalf("count after delete = %d, want 0", r.count())
	}
}
