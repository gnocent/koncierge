package clusters

import (
	"fmt"
	"net/http/httptest"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"koncierge/internal/config"
	"koncierge/internal/diag"
	"koncierge/internal/source"
)

func boardRig(t *testing.T, preset string) *rig {
	t.Helper()
	r := rigWith(t, "clusters:\n  - id: demo\n    name: Demo\n    sim: "+preset+"\n    collect: {consumer_offsets: true}\n")
	r.run(48)
	return r
}

func (r *rig) board(t *testing.T, query string) boardOut {
	t.Helper()
	var b boardOut
	if s := r.get("/api/v1/clusters/demo/consumers/board"+query, &b); s != 200 {
		t.Fatalf("board%s: %d", query, s)
	}
	return b
}

func TestGroupsBoardOrdersTheLateFirst(t *testing.T) {
	r := boardRig(t, "verdicts")
	b := r.board(t, "")
	list, _ := r.groupList(t, "")
	by := byGroupName(list)
	if len(b.Rows) != len(list.Items) || b.Total != len(b.Rows) {
		t.Fatalf("%d rows, total %d, %d groups in the list", len(b.Rows), b.Total, len(list.Items))
	}
	for i := range b.Rows {
		row, o := &b.Rows[i], by[b.Rows[i].Name]
		if row.Verdict != verdictName(&o) || row.Topics != len(o.Topics) || orZero(row.Lag) != orZero(o.Lag) {
			t.Errorf("%s: %+v differs from the list", row.Name, row)
		}
		if !row.late() && len(row.TopicsByLag) > 0 {
			t.Errorf("%s is not late and names its topics", row.Name)
		}
		if i == 0 {
			continue
		}
		prev := &b.Rows[i-1]
		switch {
		case row.rank() < prev.rank():
			t.Errorf("%s (rank %d) after %s (rank %d)", row.Name, row.rank(), prev.Name, prev.rank())
		case row.rank() == 0 && prev.rank() == 0 && row.Behind.Age() > prev.Behind.Age():
			t.Errorf("%s is older than %s, and after it", row.Name, prev.Name)
		case row.rank() == prev.rank() && row.rank() > 0 && orZero(row.Read) > orZero(prev.Read):
			t.Errorf("%s reads more than %s, and after it", row.Name, prev.Name)
		}
	}
	if len(b.Rows) == 0 || !b.Rows[0].late() || len(b.Rows[0].TopicsByLag) == 0 {
		t.Fatalf("no late group at the head: %+v", b.Rows)
	}
}

func TestGroupsBoardSummaryIgnoresTheFilters(t *testing.T) {
	r := boardRig(t, "verdicts")
	whole := r.board(t, "")
	s := whole.Summary
	late, retention := 0, 0
	for _, row := range whole.Rows {
		if row.late() {
			late++
		}
		if row.Verdict == diag.VerdictRetention {
			retention++
		}
	}
	if s.Total != len(whole.Rows) || s.Late != late || late == 0 || s.Retention != retention || s.Level == "" || s.Lag == nil || s.Most == nil || s.Read == nil || s.Produced == nil {
		t.Errorf("summary %+v, %d late, %d retention", s, late, retention)
	}
	if s.Oldest == nil || s.Oldest.Name != whole.Rows[0].Name || s.Oldest.Age != whole.Rows[0].Behind.Age() || s.Trouble == 0 || s.Stopped == 0 || s.Trouble < s.Stopped {
		t.Errorf("oldest %+v, %d in trouble, %d stopped", s.Oldest, s.Trouble, s.Stopped)
	}
	want := fmt.Sprintf("%+v %d %d %+v %v %v", s.NoMember, s.Late, s.Total, *s.Most, *s.Lag, s.Level)
	for _, q := range []string{"?q=nothing-matches", "?q=" + whole.Rows[len(whole.Rows)-1].Name} {
		b := r.board(t, q)
		got := b.Summary
		if said := fmt.Sprintf("%+v %d %d %+v %v %v", got.NoMember, got.Late, got.Total, *got.Most, *got.Lag, got.Level); said != want {
			t.Errorf("%s: summary %s, want %s", q, said, want)
		}
		if len(b.Rows) >= len(whole.Rows) || b.Total != len(b.Rows) {
			t.Errorf("%s: %d rows, total %d", q, len(b.Rows), b.Total)
		}
	}
}

func TestGroupsBoardManualIsNotWithoutMember(t *testing.T) {
	r := boardRig(t, "manual")
	b := r.board(t, "")
	manual, bare := []string{}, []string{}
	for _, row := range b.Rows {
		switch {
		case row.Members == nil || *row.Members > 0:
		case row.Coordination == diag.CoordManual:
			manual = append(manual, row.Name)
		default:
			bare = append(bare, row.Name)
		}
	}
	got := b.Summary.NoMember
	if len(manual) == 0 || got.Count != len(bare) || slices.Contains(manual, got.Name) {
		t.Errorf("no member: %+v; manual %v, without member %v", got, manual, bare)
	}
}

func TestGroupsBoardMemo(t *testing.T) {
	r := boardRig(t, "verdicts")
	a := r.board(t, "")
	if n := len(r.c.topoMemo.entries); n != 3 { // the answer, the rows without a filter and the axes
		t.Fatalf("entries: %d", n)
	}
	r.clk.Advance(time.Second)
	if b := r.board(t, ""); len(b.Rows) != len(a.Rows) || b.Now <= a.Now {
		t.Errorf("from the memo: %d/%d rows, now %d then %d", len(b.Rows), len(a.Rows), a.Now, b.Now)
	}
	r.board(t, "?q=a")
	if n := len(r.c.topoMemo.entries); n != 4 {
		t.Errorf("a set of filters of its own: %d entries", n)
	}
	r.run(2)
	r.board(t, "?q=a")
	if n := len(r.c.topoMemo.entries); n != 3 {
		t.Errorf("after a new reading: %d entries", n)
	}
	r.board(t, fmt.Sprintf("?at=%d", r.clk.Now().Add(-2*time.Minute).UnixMilli()))
	if n := len(r.c.topoMemo.entries); n != 3 {
		t.Errorf("a view at a date is not kept: %d entries", n)
	}
}

func TestGroupsBoardCells(t *testing.T) {
	r := boardRig(t, "large")
	to := r.clk.Now().UnixMilli()
	window := fmt.Sprintf("&cols=12&from=%d&to=%d", to-3_600_000, to)
	cells := func(query string) boardCellsOut {
		var b boardCellsOut
		if s := r.get("/api/v1/clusters/demo/consumers/board"+query, &b); s != 200 {
			t.Fatalf("board%s: %d", query, s)
		}
		return b
	}
	measured := func(values []*float64) (sum float64, n int) {
		for _, v := range values {
			if v != nil {
				sum, n = sum+*v, n+1
			}
		}
		return sum, n
	}
	rows := r.board(t, "?q=billing")
	kept := len(r.c.topoMemo.entries)
	many := cells("?q=billing&by=size" + window)
	if len(r.c.topoMemo.entries) != kept {
		t.Errorf("cells are not kept: %d entries then %d", kept, len(r.c.topoMemo.entries))
	}
	if len(rows.Rows) <= boardReadMax || len(many.Cells) != len(rows.Rows) || many.Total != len(many.Cells) || many.Cols != 12 || many.From != (to-3_600_000)/1000 || many.Step != 300 {
		t.Fatalf("%d rows; %d cells, total %d, cols %d, from %d, step %v", len(rows.Rows), len(many.Cells), many.Total, many.Cols, many.From, many.Step)
	}
	for i, got := range many.Cells {
		if got.Name != rows.Rows[i].Name || len(got.Behind) != 12 || got.Behind[0] != nil {
			t.Fatalf("cells %d: %s of %d columns, row %s", i, got.Name, len(got.Behind), rows.Rows[i].Name)
		}
		if (i < boardLagCells) != (got.Lag != nil) || got.Read != nil {
			t.Fatalf("cells %d: lag %v read %v", i, got.Lag, got.Read)
		}
	}
	late := many.Cells[0]
	if _, n := measured(late.Behind); n == 0 {
		t.Errorf("%s is late and has no age: %v", late.Name, late.Behind)
	}
	if _, n := measured(late.Lag); n == 0 {
		t.Errorf("%s is late and has no lag", late.Name)
	}

	const few = "?q=billing.audit-app-008"
	read := 0.0
	for _, got := range cells(few + "&by=size" + window).Cells {
		sum, _ := measured(got.Read)
		read += sum
		if len(got.Read) != 12 {
			t.Errorf("%s: read %v", got.Name, got.Read)
		}
	}
	if read <= 0 {
		t.Error("nothing is read")
	}
	for _, got := range cells(few + window).Cells {
		if got.Read != nil {
			t.Errorf("%s: read without by=size", got.Name)
		}
	}
	if s := r.get("/api/v1/clusters/demo/consumers/board?cols=0", nil); s != 400 {
		t.Errorf("cols=0: %d", s)
	}
}

func TestGroupsBoardAxesAtADate(t *testing.T) {
	r := boardRig(t, "verdicts")
	live := r.board(t, "")
	a := live.Axes
	if a.Topic.Late == 0 || a.Host.Late == 0 || a.Broker.Late == 0 || a.Host.ByTopic || a.Host.Total < a.Host.Late {
		t.Fatalf("live: %+v", a)
	}
	named := 0
	for _, row := range live.Rows {
		if len(row.LateHosts) > 0 {
			named++
			if !row.late() || len(row.LateHosts) > lateHostsMax {
				t.Errorf("%s: late hosts %v", row.Name, row.LateHosts)
			}
		}
	}
	if named == 0 {
		t.Error("no late machine is named")
	}
	// The filters change the rows, not the axes; a row keeps its machines.
	if one := r.board(t, "?q="+live.Rows[0].Name); one.Axes != a || !slices.Equal(hostNames(one.Rows[0]), hostNames(live.Rows[0])) {
		t.Errorf("filtered: %+v %v, want %+v %v", one.Axes, hostNames(one.Rows[0]), a, hostNames(live.Rows[0]))
	}
	past := r.board(t, fmt.Sprintf("?at=%d", r.clk.Now().Add(-2*time.Minute).UnixMilli()))
	p := past.Axes
	if p.Topic.Late == 0 || p.Topic.ByTopic || !p.Host.ByTopic || !p.Subnet.ByTopic || !p.Broker.ByTopic || p.Host.Late == 0 || p.Broker.Late == 0 {
		t.Errorf("at a date: %+v", p)
	}
	for _, row := range past.Rows {
		if len(row.LateHosts) > 0 {
			t.Errorf("%s: late hosts at a date", row.Name)
		}
	}
}

func hostNames(row boardRow) []string {
	out := []string{}
	for _, h := range row.LateHosts {
		out = append(out, h.Host)
	}
	return out
}

// The values of an axis at the scale of the preset large: cold reported, from the memo under 500 ms.
func TestGroupsBoardLarge(t *testing.T) {
	if testing.Short() {
		t.Skip("large")
	}
	r := boardRig(t, "large")
	if s := r.get("/api/v1/clusters/demo/consumers/board?by=nothing", nil); s != 400 {
		t.Errorf("by=nothing: %d", s)
	}
	for _, q := range []string{"", "?by=host", "?by=subnet", "?by=broker", "?by=topic", "?by=host&q=billing"} {
		start := time.Now()
		cold := r.board(t, q)
		first := time.Since(start)
		start = time.Now()
		r.board(t, q)
		warm := time.Since(start)
		values := 0
		if cold.BoardValues != nil {
			values = len(cold.Values)
		}
		t.Logf("%q: %d groups, %d late, %d values: cold %s, from the memo %s", q, cold.Total, cold.Summary.Late, values, first.Round(time.Millisecond), warm.Round(time.Millisecond))
		if warm > 500*time.Millisecond {
			t.Errorf("%q from the memo: %s", q, warm)
		}
		if strings.Contains(q, "by=") != (cold.BoardValues != nil) || (cold.BoardValues != nil && values == 0) {
			t.Errorf("%q: %d values", q, values)
		}
	}
}

// What is not known is not 0: the speeds of a group whose commits are refused or whose members are not known, and the speed
// of a group that assigns its partitions itself at a date.
func TestGroupsBoardUnknownIsNotZero(t *testing.T) {
	r := newRig(t)
	r.run(4)
	topo := r.c.coll.Latest().Topology
	if err := r.sim.BrokerDown(topo.Group("analytics").Coordinator); err != nil {
		t.Fatal(err)
	}
	r.c.coll.CollectOffsets(r.ctx)
	b := r.board(t, "")
	i := slices.IndexFunc(b.Rows, func(row boardRow) bool { return row.Name == "analytics" })
	if row := b.Rows[i]; !row.CommitsRefused || row.Read != nil || row.Produced != nil {
		t.Errorf("refused: read %v produced %v", row.Read, row.Produced)
	}
	if b.Summary.Undated == nil || *b.Summary.Undated == 0 {
		t.Errorf("refused commits are counted apart: %v", b.Summary.Undated)
	}
	if s := boardSummaryOf([]boardRow{{Name: "a", Verdict: diag.VerdictRetention, CommitsRefused: true}}); s.Retention != 0 {
		t.Errorf("a refused group counts in retention: %d", s.Retention)
	}

	r = boardRig(t, "manual")
	past := r.board(t, fmt.Sprintf("?at=%d", r.clk.Now().Add(-2*time.Minute).UnixMilli()))
	for _, row := range past.Rows {
		if row.Coordination == diag.CoordManual && (row.Read != nil || row.Produced != nil) {
			t.Errorf("%s at a date: read %v produced %v", row.Name, row.Read, row.Produced)
		}
	}

	// What the reading gives of a group the account may not describe.
	r = boardRig(t, "manual")
	g := r.c.coll.Latest().Topology.Group("billing")
	g.Undescribed, g.Members, g.ProtocolType = true, nil, ""
	b = r.board(t, "?by=host")
	j := slices.IndexFunc(b.Rows, func(row boardRow) bool { return row.Name == "billing" })
	if row := b.Rows[j]; !row.Undescribed || row.Members != nil || row.Read != nil || row.Produced != nil || b.Summary.NoMember.Name == row.Name {
		t.Errorf("not described: %+v, no member %+v", row, b.Summary.NoMember)
	}
	var list struct {
		Items []map[string]any `json:"items"`
	}
	if s := r.get("/api/v1/clusters/demo/groups?sort=members", &list); s != 200 {
		t.Fatalf("list: %d", s)
	}
	last := list.Items[len(list.Items)-1]
	if _, said := last["members"]; said || last["name"] != "billing" || last["undescribed"] != true {
		t.Errorf("not described, in the list: %v", last)
	}
}

// The values of an axis read what their line reads: a group that assigns its partitions itself and has just stopped is judged
// so before the pace of its partitions has fallen to 0.
func TestGroupsBoardValuesReadAsTheirLine(t *testing.T) {
	r := rigWith(t, "clusters:\n  - id: demo\n    name: Demo\n    sim: manual\n    collect: {consumer_offsets: true}\n")
	r.run(34)
	b := r.board(t, "?by=broker")
	i := slices.IndexFunc(b.Rows, func(row boardRow) bool { return row.Name == "nightly-export" })
	if row := b.Rows[i]; !row.late() || row.Read == nil || *row.Read != 0 {
		t.Fatalf("stopped and late, read 0: late %v read %v", row.late(), orZero(row.Read))
	}
	seen := 0
	for _, v := range b.Values {
		for _, g := range v.Groups {
			if g.Name == "nightly-export" {
				seen++
				if g.Read == nil || *g.Read != 0 {
					t.Errorf("broker %s: read %v, its line reads 0", v.Value, orZero(g.Read))
				}
			}
		}
	}
	if seen == 0 {
		t.Fatal("nightly-export is on no broker")
	}
}

// by= is not a filter: the rows of such a request are those of the whole cluster, and are not read a second time.
func TestGroupsBoardByIsNotAFilter(t *testing.T) {
	r := boardRig(t, "verdicts")
	r.board(t, "")
	v := r.c.coll.Latest()
	offAt := v.Offsets.At
	r.c.topoMemo.put(boardWholeKey, v.Topology, offAt, groupRowsOut{}) // rows of nothing, which a filtered request would take
	if s := r.board(t, "?by=host").Summary; s.Total == 0 {
		t.Error("by=host is read as a filter")
	}
}

// What Koncierge itself writes of a group is there at the next request, without waiting for a new reading.
func TestGroupsBoardFollowsTheMarks(t *testing.T) {
	_, op, _, _ := catalogRig(t)
	var b boardOut
	read := func() boardRow {
		if s := op.fetch("GET", "/api/v1/clusters/a/consumers/board", nil, &b); s != 200 || len(b.Rows) == 0 {
			t.Fatalf("board: %d, %d rows", s, len(b.Rows))
		}
		return b.Rows[0]
	}
	name := read().Name
	row := func() boardRow {
		read()
		return b.Rows[slices.IndexFunc(b.Rows, func(row boardRow) bool { return row.Name == name })]
	}
	if s := op.fetch("PUT", "/api/v1/clusters/a/groups/"+name+"/critical", map[string]any{"critical": true}, nil); s != 200 {
		t.Fatalf("critical: %d", s)
	}
	if !row().Critical {
		t.Error("the mark waits for a new reading")
	}

	rig := boardRig(t, "verdicts")
	name = rig.board(t, "").Rows[0].Name
	rig.reg.SetTeams([]config.Team{{Name: "owners", Groups: []string{name}}})
	for _, got := range rig.board(t, "").Rows {
		if got.Name == name && got.Team != "owners" {
			t.Errorf("team %q: the teams wait for a new reading", got.Team)
		}
	}
}

// The route as the contract says it: what is left out for refused commits and for a group that is not described, where a share
// group counts, and the values of an axis at a date.
func TestGroupsBoardRouteKeys(t *testing.T) {
	type answer struct {
		Rows, Values []map[string]any
	}
	read := func(r *rig, query string) answer {
		var a answer
		if s := r.get("/api/v1/clusters/demo/consumers/board"+query, &a); s != 200 {
			t.Fatalf("board%s: %d", query, s)
		}
		return a
	}
	row := func(a answer, name string) map[string]any {
		return a.Rows[slices.IndexFunc(a.Rows, func(m map[string]any) bool { return m["name"] == name })]
	}
	without := func(m map[string]any, keys ...string) {
		t.Helper()
		for _, k := range keys {
			if v, ok := m[k]; ok {
				t.Errorf("%v%v: %s = %v", m["name"], m["value"], k, v)
			}
		}
	}
	grouped := func(values []map[string]any, name string) bool {
		for _, v := range values {
			for _, g := range v["groups"].([]any) {
				if g.(map[string]any)["name"] == name {
					return true
				}
			}
		}
		return false
	}

	r := newRig(t)
	r.run(4)
	if err := r.sim.BrokerDown(r.c.coll.Latest().Topology.Group("analytics").Coordinator); err != nil {
		t.Fatal(err)
	}
	r.c.coll.CollectOffsets(r.ctx)
	refused := row(read(r, ""), "analytics")
	without(refused, "lag", "read", "produced", "behind", "lost")
	if refused["commits_refused"] != true {
		t.Errorf("refused: %v", refused)
	}
	g := r.c.coll.Latest().Topology.Group("billing")
	g.Undescribed, g.Members, g.ProtocolType = true, nil, ""
	r.c.topoMemo.drop()
	undescribed := row(read(r, ""), "billing")
	without(undescribed, "members", "read", "produced")
	if undescribed["undescribed"] != true {
		t.Errorf("not described: %v", undescribed)
	}

	r = boardRig(t, "topologie")
	a := read(r, "?by=host")
	i := slices.IndexFunc(r.c.coll.Latest().Topology.Groups, func(g source.Group) bool { return g.Type == "share" })
	share := r.c.coll.Latest().Topology.Groups[i].Name
	if row(a, share)["type"] != "share" || grouped(a.Values, share) {
		t.Errorf("%s: a share group is on no machine: %v", share, row(a, share))
	}

	r = boardRig(t, "verdicts")
	a = read(r, fmt.Sprintf("?by=host&at=%d", r.clk.Now().Add(-2*time.Minute).UnixMilli()))
	if len(a.Values) == 0 {
		t.Fatal("no value at a date")
	}
	for _, v := range a.Values {
		without(v, "late", "lag", "read", "produced")
	}
}

// A route that filters nothing on the board takes the rows of the whole cluster, its own parameters aside, and keeps them.
func TestGroupsBoardWholeRowsWithoutAFilter(t *testing.T) {
	r := boardRig(t, "verdicts")
	total := r.board(t, "").Summary.Total
	snap := r.c.coll.Latest()
	v := &view{Live: true, At: snap.Topology.At, Topology: snap.Topology, Snapshot: snap}
	r.c.topoMemo = topoMemo{}
	h := &handlers{s: r.server, reg: r.reg}
	rows, ok := h.wholeRows(httptest.NewRecorder(), httptest.NewRequest("GET", "/?group=nobody", nil), r.c, v, snap.Offsets.At)
	if !ok || total == 0 || len(rows.items) != total {
		t.Fatalf("rows: %d of %d", len(rows.items), total)
	}
	if _, kept := r.c.topoMemo.get(boardWholeKey, v.Topology, snap.Offsets.At); !kept {
		t.Error("the rows are not kept for the reading")
	}
}

// A group that rebalances without end is the one that falls behind: it is restless whether it is late or not, and the summary says how many
// of the restless are late.
func TestBoardRestlessCountsLateGroupsToo(t *testing.T) {
	over := &diag.RebalanceSummary{Count: 7, Over: true}
	late := boardRowOf(&groupOut{Name: "late", Members: 2, Rebalances: over, Behind: &diag.Behind{Est: 2 * lateAgeMs}})
	calm := boardRowOf(&groupOut{Name: "calm", Members: 2, Rebalances: over})
	if !late.Restless || !calm.Restless {
		t.Fatalf("late restless %v, calm restless %v", late.Restless, calm.Restless)
	}
	if s := boardSummaryOf([]boardRow{late, calm}); s.Restless != 2 || s.RestlessLate != 1 {
		t.Errorf("restless %d, of them late %d", s.Restless, s.RestlessLate)
	}
}

func TestGroupsBoardCountsTheLateGroupsThatDrain(t *testing.T) {
	late := &diag.Behind{Est: lateAgeMs}
	rows := []boardRow{
		{Name: "a", Behind: late, Class: diag.ClassEasing},
		{Name: "b", Behind: late, Class: diag.ClassAct},
		{Name: "c", Class: diag.ClassEasing}, // draining but not late: not counted
	}
	if s := boardSummaryOf(rows); s.Late != 2 || s.LateEasing != 1 {
		t.Errorf("late %d, late and draining %d: want 2 and 1", s.Late, s.LateEasing)
	}
	o := &groupOut{Class: diag.ClassEasing, CatchUp: &diag.CatchUp{State: diag.CatchEta, ETA: 90_000}}
	if r := boardRowOf(o); r.eta != 90_000 {
		t.Errorf("a draining group keeps its time: %d", r.eta)
	}
	o.Class = diag.ClassAct
	if r := boardRowOf(o); r.eta != 0 {
		t.Errorf("a group that does not drain has no time: %d", r.eta)
	}
}

// The figures of the top follow the object that reduces the board (coordinated by a broker), not the whole cluster.
func TestGroupsBoardSummaryFollowsTheObject(t *testing.T) {
	r := boardRig(t, "verdicts")
	whole := r.board(t, "")
	co := whole.Rows[0].Coordinator
	want := 0
	for _, row := range whole.Rows {
		if row.Coordinator == co {
			want++
		}
	}
	b := r.board(t, fmt.Sprintf("?coordinator=%d", co))
	if b.Total != want || b.Summary.Total != want || len(b.Rows) != want {
		t.Errorf("coordinator %d: total %d, summary %d, %d rows, want %d", co, b.Total, b.Summary.Total, len(b.Rows), want)
	}
	// The counts of the axes are those of the same groups: what an axis would draw.
	most, sum := 0, 0
	for _, row := range b.Rows {
		most, sum = max(most, row.Topics), sum+row.Topics
	}
	if n := b.Axes.Topic.Total; n < most || n > sum || n >= whole.Axes.Topic.Total || b.Axes.Host.Total > whole.Axes.Host.Total {
		t.Errorf("axes %+v of the groups of coordinator %d (%d to %d topics), under %+v", b.Axes, co, most, sum, whole.Axes)
	}
	// A filter of the list narrows the rows, not the figures of the object, which are those of the object alone.
	narrowed := r.board(t, fmt.Sprintf("?coordinator=%d&q=%s", co, b.Rows[0].Name))
	if narrowed.Total >= b.Total && b.Total > 1 || !reflect.DeepEqual(narrowed.Summary, b.Summary) || !reflect.DeepEqual(narrowed.Axes, b.Axes) {
		t.Errorf("under a name: %d rows, summary %+v, axes %+v, want fewer rows than %d and the figures of the object %+v, %+v", narrowed.Total, narrowed.Summary, narrowed.Axes, b.Total, b.Summary, b.Axes)
	}
	// Brokers given one by one are those of the list.
	one, list := r.board(t, "?broker=1&broker=2&q=a"), r.board(t, "?broker=1,2&q=a")
	if !reflect.DeepEqual(one.Summary, list.Summary) {
		t.Errorf("brokers repeated: summary %+v, in one value %+v", one.Summary, list.Summary)
	}
}

// A coordinator that does not answer leaves its groups out: the board and the list say that their total is a floor.
func TestGroupsBoardSaysWhenGroupsAreMissing(t *testing.T) {
	r := newRig(t)
	r.run(8)
	list := func() (partial bool) {
		t.Helper()
		var l struct {
			Partial bool `json:"groups_partial"`
		}
		if status := r.get("/api/v1/clusters/demo/groups?limit=1", &l); status != 200 {
			t.Fatalf("list: %d", status)
		}
		return l.Partial
	}
	if b := r.board(t, ""); b.GroupsPartial || list() {
		t.Fatalf("whole: %+v, list partial %v", b.boardRoot, list())
	}
	down := r.c.coll.Latest().Topology.Groups[0].Coordinator
	if err := r.sim.BrokerDown(down); err != nil {
		t.Fatal(err)
	}
	r.clk.Advance(15 * time.Second)
	r.c.coll.CollectTopology(r.ctx)
	if b := r.board(t, ""); !b.GroupsPartial || !list() {
		t.Errorf("partial: %+v, list partial %v", b.boardRoot, list())
	}
}
