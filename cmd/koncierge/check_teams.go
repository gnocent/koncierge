package main

import (
	"fmt"
	"io"
	"regexp"

	"koncierge/internal/config"
	"koncierge/internal/source"
)

// checkTeams warns of a team pattern for topics or groups that matches a name of the cluster beyond
// its start: the patterns are found anywhere in a name, so orders also takes preorders, and the
// first team to match owns the object. It is a hint (a pattern may mean it, as -prod$ does) and
// never changes the outcome of the check. The principals are left aside: the check reads none.
func checkTeams(teams []config.Team, topo *source.Topology, w io.Writer) {
	if topo == nil {
		return
	}
	topics := make([]string, len(topo.Topics))
	for i, t := range topo.Topics {
		topics[i] = t.Name
	}
	for _, t := range teams {
		warnBeyondStart(w, t.Name, "topics", t.Topics, topics)
		warnBeyondStart(w, t.Name, "groups", t.Groups, topo.GroupNames())
	}
}

func warnBeyondStart(w io.Writer, team, kind string, patterns, names []string) {
	for _, p := range patterns {
		re, err := regexp.Compile(p)
		if err != nil {
			continue
		}
		var beyond []string
		for _, n := range names {
			if loc := re.FindStringIndex(n); loc != nil && loc[0] > 0 {
				beyond = append(beyond, n)
			}
		}
		if len(beyond) == 0 {
			continue
		}
		more := ""
		if len(beyond) > 1 {
			more = fmt.Sprintf(" and %d more", len(beyond)-1)
		}
		fmt.Fprintf(w, "  warn    %-22s team %s, %s pattern %q also matches %s%s, found after the start of the name: anchor it with ^ and $ if that is not meant\n", "teams", team, kind, p, beyond[0], more)
	}
}
