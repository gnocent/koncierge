package diag

import (
	"encoding/json"
	"strconv"
	"testing"
)

func TestTheStopsArrivalsAndSettingsOfABroker(t *testing.T) {
	const min = 60_000
	got := BrokerChanges(BrokerChangesInput{Stops: []StopRun{
		{Ref: "s1", LeftAt: 100 * min, BackAt: 114 * min, DownMs: 14 * min, How: "clean", HowBy: "shutdown"},
		{Ref: "s2", BackAt: 300 * min, DownMs: 5 * min}, // the departure was not seen
	},
		Joins: []JoinSeen{
			{Ref: "j1", At: 114*min + 30_000}, // the return of s1
			{Ref: "j2", At: 200 * min},        // an arrival of its own
		},
		Configs: []ConfigSeen{
			{Ref: "c1", At: 115 * min, Changes: []map[string]string{{"key": "a", "from": "168", "to": "72"}}},
			{Ref: "c2", At: 115 * min, Changes: []map[string]string{{"key": "b", "to": ""}}},
		},
	})
	want := []struct {
		id, kind string
		from, to int64
	}{
		{"s2", ChangeStop, 295 * min, 300 * min},
		{"j2", ChangeJoined, 200 * min, 200 * min},
		{"c1", ChangeConfig, 115 * min, 115 * min},
		{"s1", ChangeStop, 100 * min, 114 * min},
	}
	if len(got) != len(want) {
		t.Fatalf("%+v", got)
	}
	for i, w := range want {
		if c := got[i]; c.ID != w.id || c.Kind != w.kind || c.From != w.from || c.To != w.to {
			t.Errorf("%d: %+v, want %+v", i, c, w)
		}
	}
	if l := got[2].Lines; len(l) != 2 || *l[0].Old != "168" || *l[0].New != "72" || l[1].Old != nil || l[1].New == nil {
		t.Errorf("lines %+v", l)
	}
}

func TestAStopWithoutReturnEndsAtTheNextArrival(t *testing.T) {
	stops := []StopRun{{Ref: "s", LeftAt: 1_000_000}}
	if got := BrokerChanges(BrokerChangesInput{Stops: stops}); len(got) != 1 || got[0].To != 0 {
		t.Errorf("still away: %+v", got)
	}
	got := BrokerChanges(BrokerChangesInput{Stops: stops, Joins: []JoinSeen{{Ref: "j", At: 1_600_000}}})
	if len(got) != 1 || got[0].To != 1_600_000 || got[0].DownMs != 600_000 {
		t.Errorf("back: %+v", got)
	}
}

func seen(ref, typ string, at int64, subject, details string) EventSeen {
	return EventSeen{Ref: ref, Type: typ, At: at, Subject: subject, Details: json.RawMessage(details)}
}

func TestTheMovesTheISRAndTheLeadersOfABroker(t *testing.T) {
	const min = 60_000
	got := BrokerChanges(BrokerChangesInput{
		Broker: 6,
		Stops:  []StopRun{{Ref: "stop", LeftAt: 100 * min, BackAt: 110 * min}},
		Sizes:  map[string]int64{"a/0": 10, "a/1": 5},
		Events: []EventSeen{
			// Two partitions received, the replica they replace leaving later.
			seen("m1", "replicas_changed", 10*min, "a/0", `{"from":[1,2],"to":[6,1,2]}`),
			seen("m2", "replicas_changed", 12*min, "a/1", `{"from":[1,3],"to":[6,1,3]}`),
			seen("m3", "replicas_changed", 14*min, "a/0", `{"from":[6,1,2],"to":[6,1]}`),
			seen("m4", "replicas_changed", 60*min, "b/0", `{"from":[6,1],"to":[2,1]}`),
			seen("m5", "replicas_changed", 61*min, "b/1", `{"from":[1,2],"to":[2,1]}`),
			// During the stop: two leaders gone to others, one to nobody.
			seen("l1", "leader_changed", 100*min, "a/0", `{"from":6,"to":1}`),
			seen("l2", "leader_changed", 100*min, "a/1", `{"from":6,"to":1}`),
			seen("o1", "partition_offline", 100*min, "c/0", `{"from":6,"isr":[]}`),
			seen("l3", "leader_changed", 111*min, "a/0", `{"from":1,"to":6}`),
			seen("s1", "isr_shrunk", 100*min, "a/0", `{"removed":[6]}`),
			seen("s2", "isr_shrunk", 100*min, "a/1", `{"removed":[6]}`),
			seen("e1", "isr_expanded", 111*min, "a/0", `{"added":[6]}`),
			seen("e2", "isr_expanded", 112*min, "a/1", `{"added":[6]}`),
			// A round trip between two readings, without a stop.
			seen("f", "isr_shrunk", 200*min, "a/0", `{"removed":[6],"returned_after_ms":180000}`),
		},
	})
	if len(got) != 5 {
		t.Fatalf("%+v", got)
	}
	flap, isr, stop, gave, took := got[0], got[1], got[2], got[3], got[4]
	if flap.Kind != ChangeISR || flap.To != 203*min || flap.PartitionsMax != 1 || flap.Cause != "" {
		t.Errorf("flap %+v", flap)
	}
	if isr.Kind == ChangeStop {
		isr, stop = stop, isr
	}
	if isr.ID != "s1" || isr.To != 112*min || isr.PartitionsMax != 2 || isr.Cause != "stop" {
		t.Errorf("isr %+v", isr)
	}
	if l := stop.Led; l == nil || l.Count != 3 || l.Offline != 1 || len(l.Peers) != 1 || l.Peers[0].Broker != 1 || l.Peers[0].Count != 2 {
		t.Errorf("led %+v", stop.Led)
	}
	if gave.ID != "m4" || gave.Given != 1 || gave.Received != 0 || gave.Bytes != nil || len(gave.Peers) != 1 || gave.Peers[0].Broker != 2 {
		t.Errorf("given %+v", gave)
	}
	if took.ID != "m1" || took.Received != 2 || took.Topics != 1 || took.Batches != 2 || took.To != 14*min || took.Bytes == nil || *took.Bytes != 15 {
		t.Errorf("received %+v", took)
	}
}

func TestTheDirectoriesAndTheDiskOfABroker(t *testing.T) {
	const min = 60_000
	got := BrokerChanges(BrokerChangesInput{
		Broker:     6,
		DiskTarget: 0.85,
		Disk:       []Sample{{T: 60, V: 0.8}, {T: 120, V: 0.86}, {T: 180, V: 0.96}, {T: 240, V: 0.9}, {T: 300, V: 0.5}},
		Events: []EventSeen{
			seen("d1", "log_dir_offline", 100*min, "6", `{"broker":6,"dir":"/d2"}`),
			seen("x", "log_dir_offline", 100*min, "7", `{"broker":7,"dir":"/d2"}`),
			seen("d2", "log_dir_online", 130*min, "6", `{"broker":6,"dir":"/d2"}`),
		},
	})
	if len(got) != 3 {
		t.Fatalf("%+v", got)
	}
	if d := got[0]; d.Kind != ChangeDirs || d.Dir != "/d2" || !d.Offline || d.To != 130*min {
		t.Errorf("dir %+v", d)
	}
	if a, b := got[1], got[2]; a.Limit != 0.95 || a.From != 180_000 || a.To != 240_000 || b.Limit != 0.85 || b.From != 120_000 || b.To != 300_000 {
		t.Errorf("disk %+v %+v", a, b)
	}
}

func TestADepartureAndAReturnWithoutItsDurationAreOneStop(t *testing.T) {
	const min = 60_000
	got := BrokerChanges(BrokerChangesInput{
		Stops: []StopRun{{Ref: "left", LeftAt: 10 * min}, {Ref: "back", BackAt: 20 * min, How: "clean"}},
		Joins: []JoinSeen{{Ref: "j", At: 20 * min}},
	})
	if len(got) != 1 || got[0].ID != "left" || got[0].To != 20*min || got[0].DownMs != 10*min || got[0].How != "clean" {
		t.Errorf("%+v", got)
	}
}

func TestADeletedTopicIsNoLongerOutOfTheISR(t *testing.T) {
	const min = 60_000
	got := BrokerChanges(BrokerChangesInput{Broker: 6, Events: []EventSeen{
		seen("s1", "isr_shrunk", 10*min, "t/0", `{"removed":[6]}`),
		seen("d", "topic_deleted", 20*min, "t", `{}`),
		seen("s2", "isr_shrunk", 30*min, "tt/0", `{"removed":[6]}`),
		seen("e2", "isr_expanded", 40*min, "tt/0", `{"added":[6]}`),
	}})
	if len(got) != 2 || got[0].To != 40*min || got[0].PartitionsMax != 1 || got[1].To != 20*min {
		t.Errorf("%+v", got)
	}
}

func TestTheOtherEndOfALongMoveIsTold(t *testing.T) {
	const min = 60_000
	job := func(e EventSeen) EventSeen { e.Job = 7; return e }
	got := BrokerChanges(BrokerChangesInput{Broker: 6, Events: []EventSeen{
		// Given: the copy to 2 takes long, and the broker is only named when it leaves.
		seen("g1", "replicas_changed", 10*min, "a/0", `{"from":[6,1],"to":[2,1,6]}`),
		seen("g2", "replicas_changed", 60*min, "a/0", `{"from":[2,1,6],"to":[2,1]}`),
		// Received, without a job: the donor leaves long after.
		seen("r1", "replicas_changed", 200*min, "b/0", `{"from":[1,3],"to":[6,1,3]}`),
		seen("r2", "replicas_changed", 260*min, "b/0", `{"from":[6,1,3],"to":[6,1]}`),
		// Received by a job.
		job(seen("j1", "replicas_changed", 400*min, "c/0", `{"from":[1,4],"to":[6,1,4]}`)),
		job(seen("j2", "replicas_changed", 500*min, "c/0", `{"from":[6,1,4],"to":[6,1]}`)),
		// A replacement before an unrelated removal is not its other end.
		seen("x1", "replicas_changed", 600*min, "d/0", `{"from":[6,5],"to":[6,9]}`),
		seen("x2", "replicas_changed", 700*min, "d/0", `{"from":[6,9],"to":[1,9]}`),
	}})
	peer := map[string]int32{}
	for _, c := range got {
		if len(c.Peers) == 1 {
			peer[c.ID] = c.Peers[0].Broker
		}
	}
	if len(got) != 4 || peer["g2"] != 2 || peer["r1"] != 3 || peer["j1"] != 4 || peer["x2"] != 1 {
		t.Errorf("%v %+v", peer, got)
	}
}

func TestAPartitionAddedThenRemovedIsNotMoved(t *testing.T) {
	const min = 60_000
	cancelled := []EventSeen{
		seen("a1", "replicas_changed", 10*min, "a/0", `{"from":[1,2],"to":[6,1,2]}`),
		seen("a2", "replicas_changed", 12*min, "a/0", `{"from":[6,1,2],"to":[1,2]}`),
	}
	in := BrokerChangesInput{Broker: 6, Events: cancelled, Sizes: map[string]int64{"a/0": 10, "b/0": 5}}
	if got := BrokerChanges(in); len(got) != 0 {
		t.Errorf("cancelled: %+v", got)
	}
	in.Events = append(in.Events, seen("b", "replicas_changed", 11*min, "b/0", `{"from":[1,2],"to":[6,2]}`))
	got := BrokerChanges(in)
	if len(got) != 1 || got[0].Received != 1 || got[0].Given != 0 || got[0].Topics != 1 || got[0].Batches != 1 || got[0].Bytes == nil || *got[0].Bytes != 5 {
		t.Errorf("%+v", got)
	}
}

func TestAPartitionThatFindsALeaderDuringTheStopIsTakenOver(t *testing.T) {
	const min = 60_000
	got := BrokerChanges(BrokerChangesInput{Broker: 6, Stops: []StopRun{{Ref: "s", LeftAt: 100 * min, BackAt: 120 * min}}, Events: []EventSeen{
		seen("o1", "partition_offline", 100*min, "a/0", `{"from":6,"isr":[]}`),
		seen("o2", "partition_offline", 100*min, "a/1", `{"from":6,"isr":[]}`),
		seen("n1", "partition_online", 101*min, "a/0", `{"to":2}`),
		seen("n2", "partition_online", 121*min, "a/1", `{"to":6}`),
	}})
	if len(got) != 1 {
		t.Fatalf("%+v", got)
	}
	if l := got[0].Led; l == nil || l.Count != 2 || l.Offline != 1 || len(l.Peers) != 1 || l.Peers[0].Broker != 2 || l.Peers[0].Count != 1 {
		t.Errorf("%+v", l)
	}
}

// Without a log of the metadata the return is an arrival, seen by the next reading, 30 s later.
func TestAnArrivalRightAfterTheDepartureEndsTheStop(t *testing.T) {
	got := BrokerChanges(BrokerChangesInput{Stops: []StopRun{{Ref: "s", LeftAt: 1_000_000}}, Joins: []JoinSeen{{Ref: "j", At: 1_030_000}}})
	if len(got) != 1 || got[0].Kind != ChangeStop || got[0].To != 1_030_000 || got[0].DownMs != 30_000 {
		t.Errorf("%+v", got)
	}
}

// A broker emptied outside Koncierge writes many changes: each is decoded once.
func TestTheChangesOfReplicasAreDecodedOnce(t *testing.T) {
	const n = 500
	in := BrokerChangesInput{Broker: 6}
	for i := range n {
		p := "t/" + strconv.Itoa(i)
		in.Events = append(in.Events,
			seen("a"+p, "replicas_changed", int64(i)*1000, p, `{"from":[6,1],"to":[2,6,1]}`),
			seen("r"+p, "replicas_changed", int64(i)*1000+500, p, `{"from":[2,6,1],"to":[2,1]}`))
	}
	if got := BrokerChanges(in); len(got) != 1 || got[0].Given != n {
		t.Fatalf("%+v", got)
	}
	if per := testing.AllocsPerRun(1, func() { BrokerChanges(in) }) / (2 * n); per > 30 {
		t.Errorf("%.0f allocations an event", per)
	}
}
