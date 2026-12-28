package clusters

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"koncierge/internal/collector"
	"koncierge/internal/config"
	"koncierge/internal/diag"
	"koncierge/internal/sim"
	"koncierge/internal/source"
)

type topicReadersGot struct {
	Live       bool     `json:"live"`
	Partitions []int32  `json:"partitions"`
	Produced   *float64 `json:"produced"`
	Items      []struct {
		Group     string `json:"group"`
		Undated   int    `json:"undated"`
		GapMs     *int64 `json:"gap_ms"`
		Positions *struct {
			AgeS    []*int64 `json:"age_s"`
			Lag     []*int64 `json:"lag"`
			Lost    []*int64 `json:"lost"`
			Open    []int32  `json:"open"`
			PastEnd []int32  `json:"past_end"`
		} `json:"positions"`
	} `json:"items"`
}

func (r *rig) topicReaders(topic string) topicReadersGot {
	r.t.Helper()
	var out topicReadersGot
	if status := r.get("/api/v1/clusters/demo/topics/"+topic+"/groups?positions=1", &out); status != 200 {
		r.t.Fatalf("%s: %d", topic, status)
	}
	return out
}

func ages(list []*int64) string {
	out := ""
	for _, v := range list {
		if v == nil {
			out += "null "
		} else {
			out += fmt.Sprintf("%d ", *v)
		}
	}
	return out
}

func TestTopicReadersPositions(t *testing.T) {
	const read = int64(10_000_000)
	lag := func(v int64) *int64 { return &v }
	held := []positionOut{{Partition: 0, Lag: lag(5)}, {Partition: 1, Lag: lag(0)}, {Partition: 2, Lag: lag(0)}}
	parts := []int32{0, 1, 2, 3}
	dated := func(age int64, open bool) map[int32]collector.Bracket {
		return map[int32]collector.Bracket{0: {Until: read - age, At: read - age, Open: open}}
	}
	for _, tc := range []struct {
		name    string
		dates   map[int32]collector.Bracket
		want    string
		undated int
		open    int
		gap     int64 // -1: absent
	}{
		{"a late partition without a mark among others up to date", nil, "null 0 0 null ", 1, 0, -1},
		{"300 ms late", dated(300, false), "1 0 0 null ", 0, 0, 1000},
		{"open for 20 s", dated(20_000, true), "null 0 0 null ", 1, 0, -1},
		{"open for 10 min", dated(600_000, true), "600 0 0 null ", 0, 1, -1},
	} {
		pos, undated, gap := datedPositions(parts, held, tc.dates, read)
		got := int64(-1)
		if gap != nil {
			got = *gap
		}
		if ages(pos.AgeS) != tc.want || undated != tc.undated || len(pos.Open) != tc.open || got != tc.gap {
			t.Errorf("%s: %q undated %d open %v gap %d", tc.name, ages(pos.AgeS), undated, pos.Open, got)
		}
	}

	r := newRig(t)
	if err := r.sim.CreateTopic(sim.TopicSpec{Name: "kept", Partitions: 2, RF: 3, Messages: 1000, Compact: true}); err != nil {
		t.Fatal(err)
	}
	if err := r.sim.CreateGroup(sim.GroupSpec{Name: "gone", Topics: []string{"kept"}, Behaviour: sim.Stopped, Lag: 10}); err != nil {
		t.Fatal(err)
	}
	r.run(2)
	early := r.topicReaders("kept")
	if len(early.Items) != 1 || early.Items[0].Positions == nil || ages(early.Items[0].Positions.AgeS) != "null null " || early.Items[0].Undated != 2 {
		t.Fatalf("stopped, watched for 30 s: %+v", early)
	}
	r.run(47)
	out := r.topicReaders("kept")
	it := out.Items[0]
	p := it.Positions
	if !out.Live || len(out.Partitions) != 2 || out.Produced == nil || it.Undated != 0 || len(p.Open) != 2 || len(p.Lag) != 2 || p.Lag[0] == nil || *p.Lag[0] <= 0 || p.Lost != nil || p.PastEnd != nil {
		t.Fatalf("stopped on a compacted topic: %+v %+v", out, *p)
	}
	for _, age := range p.AgeS {
		if age == nil || *age < 600 {
			t.Errorf("stopped for 12 min: %s", ages(p.AgeS))
		}
	}

	// A position past the end of the log, as two readings in a row say it.
	snap := r.c.coll.Latest()
	end := snap.Offsets.End["kept"][0]
	snap.Offsets.Commits["gone"]["kept"][0], snap.Previous.Commits["gone"]["kept"][0] = end+5, end+5
	p = r.topicReaders("kept").Items[0].Positions
	if len(p.PastEnd) != 1 || p.PastEnd[0] != 0 || *p.Lag[0] != 0 {
		t.Errorf("past the end: %+v", *p)
	}

	// Without the parameter, the answer is the one the gestures already read.
	var plain map[string]any
	r.get("/api/v1/clusters/demo/topics/kept/groups", &plain)
	if _, ok := plain["partitions"]; ok {
		t.Errorf("without positions=1: %v", plain)
	}
}

func TestTopicReadersBands(t *testing.T) {
	n := func(v int64) *int64 { return &v }
	// 130 known ages and 2 unknown: 64 bands, the oldest first, each at its worst partition.
	list := []*int64{nil, nil}
	for i := range int64(130) {
		list = append(list, n(i))
	}
	got := bandAges(list)
	if len(got) != 64 || *got[0] != 129 || *got[1] >= 129 || *got[63] > 2 {
		t.Errorf("bands: %d %s", len(got), ages(got))
	}
	if few := bandAges([]*int64{n(1), nil, n(9)}); ages(few) != "9 1 " {
		t.Errorf("fewer than the bands: %s", ages(few))
	}

	parts := make([]int32, 30)
	pos := &readerPositions{AgeS: make([]*int64, 30), Lag: make([]*int64, 30)}
	for i := range parts {
		parts[i], pos.AgeS[i], pos.Lag[i] = int32(i), n(10), n(1)
	}
	for i := range 10 {
		pos.AgeS[i] = n(int64(1000 + i))
	}
	far, total := farPartitions(parts, pos, n(999_000))
	if total != 10 || len(far) != 8 || far[0].Partition != 9 || far[0].AgeMs != 1_009_000 || *far[0].Lag != 1 {
		t.Errorf("far: %d %+v", total, far)
	}
	if far, total = farPartitions(parts, pos, n(600_000)); far != nil || total != 0 {
		t.Errorf("10 min apart or less: %d %+v", total, far)
	}
	pos.AgeS[10] = n(1000)
	if far, total = farPartitions(parts, pos, n(999_000)); far != nil || total != 0 {
		t.Errorf("more than a third far: %d %+v", total, far)
	}

	r := newRig(t)
	if err := r.sim.CreateTopic(sim.TopicSpec{Name: "big", Partitions: 500, RF: 3, Messages: 500_000}); err != nil {
		t.Fatal(err)
	}
	for i := range 60 {
		spec := sim.GroupSpec{Name: fmt.Sprintf("reader-%02d", i), Topics: []string{"big"}, Behaviour: sim.Stopped, Lag: int64(700 - 10*i)}
		if err := r.sim.CreateGroup(spec); err != nil {
			t.Fatal(err)
		}
	}
	r.run(2)
	at := r.c.coll.Latest().Offsets.At
	r.c.commitDates = func(string, string) map[int32]collector.Bracket {
		out := map[int32]collector.Bracket{}
		for p := int32(0); p < 500; p++ {
			out[p] = collector.Bracket{At: at - 100_000_000 - int64(p)*1000, Until: at}
		}
		return out
	}
	// reader-59 has the least lag, and it alone stands before the start of a log.
	snap := r.c.coll.Latest().Offsets
	snap.Start["big"][0] = 5
	snap.Commits["reader-59"]["big"][0] = 1

	var out struct {
		Partitions []int32 `json:"partitions"`
		Bands      int     `json:"bands"`
		Items      []struct {
			Group       string           `json:"group"`
			NoPositions string           `json:"no_positions"`
			Positions   map[string][]any `json:"positions"`
		} `json:"items"`
	}
	resp, err := http.Get(r.http.URL + "/api/v1/clusters/demo/topics/big/groups?positions=1")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(resp.Body)
	if err := json.Unmarshal(body, &out); err != nil {
		t.Fatal(err)
	}
	if len(body) >= 100<<10 || out.Partitions != nil || out.Bands != 64 || len(out.Items) != 60 {
		t.Fatalf("%d bytes, %d partitions, %d bands, %d readers", len(body), len(out.Partitions), out.Bands, len(out.Items))
	}
	for i, it := range out.Items {
		switch {
		case i < 48 && (it.NoPositions != "" || len(it.Positions["age_s"]) != 64 || it.Positions["lag"] != nil || it.Positions["lost"] != nil):
			t.Fatalf("reader %d: %q %v", i, it.NoPositions, it.Positions)
		case i >= 48 && (it.NoPositions != "cut" || it.Positions != nil):
			t.Fatalf("reader %d: %q %v", i, it.NoPositions, it.Positions)
		}
	}
	if out.Items[0].Group != "reader-59" {
		t.Errorf("the one that loses messages comes first: %s", out.Items[0].Group)
	}
}

// What loses messages, what is late and reads, what is stopped, what is not measured, what is up to
// date: in each rank the oldest first.
func TestTopicReadersRank(t *testing.T) {
	n := func(v int64) *int64 { return &v }
	reader := func(name string, members int, lag, age int64, undated int, lost bool) topicReaderOut {
		out := topicReaderOut{TopicReader: diag.TopicReader{Group: name, Members: members, Lag: n(lag), Lost: lost}, Undated: undated}
		if age >= 0 {
			out.Positions = &readerPositions{AgeS: []*int64{n(age)}}
		}
		return out
	}
	list := []topicReaderOut{
		reader("fresh", 1, 0, 0, 0, false),
		reader("fresh-gone", 0, 0, 0, 0, false),
		reader("blind", 1, 9, 0, 1, false),
		reader("gone", 0, 9, 30, 0, false),
		reader("late", 1, 9, 60, 0, false),
		reader("later", 1, 9, 900, 0, false),
		reader("lost", 1, 9, 10, 0, true),
	}
	slices.SortFunc(list, compareReaders)
	var names []string
	for _, r := range list {
		names = append(names, r.Group)
	}
	if got := strings.Join(names, " "); got != "lost later late gone blind fresh fresh-gone" {
		t.Error(got)
	}
}

func TestTopicReadersFacts(t *testing.T) {
	const days = 24 * 3600 * 1000
	stopped := func(mod func(*diag.GroupLag)) diag.GroupLag {
		l := diag.GroupLag{Group: "g", Topic: "t", Lag: 9, Retention: 7 * days, Abandoned: true, Behind: &diag.Behind{Est: 5 * days}}
		if mod != nil {
			mod(&l)
		}
		return l
	}
	lost := readerRetention(stopped(func(l *diag.GroupLag) { l.Lost, l.Behind = true, &diag.Behind{Est: 12 * days} }), 0)
	if lost == nil || !lost.Lost || lost.Ms != nil {
		t.Errorf("stopped for 12 days: %+v", lost)
	}
	if left := readerRetention(stopped(nil), 0); left == nil || left.Ms == nil || *left.Ms != 2*days {
		t.Errorf("stopped for 5 days: %+v", left)
	}
	if left := readerRetention(stopped(nil), 1); left == nil || left.Ms != nil || left.Reason != diag.RetentionAgeUnknown {
		t.Errorf("a partition without a known age: %+v", left)
	}
	if left := readerRetention(stopped(func(l *diag.GroupLag) { l.Retention, l.Compacted = 0, true }), 1); left == nil || left.Reason != diag.RetentionCompacted {
		t.Errorf("compacted: %+v", left)
	}

	type row struct {
		Group       string                 `json:"group"`
		Rate        float64                `json:"rate"`
		RateUnknown bool                   `json:"rate_unknown"`
		Lost        *int64                 `json:"lost_messages"`
		Left        *diag.RetentionLeftOut `json:"retention_left"`
	}
	type got struct {
		Items []row `json:"items"`
	}
	r := newRig(t)
	r.run(49)
	var out got
	r.get("/api/v1/clusters/demo/topics/orders/groups?positions=1", &out)
	a, b := out.Items[0], out.Items[1]
	if a.Group != "analytics" || a.RateUnknown || a.Lost == nil || *a.Lost != 0 || a.Left == nil || a.Left.Ms == nil {
		t.Errorf("analytics, stopped: %+v %+v", a, a.Left)
	}
	if b.Group != "billing" || b.RateUnknown {
		t.Errorf("billing, reading: %+v", b)
	}

	r = rigWith(t, "clusters:\n  - id: demo\n    name: Demo\n    sim: kafka4\n")
	r.run(9)
	var shared got
	r.get("/api/v1/clusters/demo/topics/notifications.mail.a-envoyer/groups?positions=1", &shared)
	i := slices.IndexFunc(shared.Items, func(it row) bool { return it.Group == "notifications-mail-dispatch" })
	if i < 0 || !shared.Items[i].RateUnknown || shared.Items[i].Lost != nil {
		t.Errorf("share group: %+v", shared.Items)
	}
}

func TestTopicReadersIdentity(t *testing.T) {
	type row struct {
		Group        string `json:"group"`
		Hosts        int    `json:"hosts"`
		Team         string `json:"team"`
		OtherTopics  int    `json:"other_topics"`
		Type         string `json:"type"`
		Coordination string `json:"coordination"`
	}
	read := func(r *rig, topic string) map[string]row {
		var out struct {
			Items []row `json:"items"`
		}
		r.get("/api/v1/clusters/demo/topics/"+topic+"/groups?positions=1", &out)
		by := map[string]row{}
		for _, it := range out.Items {
			by[it.Group] = it
		}
		return by
	}
	r := newRig(t)
	r.reg.SetTeams([]config.Team{{Name: "pay", Groups: []string{"pair"}}})
	for _, spec := range []sim.GroupSpec{
		{Name: "pair", Topics: []string{"orders", "payments"}, Members: 2, Hosts: 1},
		{Name: "solo", Topics: []string{"orders"}, Manual: true},
	} {
		if err := r.sim.CreateGroup(spec); err != nil {
			t.Fatal(err)
		}
	}
	r.run(9)
	by := read(r, "orders")
	if p := by["pair"]; p.Hosts != 1 || p.Team != "pay" || p.OtherTopics != 1 || p.Type != "" {
		t.Errorf("two members on one machine: %+v", p)
	}
	if m := by["solo"]; m.Hosts != 0 || m.Team != "" || m.OtherTopics != 0 || m.Coordination != "manual" {
		t.Errorf("manual: %+v", m)
	}

	r = rigWith(t, "clusters:\n  - id: demo\n    name: Demo\n    sim: kafka4\n")
	r.run(9)
	if s := read(r, "notifications.mail.a-envoyer")["notifications-mail-dispatch"]; s.Type != "share" {
		t.Errorf("share group: %+v", s)
	}
}

func TestTopicReadersPast(t *testing.T) {
	r, _ := pastRig(t)
	at := r.clk.Now().Add(-5 * time.Minute).UnixMilli()
	read := func(at int64) (out topicReadersGot, why []string) {
		var got struct {
			topicReadersGot
			Items []struct {
				NoPositions string          `json:"no_positions"`
				Left        json.RawMessage `json:"retention_left"`
			} `json:"items"`
		}
		path := fmt.Sprintf("/api/v1/clusters/demo/topics/two/groups?positions=1&at=%d", at)
		if status := r.get(path, &got); status != 200 {
			t.Fatalf("%s: %d", path, status)
		}
		for _, it := range got.Items {
			why = append(why, it.NoPositions)
			if it.Left != nil {
				t.Errorf("retention at a date: %s", it.Left)
			}
		}
		r.get(path, &out)
		return out, why
	}
	out, why := read(at)
	if out.Live || len(out.Items) != 1 || why[0] != "" || out.Items[0].Positions == nil {
		t.Fatalf("5 min ago: %+v %v", out, why)
	}
	p := out.Items[0].Positions
	page := r.pastGroup("paced", at)
	for i, po := range page.Positions {
		if po.Behind == nil || p.AgeS[i] == nil || *p.AgeS[i] != *po.Behind/1000 || *p.Lag[i] != *po.Lag || *p.AgeS[i] == 0 {
			t.Errorf("partition %d: %s, the page of the group says %v", i, ages(p.AgeS), po.Behind)
		}
	}

	old := heatMaxRead
	heatMaxRead = 1
	t.Cleanup(func() { heatMaxRead = old })
	if out, why = read(at); out.Items[0].Positions != nil || why[0] != "past_cut" {
		t.Errorf("past the cap: %v", why)
	}
	heatMaxRead = old

	// Five days later, the positions of that hour are not kept any more.
	r.clk.Advance(5 * 24 * time.Hour)
	r.run(2)
	if out, why = read(at); len(why) != 1 || why[0] != "not_kept" || out.Items[0].Positions != nil {
		t.Errorf("5 days ago: %v %+v", why, out)
	}
}

func TestTopicReadersSpread(t *testing.T) {
	reader := func(name string, delay int64, mod func(*topicReaderOut)) topicReaderOut {
		lag := min(delay, 1)
		out := topicReaderOut{TopicReader: diag.TopicReader{Group: name, Members: 1, Lag: &lag}, Positions: &readerPositions{AgeS: []*int64{&delay}}}
		if mod != nil {
			mod(&out)
		}
		return out
	}
	open := func(r *topicReaderOut) { r.Positions.Open = []int32{0} }
	list := []topicReaderOut{reader("a", 0, nil), reader("b", 0, nil), reader("late", 3420, nil)}
	check := func(name string, wantMs int64, wantUndated int) {
		t.Helper()
		ms, undated := readerSpread(list, []int32{0})
		got := int64(-1)
		if ms != nil {
			got = *ms
		}
		if got != wantMs || undated != wantUndated {
			t.Errorf("%s: spread %d, undated %d", name, got, undated)
		}
	}
	check("two up to date and one 57 min late", 3_420_000, 0)
	list = append(list, reader("oldest, open", 7200, open))
	check("the oldest is a lower bound: a minimum", 7_200_000, 0)
	list = append(list, reader("blind", 0, func(r *topicReaderOut) { r.Undated = 1 }), reader("share", 90_000, func(r *topicReaderOut) { r.Type = "share" }))
	check("an undated one and a share group are left out", 7_200_000, 1)
	list = []topicReaderOut{reader("a", 600, open), reader("late", 3420, nil)}
	check("the newest is a lower bound", -1, 0)
	list = []topicReaderOut{reader("late", 3420, nil), reader("part", 900, func(r *topicReaderOut) { r.Undated = 1 })}
	check("the newest has an undated partition", -1, 0)
	list = list[:1]
	check("one reader", -1, 0)

	r := newRig(t)
	r.run(49)
	var out struct {
		Spread  *int64 `json:"spread_ms"`
		Undated *int   `json:"undated_readers"`
	}
	r.get("/api/v1/clusters/demo/topics/orders/groups?positions=1", &out)
	if out.Spread == nil || *out.Spread < 600_000 || out.Undated == nil || *out.Undated != 0 {
		t.Errorf("orders: %+v", out)
	}
}

// The cap of a view at a date holds before the commits are read: the keys are those of the most late readers, whole.
func TestTopicReadersPastCutBeforeReading(t *testing.T) {
	reader := func(name string, delay float64) topicReaderOut {
		return topicReaderOut{TopicReader: diag.TopicReader{Group: name, Delay: &delay}}
	}
	items := []topicReaderOut{reader("a", 10), reader("b", 30), reader("c", 20)}
	keys := pastCommitKeys(items, "t", []int32{0, 1}, 5)
	want := []string{source.CommitKey("b", "t", 0), source.CommitKey("b", "t", 1), source.CommitKey("c", "t", 0), source.CommitKey("c", "t", 1)}
	if !slices.Equal(keys, want) {
		t.Errorf("keys %q", keys)
	}
	if items[0].NoPositions != positionsPastCut || items[1].NoPositions != "" || items[2].NoPositions != "" {
		t.Errorf("%q %q %q", items[0].NoPositions, items[1].NoPositions, items[2].NoPositions)
	}
}
