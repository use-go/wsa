package websocket

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestCheckOrigin(t *testing.T) {
	cases := []struct {
		name   string
		origin string
		host   string
		want   bool
	}{
		{"no origin allowed", "", "127.0.0.1:8080", true},
		{"same host allowed", "http://127.0.0.1:9090", "127.0.0.1:8080", true},
		{"cross host denied", "http://evil.example.com", "127.0.0.1:8080", false},
		{"malformed origin denied", "://bad", "127.0.0.1:8080", false},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodGet, "http://"+tc.host+"/", nil)
			if tc.origin != "" {
				req.Header.Set("Origin", tc.origin)
			}
			if got := checkOrigin(req); got != tc.want {
				t.Fatalf("checkOrigin()=%v, want %v", got, tc.want)
			}
		})
	}
}
