package dash

import (
	"encoding/xml"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/use-go/websocket-streamserver/events/eStreamerEvent"
	"github.com/use-go/websocket-streamserver/mediatype/flv"
	"github.com/use-go/websocket-streamserver/streamer"
	"github.com/use-go/websocket-streamserver/wssapi"
)

func TestDASHSourceServesMPDAdvertisedURLs(t *testing.T) {
	source := &DASHSource{}
	tags := []*flv.FlvTag{
		testVideoHeader(t),
		testAudioHeader(),
		{TagType: flv.FlvTagVideo, Data: append([]byte{0x17, 1, 0, 0, 0}, testNALU(0x65)...)},
		{TagType: flv.FlvTagAudio, Data: []byte{0xaf, 1, 1, 2}},
		{TagType: flv.FlvTagVideo, Timestamp: 1000, Data: append([]byte{0x17, 1, 0, 0, 0}, testNALU(0x65)...)},
	}
	for _, tag := range tags {
		if err := source.ProcessMessage(&wssapi.Msg{Type: wssapi.MsgFlvTag, Param1: tag}); err != nil {
			t.Fatal(err)
		}
	}
	response := httptest.NewRecorder()
	source.serveHTTP(MpdPREFIX, "live.mpd", response, httptest.NewRequest(http.MethodGet, "/DASH/live/live.mpd", nil))
	if response.Code != http.StatusOK {
		t.Fatalf("MPD status = %d", response.Code)
	}
	var doc MPD
	if err := xml.Unmarshal(response.Body.Bytes(), &doc); err != nil {
		t.Fatal(err)
	}
	for _, adaptation := range doc.Period[0].AdaptationSet {
		for _, name := range []string{
			adaptation.SegmentTemplate.Initialization,
			strings.Replace(adaptation.SegmentTemplate.Media, "$Number$", "1", 1),
		} {
			kind := VideoPREFIX
			if adaptation.MimeType == "audio/mp4" {
				kind = AudioPREFIX
			}
			response := httptest.NewRecorder()
			source.serveHTTP(kind, name, response, httptest.NewRequest(http.MethodGet, "/DASH/live/"+name, nil))
			if response.Code != http.StatusOK || response.Body.Len() == 0 {
				t.Errorf("GET %s returned %d, %d bytes", name, response.Code, response.Body.Len())
			}
		}
	}
}

func TestDASHServiceServesRegisteredSource(t *testing.T) {
	router := &streamer.StreamerService{}
	if err := router.Init(nil); err != nil {
		t.Fatal(err)
	}
	wssapi.SetHandler(router)
	t.Cleanup(func() { wssapi.SetHandler(nil) })
	source := &eStreamerEvent.EveAddSource{StreamName: "live/e2e"}
	if err := wssapi.HandleTask(source); err != nil {
		t.Fatal(err)
	}
	for _, tag := range []*flv.FlvTag{
		testVideoHeader(t),
		testAudioHeader(),
		{TagType: flv.FlvTagVideo, Data: append([]byte{0x17, 1, 0, 0, 0}, testNALU(0x65)...)},
	} {
		if err := source.SrcObj.ProcessMessage(&wssapi.Msg{Type: wssapi.MsgFlvTag, Param1: tag}); err != nil {
			t.Fatal(err)
		}
	}

	serviceConfig = DASHConfig{Route: "/DASH/"}
	service := &DASHService{sources: make(map[string]*DASHSource)}
	server := httptest.NewServer(service)
	defer server.Close()
	baseURL := server.URL + "/DASH/live/e2e/"
	response, err := server.Client().Get(baseURL + "live.mpd")
	if err != nil {
		t.Fatal(err)
	}
	response.Body.Close()
	if response.StatusCode != http.StatusNotFound {
		t.Fatalf("MPD before live samples = %d, want 404", response.StatusCode)
	}

	for _, tag := range []*flv.FlvTag{
		{TagType: flv.FlvTagVideo, Data: append([]byte{0x17, 1, 0, 0, 0}, testNALU(0x65)...)},
		{TagType: flv.FlvTagAudio, Data: []byte{0xaf, 1, 1, 2}},
		{TagType: flv.FlvTagVideo, Timestamp: 1000, Data: append([]byte{0x17, 1, 0, 0, 0}, testNALU(0x65)...)},
	} {
		if err := source.SrcObj.ProcessMessage(&wssapi.Msg{Type: wssapi.MsgFlvTag, Param1: tag}); err != nil {
			t.Fatal(err)
		}
	}
	manifest := readDASHResponse(t, server, baseURL+"live.mpd")
	var doc MPD
	if err := xml.Unmarshal(manifest, &doc); err != nil {
		t.Fatal(err)
	}
	if len(doc.Period) != 1 || len(doc.Period[0].AdaptationSet) == 0 {
		t.Fatalf("invalid MPD: %s", manifest)
	}
	template := doc.Period[0].AdaptationSet[0].SegmentTemplate
	if len(template.SegmentTimeline.S) != 1 {
		t.Fatalf("video timeline = %+v", template.SegmentTimeline)
	}
	segment := strings.Replace(template.Media, "$Number$", template.StartNumber, 1)
	for _, name := range []string{template.Initialization, segment} {
		data := readDASHResponse(t, server, baseURL+name)
		if len(data) == 0 {
			t.Errorf("%s is empty", name)
		}
	}
}

func readDASHResponse(t *testing.T, server *httptest.Server, url string) []byte {
	t.Helper()
	response, err := server.Client().Get(url)
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		t.Fatalf("GET %s returned %d", url, response.StatusCode)
	}
	data, err := io.ReadAll(response.Body)
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func TestDASHServiceRejectsInvalidSource(t *testing.T) {
	serviceConfig = DASHConfig{Route: "/DASH/"}
	service := &DASHService{sources: map[string]*DASHSource{"live/e2e": nil}}
	response := httptest.NewRecorder()
	service.ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/DASH/live/e2e/live.mpd", nil))
	if response.Code != http.StatusBadRequest {
		t.Fatalf("invalid source status = %d, want 400", response.Code)
	}
}

func TestDASHSourceMissingMediaReturnsNotFound(t *testing.T) {
	for _, kind := range []string{VideoPREFIX, AudioPREFIX} {
		response := httptest.NewRecorder()
		source := &DASHSource{}
		source.serveHTTP(kind, kind+"_"+kind+"0_init_mp4.m4s", response, httptest.NewRequest(http.MethodGet, "/", nil))
		if response.Code != http.StatusNotFound {
			t.Errorf("%s init status = %d, want 404", kind, response.Code)
		}
	}
}
