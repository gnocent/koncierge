//go:build bench

package recette

import (
	"bufio"
	"fmt"
	"maps"
	"os/exec"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"koncierge/internal/diag"
)

type issuesOut struct {
	At    int64        `json:"at"`
	Live  bool         `json:"live"`
	Items []diag.Issue `json:"items"`
}

func (o issuesOut) of(kind string) *diag.Issue {
	for i := range o.Items {
		if o.Items[i].Kind == kind {
			return &o.Items[i]
		}
	}
	return nil
}

func (o issuesOut) kinds() map[string]bool {
	out := map[string]bool{}
	for _, it := range o.Items {
		out[it.Kind] = true
	}
	return out
}

func itemSet(iss *diag.Issue) map[string]bool {
	out := map[string]bool{}
	if iss != nil {
		for _, it := range iss.Items {
			out[it.Name] = true
		}
	}
	return out
}

// oraclePartition is one line of kafka-topics.sh --describe.
type oraclePartition struct {
	topic     string
	partition int
	leader    int
	replicas  []int32
	isr       []int32
}

func ints(s string) []int32 {
	var out []int32
	for _, f := range strings.Split(s, ",") {
		if n, err := strconv.Atoi(strings.TrimSpace(f)); err == nil {
			out = append(out, int32(n))
		}
	}
	return out
}

var (
	descPartition = regexp.MustCompile(`Topic:\s*(\S+)\s+Partition:\s*(\d+)\s+Leader:\s*(-?\w+)\s+Replicas:\s*([\d,]*)\s+Isr:\s*([\d,]*)`)
	descConfigs   = regexp.MustCompile(`^Topic:\s*(\S+)\s+TopicId:.*Configs:\s*(.*)$`)
	descMinISR    = regexp.MustCompile(`min\.insync\.replicas=(\d+)`)
)

// describe reads the cluster with the Kafka tools, the oracle of the
// criteria: the placement of every partition and the min.insync.replicas of
// every topic (2 unless the topic overrides it, the bench default).
func describe(t *testing.T) ([]oraclePartition, map[string]int) {
	t.Helper()
	out, err := exec.Command("docker", "exec", "-e", "JMX_PORT=", "-e", "KAFKA_JMX_PORT=", "kafka-a-1",
		"/opt/kafka/bin/kafka-topics.sh", "--bootstrap-server", "kafka-a:9092", "--describe").CombinedOutput()
	if err != nil {
		t.Fatalf("kafka-topics: %v\n%s", err, out)
	}
	var parts []oraclePartition
	minISR := map[string]int{}
	sc := bufio.NewScanner(strings.NewReader(string(out)))
	sc.Buffer(make([]byte, 1<<20), 1<<20)
	for sc.Scan() {
		line := sc.Text()
		if m := descConfigs.FindStringSubmatch(line); m != nil {
			minISR[m[1]] = 2
			if c := descMinISR.FindStringSubmatch(m[2]); c != nil {
				minISR[m[1]], _ = strconv.Atoi(c[1])
			}
			continue
		}
		if m := descPartition.FindStringSubmatch(line); m != nil {
			p := oraclePartition{topic: m[1], replicas: ints(m[4]), isr: ints(m[5])}
			p.partition, _ = strconv.Atoi(m[2])
			p.leader, _ = strconv.Atoi(m[3])
			parts = append(parts, p)
		}
	}
	return parts, minISR
}

// expose computes the loss of a set of brokers from the oracle alone.
func expose(parts []oraclePartition, minISR map[string]int, lost map[int32]bool) (offline, underMin int) {
	for _, p := range parts {
		left := 0
		for _, r := range p.isr {
			if !lost[r] {
				left++
			}
		}
		switch {
		case left == 0:
			offline++
		case left < minISR[p.topic]:
			underMin++
		}
	}
	return offline, underMin
}

func brokersOf(ids ...int32) map[int32]bool {
	out := map[int32]bool{}
	for _, id := range ids {
		out[id] = true
	}
	return out
}

// TestC1Home is criterion 1: what is wrong on the bench, the map against the
// Kafka tools, and the simulated loss at the three levels.
func TestC1Home(t *testing.T) {
	s := start(t, "auth:\n  mode: none\n", fastCluster("banc"))
	c := s.client()

	// The lag of clickstream-agg is judged over 8 samples, 2 s apart.
	var issues issuesOut
	waitFor(t, "the growing lag", 60*time.Second, func() bool {
		return c.get("/api/v1/clusters/banc/issues", &issues) == 200 && issues.of(diag.KindGrowingLag) != nil
	})
	if iss := issues.of(diag.KindExposedBroker); !itemSet(iss)["legacy-events"] || iss.Total != 1 {
		t.Errorf("exposed to one broker: %+v", iss)
	}
	if iss := issues.of(diag.KindExposedMachine); !itemSet(iss)["hot-events"] || iss.Total != 1 {
		t.Errorf("exposed to one machine: %+v", iss)
	}
	if iss := issues.of(diag.KindStoppedWithLag); !itemSet(iss)["analytics"] || iss.Total != 1 {
		t.Errorf("stopped with a lag: %+v", iss)
	}
	if iss := issues.of(diag.KindGrowingLag); !itemSet(iss)["clickstream-agg"] || iss.Total != 1 {
		t.Errorf("growing lag: %+v", iss)
	}
	// legacy-events and hot-events have no reader either: they come back
	// here, truthfully; no other topic may.
	readers := itemSet(issues.of(diag.KindNoReader))
	if len(readers) != 3 || !readers["audit-log"] || !readers["legacy-events"] || !readers["hot-events"] {
		t.Errorf("no reader: %v", readers)
	}
	allowed := map[string]bool{diag.KindExposedBroker: true, diag.KindExposedMachine: true, diag.KindStoppedWithLag: true, diag.KindGrowingLag: true, diag.KindNoReader: true}
	for kind := range issues.kinds() {
		if !allowed[kind] {
			t.Errorf("unexpected issue %s: %+v", kind, issues.of(kind))
		}
	}

	// The lag of analytics, against kafka-consumer-groups.sh.
	out, err := exec.Command("docker", "exec", "-e", "JMX_PORT=", "-e", "KAFKA_JMX_PORT=", "kafka-a-1",
		"/opt/kafka/bin/kafka-consumer-groups.sh", "--bootstrap-server", "kafka-a:9092", "--describe", "--group", "analytics").CombinedOutput()
	if err != nil {
		t.Fatalf("kafka-consumer-groups: %v\n%s", err, out)
	}
	var want int64
	for _, line := range strings.Split(string(out), "\n") {
		f := strings.Fields(line)
		if len(f) >= 6 && f[0] == "analytics" {
			lag, _ := strconv.ParseInt(f[5], 10, 64)
			want += lag
		}
	}
	if iss := issues.of(diag.KindStoppedWithLag); want == 0 || iss.Counts.Lag != want {
		t.Errorf("analytics lag: %d, oracle %d", iss.Counts.Lag, want)
	}

	// The map, broker by broker.
	var m struct {
		diag.Map
	}
	if status := c.get("/api/v1/clusters/banc/map", &m); status != 200 {
		t.Fatalf("map: %d", status)
	}
	parts, minISR := describe(t)
	wantReplicas, wantLeaders := map[int32]int{}, map[int32]int{}
	for _, p := range parts {
		for _, r := range p.replicas {
			wantReplicas[r]++
		}
		wantLeaders[int32(p.leader)]++
	}
	if len(m.Racks) != 3 {
		t.Fatalf("map: %+v", m.Racks)
	}
	seen := 0
	for i, rack := range m.Racks {
		letter := string(rune('a' + i))
		if rack.Name != "dc-"+letter || len(rack.Machines) != 1 || rack.Machines[0].Name != "kafka-"+letter || len(rack.Machines[0].Brokers) != 4 {
			t.Fatalf("rack %d: %+v", i, rack)
		}
		for _, b := range rack.Machines[0].Brokers {
			seen++
			if b.Replicas != wantReplicas[b.ID] || b.Leaders != wantLeaders[b.ID] {
				t.Errorf("broker %d: %d replicas, %d leaders; oracle %d, %d", b.ID, b.Replicas, b.Leaders, wantReplicas[b.ID], wantLeaders[b.ID])
			}
		}
	}
	if seen != 12 {
		t.Errorf("%d brokers on the map", seen)
	}

	// One tile per replica at the zoom: who holds what, in which role.
	placed := map[string]string{}
	for _, p := range parts {
		for _, r := range p.replicas {
			role := diag.RoleOutOfISR
			switch {
			case int(r) == p.leader:
				role = diag.RoleLeader
			case slices.Contains(p.isr, r):
				role = diag.RoleFollower
			}
			placed[fmt.Sprintf("%d %s %d", r, p.topic, p.partition)] = role
		}
	}
	tiles := map[string]string{}
	for _, rack := range m.Racks {
		for _, b := range rack.Machines[0].Brokers {
			var zoom diag.BrokerView
			if status := c.get(fmt.Sprintf("/api/v1/clusters/banc/brokers/%d", b.ID), &zoom); status != 200 {
				t.Fatalf("broker %d: %d", b.ID, status)
			}
			for _, r := range zoom.Items {
				tiles[fmt.Sprintf("%d %s %d", b.ID, r.Topic, r.Partition)] = r.Role
			}
		}
	}
	if !maps.Equal(tiles, placed) {
		t.Errorf("%d tiles, %d replicas in the oracle, not the same", len(tiles), len(placed))
	}

	// The simulated loss, at the three levels, against a computation on the oracle.
	for _, tc := range []struct {
		scope, name string
		lost        map[int32]bool
	}{
		{diag.ScopeRack, "dc-a", brokersOf(1, 2, 3, 4)},
		{diag.ScopeRack, "dc-c", brokersOf(9, 10, 11, 12)},
		{diag.ScopeMachine, "kafka-b", brokersOf(5, 6, 7, 8)},
		{diag.ScopeBroker, "1", brokersOf(1)},
		{diag.ScopeBroker, "12", brokersOf(12)},
	} {
		var e diag.Exposure
		path := fmt.Sprintf("/api/v1/clusters/banc/exposure?scope=%s&name=%s", tc.scope, tc.name)
		if status := c.get(path, &e); status != 200 {
			t.Fatalf("%s: %d", path, status)
		}
		offline, underMin := expose(parts, minISR, tc.lost)
		if e.Offline != offline || e.UnderMinISR != underMin || len(e.Brokers) != len(tc.lost) {
			t.Errorf("%s %s: %d offline, %d under min ISR, %d brokers; oracle %d, %d, %d", tc.scope, tc.name, e.Offline, e.UnderMinISR, len(e.Brokers), offline, underMin, len(tc.lost))
		}
	}
	var hot diag.Exposure
	c.get("/api/v1/clusters/banc/exposure?scope=machine&name=kafka-a", &hot)
	if hot.Offline < 3 {
		t.Errorf("hot-events and legacy-events go with kafka-a: %+v", hot)
	}
}

// TestC2HostLoss is criterion 2: the four brokers of one host stop, then
// come back; the past stays readable at its date.
func TestC2HostLoss(t *testing.T) {
	s := start(t, "auth:\n  mode: none\n", fastCluster("banc"))
	c := s.client()
	containers := []string{"kafka-b-1", "kafka-b-2", "kafka-b-3", "kafka-b-4"}

	var sum summary
	waitFor(t, "the first reading", 30*time.Second, func() bool {
		return c.get("/api/v1/clusters/banc/summary", &sum) == 200 && sum.Counts.Brokers == 12 && sum.Counts.UnderReplicated == 0
	})
	time.Sleep(5 * time.Second)
	before := time.Now()

	t.Cleanup(func() {
		exec.Command("docker", append([]string{"start"}, containers...)...).Run()
	})
	docker(t, append([]string{"stop", "-t", "2"}, containers...)...)
	var issues issuesOut
	waitFor(t, "the machine to be lost", 60*time.Second, func() bool {
		return c.get("/api/v1/clusters/banc/issues", &issues) == 200 && issues.of(diag.KindMachineLost) != nil
	})
	iss := issues.of(diag.KindMachineLost)
	if iss.Subject != "kafka-b" || iss.Severity != diag.Severe || iss.Counts.Brokers != 4 || iss.Focus.Machine != "kafka-b" {
		t.Errorf("machine lost: %+v", iss)
	}
	// One line: the partitions are charged to the cause.
	for _, kind := range []string{diag.KindBrokerLost, diag.KindOutOfISR, diag.KindUnderMinISR, diag.KindOffline} {
		if other := issues.of(kind); other != nil {
			t.Errorf("not charged to the machine: %+v", other)
		}
	}
	during := time.Now()
	parts, _ := describe(t)
	time.Sleep(3 * time.Second)

	docker(t, append([]string{"start"}, containers...)...)
	waitFor(t, "the machine to come back", 120*time.Second, func() bool {
		return c.get("/api/v1/clusters/banc/summary", &sum) == 200 && sum.Counts.Brokers == 12 && sum.Counts.UnderReplicated == 0
	})

	// Now: nothing left of it.
	if c.get("/api/v1/clusters/banc/issues", &issues); issues.of(diag.KindMachineLost) != nil || !issues.Live {
		t.Errorf("after the return: %+v", issues.Items)
	}

	// At the date of the outage: host absent, leaders moved, ISR reduced.
	var m struct {
		Live bool `json:"live"`
		diag.Map
	}
	if status := c.get(fmt.Sprintf("/api/v1/clusters/banc/map?at=%d", during.UnixMilli()), &m); status != 200 {
		t.Fatalf("map at the outage: %d", status)
	}
	if m.Live || len(m.Racks) != 3 || !m.Racks[1].Machines[0].Lost {
		t.Fatalf("map at the outage: %+v", m.Racks)
	}
	for _, b := range m.Racks[1].Machines[0].Brokers {
		if !b.Lost || b.Leaders != 0 {
			t.Errorf("broker %d at the outage: %+v", b.ID, b)
		}
	}
	if m.Counts.Brokers != 8 || m.Counts.UnderReplicated == 0 {
		t.Errorf("counts at the outage: %+v", m.Counts)
	}
	// The state read at that date is the one the Kafka tools gave then.
	var past issuesOut
	if status := c.get(fmt.Sprintf("/api/v1/clusters/banc/issues?at=%d", during.UnixMilli()), &past); status != 200 || past.Live {
		t.Fatalf("issues at the outage: %d", status)
	}
	if got := past.of(diag.KindMachineLost); got == nil || got.Subject != "kafka-b" {
		t.Errorf("issues at the outage: %+v", past.Items)
	}
	underNow := 0
	for _, p := range parts {
		if len(p.isr) < len(p.replicas) {
			underNow++
		}
	}
	if underNow == 0 || m.Counts.UnderReplicated != underNow {
		t.Errorf("under-replicated at the outage: %d, oracle %d", m.Counts.UnderReplicated, underNow)
	}
	// Where the leaders went, and which replicas left the ISR.
	leaders, outside := map[int32]int{}, map[int32]int{}
	for _, p := range parts {
		leaders[int32(p.leader)]++
		for _, r := range p.replicas {
			if !slices.Contains(p.isr, r) {
				outside[r]++
			}
		}
	}
	for _, rack := range m.Racks {
		for _, b := range rack.Machines[0].Brokers {
			if b.Leaders != leaders[b.ID] || b.OutOfISR != outside[b.ID] {
				t.Errorf("broker %d at the outage: %d leaders, %d out of the ISR; oracle %d, %d", b.ID, b.Leaders, b.OutOfISR, leaders[b.ID], outside[b.ID])
			}
		}
	}
	// Before the outage: healthy. The same address gives the same answer.
	var early struct{ diag.Map }
	path := fmt.Sprintf("/api/v1/clusters/banc/map?at=%d", before.UnixMilli())
	c.get(path, &early)
	if early.Counts.Brokers != 12 || early.Counts.UnderReplicated != 0 {
		t.Errorf("before the outage: %+v", early.Counts)
	}
	var again struct{ diag.Map }
	c.get(path, &again)
	if fmt.Sprint(early.Racks) != fmt.Sprint(again.Racks) {
		t.Error("a dated address does not reopen the same view")
	}

	// The band shows the degraded segment.
	var timeline struct {
		Items []struct {
			Status string `json:"status"`
		} `json:"items"`
	}
	from, to := before.Add(-30*time.Second).UnixMilli(), time.Now().UnixMilli()
	if status := c.get(fmt.Sprintf("/api/v1/clusters/banc/timeline?from=%d&to=%d&buckets=30", from, to), &timeline); status != 200 {
		t.Fatalf("timeline: %d", status)
	}
	degraded := 0
	for _, b := range timeline.Items {
		if b.Status == "yellow" || b.Status == "red" {
			degraded++
		}
	}
	if degraded == 0 || degraded == len(timeline.Items) {
		t.Errorf("the band does not show a segment: %+v", timeline.Items)
	}
}
