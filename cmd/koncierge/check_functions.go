package main

import (
	"fmt"
	"io"
	"slices"
	"strings"

	"koncierge/internal/kafkaclient"
	"koncierge/internal/selfwatch"
)

// stepFunctions maps the steps of the check to the functions of the table of Koncierge (selfwatch.Functions) that each one proves. The
// commits ask for the right on the groups, which the list of the groups does not prove: it also comes with the right on the cluster.
var stepFunctions = map[string][]string{
	"connection": {"connection"}, "features": {"connection"}, "topics": {"metadata"}, "quorum": {"quorum"},
	"topic configurations": {"topic-configs"}, "broker configurations": {"broker-configs"}, "log dirs": {"log-dirs"},
	"reassignments": {"reassignments-read"}, "offsets": {"group-offsets"}, "groups": {"groups"}, "commits": {"groups", "group-offsets"},
}

// checkFunctions says, under the lines of the check, what they mean for the functions of Koncierge: one line per function that was read
// (in what state, and for a refusal the right that is missing), then the gestures, that the check never tries (a gesture is an operator's
// click), with the rights that each family of them will ask. The lines above stay as they were; this is their reading.
func checkFunctions(lines []kafkaclient.CheckLine, w io.Writer) {
	byFunction := map[string]kafkaclient.CheckLine{}
	var order []string
	for _, l := range lines {
		for _, id := range stepFunctions[l.Step] {
			prev, seen := byFunction[id]
			// The worst of the steps of a function stands for it: failed, then denied. An ok does not hide a step before it that proved
			// nothing; the other way round it stays (offsets read, no group to read: the line of the groups says it).
			if !seen {
				order = append(order, id)
			}
			if !seen || l.State != kafkaclient.CheckOK && rank(l.State) > rank(prev.State) {
				byFunction[id] = l
			}
		}
	}
	fmt.Fprintln(w, "  functions (what Koncierge does, read from the lines above)")
	for _, id := range order {
		f := functionOf(id)
		l := byFunction[id]
		need := needsText(f)
		switch l.State {
		case kafkaclient.CheckOK:
			fmt.Fprintf(w, "    %-7s %-20s %s\n", l.State, id, need)
		case kafkaclient.CheckDenied:
			fmt.Fprintf(w, "    %-7s %-20s %s is missing\n", l.State, id, firstNonEmpty(l.Right, need))
		default:
			fmt.Fprintf(w, "    %-7s %-20s %s\n", l.State, id, firstNonEmpty(l.Detail, need))
		}
	}
	var gestures []string
	for _, f := range selfwatch.Functions {
		if f.Group == "write" {
			gestures = append(gestures, fmt.Sprintf("%s (%s)", f.ID, needsText(f)))
		}
	}
	fmt.Fprintf(w, "  gestures, never tried by this check (each needs an operator's click): %d\n", len(gestures))
	for _, g := range gestures {
		fmt.Fprintf(w, "    %s\n", g)
	}
}

func rank(state string) int {
	switch state {
	case kafkaclient.CheckFailed:
		return 3
	case kafkaclient.CheckDenied:
		return 2
	case kafkaclient.CheckOK:
		return 1
	}
	return 0
}

func functionOf(id string) selfwatch.Function {
	i := slices.IndexFunc(selfwatch.Functions, func(f selfwatch.Function) bool { return f.ID == id })
	if i < 0 {
		return selfwatch.Function{ID: id}
	}
	return selfwatch.Functions[i]
}

func needsText(f selfwatch.Function) string {
	var parts []string
	for _, n := range f.Needs {
		parts = append(parts, n.String())
	}
	if len(parts) == 0 {
		return "no ACL"
	}
	return strings.Join(parts, ", ")
}

func firstNonEmpty(a, b string) string {
	if a != "" {
		return a
	}
	return b
}
