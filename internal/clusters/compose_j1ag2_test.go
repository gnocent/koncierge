package clusters

import (
	"context"
	"encoding/json"
	"strings"
	"sync/atomic"
	"testing"

	"koncierge/internal/auth"
	"koncierge/internal/store"
)

// breakLineEnds makes every end of a line of the log fail (a base that is busy) until the returned function is called.
func breakLineEnds(t *testing.T, r *rolesRig) (restore func()) {
	t.Helper()
	if _, err := r.st.Meta.Exec(`CREATE TRIGGER j1ag2_busy BEFORE UPDATE ON message_sent BEGIN SELECT RAISE(ABORT, 'busy'); END`); err != nil {
		t.Fatal(err)
	}
	return func() {
		if _, err := r.st.Meta.Exec(`DROP TRIGGER IF EXISTS j1ag2_busy`); err != nil {
			t.Fatal(err)
		}
	}
}

// The end of the line is tried again with a pause between the tries (here the base is busy for two of them): the mail went, and the log says so.
func TestComposeSendEndOfLineIsTriedAgainWithAPause(t *testing.T) {
	r, alice, _ := composeRig(t)
	withRelay(t, r)
	restore := breakLineEnds(t, r)
	var pauses atomic.Int32
	r.reg.finishPause = func(try int) {
		if pauses.Add(1) == 2 {
			restore()
		}
	}
	_, base := readyDraft(t, alice, "mail")
	_, pv := previewOf(t, alice, base)
	status, out := sendWith(t, alice, base, pv.Token)
	if status != 200 || strings.Contains(out, "log_incomplete") {
		t.Fatalf("send: %d %s", status, out)
	}
	if lines, _ := r.st.MessageSents(context.Background(), 0, 0); len(lines) != 1 || lines[0].State != "sent" || pauses.Load() != 2 {
		t.Errorf("log: %+v, %d pauses", lines, pauses.Load())
	}
}

// The relay refused, the end of the line could not be written, Koncierge stopped: the token knows the relay refused, so the line is failed
// at the start (the draft is free again), not unknown.
func TestComposeRecoverFinishesAsFailedWhatTheTokenSaysRefused(t *testing.T) {
	r, alice, _ := composeRig(t)
	sink, _ := withRelay(t, r)
	sink.refuse.Store(true)
	restore := breakLineEnds(t, r)
	r.reg.finishPause = func(int) {}
	_, base := readyDraft(t, alice, "mail")
	_, pv := previewOf(t, alice, base)
	if status, out := sendWith(t, alice, base, pv.Token); status != 502 || !strings.Contains(out, "log_incomplete") && !strings.Contains(out, "could not be completed") {
		t.Fatalf("send: %d %s", status, out)
	}
	lines, _ := r.st.MessageSents(context.Background(), 0, 0)
	if len(lines) != 1 || lines[0].State != "sending" {
		t.Fatalf("the line is not left sending: %+v", lines)
	}
	restore()
	// a line cut before any answer (no token that failed) stays unknown
	cut, err := r.st.BeginMessageSent(context.Background(), storeLine())
	if err != nil {
		t.Fatal(err)
	}
	r.reg.RecoverSends(context.Background())
	got, _ := r.st.MessageSent(context.Background(), lines[0].ID)
	if got.State != "failed" || got.Reason == "" {
		t.Errorf("the refused line: %+v", got)
	}
	if other, _ := r.st.MessageSent(context.Background(), cut.ID); other.State != "unknown" {
		t.Errorf("the cut line: %+v", other)
	}
	if _, out := alice.do("GET", base, nil); strings.Contains(out, `"sent_state":"unknown"`) || strings.Contains(out, `"sent_state":"sending"`) {
		t.Errorf("the draft stays locked: %s", out)
	}
}

// A cluster the author no longer sees is not named in the preview.
func TestComposePreviewNamesNoClusterTheAuthorDoesNotSee(t *testing.T) {
	r, alice, _ := composeRig(t)
	withRelay(t, r)
	d, base := readyDraft(t, alice, "mail")
	// the draft is about a cluster, then the author loses it
	if _, err := r.st.Meta.Exec(`UPDATE message_draft SET about = ? WHERE id = ?`, `[{"cluster":"a","episode":1}]`, d.ID); err != nil {
		t.Fatal(err)
	}
	if err := r.st.UpdateUserRoles(context.Background(), "alice", auth.RoleName(auth.RoleNone), map[string]string{"b": "reader"}); err != nil {
		t.Fatal(err)
	}
	status, v := previewOf(t, alice, base)
	if status != 200 {
		t.Fatalf("preview: %d", status)
	}
	if v.Clusters == nil {
		t.Errorf("clusters is not a list")
	}
	for _, c := range v.Clusters {
		if c == "a" {
			t.Errorf("the hidden cluster is named: %v", v.Clusters)
		}
	}
}

// The journal: a line of a cluster that left the configuration is read by the super administrators and the author only; the page is
// filled from older lines when the newer ones are not the caller's (looked at by batches, without their texts).
func TestComposeSentJournalRemovedClusterAndPaging(t *testing.T) {
	r, alice, bob := composeRig(t)
	r.addLocal("carol", auth.RoleNone, map[string]auth.Role{"a": auth.RoleOperator, "b": auth.RoleOperator})
	carol := r.must("carol", localPassword)
	add := func(author, subject, clusters string) {
		t.Helper()
		if _, err := r.st.BeginMessageSent(context.Background(), store.MessageSent{Author: author, Subject: subject, Text: "text of " + subject, Pieces: "[]", Channels: "[]",
			Recipients: "[]", Clusters: clusters}); err != nil {
			t.Fatal(err)
		}
	}
	read := func(p *person, q string) []string {
		t.Helper()
		status, out := p.do("GET", "/api/v1/messages/sent"+q, nil)
		var got struct{ Items []sentOut }
		if status != 200 || json.Unmarshal([]byte(out), &got) != nil {
			t.Fatalf("journal: %d %s", status, out)
		}
		if strings.Contains(out, `"detail"`) {
			t.Errorf("the journal gives the raw detail of the relay: %s", out)
		}
		var s []string
		for _, it := range got.Items {
			s = append(s, it.Subject+"="+it.Text)
		}
		return s
	}
	add("alice", "gone", `["removed"]`)
	if _, err := r.st.Meta.Exec(`UPDATE message_sent SET detail = 'dial tcp 10.1.2.3:25: refused' WHERE subject = 'gone'`); err != nil {
		t.Fatal(err)
	}
	if got := read(alice, ""); len(got) != 1 || got[0] != "gone=text of gone" {
		t.Errorf("the author: %v", got)
	}
	if got := read(carol, ""); len(got) != 0 {
		t.Errorf("an operator of the others reads a removed cluster: %v", got)
	}
	if got := read(bob, ""); len(got) != 0 {
		t.Errorf("a reader: %v", got)
	}
	// a removed cluster does not hide the others: alice, author, only reads b, so the line she wrote naming both stays closed to her
	add("alice", "mixed", `["removed","b"]`)
	add("carol", "mixed2", `["removed","b"]`)
	if got := read(alice, ""); len(got) != 1 || got[0] != "gone=text of gone" {
		t.Errorf("an author who only reads b reads a line that names it: %v", got)
	}
	if got := read(carol, ""); len(got) != 1 || got[0] != "mixed2=text of mixed2" {
		t.Errorf("carol operates b and wrote it: %v", got)
	}
	// more of carol's lines than a batch, newer than alice's: alice's limit of 3 is filled from the older ones
	for i := 0; i < sentBatch+50; i++ {
		add("carol", "carol", `["a","b"]`)
	}
	for i := 0; i < 5; i++ {
		add("alice", "old", `["a"]`)
	}
	if _, err := r.st.Meta.Exec(`UPDATE message_sent SET at_ms = id WHERE subject IN ('old', 'gone')`); err != nil {
		t.Fatal(err)
	}
	if _, err := r.st.Meta.Exec(`UPDATE message_sent SET at_ms = id + 1000000 WHERE subject = 'carol'`); err != nil {
		t.Fatal(err)
	}
	if got := read(alice, "?limit=3"); len(got) != 3 || got[0] != "old=text of old" {
		t.Errorf("the page of alice: %v", got)
	}
}

// The relay took the message, the end of the line could not be written, Koncierge stopped: the token is done, so the line is sent at the start.
func TestComposeRecoverFinishesAsSentWhatTheTokenSaysDone(t *testing.T) {
	r, alice, _ := composeRig(t)
	withRelay(t, r)
	restore := breakLineEnds(t, r)
	r.reg.finishPause = func(int) {}
	_, base := readyDraft(t, alice, "mail")
	_, pv := previewOf(t, alice, base)
	if status, out := sendWith(t, alice, base, pv.Token); status != 200 {
		t.Fatalf("send: %d %s", status, out)
	}
	lines, _ := r.st.MessageSents(context.Background(), 0, 0)
	if len(lines) != 1 || lines[0].State != "sending" {
		t.Fatalf("the line is not left sending: %+v", lines)
	}
	restore()
	r.reg.RecoverSends(context.Background())
	if got, _ := r.st.MessageSent(context.Background(), lines[0].ID); got.State != "sent" || got.At != lines[0].At {
		t.Errorf("the line: %+v", got)
	}
}

// A line left sending by a write that failed is ended by what its token says when the draft is read, without waiting for a start: a refusal
// frees the draft, a relay that took it makes it sent.
func TestComposeReadEndsALineLeftSendingByItsToken(t *testing.T) {
	for _, refuse := range []bool{true, false} {
		r, alice, _ := composeRig(t)
		sink, _ := withRelay(t, r)
		sink.refuse.Store(refuse)
		restore := breakLineEnds(t, r)
		r.reg.finishPause = func(int) {}
		_, base := readyDraft(t, alice, "mail")
		_, pv := previewOf(t, alice, base)
		sendWith(t, alice, base, pv.Token)
		if _, out := alice.do("GET", base, nil); !strings.Contains(out, `"sent_state":"sending"`) {
			t.Fatalf("refuse=%v: the line is not left sending while the base is busy: %s", refuse, out)
		}
		restore()
		_, out := alice.do("GET", base, nil)
		if strings.Contains(out, `"sent_state":"sending"`) || refuse == strings.Contains(out, `"sent_state":"sent"`) {
			t.Errorf("refuse=%v: the draft read after the base is back: %s", refuse, out)
		}
		lines, _ := r.st.MessageSents(context.Background(), 0, 0)
		if len(lines) != 1 || (refuse && lines[0].State != "failed") || (!refuse && lines[0].State != "sent") {
			t.Errorf("refuse=%v: the line: %+v", refuse, lines)
		}
	}
}

// The draft, read or listed, does not name an alert on a cluster the author no longer sees.
func TestComposeDraftNamesNoClusterTheAuthorDoesNotSee(t *testing.T) {
	r, alice, _ := composeRig(t)
	d, base := readyDraft(t, alice, "mail")
	if _, err := r.st.Meta.Exec(`UPDATE message_draft SET about = ? WHERE id = ?`, `[{"cluster":"a","episode":1}]`, d.ID); err != nil {
		t.Fatal(err)
	}
	if _, out := alice.do("GET", base, nil); !strings.Contains(out, `"cluster":"a"`) {
		t.Fatalf("the author who sees it is not told: %s", out)
	}
	if err := r.st.UpdateUserRoles(context.Background(), "alice", auth.RoleName(auth.RoleNone), map[string]string{"b": "reader"}); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{base, "/api/v1/messages/drafts"} {
		if _, out := alice.do("GET", path, nil); strings.Contains(out, `"cluster":"a"`) {
			t.Errorf("%s names a hidden cluster: %s", path, out)
		}
	}
}

// A line sending whose token is still started (the send may be in hand) is not touched by a read: it stays sending.
func TestComposeReadLeavesSendingWhatTheTokenHasNotEnded(t *testing.T) {
	r, alice, _ := composeRig(t)
	sink, _ := withRelay(t, r)
	sink.refuse.Store(true)
	restore := breakLineEnds(t, r)
	r.reg.finishPause = func(int) {}
	_, base := readyDraft(t, alice, "mail")
	_, pv := previewOf(t, alice, base)
	sendWith(t, alice, base, pv.Token)
	if _, err := r.st.Meta.Exec(`UPDATE exec_token SET state = 'started'`); err != nil {
		t.Fatal(err)
	}
	restore()
	if _, out := alice.do("GET", base, nil); !strings.Contains(out, `"sent_state":"sending"`) {
		t.Errorf("a send that may be in hand is no longer sending: %s", out)
	}
	if lines, _ := r.st.MessageSents(context.Background(), 0, 0); len(lines) != 1 || lines[0].State != "sending" {
		t.Errorf("the line: %+v", lines)
	}
}
