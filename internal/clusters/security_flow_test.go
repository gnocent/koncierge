package clusters

import (
	"testing"
)

type flowPage struct {
	State      string `json:"state"`
	Total      int    `json:"total"`
	Principals []struct {
		ID    string `json:"id"`
		Count int    `json:"count"`
	} `json:"principals"`
	Links []struct {
		From  string `json:"from"`
		To    string `json:"to"`
		Count int    `json:"count"`
	} `json:"links"`
}

func TestSecurityFlowFollowsTheFiltersOfTheACLs(t *testing.T) {
	r := rigWith(t, securitySim)
	var all, deny, list aclPage
	var f, fd flowPage
	r.get("/api/v1/clusters/demo/security/acls?limit=1000", &all)
	if status := r.get("/api/v1/clusters/demo/security/flow", &f); status != 200 || f.State != "ok" || f.Total != all.Total || len(f.Principals) == 0 || len(f.Links) == 0 {
		t.Fatalf("flow: %d %+v (%d ACLs)", status, f, all.Total)
	}
	r.get("/api/v1/clusters/demo/security/acls?limit=1000&permission=deny", &deny)
	r.get("/api/v1/clusters/demo/security/flow?permission=deny", &fd)
	if fd.Total != deny.Total {
		t.Errorf("deny: %d against %d", fd.Total, deny.Total)
	}
	r.get("/api/v1/clusters/demo/security/acls?limit=1000&type=group&operation=Read", &list)
	var fg flowPage
	r.get("/api/v1/clusters/demo/security/flow?type=group&operation=Read", &fg)
	if fg.Total != list.Total {
		t.Errorf("group: %d against %d", fg.Total, list.Total)
	}
	if status := r.get("/api/v1/clusters/demo/security/flow?type=nope", nil); status != 400 {
		t.Errorf("bad type: %d", status)
	}
}

func TestSecurityFlowAddsNoReadingOfTheCluster(t *testing.T) {
	r := rigWith(t, securitySim)
	src := &counting{Source: r.c.src}
	r.c.src = src
	for _, path := range []string{"security/acls", "security/flow", "security/flow?type=group"} {
		if status := r.get("/api/v1/clusters/demo/"+path, nil); status != 200 {
			t.Fatalf("%s: %d", path, status)
		}
	}
	if n := src.acls.Load(); n != 1 {
		t.Errorf("%d readings of the ACLs for three requests", n)
	}
}
