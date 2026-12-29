package clusters

import (
	"slices"
	"testing"
	"time"

	"koncierge/internal/diag"
	"koncierge/internal/rules"
)

func f64(v float64) *float64 { return &v }

// The cases of the cold review of the verdict of the writes, in the value of the rule.
func TestSlowWriteValueRevised(t *testing.T) {
	fine := wrBroker{mean: 2, usual: 2, local: 0.5, remote: 1}
	for _, c := range []struct {
		name string
		bs   []wrBroker
		want map[int32]float64
	}{
		{"1 the lots and the P99 are read, no mean: only commits, 0", []wrBroker{fine, {p99only: true, calls: f64(0)}, fine}, map[int32]float64{1: 0, 2: 0, 3: 0}},
		{"3 no mean, no Produce request read (origin rules of the exporter): not measured, no value", []wrBroker{fine, {p99only: true}, fine}, map[int32]float64{1: 0, 3: 0}},
		{"1 few Produce requests and no mean: 0", []wrBroker{fine, {calls: f64(0.01), idle: false, p99only: true}, fine}, map[int32]float64{1: 0, 2: 0, 3: 0}},
	} {
		got := judgeOf(t, c.bs, 20)
		if len(got) != len(c.want) {
			t.Errorf("%s: %v, want %v", c.name, got, c.want)
			continue
		}
		for id, w := range c.want {
			if g, ok := got[id]; !ok || g != w {
				t.Errorf("%s: broker %d = %v (%v), want %v", c.name, id, g, ok, w)
			}
		}
	}
}

// The name does not blink: two slow brokers name the follower, then one is left, then two again; the value stays on the same object, and
// when the problem is over the follower, mute, is brought back to 0.
func TestSlowWriteNameDoesNotBlink(t *testing.T) {
	r := newRig(t)
	r.run(2)
	slow := func(isr ...int32) wrBroker { return wrBroker{mean: 40, usual: 2, local: 0.5, remote: 38, isr: isr} }
	fine := wrBroker{mean: 2, usual: 2, local: 0.5, remote: 1, isr: []int32{1, 2}}
	two := []wrBroker{slow(2, 3), slow(1, 3), {mean: 2, usual: 2, local: 0.5, remote: 1, isr: []int32{1, 2}}}
	one := []wrBroker{slow(2, 3), {mean: 2, usual: 2, local: 0.5, remote: 1, isr: []int32{1, 3}}, fine}
	for i, bs := range [][]wrBroker{two, one, two} {
		got := sourcesOf(t, r, bs).slowWriteValues(20)
		if got[3] < 39 || got[1] != 0 || got[2] != 0 {
			t.Fatalf("pass %d: %v, want the value on broker 3 only", i+1, got)
		}
	}
	// Back to normal, the follower mute: its alert may close.
	ok := wrBroker{mean: 2, usual: 2, local: 0.5, remote: 1, isr: []int32{1, 2}}
	back := []wrBroker{ok, ok, {mute: true}}
	got := sourcesOf(t, r, back).slowWriteValues(20)
	if v, has := got[3]; !has || v != 0 {
		t.Errorf("the follower that is mute: %v, want 0", got)
	}
	// And the memory is empty: a mute broker then has no value.
	if got := sourcesOf(t, r, back).slowWriteValues(20); func() bool { _, has := got[3]; return has }() {
		t.Errorf("the memory was not emptied: %v", got)
	}
}

// The names hold 5 minutes: a rule cut then put back does not show an old name.
func TestSlowWriteNameExpires(t *testing.T) {
	r := newRig(t)
	r.run(2)
	slow := func(isr ...int32) wrBroker { return wrBroker{mean: 40, usual: 2, local: 0.5, remote: 38, isr: isr} }
	fine := wrBroker{mean: 2, usual: 2, local: 0.5, remote: 1, isr: []int32{1, 2}}
	two := []wrBroker{slow(2, 3), slow(1, 3), {mean: 2, usual: 2, local: 0.5, remote: 1, isr: []int32{1, 2}}}
	one := []wrBroker{slow(2, 3), {mean: 2, usual: 2, local: 0.5, remote: 1, isr: []int32{1, 3}}, fine}
	if got := sourcesOf(t, r, two).slowWriteValues(20); got[3] < 39 {
		t.Fatalf("%v", got)
	}
	r.clk.Advance(6 * time.Minute)
	if got := sourcesOf(t, r, one).slowWriteValues(20); got[3] != 0 || got[1] < 39 {
		t.Errorf("an old name is not kept: %v", got)
	}
}

// Every agent mute in the middle of an incident: nobody can say that the follower named is no longer waited for.
func TestSlowWriteNameStaysOpenWhenNoOneIsRead(t *testing.T) {
	r := newRig(t)
	r.run(2)
	slow := func(isr ...int32) wrBroker { return wrBroker{mean: 40, usual: 2, local: 0.5, remote: 38, isr: isr} }
	two := []wrBroker{slow(2, 3), slow(1, 3), {mean: 2, usual: 2, local: 0.5, remote: 1, isr: []int32{1, 2}}}
	if got := sourcesOf(t, r, two).slowWriteValues(20); got[3] < 39 {
		t.Fatalf("%v", got)
	}
	// The brokers that wait are mute; the follower speaks, fast.
	mute := []wrBroker{{mute: true}, {mute: true}, {mean: 2, usual: 2, local: 0.5, remote: 1}}
	if got := sourcesOf(t, r, mute).slowWriteValues(20); func() bool { _, has := got[3]; return has }() {
		t.Errorf("the alert is not closed on a silence: %v", got)
	}
	// The names are kept: they come back and the follower is still named.
	if got := sourcesOf(t, r, two).slowWriteValues(20); got[3] < 39 {
		t.Errorf("%v", got)
	}
}

func TestWritesInfoSpeaksOfTheObjectOfTheAlert(t *testing.T) {
	slow := func(isr ...int32) wrBroker { return wrBroker{mean: 40, usual: 2, local: 0.5, remote: 38, isr: isr} }
	fine := wrBroker{mean: 2, usual: 2, local: 0.5, remote: 1}
	hit := func(ids ...string) []rules.Hit {
		var h []rules.Hit
		for _, id := range ids {
			h = append(h, rules.Hit{Object: id})
		}
		return h
	}
	unnamed := []wrBroker{slow(), slow(), fine}
	unnamed3 := []wrBroker{slow(2, 3), slow(1, 3), {mean: 2, usual: 2, local: 0.5, remote: 1, isr: []int32{1, 2}}}
	named := []wrBroker{slow(5), slow(5), slow(5), slow(5), {mean: 3, usual: 2, local: 30, remote: 1}, fine}
	for _, c := range []struct {
		name string
		bs   []wrBroker
		hits []rules.Hit
		want *diag.WritesInfo
	}{
		{"a victim with no name, alone: itself and its step", unnamed, hit("1"), &diag.WritesInfo{Broker: i32(1), Step: diag.StepCopies, Waiting: []int32{}}},
		{"several: the cause of the cluster", unnamed, hit("1", "2"), &diag.WritesInfo{Step: diag.StepCopies, Waiting: []int32{1, 2}}},
		{"the cause, alone", named, hit("5"), &diag.WritesInfo{Broker: i32(5), Step: diag.StepCopies, Waiting: []int32{1, 2, 3, 4}}},
		{"slow brokers wait for it, whatever the cause of the cluster", unnamed3, hit("3"), &diag.WritesInfo{Broker: i32(3), Step: diag.StepCopies, Waiting: []int32{1, 2}}},
		{"a victim of another, alone: nothing", named, hit("1"), nil},
		{"a broker that is not slow, alone: nothing", unnamed, hit("3"), nil},
	} {
		r := newRig(t)
		r.run(2)
		got := sourcesOf(t, r, c.bs).writesInfo(20, c.hits)
		if (got == nil) != (c.want == nil) {
			t.Errorf("%s: %+v, want %+v", c.name, got, c.want)
			continue
		}
		if got == nil {
			continue
		}
		if (got.Broker == nil) != (c.want.Broker == nil) || got.Broker != nil && *got.Broker != *c.want.Broker || got.Step != c.want.Step ||
			got.Waiting == nil || !slices.Equal(got.Waiting, c.want.Waiting) {
			t.Errorf("%s: %+v, want %+v", c.name, got, c.want)
		}
	}
}

func i32(v int32) *int32 { return &v }
