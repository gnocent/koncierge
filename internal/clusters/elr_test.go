package clusters

import (
	"encoding/json"
	"strings"
	"testing"
)

// A partition tells its ELR only when it was read: the list that was read empty is told as [],
// the one that was not read is left out, as on every cluster that does not read them.
func TestAPartitionTellsItsELRWhenItWasRead(t *testing.T) {
	r := newRig(t)
	r.run(2)

	var raw struct {
		Partitions []json.RawMessage `json:"partitions"`
	}
	if status := r.get("/api/v1/clusters/demo/topics/orders", &raw); status != 200 || len(raw.Partitions) < 3 {
		t.Fatalf("status %d, %d partitions", status, len(raw.Partitions))
	}
	for i, p := range raw.Partitions {
		if strings.Contains(string(p), "elr") {
			t.Fatalf("partition %d, not read: %s", i, p)
		}
	}

	parts := r.c.coll.Latest().Topology.Topic("orders").Partitions
	parts[0].Leader, parts[0].ISR = -1, nil
	parts[0].ELR, parts[0].LastKnownELR = []int32{2, 3}, []int32{2}
	parts[1].ELR, parts[1].LastKnownELR = []int32{}, []int32{}
	r.get("/api/v1/clusters/demo/topics/orders", &raw)
	want := []string{`"elr":[2,3]`, `"last_known_elr":[2]`}
	for _, w := range want {
		if !strings.Contains(string(raw.Partitions[0]), w) {
			t.Errorf("partition 0: %s lacks %s", raw.Partitions[0], w)
		}
	}
	for _, w := range []string{`"elr":[]`, `"last_known_elr":[]`} {
		if !strings.Contains(string(raw.Partitions[1]), w) {
			t.Errorf("partition 1: %s lacks %s", raw.Partitions[1], w)
		}
	}
	if strings.Contains(string(raw.Partitions[2]), "elr") {
		t.Errorf("partition 2, not read: %s", raw.Partitions[2])
	}

	// The issue of the offline partition carries what the ELR say.
	var is struct {
		Items []struct {
			Kind string `json:"kind"`
			ELR  *struct {
				Resumable int     `json:"resumable"`
				Brokers   []int32 `json:"brokers"`
			} `json:"elr"`
		} `json:"items"`
	}
	if status := r.get("/api/v1/clusters/demo/issues", &is); status != 200 {
		t.Fatalf("issues: status %d", status)
	}
	found := false
	for _, it := range is.Items {
		if it.Kind == "partitions_offline" || it.Kind == "broker_lost" {
			if it.ELR != nil {
				found = true
				if it.ELR.Resumable != 1 || len(it.ELR.Brokers) != 2 {
					t.Errorf("%s: %+v", it.Kind, it.ELR)
				}
			}
		}
	}
	if !found {
		t.Errorf("no issue carries the ELR: %+v", is.Items)
	}
}

// The preset kafka4 announces the features of a 4.4 and a topic whose five partitions are in the
// five states of the ELR; a preset of before (small) tells neither.
func TestThePresetKafka4TellsItsFeaturesAndItsELR(t *testing.T) {
	r := rigWith(t, "clusters:\n  - id: demo\n    name: Demo\n    sim: kafka4\n")
	r.run(2)

	var sum struct {
		Features []struct {
			Name  string `json:"name"`
			Level int16  `json:"level"`
		} `json:"features"`
	}
	if status := r.get("/api/v1/clusters/demo/summary", &sum); status != 200 {
		t.Fatalf("summary: status %d", status)
	}
	got := map[string]int16{}
	for _, f := range sum.Features {
		got[f.Name] = f.Level
	}
	want := map[string]int16{"metadata.version": 33, "eligible.leader.replicas.version": 1, "group.version": 1, "share.version": 2, "streams.version": 1, "transaction.version": 2}
	if len(got) != len(want) {
		t.Errorf("features %v, want %v", got, want)
	}
	for k, v := range want {
		if got[k] != v {
			t.Errorf("feature %s: %d, want %d", k, got[k], v)
		}
	}

	var topic struct {
		Partitions []struct {
			ID           int32    `json:"id"`
			Leader       int32    `json:"leader"`
			ISR          []int32  `json:"isr"`
			ELR          *[]int32 `json:"elr"`
			LastKnownELR *[]int32 `json:"last_known_elr"`
		} `json:"partitions"`
	}
	if status := r.get("/api/v1/clusters/demo/topics/prod.paiements.ordres-v2", &topic); status != 200 || len(topic.Partitions) != 5 {
		t.Fatalf("topic: status %d, %+v", status, topic)
	}
	cases := []struct {
		leader    int32
		isr, elr  []int32
		lastKnown []int32
	}{
		{1, []int32{1, 2, 3}, []int32{}, []int32{}},
		{1, []int32{1}, []int32{2}, []int32{}},
		{-1, []int32{}, []int32{2, 3}, []int32{2}},
		{-1, []int32{}, []int32{}, []int32{1}},
		{-1, []int32{}, []int32{3}, []int32{}},
	}
	for i, w := range cases {
		p := topic.Partitions[i]
		if p.Leader != w.leader || !equalIDs(p.ISR, w.isr) || p.ELR == nil || !equalIDs(*p.ELR, w.elr) || p.LastKnownELR == nil || !equalIDs(*p.LastKnownELR, w.lastKnown) {
			t.Errorf("partition %d: %+v, want %+v", i, p, w)
		}
	}

	// The problems of the cluster say the same: 3 partitions offline of which 2 resume.
	var is struct {
		Items []struct {
			Kind string `json:"kind"`
			ELR  *struct {
				Resumable int     `json:"resumable"`
				Brokers   []int32 `json:"brokers"`
				Emptied   int     `json:"emptied"`
			} `json:"elr"`
		} `json:"items"`
	}
	r.get("/api/v1/clusters/demo/issues", &is)
	seen := map[string]bool{}
	for _, it := range is.Items {
		if it.Kind == "partitions_offline" {
			seen[it.Kind] = true
			if it.ELR == nil || it.ELR.Resumable != 2 || !equalIDs(it.ELR.Brokers, []int32{2, 3}) || it.ELR.Emptied != 1 {
				t.Errorf("offline: %+v", it.ELR)
			}
		}
		if it.Kind == "under_min_isr" {
			seen[it.Kind] = true
			if it.ELR == nil || it.ELR.Resumable != 1 || !equalIDs(it.ELR.Brokers, []int32{2}) {
				t.Errorf("under min ISR: %+v", it.ELR)
			}
		}
	}
	if len(seen) != 2 {
		t.Errorf("problems %+v", is.Items)
	}
}

// A preset of before announces no feature and reads no ELR.
func TestAPresetOfBeforeTellsNoFeatureNorELR(t *testing.T) {
	r := newRig(t)
	r.run(2)
	if _, body := r.raw("/api/v1/clusters/demo/summary"); !strings.Contains(body, `"features":null`) {
		t.Errorf("summary: %s", body)
	}
	if _, body := r.raw("/api/v1/clusters/demo/topics/orders"); strings.Contains(body, "elr") {
		t.Errorf("topic: %s", body)
	}
	if _, body := r.raw("/api/v1/clusters/demo/issues"); strings.Contains(body, `"elr"`) {
		t.Errorf("issues: %s", body)
	}
}

func equalIDs(a, b []int32) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}
