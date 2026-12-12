package alerts

import (
	"fmt"
	"sync"
	"testing"
	"time"

	"koncierge/internal/config"
	"koncierge/internal/diag"
)

// The teams and the minimal duration are changed while the engine runs (SetTeams, SetMinDuration):
// the next alert reads the new ones.

func TestTheTeamsOfTheEngineChangeWhileItRuns(t *testing.T) {
	r := newRig(t)
	team := newHook(t)
	tm := payments
	tm.Webhook.URL = team.URL
	r.e.SetTeams([]config.Team{tm})
	r.confirm(offline("payments.in"))
	if p := team.phases(); p != "partitions_offline:start" {
		t.Fatalf("first: %q", p)
	}

	// The team is gone: the end of its alert, and a new alert, no longer go to it.
	r.e.SetTeams(nil)
	if got := fmt.Sprint(r.e.Channels()); got != "[webhook]" {
		t.Errorf("channels: %s", got)
	}
	r.clk.Advance(time.Minute)
	r.tick()
	r.clk.Advance(3 * time.Minute)
	r.tick()
	r.confirm(diag.Issue{ID: "offline2", Kind: diag.KindOffline, Severity: diag.Severe, Total: 1, Items: []diag.Item{{Name: "payments.out", Value: 1}}})
	if p := team.phases(); p != "partitions_offline:start" {
		t.Errorf("after the team is gone: %q", p)
	}

	// It is back, with another pattern: it hears what it owns now.
	tm.Topics = []string{`^billing\.`}
	r.e.SetTeams([]config.Team{tm})
	if got := fmt.Sprint(r.e.Channels()); got != "[webhook team:payments:webhook]" {
		t.Errorf("channels: %s", got)
	}
	r.confirm(diag.Issue{ID: "offline3", Kind: diag.KindOffline, Severity: diag.Severe, Total: 1, Items: []diag.Item{{Name: "billing.in", Value: 1}}})
	if p := team.phases(); p != "partitions_offline:start offline3:start" {
		t.Errorf("after the team is back: %q", p)
	}
}

func TestTheMinimalDurationChangesWhileTheEngineRuns(t *testing.T) {
	r := newRig(t) // 2 minutes
	r.tick(lost)
	r.clk.Advance(time.Minute)
	r.tick(lost)
	if got := r.phases(); got != "" {
		t.Fatalf("before: %q", got)
	}
	r.e.SetMinDuration(30 * time.Second)
	r.clk.Advance(time.Second)
	r.tick(lost)
	r.clk.Advance(time.Second)
	r.tick(lost)
	if got := r.phases(); got != "machine_lost:kafka-b:start" {
		t.Errorf("after a shorter duration: %q", got)
	}
}

// Deliveries, observations and reads of the channels go on while the teams are replaced: under -race.
func TestTheTeamsAreReplacedWhileTheEngineIsRead(t *testing.T) {
	r := newRig(t)
	team := newHook(t)
	tm := payments
	tm.Webhook.URL = team.URL
	stop := make(chan struct{})
	var wg sync.WaitGroup
	for range 3 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for {
				select {
				case <-stop:
					return
				default:
				}
				r.e.Channels()
				r.e.Deliver(r.ctx)
			}
		}()
	}
	wg.Add(1)
	go func() {
		defer wg.Done()
		for i := 0; ; i++ {
			select {
			case <-stop:
				return
			default:
			}
			r.clk.Advance(time.Minute)
			if err := r.e.Observe(r.ctx, "c", []diag.Issue{offline("payments.in")}, true); err != nil {
				t.Error(err)
				return
			}
			if i > 50 {
				return
			}
		}
	}()
	for i := range 300 {
		if i%2 == 0 {
			r.e.SetTeams([]config.Team{tm})
		} else {
			r.e.SetTeams(nil)
		}
		r.e.SetMinDuration(time.Duration(i%3) * time.Minute)
	}
	close(stop)
	wg.Wait()
}
