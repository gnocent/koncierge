package clusters

import (
	"net/http"
	"slices"
	"strings"
	"time"

	"koncierge/internal/api"
	"koncierge/internal/auth"
	"koncierge/internal/config"
	"koncierge/internal/diag"
	"koncierge/internal/remedy"
)

// remedySet is what one pass that read the cluster says to do about its problems, and when it did.
type remedySet struct {
	At    int64
	Items []Remedy
}

func registerRemedies(s *api.Server, h *handlers) {
	s.Handle("GET /api/v1/clusters/{id}/remedies", api.Reader, h.remedies)
	s.Handle("GET /api/v1/remedies/catalog", api.Reader, h.remedyCatalog)
}

// Why a reader cannot act.
const (
	actReasonRole   = "role"
	actReasonClosed = "actions_closed"
)

// Procedure is a link of the team to what it does about a problem (alerts.procedures): a wiki page, the channel of the on-call.
type Procedure struct {
	Kind  string `json:"kind,omitempty"`
	Label string `json:"label"`
	URL   string `json:"url"`
}

type remediesOut struct {
	Issue  string `json:"issue"`
	Kind   string `json:"kind"`
	Class  string `json:"class"`
	PassAt int64  `json:"pass_at,omitempty"`
	Stale  bool   `json:"stale,omitempty"`
	// Unseen: the last pass has not seen the problem yet; the entries are the text of the catalog, with no figure and no gesture.
	Unseen bool `json:"unseen,omitempty"`
	// Approval: a gesture of the box waits for an approval on this cluster (the foot says it).
	Approval bool          `json:"approval,omitempty"`
	Entries  []RemedyEntry `json:"entries"`
	// More counts the objects of the problem past the five that have a gesture.
	More       int         `json:"more,omitempty"`
	Procedures []Procedure `json:"procedures"`
	CanAct     bool        `json:"can_act"`
	ActReason  string      `json:"act_reason,omitempty"`
}

// SetProcedures gives the registry alerts.procedures, the links of the team shown under "what to do"; a copy, replaced whole.
func (r *Registry) SetProcedures(list []config.Procedure) {
	cp := slices.Clone(list)
	r.procedures.Store(&cp)
}

// ProceduresFor gives the links of the team for a kind of problem, those of the kind first, then those for every problem.
func (r *Registry) ProceduresFor(kind string) []Procedure {
	out := []Procedure{}
	list := r.procedures.Load()
	if list == nil {
		return out
	}
	seen := map[string]bool{}
	for _, own := range []bool{true, false} {
		for _, p := range *list {
			// An address that serves a kind and every kind shows once, under the kind.
			if ((p.Kind == kind && own) || (p.Kind == "" && !own)) && !seen[p.URL] {
				seen[p.URL] = true
				out = append(out, Procedure{p.Kind, p.Label, p.URL})
			}
		}
	}
	return out
}

// kindOfIssue is the genre in the identifier of a problem: its kind, then perhaps ":" and its subject.
func kindOfIssue(id string) string {
	k, _, _ := strings.Cut(id, ":")
	return k
}

// remedies answers, for a problem, what to do about it as the last pass that read the cluster says it; with code and item, the
// gesture of one object. A problem that the pass has not seen yet has the text of the catalog, with no value and no gesture.
func (h *handlers) remedies(w http.ResponseWriter, r *http.Request) {
	c, ok := h.cluster(w, r)
	if !ok {
		return
	}
	q := r.URL.Query()
	id, code, item := q.Get("issue"), q.Get("code"), q.Get("item")
	kind := kindOfIssue(id)
	if len(remedy.For(kind)) == 0 {
		h.s.Fail(w, r, api.BadRequest("issue: not the identifier of a problem that Koncierge recognises"))
		return
	}
	set := c.remedies.Load()
	var found *Remedy
	if set != nil {
		if i := slices.IndexFunc(set.Items, func(x Remedy) bool { return x.Issue == id }); i >= 0 {
			found = &set.Items[i]
		}
	}
	if code != "" {
		h.remedyGesture(w, r, found, code, item)
		return
	}
	out := remediesOut{Issue: id, Kind: kind, Procedures: h.reg.ProceduresFor(kind)}
	if found != nil {
		out.Class, out.Entries, out.PassAt = found.Class, found.Entries, set.At
		out.More = max(found.Total-maxGestures, 0)
	} else {
		out.Unseen = true
		out.Class = classOf(diag.Issue{Kind: kind}, time.Now().UnixMilli())
		if m := c.fleetNow(); m != nil {
			// The problem is on the home screen already (the pass of the cluster is not the one that reads it): its own class.
			if i := slices.IndexFunc(m.Issues, func(x FleetIssue) bool { return x.ID == id }); i >= 0 {
				out.Class = m.Issues[i].Class
			}
		}
		for _, e := range remedy.Order(out.Class, remedy.For(kind)) {
			out.Entries = append(out.Entries, RemedyEntry{Entry: e})
		}
		if set != nil {
			out.PassAt = set.At
		}
	}
	if m := c.fleetNow(); set != nil && m != nil && m.At > set.At {
		out.Stale = true
	}
	for _, e := range out.Entries {
		for _, g := range e.Gestures {
			if g.Body != nil && c.Cfg.Actions.NeedsApproval(g.Body.Kind, false) {
				out.Approval = true
			}
		}
	}
	switch {
	case h.s.User(r).RoleOn(c.Cfg.ID) != auth.RoleOperator:
		out.ActReason = actReasonRole
	case !c.Cfg.Actions.Enabled:
		out.ActReason = actReasonClosed
	default:
		out.CanAct = true
	}
	api.WriteJSON(w, http.StatusOK, out)
}

// remedyGesture answers the gesture of one object: gone when the pass does not know the problem, the entry or the object, not
// prepared when it knows them and the gesture cannot be prepared (yet).
func (h *handlers) remedyGesture(w http.ResponseWriter, r *http.Request, found *Remedy, code, item string) {
	gone := func() {
		h.s.Fail(w, r, api.Error(http.StatusNotFound, "gone", "the problem or the object is no longer in the last pass"))
	}
	if found == nil {
		gone()
		return
	}
	i := slices.IndexFunc(found.Entries, func(e RemedyEntry) bool { return e.Code == code })
	if i < 0 {
		gone()
		return
	}
	j := slices.IndexFunc(found.Entries[i].Gestures, func(g Prepared) bool { return g.Item == item })
	if j < 0 {
		gone()
		return
	}
	g := found.Entries[i].Gestures[j]
	if g.Body == nil {
		api.WriteJSON(w, http.StatusConflict, struct {
			Error  string `json:"error"`
			Code   string `json:"code"`
			Reason string `json:"reason"`
		}{"the gesture cannot be prepared now: " + cmpOr(g.Reason, reasonNotSeen), "not_prepared", cmpOr(g.Reason, reasonNotSeen)})
		return
	}
	api.WriteJSON(w, http.StatusOK, struct {
		Kind string      `json:"kind"`
		Body *actionBody `json:"body"`
		Page string      `json:"page"`
	}{g.Kind, g.Body, g.Page})
}

func cmpOr(a, b string) string {
	if a != "" {
		return a
	}
	return b
}

// remedyCatalog gives the text-side of the catalog: the entries of each kind, without a value or a button, for a view at a date in
// the past and for the texts to be checked; one kind with ?kind=.
func (h *handlers) remedyCatalog(w http.ResponseWriter, r *http.Request) {
	type kindOut struct {
		Kind    string         `json:"kind"`
		Entries []remedy.Entry `json:"entries"`
	}
	kinds := remedy.Kinds()
	if k := r.URL.Query().Get("kind"); k != "" {
		if !slices.Contains(kinds, k) {
			h.s.Fail(w, r, api.NotFound("unknown kind of problem"))
			return
		}
		kinds = []string{k}
	}
	out := make([]kindOut, 0, len(kinds))
	for _, k := range kinds {
		out = append(out, kindOut{k, remedy.For(k)})
	}
	api.WriteJSON(w, http.StatusOK, struct {
		Items []kindOut `json:"items"`
	}{out})
}
