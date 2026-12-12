package clusters

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"koncierge/internal/config"
	"koncierge/internal/store"
)

func sendWith(t *testing.T, p *person, base, token string) (int, string) {
	t.Helper()
	return p.do("POST", base+"/send", map[string]any{"token": token})
}

func composeAudits(t *testing.T, r *rolesRig) []string {
	t.Helper()
	all, _ := r.st.Audits(context.Background(), 100, 0)
	out := []string{}
	for _, a := range all {
		out = append(out, a.Action)
	}
	return out
}

func TestComposeSendGoesOnceAndTheSecondClickGetsTheFirstResult(t *testing.T) {
	r, alice, _ := composeRig(t)
	sink, _ := withRelay(t, r)
	_, base := readyDraft(t, alice, "mail")
	_, pv := previewOf(t, alice, base)
	status, out := sendWith(t, alice, base, pv.Token)
	if status != 200 || !strings.Contains(out, `"state":"sent"`) {
		t.Fatalf("send: %d %s", status, out)
	}
	if got := sink.got(); len(got) != 1 || !strings.Contains(got[0], "oncall@example") || !strings.Contains(got[0], "Billing lag") {
		t.Fatalf("mails received: %q", got)
	}
	lines, _ := r.st.MessageSents(context.Background(), 0, 0)
	if len(lines) != 1 || lines[0].State != "sent" || lines[0].Audit == 0 || lines[0].Author != "alice" || !strings.Contains(lines[0].Recipients, "oncall@example") {
		t.Errorf("log: %+v", lines)
	}
	if acts := strings.Join(composeAudits(t, r), " "); !strings.Contains(acts, "alert.message") {
		t.Errorf("journal: %s", acts)
	}
	// the second click, and a third after the draft changed: the first result, no new mail
	for i := 0; i < 2; i++ {
		status, out = sendWith(t, alice, base, pv.Token)
		if status != 200 || !strings.Contains(out, `"replayed":true`) || !strings.Contains(out, `"state":"sent"`) {
			t.Errorf("second click %d: %d %s", i, status, out)
		}
		alice.do("PUT", base, map[string]any{"body": "changed", "rev": revOf(t, alice, base)})
	}
	if n := len(sink.got()); n != 1 {
		t.Errorf("%d mails received", n)
	}
	if lines, _ := r.st.MessageSents(context.Background(), 0, 0); len(lines) != 1 {
		t.Errorf("%d lines", len(lines))
	}
}

func TestComposeSendRights(t *testing.T) {
	r, alice, bob := composeRig(t)
	sink, _ := withRelay(t, r)
	// a reader's free message: previewed, never sent
	_, out := bob.do("POST", "/api/v1/messages/drafts", map[string]any{"subject": "Hello", "channels": []string{"mail"}})
	var bd msgDraftOut
	json.Unmarshal([]byte(out), &bd)
	bbase := "/api/v1/messages/drafts/" + itoa(bd.ID)
	_, bpv := previewOf(t, bob, bbase)
	if status, out := sendWith(t, bob, bbase, bpv.Token); status != 403 {
		t.Errorf("a reader sends a free message: %d %s", status, out)
	}
	// an operator of a who names b, where she reads: refused, and the token is not burned
	_, base := readyDraft(t, alice, "mail")
	token := previewThenLoseB(t, r, alice, base)
	if status, out := sendWith(t, alice, base, token); status != 403 {
		t.Errorf("a cluster she only reads: %d %s", status, out)
	}
	if len(sink.got()) != 0 {
		t.Error("a mail went")
	}
	if lines, _ := r.st.MessageSents(context.Background(), 0, 0); len(lines) != 0 {
		t.Errorf("lines: %+v", lines)
	}
	// a reader cannot send, whatever the draft or the token
	if status, _ := sendWith(t, bob, base, token); status != 403 {
		t.Errorf("another account: %d", status)
	}
}

func TestComposeSendRefusesWhatTheReadingDoesNotCover(t *testing.T) {
	r, alice, _ := composeRig(t)
	sink, eng := withRelay(t, r)
	_, base := readyDraft(t, alice, "mail", "team:pay:mail")
	if status, _ := sendWith(t, alice, base, ""); status != 400 {
		t.Errorf("no token: %d", status)
	}
	if status, _ := sendWith(t, alice, base, "a.1.b"); status != 409 {
		t.Errorf("no preview: %d", status)
	}
	_, pv := previewOf(t, alice, base)
	if status, _ := sendWith(t, alice, base, pv.Token+"x"); status != 409 {
		t.Errorf("another token: %d", status)
	}
	// the team changes after the preview: relisted, not sent
	eng.SetTeams([]config.Team{{Name: "pay", Mail: config.TeamMail{To: []string{"other@example"}}}})
	if status, out := sendWith(t, alice, base, pv.Token); status != 409 || !strings.Contains(out, "changed") {
		t.Errorf("team changed: %d %s", status, out)
	}
	// the draft changes after the preview
	_, pv = previewOf(t, alice, base)
	alice.do("PUT", base, map[string]any{"subject": "Other", "rev": revOf(t, alice, base)})
	if status, out := sendWith(t, alice, base, pv.Token); status != 409 || !strings.Contains(out, "preview_stale") {
		t.Errorf("draft changed: %d %s", status, out)
	}
	if len(sink.got()) != 0 {
		t.Error("a mail went")
	}
}

func storeLine() store.MessageSent {
	return store.MessageSent{Author: "alice", Subject: "s", Text: "t", Pieces: "[]", Channels: "[]", Recipients: "[]", Clusters: "[]", Audit: 1}
}

func TestComposeSendReplayNeedsTheTokenOfThisDraftAndSurvivesItsErasure(t *testing.T) {
	r, alice, _ := composeRig(t)
	sink, _ := withRelay(t, r)
	_, base1 := readyDraft(t, alice, "mail")
	_, base2 := readyDraft(t, alice, "mail")
	_, pv1 := previewOf(t, alice, base1)
	_, pv2 := previewOf(t, alice, base2)
	if status, out := sendWith(t, alice, base1, pv1.Token); status != 200 {
		t.Fatalf("send 1: %d %s", status, out)
	}
	// the consumed token of the first draft, posted on the second: not an answer, and the second never went
	if status, out := sendWith(t, alice, base2, pv1.Token); status == 200 || strings.Contains(out, `"replayed"`) {
		t.Errorf("replay on another draft: %d %s", status, out)
	}
	if n := len(sink.got()); n != 1 {
		t.Errorf("%d mails", n)
	}
	// the second still goes with its own token
	if status, out := sendWith(t, alice, base2, pv2.Token); status != 200 || strings.Contains(out, `"replayed"`) {
		t.Errorf("send 2: %d %s", status, out)
	}
	// the draft erased between two clicks: the second click gets the first result, not a 404
	if status := erase(alice, base1); status != 204 {
		t.Fatalf("erase: %d", status)
	}
	if status, out := sendWith(t, alice, base1, pv1.Token); status != 200 || !strings.Contains(out, `"replayed":true`) {
		t.Errorf("replay after the erasure: %d %s", status, out)
	}
}
