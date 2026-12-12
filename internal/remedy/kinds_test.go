package remedy

import (
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
)

// The genres of the diagnosis, read in internal/diag as clusters/shipped_kinds_test.go does.
func diagKinds(t *testing.T) []string {
	t.Helper()
	files, err := filepath.Glob("../diag/*.go")
	if err != nil || len(files) == 0 {
		t.Fatalf("no file in internal/diag: %v", err)
	}
	re := regexp.MustCompile(`(?m)^\s*(?:const )?Kind\w+\s*= "([a-z_]+)"`)
	var out []string
	for _, f := range files {
		if strings.HasSuffix(f, "_test.go") {
			continue
		}
		b, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		for _, m := range re.FindAllStringSubmatch(string(b), -1) {
			out = append(out, m[1])
		}
	}
	if len(out) < 40 {
		t.Fatalf("only %d kinds found in internal/diag", len(out))
	}
	return out
}

func TestEveryGenreHasItsEntriesAndEveryEntryIsAGenre(t *testing.T) {
	kinds := diagKinds(t)
	for _, k := range kinds {
		if len(For(k)) == 0 {
			t.Errorf("the genre %s of the diagnosis has no entry in internal/remedy/catalog.go", k)
		}
	}
	for _, k := range Kinds() {
		if !slices.Contains(kinds, k) {
			t.Errorf("%s is in the catalog of the remedies and is not a genre of the diagnosis", k)
		}
	}
	if n := len(Kinds()); n != 59 {
		t.Errorf("%d genres, the plan counts 59", n)
	}
}

func TestCodesAreUniqueAndLinked(t *testing.T) {
	seen := map[string]bool{}
	for _, k := range Kinds() {
		for _, e := range For(k) {
			if !strings.HasPrefix(e.Code, k+".") {
				t.Errorf("%s does not start with its genre %s", e.Code, k)
			}
			if seen[e.Code] {
				t.Errorf("code %s twice", e.Code)
			}
			seen[e.Code] = true
			if !slices.Contains([]string{LayerCheck, LayerWorkaround, LayerFix}, e.Layer) {
				t.Errorf("%s: layer %q", e.Code, e.Layer)
			}
			if e.Link != "" && !strings.Contains(e.Link, "?") && !slices.Contains(Screens, e.Link) {
				t.Errorf("%s: unknown screen %q", e.Code, e.Link)
			}
			if e.Outside && (e.Gesture != "" || e.Link != "") {
				t.Errorf("%s: outside Koncierge, it has no gesture and no link", e.Code)
			}
		}
	}
}

// Nothing that weakens durability is ever prepared: no gesture on min.insync.replicas, no unclean election.
func TestNoGestureWeakensDurability(t *testing.T) {
	for _, k := range []string{"partitions_offline", "under_min_isr"} {
		for _, e := range For(k) {
			if e.Gesture != "" {
				t.Errorf("%s prepares %s", e.Code, e.Gesture)
			}
		}
	}
	for _, e := range All() {
		if e.Gesture != "" && !slices.Contains([]string{GestureTopicConfig, GestureSkip, GesturePartitions, GestureGroupDelete, GestureLeaders,
			GestureReplication, GestureRebalance, GestureDrain, GestureACLCreate, GestureUndo}, e.Gesture) {
			t.Errorf("%s: gesture %s is not an action that exists", e.Code, e.Gesture)
		}
	}
}

func TestAReassignmentIsALinkOnly(t *testing.T) {
	for _, e := range For("reassignment") {
		if e.Gesture != "" || e.Outside || e.Link != "moves" {
			t.Errorf("%+v: a reassignment has a link to the moves and nothing else", e)
		}
	}
	if got := Order(ClassOperation, For("retention_risk")); slices.ContainsFunc(got, func(e Entry) bool { return e.Gesture != "" || e.Outside }) {
		t.Errorf("an operation keeps no gesture: %+v", got)
	}
}

func TestOrderFollowsTheClass(t *testing.T) {
	layers := func(es []Entry) string {
		var s []string
		for _, e := range es {
			s = append(s, e.Layer[:1])
		}
		return strings.Join(s, "")
	}
	if got := layers(Order(ClassRisk, For("retention_risk"))); got != "ccwwff" {
		t.Errorf("risk: %s", got)
	}
	if got := layers(Order(ClassProblem, For("leaders_not_preferred"))); got != "cf" {
		t.Errorf("problem with a gesture to fix: %s", got)
	}
	if got := layers(Order(ClassProblem, For("disk_full"))); got != "cwwf" {
		t.Errorf("problem whose fix is outside: %s", got)
	}
	if got := layers(Order(ClassProblem, For("group_stuck"))); got != "ccwf" {
		t.Errorf("group_stuck: %s", got)
	}
}

func TestEveryCodeHasItsSentenceForTheModel(t *testing.T) {
	codes := map[string]bool{}
	for _, e := range All() {
		codes[e.Code] = true
		if ModelText[e.Code] == "" {
			t.Errorf("%s has no sentence in model_text.go", e.Code)
		}
	}
	for c := range ModelText {
		if !codes[c] {
			t.Errorf("%s has a sentence and is no code of the catalog", c)
		}
	}
}
