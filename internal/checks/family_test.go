package checks

import (
	"fmt"
	"strings"
	"testing"
)

const (
	day  = "86400000"
	days = "604800000"
)

// fam builds n topics of a family, each given its settings by f.
func fam(name string, n int, f func(i int) Topic) []Topic {
	out := make([]Topic, n)
	for i := range out {
		t := f(i)
		t.Name = fmt.Sprintf("%s.%02d", name, i)
		t.Family = name
		t.FamilyDeclared = true
		out[i] = t
	}
	return out
}

func ret(v string) Topic {
	return Topic{Replication: 3, Settings: map[string]string{KeyRetentionMs: v, KeyCleanupPolicy: "delete", KeyMinISR: "2"}}
}

func familyFindings(r Report) []Finding {
	var out []Finding
	for _, f := range r.Findings {
		if f.Check == CheckFamilyOutlier {
			out = append(out, f)
		}
	}
	return out
}

func TestFamilyOrdersExample(t *testing.T) {
	ts := fam("orders", 40, func(i int) Topic {
		if i < 3 {
			return ret(day)
		}
		return ret(days)
	})
	fs := familyFindings(Run(Input{Topics: ts}))
	if len(fs) != 1 {
		t.Fatalf("findings = %+v", fs)
	}
	f := fs[0]
	if f.Scope != ScopeFamily || f.Severity != Warn || f.Total != 3 || strings.Join(f.Objects, ",") != "orders.00,orders.01,orders.02" {
		t.Fatalf("finding = %+v", f)
	}
	if f.Expected != "retention.ms=7 days (37 of 40 topics of orders)" || f.Found != "retention.ms=1 day (3 of 40)" {
		t.Fatalf("expected %q found %q", f.Expected, f.Found)
	}
}

func TestFamilyCases(t *testing.T) {
	tests := []struct {
		name    string
		topics  []Topic
		want    int
		skipped bool
	}{
		{"uniform", fam("a", 10, func(int) Topic { return ret(days) }), 0, false},
		{"too small", fam("a", 4, func(i int) Topic {
			if i == 0 {
				return ret(day)
			}
			return ret(days)
		}), 0, false},
		{"exactly 80 percent", fam("a", 10, func(i int) Topic {
			if i < 2 {
				return ret(day)
			}
			return ret(days)
		}), 1, false},
		{"under 80 percent: skipped", fam("a", 10, func(i int) Topic {
			if i < 3 {
				return ret(day)
			}
			return ret(days)
		}), 0, true},
		{"internal topics do not count", fam("a", 10, func(i int) Topic {
			t := ret(days)
			if i < 6 {
				t.Skip = true
				t.Settings[KeyRetentionMs] = day
			}
			return t
		}), 0, false},
		{"unread topics do not count", fam("a", 10, func(i int) Topic {
			if i < 5 {
				return Topic{ConfigUnread: true}
			}
			return ret(days)
		}), 0, false},
		{"compacted retention ignored", fam("a", 10, func(i int) Topic {
			t := ret(days)
			if i == 0 {
				t.Settings[KeyCleanupPolicy] = "compact"
				t.Settings[KeyRetentionMs] = day
			}
			return t
		}), 1, false}, // only cleanup.policy differs
		{"reassigning topic ignored for factor", fam("a", 10, func(i int) Topic {
			t := ret(days)
			if i == 0 {
				t.Replication = 1
				t.Reassigning = true
			}
			return t
		}), 0, false},
		{"factor differs", fam("a", 10, func(i int) Topic {
			t := ret(days)
			if i == 0 {
				t.Replication = 1
			}
			return t
		}), 1, false},
		{"min isr differs", fam("a", 10, func(i int) Topic {
			t := ret(days)
			if i == 0 {
				t.Settings[KeyMinISR] = "1"
			}
			return t
		}), 1, false},
		{"topics without family", func() []Topic {
			ts := fam("a", 10, func(int) Topic { return ret(days) })
			for i := range ts {
				ts[i].Family = ""
				if i == 0 {
					ts[i].Settings[KeyRetentionMs] = day
				}
			}
			return ts
		}(), 0, false},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			r := Run(Input{Topics: tc.topics})
			if got := familyFindings(r); len(got) != tc.want {
				t.Fatalf("findings = %+v, want %d", got, tc.want)
			}
			sk := false
			for _, s := range r.Skipped {
				if s.Check == CheckFamilyOutlier && s.Reason == ReasonNoMajority {
					sk = true
				}
			}
			if sk != tc.skipped {
				t.Fatalf("skipped = %v, want %v (%+v)", sk, tc.skipped, r.Skipped)
			}
		})
	}
}

func TestDisplayRetention(t *testing.T) {
	for in, want := range map[string]string{"-1": "no limit", day: "1 day", days: "7 days", "7200000": "2 hours", "90000": "90 seconds", "1500": "1500 ms", "x": "x"} {
		if got := display(KeyRetentionMs, in); got != want {
			t.Errorf("display(%s) = %q, want %q", in, got, want)
		}
	}
}

// A family by default is information; one declared by a rule is a warning.
func TestFamilySeverity(t *testing.T) {
	for _, declared := range []bool{false, true} {
		ts := fam("orders", 10, func(i int) Topic {
			if i == 0 {
				return ret(day)
			}
			return ret(days)
		})
		for i := range ts {
			ts[i].FamilyDeclared = declared
		}
		fs := familyFindings(Run(Input{Topics: ts}))
		want := Info
		if declared {
			want = Warn
		}
		if len(fs) != 1 || fs[0].Severity != want {
			t.Errorf("declared=%v: %+v", declared, fs)
		}
	}
}

// Dead-letter and retry topics are left out of the comparison: not counted, not reported.
func TestFamilyDeadLetterLeftOut(t *testing.T) {
	for _, name := range []string{"orders.dlq", "orders-retry-5m", "orders.DLT", "orders_dead_letter", "orders.dead-errors", "orders.deadletter", "orders.retries"} {
		if !deadLetter(name) {
			t.Errorf("%s is not left out", name)
		}
	}
	for _, name := range []string{"orders.deadline", "orders.dead", "orders.retrying", "orders.dlqx"} {
		if deadLetter(name) {
			t.Errorf("%s is left out", name)
		}
	}
	ts := fam("orders", 10, func(i int) Topic { return ret(days) })
	for _, n := range []string{"orders.dlq", "orders.retry"} {
		d := ret(day)
		d.Name, d.Family, d.FamilyDeclared = n, "orders", true
		ts = append(ts, d)
	}
	if fs := familyFindings(Run(Input{Topics: ts})); len(fs) != 0 {
		t.Errorf("findings = %+v", fs)
	}
}

// With the replication factor unread, the other keys of a family are still judged and the factor goes to Skipped.
func TestFamilyReplicationUnread(t *testing.T) {
	ts := fam("a", 10, func(i int) Topic {
		tp := ret(days)
		tp.Replication = 0
		if i == 0 {
			tp = ret(day)
			tp.Replication = 0
		}
		return tp
	})
	r := Run(Input{Topics: ts, ReplicationUnread: true})
	if fs := familyFindings(r); len(fs) != 1 || fs[0].Key != KeyRetentionMs {
		t.Fatalf("findings = %+v", fs)
	}
	n := 0
	for _, s := range r.Skipped {
		if s.Check == CheckFamilyOutlier && s.Reason == ReasonReplicationUnread && s.Detail == KeyReplication {
			n++
		}
	}
	if n != 1 {
		t.Fatalf("skipped = %+v", r.Skipped)
	}
}
