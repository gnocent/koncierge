package clusters

import (
	"slices"
	"testing"

	"koncierge/internal/sim"
	"koncierge/internal/source"
)

// The preset split31 gives the verdicts that the mock-up shows once a day of rates is held: the mean rates that the seed of the
// end-to-end tests writes in the history are put in the memory of the rates directly.
func TestPartitioningOfThePresetSplit31(t *testing.T) {
	r := rigWith(t, "clusters:\n  - id: demo\n    name: Demo\n    sim: split31\n    actions: {enabled: true}\n")
	r.run(60) // the lag of the group of the profiles must have grown over a window of samples
	topo := r.c.coll.Latest().Topology
	means := map[string]float64{}
	for _, d := range sim.Split31Plan() {
		tp := topo.Topic(d.Topic)
		sum := float64(len(tp.Partitions))
		if d.Weights != nil {
			sum = 0
			for _, w := range d.Weights {
				sum += w
			}
		}
		for _, p := range tp.Partitions {
			share := 1 / float64(len(tp.Partitions))
			if d.Weights != nil {
				share = d.Weights[p.ID] / sum
			}
			means[source.PartitionKey(d.Topic, p.ID)] = d.Rate * share
		}
	}
	at := r.c.coll.Latest().Offsets.At / 1000
	r.c.rates.mu.Lock()
	r.c.rates.at, r.c.rates.means, r.c.rates.meansMoving = at, means, false
	r.c.rates.mu.Unlock()

	var v partitioningView
	if status := r.get("/api/v1/clusters/demo/partitioning", &v); status != 200 {
		t.Fatalf("status %d", status)
	}
	row := func(rows []partRow, name string) *partRow {
		for i := range rows {
			if rows[i].Topic == name {
				return &rows[i]
			}
		}
		return nil
	}
	if u := row(v.Under, "clics.web"); u == nil || len(u.Reasons) == 0 || u.Reasons[0].Kind != "rate" || u.Proposal == nil || u.Proposal.Kind != "add" || u.Proposal.Partitions%12 != 0 {
		t.Errorf("clics.web: %+v", u)
	}
	if o := row(v.Over, "audit.connexions"); o == nil || o.Proposal == nil || o.Proposal.Kind != "copy" || o.Proposal.Partitions != 12 || o.Shares == nil {
		t.Errorf("audit.connexions: %+v", o)
	}
	if u := row(v.Under, "fraude.alertes"); u == nil {
		t.Errorf("fraude.alertes (one partition, 5,200 msg/s) is not under partitioned")
	}
	// Compacted and co-partitioned: under partitioned by their group, and only a new topic is proposed, with both warnings.
	for _, name := range []string{"profils.clients", "profils.evenements"} {
		u := row(v.Under, name)
		if u == nil || u.Proposal == nil || u.Proposal.Kind != "new_topic" {
			t.Errorf("%s: %+v", name, u)
			continue
		}
		if !slices.Contains(u.Proposal.Warnings, "compacted") || !slices.Contains(u.Proposal.Warnings, "copartitioned") {
			t.Errorf("%s: warnings %v", name, u.Proposal.Warnings)
		}
	}
	for _, c := range v.Concentrated {
		if c.Topic == "rapprochement.lots" {
			if c.Brokers != 4 {
				t.Errorf("rapprochement.lots: %+v", c)
			}
			goto found
		}
	}
	t.Errorf("rapprochement.lots is not concentrated: %+v", v.Concentrated)
found:
	if v.Header.RuleBroken == 0 {
		t.Errorf("hors-regle.demandes keeps the rule of the racks: %+v", v.Header)
	}
	var d distribution
	r.get("/api/v1/clusters/demo/topics/commandes.validees/distribution", &d)
	for _, a := range d.Axes {
		if a.Key == "produced" && (a.Skew == nil || *a.Skew < 4 || a.Level != "orange") {
			t.Errorf("commandes.validees produced: %+v", a)
		}
	}
	var list struct {
		Items []splitRow `json:"items"`
	}
	r.get("/api/v1/clusters/demo/topics?limit=500&nature=user", &list)
	want := map[string]string{"profils.clients": "under", "profils.evenements": "under", "correct.equilibre": "fine", "referentiel.agences": "unknown"}
	for _, o := range list.Items {
		if w, ok := want[o.Name]; ok {
			if o.Split != w {
				t.Errorf("%s: split %q, want %q", o.Name, o.Split, w)
			}
			delete(want, o.Name)
		}
	}
	if len(want) > 0 {
		t.Errorf("topics missing from the list: %v", want)
	}
}
