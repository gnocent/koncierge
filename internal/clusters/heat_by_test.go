package clusters

import (
	"fmt"
	"slices"
	"testing"
	"time"

	"koncierge/internal/collector"
	"koncierge/internal/series"
	"koncierge/internal/sim"
	"koncierge/internal/source"
	"koncierge/internal/store"
)

type lagByRowAnswer struct {
	Key        string     `json:"key"`
	ClientID   string     `json:"client_id"`
	Host       string     `json:"host"`
	Count      int        `json:"count"`
	Partitions int        `json:"partitions"`
	Late       int        `json:"late"`
	Lag        []*int64   `json:"lag"`
	Behind     []*int64   `json:"behind"`
	Produced   []*float64 `json:"produced"`
	Read       []*float64 `json:"read"`
	Lost       []*int64   `json:"lost"`
	Now        *int64     `json:"now"`
}

type lagByAnswer struct {
	Topic      string           `json:"topic"`
	By         string           `json:"by"`
	Hours      int              `json:"hours"`
	Partitions int              `json:"partitions"`
	Read       int              `json:"read"`
	Measured   int              `json:"measured"`
	Complete   bool             `json:"complete"`
	Rows       []lagByRowAnswer `json:"rows"`
	Rest       *lagByRowAnswer  `json:"rest"`
}

// ranked makes a partition of two columns, lag and age by column (noCell for none).
func ranked(id int32, age int64, lag, behind [2]int64) heatRanked {
	return heatRanked{topic: "t", id: id, age: age, cells: lag[:], behind: behind[:]}
}

func holder(h map[int32]string) func(*heatRanked) LagByRow {
	return func(p *heatRanked) LagByRow { return LagByRow{Key: h[p.id]} }
}

func said(p *int64) int64 {
	if p == nil {
		return noCell
	}
	return *p
}

// The lag of a row is a sum, its age the worst of its partitions; a column that no partition measures is null.
func TestGridByFoldSumsLagAndKeepsTheWorstAge(t *testing.T) {
	parts := []heatRanked{
		ranked(0, 60, [2]int64{10, noCell}, [2]int64{600, noCell}),
		ranked(1, 59, [2]int64{5, noCell}, [2]int64{10, noCell}),
		ranked(2, noCell, [2]int64{noCell, noCell}, [2]int64{noCell, noCell}),
		ranked(3, 0, [2]int64{1, 2}, [2]int64{0, 0}),
	}
	rows, rest := foldLagBy(parts, holder(map[int32]string{0: "a", 1: "a", 2: "a"}), 2, 10)
	if rest != nil || len(rows) != 2 || rows[0].Key != "a" || rows[1].Key != "" {
		t.Fatalf("rows: %+v %+v", rows, rest)
	}
	a := rows[0]
	if a.Partitions != 3 || a.Late != 1 || said(a.Lag[0]) != 15 || a.Lag[1] != nil || said(a.Behind[0]) != 600 || a.Behind[1] != nil {
		t.Errorf("the member: %+v", a)
	}
	// The partition that nothing holds has its own row.
	if rows[1].Partitions != 1 || said(rows[1].Lag[1]) != 2 {
		t.Errorf("held by nobody: %+v", rows[1])
	}
}

// The lost messages of a column are those between the position and the start of the log, never more than the lag; a
// column where the start is not measured says nothing, and a row sums those that do.
func TestGridByLost(t *testing.T) {
	// Two columns of a minute: the start passes the position, then the group reads past it again.
	start, end := block(600, 50, 150), block(600, 200, 200)
	commit := block(600, 100, 100)
	got := lostCellsIn(start, end, commit, 600, 720, 60, 3)
	if !slices.Equal(got, []int64{0, 50, noCell}) {
		t.Errorf("lost by column: %v", got)
	}
	if got := lostCellsIn(block(600, 900), block(600, 200), commit, 600, 660, 60, 1); got[0] != 100 {
		t.Errorf("never more than the lag: %d", got[0])
	}
	a, b := ranked(0, 0, [2]int64{100, 100}, [2]int64{0, 0}), ranked(1, 0, [2]int64{100, 100}, [2]int64{0, 0})
	c := ranked(2, 0, [2]int64{100, 100}, [2]int64{0, 0})
	a.lost, b.lost = []int64{0, 50}, []int64{noCell, 20}
	rows, _ := foldLagBy([]heatRanked{a, b, c}, holder(nil), 2, 10)
	if said(rows[0].Lost[0]) != 0 || said(rows[0].Lost[1]) != 70 {
		t.Errorf("the lost of the row: %v %v", said(rows[0].Lost[0]), said(rows[0].Lost[1]))
	}
	rows, _ = foldLagBy([]heatRanked{c}, holder(nil), 2, 10)
	if rows[0].Lost != nil {
		t.Errorf("no start measured, no lost: %v", rows[0].Lost)
	}
}

// Past the limit the least late rows fold into one; the row of nobody never does.
func TestGridByFoldsPastTheLimit(t *testing.T) {
	var parts []heatRanked
	holders := map[int32]string{}
	for i := range int32(5) {
		parts = append(parts, ranked(i, 100, [2]int64{int64(100 - i), 0}, [2]int64{int64(i), 0}))
		holders[i] = fmt.Sprint("m", i)
	}
	delete(holders, 4)
	rows, rest := foldLagBy(parts, holder(holders), 2, 3)
	var keys []string
	for _, r := range rows {
		keys = append(keys, r.Key)
	}
	if !slices.Equal(keys, []string{"m0", "m1", ""}) || rest == nil || rest.Count != 2 {
		t.Fatalf("rows %q, rest %+v", keys, rest)
	}
	if rest.Partitions != 2 || rest.Late != 2 || said(rest.Lag[0]) != 98+97 || said(rest.Behind[0]) != 3 {
		t.Errorf("the folded row: %+v", rest)
	}
}

// The sum of the rows by member, machine and topic is the sum of the rows of the partitions.
func TestLagGridByRouteSumsThePartitions(t *testing.T) {
	r := newRig(t)
	if err := r.sim.CreateTopic(sim.TopicSpec{Name: "wide", Partitions: 12, RF: 3, RateMsgsPerSec: 600}); err != nil {
		t.Fatal(err)
	}
	if err := r.sim.CreateGroup(sim.GroupSpec{Name: "wide-reader", Topics: []string{"wide"}, Members: 4, Hosts: 2, Behaviour: sim.Growing, RateMsgsPerSec: 300, Lag: 100}); err != nil {
		t.Fatal(err)
	}
	r.run(4 * 40)
	base := "/api/v1/clusters/demo/groups/wide-reader/lag-grid"
	var plain lagGridAnswer
	if status := r.get(base+"?topic=wide&rates=1", &plain); status != 200 {
		t.Fatalf("status %d", status)
	}
	var want int64
	for _, row := range plain.Rows {
		want += said(row.Cells[71])
	}
	for by, n := range map[string]int{"member": 4, "host": 2, "topic": 1} {
		var out lagByAnswer
		if status := r.get(base+"?by="+by, &out); status != 200 {
			t.Fatalf("%s: status %d", by, status)
		}
		if out.By != by || out.Topic != "" || out.Hours != 72 || out.Partitions != 12 || out.Read != 12 || out.Measured != 12 || !out.Complete || len(out.Rows) != n || out.Rest != nil {
			t.Fatalf("%s: %+v", by, out)
		}
		var sum int64
		parts := 0
		for _, row := range out.Rows {
			sum, parts = sum+said(row.Lag[71]), parts+row.Partitions
			if row.Lag[0] != nil || row.Behind[0] != nil || row.Produced[71] == nil || row.Read[71] == nil || row.Now == nil || row.Late != row.Partitions {
				t.Errorf("%s: %+v", by, row)
			}
			if by == "member" && (row.ClientID == "" || row.Host == "") {
				t.Errorf("a member says who it is: %+v", row)
			}
		}
		if sum != want || parts != 12 {
			t.Errorf("%s: %d messages of %d partitions, want %d of 12", by, sum, parts, want)
		}
	}
	for path, status := range map[string]int{"?by=rack": 400, "?by=member&topic=nothing": 404, "?by=member&topic=wide": 200} {
		if got := r.get(base+path, nil); got != status {
			t.Errorf("%s: %d, want %d", path, got, status)
		}
	}
}

// lost=1 adds what the retention took to the rows of the partitions and to those by=; 0 when it took nothing.
func TestLagGridByRouteSaysLostOnlyWhenAsked(t *testing.T) {
	r := newRig(t)
	r.run(4 * 20)
	base := "/api/v1/clusters/demo/groups/clickstream-agg/lag-grid?topic=clickstream"
	for _, by := range []string{"", "&by=member"} {
		for _, asked := range []bool{false, true} {
			var out lagByAnswer
			path := base + by
			if asked {
				path += "&lost=1"
			}
			if status := r.get(path, &out); status != 200 || len(out.Rows) == 0 {
				t.Fatalf("%s: status %d, %d rows", path, status, len(out.Rows))
			}
			for _, row := range out.Rows {
				if !asked && row.Lost != nil {
					t.Errorf("%s: not asked: %v", path, row.Lost)
				}
				if asked && (len(row.Lost) != 72 || said(row.Lost[71]) != 0 || row.Lost[0] != nil) {
					t.Errorf("%s: nothing lost is 0, an hour not collected null: %d values", path, len(row.Lost))
				}
			}
		}
	}
}

// A group without members holds nothing: its partitions are in the row of nobody. Past the cap the answer says so.
func TestLagGridByRouteOfNobodyAndPastTheCap(t *testing.T) {
	old := heatMaxRead
	heatMaxRead = 10
	t.Cleanup(func() { heatMaxRead = old })
	r := newRig(t)
	if err := r.sim.CreateTopic(sim.TopicSpec{Name: "wide", Partitions: 12, RF: 3, RateMsgsPerSec: 600}); err != nil {
		t.Fatal(err)
	}
	if err := r.sim.CreateGroup(sim.GroupSpec{Name: "gone", Topics: []string{"wide"}, Behaviour: sim.Stopped, Lag: 100}); err != nil {
		t.Fatal(err)
	}
	r.run(4 * 20)
	var out lagByAnswer
	if status := r.get("/api/v1/clusters/demo/groups/gone/lag-grid?by=member", &out); status != 200 {
		t.Fatalf("status %d", status)
	}
	if out.Partitions != 12 || out.Read != 10 || out.Complete || len(out.Rows) != 1 || out.Rows[0].Key != "" || out.Rows[0].Partitions != 12 {
		t.Errorf("12 held by nobody, 10 read: %+v", out)
	}
}

// What a group of 2,000 partitions costs by member, 24 h of series at 1 min stored, in 96 columns.
func TestLagGridByAtScale(t *testing.T) {
	if testing.Short() {
		t.Skip("fills 24 h of 2,000 partitions")
	}
	r := newRig(t)
	if err := r.sim.CreateTopic(sim.TopicSpec{Name: "big", Partitions: 2000, RF: 3, RateMsgsPerSec: 2000}); err != nil {
		t.Fatal(err)
	}
	if err := r.sim.CreateGroup(sim.GroupSpec{Name: "big-reader", Topics: []string{"big"}, Members: 50}); err != nil {
		t.Fatal(err)
	}
	r.run(2)
	now := r.clk.Now().Unix()
	kinds := []string{collector.KindEnd, collector.KindCommit, collector.KindStart}
	bufs := []*series.Buffer{series.NewBuffer(collector.StepCoarse, 3600), series.NewBuffer(collector.StepCoarse, 3600), series.NewBuffer(collector.StepCoarse, 3600)}
	put := func(kind string, keyed []series.Keyed) {
		blocks := make([]store.SeriesBlock, 0, len(keyed))
		for _, k := range keyed {
			blocks = append(blocks, store.SeriesBlock{Key: k.Key, Start: k.Start, Step: collector.StepCoarse, Data: k.Data})
		}
		if err := r.c.hist.PutSeries(r.ctx, kind, blocks); err != nil {
			t.Fatal(err)
		}
	}
	for ts := now - 24*3600; ts < now; ts += 60 {
		for p := range int32(2000) {
			e := (ts - now + 24*3600) * int64(1+p%7)
			bufs[0].Add(source.PartitionKey("big", p), ts, e)
			bufs[1].Add(source.CommitKey("big-reader", "big", p), ts, e-int64(p%50)*int64(1+ts%97))
			bufs[2].Add(source.PartitionKey("big", p), ts, e/10)
		}
		if ts%3600 == 0 {
			for i, kind := range kinds {
				put(kind, bufs[i].Finished())
			}
		}
	}
	for i, kind := range kinds {
		put(kind, append(bufs[i].Finished(), bufs[i].Dirty()...))
	}
	base := fmt.Sprintf("/api/v1/clusters/demo/groups/big-reader/lag-grid?from=%d&to=%d&cols=96", (now-24*3600)*1000, now*1000)
	for _, query := range []string{"&by=member", "&by=member&lost=1"} {
		var out lagByAnswer
		start := time.Now()
		status := r.get(base+query, &out)
		t.Logf("2,000 partitions x 96 columns%s: %v", query, time.Since(start).Round(time.Millisecond))
		if status != 200 || out.Measured != 2000 || !out.Complete || len(out.Rows) != 50 {
			t.Errorf("%d: %d measured, %d rows", status, out.Measured, len(out.Rows))
		}
	}
}

type lagFamilyRow struct {
	lagByRowAnswer
	Topics *int `json:"topics"`
}

type lagFamilyAnswer struct {
	By   string         `json:"by"`
	Rows []lagFamilyRow `json:"rows"`
	Rest *lagFamilyRow  `json:"rest"`
}

// by=family adds up the topics of a family, as the rules of the cluster name them, and says how many topics that is.
func TestLagGridByRouteSumsTheFamilies(t *testing.T) {
	for name, tc := range map[string]struct {
		yaml   string
		family map[string][]string
	}{
		"by the first segments": {"", map[string][]string{"orders.eu": {"orders.eu.a", "orders.eu.b"}, "billing.x": {"billing.x.c"}}},
		"by a rule": {"    families:\n      rules:\n        - match: '\\.(a|c)$'\n          name: odd\n",
			map[string][]string{"odd": {"orders.eu.a", "billing.x.c"}, "orders.eu": {"orders.eu.b"}}},
	} {
		t.Run(name, func(t *testing.T) {
			r := rigWith(t, "clusters:\n  - id: demo\n    name: Demo\n    sim: small\n"+tc.yaml)
			topics := []string{"orders.eu.a", "orders.eu.b", "billing.x.c"}
			for i, topic := range topics {
				if err := r.sim.CreateTopic(sim.TopicSpec{Name: topic, Partitions: 2 + i, RF: 3, RateMsgsPerSec: 100 * float64(i+1)}); err != nil {
					t.Fatal(err)
				}
			}
			if err := r.sim.CreateGroup(sim.GroupSpec{Name: "several", Topics: topics, Members: 2, Behaviour: sim.Growing, RateMsgsPerSec: 100, Lag: 100}); err != nil {
				t.Fatal(err)
			}
			r.run(4 * 40)
			base := "/api/v1/clusters/demo/groups/several/lag-grid"
			var byTopic, out lagFamilyAnswer
			if status := r.get(base+"?by=topic", &byTopic); status != 200 || len(byTopic.Rows) != 3 {
				t.Fatalf("by topic: status %d, %+v", status, byTopic)
			}
			if status := r.get(base+"?by=family", &out); status != 200 {
				t.Fatalf("status %d", status)
			}
			if out.By != "family" || len(out.Rows) != len(tc.family) || out.Rest != nil {
				t.Fatalf("%+v", out)
			}
			of := map[string]lagFamilyRow{}
			for _, row := range byTopic.Rows {
				if row.Topics != nil {
					t.Errorf("topics is of by=family only: %+v", row)
				}
				of[row.Key] = row
			}
			for _, row := range out.Rows {
				members := tc.family[row.Key]
				var lag, behind int64
				partitions := 0
				for _, topic := range members {
					lag, behind = lag+said(of[topic].Lag[71]), max(behind, said(of[topic].Behind[71]))
					partitions += of[topic].Partitions
				}
				if row.Topics == nil || *row.Topics != len(members) || row.Partitions != partitions || said(row.Lag[71]) != lag || said(row.Behind[71]) != behind {
					t.Errorf("%s: %+v, want %d topics, %d partitions, lag %d, behind %d", row.Key, row, len(members), partitions, lag, behind)
				}
			}
			var one lagFamilyAnswer
			if status := r.get(base+"?by=family&topic=orders.eu.b", &one); status != 200 || len(one.Rows) != 1 || one.Rows[0].Topics == nil || *one.Rows[0].Topics != 1 {
				t.Errorf("one topic: status %d, %+v", status, one)
			}
			if got := r.get(base+"?by=famille", nil); got != 400 {
				t.Errorf("unknown axis: %d", got)
			}
		})
	}
}

// The families past the limit fold into rest, which counts their topics.
func TestLagGridByRouteCountsTheTopicsOfTheFoldedFamilies(t *testing.T) {
	r := newRig(t)
	var topics []string
	for i := range gridMaxKeys + 2 {
		for _, leaf := range []string{"a", "b"} {
			topic := fmt.Sprintf("f.%03d.%s", i, leaf)
			if err := r.sim.CreateTopic(sim.TopicSpec{Name: topic, Partitions: 1, RF: 1}); err != nil {
				t.Fatal(err)
			}
			topics = append(topics, topic)
		}
	}
	if err := r.sim.CreateGroup(sim.GroupSpec{Name: "many", Topics: topics, Members: 1}); err != nil {
		t.Fatal(err)
	}
	r.run(2)
	var out lagFamilyAnswer
	if status := r.get("/api/v1/clusters/demo/groups/many/lag-grid?by=family", &out); status != 200 {
		t.Fatalf("status %d", status)
	}
	if len(out.Rows) != gridMaxKeys || out.Rest == nil || out.Rest.Count != 2 || out.Rest.Topics == nil || *out.Rest.Topics != 4 {
		t.Fatalf("%d rows, rest %+v", len(out.Rows), out.Rest)
	}
}
