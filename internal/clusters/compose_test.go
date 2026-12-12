package clusters

import (
	"bytes"
	"context"
	"encoding/json"
	"image"
	"image/png"
	"net/http"
	"strings"
	"testing"

	"koncierge/internal/auth"
)

func composeRig(t *testing.T) (*rolesRig, *person, *person) {
	t.Helper()
	r := serveRoles(t, localClusters)
	r.addLocal("alice", auth.RoleNone, map[string]auth.Role{"a": auth.RoleOperator, "b": auth.RoleReader})
	r.addLocal("bob", auth.RoleNone, map[string]auth.Role{"b": auth.RoleReader})
	return r, r.must("alice", localPassword), r.must("bob", localPassword)
}

func msgDraftsOf(t *testing.T, p *person) []msgDraftOut {
	t.Helper()
	status, out := p.do("GET", "/api/v1/messages/drafts", nil)
	if status != 200 {
		t.Fatalf("list: %d %s", status, out)
	}
	var page struct{ Items []msgDraftOut }
	if err := json.Unmarshal([]byte(out), &page); err != nil {
		t.Fatal(err)
	}
	return page.Items
}

func TestComposeDraftCreateListRead(t *testing.T) {
	_, alice, bob := composeRig(t)
	status, out := alice.do("POST", "/api/v1/messages/drafts", map[string]any{
		"lang": "fr", "subject": "Retard‮ de\nbilling", "body": "ligne 1\nligne 2", "channels": []string{"mail:ops"},
		"about": []map[string]any{{"cluster": "a", "episode": 3}},
	})
	if status != 201 {
		t.Fatalf("create: %d %s", status, out)
	}
	var d msgDraftOut
	json.Unmarshal([]byte(out), &d)
	if d.Subject != "Retard de billing" || d.Rev != 1 || d.Lang != "fr" || len(d.Channels) != 1 || len(d.About) != 1 {
		t.Errorf("draft: %+v", d)
	}
	if got := msgDraftsOf(t, alice); len(got) != 1 || got[0].ID != d.ID {
		t.Errorf("alice lists %+v", got)
	}
	if status, _ := alice.do("GET", "/api/v1/messages/drafts/"+itoa(d.ID), nil); status != 200 {
		t.Errorf("read own: %d", status)
	}
	// Private to the author: another account lists none and reads it as unknown.
	if got := msgDraftsOf(t, bob); len(got) != 0 {
		t.Errorf("bob lists %+v", got)
	}
	if status, _ := bob.do("GET", "/api/v1/messages/drafts/"+itoa(d.ID), nil); status != 404 {
		t.Errorf("read of another account: %d", status)
	}
	if status, _ := alice.do("GET", "/api/v1/messages/drafts/999", nil); status != 404 {
		t.Errorf("unknown: %d", status)
	}
	// An alert on a cluster that the author does not see, a bad language, a text too long.
	for name, body := range map[string]map[string]any{
		"hidden cluster": {"about": []map[string]any{{"cluster": "c", "episode": 1}}},
		"unknown":        {"about": []map[string]any{{"cluster": "zz", "episode": 1}}},
		"language":       {"lang": "de"},
	} {
		if status, out := alice.do("POST", "/api/v1/messages/drafts", body); status != 400 {
			t.Errorf("%s: %d %s", name, status, out)
		}
	}
	long := make([]byte, 9000)
	for i := range long {
		long[i] = 'x'
	}
	if status, _ := alice.do("POST", "/api/v1/messages/drafts", map[string]any{"body": string(long)}); status != 400 {
		t.Errorf("long body: %d", status)
	}
}

func TestComposeDraftChangeAndErase(t *testing.T) {
	_, alice, bob := composeRig(t)
	_, out := alice.do("POST", "/api/v1/messages/drafts", map[string]any{"subject": "one", "body": "text"})
	var d msgDraftOut
	json.Unmarshal([]byte(out), &d)
	path := "/api/v1/messages/drafts/" + itoa(d.ID)

	// Another account can neither change nor erase it: it does not exist for it, and nothing moved.
	if status, _ := bob.do("PUT", path, map[string]any{"rev": d.Rev, "subject": "stolen"}); status != 404 {
		t.Errorf("change by another account: %d", status)
	}
	if status := erase(bob, path); status != 404 {
		t.Errorf("erase by another account: %d", status)
	}
	if got := msgDraftsOf(t, alice); len(got) != 1 || got[0].Subject != "one" || got[0].Rev != 1 {
		t.Fatalf("after the attempts of another account: %+v", got)
	}

	// A change keeps what it does not say, raises the revision; a stale revision is refused.
	status, out := alice.do("PUT", path, map[string]any{"rev": 1, "subject": "two"})
	json.Unmarshal([]byte(out), &d)
	if status != 200 || d.Subject != "two" || d.Body != "text" || d.Rev != 2 {
		t.Errorf("change: %d %s", status, out)
	}
	if status, _ := alice.do("PUT", path, map[string]any{"rev": 1, "subject": "late"}); status != 409 {
		t.Errorf("stale: %d", status)
	}
	if status, _ := alice.do("PUT", path, map[string]any{"subject": "no rev"}); status != 400 {
		t.Errorf("without rev: %d", status)
	}
	if status, _ := alice.do("PUT", path, map[string]any{"rev": 2, "about": []map[string]any{{"cluster": "c", "episode": 1}}}); status != 400 {
		t.Errorf("hidden cluster: %d", status)
	}

	if status := erase(alice, path); status != 204 {
		t.Errorf("erase: %d", status)
	}
	if status, _ := alice.do("GET", path, nil); status != 404 {
		t.Errorf("read after erase: %d", status)
	}
	if status := erase(alice, path); status != 404 {
		t.Errorf("erase twice: %d", status)
	}
}

// erase sends a DELETE as the person (the header that the routes that change something ask for) and gives the status.
func erase(p *person, path string) int {
	p.r.t.Helper()
	req, _ := http.NewRequest("DELETE", p.r.srv.URL+path, nil)
	req.Header.Set("X-CSRF-Token", p.csrf)
	req.Header.Set("X-Requested-With", "koncierge")
	resp, err := p.http.Do(req)
	if err != nil {
		p.r.t.Fatal(err)
	}
	resp.Body.Close()
	return resp.StatusCode
}

func pngBytes(t *testing.T) []byte {
	t.Helper()
	var b bytes.Buffer
	if err := png.Encode(&b, image.NewRGBA(image.Rect(0, 0, 8, 8))); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

func photo(kind string, clusters ...string) map[string]any {
	return map[string]any{"kind": kind, "clusters": clusters, "at": 1700000000000, "title": "Lag of billing", "lines": []string{"partition 7 stuck"}}
}

func TestComposePieceAdd(t *testing.T) {
	_, alice, bob := composeRig(t)
	_, out := alice.do("POST", "/api/v1/messages/drafts", map[string]any{})
	var d msgDraftOut
	json.Unmarshal([]byte(out), &d)
	path := "/api/v1/messages/drafts/" + itoa(d.ID) + "/pieces"

	body := photo("topic", "a", "b")
	body["link"] = "/c/a/t/t?at=5&win=1h&value=secret&foo=1"
	body["image"] = pngBytes(t)
	status, out := alice.do("POST", path, body)
	var p pieceOut
	json.Unmarshal([]byte(out), &p)
	if status != 201 || p.Link != "/c/a/t/t?at=5&win=1h" || !p.HasImage || len(p.Clusters) != 2 {
		t.Fatalf("add: %d %s", status, out)
	}
	roles, _ := alice.r.st.MessagePiece(context.Background(), p.ID)
	if roles.Roles != `{"a":"operator","b":"reader"}` {
		t.Errorf("roles noted: %s", roles.Roles)
	}
	// The screens of messages keep no parameter.
	body = map[string]any{"kind": "view", "clusters": []string{"a"}, "at": 1700000000000, "title": "Messages"}
	body["link"] = "/c/a/messages?value=secret&key=k&at=5"
	if status, out := alice.do("POST", path, body); status != 201 || !strings.Contains(out, `"link":"/c/a/messages"`) {
		t.Errorf("messages link: %d %s", status, out)
	}
	if status, _ := alice.do("POST", path, photo("fleet")); status != 201 {
		t.Errorf("fleet without cluster: %d", status)
	}
	for name, body := range map[string]map[string]any{
		"issue without cluster": photo("issue"),
		"cluster hidden":        photo("issue", "c"),
		"cluster unknown":       photo("issue", "zz"),
		"one of two hidden":     photo("topic", "a", "c"),
	} {
		want := 404
		if name == "issue without cluster" {
			want = 400
		}
		if status, out := alice.do("POST", path, body); status != want {
			t.Errorf("%s: %d %s", name, status, out)
		}
	}
	bad := photo("issue", "a")
	bad["image"] = []byte("<svg xmlns='http://www.w3.org/2000/svg'/>")
	if status, _ := alice.do("POST", path, bad); status != 400 {
		t.Errorf("svg image: %d", status)
	}
	if status, _ := bob.do("POST", path, photo("issue", "b")); status != 404 {
		t.Errorf("photo on the draft of another account: %d", status)
	}
	status, out = alice.do("GET", "/api/v1/messages/drafts/"+itoa(d.ID), nil)
	var got msgDraftOut
	json.Unmarshal([]byte(out), &got)
	if status != 200 || len(got.Pieces) != 3 {
		t.Errorf("read with its photos: %d %s", status, out)
	}
	for len(got.Pieces) < 12 {
		alice.do("POST", path, photo("issue", "a"))
		got.Pieces = append(got.Pieces, pieceOut{})
	}
	if status, _ := alice.do("POST", path, photo("issue", "a")); status != 409 {
		t.Errorf("13th photo: %d", status)
	}
}

func TestComposePieceChangeEraseImageAndMask(t *testing.T) {
	r, alice, bob := composeRig(t)
	_, out := alice.do("POST", "/api/v1/messages/drafts", map[string]any{})
	var d msgDraftOut
	json.Unmarshal([]byte(out), &d)
	base := "/api/v1/messages/drafts/" + itoa(d.ID) + "/pieces"
	add := func(body map[string]any) pieceOut {
		_, out := alice.do("POST", base, body)
		var p pieceOut
		json.Unmarshal([]byte(out), &p)
		return p
	}
	withImage := photo("topic", "a")
	withImage["image"] = pngBytes(t)
	onA, onB, plain := add(withImage), add(photo("topic", "b")), add(photo("fleet"))
	path := func(p pieceOut) string { return base + "/" + itoa(p.ID) }

	status, out := alice.do("PUT", path(onA), map[string]any{"kept": false, "note": "to see\nfirst"})
	if status != 200 || !strings.Contains(out, `"kept":false`) || !strings.Contains(out, `"note":"to see\nfirst"`) {
		t.Errorf("change: %d %s", status, out)
	}
	if status, out := alice.do("GET", path(onA)+"/image", nil); status != 200 || !strings.HasPrefix(out, "\x89PNG") {
		t.Errorf("image: %d", status)
	}
	if status, _ := alice.do("GET", path(plain)+"/image", nil); status != 404 {
		t.Errorf("no image: %d", status)
	}
	// Another account: neither the draft nor its photos exist for it.
	for _, c := range []struct{ m, p string }{{"PUT", path(onA)}, {"GET", path(onA) + "/image"}, {"DELETE", path(onA)}} {
		var status int
		if c.m == "DELETE" {
			status = erase(bob, c.p)
		} else {
			status, _ = bob.do(c.m, c.p, map[string]any{"kept": true})
		}
		if status != 404 {
			t.Errorf("%s by another account: %d", c.m, status)
		}
	}

	// Alice becomes a reader of a: the photo taken as its operator is held back; the one on b, where she was a reader, is not.
	if err := r.st.UpdateUserRoles(context.Background(), "alice", auth.RoleName(auth.RoleNone), map[string]string{"a": "reader", "b": "reader"}); err != nil {
		t.Fatal(err)
	}
	_, out = alice.do("GET", "/api/v1/messages/drafts/"+itoa(d.ID), nil)
	var got msgDraftOut
	json.Unmarshal([]byte(out), &got)
	byID := map[int64]pieceOut{}
	for _, p := range got.Pieces {
		byID[p.ID] = p
	}
	if m := byID[onA.ID]; !m.Masked || m.Title != "" || len(m.Lines) != 0 || m.HasImage || m.Object != "" {
		t.Errorf("photo of a: %+v", m)
	}
	if m := byID[onB.ID]; m.Masked || m.Title == "" {
		t.Errorf("photo of b: %+v", m)
	}
	if status, _ := alice.do("GET", path(onA)+"/image", nil); status != 403 {
		t.Errorf("image of a masked photo: %d", status)
	}
	if status, _ := alice.do("PUT", path(onA), map[string]any{"kept": true}); status != 403 {
		t.Errorf("change of a masked photo: %d", status)
	}
	if status := erase(alice, path(onA)); status != 204 {
		t.Errorf("erase of a masked photo: %d", status)
	}
	if status := erase(alice, path(plain)); status != 204 {
		t.Errorf("erase: %d", status)
	}
}

// The object a photo names belongs to the first cluster when its last reading knows it.
func TestComposePieceObjectBelongsToTheFirstCluster(t *testing.T) {
	r, alice, _ := composeRig(t)
	_, out := alice.do("POST", "/api/v1/messages/drafts", map[string]any{})
	var d msgDraftOut
	json.Unmarshal([]byte(out), &d)
	path := "/api/v1/messages/drafts/" + itoa(d.ID) + "/pieces"
	c, _ := r.reg.Get("a")
	topo := c.coll.Latest().Topology
	if topo == nil || len(topo.Topics) == 0 || len(topo.Groups) == 0 || len(topo.Brokers) == 0 {
		t.Skip("the simulated cluster has no reading yet")
	}
	with := func(kind, object string) int {
		b := photo(kind, "a")
		b["object"] = object
		status, _ := alice.do("POST", path, b)
		return status
	}
	for kind, object := range map[string]string{"topic": topo.Topics[0].Name, "group": topo.Groups[0].Name, "broker": itoa(int64(topo.Brokers[0].ID))} {
		if got := with(kind, object); got != 201 {
			t.Errorf("%s %s known: %d", kind, object, got)
		}
		if got := with(kind, "nothing-like-it-9999"); kind != "broker" && got != 404 {
			t.Errorf("%s unknown: %d", kind, got)
		}
	}
	if got := with("broker", "9999"); got != 404 {
		t.Errorf("broker unknown: %d", got)
	}
	// Another kind names what it likes (an alert, a view).
	if got := with("issue", "free-name"); got != 201 {
		t.Errorf("issue: %d", got)
	}
}
