package assistant

import (
	"encoding/json"
	"strings"
	"testing"
)

func concBody(axes any) map[string]any {
	g := map[string]any{"at": t0.UnixMilli(), "summary": map[string]any{"state": "Stable", "members": 4, "lag": 5000}}
	if axes != nil {
		g["axes"] = axes
	}
	return map[string]any{"/clusters/c/groups/g": g}
}

func whereText(t *testing.T, axes any, lang string) (map[string]any, bool) {
	t.Helper()
	out, err := New(&fakeAPI{bodies: concBody(axes)}).Run(t.Context(), Env{Now: t0, Lang: lang}, "group_detail", json.RawMessage(`{"cluster":"c","group":"g"}`))
	if err != nil {
		t.Fatal(err)
	}
	var m map[string]any
	if err := json.Unmarshal(out, &m); err != nil {
		t.Fatal(err)
	}
	w, ok := m["where_is_the_lag"].(map[string]any)
	return w, ok
}

func val(k string, p int, load, share float64) map[string]any {
	return map[string]any{"key": k, "partitions": p, "load": load, "share": share}
}

// The sentence repeats the figures of the route: nothing is worked out again.
func TestGroupDetailSaysWhereTheLagIsAsTheRouteGives(t *testing.T) {
	axes := map[string]any{"mode": "lag", "base": "produced", "default_axis": "host",
		"conclusion": "one_value", "conclusion_axis": "host", "conclusion_value": "10.0.0.1",
		"axes": []any{
			map[string]any{"axis": "host", "top": "10.0.0.1", "excess": 0.22, "values": []any{val("10.0.0.1", 2, 0.5, 0.72), val("10.0.0.2", 2, 0.5, 0.28)}},
			map[string]any{"axis": "topic", "common": true, "values": []any{val("orders", 4, 1, 1)}},
		}}
	w, ok := whereText(t, axes, "fr")
	if !ok {
		t.Fatal("no where_is_the_lag")
	}
	if w["sentence"] != "72 % du retard sur la machine 10.0.0.1, pour 50 % de la charge. En commun : le topic orders." || w["conclusion"] != "one_value" || w["axis"] != "host" || w["value"] != "10.0.0.1" {
		t.Errorf("fr: %v", w)
	}
	if c, _ := w["common_axes"].([]any); len(c) != 1 || c[0] != "topic" {
		t.Errorf("common: %v", w["common_axes"])
	}
	if f, _ := w["first_axes"].([]any); len(f) != 1 || f[0].(map[string]any)["share_pct"] != 72.0 || f[0].(map[string]any)["load_pct"] != 50.0 {
		t.Errorf("first axes: %v", w["first_axes"])
	}
	w, _ = whereText(t, axes, "en")
	if w["sentence"] != "72% of the lag on machine 10.0.0.1, for 50% of the load. In common: topic orders." {
		t.Errorf("en: %v", w["sentence"])
	}

	axes = map[string]any{"mode": "read", "base": "partitions", "conclusion": "unbalanced", "conclusion_axis": "broker", "conclusion_value": "3",
		"axes": []any{map[string]any{"axis": "broker", "values": []any{val("3", 1, 0.33, 0.43), val("1", 2, 0.67, 0.57)}}}}
	if w, _ = whereText(t, axes, "fr"); w["sentence"] != "Aucun retard : le broker 3 lit 43 % du débit pour 33 % des partitions." {
		t.Errorf("unbalanced: %v", w)
	}
	axes = map[string]any{"conclusion": "all_on_one", "conclusion_axis": "host", "conclusion_value": "10.0.0.9",
		"axes": []any{map[string]any{"axis": "host", "common": true, "values": []any{val("10.0.0.9", 4, 1, 1)}}}}
	if w, _ = whereText(t, axes, "fr"); w["sentence"] != "Les 4 membres sont sur la même machine 10.0.0.9." {
		t.Errorf("all_on_one: %v", w)
	}
	axes = map[string]any{"conclusion": "spread",
		"axes": []any{map[string]any{"axis": "host", "common": true, "values": []any{val("a", 4, 1, 1)}}}}
	if w, _ = whereText(t, axes, "fr"); !strings.HasPrefix(w["sentence"].(string), "Le retard est réparti comme la charge") || !strings.HasSuffix(w["sentence"].(string), " En commun : la machine a.") {
		t.Errorf("spread: %v", w)
	}
}

// A route without axes gives no section.
func TestGroupDetailWithoutAxesHasNoWhereIsTheLag(t *testing.T) {
	if w, ok := whereText(t, nil, "fr"); ok {
		t.Errorf("section without axes: %v", w)
	}
}

// A group with no lag (mode read) has the "no lag" sentence, never "spread like the load".
func TestGroupDetailNoLagSentence(t *testing.T) {
	axes := map[string]any{"mode": "read", "base": "partitions", "conclusion": "spread",
		"axes": []any{map[string]any{"axis": "topic", "common": true, "values": []any{val("orders", 4, 1, 1)}}}}
	w, _ := whereText(t, axes, "fr")
	if s, _ := w["sentence"].(string); !strings.HasPrefix(s, "Aucun retard : ") || strings.Contains(s, "réparti comme la charge") || !strings.HasSuffix(s, "En commun : le topic orders.") {
		t.Errorf("fr: %v", w["sentence"])
	}
	if w, _ = whereText(t, axes, "en"); !strings.HasPrefix(w["sentence"].(string), "No lag: ") {
		t.Errorf("en: %v", w["sentence"])
	}
}

// On a past view the base is the partitions; a partition with no member is said so; the first axes name the value the route designates.
func TestGroupDetailBaseNoMemberAndTop(t *testing.T) {
	axes := map[string]any{"mode": "lag", "base": "partitions", "conclusion": "one_value", "conclusion_axis": "member", "conclusion_value": "",
		"axes": []any{map[string]any{"axis": "member", "top": "", "values": []any{val("a", 3, 0.75, 0.1), val("", 1, 0.25, 0.9)}}}}
	w, _ := whereText(t, axes, "fr")
	if w["sentence"] != "90 % du retard sur (aucun membre), pour 25 % des partitions." {
		t.Errorf("fr: %v", w["sentence"])
	}
	if f, _ := w["first_axes"].([]any); len(f) != 1 || f[0].(map[string]any)["value"] != "" {
		t.Errorf("first axes: %v", w["first_axes"])
	}
	axes["conclusion_axis"], axes["conclusion_value"] = "broker", "-1"
	axes["axes"] = []any{map[string]any{"axis": "broker", "top": "-1", "values": []any{val("9", 3, 0.75, 0.1), val("-1", 1, 0.25, 0.9)}}}
	if w, _ = whereText(t, axes, "en"); w["sentence"] != "90% of the lag on broker —, for 25% of the partitions." {
		t.Errorf("en: %v", w["sentence"])
	}
}

// The route writes the sentence once, in both languages: the assistant repeats the one it is served, in the language of the caller.
func TestGroupDetailRepeatsTheSentenceOfTheRoute(t *testing.T) {
	axes := map[string]any{"conclusion": "spread", "sentence": map[string]any{"fr": "phrase fr", "en": "sentence en"},
		"axes": []any{map[string]any{"axis": "topic", "common": true, "values": []any{val("orders", 4, 1, 1)}}}}
	for lang, want := range map[string]string{"fr": "phrase fr", "en": "sentence en"} {
		if w, _ := whereText(t, axes, lang); w["sentence"] != want {
			t.Errorf("%s: %v", lang, w["sentence"])
		}
	}
}
