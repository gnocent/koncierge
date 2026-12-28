package clusters

import (
	"encoding/json"
	"fmt"
	"slices"
	"testing"

	"koncierge/internal/checks"
	"koncierge/internal/source"
)

const checksNow = int64(1_800_000_000_000)

// checksBroker is a broker read well, with the two booleans off; change holds what differs.
func checksBroker(id int32, change map[string]string) source.Broker {
	cfg := map[string]string{"listeners": "PLAINTEXT://kafka:9092", "auto.create.topics.enable": "false",
		"unclean.leader.election.enable": "false", "num.partitions": "6"}
	for k, v := range change {
		cfg[k] = v
	}
	return source.Broker{ID: id, Rack: "r1", Config: cfg, ConfigAt: checksNow}
}

func checksBrokers(n int) []source.Broker {
	out := make([]source.Broker, n)
	for i := range out {
		out[i] = checksBroker(int32(i+1), nil)
	}
	return out
}

func checksTopic(name string) source.Topic {
	return source.Topic{Name: name, MinISR: 2, RetentionMs: 604_800_000, RetentionRead: true, CleanupPolicy: "delete",
		ConfigAt: checksNow, Partitions: []source.Partition{{Replicas: []int32{1, 2, 3}}}}
}

func checksFamily(name string, n int) []source.Topic {
	out := make([]source.Topic, n)
	for i := range out {
		out[i] = checksTopic(fmt.Sprintf("%s.x.%02d", name, i))
	}
	return out
}

func checkStatesOf(t *testing.T, topo *source.Topology) map[string]checkState {
	t.Helper()
	c := &Cluster{}
	topo.At = checksNow
	rep := c.checksReport(topo)
	list := c.checkStates(topo, rep)
	var order []string
	out := map[string]checkState{}
	for _, s := range list {
		order = append(order, s.Check)
		out[s.Check] = s
	}
	if want := []string{checks.CheckBrokerConfigDiffers, checks.CheckListenersDiffer, checks.CheckAutoCreate,
		checks.CheckUncleanElection, checks.CheckMinISROne, checks.CheckFamilyOutlier}; !slices.Equal(order, want) {
		t.Fatalf("order %v", order)
	}
	// What the morning check counts as not judged is never said passed.
	skipped := map[string]bool{}
	for _, s := range rep.Skipped {
		if s.Reason != checks.ReasonNoMajority {
			skipped[s.Check] = true
		}
	}
	if !brokersRead(topo) {
		skipped[checks.CheckBrokerConfigDiffers], skipped[checks.CheckListenersDiffer] = true, true
	}
	if len(skipped) != unjudged(rep, topo) {
		t.Fatalf("invariant: %v against %d", skipped, unjudged(rep, topo))
	}
	for name := range skipped {
		s := out[name]
		unread := s.Unread
		if s.Topics != nil {
			unread += s.Topics.Unread
		}
		if s.State != checkUnjudged && s.State != checkPartial && !(s.State == checkFound && unread > 0) {
			t.Errorf("%s counted by unjudged() and %s: %+v", name, s.State, s)
		}
	}
	return out
}

func wantState(t *testing.T, got map[string]checkState, check, state, level string) checkState {
	t.Helper()
	s := got[check]
	if s.State != state || s.Level != level {
		t.Errorf("%s: %s %q, want %s %q (%+v)", check, s.State, s.Level, state, level, s)
	}
	return s
}

func TestCheckStatesPassed(t *testing.T) {
	got := checkStatesOf(t, &source.Topology{Brokers: checksBrokers(3), Topics: checksFamily("a", 5)})
	for name := range got {
		wantState(t, got, name, checkPassed, "")
	}
	if s := got[checks.CheckBrokerConfigDiffers]; s.Unit != "brokers" || s.Judged != 3 || s.Of != 3 || s.Tracked == nil || *s.Tracked == 0 {
		t.Errorf("differs: %+v", s)
	}
	if s := got[checks.CheckListenersDiffer]; s.Value != "PLAINTEXT" || s.Key != "listeners" {
		t.Errorf("listeners: %+v", s)
	}
	if s := got[checks.CheckAutoCreate]; s.Value != "false" || s.AllowedBy == nil || *s.AllowedBy != 0 {
		t.Errorf("creation: %+v", s)
	}
	if s := got[checks.CheckUncleanElection]; s.Topics == nil || s.Topics.Judged != 5 || s.Topics.Of != 5 {
		t.Errorf("election: %+v", s)
	}
	if s := got[checks.CheckMinISROne]; s.Unit != "topics" || s.Value != "2" || s.Judged != 5 {
		t.Errorf("min isr: %+v", s)
	}
	if s := got[checks.CheckFamilyOutlier]; s.Families == nil || s.Families.Same != 1 || s.Judged != 5 || s.Of != 5 {
		t.Errorf("family: %+v", s)
	}
}

// Nothing to compare is not healthy, and is said only when all was read.
func TestCheckStatesNothingAndUnread(t *testing.T) {
	alone := checksTopic("alone")
	alone.Partitions[0].Replicas = []int32{1}
	got := checkStatesOf(t, &source.Topology{Brokers: checksBrokers(1), Topics: []source.Topic{alone}})
	for _, name := range []string{checks.CheckBrokerConfigDiffers, checks.CheckListenersDiffer, checks.CheckMinISROne, checks.CheckFamilyOutlier} {
		wantState(t, got, name, checkNothing, "")
	}

	got = checkStatesOf(t, &source.Topology{Brokers: []source.Broker{checksBroker(1, nil), {ID: 2}}})
	for _, name := range []string{checks.CheckBrokerConfigDiffers, checks.CheckListenersDiffer, checks.CheckAutoCreate, checks.CheckUncleanElection} {
		if s := wantState(t, got, name, checkPartial, ""); s.Judged != 1 || s.Unread != 1 || s.Of != 2 {
			t.Errorf("%s: %+v", name, s)
		}
	}

	got = checkStatesOf(t, &source.Topology{Brokers: []source.Broker{{ID: 1}}, Topics: []source.Topic{{Name: "t", ConfigUnread: true}}})
	for name := range got {
		want := checkUnjudged
		if name == checks.CheckFamilyOutlier { // its one family is too small to be compared
			want = checkNothing
		}
		wantState(t, got, name, want, "")
	}
	if s := got[checks.CheckAutoCreate]; s.AllowedBy != nil {
		t.Errorf("no broker read, yet allowed by: %+v", s)
	}
}

func TestCheckStatesBrokers(t *testing.T) {
	listeners := checksBrokers(4)
	for i := 2; i < 4; i++ {
		listeners[i].Config["listeners"] = "EXTERNAL://kafka:9093"
	}
	wantState(t, checkStatesOf(t, &source.Topology{Brokers: listeners}), checks.CheckListenersDiffer, checkPartial, "")

	one := checksBrokers(12)
	one[4].Config["auto.create.topics.enable"] = "true"
	one[5].Config["unclean.leader.election.enable"] = "true"
	got := checkStatesOf(t, &source.Topology{Brokers: one})
	if s := wantState(t, got, checks.CheckAutoCreate, checkFound, checks.Info); *s.AllowedBy != 1 {
		t.Errorf("creation: %+v", s)
	}
	wantState(t, got, checks.CheckUncleanElection, checkFound, checks.Warn)
	apart := brokersApart(&source.Topology{Brokers: one})
	if !slices.Equal(apart[5], []string{checks.CheckBrokerConfigDiffers, checks.CheckAutoCreate}) ||
		!slices.Equal(apart[6], []string{checks.CheckBrokerConfigDiffers, checks.CheckUncleanElection}) || len(apart[1]) != 0 {
		t.Errorf("apart: %v", apart)
	}

	half := checksBrokers(12)
	for i := range 6 {
		half[i].Config["auto.create.topics.enable"] = "true"
	}
	got = checkStatesOf(t, &source.Topology{Brokers: half})
	if s := wantState(t, got, checks.CheckAutoCreate, checkPartial, ""); *s.AllowedBy != 6 {
		t.Errorf("tie: %+v", s)
	}
	for id, list := range brokersApart(&source.Topology{Brokers: half}) {
		if len(list) != 0 {
			t.Errorf("tie, broker %d apart: %v", id, list)
		}
	}

	old := checksBrokers(3)
	for i := range old {
		old[i].ConfigErr = &source.ConfigFailure{Reason: source.ConfigDenied, At: checksNow}
		old[i].ConfigAt = checksNow - int64(3600_000*(i+1))
	}
	got = checkStatesOf(t, &source.Topology{Brokers: old})
	for _, name := range []string{checks.CheckBrokerConfigDiffers, checks.CheckListenersDiffer, checks.CheckAutoCreate, checks.CheckUncleanElection} {
		if s := wantState(t, got, name, checkPartial, ""); s.Old != 3 || s.Judged != 3 || s.OldAt != checksNow-3*3600_000 {
			t.Errorf("%s: %+v", name, s)
		}
	}
}

func TestCheckStatesTopics(t *testing.T) {
	topics := append(checksFamily("a", 6), source.Topic{Name: "z", ConfigUnread: true, Partitions: []source.Partition{{Replicas: []int32{1, 2, 3}}}})
	got := checkStatesOf(t, &source.Topology{Brokers: checksBrokers(3), Topics: topics})
	if s := wantState(t, got, checks.CheckMinISROne, checkPartial, ""); s.Unread != 1 || s.Judged != 6 {
		t.Errorf("min isr: %+v", s)
	}
	if s := wantState(t, got, checks.CheckUncleanElection, checkPartial, ""); s.Topics.Unread != 1 {
		t.Errorf("election: %+v", s)
	}

	part := checksFamily("a", 6)
	part[0].RetentionRead = false
	got = checkStatesOf(t, &source.Topology{Brokers: checksBrokers(3), Topics: part})
	if s := wantState(t, got, checks.CheckFamilyOutlier, checkPartial, ""); s.Unread != 1 || s.Families.Partial != 1 {
		t.Errorf("family read in part: %+v", s)
	}

	split := checksFamily("a", 6)
	for i := range 3 {
		split[i].RetentionMs = 86_400_000
	}
	got = checkStatesOf(t, &source.Topology{Brokers: checksBrokers(3), Topics: split})
	if s := wantState(t, got, checks.CheckFamilyOutlier, checkPartial, ""); s.Families.NoMajority != 1 {
		t.Errorf("no majority: %+v", s)
	}

	stale := checksFamily("a", 6)
	stale[0].ConfigAt = checksNow - 31*60_000
	stale[1].ConfigAt = 0
	topo := &source.Topology{Brokers: checksBrokers(3), Topics: stale}
	got = checkStatesOf(t, topo)
	for _, name := range []string{checks.CheckMinISROne, checks.CheckFamilyOutlier} {
		if s := wantState(t, got, name, checkPartial, ""); s.Old != 1 || s.OldAt != checksNow-31*60_000 {
			t.Errorf("%s: %+v", name, s)
		}
	}
	if s := wantState(t, got, checks.CheckUncleanElection, checkPartial, ""); s.Topics.Old != 1 {
		t.Errorf("election: %+v", s)
	}
	// A slow rhythm of the configurations: the same reading is not old.
	topo.Config.EveryMs = 3600_000
	wantState(t, checkStatesOf(t, topo), checks.CheckMinISROne, checkPassed, "")
}

func TestCheckStatesFamiliesTooSmall(t *testing.T) {
	small := append(checksFamily("a", 4), checksFamily("b", 2)...)
	small[0] = source.Topic{Name: small[0].Name, ConfigUnread: true, Partitions: small[0].Partitions}
	for _, movesUnread := range []bool{false, true} {
		got := checkStatesOf(t, &source.Topology{Brokers: checksBrokers(3), Topics: small, MovesUnread: movesUnread})
		// With the moves unread the report skips the check, which the morning check counts: not judged then.
		want := checkNothing
		if movesUnread {
			want = checkUnjudged
		}
		if s := wantState(t, got, checks.CheckFamilyOutlier, want, ""); s.Judged != 0 || s.Unread != 0 || s.Of != 0 || s.Families.Small != 2 {
			t.Errorf("all too small: %+v", s)
		}
	}
	// A family of five or more with a setting not read stays partial, and alone counts.
	mixed := append(checksFamily("a", 5), small[:4]...)
	for i := range mixed[5:] {
		mixed[5+i].Name = fmt.Sprintf("c.x.%02d", i)
	}
	mixed[0].RetentionRead = false
	s := wantState(t, checkStatesOf(t, &source.Topology{Brokers: checksBrokers(3), Topics: mixed}), checks.CheckFamilyOutlier, checkPartial, "")
	if s.Judged != 4 || s.Unread != 1 || s.Of != 5 || s.Families.Small != 1 || s.Families.Partial != 1 {
		t.Errorf("mixed: %+v", s)
	}
}

func TestChecksRouteStates(t *testing.T) {
	r := rigWith(t, "clusters:\n  - id: demo\n    sim: small\n")
	r.run(2)
	var got struct {
		AnsweredAt int64        `json:"answered_at"`
		Checks     []checkState `json:"checks"`
		Population any          `json:"population"`
	}
	if status := r.get("/api/v1/clusters/demo/checks", &got); status != 200 {
		t.Fatalf("status %d", status)
	}
	if got.AnsweredAt != r.clk.Now().UnixMilli() || len(got.Checks) != 6 || got.Population != nil {
		t.Errorf("answer %+v", got)
	}
}

func asMap(t *testing.T, v any) map[string]any {
	t.Helper()
	raw, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	out := map[string]any{}
	if err := json.Unmarshal(raw, &out); err != nil {
		t.Fatal(err)
	}
	return out
}

// A topic under reassignment is not judged for the copies, and one with fewer than 3 replicas is not looked at.
func TestCheckStatesMovingAndFew(t *testing.T) {
	topics := checksFamily("a", 6)
	topics[0].Partitions = []source.Partition{{Replicas: []int32{1, 2, 3, 4}, Adding: []int32{4}}}
	topics[1].Partitions = []source.Partition{{Replicas: []int32{1, 2}}}
	s := asMap(t, wantState(t, checkStatesOf(t, &source.Topology{Brokers: checksBrokers(3), Topics: topics}), checks.CheckMinISROne, checkPartial, ""))
	if s["judged"] != 4.0 || s["moving"] != 1.0 || s["few"] != 1.0 || s["unread"] != 0.0 || s["of"] != 6.0 {
		t.Errorf("%v", s)
	}
	moving := checksTopic("m")
	moving.Partitions = topics[0].Partitions
	wantState(t, checkStatesOf(t, &source.Topology{Brokers: checksBrokers(3), Topics: []source.Topic{moving}}), checks.CheckMinISROne, checkUnjudged, "")
}

// A broker read whose announced address has no host is read, with no address to compare.
func TestCheckStatesBrokerWithoutAddress(t *testing.T) {
	brokers := checksBrokers(4)
	brokers[0].Config["listeners"] = "PLAINTEXT://:9092"
	s := asMap(t, wantState(t, checkStatesOf(t, &source.Topology{Brokers: brokers}), checks.CheckListenersDiffer, checkPassed, ""))
	if s["judged"] != 4.0 || s["unread"] != 0.0 || s["no_address"] != 1.0 {
		t.Errorf("%v", s)
	}
	for i := range brokers {
		brokers[i].Config["listeners"] = "PLAINTEXT://:9092"
	}
	s = asMap(t, wantState(t, checkStatesOf(t, &source.Topology{Brokers: brokers}), checks.CheckListenersDiffer, checkNothing, ""))
	if s["unread"] != 0.0 || s["no_address"] != 4.0 {
		t.Errorf("%v", s)
	}
}

// What the drawing needs to never tick what was not looked at.
func TestCheckPopulationSaysWhatWasNotJudged(t *testing.T) {
	brokers := checksBrokers(4)
	brokers[0].Config["listeners"] = "PLAINTEXT://:9092"
	delete(brokers[1].Config, "auto.create.topics.enable")
	topics := checksFamily("a", 8)
	topics[0].RetentionRead = false
	topics[1].CleanupPolicy = "compact"
	topics[2].RetentionMs, topics[3].RetentionMs = 1, 2
	c := &Cluster{}
	topo := &source.Topology{Brokers: brokers, Topics: topics, At: checksNow}
	rep := c.checksReport(topo)
	p := c.checksPopulation(topo, rep)
	if got := p.Brokers[0].Unjudged; !slices.Equal(got, []string{checks.CheckListenersDiffer}) {
		t.Errorf("broker 1: %v", got)
	}
	if got := p.Brokers[1].Unjudged; !slices.Equal(got, []string{checks.CheckAutoCreate}) {
		t.Errorf("broker 2: %v", got)
	}
	if p.Brokers[2].Unjudged != nil {
		t.Errorf("broker 3: %v", p.Brokers[2].Unjudged)
	}
	if !slices.Equal(p.Topics[0].Uncompared, []string{checks.KeyRetentionMs}) || !slices.Equal(p.Topics[1].Uncompared, []string{checks.KeyRetentionMs}) || p.Topics[4].Uncompared != nil {
		t.Errorf("%v %v %v", p.Topics[0].Uncompared, p.Topics[1].Uncompared, p.Topics[4].Uncompared)
	}
	// A compacted topic has no retention to read.
	if got := p.Families[0].UnreadKeys; len(got) != 1 || got[checks.KeyRetentionMs] != 1 {
		t.Errorf("unread keys %v", got)
	}
}

// Past the bound of the objects of a finding, the distinct brokers and topics are still counted.
func TestCheckStatesCountDistinctApart(t *testing.T) {
	brokers := checksBrokers(130)
	for i := range 60 {
		brokers[i].Config["num.partitions"] = "12"
	}
	topics := checksFamily("a", 300)
	for i := range 55 {
		topics[i].RetentionMs, topics[i].MinISR = 1, 1
	}
	got := checkStatesOf(t, &source.Topology{Brokers: brokers, Topics: topics})
	if n := got[checks.CheckBrokerConfigDiffers].Apart; n != 60 {
		t.Errorf("brokers apart %d", n)
	}
	if n := got[checks.CheckFamilyOutlier].Apart; n != 55 {
		t.Errorf("topics apart %d", n)
	}
}
