package clusters

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"koncierge/internal/api"
	"koncierge/internal/config"
)

// The list of the drafts says how many photos each keeps, those of another account not counted.
func TestComposeDraftListCarriesTheNumberOfPhotos(t *testing.T) {
	_, alice, _ := composeRig(t)
	none := mustDraft(t, alice)
	two := mustDraft(t, alice)
	for i := 0; i < 2; i++ {
		if status, out := alice.do("POST", "/api/v1/messages/drafts/"+itoa(two.ID)+"/pieces", photo("topic", "a")); status != 201 {
			t.Fatalf("photo: %d %s", status, out)
		}
	}
	got := map[int64]int{}
	for _, d := range msgDraftsOf(t, alice) {
		got[d.ID] = d.NPieces
	}
	if len(got) != 2 || got[none.ID] != 0 || got[two.ID] != 2 {
		t.Errorf("n_pieces: %v", got)
	}
	_, out := alice.do("GET", "/api/v1/messages/drafts/"+itoa(two.ID), nil)
	if !strings.Contains(out, `"n_pieces":2`) {
		t.Errorf("read: %s", out)
	}
	path := "/api/v1/messages/drafts/" + itoa(two.ID)
	if status, out := alice.do("PUT", path, map[string]any{"rev": revOf(t, alice, path), "subject": "x"}); status != 200 || !strings.Contains(out, `"n_pieces":2`) {
		t.Errorf("put: %d %s", status, out)
	}
}

func mustDraft(t *testing.T, p *person) msgDraftOut {
	t.Helper()
	status, out := p.do("POST", "/api/v1/messages/drafts", map[string]any{})
	var d msgDraftOut
	if status != 201 || json.Unmarshal([]byte(out), &d) != nil {
		t.Fatalf("draft: %d %s", status, out)
	}
	return d
}

// A masked photo still names the clusters its author sees, never a hidden one, and holds none of its content.
func TestComposeMaskedPhotoNamesOnlyTheClustersTheAuthorStillSees(t *testing.T) {
	r, alice, _ := composeRig(t)
	d := mustDraft(t, alice)
	base := "/api/v1/messages/drafts/" + itoa(d.ID)
	if status, out := alice.do("POST", base+"/pieces", photo("fleet")); status != 201 || !strings.Contains(out, `"a"`) || !strings.Contains(out, `"b"`) {
		t.Fatalf("fleet photo: %d %s", status, out)
	}
	if err := r.st.UpdateUserRoles(context.Background(), "alice", "none", map[string]string{"b": "reader"}); err != nil {
		t.Fatal(err)
	}
	_, out := alice.do("GET", base, nil)
	var got msgDraftOut
	json.Unmarshal([]byte(out), &got)
	if len(got.Pieces) != 1 || !got.Pieces[0].Masked || len(got.Pieces[0].Clusters) != 1 || got.Pieces[0].Clusters[0] != "b" ||
		got.Pieces[0].Title != "" || got.Pieces[0].Object != "" || len(got.Pieces[0].Lines) != 0 || got.Pieces[0].HasImage {
		t.Errorf("masked photo: %+v", got.Pieces)
	}
	if got.NPieces != 1 {
		t.Errorf("n_pieces: %d", got.NPieces)
	}
}

// The relay's refusal is told as {code, address} to the author, in the replay and in the journal; any other end tells none.
func TestComposeSendRefusalCarriesTheCodeAndTheAddress(t *testing.T) {
	r, alice, _ := composeRig(t)
	sink, _ := withRelay(t, r)
	sink.refuse.Store(true)
	_, base := readyDraft(t, alice, "mail")
	_, pv := previewOf(t, alice, base)
	want := `"refused":{"code":550,"address":"oncall@example"}`
	status, out := sendWith(t, alice, base, pv.Token)
	if status != 502 || !strings.Contains(out, want) || !strings.Contains(out, `"code":"send_failed"`) ||
		!strings.Contains(out, "it refused the recipient oncall@example") {
		t.Fatalf("send: %d %s", status, out)
	}
	if status, out := sendWith(t, alice, base, pv.Token); status != 502 || !strings.Contains(out, want) || !strings.Contains(out, `"replayed":true`) {
		t.Errorf("replay: %d %s", status, out)
	}
	_, out = alice.do("GET", "/api/v1/messages/sent", nil)
	var page struct{ Items []sentOut }
	if json.Unmarshal([]byte(out), &page) != nil || len(page.Items) != 1 || page.Items[0].Refused == nil ||
		*page.Items[0].Refused != (refusedOut{Code: 550, Address: "oncall@example"}) {
		t.Errorf("journal: %s", out)
	}
	// a cut after the content is unknown: no refusal is told
	sink.refuse.Store(false)
	sink.drop.Store(true)
	_, base = readyDraft(t, alice, "mail")
	_, pv = previewOf(t, alice, base)
	if status, out := sendWith(t, alice, base, pv.Token); status != 502 || strings.Contains(out, `"refused":`) {
		t.Errorf("unknown: %d %s", status, out)
	}
	_, out = alice.do("GET", "/api/v1/messages/sent", nil)
	if strings.Count(out, `"refused":`) != 1 {
		t.Errorf("journal: %s", out)
	}
}

// A team channel says the readable name of its team; the type of the channel only when alerts.notify sets one.
func TestComposeRecipientsNameTheTeamAndItsChannelTypeWhenSet(t *testing.T) {
	r, alice, bob := composeRig(t)
	_, e := withRelay(t, r)
	read := func(p *person) map[string]recipientOut {
		_, out := p.do("GET", "/api/v1/messages/recipients", nil)
		var page struct{ Items []recipientOut }
		json.Unmarshal([]byte(out), &page)
		m := map[string]recipientOut{}
		for _, it := range page.Items {
			m[it.Channel] = it
		}
		return m
	}
	got := read(alice)
	if got["mail"].Team != "" || got["mail"].Kind != "" || got["team:pay:mail"].Team != "pay" || got["team:pay:mail"].Kind != "" {
		t.Errorf("no setting: %+v", got)
	}
	e.SetNotify(config.AlertNotify{Channels: []config.NotifyChannel{{Channel: "team:pay:mail", Type: "teams"}}})
	for _, p := range []*person{alice, bob} {
		got = read(p)
		if got["team:pay:mail"].Team != "pay" || got["team:pay:mail"].Kind != "teams" || got["mail"].Kind != "" {
			t.Errorf("setting: %+v", got)
		}
	}
}

// Without a relay, without a recipient or without a subject the preview still makes the sheet and the text (to copy, to export), with the
// reason and no token; the send of the same refuses with the error of the same name.
func TestComposePreviewWithoutWhatSendNeedsStillGivesTheSheet(t *testing.T) {
	r, alice, _ := composeRig(t)
	d := mustDraft(t, alice)
	base := "/api/v1/messages/drafts/" + itoa(d.ID)
	if status, out := alice.do("POST", base+"/pieces", photo("topic", "a")); status != 201 {
		t.Fatalf("photo: %d %s", status, out)
	}
	put := func(body map[string]any) {
		t.Helper()
		body["rev"] = revOf(t, alice, base)
		if status, out := alice.do("PUT", base, body); status != 200 {
			t.Fatalf("put: %d %s", status, out)
		}
	}
	preview := func() msgPreviewOut {
		t.Helper()
		status, out := alice.do("POST", base+"/preview", map[string]any{})
		var v msgPreviewOut
		if status != 200 || json.Unmarshal([]byte(out), &v) != nil {
			t.Fatalf("preview: %d %s", status, out)
		}
		return v
	}
	sheetOnly := func(name, reason string, v msgPreviewOut) {
		t.Helper()
		if v.Reason != reason || v.Token != "" || v.Print != "" || v.Pieces != 1 || !strings.Contains(v.Text, "Billing lag") && reason != "no_subject" ||
			!strings.Contains(v.HTML, "<html") || v.Text == "" {
			t.Errorf("%s: %+v", name, v)
		}
	}
	put(map[string]any{"subject": "Billing lag", "channels": []string{"mail"}})
	sheetOnly("no relay", "no_relay", preview())
	withRelay(t, r)
	put(map[string]any{"channels": []string{}})
	sheetOnly("no recipient", "no_recipient", preview())
	put(map[string]any{"subject": "", "channels": []string{"mail"}})
	v := preview()
	sheetOnly("no subject", "no_subject", v)
	if v.Count != 1 {
		t.Errorf("the addresses are still counted: %+v", v)
	}
	put(map[string]any{"subject": "Billing lag"})
	if v := preview(); v.Reason != "" || v.Token == "" || v.Print == "" {
		t.Errorf("complete: %+v", v)
	}
	if v := preview(); strings.Contains(v.HTML, "<a ") || strings.Contains(v.HTML, "href=") {
		t.Errorf("the frame has a link to follow: %s", v.HTML)
	}
	for reason, code := range map[string]int{"no_relay": 409, "no_recipient": 409, "no_subject": 400} {
		err := composed{reason: reason}.refusal()
		var he *api.HTTPError
		if !errors.As(err, &he) || he.Status != code || reason != "no_subject" && he.Code != reason {
			t.Errorf("refusal of %s: %v", reason, err)
		}
	}
	if (composed{}).refusal() != nil {
		t.Error("a complete message is refused")
	}
}

// The preview names the clusters of the message the author sees and does not operate, never a hidden one, and gives no token meanwhile.
func TestComposePreviewNamesTheClustersTheAuthorDoesNotOperate(t *testing.T) {
	r, alice, bob := composeRig(t)
	withRelay(t, r)
	preview := func(p *person, base string) msgPreviewOut {
		t.Helper()
		status, out := p.do("POST", base+"/preview", map[string]any{})
		var v msgPreviewOut
		if status != 200 || json.Unmarshal([]byte(out), &v) != nil {
			t.Fatalf("preview: %d %s", status, out)
		}
		return v
	}
	// alice operates a and only reads b: the photo of both names b
	d := mustDraft(t, alice)
	base := "/api/v1/messages/drafts/" + itoa(d.ID)
	alice.do("POST", base+"/pieces", photo("fleet"))
	alice.do("PUT", base, map[string]any{"rev": revOf(t, alice, base), "subject": "Fleet", "channels": []string{"mail"}})
	if v := preview(alice, base); v.Token != "" || v.Reason != "missing_role" || len(v.Missing) != 1 || v.Missing[0] != "b" || v.Pieces != 1 || v.Text == "" {
		t.Errorf("partial operator: %+v", v)
	}
	// a free message by an account that operates nowhere
	f := mustDraft(t, bob)
	fb := "/api/v1/messages/drafts/" + itoa(f.ID)
	bob.do("PUT", fb, map[string]any{"rev": revOf(t, bob, fb), "subject": "Free", "channels": []string{"mail"}})
	if v := preview(bob, fb); v.Token != "" || v.Reason != "not_operator" || v.Missing == nil || len(v.Missing) != 0 {
		t.Errorf("free reader: %+v", v)
	}
}

// The send refused for a role lost since the preview says the clusters that are missing, never one the author no longer sees.
func TestComposeSendRefusalNamesTheMissingClustersNeverAHiddenOne(t *testing.T) {
	r, alice, _ := composeRig(t)
	withRelay(t, r)
	for name, c := range map[string]struct {
		roles   map[string]string
		missing string
	}{"read": {map[string]string{"a": "reader", "b": "operator"}, `"missing":["a"]`}, "hidden": {map[string]string{"a": "operator"}, `"missing":[]`}} {
		if err := r.st.UpdateUserRoles(context.Background(), "alice", "none", map[string]string{"a": "operator", "b": "operator"}); err != nil {
			t.Fatal(err)
		}
		d := mustDraft(t, alice)
		base := "/api/v1/messages/drafts/" + itoa(d.ID)
		if status, out := alice.do("PUT", base, map[string]any{"rev": revOf(t, alice, base), "subject": "S", "channels": []string{"mail"},
			"about": []map[string]any{{"cluster": "a", "episode": 3}, {"cluster": "b", "episode": 4}}}); status != 200 {
			t.Fatalf("%s put: %d %s", name, status, out)
		}
		_, pv := previewOf(t, alice, base)
		if pv.Token == "" {
			t.Fatalf("%s: no token: %+v", name, pv)
		}
		if err := r.st.UpdateUserRoles(context.Background(), "alice", "none", c.roles); err != nil {
			t.Fatal(err)
		}
		status, out := sendWith(t, alice, base, pv.Token)
		if status != 403 || !strings.Contains(out, c.missing) || !strings.Contains(out, `"code":"forbidden"`) || name == "hidden" && strings.Contains(out, `"b"`) {
			t.Errorf("%s: %d %s", name, status, out)
		}
	}
}
