package main

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"koncierge/internal/clock"
	"koncierge/internal/config"
	"koncierge/internal/connect"
	connectfake "koncierge/internal/connect/fake"
	connecthistory "koncierge/internal/connect/history"
	"koncierge/internal/sim"
	"koncierge/internal/store"
)

// Fifteen days of the history of the Connect cluster of the simulated cluster `histoire` (preset small, a simulated Connect), written
// as the server writes it: the scenario of internal/connect/fake (failures on Monday mornings, restarts by people and by nobody,
// a pause, a stop, a worker that changes, a configuration changed through Connect, a connector made and deleted, a change made
// while the audit trail cannot be read, a Connect silent for four minutes) is played at its dates, on a clock that the seed sets.
// Each reading is made by the client of the server and given to the journal of the server (internal/connect/history), with a
// capture of the cluster to date its events, and the gestures of Koncierge are written to the audit trail as the action route
// writes them. The scenario ends in the state of the Connect that the server simulates, so that its first reading adds
// nothing. Before the first reading, two events of an earlier version stand in the journal (a failure and its end).
const (
	connectName = "main"
	readEvery   = 30 * time.Second
)

// gestures is the audit trail of the seed: the one of the store, that can be made unreadable.
type gestures struct {
	st       *store.Store
	unusable bool
}

func (g *gestures) AuditsOnTarget(ctx context.Context, target string, from, to int64, limit int) ([]store.AuditEntry, error) {
	if g.unusable {
		return nil, errors.New("the audit trail cannot be read")
	}
	return g.st.AuditsOnTarget(ctx, target, from, to, limit)
}

func seedConnect(ctx context.Context, data, cluster string, end time.Time) error {
	steps, legacy := connectfake.Scenario(end)
	end = end.UTC().Truncate(time.Minute)
	start := end.Add(-connectfake.ScenarioStart)
	clk := clock.NewManual(start.Add(-12 * 24 * time.Hour))
	ret := config.Retention{Fine: 3 * time.Hour, Coarse: 72 * time.Hour, Aggregates: 15 * 24 * time.Hour, Topology: 15 * 24 * time.Hour}
	hist, err := store.OpenHistory(ctx, data, cluster, clk, ret)
	if err != nil {
		return err
	}
	defer hist.Close()
	st, err := store.Open(ctx, data, clk)
	if err != nil {
		return err
	}
	defer st.Close()
	sc, err := sim.New("small", clk)
	if err != nil {
		return err
	}
	final, err := sc.Topology(ctx)
	if err != nil {
		return err
	}
	// capture writes a capture of the cluster at the date of the clock: it dates what the journal writes at that reading.
	capture := func() error {
		topo := *final
		topo.At = clk.Now().UnixMilli()
		topo.Config.At = topo.At
		topo.MovesAt = topo.At
		_, _, err := hist.Ingest(ctx, &topo, store.CaptureOK, 100*time.Millisecond)
		return err
	}
	at := func(t time.Time) error { clk.Set(t); return capture() }

	for _, l := range legacy {
		if err := at(l.At); err != nil {
			return err
		}
		typ, sev, details := store.EvConnectorRecovered, store.SevInfo, map[string]any{"connect": connectName, "connector": l.Connector, "state": "RUNNING"}
		if l.Failed {
			typ, sev = store.EvConnectorFailed, store.SevWarn
			details["state"], details["failed_tasks"], details["trace"] = "RUNNING", 1, connect.TraceStart(connectfake.FailedTrace)
		}
		if _, err := hist.RecordEvent(ctx, typ, sev, connectName+"/"+l.Connector, 0, details); err != nil {
			return err
		}
	}

	fake := connectfake.Initial()
	client, err := connect.New(config.Connect{Name: connectName, URLs: []string{connectfake.SimURL}, Sim: true}, fake.Transport())
	if err != nil {
		return err
	}
	trail := &gestures{st: st}
	j := &connecthistory.Journal{
		Cluster: cluster, Connect: connectName, Sink: hist, GapAfter: 1000 * 24 * time.Hour,
		Wall: func() int64 { return clk.Now().UnixMilli() }, Zone: func() *time.Location { return time.UTC },
		Audits: func() connecthistory.Audits { return trail },
	}
	// read is one reading of the Connect cluster at a date.
	read := func(t time.Time) error {
		if err := at(t); err != nil {
			return err
		}
		list, err := client.Connectors(ctx)
		if err != nil {
			return err
		}
		return j.Observe(ctx, t.UnixMilli(), list)
	}
	if err := read(start); err != nil {
		return err
	}
	last := start
	for _, s := range steps {
		// A reading just before: the change is bounded by it, not by the one of hours ago.
		if t := s.At.Add(-readEvery); t.After(last.Add(readEvery)) {
			if err := read(t); err != nil {
				return err
			}
			last = t
		}
		clk.Set(s.At)
		// A gesture of Koncierge goes the way the route of actions takes it: the mark "gesture under way" is on the connector while the
		// change is made, the readings leave it alone until the mark is lifted 10 seconds after the end, and the entry of the audit
		// trail is written as the action ends. Nothing here needs the server: the mark is the one of the journal.
		var end func()
		if s.Gesture != nil {
			end = j.Gesture(strings.Split(s.Gesture.Target, "/")[1])
		}
		if s.Do != nil {
			s.Do(fake)
		}
		if g := s.Gesture; g != nil {
			clk.Set(s.At.Add(3 * time.Second)) // the entry is written when the action ends
			end()
			action := "action." + g.Action
			if g.Failed {
				action = "action.failed." + g.Action
			}
			if err := st.Audit(ctx, g.Actor, action, cluster+"/"+g.Target, map[string]any{"state": map[bool]string{true: "failed", false: "done"}[g.Failed]}); err != nil {
				return err
			}
		}
		trail.unusable = s.NoAudit
		readAt := s.At.Add(readEvery)
		if s.Outage > 0 {
			j.Down(ctx, readAt.UnixMilli(), &connect.Error{Message: "no address answers"})
			j.GapAfter, readAt = 0, s.At.Add(s.Outage)
		}
		if err := read(readAt); err != nil {
			return err
		}
		j.GapAfter, trail.unusable, last = 1000*24*time.Hour, false, readAt
	}
	if end.After(last) {
		if err := read(end); err != nil {
			return err
		}
	}
	if j.Known("audit-sink") == nil {
		return fmt.Errorf("the seed of %s read no connector", cluster)
	}
	return nil
}
