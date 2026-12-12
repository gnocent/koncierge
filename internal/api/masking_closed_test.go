package api

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
)

// The overview of the settings says that the masking is not in force, for the screen; the wrapper of the
// routes that show messages answers 503 masking_unavailable for everybody, and lets the rest through.
func TestTheOverviewSaysThatTheMaskingIsNotLoaded(t *testing.T) {
	s := newRepairEnv(t, "yaml", brokenV1)
	closed := func() bool {
		rec := s.root("GET", "/api/v1/settings", "")
		var got struct {
			MaskingClosed *bool `json:"masking_closed"`
		}
		if rec.Code != 200 || json.Unmarshal(rec.Body.Bytes(), &got) != nil || got.MaskingClosed == nil {
			t.Fatalf("overview: %d %s", rec.Code, rec.Body.String())
		}
		return *got.MaskingClosed
	}
	if closed() {
		t.Error("the masking is closed by default")
	}
	s.srv.SetMaskingClosed(true)
	if !closed() {
		t.Error("the overview does not say that the masking is not in force")
	}
	h := s.srv.WhenMaskingHolds(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(http.StatusTeapot) })
	rec := httptest.NewRecorder()
	h(rec, httptest.NewRequest("GET", "/x", nil))
	var p struct{ Code string }
	_ = json.Unmarshal(rec.Body.Bytes(), &p)
	if rec.Code != http.StatusServiceUnavailable || p.Code != CodeMaskingUnavailable {
		t.Errorf("closed: %d %s", rec.Code, rec.Body.String())
	}
	s.srv.SetMaskingClosed(false)
	rec = httptest.NewRecorder()
	h(rec, httptest.NewRequest("GET", "/x", nil))
	if rec.Code != http.StatusTeapot {
		t.Errorf("open: %d", rec.Code)
	}
}
