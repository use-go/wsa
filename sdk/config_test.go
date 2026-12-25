package sdk

import (
	"testing"
	"time"
)

func TestDefaultConfigs(t *testing.T) {
	rtmpConfig, app, address, err := normalizeRTMPConfig(RTMPConfig{})
	if err != nil {
		t.Fatal(err)
	}
	if rtmpConfig.URL != DefaultRTMPURL || rtmpConfig.Stream != DefaultStream || app != "live" || address != "127.0.0.1:2935" {
		t.Fatalf("unexpected RTMP defaults: %+v, app=%s, address=%s", rtmpConfig, app, address)
	}
	if rtmpConfig.DialTimeout != 5*time.Second || rtmpConfig.CommandTimeout != 10*time.Second {
		t.Fatalf("unexpected RTMP timeouts: %+v", rtmpConfig)
	}
	wsConfig, err := normalizeWebSocketConfig(WebSocketConfig{})
	if err != nil {
		t.Fatal(err)
	}
	if wsConfig.URL != DefaultWebSocketURL || wsConfig.Stream != DefaultStream || wsConfig.Origin != "http://127.0.0.1:18080" || wsConfig.ReadTimeout != 10*time.Second {
		t.Fatalf("unexpected WebSocket defaults: %+v", wsConfig)
	}
}
