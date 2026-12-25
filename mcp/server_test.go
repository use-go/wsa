package mcp

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	sdkmcp "github.com/modelcontextprotocol/go-sdk/mcp"
)

func fakeBackend(t *testing.T, handler http.Handler) *httptest.Server {
	t.Helper()
	server := httptest.NewServer(handler)
	t.Cleanup(server.Close)
	return server
}

func healthyMux(metrics MetricsResult) *http.ServeMux {
	mux := http.NewServeMux()
	mux.HandleFunc("/healthz", func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`{"status":"ok"}`))
	})
	mux.HandleFunc("/metrics", func(w http.ResponseWriter, _ *http.Request) {
		_ = json.NewEncoder(w).Encode(metrics)
	})
	return mux
}

func TestHealthAndMetrics(t *testing.T) {
	server := fakeBackend(t, healthyMux(MetricsResult{Sources: 2, Sinks: 3}))
	client := NewBackendClient(server.URL, "")

	health, err := client.Health(context.Background())
	if err != nil || health.Status != "ok" {
		t.Fatalf("health = %+v, err = %v", health, err)
	}
	metrics, err := client.Metrics(context.Background())
	if err != nil || metrics.Sources != 2 || metrics.Sinks != 3 {
		t.Fatalf("metrics = %+v, err = %v", metrics, err)
	}
}

func TestBackendUnreachable(t *testing.T) {
	client := NewBackendClient("http://127.0.0.1:1", "")
	if _, err := client.Health(context.Background()); err == nil {
		t.Fatal("expected error for unreachable backend")
	}
}

func TestListStreamsRequiresToken(t *testing.T) {
	client := NewBackendClient("http://127.0.0.1:1", "")
	_, err := client.ListStreams(context.Background())
	if err == nil || !strings.Contains(err.Error(), "STREAMLET_ADMIN_TOKEN") {
		t.Fatalf("expected token guidance error, got %v", err)
	}
}

func streamManageMux(t *testing.T, wantToken string) *http.ServeMux {
	mux := http.NewServeMux()
	mux.HandleFunc("/admin/stream/manage", func(w http.ResponseWriter, req *http.Request) {
		if req.Method != http.MethodPost {
			t.Errorf("method = %s", req.Method)
		}
		if err := req.ParseForm(); err != nil {
			t.Errorf("ParseForm: %v", err)
		}
		if req.PostFormValue("action_code") != "0" {
			t.Errorf("action_code = %q", req.PostFormValue("action_code"))
		}
		if req.PostFormValue("action_token") != wantToken {
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"code":101,"msg":"Auth error"}`))
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"code":200,"msg":"ok","data":null,"datas":[{"StreamName":"live/demo","PlayerCount":2,"IP":"127.0.0.1"}]}`))
	})
	return mux
}

func TestListStreams(t *testing.T) {
	server := fakeBackend(t, streamManageMux(t, "secret"))
	client := NewBackendClient(server.URL, "secret")
	streams, err := client.ListStreams(context.Background())
	if err != nil {
		t.Fatalf("ListStreams: %v", err)
	}
	if len(streams) != 1 || streams[0].StreamName != "live/demo" || streams[0].PlayerCount != 2 {
		t.Fatalf("streams = %+v", streams)
	}
}

func TestListStreamsAuthRejected(t *testing.T) {
	server := fakeBackend(t, streamManageMux(t, "secret"))
	client := NewBackendClient(server.URL, "wrong")
	_, err := client.ListStreams(context.Background())
	if err == nil || !strings.Contains(err.Error(), "code=101") {
		t.Fatalf("expected auth rejection, got %v", err)
	}
}

func TestDiagnoseHealthy(t *testing.T) {
	server := fakeBackend(t, healthyMux(MetricsResult{Sources: 1, Sinks: 1}))
	client := NewBackendClient(server.URL, "")
	out := diagnose(context.Background(), client)
	if !out.Healthy || len(out.Issues) != 0 {
		t.Fatalf("out = %+v", out)
	}
}

func TestDiagnoseRules(t *testing.T) {
	server := fakeBackend(t, healthyMux(MetricsResult{Sources: 1, Sinks: 0, DroppedFrames: 10, Shutdowns: 2}))
	client := NewBackendClient(server.URL, "")
	out := diagnose(context.Background(), client)
	codes := map[string]string{}
	for _, issue := range out.Issues {
		codes[issue.Code] = issue.Severity
	}
	if out.Healthy {
		t.Fatal("expected unhealthy")
	}
	if codes["no_player"] != "info" || codes["dropped_frames"] != "warning" || codes["shutdowns"] != "info" {
		t.Fatalf("codes = %+v", codes)
	}
	if _, ok := codes["no_source"]; ok {
		t.Fatal("no_source should not fire with sources=1")
	}
}

func TestDiagnoseNoSourceAndUnreachable(t *testing.T) {
	server := fakeBackend(t, healthyMux(MetricsResult{}))
	client := NewBackendClient(server.URL, "")
	out := diagnose(context.Background(), client)
	if out.Healthy || len(out.Issues) != 1 || out.Issues[0].Code != "no_source" {
		t.Fatalf("out = %+v", out)
	}

	client = NewBackendClient("http://127.0.0.1:1", "")
	out = diagnose(context.Background(), client)
	if out.Healthy || len(out.Issues) != 1 || out.Issues[0].Code != "backend_unreachable" {
		t.Fatalf("out = %+v", out)
	}
}

func TestMCPHandshakeAndToolCalls(t *testing.T) {
	server := fakeBackend(t, healthyMux(MetricsResult{Sources: 1, Sinks: 1}))
	clientTransport, serverTransport := sdkmcp.NewInMemoryTransports()
	mcpServer := NewServer(NewBackendClient(server.URL, ""))
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	serverDone := make(chan error, 1)
	go func() { serverDone <- mcpServer.Run(ctx, serverTransport) }()

	mcpClient := sdkmcp.NewClient(&sdkmcp.Implementation{Name: "test-client", Version: "0"}, nil)
	session, err := mcpClient.Connect(ctx, clientTransport, nil)
	if err != nil {
		t.Fatalf("Connect: %v", err)
	}
	defer session.Close()

	tools, err := session.ListTools(ctx, nil)
	if err != nil {
		t.Fatalf("ListTools: %v", err)
	}
	names := map[string]bool{}
	for _, tool := range tools.Tools {
		names[tool.Name] = true
	}
	for _, want := range []string{"stream_health", "stream_metrics", "list_streams", "diagnose_stream"} {
		if !names[want] {
			t.Fatalf("missing tool %s in %+v", want, names)
		}
	}

	result, err := session.CallTool(ctx, &sdkmcp.CallToolParams{Name: "stream_health"})
	if err != nil {
		t.Fatalf("CallTool: %v", err)
	}
	if result.IsError {
		t.Fatalf("stream_health returned error: %+v", result.Content)
	}

	result, err = session.CallTool(ctx, &sdkmcp.CallToolParams{Name: "diagnose_stream"})
	if err != nil || result.IsError {
		t.Fatalf("diagnose_stream: err=%v isError=%v", err, result.IsError)
	}
	structured, err := json.Marshal(result.StructuredContent)
	if err != nil {
		t.Fatalf("marshal structured content: %v", err)
	}
	if !strings.Contains(string(structured), `"healthy":true`) {
		t.Fatalf("diagnose structured content = %s", structured)
	}

	_ = session.Close()
	cancel()
	<-serverDone
}
