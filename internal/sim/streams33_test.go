package sim

import (
	"regexp"
	"strconv"
	"testing"
	"time"

	"koncierge/internal/clock"
)

var threadClient = regexp.MustCompile(`^(.+)-([0-9a-f]{8}-[0-9a-f]{4}-4[0-9a-f]{3}-a[0-9a-f]{3}-[0-9a-f]{12})-StreamThread-(\d+)-consumer$`)

func threadsCluster(t *testing.T, members, threads, hosts int) (*Cluster, *clock.Manual) {
	t.Helper()
	spec := smallSpec()
	spec.Groups = append(spec.Groups, GroupSpec{Name: "app33", Protocol: "stream", Members: members, Threads: threads, Hosts: hosts,
		Host: "10.7.7.1", Topics: []string{"orders", "clickstream"}})
	clk := clock.NewManual(t0)
	return NewSpec(spec, clk), clk
}

// The client.id of a member of an application with threads is the one of Kafka Streams: the threads of an instance
// share the process id and the address, the instances differ by both; the other groups keep "<group>-<rank>".
func TestStreams33ClientIDOfThreads(t *testing.T) {
	c, _ := threadsCluster(t, 6, 3, 2)
	g := read(t, c).Group("app33")
	if len(g.Members) != 6 {
		t.Fatalf("members = %d", len(g.Members))
	}
	proc, host := map[string]bool{}, map[string]bool{}
	for i, m := range g.Members {
		sm := threadClient.FindStringSubmatch(m.ClientID)
		if sm == nil || sm[1] != "app33" || sm[3] != strconv.Itoa(i%3+1) {
			t.Fatalf("member %d: client.id %q", i, m.ClientID)
		}
		if i/3 == 0 && m.ClientHost != g.Members[0].ClientHost || i/3 == 1 && m.ClientHost != g.Members[3].ClientHost {
			t.Errorf("member %d: the threads of an instance share its address: %q", i, m.ClientHost)
		}
		proc[sm[2]], host[m.ClientHost] = true, true
	}
	if len(proc) != 2 || len(host) != 2 {
		t.Errorf("two instances: %d process ids, %d addresses", len(proc), len(host))
	}
	if again := read(t, c).Group("app33").Members[0].ClientID; again != g.Members[0].ClientID {
		t.Errorf("the client.id is stable: %q then %q", g.Members[0].ClientID, again)
	}
	if id := read(t, c).Group("billing").Members[0].ClientID; id != "billing-1" {
		t.Errorf("a group without threads keeps its client.id: %q", id)
	}
}

// An instance that leaves without a word: its threads go, two instances remain and receive its partitions, and the
// partitions it held stay still until the pause ends, while the others go on.
func TestStreams33DepartureAndPause(t *testing.T) {
	spec := smallSpec()
	spec.Groups = append(spec.Groups, GroupSpec{Name: "app29", Protocol: "stream", Members: 6, Threads: 2, Hosts: 3, Host: "10.7.8.1",
		Behaviour: Lagging, Lag: 10, Topics: []string{"clickstream"}})
	clk := clock.NewManual(t0)
	c := NewSpec(spec, clk)
	owner := func() map[int32]string { // partition -> address of the instance that holds it
		out := map[int32]string{}
		for _, m := range read(t, c).Group("app29").Members {
			for _, p := range m.Assigned["clickstream"] {
				out[p] = m.ClientHost
			}
		}
		return out
	}
	commits := func() map[int32]int64 { return sample(t, c).Commits["app29"]["clickstream"] }
	clk.Advance(10 * time.Minute)
	before, atStart := owner(), commits()
	left := map[int32]bool{}
	for p, h := range before {
		if h == read(t, c).Group("app29").Members[2].ClientHost { // the instance of rank 1
			left[p] = true
		}
	}
	if len(left) != 4 {
		t.Fatalf("the instance of rank 1 holds %d partitions, want 4", len(left))
	}
	must(t, c.LeaveInstance("app29", 1))
	if err := c.LeaveInstance("app29", 5); err == nil {
		t.Error("no instance 5")
	}
	after := owner()
	if n := len(read(t, c).Group("app29").Members); n != 4 {
		t.Fatalf("members after the departure = %d, want 4", n)
	}
	receivers := map[string]bool{}
	for p := range left {
		if after[p] == "" || after[p] == before[p] {
			t.Errorf("partition %d is not dealt again: %q", p, after[p])
		}
		receivers[after[p]] = true
	}
	if len(receivers) != 2 {
		t.Errorf("the partitions of the instance go to %d receivers, want 2: %v", len(receivers), receivers)
	}
	clk.Advance(10 * time.Minute)
	paused := commits()
	for p := range paused {
		if left[p] && paused[p] != atStart[p] {
			t.Errorf("partition %d moved during the pause: %d then %d", p, atStart[p], paused[p])
		}
		if !left[p] && paused[p] <= atStart[p] {
			t.Errorf("partition %d, held by an instance that stayed, stopped: %d then %d", p, atStart[p], paused[p])
		}
	}
	must(t, c.ResumeInstance("app29"))
	clk.Advance(time.Minute)
	for p, v := range commits() {
		if left[p] && v <= paused[p] {
			t.Errorf("partition %d does not move again after the pause: %d", p, v)
		}
	}
}

// A change of topology: the old topics are no longer written and the old repartition is no longer read, the new ones
// are created and read; a repartition that nobody reads and that is written grows from a start that stays.
func TestStreams33TopologyChange(t *testing.T) {
	spec := smallSpec()
	spec.Topics = append(spec.Topics,
		TopicSpec{Name: "app30-KSTREAM-AGGREGATE-0000000004-repartition", Partitions: 3, RF: 3, RateMsgsPerSec: 6},
		TopicSpec{Name: "app30-store-a-changelog", Partitions: 3, RF: 3, Compact: true, RateMsgsPerSec: 6},
		GrowingRepartition("app30-KSTREAM-AGGREGATE-0000000009-repartition", 3, 30))
	spec.Groups = append(spec.Groups, GroupSpec{Name: "app30", Protocol: "stream", Members: 2, Threads: 1,
		Topics: []string{"orders", "app30-KSTREAM-AGGREGATE-0000000004-repartition"}})
	clk := clock.NewManual(t0)
	c := NewSpec(spec, clk)
	end := func(name string) int64 { return c.byName[name].parts[0].endAt(clk.Now()) }
	old, grow := "app30-KSTREAM-AGGREGATE-0000000004-repartition", "app30-KSTREAM-AGGREGATE-0000000009-repartition"
	clk.Advance(time.Hour)
	must(t, c.ChangeTopology("app30", []string{old, "app30-store-a-changelog"},
		[]TopicSpec{{Name: "app30-KSTREAM-AGGREGATE-0000000012-repartition", Partitions: 3, RF: 3, RateMsgsPerSec: 6}},
		[]string{"app30-KSTREAM-AGGREGATE-0000000012-repartition"}))
	frozenEnd, changelog := end(old), end("app30-store-a-changelog")
	growing := end(grow)
	clk.Advance(time.Hour)
	if end(old) != frozenEnd || end("app30-store-a-changelog") != changelog {
		t.Errorf("a retired topic is still written")
	}
	if end(grow) <= growing {
		t.Errorf("the repartition that nobody reads does not grow")
	}
	reads := map[string]bool{}
	for _, m := range read(t, c).Group("app30").Members {
		for name := range m.Assigned {
			reads[name] = true
		}
	}
	if reads[old] || !reads["app30-KSTREAM-AGGREGATE-0000000012-repartition"] || !reads["orders"] {
		t.Errorf("the group reads %v", reads)
	}
	if err := c.ChangeTopology("nobody", nil, nil, nil); err == nil {
		t.Error("an unknown application")
	}
}

// The pause of the partitions of an instance that left keys on the topic and the number: an application that reads two
// topics holds two partitions 3, and the one that the instance did not hold keeps moving.
func TestStreams33PauseKeysOnTopicAndPartition(t *testing.T) {
	c, clk := threadsCluster(t, 5, 1, 5)
	type tp struct {
		topic string
		p     int32
	}
	owners := func() map[tp]string {
		out := map[tp]string{}
		for _, m := range read(t, c).Group("app33").Members {
			for topic, ps := range m.Assigned {
				for _, p := range ps {
					out[tp{topic, p}] = m.ClientHost
				}
			}
		}
		return out
	}
	commits := func() map[tp]int64 {
		out := map[tp]int64{}
		for topic, ps := range sample(t, c).Commits["app33"] {
			for p, v := range ps {
				out[tp{topic, p}] = v
			}
		}
		return out
	}
	clk.Advance(10 * time.Minute)
	before, atStart := owners(), commits()
	gone := read(t, c).Group("app33").Members[1].ClientHost // the instance of rank 1
	left := map[tp]bool{}
	for k, h := range before {
		if h == gone {
			left[k] = true
		}
	}
	shared := false // a number held by the instance in one topic and not in the other
	for k := range left {
		for other := range before {
			if other.p == k.p && other.topic != k.topic && !left[other] {
				shared = true
			}
		}
	}
	if !shared {
		t.Fatal("the case does not tell a number shared by two topics")
	}
	must(t, c.LeaveInstance("app33", 1))
	clk.Advance(10 * time.Minute)
	for k, v := range commits() {
		if left[k] && v != atStart[k] {
			t.Errorf("%s/%d moved during the pause: %d then %d", k.topic, k.p, atStart[k], v)
		}
		if !left[k] && k.topic == "clickstream" && v <= atStart[k] { // the only topic that is written
			t.Errorf("%s/%d, held by an instance that stayed, stopped: %d then %d", k.topic, k.p, atStart[k], v)
		}
	}
}

// The repartition that the new topology no longer reads keeps its positions, still, while no partition of it is dealt.
func TestStreams33AbandonedRepartitionKeepsItsPositions(t *testing.T) {
	spec := smallSpec()
	old := "app31-KSTREAM-AGGREGATE-0000000004-repartition"
	spec.Topics = append(spec.Topics, TopicSpec{Name: old, Partitions: 3, RF: 3, RateMsgsPerSec: 6})
	spec.Groups = append(spec.Groups, GroupSpec{Name: "app31", Protocol: "stream", Members: 2, Threads: 1, Behaviour: Lagging, Lag: 10,
		Topics: []string{"orders", old}})
	clk := clock.NewManual(t0)
	c := NewSpec(spec, clk)
	clk.Advance(time.Hour)
	must(t, c.ChangeTopology("app31", []string{old}, nil, nil))
	left := sample(t, c).Commits["app31"][old]
	if len(left) != 3 {
		t.Fatalf("the positions on the old repartition are %v, want 3", left)
	}
	clk.Advance(time.Hour)
	for p, v := range sample(t, c).Commits["app31"][old] {
		if v != left[p] {
			t.Errorf("partition %d moved: %d then %d", p, left[p], v)
		}
	}
	g := read(t, c).Group("app31")
	if g.State != "Stable" {
		t.Errorf("state %q", g.State)
	}
	for _, m := range g.Members {
		if len(m.Assigned[old]) != 0 {
			t.Errorf("%s still holds %v", m.ClientID, m.Assigned[old])
		}
	}
}

// The preset streams33 after its eight days: twelve topics, an application of three instances (the fourth left at 40 h),
// the old repartition no longer dealt and the new one read.
func TestStreams33Preset(t *testing.T) {
	spec, err := Preset("streams33")
	if err != nil {
		t.Fatal(err)
	}
	clk := clock.NewManual(t0)
	c := NewSpec(spec, clk)
	clk.Advance(8 * 24 * time.Hour)
	r := read(t, c)
	topics := 0
	for _, tp := range r.Topics {
		if !tp.Internal {
			topics++
		}
	}
	if topics != 12 {
		t.Errorf("topics = %d, want 12", topics)
	}
	g := r.Group(streams33App)
	if len(g.Members) != 6 {
		t.Fatalf("members of the application = %d, want 6 (three instances of two threads)", len(g.Members))
	}
	for _, m := range g.Members {
		if len(m.Assigned[streams33OldRepart]) != 0 {
			t.Errorf("the old repartition is still dealt to %s", m.ClientID)
		}
		if len(m.Assigned[streams33NewRepart]) == 0 {
			t.Errorf("the new repartition is not read by %s", m.ClientID)
		}
	}
}
