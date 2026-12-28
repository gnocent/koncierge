package alerts

import (
	"slices"
	"testing"
	"time"

	"koncierge/internal/config"
	"koncierge/internal/diag"
	"koncierge/internal/store"
)

// rootThen opens the root, then the problems in the window, and lets them last.
func (r *rig) rootThen(root diag.Issue, others ...diag.Issue) {
	r.t.Helper()
	r.opened(root)
	r.clk.Advance(time.Minute)
	r.tick(append([]diag.Issue{root}, others...)...)
	r.clk.Advance(3 * time.Minute)
	r.tick(append([]diag.Issue{root}, others...)...)
}

func linkOn(root string, touch, of int, complete bool) *diag.LinkTo {
	return &diag.LinkTo{Root: root, Touching: diag.Touching{Touch: touch, Of: of, Complete: complete}}
}

func TestStartOfALinkedAlertIsHeldOnTheChannelsOfItsRoot(t *testing.T) {
	r := newRig(t)
	r.rootThen(rack, lag)
	if got := r.phases(); got != "rack_lost:dc-b:start" {
		t.Fatalf("messages: %s", got)
	}
	a := r.stored(lag.ID)
	if a.Notified == 0 || len(a.Link.Held) != 1 || a.Link.Held[0] != ChannelWebhook {
		t.Errorf("held: %+v notified %d", a.Link, a.Notified)
	}
	// The growth of what is held is not a start: the end of the root goes on as before.
	r.clk.Advance(time.Minute)
	r.tick(rack, lag)
	if got := r.phases(); got != "rack_lost:dc-b:start" {
		t.Errorf("messages: %s", got)
	}
}

func TestNothingHeldWhenTheLinkIsNotProved(t *testing.T) {
	cases := map[string]func(*diag.Issue, *diag.Issue){
		"one object off the root": func(_, l *diag.Issue) { l.Link = linkOn(rack.ID, 2, 3, true) },
		"incomplete names":        func(_, l *diag.Issue) { l.Link = linkOn(rack.ID, 3, 3, false) },
		"worse than its root": func(root, l *diag.Issue) {
			root.Severity = diag.Warn
			l.Severity = diag.Severe
		},
		"never held class": func(_, l *diag.Issue) { l.Kind, l.ID = diag.KindRetentionRisk, diag.KindRetentionRisk },
	}
	for name, f := range cases {
		t.Run(name, func(t *testing.T) {
			r := newRig(t)
			root, l := rack, lag
			f(&root, &l)
			r.rootThen(root, l)
			if got := r.phases(); got != root.ID+":start "+l.ID+":start" {
				t.Errorf("messages: %s", got)
			}
			if h := r.stored(l.ID).Link.Held; len(h) != 0 {
				t.Errorf("held %v", h)
			}
		})
	}
}

func TestNothingHeldUnderASilenceOnTheRootOrWhenTheRootIsAbsent(t *testing.T) {
	r := newRig(t)
	r.opened(rack)
	if _, err := r.st.AddSilence(r.ctx, store.Silence{Cluster: "c", Object: "rack_lost", Until: r.clk.Now().Add(time.Hour).UnixMilli(), Author: "me"}); err != nil {
		t.Fatal(err)
	}
	r.tick(rack, lag)
	r.clk.Advance(3 * time.Minute)
	r.tick(rack, lag)
	if got := r.phases(); got != "rack_lost:dc-b:start growing_lag:start" {
		t.Errorf("silenced root: %s", got)
	}
	r = newRig(t)
	r.opened(rack)
	r.tick(lag) // the root is not in this reading
	r.clk.Advance(3 * time.Minute)
	r.tick(lag)
	if got := r.phases(); got != "rack_lost:dc-b:start growing_lag:start rack_lost:dc-b:end" {
		t.Errorf("absent root: %s", got)
	}
}

// A channel that heard nothing of the root is served: only severe reaches the webhook, the root is a warning.
func TestChannelThatDidNotHearTheRootIsServed(t *testing.T) {
	r := newRig(t)
	r.setNotify(config.AlertNotify{Channels: []config.NotifyChannel{{Channel: "webhook", MinSeverity: "severe"}}})
	fenced := diag.Issue{ID: "broker_fenced", Kind: diag.KindBrokerFenced, Severity: diag.Warn, Total: 1, Focus: diag.Focus{Brokers: []int32{4}}}
	l := lag
	l.Severity, l.Link = diag.Severe, linkOn(fenced.ID, 3, 3, true)
	r.tick(fenced)
	r.clk.Advance(3 * time.Minute)
	r.tick(fenced)
	r.tick(fenced, l)
	r.clk.Advance(3 * time.Minute)
	r.tick(fenced, l)
	if got := r.phases(); got != "growing_lag:start" {
		t.Errorf("messages: %s", got)
	}
}

// What a rule or a problem tells: the channels that hear its severity, a warning when there is none yet, and
// those of the teams that own an object of it.
func TestTells(t *testing.T) {
	r := newRig(t)
	e := r.e
	e.SetNotify(config.AlertNotify{Channels: []config.NotifyChannel{{Channel: ChannelWebhook, MinSeverity: diag.Severe}}})
	if got := e.Tells(diag.KindGrowingLag, "", nil, nil); len(got) != 0 {
		t.Errorf("a warning under the least severity: %v", got)
	}
	if got := e.Tells(diag.KindGrowingLag, diag.Severe, nil, nil); !slices.Equal(got, []string{ChannelWebhook}) {
		t.Errorf("severe: %v", got)
	}
	e.SetTeams([]config.Team{{Name: "web", Groups: []string{"^web"}, Webhook: config.AlertWebhook{URL: "http://web.invalid/hook"}}})
	want := []string{"team:web:webhook"}
	if got := e.Tells(diag.KindGrowingLag, "", []string{"web-pages"}, nil); !slices.Equal(got, want) {
		t.Errorf("the team of an object: %v", got)
	}
	if got := e.Tells(diag.KindRuleCrossed, "", []string{"web-pages"}, []string{"web"}); !slices.Equal(got, want) {
		t.Errorf("the teams of the diagnosis: %v", got)
	}
}
