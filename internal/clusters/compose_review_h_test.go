package clusters

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"koncierge/internal/auth"
)

// lastMessageEntry gives the details of the entry of the journal for a composed message ("alert.message").
func lastMessageEntry(t *testing.T, r *rolesRig, action string) string {
	t.Helper()
	all, _ := r.st.Audits(context.Background(), 100, 0)
	for _, a := range all {
		if a.Action == action {
			return string(a.Details)
		}
	}
	t.Fatalf("no entry %s", action)
	return ""
}

func TestComposeAuditNamesAndResults(t *testing.T) {
	for _, c := range []struct{ result string }{{"sent"}, {"refused"}, {"unknown"}} {
		t.Run(c.result, func(t *testing.T) {
			r, alice, _ := composeRig(t)
			sink, _ := withRelay(t, r)
			sink.refuse.Store(c.result == "refused")
			sink.drop.Store(c.result == "unknown")
			_, base := readyDraft(t, alice, "mail")
			_, pv := previewOf(t, alice, base)
			sendWith(t, alice, base, pv.Token)
			if d := lastMessageEntry(t, r, "alert.message"); !strings.Contains(d, `"result":"`+c.result+`"`) || !strings.Contains(d, "oncall@example") {
				t.Errorf("details: %s", d)
			}
			alice.do("POST", base+"/export", map[string]any{})
			if d := lastMessageEntry(t, r, "alert.message_export"); !strings.Contains(d, `"pieces":1`) {
				t.Errorf("export: %s", d)
			}
		})
	}
}

// A refusal for the role is written as a refusal (auth.denied, on the cluster), not as a gesture of the message.
func TestComposeSendDeniedIsARefusalOfTheJournal(t *testing.T) {
	r, alice, _ := composeRig(t)
	withRelay(t, r)
	_, base := readyDraft(t, alice, "mail")
	token := previewThenLoseB(t, r, alice, base)
	if status, _ := sendWith(t, alice, base, token); status != 403 {
		t.Fatalf("status %d", status)
	}
	all, _ := r.st.Audits(context.Background(), 100, 0)
	denied := false
	for _, a := range all {
		denied = denied || (a.Action == "auth.denied" && strings.Contains(string(a.Details), "/send") && strings.Contains(string(a.Details), "operator"))
	}
	if !denied {
		t.Error("no refusal of the journal for the send")
	}
	for _, a := range composeAudits(t, r) {
		if strings.HasPrefix(a, "message.") {
			t.Errorf("an old name: %s", a)
		}
	}
}

// The offset of the author is kept with the draft and read the same in the preview, the export and the mail.
func TestComposeAuthorOffsetIsKeptAndRenderedEverywhere(t *testing.T) {
	r, alice, _ := composeRig(t)
	sink, _ := withRelay(t, r)
	status, out := alice.do("POST", "/api/v1/messages/drafts", map[string]any{"lang": "en", "subject": "Lag", "channels": []string{"mail"}, "tz": 60})
	var d msgDraftOut
	json.Unmarshal([]byte(out), &d)
	if status != 201 || d.TZ != 60 {
		t.Fatalf("create: %d %s", status, out)
	}
	base := "/api/v1/messages/drafts/" + itoa(d.ID)
	alice.do("POST", base+"/pieces", photo("topic", "a"))
	_, pv := previewOf(t, alice, base)
	_, page := alice.do("POST", base+"/export", map[string]any{})
	if !strings.Contains(pv.Text, "UTC+1") || !strings.Contains(pv.HTML, "UTC+1") || !strings.Contains(page, "UTC+1") {
		t.Errorf("preview text %q", pv.Text)
	}
	sendWith(t, alice, base, pv.Token)
	if got := sink.got(); len(got) != 1 || !strings.Contains(got[0], "UTC+1") {
		t.Errorf("mail: %q", got)
	}
	// the draft that went is read only (409 already_sent): the offset is changed on another one
	other := "/api/v1/messages/drafts/" + itoa(mustDraft(t, alice).ID)
	if status, _ := alice.do("PUT", other, map[string]any{"tz": 900, "rev": revOf(t, alice, other)}); status != 400 {
		t.Errorf("tz 900: %d", status)
	}
	if status, out := alice.do("PUT", other, map[string]any{"tz": -300, "rev": revOf(t, alice, other)}); status != 200 || !strings.Contains(out, `"tz":-300`) {
		t.Errorf("change: %d %s", status, out)
	}
}

// ---- review 21: the tests that were missing

func TestComposeSendAnotherOperatorCannotSendMyDraft(t *testing.T) {
	r, alice, _ := composeRig(t)
	sink, _ := withRelay(t, r)
	r.addLocal("carol", auth.RoleNone, map[string]auth.Role{"a": auth.RoleOperator})
	carol := r.must("carol", localPassword)
	_, base := readyDraft(t, alice, "mail")
	_, pv := previewOf(t, alice, base)
	if status, out := sendWith(t, carol, base, pv.Token); status != 404 {
		t.Errorf("another operator: %d %s", status, out)
	}
	if len(sink.got()) != 0 {
		t.Error("a mail went")
	}
	if status, out := sendWith(t, alice, base, pv.Token); status != 200 {
		t.Errorf("the token was spent by the other: %d %s", status, out)
	}
	// Once consumed, the token answers its author only: another operator reads no result.
	if status, out := sendWith(t, carol, base, pv.Token); status != 404 || strings.Contains(out, "replayed") {
		t.Errorf("a consumed token by another account: %d %s", status, out)
	}
	if len(sink.got()) != 1 {
		t.Errorf("%d mails", len(sink.got()))
	}
}

func TestComposeSendForbiddenForTheRoleDoesNotBurnTheToken(t *testing.T) {
	r, alice, _ := composeRig(t)
	withRelay(t, r)
	_, base := readyDraft(t, alice, "mail")
	token := previewThenLoseB(t, r, alice, base)
	if status, _ := sendWith(t, alice, base, token); status != 403 {
		t.Fatalf("status %d", status)
	}
	if _, err := r.st.ExecTokenOf(context.Background(), tokenID(token)); err == nil {
		t.Error("the token is consumed")
	}
}

func TestComposeSendIsInTheJournalBeforeTheRelayAnswers(t *testing.T) {
	r, alice, _ := composeRig(t)
	sink, _ := withRelay(t, r)
	_, base := readyDraft(t, alice, "mail")
	_, pv := previewOf(t, alice, base)
	var entry string
	var consumed bool
	sink.onData = func() {
		entry = lastMessageEntryQuiet(r, "alert.message")
		_, err := r.st.ExecTokenOf(context.Background(), tokenID(pv.Token))
		consumed = err == nil
	}
	if status, out := sendWith(t, alice, base, pv.Token); status != 200 {
		t.Fatalf("send: %d %s", status, out)
	}
	if !strings.Contains(entry, `"state":"started"`) || !consumed {
		t.Errorf("during the conversation: entry %q, token consumed %v", entry, consumed)
	}
}

func lastMessageEntryQuiet(r *rolesRig, action string) string {
	all, _ := r.st.Audits(context.Background(), 100, 0)
	for _, a := range all {
		if a.Action == action {
			return string(a.Details)
		}
	}
	return ""
}

func TestComposeSendWithAnOldTokenOrAPhotoUntickedGoesNowhere(t *testing.T) {
	r, alice, _ := composeRig(t)
	sink, _ := withRelay(t, r)
	_, base := readyDraft(t, alice, "mail")
	_, pv := previewOf(t, alice, base)
	r.clk.Advance(31 * time.Minute)
	if status, out := sendWith(t, alice, base, pv.Token); status < 400 {
		t.Errorf("an old token: %d %s", status, out)
	}
	_, pv = previewOf(t, alice, base)
	_, out := alice.do("GET", base, nil)
	var d msgDraftOut
	json.Unmarshal([]byte(out), &d)
	if status, out := alice.do("PUT", base+"/pieces/"+itoa(d.Pieces[0].ID), map[string]any{"kept": false}); status != 200 {
		t.Fatalf("untick: %d %s", status, out)
	}
	if status, out := sendWith(t, alice, base, pv.Token); status != 409 {
		t.Errorf("a photo unticked: %d %s", status, out)
	}
	if len(sink.got()) != 0 {
		t.Error("a mail went")
	}
}

// The relay took the mail and the goodbye was cut: it is sent.
func TestComposeSendCutAtTheGoodbyeIsSent(t *testing.T) {
	r, alice, _ := composeRig(t)
	sink, _ := withRelay(t, r)
	sink.dropQuit.Store(true)
	_, base := readyDraft(t, alice, "mail")
	_, pv := previewOf(t, alice, base)
	if status, out := sendWith(t, alice, base, pv.Token); status != 200 || !strings.Contains(out, `"state":"sent"`) || len(sink.got()) != 1 {
		t.Errorf("send: %d %s", status, out)
	}
	if lines, _ := r.st.MessageSents(context.Background(), 0, 0); len(lines) != 1 || lines[0].State != "sent" {
		t.Errorf("log: %+v", lines)
	}
}

// previewThenLoseB makes the draft name an alert of b while alice operates there, previews it (the token is of a message she could send),
// then she is only a reader of b again: the send must refuse her. (While she only reads b, the preview gives no token at all.)
func previewThenLoseB(t *testing.T, r *rolesRig, alice *person, base string) string {
	t.Helper()
	ctx := context.Background()
	if err := r.st.UpdateUserRoles(ctx, "alice", "none", map[string]string{"a": "operator", "b": "operator"}); err != nil {
		t.Fatal(err)
	}
	if status, out := alice.do("PUT", base, map[string]any{"rev": revOf(t, alice, base), "about": []map[string]any{{"cluster": "b", "episode": 4}}}); status != 200 {
		t.Fatalf("about: %d %s", status, out)
	}
	_, pv := previewOf(t, alice, base)
	if pv.Token == "" {
		t.Fatalf("no token: %+v", pv)
	}
	if err := r.st.UpdateUserRoles(ctx, "alice", "none", map[string]string{"a": "operator", "b": "reader"}); err != nil {
		t.Fatal(err)
	}
	return pv.Token
}
