package backend

import (
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
)

func assertCode(t *testing.T, w *httptest.ResponseRecorder, want int) {
	t.Helper()
	body := w.Body.String()
	if !strings.Contains(body, `"code":`+strconv.Itoa(want)) {
		t.Fatalf("expected code %d in body %q", want, body)
	}
}

func TestStreamManageRequiresLogin(t *testing.T) {
	orig := LoginHandler
	defer func() { LoginHandler = orig }()

	t.Run("nil login handler", func(t *testing.T) {
		LoginHandler = nil
		asmh := &adminStreamManageHandler{}
		w := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodPost, "/admin/stream/manage", nil)
		asmh.handleStreamManageRequest(w, req)
		assertCode(t, w, WSSNotLogin)
	})

	t.Run("not logged in", func(t *testing.T) {
		LoginHandler = &adminLoginHandler{}
		asmh := &adminStreamManageHandler{}
		w := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodPost, "/admin/stream/manage", nil)
		asmh.handleStreamManageRequest(w, req)
		assertCode(t, w, WSSNotLogin)
	})

	t.Run("wrong action token", func(t *testing.T) {
		lh := &adminLoginHandler{}
		lh.setAuth("expected-token")
		LoginHandler = lh
		asmh := &adminStreamManageHandler{}
		w := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodPost, "/admin/stream/manage",
			strings.NewReader("action_token=wrong&action_code=1"))
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		asmh.handleStreamManageRequest(w, req)
		assertCode(t, w, WSSUserAuthError)
	})
}
