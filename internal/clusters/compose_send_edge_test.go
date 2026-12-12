package clusters

import (
	"context"
	"encoding/json"
	"strings"
	"sync"
	"testing"
)

func TestComposeSendRefusedByTheRelayNothingGoes(t *testing.T) {
	r, alice, _ := composeRig(t)
	sink, _ := withRelay(t, r)
	sink.refuse.Store(true)
	_, base := readyDraft(t, alice, "mail")
	_, pv := previewOf(t, alice, base)
	status, out := sendWith(t, alice, base, pv.Token)
	if status != 502 || !strings.Contains(out, "send_failed") || len(sink.got()) != 0 {
		t.Fatalf("refused: %d %s %q", status, out, sink.got())
	}
	lines, _ := r.st.MessageSents(context.Background(), 0, 0)
	if len(lines) != 1 || lines[0].State != "failed" {
		t.Errorf("log: %+v", lines)
	}
	// asking again never tries again, even once the relay accepts
	sink.refuse.Store(false)
	if status, out := sendWith(t, alice, base, pv.Token); status != 502 || !strings.Contains(out, `"replayed":true`) || len(sink.got()) != 0 {
		t.Errorf("replay: %d %s", status, out)
	}
}

func TestComposeSendCutAfterTheContentIsUnknownAndIsNeverSentAgain(t *testing.T) {
	r, alice, _ := composeRig(t)
	sink, _ := withRelay(t, r)
	sink.drop.Store(true)
	_, base := readyDraft(t, alice, "mail")
	_, pv := previewOf(t, alice, base)
	status, out := sendWith(t, alice, base, pv.Token)
	if status != 502 || !strings.Contains(out, "message_result_unknown") {
		t.Fatalf("cut: %d %s", status, out)
	}
	lines, _ := r.st.MessageSents(context.Background(), 0, 0)
	if len(lines) != 1 || lines[0].State != "unknown" {
		t.Errorf("log: %+v", lines)
	}
	sink.drop.Store(false)
	if status, out := sendWith(t, alice, base, pv.Token); status != 409 || !strings.Contains(out, "message_result_unknown") || !strings.Contains(out, `"replayed":true`) {
		t.Errorf("replay: %d %s", status, out)
	}
	// A new reading gives a new token: it does not make a second mail of a draft that may have gone.
	_, pv2 := previewOf(t, alice, base)
	if status, out := sendWith(t, alice, base, pv2.Token); status != 409 || !strings.Contains(out, "already_sent") {
		t.Errorf("second send: %d %s", status, out)
	}
	if n := len(sink.got()); n != 1 {
		t.Errorf("%d mails received", n)
	}
}

func TestComposeSendTwoClicksAtOnceOneMail(t *testing.T) {
	r, alice, _ := composeRig(t)
	sink, _ := withRelay(t, r)
	_, base := readyDraft(t, alice, "mail")
	_, pv := previewOf(t, alice, base)
	var wg sync.WaitGroup
	codes := make([]int, 4)
	for i := range codes {
		wg.Add(1)
		go func() {
			defer wg.Done()
			codes[i], _ = sendWith(t, alice, base, pv.Token)
		}()
	}
	wg.Wait()
	ok := 0
	for _, c := range codes {
		if c == 200 {
			ok++
		} else if c != 409 {
			t.Errorf("codes %v", codes)
		}
	}
	if ok == 0 || len(sink.got()) != 1 {
		t.Errorf("codes %v, %d mails", codes, len(sink.got()))
	}
	if lines, _ := r.st.MessageSents(context.Background(), 0, 0); len(lines) != 1 {
		t.Errorf("%d lines", len(lines))
	}
}

// Koncierge stopped between the journal and the answer of the relay: at the start the line is unknown and nothing is sent.
func TestComposeSendsStillSendingAtTheStartBecomeUnknown(t *testing.T) {
	r, alice, _ := composeRig(t)
	sink, _ := withRelay(t, r)
	line, err := r.st.BeginMessageSent(context.Background(), storeLine())
	if err != nil {
		t.Fatal(err)
	}
	r.reg.RecoverSends(context.Background())
	got, _ := r.st.MessageSent(context.Background(), line.ID)
	if got.State != "unknown" || got.Reason != "restart" || len(sink.got()) != 0 {
		t.Errorf("after the start: %+v", got)
	}
	_ = alice
}

func TestComposeSentDraftIsReadOnlyButCanBeErased(t *testing.T) {
	r, alice, _ := composeRig(t)
	withRelay(t, r)
	_, base := readyDraft(t, alice, "mail")
	_, pv := previewOf(t, alice, base)
	if status, out := sendWith(t, alice, base, pv.Token); status != 200 {
		t.Fatalf("send: %d %s", status, out)
	}
	_, out := alice.do("GET", base, nil)
	var got msgDraftOut
	json.Unmarshal([]byte(out), &got)
	if got.SentState != "sent" || len(got.Pieces) != 1 {
		t.Fatalf("draft after the send: %s", out)
	}
	piece := base + "/pieces/" + itoa(got.Pieces[0].ID)
	for name, c := range map[string]struct {
		method, path string
		body         any
	}{
		"put":        {"PUT", base, map[string]any{"subject": "late", "rev": got.Rev}},
		"piece post": {"POST", base + "/pieces", photo("topic", "a")},
		"piece put":  {"PUT", piece, map[string]any{"note": "late"}},
		"order":      {"PUT", base + "/pieces/order", map[string]any{"ids": []int64{got.Pieces[0].ID}}},
	} {
		if status, out := alice.do(c.method, c.path, c.body); status != 409 || !strings.Contains(out, "already_sent") {
			t.Errorf("%s: %d %s", name, status, out)
		}
	}
	if status := erase(alice, piece); status != 409 {
		t.Errorf("piece delete: %d", status)
	}
	_, after := alice.do("GET", base, nil)
	var again msgDraftOut
	json.Unmarshal([]byte(after), &again)
	if again.Subject != got.Subject || again.Rev != got.Rev || len(again.Pieces) != 1 {
		t.Errorf("the sent draft changed: %s", after)
	}
	if status := erase(alice, base); status != 204 {
		t.Errorf("erase: %d", status)
	}
}
