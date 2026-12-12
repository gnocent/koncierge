package clusters

import (
	"net/http"
	"slices"
	"strings"

	"koncierge/internal/api"
	"koncierge/internal/auth"
	"koncierge/internal/connect"
)

// The plugins of the Connect clusters side by side, from the background reading (connect_plugins.go): no call to Connect. Reserved to
// the operators, as the plugins are, and limited to the Connect clusters of the clusters that the caller operates.

// pluginAt is a Connect cluster and what it says of one plugin.
type pluginAt struct {
	Cluster string `json:"cluster"`
	Connect string `json:"connect"`
	Version string `json:"version,omitempty"`
}

// pluginsConnectOut is a Connect cluster of the comparison: At is the date of the reading that gave its plugins (0 when none was read,
// the cluster is then left out of the comparison), Reachable whether it answered at its last reading.
type pluginsConnectOut struct {
	Cluster   string `json:"cluster"`
	Connect   string `json:"connect"`
	At        int64  `json:"at"`
	Reachable bool   `json:"reachable"`
	Plugins   int    `json:"plugins"`
}

// pluginDiffOut is a plugin whose versions differ (Versions: the Connect clusters that say theirs) or that some Connect cluster lacks (Missing).
type pluginDiffOut struct {
	Class    string     `json:"class"`
	Type     string     `json:"type"`
	Versions []pluginAt `json:"versions"`
	Missing  []pluginAt `json:"missing"`
}

// pluginsCompareOut: Same counts the plugins at one version everywhere, a version not said counting for none. Unversioned names the plugins
// that some Connect cluster gives without a version.
type pluginsCompareOut struct {
	Connects    []pluginsConnectOut `json:"connects"`
	Differing   []pluginDiffOut     `json:"differing"`
	Same        int                 `json:"same"`
	Unversioned []string            `json:"unversioned"`
}

// pluginSet is the plugins of one Connect cluster of the comparison.
type pluginSet struct {
	at      pluginAt
	plugins []connect.Plugin
}

// comparePlugins puts the sets side by side. An empty version is "not said": it is never a difference. A plugin is in the answer when two
// versions that were said differ, or when a set lacks it while another has it. Fewer than two sets: nothing to compare.
func comparePlugins(sets []pluginSet) (differing []pluginDiffOut, same int, unversioned []string) {
	differing, unversioned = []pluginDiffOut{}, []string{}
	if len(sets) < 2 {
		return
	}
	type key struct{ class, typ string }
	var keys []key
	have := map[key]map[int][]string{}
	for i, s := range sets {
		for _, p := range s.plugins {
			k := key{p.Class, p.Type}
			if have[k] == nil {
				have[k] = map[int][]string{}
				keys = append(keys, k)
			}
			// A Connect cluster may hold several versions of one plugin: all of them count.
			if !slices.Contains(have[k][i], p.Version) {
				have[k][i] = append(have[k][i], p.Version)
			}
		}
	}
	slices.SortFunc(keys, func(a, b key) int { return strings.Compare(a.class+"\x00"+a.typ, b.class+"\x00"+b.typ) })
	for _, k := range keys {
		d := pluginDiffOut{Class: k.class, Type: k.typ, Versions: []pluginAt{}, Missing: []pluginAt{}}
		told, blank := map[string]bool{}, false
		for i, s := range sets {
			vs, ok := have[k][i]
			if !ok {
				d.Missing = append(d.Missing, pluginAt{Cluster: s.at.Cluster, Connect: s.at.Connect})
				continue
			}
			for _, v := range vs {
				if v == "" || v == "undefined" {
					blank = true
					continue
				}
				told[v] = true
				d.Versions = append(d.Versions, pluginAt{Cluster: s.at.Cluster, Connect: s.at.Connect, Version: v})
			}
		}
		if blank {
			unversioned = append(unversioned, k.class)
		}
		if len(told) > 1 || len(d.Missing) > 0 {
			differing = append(differing, d)
		} else if !blank {
			same++
		}
	}
	return
}

// connectPluginsCompare (behind api.OperatorAnywhere, whose refusal is journaled) answers the operators of at least one cluster with the plugins of the Connect clusters of those they operate.
func (h *handlers) connectPluginsCompare(w http.ResponseWriter, r *http.Request) {
	me := h.s.User(r)
	out := pluginsCompareOut{Connects: []pluginsConnectOut{}}
	var sets []pluginSet
	for _, c := range h.reg.List() {
		if me.RoleOn(c.Cfg.ID) != auth.RoleOperator {
			continue
		}
		for _, cc := range c.connects {
			rd := cc.snapshot()
			out.Connects = append(out.Connects, pluginsConnectOut{Cluster: c.Cfg.ID, Connect: cc.cfg.Name, At: rd.pluginsAt, Reachable: rd.tried && rd.err == nil, Plugins: len(rd.plugins)})
			if rd.pluginsAt != 0 {
				sets = append(sets, pluginSet{at: pluginAt{Cluster: c.Cfg.ID, Connect: cc.cfg.Name}, plugins: rd.plugins})
			}
		}
	}
	out.Differing, out.Same, out.Unversioned = comparePlugins(sets)
	api.WriteJSON(w, http.StatusOK, out)
}
