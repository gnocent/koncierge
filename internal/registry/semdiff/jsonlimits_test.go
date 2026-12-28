package semdiff

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
)

// What is not compared and differs is told, at the property that holds it or in general.
func TestJSONUncomparedKeywordsAreTold(t *testing.T) {
	mk := func(extra, max string) string {
		return `{"type":"object","properties":{"a":{"type":"string"` + max + `}}` + extra + `}`
	}
	r := diffJ(t, mk("", ""), mk("", `,"maxLength":3`))
	if r.Summary.Changed != 1 || r.Changes[0].Path != "a" || r.Changes[0].Kind != ConstraintsChanged || r.Changes[0].New != "maxLength" ||
		!slices.Contains(r.General, "read:"+WhyConstraints) {
		t.Errorf("%+v %v", r.Changes, r.General)
	}
	r = diffJ(t, mk("", ""), mk(`,"additionalProperties":false`, ""))
	if r.Summary.Changed != 1 || r.Changes[0].Path != "(schema)" {
		t.Errorf("%+v", r.Changes)
	}
	if r = diffJ(t, mk(`,"title":"x"`, ""), mk("", `,"description":"y"`)); len(r.Changes) != 0 || len(r.General) != 0 {
		t.Errorf("annotations change nothing: %+v", r.Changes)
	}
}

// A schema that is read in part is not compared: the fields past the limit would be told removed.
func TestJSONPastTheLimitIsNotComparable(t *testing.T) {
	var props []string
	for i := range maxJSONPaths + 1 {
		props = append(props, fmt.Sprintf(`"f%d":{"type":"string"}`, i))
	}
	big := `{"properties":{` + strings.Join(props, ",") + `}}`
	if _, err := Diff("JSON", big, big); !errors.Is(err, ErrUnreadable) {
		t.Error(err)
	}
	// references doubled at each step put nothing, and are counted all the same
	var defs []string
	for i := range 40 {
		ref := fmt.Sprintf(`{"$ref":"#/$defs/d%d"}`, i+1)
		defs = append(defs, fmt.Sprintf(`"d%d":{"allOf":[%s,%s]}`, i, ref, ref))
	}
	doubled := `{"allOf":[{"$ref":"#/$defs/d0"}],"$defs":{` + strings.Join(defs, ",") + `,"d40":{}}}`
	if _, err := Diff("JSON", doubled, doubled); !errors.Is(err, ErrUnreadable) {
		t.Error(err)
	}
}

// A reference inside a keyword that is not compared is read through: a definition that changes is told.
func TestJSONADefinitionUnderOneOfThatChanges(t *testing.T) {
	mk := func(typ string) string {
		return `{"properties":{"a":{"oneOf":[{"$ref":"#/$defs/d"}]}},"$defs":{"d":{"type":"` + typ + `"}}}`
	}
	r := diffJ(t, mk("string"), mk("integer"))
	if len(r.Changes) != 1 || r.Changes[0].Kind != ConstraintsChanged || r.Changes[0].Path != "a" || r.Unfollowed {
		t.Errorf("%+v %v", r.Changes, r.Unfollowed)
	}
	// a definition that uses itself ends
	loop := `{"oneOf":[{"$ref":"#/$defs/d"}],"$defs":{"d":{"oneOf":[{"$ref":"#/$defs/d"}]}}}`
	if r = diffJ(t, loop, loop); len(r.Changes) != 0 || r.Unfollowed {
		t.Errorf("%+v %v", r.Changes, r.Unfollowed)
	}
	away := `{"oneOf":[{"$ref":"other.json"}]}`
	if r = diffJ(t, away, away); !r.Unfollowed {
		t.Error("a reference that is not given is said")
	}
}
