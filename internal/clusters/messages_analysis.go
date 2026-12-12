package clusters

import (
	"net/http"
	"slices"
	"time"

	"koncierge/internal/api"
)

// analysisOut is what GET …/messages/analysis gives: the summary of the structure of the last reading of the caller, from the memory, and
// nothing asked of the cluster. Examined false: no reading of the account has kept one (said, not a 404).
type analysisOut struct {
	Examined  bool          `json:"examined"`
	At        *time.Time    `json:"at,omitempty"`
	Messages  int           `json:"messages,omitempty"`
	Shapes    int           `json:"shapes,omitempty"`
	Structure *structureOut `json:"structure,omitempty"`
	// Keys: the numbers of the last count of the keys that the caller asked for (never a key); absent when none was kept.
	Keys *keysSummary `json:"keys,omitempty"`
}

// viewOf cuts the structure of an entry to what the caller may be given. plain is the view without names and without sizes (the tools):
// a field is given by its place in the list, and a path only when a schema declares it. Sizes (Odd.Big and Odd.Median) stay on the
// screen as they are today; in the plain view they are given to nobody who reads under a rule, whatever the side the rule covers: the
// size of a side that is hidden would come by subtraction (decision 8).
func (e analysisEntry) viewOf(mv *maskView, plain bool) structureOut {
	s := e.Structure
	s.Fields = slices.Clone(s.Fields)
	s.Changes = slices.Clone(s.Changes)
	if plain || mv != nil {
		named := map[string]bool{}
		for i, f := range s.Fields {
			if i < len(s.named) && s.named[i] {
				named[pathText(f.Path)] = true
				continue
			}
			s.Fields[i].Path = nil
		}
		for i, c := range s.Changes {
			c.Retyped = slices.Clone(c.Retyped)
			for j, r := range c.Retyped {
				if !named[pathText(r.Path)] {
					c.Retyped[j].Path = nil
				}
			}
			s.Changes[i] = c
		}
	}
	if plain && mv != nil {
		s.Odd.Big, s.Odd.BigCount, s.Odd.Median = nil, 0, 0
	}
	return s
}

// analysisFor gives the summary kept for the account of the request, read under its masking now (the right and the exemption are read at
// each request, not when the analysis was kept).
func (h *handlers) analysisFor(r *http.Request, c *Cluster, topic string, plain bool) analysisOut {
	u := h.s.User(r)
	k := analysisKey{topic: topic, account: u.Name, exempt: u.Unmasked}
	var out analysisOut
	if ks, ok := c.analyses.getKeys(k); ok {
		out.Keys = &ks
	}
	e, ok := c.analyses.get(k)
	if !ok {
		return out
	}
	st := e.viewOf(h.maskView(r, topic), plain)
	at := e.At
	out.Examined, out.At, out.Messages, out.Shapes, out.Structure = true, &at, e.Messages, e.Shapes, &st
	return out
}

// analysisGet gives the last analysis of the caller on the topic, as the screen shows it.
func (h *handlers) analysisGet(w http.ResponseWriter, r *http.Request) {
	c, topic, ok := h.messageAccess(w, r)
	if !ok {
		return
	}
	// plain=1 is the view without names and without sizes, which the tools ask for: it only gives less.
	api.WriteJSON(w, http.StatusOK, h.analysisFor(r, c, topic, r.URL.Query().Get("plain") == "1"))
}
