package clusters

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"koncierge/internal/auth"
	"koncierge/internal/connect"
	connectfake "koncierge/internal/connect/fake"
)

// The plugins of the Connect clusters of the clusters that the caller operates, side by side: a version said by two clusters that differ,
// a plugin that one lacks, a version not said that is no difference; a reader of every cluster is refused, an operator of one sees one.
func TestThePluginsOfTheConnectClustersAreComparedForTheOperators(t *testing.T) {
	fa, fb := connectfake.Demo(), connectfake.Demo()
	fa.AddPlugin(connectfake.Plugin{Class: "x.Elastic", Type: "sink", Version: "1.0"})
	fb.AddPlugin(connectfake.Plugin{Class: "x.Elastic", Type: "sink", Version: "2.0"})
	fa.AddPlugin(connectfake.Plugin{Class: "x.OnlyA", Type: "sink", Version: "1.0"})
	fa.AddPlugin(connectfake.Plugin{Class: "x.NoVersion", Type: "sink"})
	fb.AddPlugin(connectfake.Plugin{Class: "x.NoVersion", Type: "sink", Version: "3.0"})
	sa, sb := httptest.NewServer(fa), httptest.NewServer(fb)
	t.Cleanup(sa.Close)
	t.Cleanup(sb.Close)
	r := newCrossRig(t, crossOpts{
		aExtra: fmt.Sprintf(", connect: [{name: ca, urls: ['%s']}]", sa.URL),
		bExtra: fmt.Sprintf(", connect: [{name: cb, urls: ['%s']}]", sb.URL),
	})
	r.a.readConnects(r.ctx, true)
	r.b.readConnects(r.ctx, true)
	r.roles.addLocal("lea", auth.RoleReader, nil)
	lea := r.roles.must("lea", localPassword)

	get := func(who *person) (int, pluginsCompareOut) {
		status, body := who.do("GET", "/api/v1/connect-plugins", nil)
		var out pluginsCompareOut
		if status == 200 {
			if err := json.Unmarshal([]byte(body), &out); err != nil {
				t.Fatalf("%s: %v", body, err)
			}
		}
		return status, out
	}
	status, out := get(r.olga)
	if status != 200 || len(out.Connects) != 2 {
		t.Fatalf("olga: %d %+v", status, out)
	}
	by := map[string]pluginDiffOut{}
	for _, d := range out.Differing {
		by[d.Class] = d
	}
	if d := by["x.Elastic"]; len(d.Versions) != 2 || len(d.Missing) != 0 {
		t.Errorf("two versions: %+v", d)
	}
	if d := by["x.OnlyA"]; len(d.Missing) != 1 || d.Missing[0].Connect != "cb" {
		t.Errorf("a plugin that cb lacks: %+v", d)
	}
	if _, ok := by["x.NoVersion"]; ok || !slices.Contains(out.Unversioned, "x.NoVersion") {
		t.Errorf("a version not said is no difference: %v, unversioned %v", by["x.NoVersion"], out.Unversioned)
	}
	if out.Same == 0 {
		t.Errorf("the plugins that both have at one version: %d", out.Same)
	}
	// Sam operates a and reads b: one Connect cluster, nothing to compare with.
	if status, out = get(r.sam); status != 200 || len(out.Connects) != 1 || out.Connects[0].Cluster != "a" || len(out.Differing) != 0 {
		t.Errorf("sam: %d %+v", status, out)
	}
	if status, _ = get(lea); status != 403 {
		t.Errorf("a reader: %d", status)
	}
}

// The refusal of a reader on the comparison is journaled (auth.denied) by the guard of the route.
func TestTheRefusalOfAReaderOnThePluginsComparisonIsJournaled(t *testing.T) {
	r := newCrossRig(t, crossOpts{})
	r.roles.addLocal("lea", auth.RoleReader, nil)
	lea := r.roles.must("lea", localPassword)
	if status, _ := lea.do("GET", "/api/v1/connect-plugins", nil); status != 403 {
		t.Fatalf("a reader: %d", status)
	}
	all, err := r.st.Audits(context.Background(), 50, 0)
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range all {
		if e.Action == "auth.denied" && strings.Contains(string(e.Details), "/api/v1/connect-plugins") {
			return
		}
	}
	t.Error("no auth.denied line for the refused comparison")
}

// Two versions of one plugin in a Connect cluster both count, and a plugin whose version a Connect cluster does not say is not "the same".
func TestComparePluginsKeepsEveryVersionAndDoesNotCountABlankAsSame(t *testing.T) {
	pl := func(v ...string) []connect.Plugin {
		var out []connect.Plugin
		for _, x := range v {
			out = append(out, connect.Plugin{Class: "a.B", Type: "sink", Version: x})
		}
		return out
	}
	set := func(name string, p []connect.Plugin) pluginSet {
		return pluginSet{at: pluginAt{Cluster: "c", Connect: name}, plugins: p}
	}
	diff, same, _ := comparePlugins([]pluginSet{set("x", pl("1.0", "2.0")), set("y", pl("1.0"))})
	if len(diff) != 1 || same != 0 {
		t.Errorf("a Connect with 1.0 and 2.0 against one with 1.0: differing %d, same %d, want 1 and 0", len(diff), same)
	}
	diff, same, un := comparePlugins([]pluginSet{set("x", pl("1.0")), set("y", pl(""))})
	if len(diff) != 0 || same != 0 || len(un) != 1 {
		t.Errorf("a version not said: differing %d, same %d, unversioned %v, want 0, 0 and one", len(diff), same, un)
	}
}
