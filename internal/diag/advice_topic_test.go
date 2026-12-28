package diag

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"koncierge/internal/source"
)

type adviceCase struct {
	in Input
	f  TopicAdviceFacts
}

// adviceTopic is a topic of n healthy partitions on brokers 1 to 3, and the groups of the lags, each with `members` members.
func adviceTopic(n, members int, lags ...GroupLag) adviceCase {
	tp := source.Topic{Name: "t", MinISR: 2}
	for i := range n {
		tp.Partitions = append(tp.Partitions, source.Partition{ID: int32(i), Leader: 1, Replicas: []int32{1, 2, 3}, ISR: []int32{1, 2, 3}})
	}
	topo := &source.Topology{Topics: []source.Topic{tp}}
	for _, l := range lags {
		g := source.Group{Name: l.Group, ProtocolType: "consumer", State: "Stable"}
		for i := range members {
			g.Members = append(g.Members, source.Member{ID: string(rune('a' + i))})
		}
		if members == 0 {
			g.State = "Empty"
		}
		topo.Groups = append(topo.Groups, g)
	}
	return adviceCase{in: Input{Topology: topo, Lags: lags, Rates: map[string]float64{"t": 39.4}},
		f: TopicAdviceFacts{Topic: &topo.Topics[0], UserTopic: true}}
}

// lagOf is a group on the topic: what it reads, msg/s, and how old its oldest unread message is, s.
func lagOf(group string, read float64, ageS int64) GroupLag {
	l := GroupLag{Group: group, Topic: "t", Rate: read, Behind: &Behind{Lo: ageS * 1000, Hi: ageS * 1000, Est: ageS * 1000}}
	if ageS > 0 {
		l.Lag = 1000
	}
	return l
}

// setReads shares the partitions of the case between the members of its first group, one host each: m gives what member i reads
// of each partition it holds (of 1 msg/s written) and the age of what waits there, s.
func setReads(c *adviceCase, m func(i int) (read float64, ageS int64)) {
	g := &c.in.Topology.Groups[0]
	for i := range g.Members {
		g.Members[i].ClientHost, g.Members[i].Assigned = fmt.Sprintf("/10.0.0.%d", i+1), map[string][]int32{}
	}
	owner := map[int32]int{}
	for _, p := range c.f.Topic.Partitions {
		i := int(p.ID) % len(g.Members)
		owner[p.ID] = i
		g.Members[i].Assigned["t"] = append(g.Members[i].Assigned["t"], p.ID)
	}
	c.f.Written = func(string, int32) (float64, bool) { return 1, true }
	c.f.Reads = map[string]func(string, int32) PartitionRead{g.Name: func(_ string, p int32) PartitionRead {
		read, age := m(owner[p])
		ms, lag := age*1000, age
		return PartitionRead{Read: &read, Lag: &lag, BehindMs: &ms}
	}}
}

func allSlow(int) (float64, int64) { return 0.9, 600 }

// One member late among 50 is its machine, not a lack of members; members are added only when all of them are.
func TestTopicAdviceOfLateMembers(t *testing.T) {
	one := func(i int) (float64, int64) {
		if i == 7 {
			return 0.5, 600
		}
		return 1, 0
	}
	c := adviceTopic(200, 50, lagOf("fraud-scorer", 37, 600))
	setReads(&c, one)
	s, a := c.judge()
	if got := said(s, a); got != "bad/late look_machine:fraud-scorer" || a[0].Host != "10.0.0.8" || a[0].Share == nil || *a[0].Share != 0.5 {
		t.Fatalf("one member late: %q %+v", got, a)
	}
	setReads(&c, allSlow)
	if s, a = c.judge(); said(s, a) != "bad/late add_members:fraud-scorer" {
		t.Errorf("all late by the same share: %q", said(s, a))
	}
	read := c.f.Reads["fraud-scorer"]
	c.f.Reads["fraud-scorer"] = func(topic string, p int32) PartitionRead {
		r := read(topic, p)
		if p == 3 {
			r.BehindMs = nil
		}
		return r
	}
	if s, a = c.judge(); said(s, a) != "bad/late look_members:fraud-scorer" {
		t.Errorf("a measure missing: %q", said(s, a))
	}
}

// attend gives the first group of the case a member that reads the topic.
func attend(c *adviceCase) {
	g := &c.in.Topology.Groups[0]
	g.State, g.Members = "Stable", []source.Member{{ID: "a", Assigned: map[string][]int32{"t": {0}}}}
}

func (c adviceCase) judge() (ObjectState, []Advice) {
	o := TopicFacts{Silent: c.f.Silent, Pairs: TopicPairs(c.in)["t"], Past: c.f.Past}
	for _, p := range c.f.Topic.Partitions {
		switch {
		case p.Leader < 0:
			o.Offline++
		case p.UnderReplicated():
			o.UnderReplicated++
		}
		if p.Leader >= 0 && int32(len(p.ISR)) < c.f.Topic.MinISR {
			o.UnderMinISR++
		}
	}
	none := len(o.Pairs) == 0
	o.NoReader = &none
	c.f.Status = TopicStateOf(o)
	return TopicAdvice(c.in, c.f)
}

// said writes the state and the codes: "bad/late add_members:g under_replicated".
func said(s ObjectState, a []Advice) string {
	out := []string{s.Level + "/" + s.Code}
	if s.Calm != "" {
		out = append(out, "calm="+s.Calm)
	}
	if a == nil {
		out = append(out, "unjudged")
	}
	for _, x := range a {
		if x.Group != "" {
			x.Code += ":" + x.Group
		}
		out = append(out, x.Code)
	}
	return strings.Join(out, " ")
}

func TestTopicAdvice(t *testing.T) {
	rate := func(v float64) *float64 { return &v }
	check := func(name string, c adviceCase, want string) (ObjectState, []Advice) {
		t.Helper()
		s, a := c.judge()
		if got := said(s, a); got != want {
			t.Errorf("%s: %q, want %q", name, got, want)
		}
		return s, a
	}

	// A reading that did not see everything establishes no "nothing to do".
	quiet := adviceTopic(3, 2, lagOf("g", 39.4, 0))
	quiet.f.Incomplete = true
	check("incomplete reading without a code", quiet, "ok/ok unjudged")

	// The only reader is stopped and not yet to treat: it is named.
	still := adviceTopic(3, 0, lagOf("g", 0, 90))
	check("stopped reader to watch", still, "warn/watch reader_stopped:g")
	still.f.Connectors = map[string]string{"g": "main/sink"}
	check("stopped connector to watch", still, "warn/watch reader_stopped:g")

	// Beside living readers a stopped one does not change the state, but it is named and nothing is calm.
	beside := adviceTopic(3, 0, lagOf("app", 39.4, 0), lagOf("archiver", 0, 36000))
	attend(&beside)
	beside.in.Activity = map[string]Activity{"archiver": {LastAdvance: 1234}}
	beside.f.Rate, beside.f.Usual = rate(39.4), rate(40)
	if _, a := check("stopped beside a living one", beside, "ok/ok reader_stopped:archiver"); a[0].Since != 1234 || a[0].N != 0 {
		t.Errorf("reader_stopped: %+v", a[0])
	}
	two := adviceTopic(3, 0, lagOf("app", 39.4, 0), lagOf("old", 0, 36000), lagOf("recent", 0, 90))
	attend(&two)
	if _, a := check("several: the most behind and the count", two, "ok/ok reader_stopped:old"); a[0].N != 1 {
		t.Errorf("reader_stopped: %+v", a[0])
	}
	beside.in.Lags[1].Abandoned = true
	check("an abandoned one is left out", beside, "ok/ok calm=usual")

	// The five topics of the table.
	c := adviceTopic(3, 0)
	check("orders.created.v0-legacy", c, "mute/no_reader no_reader")
	c.f.Compacted, c.f.Team, c.f.Bytes = true, "crm", new(int64)
	if _, a := check("customers.profiles.v1", c, "mute/no_reader no_reader"); !a[0].Compacted || a[0].Team != "crm" || a[0].Bytes == nil {
		t.Errorf("no_reader: %+v", a[0])
	}
	c.f.UserTopic = false
	check("a topic of no user", c, "mute/no_reader")

	c = adviceTopic(40, 2, lagOf("g", 39.4, 0))
	c.f.Heavy, c.f.HeavyShare = []int32{5, 16, 38, 2}, 0.326
	c.f.Rate, c.f.Usual = rate(39.4), rate(40)
	if _, a := check("web.clickstream.raw.v1", c, "ok/ok heavy"); !slices.Equal(a[0].Partitions, []int32{5, 16, 38}) || *a[0].Share != 0.326 {
		t.Errorf("heavy: %+v", a[0])
	}

	c = adviceTopic(24, 2, lagOf("g", 39.4, 0))
	for _, p := range []int{5, 17} {
		c.f.Topic.Partitions[p].Leader = 2
	}
	c.f.Rate, c.f.Usual = rate(39.4), rate(40)
	if _, a := check("orders.created.v1", c, "ok/ok calm=usual leaders_away"); !slices.Equal(a[0].Partitions, []int32{5, 17}) {
		t.Errorf("leaders_away: %+v", a[0])
	}
	c.f.Usual = rate(200)
	check("unusual rate", c, "ok/ok calm=now leaders_away")
	c.f.Usual = rate(60)
	check("a third less than usual", c, "ok/ok calm=now leaders_away")
	c.f.Usual = rate(50)
	check("21 % less than usual", c, "ok/ok calm=usual leaders_away")
	c.f.Usual = nil
	check("no habit", c, "ok/ok calm=now leaders_away")
	c.f.Incomplete = true
	check("incomplete reading: no election is proposed", c, "ok/ok unjudged")

	c = adviceTopic(12, 3, lagOf("fraud", 38, 600))
	c.f.Topic.Partitions[9].Leader = 2
	setReads(&c, allSlow)
	_, a := check("payments.authorized.v1", c, "bad/late add_members:fraud leaders_away")
	if a[0].Members != 3 || a[0].Need != 4 || a[0].Capped || a[0].Pace != "slower" {
		t.Errorf("add_members: %+v", a[0])
	}

	// Each other code.
	c.f.Unbalanced = map[string]bool{"fraud": true}
	check("uneven share", c, "bad/late look_members:fraud leaders_away")
	c = adviceTopic(12, 1, lagOf("g", 39.4, 600))
	if _, a := check("as much as written", c, "bad/late look_members:g"); a[0].Pace != "same" {
		t.Errorf("pace: %+v", a[0])
	}
	c.in.Rates = nil
	if _, a := check("production unknown", c, "bad/late look_members:g"); a[0].Pace != "" {
		t.Errorf("pace: %+v", a[0])
	}

	c = adviceTopic(3, 0)
	c.f.Topic.Partitions[0] = source.Partition{ID: 0, Leader: -1, Replicas: []int32{2, 3}, ISR: []int32{3}}
	c.f.Topic.Partitions[1] = source.Partition{ID: 1, Leader: -1, Replicas: []int32{4, 5}}
	_, a = check("offline", c, "bad/offline offline offline")
	if !a[0].Safe || !slices.Equal(a[0].Brokers, []int32{3}) || a[1].Safe || !slices.Equal(a[1].Brokers, []int32{4, 5}) {
		t.Errorf("offline: %+v", a)
	}

	c = adviceTopic(3, 0)
	c.f.Topic.Partitions[0].ISR = []int32{1}
	c.f.Topic.Partitions[1].ISR = []int32{1, 2}
	_, a = check("under min isr hides under replicated", c, "bad/under_min_isr under_min_isr")
	if !slices.Equal(a[0].Partitions, []int32{0}) || !slices.Equal(a[0].Brokers, []int32{2, 3}) {
		t.Errorf("under_min_isr: %+v", a[0])
	}

	c = adviceTopic(12, 3, lagOf("g", 38, 600))
	setReads(&c, allSlow)
	c.f.Topic.Partitions[1].ISR = []int32{1, 2}
	c.f.Topic.Partitions[2].ISR, c.f.Topic.Partitions[2].Adding = []int32{1, 2}, []int32{3}
	c.f.Topic.Partitions[3].Leader = 2
	_, a = check("under replicated and late, judged before the cut", c, "bad/late add_members:g under_replicated")
	if len(a) == 2 && (a[1].Copies != 1 || !slices.Equal(a[1].Brokers, []int32{3})) {
		t.Errorf("under_replicated: %+v", a[1])
	}

	// A group that the retention catches gets one code, not two.
	l := lagOf("g", 38, 600)
	l.Retention = 700_000
	c = adviceTopic(12, 3, l)
	_, a = check("extend retention", c, "bad/late extend_retention:g")
	if a[0].AgeMs == nil || *a[0].AgeMs != 600_000 || a[0].KeptMs == nil || *a[0].KeptMs != 700_000 {
		t.Errorf("extend_retention: %+v", a[0])
	}
	c.f.QuorumLost = true
	c.f.Topic.Partitions[3].Leader = 2
	c.f.RuleBroken = []int32{1}
	check("quorum lost: nothing is configured, moved or elected", c, "bad/late look_members:g")
	c.f.QuorumLost = false
	check("rack rule and leaders", c, "bad/late extend_retention:g rack_rule")

	c = adviceTopic(3, 0, lagOf("g", 0, 600))
	c.in.Activity = map[string]Activity{"g": {LastAdvance: 1234}}
	if _, a := check("stopped reader", c, "bad/abandoned restart_reader:g"); a[0].Since != 1234 || a[0].Unsure || a[0].Erased {
		t.Errorf("restart_reader: %+v", a[0])
	}
	c.in.GroupsMissing = true
	if _, a := check("groups missing", c, "bad/abandoned restart_reader:g"); !a[0].Unsure {
		t.Errorf("never delete on a doubt: %+v", a[0])
	}
	c.f.Connectors = map[string]string{"g": "main/sink"}
	if _, a := check("connector", c, "bad/abandoned repair_connector:g"); a[0].Connect != "main" || a[0].Connector != "sink" {
		t.Errorf("repair_connector: %+v", a[0])
	}

	// A group that assigns its partitions itself and that the captures alone say still.
	c = adviceTopic(3, 0, lagOf("g", 0, 600))
	c.in.Topology.Groups[0].ProtocolType = ""
	c.in.Manual = map[string]Activity{"g": {State: ActivityInactive, Source: SourceCaptures, LastAdvance: 99}}
	if _, a := check("manual, undiscernible", c, "bad/abandoned restart_reader:g"); !a[0].Unsure || a[0].Since != 99 {
		t.Errorf("unsure: %+v", a[0])
	}

	c = adviceTopic(3, 2, lagOf("g", 39.4, 90))
	check("watch", c, "warn/watch watch:g")
	c = adviceTopic(3, 2, lagOf("g", 39.4, 0))
	c.f.Silent = true
	if _, a := check("silent", c, "warn/watch watch"); !a[0].Silent {
		t.Errorf("silent: %+v", a[0])
	}

	// Not judged is not "nothing to do".
	c = adviceTopic(12, 3, lagOf("g", 38, 600))
	c.f.Past = true
	check("past date", c, "bad/late unjudged")
	c.f.Past, c.f.Stale = false, true
	check("old reading", c, "bad/late unjudged")
	c = adviceTopic(3, 2, GroupLag{Group: "g", Topic: "t", Unreadable: "denied"})
	check("unmeasured", c, "mute/unmeasured unjudged")
}

// With `range`, 10 members on a topic of 4 partitions are not "a member per partition": the advice carries what bounds them.
func TestTopicAdviceSaysWhatBoundsTheMembers(t *testing.T) {
	c := adviceTopic(4, 10, lagOf("g", 37, 600))
	c.in.Topology.Groups[0].Protocol = "range"
	setReads(&c, allSlow)
	_, a := c.judge()
	if len(a) == 0 || a[0].Code != "add_members" || a[0].By != CapWidest || a[0].Cap != 4 || a[0].Members != 10 || a[0].Need > a[0].Members {
		t.Fatalf("range: %+v", a)
	}
}
