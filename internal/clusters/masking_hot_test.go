package clusters

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"

	"koncierge/internal/config"
	"koncierge/internal/masking"
	"koncierge/internal/source"
)

// The masking is changed while the server runs (SetMasking): what is read after it is masked by the new
// rules; what was opened before it, and goes on reading (a live tail, an export), ends instead of going
// on under another rule.

// maskRules are the rules of maskYAML (the key of the hash and what else is not in them).
func maskRules(t *testing.T) config.Masking {
	t.Helper()
	cfg, err := config.Parse([]byte(maskYAML))
	if err != nil {
		t.Fatal(err)
	}
	return cfg.Masking
}

func TestAChangeOfTheMaskingIsInForceAtTheNextReading(t *testing.T) {
	m := newMaskRig(t)
	offset := m.produce("clickstream", "k", m.encode("clickstream", customerJSON))
	if v := m.one(m.alice, "clickstream", offset).Value.Text; strings.Contains(v, "zorglub") {
		t.Fatalf("before: %s", v)
	}
	// The rules are taken away: the next reading is in the clear, and the screen of the topic says no rule aims at it.
	m.clusters.SetMasking(nil)
	if v := m.one(m.alice, "clickstream", offset).Value.Text; !strings.Contains(v, `"email": "zorglub@example.com"`) {
		t.Errorf("after the rules are gone: %s", v)
	}
	// And back.
	m.clusters.SetMasking(maskRules(t).Rules)
	got := m.one(m.alice, "clickstream", offset)
	if strings.Contains(got.Value.Text, "zorglub") || len(got.Masked) != 1 {
		t.Errorf("after the rules are back: %+v", got)
	}
}

// A request to produce that waits is served through the masking that is in force when it is read.
func TestAPendingRequestToProduceIsReadThroughTheNewMasking(t *testing.T) {
	r := maskedProduceRig(t, "")
	req := r.accepted(r.alice, "b", actionBody{Kind: actProduce, Topic: "orders", Key: "cus-10492", Value: customer("zorglub@x.org")}, "")
	read := func() string {
		_, out := r.contents(r.carol, req.ID)
		return out
	}
	if out := read(); strings.Contains(out, "zorglub") {
		t.Fatalf("before: %s", out)
	}
	r.reg.SetMasking(nil)
	if out := read(); !strings.Contains(out, "zorglub@x.org") {
		t.Errorf("once the rules are gone, the approver still reads it masked: %s", out)
	}
	cfg, err := config.Parse([]byte(maskedProduceRules))
	if err != nil {
		t.Fatal(err)
	}
	r.reg.SetMasking(cfg.Masking.Rules)
	if out := read(); strings.Contains(out, "zorglub") {
		t.Errorf("once the rules are back, the approver reads it: %s", out)
	}
}

// ticking is a source whose tail gives a customer, masked or not, every few milliseconds.
type ticking struct{ source.Source }

func (ticking) Tail(ctx context.Context, _ string, fn func(source.Record) bool) error {
	for o := int64(0); ctx.Err() == nil; o++ {
		if !fn(source.Record{Offset: o, Timestamp: 1000 + o, Key: []byte("k"), Value: []byte(customerJSON)}) {
			return nil
		}
		time.Sleep(5 * time.Millisecond)
	}
	return ctx.Err()
}

// openTail opens the tail of a topic as who, and reads its events through events until it is over.
func (m *maskRig) openTail(p *person, topic string) (events chan tailEvent) {
	m.t.Helper()
	resp, err := p.http.Get(m.srv.URL + "/api/v1/clusters/demo/topics/" + topic + "/tail")
	if err != nil {
		m.t.Fatal(err)
	}
	if resp.StatusCode != http.StatusOK {
		m.t.Fatalf("tail: %d", resp.StatusCode)
	}
	events = make(chan tailEvent, 1000)
	go func() {
		defer resp.Body.Close()
		defer close(events)
		readTail(m.t, resp, func(e tailEvent) bool { events <- e; return e.name == "end" })
	}()
	m.t.Cleanup(func() { resp.Body.Close() })
	return events
}

// nextMessage waits for a message of the tail.
func nextMessage(t *testing.T, events chan tailEvent) messageOut {
	t.Helper()
	timeout := time.After(10 * time.Second)
	for {
		select {
		case e, ok := <-events:
			if !ok {
				t.Fatal("the tail is over")
			}
			if e.name != "" {
				continue
			}
			var out messageOut
			if err := json.Unmarshal([]byte(e.data), &out); err != nil {
				t.Fatalf("%v: %s", err, e.data)
			}
			return out
		case <-timeout:
			t.Fatal("no message")
		}
	}
}

// A change of the masking ends the tails that are open, for the masked and for the exempted alike, with an
// end that says why; a tail opened after it is under the new rules.
func TestAChangeOfTheMaskingEndsTheTailsThatAreOpen(t *testing.T) {
	m := newMaskRig(t)
	m.c.src = ticking{m.c.src}
	masked, exempted := m.openTail(m.alice, "clickstream"), m.openTail(m.carol, "clickstream")
	if v := nextMessage(t, masked).Value.Text; strings.Contains(v, "zorglub") {
		t.Fatalf("the masked tail: %s", v)
	}
	if v := nextMessage(t, exempted).Value.Text; !strings.Contains(v, "zorglub") {
		t.Fatalf("the exempted tail: %s", v)
	}

	m.clusters.SetMasking(nil)

	for name, events := range map[string]chan tailEvent{"masked": masked, "exempted": exempted} {
		var last tailEvent
		timeout := time.After(10 * time.Second)
	wait:
		for {
			select {
			case e, ok := <-events:
				if !ok {
					break wait
				}
				last = e
			case <-timeout:
				t.Fatalf("the %s tail is not over", name)
			}
		}
		var end struct {
			Reason string `json:"reason"`
			Error  string `json:"error"`
		}
		if last.name != "end" || json.Unmarshal([]byte(last.data), &end) != nil || end.Reason != "masking_changed" || !strings.Contains(end.Error, "start again") {
			t.Errorf("the %s tail ends with %+v", name, last)
		}
	}

	// A tail opened now reads under the new rules: nothing is masked any more.
	fresh := m.openTail(m.alice, "clickstream")
	if v := nextMessage(t, fresh).Value.Text; !strings.Contains(v, "zorglub") {
		t.Errorf("a tail opened after the change: %s", v)
	}
}

// gated is a source whose first scan waits to be let go: an export that is on its way.
type gated struct {
	source.Source
	entered chan struct{}
	release chan struct{}
	once    sync.Once
}

func (g *gated) Scan(ctx context.Context, topic string, partition int32, from int64, fn func(source.Record) bool) error {
	g.once.Do(func() {
		close(g.entered)
		select {
		case <-g.release:
		case <-ctx.Done():
		}
	})
	return g.Source.Scan(ctx, topic, partition, from, fn)
}

// An export that was opened under the rules of before and ends after a change is not given: not a
// message of it is in the answer, and the entry of the audit trail says why it stopped.
func TestAChangeOfTheMaskingCutsAnExportThatIsOnItsWay(t *testing.T) {
	m := newMaskRig(t)
	offset := m.produce("clickstream", "k", m.encode("clickstream", customerJSON))
	url := fmt.Sprintf("/api/v1/clusters/demo/topics/clickstream/messages/export?partition=0&offset=%d", offset)
	g := &gated{Source: m.c.src, entered: make(chan struct{}), release: make(chan struct{})}
	m.c.src = g
	type answer struct {
		status int
		body   string
	}
	done := make(chan answer, 1)
	go func() {
		status, body := m.alice.do("GET", url, nil)
		done <- answer{status, body}
	}()
	select {
	case <-g.entered:
	case <-time.After(10 * time.Second):
		t.Fatal("the export did not start")
	}
	m.clusters.SetMasking(nil)
	close(g.release)
	var got answer
	select {
	case got = <-done:
	case <-time.After(20 * time.Second):
		t.Fatal("the export did not end")
	}
	if got.status != http.StatusConflict || !strings.Contains(got.body, `"masking_changed"`) || strings.Contains(got.body, "zorglub") || strings.Contains(got.body, "z•••") {
		t.Errorf("the export: %d %s", got.status, got.body)
	}
	entries, err := m.server.Store().Audits(context.Background(), 50, 0)
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, e := range entries {
		if e.Action == "messages.export" {
			found = true
			if d := detailsOf(t, e); d["stopped"] != "masking_changed" {
				t.Errorf("the audit trail: %v", d)
			}
		}
	}
	if !found {
		t.Error("no entry of the audit trail")
	}

	// Without a change in between, the same export is given.
	m.c.src = g.Source
	if status, body := m.alice.do("GET", url, nil); status != 200 || !strings.Contains(body, "zorglub") {
		t.Errorf("the export after the change, in the clear: %d %s", status, body)
	}
}

// The masking and the teams are read while they are replaced: nothing is torn, under -race.
func TestTheMaskingAndTheTeamsAreReplacedWhileTheyAreRead(t *testing.T) {
	m := newMaskRig(t)
	offset := m.produce("clickstream", "k", m.encode("clickstream", customerJSON))
	cfg := maskRules(t)
	stop := make(chan struct{})
	var wg sync.WaitGroup
	for i := range 4 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for {
				select {
				case <-stop:
					return
				default:
				}
				m.clusters.maskerNow().For("clickstream")
				m.clusters.teamsNow().Topic(fmt.Sprintf("t%d", i))
				m.c.teamsNow().Names()
				m.clusters.MaskingWatch()
			}
		}()
	}
	for i := range 200 {
		if i%2 == 0 {
			m.clusters.SetMasking(cfg.Rules, masking.HashKey([]byte(cfg.HashKey)))
			m.clusters.SetTeams([]config.Team{{Name: "payments", Topics: []string{"^payments"}}})
		} else {
			m.clusters.SetMasking(nil)
			m.clusters.SetTeams(nil)
		}
	}
	close(stop)
	wg.Wait()
	m.clusters.SetMasking(cfg.Rules)
	if v := m.one(m.alice, "clickstream", offset).Value.Text; strings.Contains(v, "zorglub") {
		t.Errorf("after: %s", v)
	}
}
