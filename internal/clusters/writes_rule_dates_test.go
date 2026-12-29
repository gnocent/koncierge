package clusters

import (
	"slices"
	"testing"
	"time"

	"koncierge/internal/rules"
)

// The time of a follower is that of the brokers that wait for it: the alert on it opens and closes though its own agent is mute.
func TestSlowWriteAlertOfAFollowerWhoseAgentIsMute(t *testing.T) {
	waits := wrBroker{mean: 40, usual: 2, local: 0.5, remote: 38, isr: []int32{5}}
	calm := wrBroker{mean: 2, usual: 2, local: 0.5, remote: 1}
	follower := wrBroker{mean: 3, usual: 2, local: 30, remote: 1}
	rule, err := rules.Compile(rules.Spec{Name: "slow", Metric: rules.BrokerSlowWriteMs, Op: ">", Value: ptr20(), For: 5 * time.Minute})
	if err != nil {
		t.Fatal(err)
	}
	r := newRig(t)
	r.run(2)
	var tr rules.Tracker
	// minute by minute: the brokers 1 to 4 and the agent of 5 as given, then the hits at that minute.
	step := func(four, five wrBroker) []rules.Hit {
		r.clk.Advance(time.Minute)
		src := sourcesOf(t, r, []wrBroker{four, four, four, four, five, calm})
		readings := src.readings(rule)
		src.stamp(rule, readings)
		return tr.StepExisting(rule, r.clk.Now().UnixMilli(), readings, src.gone(rule))
	}
	open := func(hits []rules.Hit) bool {
		return slices.ContainsFunc(hits, func(h rules.Hit) bool { return h.Object == "5" })
	}
	for m := 1; m <= 2; m++ {
		step(waits, follower)
	}
	// The agent of 5 falls silent; 1 to 4 go on waiting for it: the alert opens 5 minutes after the beginning.
	for m := 3; m <= 5; m++ {
		if open(step(waits, wrBroker{mute: true})) {
			t.Fatalf("minute %d: open before 5 minutes", m)
		}
	}
	if !open(step(waits, wrBroker{mute: true})) {
		t.Fatal("5 minutes after the beginning, the agent of 5 mute: the alert is not open")
	}
	// Back to calm, 5 still mute: it closes 5 minutes later, not before.
	step(calm, wrBroker{mute: true})
	for m := 1; m <= 4; m++ {
		if !open(step(calm, wrBroker{mute: true})) {
			t.Fatalf("%d minutes after the return to calm: closed too early", m)
		}
	}
	if open(step(calm, wrBroker{mute: true})) {
		t.Error("5 minutes after the return to calm: still open")
	}
}

func ptr20() *float64 { v := 20.0; return &v }
