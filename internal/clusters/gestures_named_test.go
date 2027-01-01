package clusters

import (
	"os"
	"regexp"
	"testing"

	kwords "koncierge/internal/words"
)

// Every kind of action that can ask for an approval has its name, in both languages: read from the code that lists them, not from a
// list written beside it. The two gestures that a placement.leaders takes (a removal, a balance) have theirs too.
func TestEveryGestureThatCanAskForApprovalHasAName(t *testing.T) {
	src, err := os.ReadFile("actions.go")
	if err != nil {
		t.Fatal(err)
	}
	kinds := regexp.MustCompile(`(?m)^\s+act\w+\s+=\s+"([a-z_.]+)"`).FindAllStringSubmatch(string(src), -1)
	if len(kinds) < 40 {
		t.Fatalf("%d kinds read: the reading of actions.go is broken", len(kinds))
	}
	names := []string{"placement.leadersAway", "placement.leadersBalance"}
	for _, k := range kinds {
		names = append(names, k[1])
	}
	for _, kind := range names {
		for _, fr := range []bool{true, false} {
			if name, ok := kwords.GestureOf(kind, fr); !ok || name == "" {
				t.Errorf("%s (fr=%v) has no name in words.Gestures", kind, fr)
			}
		}
	}
}

// A request to elect leaders says the gesture it will run.
func TestLeadersGestureIsTheOneThatRuns(t *testing.T) {
	for body, want := range map[string]string{`{"away":[2]}`: "placement.leadersAway", `{"balance":true}`: "placement.leadersBalance", `{}`: "", `{"balance":false}`: ""} {
		if got := leadersGesture(actLeaders, []byte(body)); got != want {
			t.Errorf("%s: %q, want %q", body, got, want)
		}
	}
	if leadersGesture(actMove, []byte(`{"away":[2]}`)) != "" {
		t.Errorf("another kind has no such gesture")
	}
}
