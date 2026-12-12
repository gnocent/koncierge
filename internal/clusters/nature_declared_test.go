package clusters

import (
	"testing"

	"koncierge/internal/config"
)

// A topic that a Connect cluster declares is of the nature connect, in the list (also as a filter) and on its page, whatever its
// name; the set is computed once for the whole list, never once per topic; the other topics keep their nature.
func TestADeclaredTopicIsOfTheNatureConnect(t *testing.T) {
	r, _ := retardRig(t)
	type list struct {
		Items []struct {
			Name   string `json:"name"`
			Nature string `json:"nature"`
		} `json:"items"`
	}
	var l list
	if s := r.get("/api/v1/clusters/demo/topics?limit=500&nature=user", &l); s != 200 || len(l.Items) < 3 {
		t.Fatalf("topics: %d, %d items", s, len(l.Items))
	}
	name, other := l.Items[0].Name, l.Items[1].Name
	r.c.connects[0].cfg.InternalTopics = config.ConnectInternalTopics{Config: name, Offsets: "absent-o", Status: "absent-s"}

	before := declaredRuns.Load()
	var all list
	if s := r.get("/api/v1/clusters/demo/topics?limit=500&nature=all", &all); s != 200 {
		t.Fatalf("topics: %d", s)
	}
	if n := declaredRuns.Load() - before; n != 1 {
		t.Errorf("the declared set was computed %d times for one list of %d topics, want 1", n, len(all.Items))
	}
	got := map[string]string{}
	for _, it := range all.Items {
		got[it.Name] = it.Nature
	}
	if got[name] != NatureConnect || got[other] != NatureUser {
		t.Errorf("natures: %s=%q (want connect), %s=%q (want user)", name, got[name], other, got[other])
	}
	var f list
	r.get("/api/v1/clusters/demo/topics?limit=500&nature=connect", &f)
	found := false
	for _, it := range f.Items {
		found = found || it.Name == name
	}
	if !found {
		t.Errorf("filter nature=connect lacks %s: %+v", name, f.Items)
	}
	var page struct {
		Summary struct {
			Nature string `json:"nature"`
		} `json:"summary"`
	}
	if s := r.get("/api/v1/clusters/demo/topics/"+name, &page); s != 200 || page.Summary.Nature != NatureConnect {
		t.Errorf("page of %s: %d, nature %q", name, s, page.Summary.Nature)
	}
}

// The distribution of the partitions follows the same nature: a declared topic leaves the user topics and is found among the
// topics of the nature connect.
func TestPartitioningFollowsTheDeclaredNature(t *testing.T) {
	r := newRig(t)
	r.run(4)
	has := func(rows []heavyRow, name string) bool {
		for _, h := range rows {
			if h.Topic == name {
				return true
			}
		}
		return false
	}
	var all partitioningView
	r.get("/api/v1/clusters/demo/partitioning?nature=all", &all)
	if len(all.Heaviest.Size) == 0 {
		t.Fatal("no topic with a size")
	}
	name := all.Heaviest.Size[0].Topic
	r.c.connects = append(r.c.connects, &connectCluster{cfg: config.Connect{Name: "k", InternalTopics: config.ConnectInternalTopics{Config: name, Offsets: "absent-o", Status: "absent-s"}}})
	var user, conn partitioningView
	r.get("/api/v1/clusters/demo/partitioning?nature=user", &user)
	r.get("/api/v1/clusters/demo/partitioning?nature=connect", &conn)
	if has(user.Heaviest.Size, name) || !has(conn.Heaviest.Size, name) {
		t.Errorf("%s declared: among the user topics %v, among the connect topics %v (want false, true)", name, has(user.Heaviest.Size, name), has(conn.Heaviest.Size, name))
	}
}
