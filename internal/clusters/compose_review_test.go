package clusters

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"koncierge/internal/auth"
	"koncierge/internal/store"
)

func reviewDraft(t *testing.T, p *person) (msgDraftOut, string) {
	t.Helper()
	_, out := p.do("POST", "/api/v1/messages/drafts", map[string]any{"lang": "en", "subject": "S", "channels": []string{"mail"}})
	var d msgDraftOut
	json.Unmarshal([]byte(out), &d)
	return d, "/api/v1/messages/drafts/" + itoa(d.ID)
}

// The link of a photo is a screen of the router whose cluster is one of the photo's; the screen of messages keeps no parameter; a topic that
// is named messages keeps its date.
func TestComposePieceLinkIsAScreenOfTheClustersOfThePhoto(t *testing.T) {
	_, alice, _ := composeRig(t)
	_, base := reviewDraft(t, alice)
	link := func(path string) (int, string) {
		b := photo("topic", "a")
		b["link"] = path
		return alice.do("POST", base+"/pieces", b)
	}
	for _, bad := range []string{"/c/b/t/x", "/api/v1/clusters/a/topics", "/c/a/messages/value=secret", "/c/a/t/x/messages/zz", "/c/a/nothing", "/login", "/c/zz/t/x"} {
		if status, out := link(bad); status != 400 {
			t.Errorf("%s: %d %s", bad, status, out)
		}
	}
	if status, out := link("/c/a/t/messages?at=5&value=s"); status != 201 || !strings.Contains(out, `"link":"/c/a/t/messages?at=5"`) {
		t.Errorf("topic named messages: %d %s", status, out)
	}
	// The alert of a photo of an alert: its number (an integer) is kept on its own screen, nothing else is added to the list.
	if status, out := link("/c/a/alerts?a=42&tab=x&win=7d&at=5&zz=1"); status != 201 || !strings.Contains(out, `"link":"/c/a/alerts?a=42\u0026at=5\u0026tab=x\u0026win=7d"`) {
		t.Errorf("alert link: %d %s", status, out)
	}
	if status, out := link("/c/a/alerts?a=4x2"); status != 201 || strings.Contains(out, "a=") {
		t.Errorf("alert link, not a number: %d %s", status, out)
	}
	if status, out := link("/c/a/events?a=42"); status != 201 || strings.Contains(out, "a=") {
		t.Errorf("a on another screen: %d %s", status, out)
	}
	if status, out := link("/c/a/messages?at=5&key=k"); status != 201 || !strings.Contains(out, `"link":"/c/a/messages"`) {
		t.Errorf("screen of messages: %d %s", status, out)
	}
}

// A photo of a view carries no line, no bar, no image.
func TestComposePieceOfAViewCarriesNoContent(t *testing.T) {
	_, alice, _ := composeRig(t)
	_, base := reviewDraft(t, alice)
	view := func(extra map[string]any) int {
		b := map[string]any{"kind": "view", "clusters": []string{"a"}, "at": 1700000000000, "title": "Messages"}
		for k, v := range extra {
			b[k] = v
		}
		status, _ := alice.do("POST", base+"/pieces", b)
		return status
	}
	if status := view(nil); status != 201 {
		t.Fatalf("plain view: %d", status)
	}
	for name, extra := range map[string]map[string]any{
		"lines": {"lines": []string{"value=secret"}},
		"bars":  {"bars": []map[string]any{{"label": "x", "value": 1}}},
		"image": {"image": pngBytes(t)},
	} {
		if status := view(extra); status != 400 {
			t.Errorf("view with %s: %d", name, status)
		}
	}
}

// The photo of the fleet names every cluster the author sees, with the role on each: a role that falls, or a cluster that goes, holds it back.
func TestComposeFleetPieceNamesTheVisibleClustersAndIsMasked(t *testing.T) {
	r, alice, _ := composeRig(t)
	d, base := reviewDraft(t, alice)
	if status, _ := alice.do("POST", base+"/pieces", func() map[string]any { b := photo("fleet"); b["object"] = "x"; return b }()); status != 400 {
		t.Errorf("fleet with an object: %d", status)
	}
	status, out := alice.do("POST", base+"/pieces", photo("fleet"))
	var p pieceOut
	json.Unmarshal([]byte(out), &p)
	if status != 201 || strings.Join(p.Clusters, ",") != "a,b" {
		t.Fatalf("fleet: %d %s", status, out)
	}
	if got, _ := r.st.MessagePiece(context.Background(), p.ID); got.Roles != `{"a":"operator","b":"reader"}` {
		t.Errorf("roles: %s", got.Roles)
	}
	if err := r.st.UpdateUserRoles(context.Background(), "alice", auth.RoleName(auth.RoleNone), map[string]string{"a": "reader", "b": "reader"}); err != nil {
		t.Fatal(err)
	}
	_, out = alice.do("GET", "/api/v1/messages/drafts/"+itoa(d.ID), nil)
	var got msgDraftOut
	json.Unmarshal([]byte(out), &got)
	if len(got.Pieces) != 1 || !got.Pieces[0].Masked {
		t.Errorf("fleet photo after the fall of the role: %+v", got.Pieces)
	}
}

// A role kept for a cluster that is no longer there (the account's global role speaks for it) does not make the photo readable.
func TestComposePieceOfAClusterThatIsGoneIsMasked(t *testing.T) {
	r, _, _ := composeRig(t)
	r.addLocal("dave", auth.RoleOperator, nil)
	dave := r.must("dave", localPassword)
	d, base := reviewDraft(t, dave)
	if _, err := r.st.AddMessagePiece(context.Background(), storePiece(d.ID, "zz", `{"zz":"operator"}`)); err != nil {
		t.Fatal(err)
	}
	_, out := dave.do("GET", base, nil)
	var got msgDraftOut
	json.Unmarshal([]byte(out), &got)
	if len(got.Pieces) != 1 || !got.Pieces[0].Masked {
		t.Errorf("photo of an unknown cluster: %s", out)
	}
}

func storePiece(draft int64, cluster, roles string) store.MessagePiece {
	return store.MessagePiece{Draft: draft, Kind: "topic", Clusters: `["` + cluster + `"]`, Roles: roles, At: 1700000000000, Title: "t", Facts: `{}`}
}

// An entry of the journal that names clusters is read by whoever operates every one of them, a super administrator excepted.
func TestComposeAuditEntryNamingClustersIsReadByTheirOperatorsOnly(t *testing.T) {
	r, _, _ := composeRig(t)
	r.addLocal("dave", auth.RoleOperator, map[string]auth.Role{"b": auth.RoleReader}) // global operator, b only read
	r.addLocal("erin", auth.RoleOperator, nil)
	r.st.Audit(context.Background(), "alice", "alert.message", "", map[string]any{"clusters": []string{"a", "b"}, "recipients": []string{"x@example"}})
	r.st.Audit(context.Background(), "alice", "alert.message_export", "", map[string]any{"clusters": []string{"a"}})
	r.st.Audit(context.Background(), "alice", "alert.message", "", map[string]any{"clusters": []string{}, "recipients": []string{"x@example"}}) // a free mail: its author alone
	count := func(p *person) int {
		_, out := p.do("GET", "/api/v1/audit?limit=100", nil)
		return strings.Count(out, `"action":"alert.message`)
	}
	if n := count(r.must("dave", localPassword)); n != 1 {
		t.Errorf("an operator of a, reader of b, reads %d entries of messages, want only the one of a", n)
	}
	if n := count(r.must("erin", localPassword)); n != 2 {
		t.Errorf("an operator of all reads %d, want 2 (a free mail is its author's)", n)
	}
}

// A reader previews the sheet and is given no token: promoted later, he would send to addresses he was never shown.
func TestComposePreviewGivesNoTokenToAReader(t *testing.T) {
	r, _, bob := composeRig(t)
	withRelay(t, r)
	_, out := bob.do("POST", "/api/v1/messages/drafts", map[string]any{"subject": "Hello", "channels": []string{"mail"}})
	var d msgDraftOut
	json.Unmarshal([]byte(out), &d)
	status, pv := previewOf(t, bob, "/api/v1/messages/drafts/"+itoa(d.ID))
	if status != 200 || pv.Token != "" || pv.Count != 1 || len(pv.Recipients) != 0 {
		t.Errorf("reader's preview: %d %+v", status, pv)
	}
	if got, _ := r.st.MessageDraft(context.Background(), d.ID); got.SeenToken != "" {
		t.Errorf("a reading was kept: %q", got.SeenToken)
	}
}

// A failure of the base while the photos are read is told, not shown as a draft without photos.
func TestComposeDraftTellsTheFailureOfItsPhotos(t *testing.T) {
	r, alice, _ := composeRig(t)
	d, base := reviewDraft(t, alice)
	if _, err := r.st.Meta.Exec(`DROP TABLE message_piece`); err != nil {
		t.Fatal(err)
	}
	if status, out := alice.do("GET", base, nil); status != 500 {
		t.Errorf("draft %d without its table of photos: %d %s", d.ID, status, out)
	}
}

// A photo of a screen carries lines, never a bar nor an image, and is never of a screen of messages.
func TestComposePieceOfAScreenCarriesLinesOnly(t *testing.T) {
	_, alice, _ := composeRig(t)
	_, base := reviewDraft(t, alice)
	screen := func(extra map[string]any) (int, string) {
		b := photo("screen", "a")
		b["link"] = "/c/a/streams?at=5"
		for k, v := range extra {
			b[k] = v
		}
		return alice.do("POST", base+"/pieces", b)
	}
	if status, out := screen(nil); status != 201 || !strings.Contains(out, `"lines":["partition 7 stuck"]`) {
		t.Fatalf("screen with lines: %d %s", status, out)
	}
	for name, c := range map[string]struct {
		extra  map[string]any
		status int
	}{
		"image":              {map[string]any{"image": pngBytes(t)}, 400},
		"bar":                {map[string]any{"bars": []map[string]any{{"label": "x", "value": 1}}}, 400},
		"screen of messages": {map[string]any{"link": "/c/a/messages?at=5"}, 400},
		"tab of messages":    {map[string]any{"link": "/c/a/t/x?tab=messages"}, 400},
		"cluster not seen":   {map[string]any{"clusters": []string{"zz"}, "link": "/c/zz/streams"}, 404},
	} {
		if status, out := screen(c.extra); status != c.status {
			t.Errorf("screen with %s: %d %s", name, status, out)
		}
	}
}
