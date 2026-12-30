package clusters

import (
	"encoding/json"
	"strings"
	"testing"
	"time"
)

// summerPhoto is a photo of 15 July 2026 at 10:00 UTC, a date of summer.
func summerPhoto() map[string]any {
	p := photo("topic", "a")
	p["at"] = time.Date(2026, 7, 15, 10, 0, 0, 0, time.UTC).UnixMilli()
	return p
}

func TestComposePreviewZoneByNameReadsASummerPhotoInSummer(t *testing.T) {
	r, alice, _ := composeRig(t)
	withRelay(t, r)
	// Drafted in winter by a screen at UTC+1, the photo is of summer: the offset alone says 11:00, the zone says 12:00.
	_, out := alice.do("POST", "/api/v1/messages/drafts", map[string]any{"lang": "en", "subject": "S", "channels": []string{"mail"}, "tz": 60, "zone": "Europe/Paris"})
	var d msgDraftOut
	json.Unmarshal([]byte(out), &d)
	if d.Zone != "Europe/Paris" || d.TZ != 60 {
		t.Fatalf("draft: %+v", d)
	}
	base := "/api/v1/messages/drafts/" + itoa(d.ID)
	if status, out := alice.do("POST", base+"/pieces", summerPhoto()); status != 201 {
		t.Fatalf("piece: %d %s", status, out)
	}
	if _, v := previewOf(t, alice, base); !strings.Contains(v.Text, "12:00 (UTC+2)") {
		t.Errorf("zone by its name: %q", v.Text)
	}
	// A client that sends only tz has the offset read, and the zone is emptied.
	_, out = alice.do("PUT", base, map[string]any{"tz": 60, "rev": revOf(t, alice, base)})
	json.Unmarshal([]byte(out), &d)
	if d.Zone != "" {
		t.Errorf("tz alone keeps the zone: %+v", d)
	}
	if _, v := previewOf(t, alice, base); !strings.Contains(v.Text, "11:00 (UTC+1)") {
		t.Errorf("draft of before, by its offset: %q", v.Text)
	}
}

func TestComposeDraftZoneRefusedWhenUnknownOrLocal(t *testing.T) {
	_, alice, _ := composeRig(t)
	for _, z := range []string{"x", "Local", "Europe/Nowhere"} {
		if status, out := alice.do("POST", "/api/v1/messages/drafts", map[string]any{"lang": "en", "zone": z}); status != 400 {
			t.Errorf("zone %q: %d %s", z, status, out)
		}
	}
}
