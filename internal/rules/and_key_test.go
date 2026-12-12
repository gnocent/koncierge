package rules

import "testing"

func andSpec(and ...Condition) Spec {
	return Spec{Name: "busy", Metric: HostCPUBusy, Op: ">", Value: f(0.9), For: 10 * 60 * 1e9, And: and}
}

// A rule without and keeps the key it always had, byte for byte.
func TestTheKeyOfARuleWithoutAndIsUnchanged(t *testing.T) {
	r, _ := Compile(good())
	if want := "broker.network_idle|<|0.3||0|5m0s|||"; r.Key() != want {
		t.Fatalf("key %q, want %q", r.Key(), want)
	}
	s := andSpec()
	s.And = []Condition{}
	a, _ := Compile(andSpec())
	b, _ := Compile(s)
	if a.Key() != b.Key() {
		t.Fatalf("nil and empty: %q %q", a.Key(), b.Key())
	}
}

func TestTheKeyHasTheAddedConditionsInTheirOrder(t *testing.T) {
	mem := Condition{Metric: HostMemoryUsed, Op: ">=", Value: f(0.85)}
	rx := Condition{Metric: HostNetReceive, Op: ">", Value: f(1e6)}
	none, _ := Compile(andSpec())
	one, _ := Compile(andSpec(mem))
	ab, _ := Compile(andSpec(mem, rx))
	ba, _ := Compile(andSpec(rx, mem))
	if none.Key() == one.Key() || one.Key() == ab.Key() {
		t.Errorf("an added condition changes nothing: %q %q %q", none.Key(), one.Key(), ab.Key())
	}
	if ab.Key() == ba.Key() {
		t.Errorf("the order of the conditions is the order of the values a tracker holds, so it is in the key: %q", ab.Key())
	}
	other := mem
	other.Value = f(0.5)
	o, _ := Compile(andSpec(other))
	if o.Key() == one.Key() {
		t.Error("the value of an added condition is not in the key")
	}
}

func TestDescribeSaysTheAddedConditions(t *testing.T) {
	r, _ := Compile(good())
	if got := r.Describe(); got != "broker.network_idle < 0.3 for 5m" {
		t.Fatalf("without and: %q", got)
	}
	r, _ = Compile(andSpec(Condition{Metric: HostMemoryUsed, Op: ">=", Value: f(0.85)}, Condition{Metric: HostNetReceive, Op: ">", Value: f(1e6)}))
	if want := "host.cpu_busy > 0.9 and host.memory_used_ratio >= 0.85 and host.net_receive_bytes > 1e+06 for 10m"; r.Describe() != want {
		t.Fatalf("got %q, want %q", r.Describe(), want)
	}
}
