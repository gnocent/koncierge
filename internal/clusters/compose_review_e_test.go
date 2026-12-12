package clusters

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"koncierge/internal/config"
)

// The end of the line of the log fails (here by a trigger): the mail went, the answer says so, and says the log is incomplete.
func TestComposeSendWhoseLogEndFailsIsTriedAgainThenSaid(t *testing.T) {
	r, alice, _ := composeRig(t)
	sink, _ := withRelay(t, r)
	if _, err := r.st.Meta.ExecContext(context.Background(), `CREATE TRIGGER no_end BEFORE UPDATE ON message_sent BEGIN SELECT RAISE(ABORT, 'disk'); END`); err != nil {
		t.Fatal(err)
	}
	_, base := readyDraft(t, alice, "mail")
	_, pv := previewOf(t, alice, base)
	status, out := sendWith(t, alice, base, pv.Token)
	if status != 200 || !strings.Contains(out, `"state":"sent"`) || !strings.Contains(out, `"log_incomplete":true`) || len(sink.got()) != 1 {
		t.Errorf("send: %d %s", status, out)
	}
	if status, out := sendWith(t, alice, base, pv.Token); status != 200 || !strings.Contains(out, `"log_incomplete":true`) || len(sink.got()) != 1 {
		t.Errorf("replay: %d %s", status, out)
	}
}

// A failure of the end that goes away is mended by the new tries: the line says sent, and nothing is said of a gap. The trigger fails the
// first two writes (RAISE(FAIL) keeps what the trigger wrote before, so it counts the tries).
func TestComposeSendWhoseLogEndFailsTwiceIsMendedByTheThirdTry(t *testing.T) {
	r, alice, _ := composeRig(t)
	sink, _ := withRelay(t, r)
	ctx := context.Background()
	for _, q := range []string{`CREATE TABLE tries (n INTEGER)`,
		`CREATE TRIGGER two_fails BEFORE UPDATE ON message_sent WHEN (SELECT count(*) FROM tries) < 2 BEGIN INSERT INTO tries VALUES (1); SELECT RAISE(FAIL, 'disk'); END`} {
		if _, err := r.st.Meta.ExecContext(ctx, q); err != nil {
			t.Fatal(err)
		}
	}
	_, base := readyDraft(t, alice, "mail")
	_, pv := previewOf(t, alice, base)
	status, out := sendWith(t, alice, base, pv.Token)
	if status != 200 || strings.Contains(out, "log_incomplete") || len(sink.got()) != 1 {
		t.Errorf("send: %d %s", status, out)
	}
	if lines, _ := r.st.MessageSents(ctx, 0, 0); len(lines) != 1 || lines[0].State != "sent" {
		t.Errorf("log: %+v", lines)
	}
}

// A line still sending at the start gets its entry of the journal completed.
func TestComposeRecoverSendsCompletesTheEntry(t *testing.T) {
	r, _, _ := composeRig(t)
	ctx := context.Background()
	entry, err := r.st.AuditBegin(ctx, "alice", "message.send.started", "", map[string]any{"state": "started"})
	if err != nil {
		t.Fatal(err)
	}
	line := storeLine()
	line.Audit, line.Recipients = entry, `["oncall@example"]`
	if _, err := r.st.BeginMessageSent(ctx, line); err != nil {
		t.Fatal(err)
	}
	r.reg.RecoverSends(ctx)
	all, _ := r.st.Audits(ctx, 100, 0)
	for _, a := range all {
		if a.ID == entry {
			if a.Action != "alert.message" || !strings.Contains(string(a.Details), `"result":"unknown"`) || !strings.Contains(string(a.Details), "restart") || !strings.Contains(string(a.Details), "oncall@example") {
				t.Errorf("entry: %s %s", a.Action, a.Details)
			}
			return
		}
	}
	t.Error("entry lost")
}

// An address that is not a plain one: its own code at the preview, and at the send before the token is consumed.
func TestComposeAnAddressThatIsNotPlainHasItsOwnCodeAndBurnsNoToken(t *testing.T) {
	r, alice, _ := composeRig(t)
	sink, eng := withRelay(t, r)
	_, base := readyDraft(t, alice, "team:pay:mail")
	_, pv := previewOf(t, alice, base)
	team := func(addr string) {
		eng.SetTeams([]config.Team{{Name: "pay", Mail: config.TeamMail{To: []string{addr}}}})
	}
	team("oncall")
	if status, out := sendWith(t, alice, base, pv.Token); status != 409 || !strings.Contains(out, "invalid_address") || len(sink.got()) != 0 {
		t.Errorf("send: %d %s", status, out)
	}
	if status, out := alice.do("POST", base+"/preview", map[string]any{}); status != 409 || !strings.Contains(out, "invalid_address") || strings.Contains(out, "oncall") {
		t.Errorf("preview: %d %s", status, out)
	}
	team("Name <pay@example>")
	if status, out := alice.do("POST", base+"/preview", map[string]any{}); status != 409 || !strings.Contains(out, "invalid_address") {
		t.Errorf("preview with a name: %d %s", status, out)
	}
	team("pay@example")
	if status, out := sendWith(t, alice, base, pv.Token); status != 200 || len(sink.got()) != 1 {
		t.Errorf("the token was burned: %d %s", status, out)
	}
}

// The relay refuses an address: the author and the journal are told which.
func TestComposeSendRefusedNamesTheAddress(t *testing.T) {
	r, alice, _ := composeRig(t)
	sink, _ := withRelay(t, r)
	sink.refuse.Store(true)
	_, base := readyDraft(t, alice, "mail")
	_, pv := previewOf(t, alice, base)
	for i := 0; i < 2; i++ {
		if status, out := sendWith(t, alice, base, pv.Token); status != 502 || !strings.Contains(out, "oncall@example") {
			t.Errorf("answer %d: %d %s", i, status, out)
		}
	}
	all, _ := r.st.Audits(context.Background(), 100, 0)
	found := false
	for _, a := range all {
		if a.Action == "alert.message" && strings.Contains(string(a.Details), `"result":"refused"`) && strings.Contains(string(a.Details), "oncall@example") {
			found = true
		}
	}
	if !found {
		t.Error("the journal does not name the address")
	}
}

func imageDraft(t *testing.T, alice *person, channels ...string) string {
	t.Helper()
	_, out := alice.do("POST", "/api/v1/messages/drafts", map[string]any{"lang": "en", "subject": "Billing lag", "channels": channels})
	var d msgDraftOut
	json.Unmarshal([]byte(out), &d)
	base := fmt.Sprintf("/api/v1/messages/drafts/%d", d.ID)
	body := photo("topic", "a")
	body["image"] = pngBytes(t)
	if status, out := alice.do("POST", base+"/pieces", body); status != 201 {
		t.Fatalf("piece: %d %s", status, out)
	}
	return base
}

// The export and the preview carry the image in the page; the mail carries it as a part.
func TestComposeImageInTheExportThePreviewAndTheMail(t *testing.T) {
	r, alice, _ := composeRig(t)
	sink, _ := withRelay(t, r)
	base := imageDraft(t, alice, "mail")
	status, page := alice.do("POST", base+"/export", map[string]any{})
	if status != 200 || !strings.Contains(page, `src="data:image/png;base64,`) || strings.Contains(page, "cid:") {
		t.Errorf("export: %d %.200s", status, page)
	}
	_, pv := previewOf(t, alice, base)
	if !strings.Contains(pv.HTML, `src="data:image/png;base64,`) || strings.Contains(pv.HTML, "cid:") {
		t.Errorf("preview: %.200s", pv.HTML)
	}
	if status, out := sendWith(t, alice, base, pv.Token); status != 200 {
		t.Fatalf("send: %d %s", status, out)
	}
	got := sink.got()
	if len(got) != 1 {
		t.Fatalf("%d mails", len(got))
	}
	enc := base64.StdEncoding.EncodeToString(pngBytes(t))[:60]
	for _, want := range []string{"multipart/related", "cid:photo1@koncierge", "Content-Id: <photo1@koncierge>", "Content-Type: image/png", enc} {
		if !strings.Contains(got[0], want) {
			t.Errorf("the mail lacks %q", want)
		}
	}
	if strings.Contains(got[0], "data:image") {
		t.Error("the mail carries a data: address")
	}
}
