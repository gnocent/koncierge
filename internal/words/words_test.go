package words

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"koncierge/internal/config"
	"koncierge/internal/diag"
)

var entry = regexp.MustCompile(`(?m)^  '([^']+)': (?:'((?:[^'\\]|\\.)*)'|"((?:[^"\\]|\\.)*)"),?$`)

// catalogue reads the French and the English entries of one catalogue of the interface.
func catalogue(t *testing.T, file string) (fr, en map[string]string) {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("..", "..", "web", "src", "lib", "i18n", file))
	if err != nil {
		t.Fatal(err)
	}
	before, after, ok := strings.Cut(string(b), "export const en")
	if !ok {
		t.Fatalf("%s: no English catalogue", file)
	}
	read := func(s string) map[string]string {
		m := map[string]string{}
		for _, e := range entry.FindAllStringSubmatch(s, -1) {
			m[e[1]] = e[2] + e[3]
		}
		return m
	}
	return read(before), read(after)
}

// family keeps the entries under a prefix (and not the ones that end with a suffix), by the key that follows the prefix.
func family(m map[string]string, prefix, not string) map[string]string {
	out := map[string]string{}
	for k, v := range m {
		if rest, ok := strings.CutPrefix(k, prefix); ok && (not == "" || !strings.HasSuffix(rest, not)) {
			out[rest] = v
		}
	}
	return out
}

var beforeAbove = regexp.MustCompile(`,?\s+(au-delà|above).*$`)
var untilWhat = regexp.MustCompile(`\s*:?\s*\{what\}$`)

func TestNamesAreThoseOfTheScreen(t *testing.T) {
	afr, aen := catalogue(t, "alerts.ts")
	pfr, pen := catalogue(t, "approvals.ts")
	mfr, men := catalogue(t, "mailsBoard.ts")
	same := func(v string) string { return v }
	cases := []struct {
		name     string
		table    []Name
		fr, en   map[string]string
		reshape  func(string) string
		exempt   map[string]bool // rows the screen does not word
		complete bool            // every entry of the screen has its row
	}{
		{"kinds", func() []Name {
			var n []Name
			for _, k := range Kinds {
				n = append(n, Name{k.Key, k.FR, k.EN})
			}
			return n
		}(), family(afr, "alerts.kind.", ""), family(aen, "alerts.kind.", ""), same, nil, true},
		{"metrics", Metrics, family(afr, "rules.metric.", ".help"), family(aen, "rules.metric.", ".help"), same, nil, true},
		{"events", Events, family(afr, "event.", ""), family(aen, "event.", ""), same, nil, true},
		{"gestures", Gestures, family(pfr, "approval.kind.", ""), family(pen, "approval.kind.", ""), same, nil, true},
		{"approvals", Approvals, family(mfr, "mlb.approval.", ""), family(men, "mlb.approval.", ""), func(v string) string { return untilWhat.ReplaceAllString(v, "") }, nil, true},
		{"thresholds", Thresholds, family(afr, "rules.thr.", ""), family(aen, "rules.thr.", ""), func(v string) string { return beforeAbove.ReplaceAllString(v, "") }, nil, false},
		{"levels", Levels, family(afr, "events.level.", ""), family(aen, "events.level.", ""), same, map[string]bool{"info": true}, false},
	}
	for _, c := range cases {
		keyOf := func(key string) string { return key }
		if c.name == "thresholds" {
			keyOf = func(key string) string { return key + ".title" }
		}
		seen := map[string]bool{}
		for _, n := range c.table {
			if seen[n.Key] {
				t.Errorf("%s: %q twice", c.name, n.Key)
			}
			seen[n.Key] = true
			if c.exempt[n.Key] {
				continue
			}
			fr, ok := c.fr[keyOf(n.Key)]
			if !ok {
				t.Errorf("%s: %q is not on the screen", c.name, n.Key)
				continue
			}
			if got := c.reshape(fr); n.FR != got {
				t.Errorf("%s %q in French: %q, the screen says %q", c.name, n.Key, n.FR, got)
			}
			if got := c.reshape(c.en[keyOf(n.Key)]); n.EN != got {
				t.Errorf("%s %q in English: %q, the screen says %q", c.name, n.Key, n.EN, got)
			}
		}
		if c.complete {
			for k := range c.fr {
				if !seen[k] {
					t.Errorf("%s: the screen names %q, the table does not", c.name, k)
				}
			}
		}
	}
	// the thresholds that ship are those of the screen (a title each), the events those of the journal's rules
	if n := len(family(afr, "rules.thr.", "")); n == 0 {
		t.Fatal("no threshold on the screen")
	}
	for k := range family(afr, "rules.thr.", "") {
		if rest, ok := strings.CutSuffix(k, ".title"); ok {
			if _, found := find(Thresholds, rest); !found {
				t.Errorf("thresholds: the screen titles %q, the table does not", rest)
			}
		}
	}
	for _, typ := range config.EventTypes {
		if _, ok := EventOf(typ, true); !ok {
			t.Errorf("events: %q has no name", typ)
		}
	}
	if len(Events) != len(config.EventTypes) {
		t.Errorf("events: %d names for %d types", len(Events), len(config.EventTypes))
	}
}

func TestTheObjectOfAKindAgreesWithTheItemsOfItsProblems(t *testing.T) {
	words := map[string]bool{"": true, "broker": true, "host": true, "group": true, "topic": true}
	for _, k := range Kinds {
		if !words[k.Object] {
			t.Errorf("%s: %q is not a word for objects", k.Key, k.Object)
		}
		switch diag.ItemsOf(k.Key) {
		case diag.ItemsTopics:
			if k.Object != "topic" {
				t.Errorf("%s: its items are topics, the table says %q", k.Key, k.Object)
			}
		case diag.ItemsGroups:
			if k.Object != "group" {
				t.Errorf("%s: its items are groups, the table says %q", k.Key, k.Object)
			}
		default:
			if k.Object == "topic" || k.Object == "group" {
				t.Errorf("%s: its items are neither topics nor groups, the table says %q", k.Key, k.Object)
			}
		}
	}
	if ObjectOf("brokers_versions_mixed") != "broker" || ObjectOf("host_disk_full") != "" || ObjectOf("nope") != "" {
		t.Error("ObjectOf")
	}
}
