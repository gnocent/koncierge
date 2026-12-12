package clusters

import (
	"testing"

	"koncierge/internal/config"
	"koncierge/internal/store"
)

// A rule on events that is off in the environment of the cluster is not followed there (nothing is queued), the objects that its
// except sets aside are not told (the route of the rules and the follower of the journal read the same eventRulesOf).
func TestEventRulesAreFollowedByEnvironmentAndExcept(t *testing.T) {
	e := newEventsRig(t)
	e.c.Cfg.Environment = "development"
	reg := &Registry{byID: map[string]*Cluster{"demo": e.c}}
	reg.SetEventRules(e.st, []config.EventRule{
		{Name: "coupee-ici", Types: []string{store.EvTopicCreated}, OffIn: []string{"development"}},
		{Name: "sauf-tmp", Types: []string{store.EvTopicCreated}, Except: "^tmp-"},
		{Name: "ailleurs", Types: []string{store.EvTopicCreated}, Clusters: []string{"autre"}},
	})
	e.rules = reg.eventRulesOf("demo")
	if len(e.rules) != 1 || e.rules[0].Name != "sauf-tmp" {
		t.Fatalf("the list of the cluster: %+v", e.rules)
	}
	e.restart()
	e.step()
	e.record(store.EvTopicCreated, "tmp-", 2)
	e.record(store.EvTopicCreated, "fresh", 1)
	e.step()
	e.wait(eventWindow)
	e.step()
	got := e.told()
	if len(got) != 1 || got[0].Rule != "sauf-tmp" || got[0].Total != 1 || got[0].Items[0] != "fresh0" {
		t.Fatalf("told: %+v", got)
	}
}

// hotEvents makes the tracker of the rig read the rules from a list that the test changes, as the registry does after a save.
func hotEvents(e *eventsRig, rules ...config.EventRule) *[]config.EventRule {
	cur := rules
	e.rules = rules
	e.restart()
	e.tr.list = func() []config.EventRule { return cur }
	return &cur
}

// The rules on events are in force without a restart: a window that is open keeps its rule's events, filtered and with the severity
// of the new rule; a rule that is taken out or cut loses its window without a message; a rule that is added sees only what comes
// after.
func TestEventRulesAreSwappedHot(t *testing.T) {
	base := config.EventRule{Name: "topics", Types: []string{store.EvTopicCreated}, Severity: "info"}
	// The severity changed during the window: the message leaves with the new one.
	e := newEventsRig(t)
	cur := hotEvents(e, base)
	e.step()
	e.record(store.EvTopicCreated, "prod.", 2)
	e.step()
	sev := base
	sev.Severity = "severe"
	*cur = []config.EventRule{sev}
	e.wait(eventWindow)
	e.step()
	if got := e.told(); len(got) != 1 || got[0].Severity != "severe" || got[0].Total != 2 {
		t.Fatalf("severity: %+v", got)
	}

	// A match that is narrowed: the events that it sets aside leave the window.
	e = newEventsRig(t)
	cur = hotEvents(e, base)
	e.step()
	e.record(store.EvTopicCreated, "prod.", 2)
	e.record(store.EvTopicCreated, "dev.", 3)
	e.step()
	narrow := base
	narrow.Match = `^prod\.`
	*cur = []config.EventRule{narrow}
	e.wait(eventWindow)
	e.step()
	if got := e.told(); len(got) != 1 || got[0].Total != 2 {
		t.Fatalf("match: %+v", got)
	}

	// A window whose events are all set aside goes; a rule taken out or cut loses its window; none of them tells anything.
	for name, next := range map[string][]config.EventRule{
		"emptied":   {{Name: "topics", Types: []string{store.EvTopicCreated}, Except: "."}},
		"taken out": nil,
		"cut here":  {{Name: "topics", Types: []string{store.EvTopicCreated}, OffIn: []string{"production"}}},
	} {
		e = newEventsRig(t)
		cur = hotEvents(e, base)
		e.step()
		e.record(store.EvTopicCreated, "prod.", 2)
		e.step()
		reg := &Registry{byID: map[string]*Cluster{"demo": e.c}}
		e.c.Cfg.Environment = "production"
		reg.SetEventRules(e.st, next)
		*cur = reg.eventRulesOf("demo")
		e.wait(eventWindow)
		e.step()
		if got := e.told(); len(got) != 0 {
			t.Errorf("%s: told %+v", name, got)
		}
	}

	// A rule that is added sees nothing of what was written before.
	e = newEventsRig(t)
	cur = hotEvents(e)
	e.step()
	e.record(store.EvTopicCreated, "before.", 2)
	e.step()
	*cur = []config.EventRule{base}
	e.step()
	e.record(store.EvTopicCreated, "after.", 1)
	e.step()
	e.wait(eventWindow)
	e.step()
	if got := e.told(); len(got) != 1 || got[0].Total != 1 || got[0].Items[0] != "after.0" {
		t.Fatalf("added: %+v", got)
	}
}

// The swap by the registry replaces the list under its readers and forgets the replays of the rules that are gone.
func TestSwapEventRulesReplacesTheListOfTheClusters(t *testing.T) {
	e := newEventsRig(t)
	reg := &Registry{byID: map[string]*Cluster{"demo": e.c}, list: []*Cluster{e.c}}
	reg.SetEventRules(e.st, []config.EventRule{{Name: "a", Types: []string{store.EvTopicCreated}}})
	if got := reg.eventRulesOf("demo"); len(got) != 1 {
		t.Fatal(got)
	}
	e.c.replay.done = map[string]replayDone{eventJob(&config.EventRule{Types: []string{store.EvTopicCreated}}).key: {}, eventJob(&config.EventRule{Types: []string{store.EvTopicDeleted}}).key: {}}
	reg.SwapEventRules([]config.EventRule{{Name: "b", Types: []string{store.EvTopicDeleted}}})
	if got := reg.eventRulesOf("demo"); len(got) != 1 || got[0].Name != "b" {
		t.Fatalf("%+v", got)
	}
	if len(e.c.replay.done) != 1 {
		t.Errorf("replays kept: %d", len(e.c.replay.done))
	}
}
