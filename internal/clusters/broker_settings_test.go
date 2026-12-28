package clusters

import (
	"fmt"
	"slices"
	"testing"
)

func TestBrokerSettingsRoute(t *testing.T) {
	r := rigWith(t, "clusters:\n  - id: demo\n    name: Demo\n    sim: small\n")
	r.run(2)
	r.c.coll.CollectReleases(r.ctx) // the defaults are those of a release known
	before := r.clk.Now()
	r.run(2)
	if err := r.sim.SetBrokerConfig(2, "num.io.threads", "17"); err != nil {
		t.Fatal(err)
	}
	r.run(2)
	read := func(path string) (brokerSettingsAnswer, map[string]brokerSetting) {
		t.Helper()
		var a brokerSettingsAnswer
		if st := r.get("/api/v1/clusters/demo"+path, &a); st != 200 {
			t.Fatalf("GET %s: %d", path, st)
		}
		by := map[string]brokerSetting{}
		for _, s := range a.Settings {
			by[s.Key] = s
		}
		return a, by
	}
	a, by := read("/brokers/2/settings")
	if !a.Live || !a.Complete || a.ReadAt == 0 || a.Failed != nil || a.Counts["apart"] == 0 || a.Counts["masked"] == 0 {
		t.Errorf("head: %+v %v", a.ReadAt, a.Counts)
	}
	s := by["num.io.threads"]
	if s.State != "apart" || s.Value == nil || *s.Value != "17" || s.Default == nil || s.Hot == nil || s.Domain != "network" || s.Readable == nil ||
		len(s.Held) != 2 || !slices.Equal(s.Held[1].Brokers, []int32{2}) {
		t.Errorf("the key set apart: %+v", s)
	}
	if p := by["ssl.keystore.password"]; p.State != "masked" || p.Value != nil || p.Default != nil || p.Held != nil || p.Readable != nil {
		t.Errorf("a secret: %+v", p)
	}
	if p := by["ssl.keystore.location"]; !p.Path || p.State != "own" || p.Value == nil || p.Default != nil {
		t.Errorf("a path: %+v", p)
	}
	past, by := read(fmt.Sprintf("/brokers/2/settings?at=%d", before.UnixMilli()))
	if past.Live || past.Complete || len(past.Settings) == 0 || len(past.Settings) >= len(a.Settings) {
		t.Errorf("past: live=%v complete=%v %d of %d", past.Live, past.Complete, len(past.Settings), len(a.Settings))
	}
	if _, ok := by["ssl.keystore.location"]; ok {
		t.Error("a path is kept")
	}
	if st := r.get("/api/v1/clusters/demo/brokers/999/settings", nil); st != 404 {
		t.Errorf("unknown broker: %d", st)
	}
}
