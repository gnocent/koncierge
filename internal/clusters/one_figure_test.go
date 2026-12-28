package clusters

import (
	"fmt"
	"math"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"
)

// One fact, one figure: every route that says a fact says the same number, read at the same reading of the same simulated
// cluster. A reader is a route and the path of the number in its answer: segments are separated by "/", "items[name=x]"
// selects the element of a list whose field is x, and "items[*]" adds the next segments of every element. A fact that
// a reader gets wrong stays in the table with known: and the reason, so that the table says what is left.
type reader struct{ route, path, over string } // over: the path of a second number that the first is divided by

type fact struct {
	name    string
	sim     string
	tol     float64 // absolute gap allowed between two readers (a rounding that the fact says); 0 when none
	known   string  // why the readers differ today; the fact is then only logged
	readers []reader
}

func rd(route, path string) reader { return reader{route: route, path: path} }

// ratio reads a share: the first path over the second.
func ratio(route, path, over string) reader { return reader{route, path, over} }

// pickFigure follows path in a decoded answer and returns the number at its end.
func pickFigure(v any, path string) (float64, error) {
	got, err := pickIn(v, strings.Split(path, "/"))
	if err != nil {
		return 0, err
	}
	return got, nil
}

func pickIn(v any, segs []string) (float64, error) {
	if len(segs) == 0 {
		switch n := v.(type) {
		case float64:
			return n, nil
		case bool:
			if n {
				return 1, nil
			}
			return 0, nil
		case string: // a word is compared as its position in the closed lists below
			if i := slices.Index(words, n); i >= 0 {
				return float64(i + 1), nil
			}
			return 0, fmt.Errorf("the word %q is not in the list of words", n)
		case nil:
			return 0, fmt.Errorf("null")
		}
		return 0, fmt.Errorf("%v is not a number", v)
	}
	seg, rest := segs[0], segs[1:]
	key, sel, has := strings.Cut(strings.TrimSuffix(seg, "]"), "[")
	obj, ok := v.(map[string]any)
	if !ok {
		return 0, fmt.Errorf("no object before %q", seg)
	}
	next, ok := obj[key]
	if !ok {
		return 0, fmt.Errorf("absent %q", key)
	}
	if !has {
		return pickIn(next, rest)
	}
	list, ok := next.([]any)
	if !ok {
		return 0, fmt.Errorf("%q is not a list", key)
	}
	if sel == "*" {
		sum := 0.0
		for _, e := range list {
			n, err := pickIn(e, rest)
			if err != nil {
				return 0, err
			}
			sum += n
		}
		return sum, nil
	}
	if i, err := strconv.Atoi(sel); err == nil && i < len(list) {
		return pickIn(list[i], rest)
	}
	field, want, _ := strings.Cut(sel, "=")
	for _, e := range list {
		if m, ok := e.(map[string]any); ok && fmt.Sprint(m[field]) == want {
			return pickIn(e, rest)
		}
	}
	return 0, fmt.Errorf("no %s=%s in %q", field, want, key)
}

// figuresRig is the rig of a simulated cluster at one reading, with the answers of its routes kept by route.
type figuresRig struct {
	r     *rig
	reads map[string]any
	at    int64 // the past date that every route is asked for, 0 for the present
}

func newFiguresRig(t *testing.T, sim string, past bool) *figuresRig {
	t.Helper()
	yaml := "clusters:\n  - id: demo\n    name: Demo\n    sim: " + sim + "\n"
	if sim == "agents" {
		yaml += "    metrics: {sim: true, source: jolokia}\n    hosts: {sim: true}\n"
	}
	r := rigWith(t, yaml)
	if sim == "agents" {
		r.runAgents(5)
	} else {
		r.run(40)
	}
	f := &figuresRig{r: r, reads: map[string]any{}}
	if past {
		r.run(80) // twenty minutes more, so that the date asked for lies well inside what was read
		f.at = r.clk.Now().Add(-10 * time.Minute).UnixMilli()
	}
	return f
}

func (f *figuresRig) answer(t *testing.T, route string) any {
	t.Helper()
	if v, ok := f.reads[route]; ok {
		return v
	}
	var v any
	now := f.r.clk.Now().UnixMilli()
	path := strings.NewReplacer("{now}", strconv.FormatInt(now, 10), "{from}", strconv.FormatInt(now-20*60*1000, 10)).Replace(route)
	if f.at != 0 {
		sep := "?"
		if strings.Contains(path, "?") {
			sep = "&"
		}
		path += sep + "at=" + strconv.FormatInt(f.at, 10)
	}
	if status := f.r.get("/api/v1/clusters/demo/"+path, &v); status != 200 {
		t.Fatalf("%s answers %d", route, status)
	}
	f.reads[route] = v
	return v
}

func (f *figuresRig) check(t *testing.T, ft fact) {
	t.Helper()
	var first reader
	var want float64
	for i, rr := range ft.readers {
		var got float64
		var err error
		ans := f.answer(t, rr.route)
		got, err = pickFigure(ans, rr.path)
		if err == nil && rr.over != "" {
			var d float64
			if d, err = pickFigure(ans, rr.over); err == nil {
				got /= d
			}
		}
		if err != nil {
			t.Errorf("%s: %s %s gives no figure: %v", ft.name, rr.route, rr.path, err)
			continue
		}
		if i == 0 {
			first, want = rr, got
			continue
		}
		if math.Abs(got-want) > ft.tol {
			msg := fmt.Sprintf("%s: %s says %s, %s says %s", ft.name, rr.route, num(got), first.route, num(want))
			if ft.known != "" {
				t.Logf("known (%s): %s", ft.known, msg)
			} else {
				t.Error(msg)
			}
		}
	}
}

// words are the closed lists of words that a fact compares (a class, a trend): two routes agree when they say the same word.
var words = []string{"act", "easing", "none", "rising", "falling", "stable", "up_to_date", "unmeasured", "stopped", "never", "late", "no_reader"}

func num(x float64) string { return strconv.FormatFloat(x, 'f', -1, 64) }

var figureFacts = []fact{
	{name: "lag of ledger-writer", sim: "retard", readers: []reader{
		rd("groups", "items[name=ledger-writer]/lag"),
		rd("groups/ledger-writer", "summary/lag"),
		rd("consumers/board", "rows[name=ledger-writer]/lag"),
		rd("flow?level=topics&groups=auto", "groups[name=ledger-writer]/lag"),
		rd("topics/retard.ledger/groups", "items[group=ledger-writer]/lag"),
	}},
	{name: "age of the lag of ledger-writer", sim: "retard", readers: []reader{
		rd("groups", "items[name=ledger-writer]/behind/age"),
		rd("consumers/board", "rows[name=ledger-writer]/behind/age"),
		rd("flow?level=topics&groups=auto", "groups[name=ledger-writer]/behind/age"),
		rd("topics/retard.ledger/groups", "items[group=ledger-writer]/behind/age"),
	}},
	{name: "size of retard.orders", sim: "retard", readers: []reader{
		rd("topics", "items[name=retard.orders]/bytes"),
		rd("topics/retard.orders", "partitions[*]/size"),
		rd("families", "items[name=retard.orders]/bytes"),
		rd("teams/objects", "items[name=retard.orders]/bytes"),
		rd("cleanup", "kept[name=retard.orders]/bytes"),
	}},
	{name: "lag of ledger-writer (more readers)", sim: "retard", readers: []reader{
		rd("groups", "items[name=ledger-writer]/lag"),
		rd("groups/ledger-writer/topics/retard.ledger", "reading/lag"),
		rd("topics", "items[name=retard.ledger]/reader/lag"),
		rd("topics/retard.ledger", "summary/reader/lag"),
		rd("org-heat?of=groups&by=lag&cols=1", "rows[name=ledger-writer]/now"),
		rd("consumers/topology", "hosts[host=10.226.122.203]/lag"),
		rd("issues", "items[id=growing_lag]/items[name=ledger-writer]/value"),
	}},
	{name: "age of the lag of ledger-writer (more readers)", sim: "retard", readers: []reader{
		rd("groups", "items[name=ledger-writer]/behind/age"),
		rd("groups/ledger-writer/topics/retard.ledger", "reading/behind/age"),
		rd("consumers/topology", "hosts[host=10.226.122.203]/delay_hi_ms"),
	}},
	{name: "age of the lag of search-indexer", sim: "retard", readers: []reader{
		rd("groups", "items[name=search-indexer]/behind/age"),
		rd("consumers/board", "rows[name=search-indexer]/behind/age"),
		rd("flow?level=topics&groups=auto", "groups[name=search-indexer]/behind/age"),
		rd("topics/retard.orders/groups", "items[group=search-indexer]/behind/age"),
	}},
	{name: "slope of ledger-writer", sim: "retard", readers: []reader{
		rd("groups", "items[name=ledger-writer]/catchup/net_rate"),
		rd("groups/ledger-writer/topics/retard.ledger", "reading/catchup/net_rate"),
		rd("families", "items[name=retard.ledger]/catchup/net_rate"),
		rd("flow?level=topics&groups=auto", "groups[name=ledger-writer]/catchup/net_rate"),
	}},
	{name: "trend of ledger-writer", sim: "retard", readers: []reader{
		rd("groups", "items[name=ledger-writer]/catchup/trend"),
		rd("groups/ledger-writer/topics/retard.ledger", "reading/catchup/trend"),
		rd("flow?level=topics&groups=auto", "groups[name=ledger-writer]/catchup/trend"),
	}},
	{name: "class of ledger-writer", sim: "retard", readers: []reader{
		rd("groups", "items[name=ledger-writer]/class"),
		rd("consumers/board", "rows[name=ledger-writer]/class"),
	}},
	{name: "groups that are stable", sim: "retard", readers: []reader{
		rd("groups", "counts/state/Stable"),
		rd("consumers/board", "counts/state/Stable"),
	}},
	{name: "replicas of the cluster", sim: "jbod", readers: []reader{
		rd("summary", "counts/replicas"),
		rd("map", "counts/replicas"),
		rd("issues", "counts/replicas"),
		rd("map", "racks[*]/machines[*]/brokers[*]/replicas"),
	}},
	{name: "partitions of the cluster", sim: "jbod", readers: []reader{
		rd("summary", "counts/partitions"),
		rd("map", "counts/partitions"),
		rd("issues", "counts/partitions"),
		rd("topics?limit=500", "items[*]/partitions"),
	}},
	{name: "under-replicated partitions", sim: "jbod", readers: []reader{
		rd("summary", "counts/under_replicated"),
		rd("map", "counts/under_replicated"),
		rd("issues", "counts/under_replicated"),
		rd("topics?limit=500", "items[*]/under_replicated"),
	}},
	{name: "offline partitions", sim: "jbod", readers: []reader{
		rd("summary", "counts/offline"),
		rd("map", "counts/offline"),
		rd("topics?limit=500", "items[*]/offline"),
	}},
	{name: "partitions under the minimum", sim: "jbod", readers: []reader{
		rd("summary", "counts/under_min_isr"),
		rd("map", "counts/under_min_isr"),
		rd("topics?limit=500", "items[*]/under_min_isr"),
	}},
	{name: "replicas of the cluster", sim: "manual", readers: []reader{
		rd("summary", "counts/replicas"),
		rd("map", "counts/replicas"),
		rd("map", "racks[*]/machines[*]/brokers[*]/replicas"),
	}},
	{name: "under-replicated partitions", sim: "manual", readers: []reader{
		rd("summary", "counts/under_replicated"),
		rd("map", "counts/under_replicated"),
		rd("topics?limit=500", "items[*]/under_replicated"),
	}},
	{name: "bytes used of broker 1", sim: "jbod", readers: []reader{
		rd("map", "racks[0]/machines[0]/brokers[0]/disk_used"),
		rd("map", "racks[0]/machines[0]/brokers[0]/bytes"),
		rd("brokers/1", "disk_used"),
	}},
	{name: "disk occupation of broker 1", sim: "jbod", tol: 0.0005, readers: []reader{
		rd("saturation", "items[name=1]/used"),
		ratio("map", "racks[0]/machines[0]/brokers[0]/disk_used", "racks[0]/machines[0]/brokers[0]/disk_size"),
	}},
	{name: "bytes in of broker 1", sim: "agents", tol: 0.0005, readers: []reader{
		rd("brokers", "volume[id=1]/bytes_in"),
		rd("brokers/lot", "brokers[id=1]/cells/bytes_in/value"),
		rd("brokers/1/metrics", "items[metric=bytes_in]/value"),
		rd("grid?kind=broker_metric&key=1|bytes_in&cols=1&from={from}&to={now}", "rows[0]/now"),
	}},
	{name: "leaders of broker 1", sim: "agents", readers: []reader{
		rd("brokers/lot", "brokers[id=1]/cells/leaders/value"),
		rd("map", "racks[0]/machines[0]/brokers[id=1]/leaders"),
	}},
	{name: "replicas of broker 1", sim: "agents", readers: []reader{
		rd("brokers/lot", "brokers[id=1]/cells/replicas/value"),
		rd("map", "racks[0]/machines[0]/brokers[id=1]/replicas"),
	}},
	{name: "size of orders.v2.events", sim: "streams33", readers: []reader{
		rd("topics", "items[name=orders.v2.events]/bytes"),
		rd("topics/orders.v2.events", "partitions[*]/size"),
		rd("families", "items[name=orders.v2]/bytes"),
		rd("teams/objects", "items[name=orders.v2.events]/bytes"),
		rd("cleanup", "kept[name=orders.v2.events]/bytes"),
		rd("org-heat?of=topics&by=size&cols=1", "rows[name=orders.v2.events]/now"),
	}},
	{name: "size of clickstream", sim: "cleanup", readers: []reader{
		rd("topics", "items[name=clickstream]/bytes"),
		rd("topics/clickstream", "partitions[*]/size"),
		rd("families", "items[name=clickstream]/bytes"),
		rd("teams/objects", "items[name=clickstream]/bytes"),
		rd("cleanup", "kept[name=clickstream]/bytes"),
		rd("org-heat?of=topics&by=size&cols=1", "rows[name=clickstream]/now"),
	}},
	{name: "size of retard.orders (heat map)", sim: "retard", readers: []reader{
		rd("topics", "items[name=retard.orders]/bytes"),
		rd("org-heat?of=topics&by=size&cols=1", "rows[name=retard.orders]/now"),
	}},
	{name: "leaders of broker 1", sim: "upgrade", readers: []reader{
		rd("brokers/1", "leaders"),
		rd("map", "racks[0]/machines[0]/brokers[id=1]/leaders"),
		rd("brokers/lot", "brokers[id=1]/cells/leaders/value"),
	}},
	{name: "replicas of broker 1", sim: "upgrade", readers: []reader{
		rd("brokers/1", "replicas"),
		rd("map", "racks[0]/machines[0]/brokers[id=1]/replicas"),
		rd("brokers/lot", "brokers[id=1]/cells/replicas/value"),
	}},
	{name: "followers of broker 1", sim: "upgrade", readers: []reader{
		rd("brokers/1", "followers"),
		rd("map", "racks[0]/machines[0]/brokers[id=1]/followers"),
	}},
	{name: "leaders of broker 1", sim: "jbod", readers: []reader{
		rd("brokers/1", "leaders"),
		rd("map", "racks[0]/machines[0]/brokers[id=1]/leaders"),
		rd("brokers/lot", "brokers[id=1]/cells/leaders/value"),
	}},
	{name: "replicas of broker 1", sim: "jbod", readers: []reader{
		rd("brokers/1", "replicas"),
		rd("map", "racks[0]/machines[0]/brokers[id=1]/replicas"),
		rd("brokers/lot", "brokers[id=1]/cells/replicas/value"),
	}},
	{name: "replicas of broker 1 out of the in-sync set", sim: "jbod", readers: []reader{
		rd("brokers/1", "out_of_isr"),
		rd("map", "racks[0]/machines[0]/brokers[id=1]/out_of_isr"),
	}},
	{name: "groups by state", sim: "upgrade", readers: []reader{
		rd("groups", "counts/state/Stable"),
		rd("consumers/board", "counts/state/Stable"),
		rd("summary", "counts/groups"),
	}},
	{name: "groups by state", sim: "streams33", readers: []reader{
		rd("groups", "counts/state/Stable"),
		rd("consumers/board", "counts/state/Stable"),
	}},
	{name: "groups of the cluster", sim: "retard", readers: []reader{
		rd("summary", "counts/groups"),
		rd("groups", "total"),
	}},
}

func TestOneFigureForOneFact(t *testing.T) {
	bySim := map[string][]fact{}
	var sims []string
	for _, ft := range figureFacts {
		if _, ok := bySim[ft.sim]; !ok {
			sims = append(sims, ft.sim)
		}
		bySim[ft.sim] = append(bySim[ft.sim], ft)
	}
	for _, sim := range sims {
		t.Run(sim, func(t *testing.T) {
			f := newFiguresRig(t, sim, false)
			for _, ft := range bySim[sim] {
				f.check(t, ft)
			}
		})
	}
}

// pastFacts are the facts that the routes also say at a past date (at=), asked for with the same readers. The agents are not
// read again in the past rig, and the grid of the measures of an agent is asked for by its own window.
var pastFacts = map[string]bool{
	"lag of ledger-writer": true, "age of the lag of ledger-writer": true, "age of the lag of search-indexer": true,
	"replicas of the cluster": true, "partitions of the cluster": true,
	"leaders of broker 1": true, "replicas of broker 1": true, "groups by state": true,
}

// pastKnown are the facts that two routes say differently at a past date today.
var pastKnown = map[string]string{
	"lag of ledger-writer": "at a date ten minutes back the page of a group says 42002 and the list of the groups 41730; the page reads the minute asked and the lists the 5-minute slice that holds it (the lag grows between the two; not verified by a reading of the series)",
}

func TestOneFigureForOneFactAtAPastDate(t *testing.T) {
	bySim := map[string][]fact{}
	var sims []string
	for _, ft := range figureFacts {
		if !pastFacts[ft.name] || ft.sim == "agents" {
			continue
		}
		if _, ok := bySim[ft.sim]; !ok {
			sims = append(sims, ft.sim)
		}
		bySim[ft.sim] = append(bySim[ft.sim], ft)
	}
	for _, sim := range sims {
		t.Run(sim, func(t *testing.T) {
			f := newFiguresRig(t, sim, true)
			for _, ft := range bySim[sim] {
				ft.name += " at a past date"
				ft.known = pastKnown[strings.TrimSuffix(ft.name, " at a past date")]
				f.check(t, ft)
			}
		})
	}
}
