package checks

import (
	"encoding/json"
	"reflect"
	"strconv"
	"testing"
)

func brokers(cfgs ...map[string]string) []BrokerConfig {
	out := make([]BrokerConfig, len(cfgs))
	for i, c := range cfgs {
		out[i] = BrokerConfig{ID: int32(i + 1), Config: c}
	}
	return out
}

func kv(k, v string) map[string]string { return map[string]string{k: v} }

func TestClusterChecks(t *testing.T) {
	tests := []struct {
		name     string
		in       Input
		check    string
		findings int
		scope    string
		objects  []string
		skipped  string
	}{
		{"unclean majority true", Input{Brokers: brokers(kv(keyUnclean, "true"), kv(keyUnclean, "true"), kv(keyUnclean, "false"))},
			CheckUncleanElection, 1, ScopeCluster, []string{"1", "2"}, ""},
		{"unclean minority true", Input{Brokers: brokers(kv(keyUnclean, "true"), kv(keyUnclean, "false"), kv(keyUnclean, "false"))},
			CheckUncleanElection, 0, "", nil, ""},
		{"unclean tie", Input{Brokers: brokers(kv(keyUnclean, "true"), kv(keyUnclean, "false"))},
			CheckUncleanElection, 0, "", nil, ReasonNoMajority},
		{"unclean no broker read", Input{Brokers: brokers(nil, nil)},
			CheckUncleanElection, 0, "", nil, ReasonNoBrokerRead},
		{"unclean key absent everywhere is skipped", Input{Brokers: brokers(kv("x", "1"), kv("x", "1"))},
			CheckUncleanElection, 0, "", nil, ReasonConfigUnread},
		{"unclean key on one broker only: it alone votes", Input{Brokers: brokers(kv(keyUnclean, "true"), kv("x", "1"))},
			CheckUncleanElection, 1, ScopeCluster, []string{"1"}, ""},
		{"auto create true", Input{Brokers: brokers(kv(keyAutoCreate, "true"), kv(keyAutoCreate, "true"))},
			CheckAutoCreate, 1, ScopeCluster, []string{"1", "2"}, ""},
		{"auto create unread broker ignored", Input{Brokers: brokers(kv(keyAutoCreate, "true"), nil)},
			CheckAutoCreate, 1, ScopeCluster, []string{"1"}, ""},
		{"unclean topic true", Input{Brokers: brokers(kv(keyUnclean, "false")), Topics: []Topic{
			{Name: "b", Set: kv(keyUnclean, "true")}, {Name: "a", Set: kv(keyUnclean, "true")}, {Name: "c", Set: kv(keyUnclean, "false")}}},
			CheckUncleanElection, 1, ScopeTopic, []string{"a", "b"}, ""},
		{"unclean topic false with cluster true: cluster only", Input{Brokers: brokers(kv(keyUnclean, "true")), Topics: []Topic{
			{Name: "c", Set: kv(keyUnclean, "false")}}},
			CheckUncleanElection, 1, ScopeCluster, []string{"1"}, ""},
		{"unclean topic unread", Input{Brokers: brokers(kv(keyUnclean, "false")), Topics: []Topic{
			{Name: "u", ConfigUnread: true, Set: kv(keyUnclean, "true")}}},
			CheckUncleanElection, 0, "", nil, ReasonConfigUnread},
		{"min isr one inherited: one cluster finding", Input{Topics: []Topic{
			{Name: "a", Replication: 3, Settings: kv(KeyMinISR, "1")}, {Name: "b", Replication: 3, Settings: kv(KeyMinISR, "1")},
			{Name: "c", Replication: 3, Settings: kv(KeyMinISR, "2")}}},
			CheckMinISROne, 1, ScopeCluster, []string{"a", "b"}, ""},
		{"min isr one set on topic", Input{Topics: []Topic{
			{Name: "a", Replication: 3, Settings: kv(KeyMinISR, "1"), Set: kv(KeyMinISR, "1")}}},
			CheckMinISROne, 1, ScopeTopic, []string{"a"}, ""},
		{"min isr one needs replication 3", Input{Topics: []Topic{
			{Name: "a", Replication: 2, Settings: kv(KeyMinISR, "1")}}},
			CheckMinISROne, 0, "", nil, ""},
		{"min isr one internal topic that sets it itself", Input{Topics: []Topic{
			{Name: "a", Replication: 3, Skip: true, Settings: kv(KeyMinISR, "1"), Set: kv(KeyMinISR, "1")}}},
			CheckMinISROne, 1, ScopeTopic, []string{"a"}, ""},
		{"min isr one not judged while reassigning", Input{Topics: []Topic{
			{Name: "a", Replication: 3, Reassigning: true, Settings: kv(KeyMinISR, "1")}}},
			CheckMinISROne, 0, "", nil, ""},
		{"min isr one unread", Input{Topics: []Topic{
			{Name: "a", Replication: 3, ConfigUnread: true}}},
			CheckMinISROne, 0, "", nil, ReasonConfigUnread},
		{"min isr one with the replication unread is skipped", Input{ReplicationUnread: true, Topics: []Topic{
			{Name: "a", Settings: kv(KeyMinISR, "1")}}},
			CheckMinISROne, 0, "", nil, ReasonReplicationUnread},
		{"family outlier with the replication unread is skipped", Input{ReplicationUnread: true, Topics: []Topic{
			{Name: "a.1", Family: "a", Settings: kv(KeyMinISR, "1")}}},
			CheckFamilyOutlier, 0, "", nil, ReasonReplicationUnread},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			rep := Run(tc.in)
			var got []Finding
			for _, f := range rep.Findings {
				if f.Check == tc.check {
					got = append(got, f)
				}
			}
			if len(got) != tc.findings {
				t.Fatalf("findings = %+v, want %d", got, tc.findings)
			}
			if tc.findings > 0 {
				if got[0].Scope != tc.scope || !reflect.DeepEqual(got[0].Objects, tc.objects) || got[0].Total != len(tc.objects) {
					t.Fatalf("finding = %+v, want scope %s objects %v", got[0], tc.scope, tc.objects)
				}
			}
			var sk string
			for _, s := range rep.Skipped {
				if s.Check == tc.check {
					sk = s.Reason
				}
			}
			if sk != tc.skipped {
				t.Fatalf("skipped = %q, want %q", sk, tc.skipped)
			}
		})
	}
}

func TestObjectsBounded(t *testing.T) {
	var ts []Topic
	for i := 0; i < 120; i++ {
		ts = append(ts, Topic{Name: "t" + strconv.Itoa(1000+i), Set: kv(keyUnclean, "true")})
	}
	rep := Run(Input{Topics: ts})
	f := rep.Findings[0]
	if len(f.Objects) != MaxObjects || f.Total != 120 || f.Objects[0] != "t1000" {
		t.Fatalf("objects %d total %d first %s", len(f.Objects), f.Total, f.Objects[0])
	}
}

func TestJSONContract(t *testing.T) {
	b, _ := json.Marshal(Run(Input{Brokers: brokers(map[string]string{keyUnclean: "false", keyAutoCreate: "false"})}))
	if string(b) != `{"findings":[],"skipped":[]}` {
		t.Fatal(string(b))
	}
	b, _ = json.Marshal(Finding{Check: "c", Severity: Warn, Scope: ScopeTopic, Objects: []string{"a"}, Total: 1, Expected: "e", Found: "f"})
	if string(b) != `{"check":"c","severity":"warn","scope":"topic","objects":["a"],"total":1,"expected":"e","found":"f"}` {
		t.Fatal(string(b))
	}
}

func TestDeterministic(t *testing.T) {
	in := Input{Brokers: brokers(kv(keyUnclean, "true"), kv(keyAutoCreate, "true")), Topics: []Topic{
		{Name: "b", Replication: 3, Settings: kv(KeyMinISR, "1"), Set: kv(keyUnclean, "true")}, {Name: "a", Replication: 3, Settings: kv(KeyMinISR, "1")}}}
	// Several families, several keys out of line in each, so that the order of family_outlier is tested.
	for _, f := range []string{"zeta", "alpha", "mid"} {
		in.Topics = append(in.Topics, fam(f, 12, func(i int) Topic {
			t := ret(days)
			switch {
			case i == 0:
				t.Settings[KeyRetentionMs] = day
				t.Settings[KeyMinISR] = "1"
			case i == 1:
				t.Settings[KeyRetentionMs] = "3600000"
			case i == 2:
				t.Settings[KeyCleanupPolicy] = "compact"
			}
			return t
		})...)
	}
	if n := len(familyFindings(Run(in))); n < 6 {
		t.Fatalf("only %d family findings", n)
	}
	first := Run(in)
	for i := 0; i < 20; i++ {
		if !reflect.DeepEqual(first, Run(in)) {
			t.Fatal("not deterministic")
		}
	}
}
