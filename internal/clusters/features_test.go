package clusters

import (
	"strings"
	"testing"

	"koncierge/internal/kafkaclient"
)

// The summary lists the finalized features by name, with the name of the level of
// metadata.version; the features that the cluster did not tell give null, not an empty list.
func TestTheSummaryListsTheFinalizedFeaturesAndSaysNullWhenUnread(t *testing.T) {
	r := newRig(t)
	r.run(2)

	status, body := r.raw("/api/v1/clusters/demo/summary")
	if status != 200 || !strings.Contains(body, `"features":null`) {
		t.Fatalf("features not read: %d %s", status, body)
	}

	r.c.coll.Latest().Topology.Features = &kafkaclient.Features{
		At: 1,
		Levels: map[string]int16{
			"share.version": 2, "metadata.version": 33, "eligible.leader.replicas.version": 1, "streams.version": 1,
		},
		MetadataVersion: "4.4-IV2",
	}
	var sum struct {
		Features []struct {
			Name      string `json:"name"`
			Level     int16  `json:"level"`
			LevelName string `json:"level_name"`
		} `json:"features"`
	}
	if status := r.get("/api/v1/clusters/demo/summary", &sum); status != 200 {
		t.Fatalf("status %d", status)
	}
	var got []string
	for _, f := range sum.Features {
		got = append(got, f.Name)
		if (f.Name == "metadata.version") != (f.LevelName != "") || (f.Name == "metadata.version" && (f.Level != 33 || f.LevelName != "4.4-IV2")) {
			t.Errorf("feature %+v", f)
		}
	}
	if want := "eligible.leader.replicas.version metadata.version share.version streams.version"; strings.Join(got, " ") != want {
		t.Errorf("features %q, want %q", strings.Join(got, " "), want)
	}

	// Read, but none finalized: an empty list, not null.
	r.c.coll.Latest().Topology.Features = &kafkaclient.Features{At: 1, Levels: map[string]int16{}}
	if _, body := r.raw("/api/v1/clusters/demo/summary"); !strings.Contains(body, `"features":[]`) {
		t.Errorf("features read and empty: %s", body)
	}
}
