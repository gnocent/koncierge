package clusters

import (
	"encoding/json"
	"slices"
	"strconv"
	"strings"
	"testing"

	"koncierge/internal/auth/ldaptest"
	"koncierge/internal/store"
)

// alertRoleRig opens one episode on each of a, b and c of the roles rig (alice operates a, reads b, has
// nothing on c) and gives their ids.
func alertRoleRig(t *testing.T) (*rolesRig, map[string]int64) {
	t.Helper()
	r := newRolesRig(t)
	ids := map[string]int64{}
	for _, c := range []string{"a", "b", "c"} {
		a := store.Alert{Cluster: c, ID: "p", Kind: "machine_lost", Severity: "warn", Subject: "p", Total: 1, Since: 1}
		if err := r.st.PutAlert(t.Context(), a); err != nil {
			t.Fatal(err)
		}
		n, err := r.st.EnsureEpisode(t.Context(), a)
		if err != nil {
			t.Fatal(err)
		}
		ids[c] = n
	}
	return r, ids
}

func clustersOf(t *testing.T, body string, key string, field string) []string {
	t.Helper()
	var out map[string]json.RawMessage
	if err := json.Unmarshal([]byte(body), &out); err != nil {
		t.Fatal(err)
	}
	var list []map[string]any
	if err := json.Unmarshal(out[key], &list); err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, v := range list {
		got = append(got, v[field].(string))
	}
	slices.Sort(got)
	return got
}

// The reads of the alerts follow the roles: a cluster without a role is as if it did not exist, the list of
// all the clusters is cut to those the caller sees, and an episode asked under another cluster is not found.
func TestAlertRoleReads(t *testing.T) {
	r, ids := alertRoleRig(t)
	alice := r.must("alice", ldaptest.AlicePassword)

	status, body := alice.do("GET", "/api/v1/alerts", nil)
	if status != 200 || !slices.Equal(clustersOf(t, body, "items", "cluster"), []string{"a", "b"}) {
		t.Errorf("all: %d %s", status, body)
	}
	status, body = alice.do("GET", "/api/v1/alerts/history", nil)
	if status != 200 || !slices.Equal(clustersOf(t, body, "episodes", "cluster"), []string{"a", "b"}) {
		t.Errorf("history of all: %d %s", status, body)
	}
	for _, path := range []string{"/api/v1/alerts?cluster=c", "/api/v1/alerts/history?cluster=c",
		"/api/v1/alerts/episodes/" + strconv.FormatInt(ids["c"], 10) + "?cluster=c",
		"/api/v1/alerts/episodes/" + strconv.FormatInt(ids["c"], 10) + "?cluster=a", // c's episode under a's name
		"/api/v1/alerts/episodes/" + strconv.FormatInt(ids["b"], 10) + "?cluster=a",
	} {
		if status, body := alice.do("GET", path, nil); status != 404 {
			t.Errorf("%s: %d %s", path, status, body)
		}
	}
	if status, body := alice.do("GET", "/api/v1/alerts/episodes/"+strconv.FormatInt(ids["b"], 10)+"?cluster=b", nil); status != 200 {
		t.Errorf("a cluster she reads: %d %s", status, body)
	}
	// The answer for an episode that is not there is the answer for one she may not see.
	_, gone := alice.do("GET", "/api/v1/alerts/episodes/99999?cluster=a", nil)
	_, hidden := alice.do("GET", "/api/v1/alerts/episodes/"+strconv.FormatInt(ids["c"], 10)+"?cluster=a", nil)
	if gone != hidden {
		t.Errorf("one answer for both: %q and %q", gone, hidden)
	}
}

// A reader notes a view, only an operator of the cluster takes an alert, and an id of another cluster takes
// nothing, not even the ones of the cluster that were right.
func TestAlertSeenAndTakeRoles(t *testing.T) {
	r, ids := alertRoleRig(t)
	alice := r.must("alice", ldaptest.AlicePassword) // operates a, reads b, nothing on c
	seen := func(c string) string { return "/api/v1/alerts/episodes/" + strconv.FormatInt(ids[c], 10) + "/seen" }

	for c, want := range map[string]int{"a": 200, "b": 200, "c": 404} {
		if status, body := alice.do("POST", seen(c), map[string]any{}); status != want {
			t.Errorf("seen on %s: %d %s", c, status, body)
		}
	}
	if status, body := alice.do("POST", seen("a"), map[string]any{}); status != 200 || body != "{\"first\":false}\n" && body != "{\"first\":false}" {
		t.Errorf("second view: %d %q", status, body)
	}
	if got, _ := r.st.SeenBy(t.Context(), []int64{ids["a"], ids["b"], ids["c"]}); len(got[ids["a"]]) != 1 || len(got[ids["b"]]) != 1 || len(got[ids["c"]]) != 0 {
		t.Errorf("views: %+v", got)
	}

	take := func(cluster string, id []int64, note string) int {
		status, _ := alice.do("POST", "/api/v1/alerts/take", map[string]any{"cluster": cluster, "ids": id, "note": note})
		return status
	}
	if s := take("b", []int64{ids["b"]}, "mine"); s != 403 { // she only reads b
		t.Errorf("reader take: %d", s)
	}
	if s := take("c", []int64{ids["c"]}, "mine"); s != 404 {
		t.Errorf("no role: %d", s)
	}
	// The operator of a with an id of b: nothing is taken, the right one included.
	if s := take("a", []int64{ids["a"], ids["b"]}, "mine"); s != 409 {
		t.Errorf("an id of another cluster: %d", s)
	}
	if e, _ := r.st.EpisodeByID(t.Context(), ids["a"]); e.TakenBy != "" {
		t.Errorf("a was taken: %+v", e)
	}
	for name, note := range map[string]string{"empty": "  ", "long": strings.Repeat("é", 201)} {
		if s := take("a", []int64{ids["a"]}, note); s != 400 {
			t.Errorf("%s word: %d", name, s)
		}
	}
	if s := take("a", []int64{ids["a"]}, "on it"); s != 200 {
		t.Fatalf("take: %d", s)
	}
	e, _ := r.st.EpisodeByID(t.Context(), ids["a"])
	if e.TakenBy != "alice" || e.TakenNote != "on it" {
		t.Errorf("%+v", e)
	}
	entries, _ := r.st.AuditsOf(t.Context(), "a/", 10, 0)
	if len(entries) != 1 || entries[0].Action != "alert.take" {
		t.Errorf("audit: %+v", entries)
	}
}
