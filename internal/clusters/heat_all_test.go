package clusters

import (
	"fmt"
	"reflect"
	"slices"
	"strings"
	"testing"

	"koncierge/internal/config"
	"koncierge/internal/model"
	"koncierge/internal/sim"
)

type lagLineRow struct {
	lagByRowAnswer
	Last   string `json:"last"`
	Topics int    `json:"topics"`
}

type lagAllAnswer struct {
	By         string         `json:"by"`
	Topic      string         `json:"topic"`
	Partitions int            `json:"partitions"`
	Topics     int            `json:"topics"`
	Read       int            `json:"read"`
	Measured   int            `json:"measured"`
	Complete   bool           `json:"complete"`
	Total      lagByRowAnswer `json:"total"`
	Hosts      lagAllAxis     `json:"hosts"`
	Members    lagAllAxis     `json:"members"`
	Lines      struct {
		By   string       `json:"by"`
		Rows []lagLineRow `json:"rows"`
	} `json:"lines"`
}

type lagAllAxis struct {
	Rows []lagByRowAnswer `json:"rows"`
	Rest *lagByRowAnswer  `json:"rest"`
}

// allRig is a consumer group "several" of three topics of two families, on two machines.
func allRig(t *testing.T) *rig {
	t.Helper()
	r := newRig(t)
	topics := []string{"orders.eu.a", "orders.eu.b", "billing.x.c"}
	for i, topic := range topics {
		if err := r.sim.CreateTopic(sim.TopicSpec{Name: topic, Partitions: 4 + i, RF: 3, RateMsgsPerSec: 100 * float64(i+1)}); err != nil {
			t.Fatal(err)
		}
	}
	if err := r.sim.CreateGroup(sim.GroupSpec{Name: "several", Topics: topics, Members: 3, Hosts: 2, Behaviour: sim.Growing, RateMsgsPerSec: 100, Lag: 100}); err != nil {
		t.Fatal(err)
	}
	r.run(4 * 20)
	return r
}

const severalGrid = "/api/v1/clusters/demo/groups/several/lag-grid"

// columnSum adds, column by column, the lag of the rows.
func columnSum(rows []lagByRowAnswer, col int) (sum int64) {
	for _, row := range rows {
		if row.Lag[col] != nil {
			sum += *row.Lag[col]
		}
	}
	return sum
}

func plainRows(lines []lagLineRow) []lagByRowAnswer {
	out := []lagByRowAnswer{}
	for _, l := range lines {
		out = append(out, l.lagByRowAnswer)
	}
	return out
}

// by=all gives the three axes of one reading: the machines and the members are those of by=host and by=member, and the
// lines add up to the total.
func TestLagGridByAllGivesTheThreeAxes(t *testing.T) {
	r := allRig(t)
	var all lagAllAnswer
	if status := r.get(severalGrid+"?by=all&lost=1", &all); status != 200 {
		t.Fatalf("status %d", status)
	}
	for by, axis := range map[string]lagAllAxis{"host": all.Hosts, "member": all.Members} {
		var one lagByAnswer
		if status := r.get(severalGrid+"?lost=1&by="+by, &one); status != 200 {
			t.Fatalf("%s: status %d", by, status)
		}
		if len(axis.Rows) == 0 || !reflect.DeepEqual(axis.Rows, one.Rows) || !reflect.DeepEqual(axis.Rest, one.Rest) {
			t.Errorf("%s: %+v, want %+v", by, axis, one)
		}
	}
	if all.By != "all" || all.Partitions != 15 || all.Topics != 3 || all.Read != 15 || !all.Complete || all.Measured != 15 {
		t.Errorf("head: %+v", all)
	}
	last := len(all.Total.Lag) - 1
	if all.Total.Partitions != 15 || said(all.Total.Lag[last]) <= 0 || said(all.Total.Lag[last]) != columnSum(plainRows(all.Lines.Rows), last) {
		t.Errorf("total %+v, lines %+v", all.Total, all.Lines)
	}
	if all.Lines.By != "topic" || len(all.Lines.Rows) != 3 || all.Lines.Rows[0].Topics != 0 {
		t.Errorf("three topics, one line a topic: %+v", all.Lines)
	}
	var one lagAllAnswer
	if status := r.get(severalGrid+"?by=all&topic=orders.eu.b", &one); status != 200 || one.Topics != 1 || one.Lines.By != "partition" || len(one.Lines.Rows) != 5 {
		t.Errorf("one topic: status %d, %+v", status, one)
	}
	var folded lagAllAnswer
	if status := r.get(severalGrid+"?by=all&topic=billing.x.c&lines=10", &folded); status != 200 || len(folded.Lines.Rows) != 6 {
		t.Errorf("six partitions under the limit: status %d, %+v", status, folded.Lines)
	}
	past := fmt.Sprintf("?by=all&at=%d", r.clk.Now().Add(-5*60e9).UnixMilli())
	var then lagAllAnswer
	if status := r.get(severalGrid+past, &then); status != 200 || then.Partitions != 15 || then.Measured != 15 {
		t.Errorf("a past date: status %d, %+v", status, then)
	}
	for _, bad := range []string{"?by=member&lines=20", "?topic=orders.eu.a&lines=20", "?by=all&lines=9", "?by=all&lines=201", "?by=all&lines=x"} {
		if status := r.get(severalGrid+bad, nil); status != 400 {
			t.Errorf("%s: %d", bad, status)
		}
	}
}

// line=partition gives lines of partitions across the topics, the late ones first, lines at most and none folded.
func TestLagGridByAllLinesOfPartitions(t *testing.T) {
	r := allRig(t)
	var all struct {
		Lines LagLines `json:"lines"`
	}
	if status := r.get(severalGrid+"?by=all&line=partition&lines=10", &all); status != 200 || all.Lines.By != "partition" || len(all.Lines.Rows) == 0 || len(all.Lines.Rows) > 10 {
		t.Fatalf("status %d, lines %+v", status, all.Lines)
	}
	calm := false
	for _, l := range all.Lines.Rows {
		if !strings.Contains(l.Key, "/") || l.Count != 0 || l.Partitions != 1 {
			t.Fatalf("line %+v", l)
		}
		if l.Late > 0 && calm {
			t.Fatalf("a late line after one up to date: %s", l.Key)
		}
		calm = calm || l.Late == 0
	}
	for _, bad := range []string{"?by=member&line=partition", "?by=all&line=topic"} {
		if status := r.get(severalGrid+bad, nil); status != 400 {
			t.Fatalf("%s: status %d", bad, status)
		}
	}
}

// by=all has its own ceiling: past it the partitions are counted and not measured.
func TestLagGridByAllStopsReadingAtItsCeiling(t *testing.T) {
	r := allRig(t)
	defer func(n int) { crowdMaxRead = n }(crowdMaxRead)
	crowdMaxRead = 10
	var all lagAllAnswer
	if status := r.get(severalGrid+"?by=all", &all); status != 200 {
		t.Fatalf("status %d", status)
	}
	if all.Partitions != 15 || all.Read != 10 || all.Measured != 10 || all.Complete || all.Total.Partitions != 15 {
		t.Errorf("15 held, 10 read: %+v", all)
	}
	var one lagByAnswer
	if status := r.get(severalGrid+"?by=member", &one); status != 200 || one.Read != 15 {
		t.Errorf("the other axes keep their ceiling: status %d, %+v", status, one)
	}
}

// made is a partition of one column with its lag now, its age and what was produced.
func made(topic string, id int32, now, age int64, produced float64) heatRanked {
	return heatRanked{topic: topic, id: id, age: age, cells: []int64{now}, behind: []int64{age}, now: &now, produced: []*float64{&produced}, read: []*float64{nil}}
}

func lineKeys(lines []LagLine) (keys []string) {
	for _, l := range lines {
		keys = append(keys, l.Key)
	}
	return keys
}

// A line is a partition of a single topic, a topic among few or of one family, else a family.
func TestGridLinesGrain(t *testing.T) {
	families := model.NewFamilies(config.Families{})
	topics := func(n int, name string) (parts []heatRanked) {
		for i := range n {
			parts = append(parts, made(fmt.Sprintf(name, i), 0, 0, 0, 1))
		}
		return parts
	}
	for name, tc := range map[string]struct {
		parts []heatRanked
		by    string
		rows  int
	}{
		"one topic":              {[]heatRanked{made("t", 0, 0, 0, 1), made("t", 1, 0, 0, 1)}, "partition", 2},
		"eight topics":           {topics(8, "f%d.a.b"), "topic", 8},
		"nine of one family":     {topics(9, "a.b.%d"), "topic", 9},
		"nine of nine families":  {topics(9, "f%d.a.b"), "family", 9},
		"nothing kept by filter": {nil, "topic", 0},
	} {
		by, rows := lagLines(tc.parts, families, 1, 40, false)
		if by != tc.by || len(rows) != tc.rows {
			t.Errorf("%s: %s, %d rows", name, by, len(rows))
		}
		if len(rows) > 0 && (by == "family") != (rows[0].Topics == 1) {
			t.Errorf("%s: topics is of a family: %+v", name, rows[0])
		}
	}
}

// The late lines come first, the most messages now first; then the most produced; then by name or number.
func TestGridLinesOrder(t *testing.T) {
	parts := []heatRanked{
		made("t", 10, 0, 0, 5), made("t", 2, 0, 0, 5), made("t", 3, 900, 0, 9),
		made("t", 4, 10, 60, 1), made("t", 5, 50, 60, 1),
	}
	_, rows := lagLines(parts, model.NewFamilies(config.Families{}), 1, 40, false)
	if got := lineKeys(rows); !slices.Equal(got, []string{"5", "4", "3", "2", "10"}) {
		t.Errorf("order: %v", got)
	}
}

// Past the limit the 8 first lines keep their own, the others fold in neighbours of the same size; none is lost.
func TestGridLinesFold(t *testing.T) {
	var parts []heatRanked
	for i := range int32(25) {
		parts = append(parts, made("t", i, int64(100-i), 60, 1))
	}
	_, rows := lagLines(parts, model.NewFamilies(config.Families{}), 1, 12, false)
	if len(rows) != 12 || rows[7].Key != "7" || rows[7].Count != 0 || rows[7].Last != "" {
		t.Fatalf("%d rows: %+v", len(rows), rows)
	}
	if f := rows[8]; f.Key != "8" || f.Last != "12" || f.Count != 5 || f.Partitions != 5 || f.Late != 5 || said(f.Lag[0]) != 92+91+90+89+88 || said(f.Behind[0]) != 60 {
		t.Errorf("folded: %+v", f)
	}
	if f := rows[11]; f.Key != "23" || f.Last != "24" || f.Count != 2 {
		t.Errorf("the last is shorter: %+v", f)
	}
	var partitions int
	for _, row := range rows {
		partitions += row.Partitions
	}
	if partitions != 25 {
		t.Errorf("%d partitions", partitions)
	}
}
