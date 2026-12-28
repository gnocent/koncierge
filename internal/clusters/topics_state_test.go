package clusters

import (
	"encoding/json"
	"maps"
	"math"
	"slices"
	"strconv"
	"strings"
	"testing"
)

type topicStateRow struct {
	Name   string `json:"name"`
	State  string `json:"state"`
	Reader *struct {
		Group   string   `json:"group"`
		Age     *float64 `json:"age_s"`
		Lag     int64    `json:"lag"`
		Stopped bool     `json:"stopped"`
	} `json:"reader"`
	LiveReaders *int   `json:"live_readers"`
	ErasedIn    *int64 `json:"erased_in_ms"`
	Erased      bool   `json:"erased"`
	AtRisk      bool   `json:"at_risk"`
}

func statesOf(r *rig, query string) []topicStateRow {
	r.t.Helper()
	var out struct {
		Items []topicStateRow `json:"items"`
	}
	if st := r.get("/api/v1/clusters/demo/topics?limit=500&"+query, &out); st != 200 {
		r.t.Fatalf("topics?%s: %d", query, st)
	}
	return out.Items
}

// Every row says its state and its worst reader, the list filters on the state and sorts on the age.
func TestTopicListCarriesTheState(t *testing.T) {
	r := newRig(t)
	r.run(40)
	rows := statesOf(r, "")
	byState := map[string][]string{}
	for _, o := range rows {
		if o.State == "" {
			t.Errorf("%s has no state", o.Name)
		}
		byState[o.State] = append(byState[o.State], o.Name)
		if o.Reader != nil && o.LiveReaders == nil {
			t.Errorf("%s has a reader and no live_readers", o.Name)
		}
	}
	// clickstream-agg reads at half the speed clickstream is produced: ten minutes in, it is more than 5 minutes behind.
	i := slices.IndexFunc(rows, func(o topicStateRow) bool { return o.Name == "clickstream" })
	if i < 0 {
		t.Fatalf("no clickstream: %v", byState)
	}
	if o := rows[i]; o.State != "late" || o.Reader == nil || o.Reader.Group != "clickstream-agg" || o.Reader.Age == nil || *o.Reader.Age < 300 || o.Reader.Lag <= 0 || o.Reader.Stopped || *o.LiveReaders != 1 {
		t.Errorf("clickstream: %+v %+v", o, o.Reader)
	}
	want := append(slices.Clone(byState["late"]), byState["no_reader"]...)
	var got []string
	for _, o := range statesOf(r, "state=late,no_reader") {
		got = append(got, o.Name)
	}
	slices.Sort(want)
	slices.Sort(got)
	if len(byState["no_reader"]) == 0 || !slices.Equal(got, want) {
		t.Errorf("state=late,no_reader: %v, want %v (%v)", got, want, byState)
	}
	if st := r.get("/api/v1/clusters/demo/topics?state=late,nope", nil); st != 400 {
		t.Errorf("state=nope: %d", st)
	}
	prev, none := -1.0, false
	for i, o := range statesOf(r, "sort=age&desc=true") {
		switch {
		case o.Reader == nil || o.Reader.Age == nil:
			none = true
		case none:
			t.Errorf("row %d has an age after one without", i)
		case prev >= 0 && *o.Reader.Age > prev:
			t.Errorf("row %d: %v after %v", i, *o.Reader.Age, prev)
		default:
			prev = *o.Reader.Age
		}
	}
}

// The page of a topic says what the list says, live and at a past date.
func TestTopicDetailSaysTheSameState(t *testing.T) {
	r := newRig(t)
	r.run(40)
	past := "at=" + itoa(r.c.coll.Latest().Topology.At)
	r.run(2)
	for _, query := range []string{"", past} {
		for _, row := range statesOf(r, query) {
			var out struct {
				Summary topicStateRow `json:"summary"`
			}
			if st := r.get("/api/v1/clusters/demo/topics/"+row.Name+"?"+query, &out); st != 200 {
				t.Fatalf("%s?%s: %d", row.Name, query, st)
			}
			d := out.Summary
			same := d.State == row.State && d.Erased == row.Erased && d.AtRisk == row.AtRisk && (d.Reader == nil) == (row.Reader == nil)
			if same && d.Reader != nil {
				same = d.Reader.Group == row.Reader.Group && d.Reader.Lag == row.Reader.Lag && *d.LiveReaders == *row.LiveReaders
			}
			if !same || strings.TrimSpace(d.State) == "" {
				t.Errorf("%s?%s: detail %+v %+v, list %+v %+v", row.Name, query, d, d.Reader, row, row.Reader)
			}
		}
	}
}

type topicsSumView struct {
	Total            int            `json:"total"`
	States           map[string]int `json:"states"`
	Late             int            `json:"late"`
	Bytes            *int64         `json:"bytes"`
	Rate             *float64       `json:"rate"`
	BytesRate        *float64       `json:"bytes_rate"`
	Read             *float64       `json:"read"`
	Partitions       int            `json:"partitions"`
	FaultyPartitions int            `json:"faulty_partitions"`
	AtRisk           int            `json:"at_risk"`
	Groups           int            `json:"groups"`
	Cause            *struct {
		Group  string `json:"group"`
		Topics int    `json:"topics"`
	} `json:"cause"`
	Split map[string]int `json:"split"`
}

// The summary counts every topic of the filters, whatever the state asked and the page served.
func TestTopicSummaryCoversWhatThePageCuts(t *testing.T) {
	r := newRig(t)
	r.run(40)
	type listOut struct {
		Total   int           `json:"total"`
		Items   []topicOut    `json:"items"`
		Summary topicsSumView `json:"summary"`
	}
	list := func(query string) (out listOut) {
		if st := r.get("/api/v1/clusters/demo/topics?"+query, &out); st != 200 {
			t.Fatalf("topics?%s: %d", query, st)
		}
		return out
	}
	all, cut := list("limit=500"), list("limit=1&state=no_reader")
	s := cut.Summary
	if len(cut.Items) != 1 || cut.Total >= all.Total || s.Total != all.Total {
		t.Fatalf("page %d of %d, summary of %d, want %d", len(cut.Items), cut.Total, s.Total, all.Total)
	}
	states, parts, bytes, rate := map[string]int{}, 0, int64(0), 0.0
	for _, o := range all.Items {
		states[o.State]++
		parts += o.Partitions
		bytes += orZero(o.Bytes)
		if o.Rate != nil {
			rate += *o.Rate
		}
	}
	if !maps.Equal(s.States, states) || s.Partitions != parts || s.FaultyPartitions != 0 || s.Late != states["late"]+states["abandoned"] {
		t.Errorf("summary %+v, want states %v and %d partitions", s, states, parts)
	}
	if s.Bytes == nil || *s.Bytes != bytes || s.Rate == nil || math.Abs(*s.Rate-rate) > 1e-6 || s.BytesRate == nil || s.Read == nil || s.Groups < 3 {
		t.Errorf("sums: %+v, want %d bytes and %v msg/s", s, bytes, rate)
	}
	if s.Cause == nil || s.Cause.Group != "clickstream-agg" || s.Cause.Topics != 1 {
		t.Errorf("cause: %+v", s.Cause)
	}
	if s.Split == nil || s.Split["unknown"] > s.Total {
		t.Errorf("split: %v", s.Split)
	}
	past := list("at=" + itoa(r.c.coll.Latest().Topology.At)).Summary
	if past.Total == 0 || past.Bytes != nil || past.BytesRate != nil || past.Split != nil {
		t.Errorf("past: %+v", past)
	}
}

// rows=short gives every topic in a few bytes, with the states and the summary of the whole list.
func TestTopicRowsShort(t *testing.T) {
	r := newRig(t)
	r.run(40)
	type listOut struct {
		Items     []map[string]any `json:"items"`
		Natures   map[string]int   `json:"natures"`
		ReadIdles map[string]int   `json:"read_idles"`
		Summary   topicsSumView    `json:"summary"`
	}
	list := func(query string) (out listOut) {
		if st := r.get("/api/v1/clusters/demo/topics?limit=500&"+query, &out); st != 200 {
			t.Fatalf("topics?%s: %d", query, st)
		}
		return out
	}
	full, short := list(""), list("rows=short")
	if len(short.Items) != len(full.Items) || short.Summary.Total != full.Summary.Total || short.Natures == nil || short.ReadIdles != nil {
		t.Fatalf("short: %d rows, %+v", len(short.Items), short)
	}
	size := 0
	for i, o := range short.Items {
		b, _ := json.Marshal(o)
		size += len(b)
		for _, k := range []string{"level", "usual", "brokers", "last_write", "last_read", "mean_size", "end"} {
			if _, ok := o[k]; ok {
				t.Errorf("%v carries %s", o["name"], k)
			}
		}
		for _, k := range []string{"name", "state", "partitions"} {
			if o[k] != full.Items[i][k] {
				t.Errorf("%v: %s %v, want %v", o["name"], k, o[k], full.Items[i][k])
			}
		}
		if rate, ok := o["rate"].(float64); ok && strconv.FormatFloat(rate, 'g', 3, 64) != strconv.FormatFloat(rate, 'g', -1, 64) {
			t.Errorf("%v: rate %v", o["name"], rate)
		}
	}
	if per := size / len(short.Items); per > 350 {
		t.Errorf("%d bytes a row", per)
	}
	if got := list("rows=short&counts=true").ReadIdles; !maps.Equal(got, full.ReadIdles) {
		t.Errorf("read_idles %v, want %v", got, full.ReadIdles)
	}
	if st := r.get("/api/v1/clusters/demo/topics?rows=long", nil); st != 400 {
		t.Errorf("rows=long: %d", st)
	}
}

// What a filter needs is still read for short rows.
func TestTopicRowsShortStillFilters(t *testing.T) {
	r := newRig(t)
	r.run(40)
	for _, query := range []string{"min_mean_size=1", "read_idle=24h", "readers=none", "sort=last_read"} {
		var full, short struct {
			Total int `json:"total"`
		}
		r.get("/api/v1/clusters/demo/topics?"+query, &full)
		if st := r.get("/api/v1/clusters/demo/topics?rows=short&"+query, &short); st != 200 || short.Total != full.Total {
			t.Errorf("%s: %d rows (status %d), want %d", query, short.Total, st, full.Total)
		}
		if query == "min_mean_size=1" && short.Total == 0 {
			t.Errorf("%s keeps nothing", query)
		}
	}
}

// Before a second reading nothing is measured of what is produced: no rate, never a 0.
func TestARateNotMeasuredIsNotServed(t *testing.T) {
	r := newRig(t)
	r.run(1)
	var out struct {
		Items   []map[string]any `json:"items"`
		Summary map[string]any   `json:"summary"`
	}
	if st := r.get("/api/v1/clusters/demo/topics?rows=short&limit=500", &out); st != 200 || len(out.Items) == 0 {
		t.Fatalf("%d, %d rows", st, len(out.Items))
	}
	for _, o := range out.Items {
		if v, ok := o["rate"]; ok {
			t.Errorf("%v: rate %v", o["name"], v)
		}
	}
	if _, ok := out.Summary["rate"]; ok || out.Summary["rate_partial"] != true {
		t.Errorf("summary: %v", out.Summary)
	}
}

// A technical topic read late is as much in trouble as one that lacks a replica.
func TestALateTechnicalTopicIsNotHidden(t *testing.T) {
	late := &topicOut{}
	late.status.Late = true
	if !inTrouble(late) || inTrouble(&topicOut{}) {
		t.Errorf("late %v, sound %v", inTrouble(late), inTrouble(&topicOut{}))
	}
}
