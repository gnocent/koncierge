package checks

import (
	"reflect"
	"testing"
)

func TestStructuredClusterBool(t *testing.T) {
	r := Run(Input{Brokers: brokers(kv(keyUnclean, "true"), kv(keyUnclean, "true"), kv(keyUnclean, "false"))})
	f := r.Findings[0]
	if f.Key != keyUnclean || f.MajorityValue != "true" || f.MajorityCount != 2 || f.Of != 3 {
		t.Fatalf("finding = %+v", f)
	}
	if !reflect.DeepEqual(f.Values, []Value{{Value: "true", Objects: []string{"1", "2"}, Total: 2}}) {
		t.Fatalf("values = %+v", f.Values)
	}
}

func TestStructuredMinISRPartitions(t *testing.T) {
	r := Run(Input{Topics: []Topic{
		{Name: "a", Replication: 3, Partitions: 12, Settings: kv(KeyMinISR, "1"), Set: kv(KeyMinISR, "1")},
		{Name: "b", Replication: 3, Partitions: 6, Settings: kv(KeyMinISR, "1")},
	}})
	if len(r.Findings) != 2 {
		t.Fatalf("findings = %+v", r.Findings)
	}
	for _, f := range r.Findings {
		if f.Key != KeyMinISR || len(f.Values) != 1 || f.Values[0].Value != "1" {
			t.Fatalf("finding = %+v", f)
		}
		want := map[string]int{f.Objects[0]: map[string]int{"a": 12, "b": 6}[f.Objects[0]]}
		if !reflect.DeepEqual(f.ObjectPartitions, want) {
			t.Fatalf("partitions = %v", f.ObjectPartitions)
		}
	}
}

func TestStructuredFamily(t *testing.T) {
	ts := fam("orders", 10, func(i int) Topic {
		if i < 2 {
			return ret(day)
		}
		return ret(days)
	})
	ts = append(ts, Topic{Name: "orders.dlq", Family: "orders", Replication: 3, Settings: kv(KeyRetentionMs, "1")},
		Topic{Name: "orders.retry", Family: "orders"})
	fs := familyFindings(Run(Input{Topics: ts}))
	if len(fs) != 1 {
		t.Fatalf("findings = %+v", fs)
	}
	f := fs[0]
	if f.Family != "orders" || !f.Declared || f.Key != KeyRetentionMs || f.MajorityValue != days || f.MajorityCount != 8 || f.Of != 10 {
		t.Fatalf("finding = %+v", f)
	}
	if f.ValueMs == nil || *f.ValueMs != 86400000 || f.MajorityMs == nil || *f.MajorityMs != 604800000 {
		t.Fatalf("ms = %v %v", f.ValueMs, f.MajorityMs)
	}
	if !reflect.DeepEqual(f.Excluded, []string{"orders.dlq", "orders.retry"}) || f.ExcludedTotal != 2 {
		t.Fatalf("excluded = %v (%d)", f.Excluded, f.ExcludedTotal)
	}
}

func TestStructuredFamilyNoLimitHasNoValueMs(t *testing.T) {
	ts := fam("logs", 10, func(i int) Topic {
		if i < 1 {
			return ret("-1")
		}
		return ret(days)
	})
	fs := familyFindings(Run(Input{Topics: ts}))
	if len(fs) != 1 || fs[0].ValueMs != nil || fs[0].MajorityMs == nil {
		t.Fatalf("findings = %+v", fs)
	}
}

func TestStructuredFamilyExcludedBounded(t *testing.T) {
	ts := fam("orders", 10, func(i int) Topic {
		if i < 2 {
			return ret(day)
		}
		return ret(days)
	})
	for i := 0; i < MaxObjects+5; i++ {
		ts = append(ts, Topic{Name: "orders.retry." + string(rune('a'+i%26)) + string(rune('a'+i/26)), Family: "orders"})
	}
	f := familyFindings(Run(Input{Topics: ts}))[0]
	if len(f.Excluded) != MaxObjects || f.ExcludedTotal != MaxObjects+5 {
		t.Fatalf("excluded %d total %d", len(f.Excluded), f.ExcludedTotal)
	}
}

func TestMergeKeepsStructuredFields(t *testing.T) {
	r := Report{Findings: []Finding{}, Skipped: []Skipped{}}
	r.Merge(Finding{Check: CheckBrokerConfigDiffers, Severity: Warn, Scope: ScopeBroker, Objects: []string{"3", "2"}, Key: "k",
		Values: []Value{NewValue("b", false, []string{"3"}), NewValue("a", false, []string{"2"})}, MajorityValue: "x", MajorityCount: 4, Of: 6})
	f := r.Findings[0]
	if f.Key != "k" || f.Of != 6 || f.Total != 2 || f.Objects[0] != "2" || f.Values[0].Value != "a" {
		t.Fatalf("finding = %+v", f)
	}
}
