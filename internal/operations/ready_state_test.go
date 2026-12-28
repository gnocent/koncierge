package operations

import (
	"slices"
	"testing"

	"koncierge/internal/diag"
	"koncierge/internal/source"
)

var (
	trio   = []int32{1, 2, 3}
	combo  = map[string]string{"process.roles": "broker,controller"}
	zk     = map[string]string{"log.dirs": "/d"}
	dedic  = map[string]string{"process.roles": "broker"}
	quorum = &source.Quorum{Voters: []int32{1, 2, 3}}
)

func cluster(cfg map[string]string, q *source.Quorum, topics ...source.Topic) *source.Topology {
	t := &source.Topology{At: 1000, Topics: topics, Quorum: q}
	for _, id := range trio {
		t.Brokers = append(t.Brokers, source.Broker{ID: id, Config: cfg})
	}
	return t
}

// One row of the table of the plan each, with the priority that the row wins over the following ones.
func TestReadyTheTableOfVerdicts(t *testing.T) {
	good := one("t", 2, rp(0, 2, trio, trio))
	cases := []struct {
		name   string
		in     ReadyInput
		want   ReadyVerdict
		reason string
	}{
		{"yes", ReadyInput{Topology: cluster(combo, quorum, good), Scope: []int32{1}}, ReadyYes, ""},
		{"no capture", ReadyInput{Scope: []int32{1}}, ReadyUnknown, "no_capture"},
		{"capture older than three rhythms", ReadyInput{Topology: cluster(combo, quorum, good), Scope: []int32{1}, Now: 1000 + 3001, Rhythm: 1000}, ReadyUnknown, "capture_old"},
		{"capture at three rhythms: still good", ReadyInput{Topology: cluster(combo, quorum, good), Scope: []int32{1}, Now: 1000 + 3000, Rhythm: 1000}, ReadyYes, ""},
		{"unreachable", ReadyInput{Topology: cluster(combo, quorum, good), Scope: []int32{1}, Unreachable: true}, ReadyUnknown, "unreachable"},
		{"read errors", ReadyInput{Topology: func() *source.Topology { c := cluster(combo, quorum, good); c.Errors = []string{"x"}; return c }(), Scope: []int32{1}}, ReadyUnknown, "read_errors"},
		{"topic configuration unread", ReadyInput{Topology: cluster(combo, quorum, source.Topic{Name: "u", MinISR: 2, ConfigUnread: true, Partitions: []source.Partition{rp(0, 2, trio, trio)}}), Scope: []int32{1}}, ReadyUnknown, "topic_config_unread"},
		{"minimum 0", ReadyInput{Topology: cluster(combo, quorum, one("u", 0, rp(0, 2, trio, trio))), Scope: []int32{1}}, ReadyUnknown, "topic_config_unread"},
		{"broker configuration unread", ReadyInput{Topology: cluster(nil, nil, good), Scope: []int32{1}}, ReadyUnknown, "broker_config_unread"},
		{"quorum null with controllers", ReadyInput{Topology: cluster(combo, nil, good), Scope: []int32{1}}, ReadyUnknown, "quorum_unread"},
		{"unknown beats no", ReadyInput{Topology: cluster(combo, nil, one("t", 1, rp(0, 1, []int32{1}, []int32{1}))), Scope: []int32{1}}, ReadyUnknown, "quorum_unread"},
		{"no: no replica left", ReadyInput{Topology: cluster(combo, quorum, one("t", 1, rp(0, 1, []int32{1}, []int32{1}))), Scope: []int32{1}}, ReadyNo, "hopeless"},
		{"no: under the minimum even all back", ReadyInput{Topology: cluster(combo, quorum, good), Scope: []int32{1, 2}}, ReadyNo, "hopeless"},
		{"no: the majority of the quorum lost", ReadyInput{Topology: cluster(combo, quorum, one("t", 1, rp(0, 3, trio, trio))), Scope: []int32{1, 2}}, ReadyNo, "quorum_lost"},
		{"no beats wait", ReadyInput{Topology: cluster(combo, quorum, one("t", 1, rp(0, 1, []int32{1}, []int32{1}), rp(1, 2, trio, []int32{2, 3}))), Scope: []int32{1}}, ReadyNo, "hopeless"},
		{"wait: a replica to come back keeps the partition offline", ReadyInput{Topology: cluster(combo, quorum, one("t", 1, rp(0, 1, trio, []int32{1}))), Scope: []int32{1}}, ReadyWait, "offline"},
		{"wait: under the minimum for a replica to come", ReadyInput{Topology: cluster(combo, quorum, one("t", 2, rp(0, 1, []int32{1, 2, 3, 4}, []int32{1, 2}))), Scope: []int32{1}}, ReadyWait, "under_min"},
		{"wait: a replica of the scope out of sync", ReadyInput{Topology: cluster(combo, quorum, one("t", 1, rp(0, 2, trio, []int32{2, 3}))), Scope: []int32{1}}, ReadyWait, "out_of_isr"},
		{"wait: a broker of another unit is down", ReadyInput{Topology: cluster(dedic, nil, good), Scope: []int32{1}, Stopped: []int32{2}}, ReadyWait, "other_unit_stopped"},
		{"wait: a reassignment on the brokers", ReadyInput{Topology: cluster(combo, quorum, one("t", 1, source.Partition{Leader: 2, Replicas: trio, ISR: trio, Removing: []int32{1}})), Scope: []int32{1}}, ReadyWait, "reassigning"},
		{"wait: already offline with a replica in the scope", ReadyInput{Topology: cluster(combo, quorum, one("t", 1, rp(0, -1, trio, nil))), Scope: []int32{1}}, ReadyWait, "already"},
		{"wait beats yes but", ReadyInput{Topology: cluster(combo, quorum, one("t", 3, rp(0, 2, trio, trio)), one("u", 1, rp(0, 2, trio, []int32{2, 3}))), Scope: []int32{1}}, ReadyWait, "out_of_isr"},
		{"yes but: minimum equals the factor", ReadyInput{Topology: cluster(combo, quorum, one("t", 3, rp(0, 2, trio, trio))), Scope: []int32{1}}, ReadyYesBut, "acks_all_refused"},
		{"dedicated controllers: the quorum is not the subject", ReadyInput{Topology: cluster(dedic, nil, good), Scope: []int32{1}}, ReadyYes, ""},
		{"ZooKeeper: no quorum, not the subject", ReadyInput{Topology: cluster(zk, nil, good), Scope: []int32{1}}, ReadyYes, ""},
	}
	for _, c := range cases {
		got := Judge(c.in)
		if got.Verdict != c.want || (c.reason != "" && !slices.Contains(got.Reasons, c.reason)) {
			t.Errorf("%s: %s %v, want %s %s", c.name, got.Verdict, got.Reasons, c.want, c.reason)
		}
	}
	if q := Judge(ReadyInput{Topology: cluster(zk, nil, good), Scope: []int32{1}}).Quorum; q != "not_applicable" {
		t.Errorf("quorum %q", q)
	}
}

// A voter that was silent before Koncierge ever listed it is neither known nor stopped: it does not vote for all that.
func TestReadyASilentVoterDoesNotCount(t *testing.T) {
	q := &source.Quorum{LeaderID: 1, Voters: []int32{1, 2, 3}, LastFetch: map[int32]int64{2: 100_000, 3: 1000}, Newest: 100_000}
	got := Judge(ReadyInput{Topology: cluster(combo, q, one("t", 1, rp(0, 3, trio, trio))), Scope: []int32{2}})
	if got.Verdict != ReadyNo || got.Quorum != "lost" || !contains(got.Reasons, "quorum_lost") {
		t.Errorf("%+v", got)
	}
}

// Neither ready nor safe when a partition of the unit has, or would be left with, one copy in sync.
func TestReadyAndAdviceAtTheMercyOfOneCopy(t *testing.T) {
	topic := func(isr ...int32) source.Topic {
		return source.Topic{Name: "t", MinISR: 1, Partitions: []source.Partition{{Leader: 1, Replicas: []int32{1, 2, 3}, ISR: isr}}}
	}
	for name, c := range map[string]struct {
		isr    []int32
		broker string
		mercy  int
		safe   bool
	}{
		"already one, out of it": {[]int32{1}, "2", 1, false},
		"one left after":         {[]int32{1, 2}, "2", 1, false},
		"two left after":         {[]int32{1, 2, 3}, "2", 0, true},
		"isr not read":           {nil, "2", 0, false},
	} {
		top := cluster(map[string]string{"process.roles": "broker"}, nil, topic(c.isr...))
		id := int32(2)
		got := Judge(ReadyInput{Topology: top, Scope: []int32{id}})
		if got.Counts.AtMercy != c.mercy || (got.Verdict == ReadyYes) != c.safe {
			t.Errorf("%s: judge %+v", name, got)
		}
		if name == "isr not read" && got.Verdict != ReadyUnknown {
			t.Errorf("%s: %s", name, got.Verdict)
		}
		cand := candidate(diag.Input{Topology: top}, UnitDef{ID: c.broker, Kind: "broker", Brokers: []int32{id}})
		if cand.AtMercy != c.mercy || cand.Safe != c.safe || cand.Unknown != (c.isr == nil) {
			t.Errorf("%s: candidate %+v", name, cand)
		}
	}
}
