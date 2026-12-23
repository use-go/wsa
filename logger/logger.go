package logger

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"os"
	"runtime"
	"sync"
	"sync/atomic"
	"time"
)

const (
	LOG_LEVEL_DISABLE = -1
	LOG_LEVEL_TRACE   = 0
	LOG_LEVEL_WARN    = 1
	LOG_LEVEL_DEBUG   = 2
	LOG_LEVEL_INFO    = 3
	LOG_LEVEL_ERROR   = 4
	LOG_LEVEL_FATAL   = 5

	// LogChanCacheSize buffers async log records. On overflow, new records are
	// dropped instead of blocking the caller.
	LogChanCacheSize = 4096
)

// log flag ,which can be combined by bit.
const (
	LOG_NO_FILE    = 0x0
	LOG_LONG_FILE  = 0x1
	LOG_SHORT_FILE = 0x2
	LOG_TIME       = 0x4
)

type logRecord struct {
	level int
	msg   string
	file  string
	line  int
	ts    time.Time
}

type logInfo struct {
	mu        sync.Mutex
	level     int32
	flagLog   int32
	console   bool
	writer    io.Writer
	outputSet bool
	chans     chan logRecord
	handler   *slog.Logger
}

var logInstance logInfo

func init() {
	logInstance.console = true
	logInstance.flagLog = LOG_SHORT_FILE
	logInstance.writer = os.Stdout
	logInstance.chans = make(chan logRecord, LogChanCacheSize)
	logInstance.rebuildLocked()
	go logInstance.threadLog()
}

func SetLogLevel(l int) {
	atomic.StoreInt32(&logInstance.level, int32(l))
}

func OutputInCmd(inCmd bool) {
	logInstance.mu.Lock()
	defer logInstance.mu.Unlock()
	logInstance.console = inCmd
	logInstance.rebuildLocked()
}

func SetFlags(flag int) {
	atomic.StoreInt32(&logInstance.flagLog, int32(flag))
}

func SetOutput(w io.Writer) {
	logInstance.mu.Lock()
	defer logInstance.mu.Unlock()
	logInstance.writer = w
	logInstance.outputSet = true
	logInstance.rebuildLocked()
}

// rebuildLocked rebuilds the slog handler from the current writer/console
// state. It must be called with logInstance.mu held or during init.
func (log *logInfo) rebuildLocked() {
	var out io.Writer
	if log.console {
		if log.outputSet && log.writer != nil && log.writer != os.Stdout {
			out = io.MultiWriter(os.Stdout, log.writer)
		} else {
			out = os.Stdout
		}
	} else if log.outputSet && log.writer != nil {
		out = log.writer
	} else {
		out = io.Discard
	}
	log.handler = slog.New(slog.NewTextHandler(out, nil))
}

func LOGT(v ...interface{}) { logInstance.emit(LOG_LEVEL_TRACE, v...) }
func LOGW(v ...interface{}) { logInstance.emit(LOG_LEVEL_WARN, v...) }
func LOGD(v ...interface{}) { logInstance.emit(LOG_LEVEL_DEBUG, v...) }
func LOGI(v ...interface{}) { logInstance.emit(LOG_LEVEL_INFO, v...) }
func LOGE(v ...interface{}) { logInstance.emit(LOG_LEVEL_ERROR, v...) }
func LOGF(v ...interface{}) {
	logInstance.emit(LOG_LEVEL_FATAL, v...)
	os.Exit(1)
}

func (log *logInfo) emit(level int, v ...interface{}) {
	if int(atomic.LoadInt32(&log.level)) > level {
		return
	}
	file, line := callerFileLine()
	rec := logRecord{level: level, msg: fmt.Sprint(v...), file: file, line: line, ts: time.Now()}
	select {
	case log.chans <- rec:
	default:
		// buffer full: drop to avoid blocking the caller
	}
}

func callerFileLine() (string, int) {
	_, file, line, ok := runtime.Caller(3)
	if !ok {
		return "???", 0
	}
	for i := len(file) - 1; i > 0; i-- {
		if file[i] == '/' {
			return file[i+1:], line
		}
	}
	return file, line
}

func (log *logInfo) threadLog() {
	for rec := range log.chans {
		log.mu.Lock()
		h := log.handler
		log.mu.Unlock()
		if h == nil {
			continue
		}
		flagLog := int(atomic.LoadInt32(&log.flagLog))
		attrs := []slog.Attr{}
		if flagLog&LOG_TIME != 0 {
			attrs = append(attrs, slog.Time("time", rec.ts))
		}
		if flagLog&0x3 != 0 {
			attrs = append(attrs, slog.String("source", fmt.Sprintf("%s:%d", rec.file, rec.line)))
		}
		h.LogAttrs(context.Background(), slogLevel(rec.level), rec.msg, attrs...)
	}
}

func slogLevel(level int) slog.Level {
	switch level {
	case LOG_LEVEL_TRACE, LOG_LEVEL_DEBUG:
		return slog.LevelDebug
	case LOG_LEVEL_WARN:
		return slog.LevelWarn
	case LOG_LEVEL_INFO:
		return slog.LevelInfo
	case LOG_LEVEL_ERROR, LOG_LEVEL_FATAL:
		return slog.LevelError
	}
	return slog.LevelInfo
}
