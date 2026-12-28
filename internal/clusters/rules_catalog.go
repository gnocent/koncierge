package clusters

import (
	"net/http"

	"koncierge/internal/api"
	"koncierge/internal/rules"
)

// ruleMetricOut is a metric a rule may be about, as the editor of the rules offers it.
type ruleMetricOut struct {
	Name  string `json:"name"`
	Scope string `json:"scope"`
	Unit  string `json:"unit"`
	// Series says that Koncierge keeps a series of the metric: the rule can be replayed over the history. Relative says that the
	// rule may compare with the same measure earlier (vs).
	Series   bool `json:"series"`
	Relative bool `json:"relative"`
	// Peers says that a rule on it may compare with the other brokers of the rack (vs: peers): the metrics of brokers.
	Peers bool `json:"peers"`
}

// ruleCatalog is what the editor of the rules needs that does not depend on a cluster: the metrics by scope, the
// environments, and the problems that Koncierge recognises.
type ruleCatalog struct {
	Metrics      []ruleMetricOut `json:"metrics"`
	Environments []string        `json:"environments"`
	Shipped      []struct {
		Kind         string   `json:"kind"`
		Family       string   `json:"family"`
		Cuttable     bool     `json:"cuttable"`
		DefaultOffIn []string `json:"default_off_in"`
	} `json:"shipped"`
}

func registerRuleCatalog(s *api.Server, h *handlers) {
	s.Handle("GET /api/v1/rules/catalog", api.Reader, h.ruleCatalog)
	s.Handle("GET /api/v1/rules/limits", api.Reader, h.ruleLimits)
}

func (h *handlers) ruleCatalog(w http.ResponseWriter, _ *http.Request) {
	out := ruleCatalog{Metrics: []ruleMetricOut{}, Environments: append(append([]string{}, rules.Environments...), rules.EnvUndeclared)}
	for _, m := range rules.Catalog() {
		_, series := replaySpec(&rules.Rule{Def: m})
		out.Metrics = append(out.Metrics, ruleMetricOut{Name: m.Name, Scope: string(m.Scope), Unit: m.Unit, Series: series, Relative: rules.AllowsVs(m.Name), Peers: rules.AllowsPeers(m)})
	}
	for _, sh := range rules.ShippedCatalog() {
		out.Shipped = append(out.Shipped, struct {
			Kind         string   `json:"kind"`
			Family       string   `json:"family"`
			Cuttable     bool     `json:"cuttable"`
			DefaultOffIn []string `json:"default_off_in"`
		}{sh.Name, sh.Family, sh.Cuttable, orEmpty(sh.OffIn)})
	}
	api.WriteJSON(w, http.StatusOK, out)
}
