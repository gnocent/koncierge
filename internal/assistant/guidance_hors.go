package assistant

import (
	"fmt"
	"net/url"
	"slices"
	"strconv"
	"strings"
)

// healthSources are the six sources of the screen health (web/src/lib/api, HealthCell).
var healthSources = []string{"metadata", "offsets", "metalog", "agents", "connect", "registry"}

// The parameters of open_screen proper to the screens outside any domain (web/src/lib/tree/hors.json): environment and
// source are the names that no other domain declares (cluster and q are those of guidance.go).
var paramsHors = map[string]any{
	"environment": argEnvironment,
	"section":     prop("string", "Screen settings: the section to open (its identifier, as the page lists it); an unknown one falls back on the first section."),
	"draft":       prop("integer", "Screen courriers: the identifier of the draft to open (the draft tab only; an identifier that is not one of the person's is said by the page)."),
	"source":      enum("Screen health, with cluster: open the detail of this source of the cluster.", healthSources...),
}

// parcViews are the views of the screen clusters besides the blocks (the default): dense is the Compacte, table the Table.
var parcViews = []string{"dense", "table"}

// settingsViews are the views of the screen settings besides the sections (the default); horsTabs are the tabs of these screens
// besides the default one: yaml for the settings (besides the form), sent for courriers (besides the draft).
var (
	settingsViews = []string{"versions", "exchange"}
	horsTabs      = []string{"yaml", "sent"}
)

// The values the Parc reads in its address (web/src/lib/api/home.ts, FLEET_SORTS).
var (
	parcSorts = []string{"sick", "env", "name", "activity"}
	parcEnvs  = []string{"production", "backup", "preproduction", "qualification", "integration", "development", "none"}
)

// parcAddress sets in q the address of the screen clusters: the environment (env), the search (q), the order (sort, left out
// when it is the default), the view (dense, as=table) and the cluster whose detail is open (cluster). A value that means
// nothing is refused.
func parcAddress(x *exec, a args, q url.Values) error {
	if v := strings.ToLower(strings.TrimSpace(a.str("environment"))); v != "" {
		if !slices.Contains(parcEnvs, v) {
			return fmt.Errorf("environment must be one of %v", parcEnvs)
		}
		q.Set("env", v)
	}
	if v := strings.TrimSpace(a.str("q")); v != "" {
		q.Set("q", v)
	}
	if v := strings.ToLower(strings.TrimSpace(a.str("sort"))); v != "" {
		if !slices.Contains(parcSorts, v) {
			return fmt.Errorf("sort of the screen clusters must be one of %v", parcSorts)
		}
		if v != "sick" {
			q.Set("sort", v)
		}
	}
	switch v := strings.ToLower(strings.TrimSpace(a.str("view"))); v {
	case "":
	case "dense":
		q.Set("dense", "1")
	case "table":
		q.Set("as", "table")
	default:
		return fmt.Errorf("view of the screen clusters must be dense or table (the blocks are the default)")
	}
	if a.given("cluster") {
		id, err := x.cluster(a)
		if err != nil {
			return err
		}
		q.Set("cluster", id)
	}
	return nil
}

// healthAddress sets in q the address of the screen health: the cluster and, with it, the source whose detail is open (the page
// reads the two together only). The screen rights takes the cluster alone (rightsAddress). A value that means nothing is refused.
func healthAddress(x *exec, a args, q url.Values) error {
	src := strings.ToLower(strings.TrimSpace(a.str("source")))
	if src != "" && !slices.Contains(healthSources, src) {
		return fmt.Errorf("source must be one of %v", healthSources)
	}
	if src != "" && !a.given("cluster") {
		return fmt.Errorf("source needs a cluster: the page opens the detail of one source of one cluster")
	}
	if err := rightsAddress(x, a, q); err != nil {
		return err
	}
	if src != "" {
		q.Set("source", src)
	}
	return nil
}

// rightsAddress sets in q the cluster read on the screen rights.
func rightsAddress(x *exec, a args, q url.Values) error {
	if a.given("cluster") {
		id, err := x.cluster(a)
		if err != nil {
			return err
		}
		q.Set("cluster", id)
	}
	return nil
}

// settingsAddress sets in q the address of the screen settings: the section (free: the page falls back on the first one), the
// view (versions or exchange, the sections are the default) and the tab (yaml; the form is the default and writes nothing).
func settingsAddress(a args, q url.Values) error {
	if v := strings.TrimSpace(a.str("section")); v != "" {
		q.Set("section", v)
	}
	if v := strings.ToLower(strings.TrimSpace(a.str("view"))); v != "" {
		if v != "sections" && !slices.Contains(settingsViews, v) {
			return fmt.Errorf("view of the screen settings must be one of %v (the sections are the default)", settingsViews)
		}
		if v != "sections" {
			q.Set("view", v)
		}
	}
	if v := strings.ToLower(strings.TrimSpace(a.str("tab"))); v != "" {
		switch v {
		case "form": // the default: nothing to write
		case "yaml":
			q.Set("tab", v)
		default:
			return fmt.Errorf("tab of the screen settings must be form or yaml (the form is the default)")
		}
	}
	return nil
}

// courriersAddress sets in q the address of the screen courriers: the tab (sent; the draft is the default and writes nothing) and
// the draft to open (a positive whole number, read by the page on the draft tab only).
func courriersAddress(a args, q url.Values) error {
	sent := false
	switch v := strings.ToLower(strings.TrimSpace(a.str("tab"))); v {
	case "", "draft":
	case "sent":
		sent = true
	default:
		return fmt.Errorf("tab of the screen courriers must be draft or sent (the draft is the default)")
	}
	if a.given("draft") {
		var n int64
		switch v := a["draft"].(type) {
		case string: // a string is read as a whole decimal number, nothing else ("7abc", "7 8", "0x10" are refused)
			n, _ = strconv.ParseInt(strings.TrimSpace(v), 10, 64)
		default:
			f, ok := a.num("draft")
			if ok && f == float64(int64(f)) {
				n = int64(f)
			}
		}
		if n < 1 {
			return fmt.Errorf("draft must be a positive whole number: the identifier of a draft")
		}
		if sent {
			return fmt.Errorf("draft does not go with the tab sent: the page reads it on the draft tab only")
		}
		q.Set("draft", strconv.FormatInt(n, 10))
	}
	if sent {
		q.Set("tab", "sent")
	}
	return nil
}
