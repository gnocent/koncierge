package clusters

import (
	"net/http"
	"slices"
	"sort"
	"strconv"
	"time"

	"koncierge/internal/api"
	"koncierge/internal/dashboard"
)

type catalogueObject struct {
	Name  string `json:"name"`
	Count int    `json:"count"`
	// Names are the names of the objects, sorted, when there are no more than limits.selection of them.
	Names []string `json:"names,omitempty"`
}

type catalogueMeasure struct {
	Name      string `json:"name"`
	Object    string `json:"object"`
	Unit      string `json:"unit"`
	Family    string `json:"family"`
	Series    bool   `json:"series"`
	Agent     string `json:"agent"`
	Available bool   `json:"available"`
	Usual     bool   `json:"usual"`
}

type catalogueForm struct {
	Name       string        `json:"name"`
	Min        dashboardSize `json:"min"`
	Default    dashboardSize `json:"default"`
	Max        dashboardSize `json:"max"`
	MinObjects int           `json:"min_objects"`
	MaxObjects int           `json:"max_objects"`
	Sum        bool          `json:"sum"`
	// Group is the family of the menu: now, time, compare or structure.
	Group string `json:"group"`
	// Objects and Windows are those under which the form can be admitted (see formReach).
	Objects []string `json:"objects"`
	Windows []string `json:"windows"`
}

type catalogueLimits struct {
	Blocks    int `json:"blocks"`
	Rows      int `json:"rows"`
	Selection int `json:"selection"`
}

// catalogueAnswer is what a block can be made of, for one cluster: the objects it has, the measures and whether their
// agent is there, the forms, the windows its history allows.
type catalogueAnswer struct {
	Objects    []catalogueObject  `json:"objects"`
	Measures   []catalogueMeasure `json:"measures"`
	Forms      []catalogueForm    `json:"forms"`
	Windows    []string           `json:"windows"`
	MaxWindow  string             `json:"max_window"`
	Reduces    []string           `json:"reduces"`
	Selections []string           `json:"selections"`
	Limits     catalogueLimits    `json:"limits"`
}

// dashboardCatalogue answers the catalogue of the dashboard for a cluster: the one of the route, or ?cluster= on the
// global dashboard (which the caller must see).
func (h *handlers) dashboardCatalogue(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if id == "" {
		if id = r.URL.Query().Get("cluster"); id == "" {
			h.s.Fail(w, r, api.BadRequest("cluster is required on the global dashboard"))
			return
		}
	}
	if !h.visible(r, id) {
		h.s.Fail(w, r, api.NotFound("not accessible"))
		return
	}
	c, _ := h.reg.Get(id)
	out := catalogueAnswer{
		Objects: []catalogueObject{}, Measures: make([]catalogueMeasure, 0, len(dashboard.Measures)),
		Forms: make([]catalogueForm, 0, len(dashboard.Forms)), Windows: dashboard.Windows,
		Reduces: dashboard.Reduces, Selections: dashboard.Selections,
		Limits: catalogueLimits{dashboard.MaxBlocks, dashboard.MaxRows, dashboard.MaxSelection},
	}
	brokersOn, hostsOn := false, false
	if c.coll != nil {
		a := c.coll.Agents()
		brokersOn, hostsOn = a.BrokersOn, a.HostsOn
	}
	for _, o := range dashboard.Objects {
		if o == dashboard.ObjCluster {
			out.Objects = append(out.Objects, catalogueObject{Name: o, Count: 1})
			continue
		}
		var names []string
		if c.coll != nil {
			if snap := c.coll.Latest(); snap.Topology != nil || o == dashboard.ObjHost {
				names = slices.Clone(existingNames(c, snap, o))
			}
		}
		co := catalogueObject{Name: o, Count: len(names)}
		if len(names) <= dashboard.MaxSelection {
			sortNames(o, names)
			co.Names = names
		}
		out.Objects = append(out.Objects, co)
	}
	for _, m := range dashboard.Measures {
		avail := true
		switch m.Agent {
		case dashboard.AgentBroker:
			avail = brokersOn
		case dashboard.AgentHost:
			avail = hostsOn
		}
		out.Measures = append(out.Measures, catalogueMeasure{m.Name, m.Object, m.Unit, m.Family, m.Series, m.Agent, avail, m.Usual})
	}
	for _, f := range dashboard.Forms {
		objs, wins := formReach(f.Name)
		out.Forms = append(out.Forms, catalogueForm{f.Name, dashboardSize(f.Min), dashboardSize(f.Default), dashboardSize(f.Max), f.MinObjects, f.MaxObjects, f.Sum, f.Group, objs, wins})
	}
	out.MaxWindow = maxWindowOf(c.Cfg.Retention.Aggregates)
	api.WriteJSON(w, http.StatusOK, out)
}

// maxWindowOf is the longest window that a history of that length covers; "now" needs none.
func maxWindowOf(keep time.Duration) string {
	best := dashboard.Windows[0]
	for _, w := range dashboard.Windows {
		if dashboard.WindowLen(w) <= keep {
			best = w
		}
	}
	return best
}

// sortNames sorts the names of an object: the brokers by id, the others by name.
func sortNames(object string, names []string) {
	if object == dashboard.ObjBroker {
		sort.Slice(names, func(i, j int) bool {
			a, _ := strconv.Atoi(names[i])
			b, _ := strconv.Atoi(names[j])
			return a < b
		})
		return
	}
	sort.Strings(names)
}

// formReach lists the objects and the windows under which a form can be admitted, by asking dashboard.Allowed for each
// object, each measure of the object (and none) and each window: an object is kept when one measure and one window pass,
// a window when one object and one measure pass. Both come in the order of the lists of the package.
func formReach(form string) (objects, windows []string) {
	objects, windows = []string{}, []string{}
	seenWindow := map[string]bool{}
	for _, o := range dashboard.Objects {
		measures := []string{""}
		for _, m := range dashboard.Measures {
			if m.Object == o {
				measures = append(measures, m.Name)
			}
		}
		ok := false
		for _, m := range measures {
			for _, w := range dashboard.Windows {
				if dashboard.Allowed(form, o, m, w) == nil {
					ok = true
					seenWindow[w] = true
				}
			}
		}
		if ok {
			objects = append(objects, o)
		}
	}
	for _, w := range dashboard.Windows {
		if seenWindow[w] {
			windows = append(windows, w)
		}
	}
	return objects, windows
}
