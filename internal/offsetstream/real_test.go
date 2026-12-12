package offsetstream

import (
	"bufio"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/twmb/franz-go/pkg/kgo"
)

// The tests of this file decode what real brokers wrote: the records of
// __consumer_offsets that banc-consoles/collect/record-offsets.sh took from
// apache/kafka 3.9.2 and 4.4.0 after a small scenario (testdata/kafka-<version>.jsonl),
// and compare them with what the scenario did (kafka-<version>.expected.json).

type realLine struct {
	Partition int32   `json:"p"`
	Offset    int64   `json:"o"`
	TimeMs    int64   `json:"ts"`
	Key       string  `json:"k"`
	Value     *string `json:"v"`
}

type realExpected struct {
	Topic  string `json:"topic"`
	Groups map[string]struct {
		Protocol   string   `json:"protocol"`
		Commits    int64    `json:"commits"`
		InstanceID string   `json:"instance_id"`
		ClientIDs  []string `json:"client_ids"`
	} `json:"groups"`
}

// recorded is a file of testdata, read.
type recorded struct {
	version  string
	records  []*kgo.Record // by partition, then offset
	expected realExpected
	last     time.Time
}

func readRecorded(t *testing.T, path string) recorded {
	t.Helper()
	f, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	r := recorded{version: strings.TrimSuffix(strings.TrimPrefix(filepath.Base(path), "kafka-"), ".jsonl")}
	sc := bufio.NewScanner(f)
	sc.Buffer(nil, 1<<24)
	for sc.Scan() {
		var l realLine
		if err := json.Unmarshal(sc.Bytes(), &l); err != nil {
			t.Fatal(err)
		}
		key, err := base64.StdEncoding.DecodeString(l.Key)
		if err != nil {
			t.Fatal(err)
		}
		rec := &kgo.Record{Partition: l.Partition, Offset: l.Offset, Timestamp: time.UnixMilli(l.TimeMs), Key: key}
		if l.Value != nil {
			if rec.Value, err = base64.StdEncoding.DecodeString(*l.Value); err != nil {
				t.Fatal(err)
			}
		}
		r.records = append(r.records, rec)
		if rec.Timestamp.After(r.last) {
			r.last = rec.Timestamp
		}
	}
	if err := sc.Err(); err != nil {
		t.Fatal(err)
	}
	sort.SliceStable(r.records, func(i, j int) bool {
		if r.records[i].Partition != r.records[j].Partition {
			return r.records[i].Partition < r.records[j].Partition
		}
		return r.records[i].Offset < r.records[j].Offset
	})
	// a recording with no expected.json (groups-<version>.jsonl) has no scenario to compare with
	b, err := os.ReadFile(strings.TrimSuffix(path, ".jsonl") + ".expected.json")
	if err != nil && !os.IsNotExist(err) {
		t.Fatal(err)
	}
	if err == nil {
		if err := json.Unmarshal(b, &r.expected); err != nil {
			t.Fatal(err)
		}
	}
	return r
}

// play reads the records into a state, partition by partition, and gives it.
func (r recorded) play() *state {
	st := newState(nil, r.last)
	now := r.last.Add(time.Second)
	start := 0
	for i := 1; i <= len(r.records); i++ {
		if i == len(r.records) || r.records[i].Partition != r.records[start].Partition {
			part := r.records[start:i]
			st.apply(part[0].Partition, part, part[len(part)-1].Offset+1, now)
			start = i
		}
	}
	return st
}

// versions counts the versions of the keys and of the values, as the topic holds
// them, for a line of report: "commit key 1, value 3: 80".
func (r recorded) versions() map[string]int {
	out := map[string]int{}
	for _, rec := range r.records {
		kv := int16(binary.BigEndian.Uint16(rec.Key))
		switch {
		case kv <= keyCommitV1 && rec.Value != nil:
			out[fmt.Sprintf("commit key %d, value %d", kv, binary.BigEndian.Uint16(rec.Value))]++
		case kv <= keyCommitV1:
			out[fmt.Sprintf("commit key %d, tombstone", kv)]++
		case kv == keyGroupV2 && rec.Value != nil:
			out[fmt.Sprintf("group key %d, value %d", kv, binary.BigEndian.Uint16(rec.Value))]++
		case kv == keyGroupV2:
			out[fmt.Sprintf("group key %d, tombstone", kv)]++
		default:
			out[fmt.Sprintf("other key %d", kv)]++
		}
	}
	return out
}

func realFiles(t *testing.T) []string {
	t.Helper()
	files, err := filepath.Glob(filepath.Join("testdata", "kafka-*.jsonl"))
	if err != nil || len(files) < 2 {
		t.Fatalf("the records of real brokers are missing from testdata (%v): banc-consoles/collect/record-offsets.sh makes them", err)
	}
	return files
}

// What real brokers wrote is read without a record of an unknown version, of a value or of a
// key: the keys of the consumer protocol (KIP-848) are ignored (ignoredKey), not counted.
func TestWhatRealBrokersWroteIsReadWithoutAnyUnknownVersion(t *testing.T) {
	for _, path := range realFiles(t) {
		r := readRecorded(t, path)
		t.Run(r.version, func(t *testing.T) {
			var report []string
			for k, n := range r.versions() {
				report = append(report, fmt.Sprintf("%s: %d", k, n))
			}
			sort.Strings(report)
			t.Logf("Kafka %s, %d records:\n  %s", r.version, len(r.records), strings.Join(report, "\n  "))

			s := r.play().status(r.last)
			if len(s.UnknownCommitValues) != 0 || len(s.UnknownGroupValues) != 0 {
				t.Errorf("status: %+v", s)
			}
			if s.Records != uint64(len(r.records)) || s.Commits == 0 {
				t.Errorf("status: %+v", s)
			}
			if len(s.UnknownKeys) != 0 {
				t.Errorf("unknown keys: %v", s.UnknownKeys)
			}
		})
	}
}

// Every commit the scenario made is counted, in its group, and the last offset of
// each partition is the one the group reached.
func TestEveryCommitOfARealScenarioIsCountedWithItsOffsetAndTime(t *testing.T) {
	for _, path := range realFiles(t) {
		r := readRecorded(t, path)
		t.Run(r.version, func(t *testing.T) {
			st := r.play()
			if len(r.expected.Groups) < 3 {
				t.Fatalf("expected: %+v", r.expected)
			}
			for name, want := range r.expected.Groups {
				g := groupOf(t, st, name, r.last)
				if int64(g.CommitsTotal) != want.Commits {
					t.Errorf("%s (%s): %d commits counted, %d made", name, want.Protocol, g.CommitsTotal, want.Commits)
				}
				var inWindow uint32
				for _, n := range g.PerMinute {
					inWindow += n
				}
				if int64(inWindow) != want.Commits {
					t.Errorf("%s: %d commits in the window, %d made", name, inWindow, want.Commits)
				}
				if g.LastCommit.IsZero() || g.LastCommit.After(r.last) || r.last.Sub(g.LastCommit) > 3*time.Minute {
					t.Errorf("%s: last commit %s, last record %s", name, g.LastCommit, r.last)
				}
				if want.Protocol == "deleted" {
					if c, _ := st.commitsOf(name); len(c) != 0 {
						t.Errorf("%s: offsets left after the deletion: %+v", name, c)
					}
					continue
				}
				// 28 messages by 2 partitions: 14 each; the first group stopped at 26: 13
				perPartition := map[string]int64{"classic": 13, "static": 14, "consumer": 14}[want.Protocol]
				commits := commitsOf(t, st, name)
				if len(commits) != 2 {
					t.Fatalf("%s: %+v", name, commits)
				}
				for _, c := range commits {
					if c.Topic != r.expected.Topic || c.Offset != perPartition || c.At.After(r.last) {
						t.Errorf("%s: %+v, want offset %d", name, c, perPartition)
					}
				}
			}
		})
	}
}

// The rebalance a real broker went through is found: the generations rise, the
// second member is seen to come and to go, the static member keeps its instance
// id, the deleted group is gone, the group of the consumer protocol leaves its
// members to the other sources.
func TestTheRebalancesOfARealScenarioAreFound(t *testing.T) {
	for _, path := range realFiles(t) {
		r := readRecorded(t, path)
		t.Run(r.version, func(t *testing.T) {
			st := r.play()
			g := groupOf(t, st, "kc-offsets-g1", r.last)
			if len(g.Rebalances) < 3 {
				t.Fatalf("%d rebalances: %+v", len(g.Rebalances), g.Rebalances)
			}
			var joinedB, leftB bool
			for i, rb := range g.Rebalances {
				t.Logf("g1 rebalance %d: generation %d (was %d) at %s, %d members, joined %v, left %v, protocol %s",
					i, rb.Generation, rb.PreviousGeneration, rb.At.Format("15:04:05.000"), rb.Members, clients(rb.Joined), clients(rb.Left), rb.Protocol)
				// Kafka 3 writes the group at its first generation, with nothing before it:
				// a baseline. Kafka 4 wrote the generation 0 when the group was made.
				if v3 := strings.HasPrefix(r.version, "3."); i == 0 && (rb.Baseline != v3 || (v3 && rb.PreviousGeneration != -1) || (!v3 && rb.PreviousGeneration != 0)) {
					t.Errorf("the first view of the group: %+v", rb)
				}
				if i > 0 && (rb.Baseline || rb.Generation <= rb.PreviousGeneration || rb.PreviousGeneration != g.Rebalances[i-1].Generation) {
					t.Errorf("rebalance %d does not follow the one before: %+v", i, rb)
				}
				for _, m := range rb.Joined {
					joinedB = joinedB || isMember(m, "kc-offsets-member-b")
				}
				for _, m := range rb.Left {
					leftB = leftB || isMember(m, "kc-offsets-member-b")
				}
			}
			if !joinedB || !leftB {
				t.Errorf("member b joined: %v, left: %v", joinedB, leftB)
			}
			if !g.FromStream || g.ProtocolType != "consumer" || len(g.Members) != 0 || g.Generation != g.Rebalances[len(g.Rebalances)-1].Generation {
				t.Errorf("g1 ends empty (both members left): %+v", g.Membership)
			}
			first := g.Rebalances[0]
			if len(first.Joined) != 1 || !isMember(first.Joined[0], "kc-offsets-member-a") {
				t.Errorf("the first member: %+v", first.Joined)
			}

			s := groupOf(t, st, "kc-offsets-gs", r.last)
			var sawInstance bool
			for _, rb := range s.Rebalances {
				t.Logf("gs rebalance: generation %d (was %d), joined %v, left %v", rb.Generation, rb.PreviousGeneration, instances(rb.Joined), instances(rb.Left))
				for _, m := range rb.Joined {
					sawInstance = sawInstance || m.InstanceID == "kc-offsets-pod-a"
				}
			}
			t.Logf("gs: %d rebalances", len(s.Rebalances))
			if !sawInstance {
				t.Errorf("the static member's instance id was not read: %+v", s.Rebalances)
			}

			d := groupOf(t, st, "kc-offsets-gdel", r.last)
			if d.FromStream || len(d.Members) != 0 || d.Partitions != 0 || d.MembersUntracked || d.CommitsUntracked {
				t.Errorf("the deleted group: %+v", d)
			}

			n, ok := st.group("kc-offsets-g848", r.last)
			if strings.HasPrefix(r.version, "4.") {
				// state only: its offsets are read, its members are not in the records we read
				if !ok || n.FromStream || len(n.Rebalances) != 0 || n.CommitsTotal == 0 {
					t.Errorf("the group of the consumer protocol: %+v", n)
				}
			} else if ok {
				t.Errorf("a group of the consumer protocol on %s: %+v", r.version, n)
			}
		})
	}
}

// isMember says whether a member is one of the scenario's clients: the coordinator makes the member id
// of the classic protocol of the client id and a UUID.
func isMember(m Member, clientID string) bool { return strings.HasPrefix(m.ID, clientID+"-") }

func clients(ms []Member) []string {
	out := make([]string, len(ms))
	for i, m := range ms {
		out[i] = strings.TrimPrefix(m.ID, "kc-offsets-")
	}
	return out
}

func instances(ms []Member) []string {
	out := make([]string, len(ms))
	for i, m := range ms {
		out[i] = m.InstanceID + "/" + strings.TrimPrefix(m.ID, "kc-offsets-")
	}
	return out
}

// The same records written to a cluster and read by the stream, through the
// client: the view is the one the state gives when it is fed directly.
func TestTheRealRecordsGoThroughTheStreamToo(t *testing.T) {
	for _, path := range realFiles(t) {
		r := readRecorded(t, path)
		t.Run(r.version, func(t *testing.T) {
			want := r.play()
			f := newFakeCluster(t)
			s := f.start(Options{})
			ready(t, s)
			recs := make([]*kgo.Record, len(r.records))
			for i, rec := range r.records {
				recs[i] = &kgo.Record{Key: rec.Key, Value: rec.Value, Timestamp: rec.Timestamp}
			}
			f.write(recs...)
			eventually(t, "every record read", func() bool { return s.Status().Records == uint64(len(recs)) })

			got := s.Snapshot()
			exp := want.snapshot(time.Now())
			if len(got.Groups) != len(exp.Groups) {
				t.Fatalf("%d groups, want %d", len(got.Groups), len(exp.Groups))
			}
			for i, g := range exp.Groups {
				h := got.Groups[i]
				if h.Name != g.Name || h.CommitsTotal != g.CommitsTotal || h.Partitions != g.Partitions || h.Generation != g.Generation ||
					len(h.Rebalances) != len(g.Rebalances) || len(h.Members) != len(g.Members) {
					t.Errorf("%s: stream %+v, state %+v", g.Name, h, g)
				}
			}
			a, b := got.Status, exp.Status
			if a.Records != b.Records || a.Commits != b.Commits || fmt.Sprint(a.UnknownKeys) != fmt.Sprint(b.UnknownKeys) {
				t.Errorf("stream %+v, state %+v", a, b)
			}
		})
	}
}
