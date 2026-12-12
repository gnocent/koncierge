package rules

import "testing"

func TestSpaceOfTheObjectsOfAMetric(t *testing.T) {
	for metric, want := range map[string]string{
		"broker.network_idle": SpaceBroker, BrokerRestarts24h: SpaceBroker,
		GroupLagSeconds: SpaceGroup, TopicBytes: SpaceTopic, TopicProduced: SpaceTopic,
		HostCPUBusy: SpaceHost, HostMemoryUsed: SpaceHost, HostNetReceive: SpaceHost, HostNetTransmit: SpaceHost,
		HostFSUsed: SpaceMount, HostDiskRead: SpaceDisk, HostDiskWritten: SpaceDisk, "nope.x": "",
	} {
		if got := Space(metric); got != want {
			t.Errorf("%s: space %q, want %q", metric, got, want)
		}
	}
}

func TestAndKeepsTheConditionsAndRefusesABadOne(t *testing.T) {
	s := Spec{Name: "busy", Metric: HostCPUBusy, Op: ">", Value: f(0.9), And: []Condition{{Metric: HostMemoryUsed, Op: ">=", Value: f(0.8)}}}
	r, err := Compile(s)
	if err != nil {
		t.Fatal(err)
	}
	if len(r.And) != 1 || r.And[0].Def.Name != HostMemoryUsed || r.And[0].Op != ">=" || r.And[0].Value != 0.8 {
		t.Fatalf("and: %+v", r.And)
	}
	if r, _ := Compile(good()); len(r.And) != 0 {
		t.Fatalf("a rule without and has %+v", r.And)
	}
	for code, c := range map[string]Condition{
		"and_unknown_metric": {Metric: "host.nope", Op: ">", Value: f(1)},
		"and_bad_op":         {Metric: HostMemoryUsed, Op: "=", Value: f(1)},
		"and_value_required": {Metric: HostMemoryUsed, Op: ">"},
	} {
		s.And = []Condition{c}
		_, err := Compile(s)
		fe, ok := err.(*FieldError)
		if !ok || fe.Field != "and" || fe.Code != code {
			t.Errorf("%s: got %v", code, err)
		}
	}
}
