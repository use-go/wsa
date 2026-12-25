package streamer

import (
	"errors"
	"net"
	"strconv"
	"strings"
	"sync"

	"github.com/use-go/websocket-streamserver/events/eStreamerEvent"
	"github.com/use-go/websocket-streamserver/logger"
	"github.com/use-go/websocket-streamserver/observability"
	"github.com/use-go/websocket-streamserver/wssapi"
)

// sourceRegistry owns the source table and is the single place that reads or
// writes it. StreamerService depends on this collaborator instead of touching
// a shared map directly.
type sourceRegistry struct {
	mu      sync.Mutex
	sources map[string]*streamSource

	// onMissing is invoked when addSink targets a stream without a live source,
	// so the service can asynchronously pull an upstream stream.
	onMissing func(app, streamName, sinkID string, sinker wssapi.MsgHandler)
}

func newSourceRegistry(onMissing func(app, streamName, sinkID string, sinker wssapi.MsgHandler)) *sourceRegistry {
	return &sourceRegistry{
		sources:   make(map[string]*streamSource),
		onMissing: onMissing,
	}
}

func (r *sourceRegistry) addSource(path string, producer wssapi.MsgHandler, addr net.Addr) (src wssapi.MsgHandler, id int64, err error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	logger.LOGT("add source:" + path)
	oldSrc, exist := r.sources[path]
	if !exist {
		oldSrc = &streamSource{}
		msg := &wssapi.Msg{}
		msg.Param1 = path
		oldSrc.Init(msg)
		oldSrc.SetProducer(true)
		r.sources[path] = oldSrc
		observability.Default.AddSource(1)
		src = oldSrc
		oldSrc.mutexID.Lock()
		oldSrc.createID++
		id = oldSrc.createID
		oldSrc.dataProducer = producer
		oldSrc.addr = addr
		oldSrc.mutexID.Unlock()
		return
	}
	if oldSrc.HasProducer() {
		return nil, -1, errors.New("bad name")
	}
	logger.LOGT("source:" + path + " is idle")
	oldSrc.SetProducer(true)
	src = oldSrc
	oldSrc.mutexID.Lock()
	oldSrc.createID++
	id = oldSrc.createID
	oldSrc.dataProducer = producer
	oldSrc.mutexID.Unlock()
	return
}

func (r *sourceRegistry) get(name string) (src *streamSource, ok bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	src, ok = r.sources[name]
	return
}

func (r *sourceRegistry) delSource(path string, id int64) (err error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	logger.LOGT("del source:" + path)
	oldSrc, exist := r.sources[path]
	if !exist {
		return errors.New(path + " not found")
	}
	if id < oldSrc.createID {
		logger.LOGW("delete with id:" + strconv.Itoa(int(id)) + " failed")
		logger.LOGD(oldSrc.createID)
		return errors.New(path + " is old id:" + strconv.Itoa(int(id)) + " can not delete")
	}
	oldSrc.SetProducer(false)
	if 0 == len(oldSrc.sinks) {
		delete(r.sources, path)
		observability.Default.AddSource(-1)
	}
	return
}

func (r *sourceRegistry) addSink(sinkInfo *eStreamerEvent.EveAddSink) (err error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	path := sinkInfo.StreamName
	sinkID := sinkInfo.SinkId
	sinker := sinkInfo.Sinker
	sinkInfo.Added = false
	src, exist := r.sources[path]
	hasProducer := false
	if src != nil {
		hasProducer = src.bProducer
	}
	if !exist || !hasProducer {
		tmpStrings := strings.Split(path, "/")
		if len(tmpStrings) < 2 {
			return errors.New("add sink bad path:" + path)
		}
		app := strings.TrimSuffix(path, tmpStrings[len(tmpStrings)-1])
		app = strings.TrimSuffix(app, "/")
		streamName := tmpStrings[len(tmpStrings)-1]
		logger.LOGT("create upstream:" + path)
		if r.onMissing != nil {
			go r.onMissing(app, streamName, sinkID, sinker)
		}
	} else {
		err = src.AddSink(sinkID, sinker)
		if err == nil {
			sinkInfo.Added = true
			observability.Default.AddSink(1)
			msg := &wssapi.Msg{}
			msg.Type = wssapi.MsgGetSourceNotify
			sinker.ProcessMessage(msg)
		}
	}
	return
}

func (r *sourceRegistry) delSink(path, sinkID string) (err error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	src, exist := r.sources[path]
	if !exist {
		return errors.New("source not found in del sink")
	}
	logger.LOGD("delete sinker:" + path + " " + sinkID)
	src.mutexSink.Lock()
	defer src.mutexSink.Unlock()
	delete(src.sinks, sinkID)
	observability.Default.AddSink(-1)
	if 0 == len(src.sinks) && src.bProducer == false {
		delete(r.sources, path)
	}
	return
}

func (r *sourceRegistry) count() int {
	r.mu.Lock()
	defer r.mu.Unlock()
	return len(r.sources)
}

func (r *sourceRegistry) forEach(fn func(name string, src *streamSource)) {
	r.mu.Lock()
	defer r.mu.Unlock()
	for name, src := range r.sources {
		fn(name, src)
	}
}
