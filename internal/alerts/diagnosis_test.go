package alerts

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	"koncierge/internal/diag"
	"koncierge/internal/store"
)

// fakeDiagnoser answers from a function and counts the problems it was asked about.
type fakeDiagnoser struct {
	mu    sync.Mutex
	asked []string
	do    func(ctx context.Context, cluster string, iss diag.Issue) (Diagnosis, error)
}

func (f *fakeDiagnoser) Diagnose(ctx context.Context, cluster string, iss diag.Issue) (Diagnosis, error) {
	f.mu.Lock()
	f.asked = append(f.asked, iss.ID)
	f.mu.Unlock()
	return f.do(ctx, cluster, iss)
}

func (f *fakeDiagnoser) calls() string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return strings.Join(f.asked, " ")
}

var kafkaB = Diagnosis{
	Summary: "Host kafka-b is lost; partitions affected: 12.",
	Facts:   []Fact{{Label: "Brokers", Value: "3"}, {Label: "Topic", Value: "orders", Link: "/c/c/t/orders"}},
	Links:   []Link{{Label: "Problem", Path: "/c/c?focus=machine_lost%3Akafka-b"}},
}

func (r *rig) diagnoser(do func(ctx context.Context, cluster string, iss diag.Issue) (Diagnosis, error)) *fakeDiagnoser {
	f := &fakeDiagnoser{do: do}
	r.e.SetDiagnoser(f)
	return f
}

// confirm observes a problem, and again after the minimal duration.
func (r *rig) confirm(issues ...diag.Issue) {
	r.t.Helper()
	r.tick(issues...)
	r.clk.Advance(3 * time.Minute)
	r.tick(issues...)
}

func (r *rig) alert(id string) store.Alert {
	r.t.Helper()
	list, err := r.st.Alerts(r.ctx, "c")
	if err != nil {
		r.t.Fatal(err)
	}
	for _, a := range list {
		if a.ID == id {
			return a
		}
	}
	r.t.Fatalf("no alert %q among %+v", id, list)
	return store.Alert{}
}

// A confirmed alert carries its diagnosis: in its row, in the notification of the
// channel, in the journal the export reads, and in the text and the mail; the end
// does not repeat it.
func TestDiagnosisJoinsAConfirmedAlert(t *testing.T) {
	r := newRig(t)
	f := r.diagnoser(func(ctx context.Context, cluster string, iss diag.Issue) (Diagnosis, error) { return kafkaB, nil })
	r.tick(lost)
	if f.calls() != "" {
		t.Fatalf("diagnosed before it is confirmed: %s", f.calls())
	}
	if a := r.alert(lost.ID); a.Diagnosis != nil {
		t.Errorf("a diagnosis before the alert is confirmed: %+v", a.Diagnosis)
	}
	r.clk.Advance(3 * time.Minute)
	r.tick(lost)
	if f.calls() != lost.ID {
		t.Errorf("asked: %q", f.calls())
	}

	a := r.alert(lost.ID)
	if a.Diagnosis == nil || a.Diagnosis.Summary != kafkaB.Summary || len(a.Diagnosis.Facts) != 2 || a.Diagnosis.Unavailable {
		t.Fatalf("the row: %+v", a.Diagnosis)
	}
	// The channel gets it as JSON, and the text says it.
	r.mu.Lock()
	n := r.got[0]
	r.mu.Unlock()
	if n.Diagnosis == nil || n.Diagnosis.Facts[1].Link != "/c/c/t/orders" || n.Diagnosis.Links[0].Label != "Problem" {
		t.Errorf("notification: %+v", n.Diagnosis)
	}
	if text := n.Text(); !strings.Contains(text, "\n"+kafkaB.Summary+"\n- Brokers: 3\n- Topic: orders") || !strings.HasPrefix(text, n.Headline()+"\n") {
		t.Errorf("text: %q", text)
	}
	mail := string(message("a@x", []string{"b@x"}, n))
	if !strings.Contains(mail, "Subject: [To handle] c: Machine lost, kafka-b (1 topic)\r\n") || !strings.Contains(mail, "\r\n"+kafkaB.Summary+"\r\n- Brokers: 3\r\n- Topic: orders\r\n") {
		t.Errorf("mail: %q", mail)
	}
	// The journal holds the same payload.
	rows, _ := r.st.AlertEventsAfter(r.ctx, 0, 10)
	var journaled Notification
	if len(rows) != 1 || json.Unmarshal(rows[0].Payload, &journaled) != nil || journaled.Diagnosis == nil || journaled.Diagnosis.Summary != kafkaB.Summary {
		t.Errorf("journal: %+v", rows)
	}

	// The end says nothing of it, and an alert that was already told is not
	// diagnosed again at every reading.
	r.clk.Advance(30 * time.Second)
	r.tick(lost)
	if f.calls() != lost.ID {
		t.Errorf("asked again: %q", f.calls())
	}
	r.clk.Advance(time.Minute)
	r.tick()
	r.clk.Advance(3 * time.Minute)
	r.tick()
	r.mu.Lock()
	end := r.got[len(r.got)-1]
	r.mu.Unlock()
	if end.Phase != PhaseEnd || end.Diagnosis != nil {
		t.Errorf("end: %+v", end)
	}
}

// With no diagnoser the alert goes as before; what is excluded or silenced is
// not diagnosed, since nothing is said of it.
func TestDiagnosisOnlyForWhatIsNotified(t *testing.T) {
	r := newRig(t)
	r.confirm(lost)
	if a := r.alert(lost.ID); a.Diagnosis != nil {
		t.Errorf("no diagnoser, a diagnosis: %+v", a.Diagnosis)
	}

	f := r.diagnoser(func(ctx context.Context, cluster string, iss diag.Issue) (Diagnosis, error) { return kafkaB, nil })
	excluded := diag.Issue{ID: "no_reader", Kind: "no_reader", Severity: diag.Info, Total: 1}
	silenced := diag.Issue{ID: "machine_lost:kafka-c", Kind: diag.KindMachineLost, Severity: diag.Severe, Subject: "kafka-c", Total: 1}
	if _, err := r.st.AddSilence(r.ctx, store.Silence{Cluster: "c", Object: "kafka-c", Until: r.clk.Now().Add(time.Hour).UnixMilli(), Author: "me"}); err != nil {
		t.Fatal(err)
	}
	r.confirm(excluded, silenced)
	if f.calls() != "" {
		t.Errorf("diagnosed: %s", f.calls())
	}
}

// observeWithin observes the problems and sends what is due, failing when the
// reading does not return within limit: what it checks is that it returns, not
// how soon, which the load of the machine would decide.
func (r *rig) observeWithin(limit time.Duration, issues ...diag.Issue) {
	r.t.Helper()
	done := make(chan error, 1)
	go func() { done <- r.e.Observe(r.ctx, "c", issues, true) }()
	select {
	case err := <-done:
		if err != nil {
			r.t.Fatal(err)
		}
	case <-time.After(limit):
		r.t.Fatalf("the reading did not return within %s: the diagnosis holds it", limit)
	}
	r.e.Deliver(r.ctx)
}

// A diagnosis that is too slow, or that fails, does not hold the reading: the
// alert is notified without it, and says so.
func TestSlowDiagnosisDoesNotHoldObserve(t *testing.T) {
	oldTimeout, oldRound := diagnoseTimeout, diagnoseRound
	t.Cleanup(func() { diagnoseTimeout, diagnoseRound = oldTimeout, oldRound })
	diagnoseTimeout, diagnoseRound = 80*time.Millisecond, time.Minute
	// What does not look at its context never ends within the test.
	forever := make(chan struct{})
	t.Cleanup(func() { close(forever) })

	for name, do := range map[string]func(ctx context.Context, cluster string, iss diag.Issue) (Diagnosis, error){
		"waits for its context": func(ctx context.Context, cluster string, iss diag.Issue) (Diagnosis, error) {
			<-ctx.Done()
			return Diagnosis{}, ctx.Err()
		},
		"does not look at it": func(ctx context.Context, cluster string, iss diag.Issue) (Diagnosis, error) {
			<-forever
			return kafkaB, nil
		},
		"fails": func(ctx context.Context, cluster string, iss diag.Issue) (Diagnosis, error) {
			return Diagnosis{}, errors.New("the API is down")
		},
		"breaks": func(ctx context.Context, cluster string, iss diag.Issue) (Diagnosis, error) {
			panic("a nil map")
		},
	} {
		t.Run(name, func(t *testing.T) {
			r := newRig(t)
			r.diagnoser(do)
			r.tick(lost)
			r.clk.Advance(3 * time.Minute)
			r.observeWithin(30*time.Second, lost)
			if got := r.phases(); got != "machine_lost:kafka-b:start" {
				t.Fatalf("notified: %q", got)
			}
			r.mu.Lock()
			n := r.got[0]
			r.mu.Unlock()
			if n.Diagnosis != nil {
				t.Errorf("a diagnosis that did not come was sent: %+v", n.Diagnosis)
			}
			if a := r.alert(lost.ID); a.Diagnosis == nil || !a.Diagnosis.Unavailable || a.Diagnosis.Summary != "" {
				t.Errorf("row: %+v", a.Diagnosis)
			}
		})
	}
}

// All the diagnoses of one reading share a time: the alerts after it leave bare.
func TestDiagnosesOfAReadingShareATime(t *testing.T) {
	oldTimeout, oldRound := diagnoseTimeout, diagnoseRound
	t.Cleanup(func() { diagnoseTimeout, diagnoseRound = oldTimeout, oldRound })
	// Eight alerts at 2 s each would take 16 s: the reading must stop at its round.
	diagnoseTimeout, diagnoseRound = 2*time.Second, 150*time.Millisecond

	r := newRig(t)
	r.diagnoser(func(ctx context.Context, cluster string, iss diag.Issue) (Diagnosis, error) {
		<-ctx.Done()
		return Diagnosis{}, ctx.Err()
	})
	var issues []diag.Issue
	for _, id := range []string{"a", "b", "c", "d", "e", "f", "g", "h"} {
		issues = append(issues, diag.Issue{ID: "machine_lost:" + id, Kind: diag.KindMachineLost, Severity: diag.Severe, Subject: id, Total: 1})
	}
	r.tick(issues...)
	r.clk.Advance(3 * time.Minute)
	r.observeWithin(8*time.Second, issues...)
	r.mu.Lock()
	defer r.mu.Unlock()
	if len(r.got) != 8 {
		t.Errorf("%d notifications of 8", len(r.got))
	}
}

// A diagnosis is bounded whoever wrote it, and a re-notification keeps the diagnosis
// of the first when the new one does not come.
func TestDiagnosisIsBounded(t *testing.T) {
	var facts []Fact
	for i := 0; i < 20; i++ {
		facts = append(facts, Fact{Label: "f", Value: strings.Repeat("v", 1000)})
	}
	d := bound(Diagnosis{Summary: strings.Repeat("é", 1000), Facts: facts, Links: make([]Link, 20), Unavailable: true})
	if len([]rune(d.Summary)) != maxSummary || len(d.Facts) != maxFacts || len(d.Links) != maxLinks || len([]rune(d.Facts[0].Value)) != maxFactValue || d.Unavailable {
		t.Errorf("bounds: %d %d %d %d", len([]rune(d.Summary)), len(d.Facts), len(d.Links), len([]rune(d.Facts[0].Value)))
	}

	r := newRig(t)
	calls := 0
	r.diagnoser(func(ctx context.Context, cluster string, iss diag.Issue) (Diagnosis, error) {
		calls++
		if calls > 1 {
			return Diagnosis{}, errors.New("down")
		}
		return kafkaB, nil
	})
	r.confirm(lost)
	two := diag.Issue{ID: lost.ID, Kind: lost.Kind, Severity: diag.Severe, Subject: "kafka-b", Total: 2, Items: []diag.Item{{Name: "a"}, {Name: "b"}}}
	r.clk.Advance(3 * time.Minute)
	r.tick(two)
	r.clk.Advance(3 * time.Minute)
	r.tick(two)
	if got := r.phases(); got != "machine_lost:kafka-b:start machine_lost:kafka-b:start" {
		t.Fatalf("notified: %q", got)
	}
	if a := r.alert(lost.ID); a.Diagnosis == nil || a.Diagnosis.Summary != kafkaB.Summary {
		t.Errorf("the first diagnosis is lost: %+v", a.Diagnosis)
	}
	r.mu.Lock()
	again := r.got[1]
	r.mu.Unlock()
	if again.Diagnosis != nil {
		t.Errorf("a diagnosis that did not come was sent: %+v", again.Diagnosis)
	}
}
