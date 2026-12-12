package api

import (
	"strings"

	"koncierge/internal/config"
)

// A difference between two versions of the settings is worked out when it is asked for, from the two
// texts: it is neither stored nor written to the audit trail.

// diffLine is a line of a hunk: op is " " (kept, for the context), "+" (added) or "-" (removed).
type diffLine struct {
	Op   string `json:"op"`
	Text string `json:"text"`
}

// diffHunk is a run of changes with the lines around it; the starts are line numbers from 1 in the
// text of the section before and after (0 when the section has none on that side).
type diffHunk struct {
	OldStart int        `json:"old_start"`
	OldLines int        `json:"old_lines"`
	NewStart int        `json:"new_start"`
	NewLines int        `json:"new_lines"`
	Lines    []diffLine `json:"lines"`
}

// sectionDiff is what changes in one section.
type sectionDiff struct {
	Section string `json:"section"`
	// Status is added, removed or changed.
	Status  string     `json:"status"`
	Added   int        `json:"added"`
	Removed int        `json:"removed"`
	Hunks   []diffHunk `json:"hunks"`
	// Apply is how the change is put in force: restart, or hot (see hotSections).
	Apply string `json:"apply"`
}

const (
	diffContext = 3
	// maxDiffCells bounds the table of the comparison of two sections; past it a section is
	// shown as all removed then all added, which is true if less fine.
	maxDiffCells = 4_000_000
)

type edit struct {
	op   byte // ' ', '+', '-'
	text string
}

// lineEdits compares two lists of lines and gives the script that turns a into b: the common start
// and end are taken first, then the longest common subsequence of the middle.
func lineEdits(a, b []string) []edit {
	pre := 0
	for pre < len(a) && pre < len(b) && a[pre] == b[pre] {
		pre++
	}
	suf := 0
	for suf < len(a)-pre && suf < len(b)-pre && a[len(a)-1-suf] == b[len(b)-1-suf] {
		suf++
	}
	var out []edit
	for _, l := range a[:pre] {
		out = append(out, edit{' ', l})
	}
	ma, mb := a[pre:len(a)-suf], b[pre:len(b)-suf]
	switch {
	case len(ma) == 0 || len(mb) == 0 || len(ma)*len(mb) > maxDiffCells:
		for _, l := range ma {
			out = append(out, edit{'-', l})
		}
		for _, l := range mb {
			out = append(out, edit{'+', l})
		}
	default:
		// lcs[i][j]: the length of the longest common subsequence of ma[i:] and mb[j:].
		w := len(mb) + 1
		lcs := make([]int32, (len(ma)+1)*w)
		for i := len(ma) - 1; i >= 0; i-- {
			for j := len(mb) - 1; j >= 0; j-- {
				if ma[i] == mb[j] {
					lcs[i*w+j] = lcs[(i+1)*w+j+1] + 1
				} else {
					lcs[i*w+j] = max(lcs[(i+1)*w+j], lcs[i*w+j+1])
				}
			}
		}
		i, j := 0, 0
		for i < len(ma) && j < len(mb) {
			switch {
			case ma[i] == mb[j]:
				out = append(out, edit{' ', ma[i]})
				i++
				j++
			case lcs[(i+1)*w+j] >= lcs[i*w+j+1]:
				out = append(out, edit{'-', ma[i]})
				i++
			default:
				out = append(out, edit{'+', mb[j]})
				j++
			}
		}
		for ; i < len(ma); i++ {
			out = append(out, edit{'-', ma[i]})
		}
		for ; j < len(mb); j++ {
			out = append(out, edit{'+', mb[j]})
		}
	}
	for _, l := range a[len(a)-suf:] {
		out = append(out, edit{' ', l})
	}
	return out
}

// hunksOf groups a script into hunks with diffContext lines around the changes.
func hunksOf(edits []edit) (hunks []diffHunk, added, removed int) {
	n := len(edits)
	keep := make([]bool, n)
	for i, e := range edits {
		if e.op == ' ' {
			continue
		}
		for j := max(0, i-diffContext); j <= min(n-1, i+diffContext); j++ {
			keep[j] = true
		}
		if e.op == '+' {
			added++
		} else {
			removed++
		}
	}
	oldLine, newLine := 1, 1
	var cur *diffHunk
	for i, e := range edits {
		if !keep[i] {
			cur = nil
		} else {
			if cur == nil {
				hunks = append(hunks, diffHunk{OldStart: oldLine, NewStart: newLine})
				cur = &hunks[len(hunks)-1]
			}
			cur.Lines = append(cur.Lines, diffLine{Op: string(e.op), Text: e.text})
			if e.op != '+' {
				cur.OldLines++
			}
			if e.op != '-' {
				cur.NewLines++
			}
		}
		if e.op != '+' {
			oldLine++
		}
		if e.op != '-' {
			newLine++
		}
	}
	for i := range hunks {
		// A side that has no line in the hunk starts at 0: the whole section is added or removed.
		if hunks[i].OldLines == 0 {
			hunks[i].OldStart = 0
		}
		if hunks[i].NewLines == 0 {
			hunks[i].NewStart = 0
		}
	}
	return hunks, added, removed
}

// diffSettings compares two documents of settings section by section: only the sections that
// differ are listed, in the order of config.SettingsKeys.
func (s *Server) diffSettings(from, to string) ([]sectionDiff, error) {
	text := func(doc string) (map[string]string, error) {
		parts, err := config.SplitSettings(doc)
		m := map[string]string{}
		for _, p := range parts {
			m[p.Key] = p.Text
		}
		return m, err
	}
	a, err := text(from)
	if err != nil {
		return nil, err
	}
	b, err := text(to)
	if err != nil {
		return nil, err
	}
	out := []sectionDiff{}
	for _, k := range config.SettingsKeys {
		ta, oka := a[k]
		tb, okb := b[k]
		if ta == tb && oka == okb {
			continue
		}
		var la, lb []string
		if oka {
			la = strings.Split(strings.TrimSuffix(ta, "\n"), "\n")
		}
		if okb {
			lb = strings.Split(strings.TrimSuffix(tb, "\n"), "\n")
		}
		d := sectionDiff{Section: k, Status: "changed", Apply: s.applyMode(k)}
		switch {
		case !oka:
			d.Status = "added"
		case !okb:
			d.Status = "removed"
		}
		d.Hunks, d.Added, d.Removed = hunksOf(lineEdits(la, lb))
		out = append(out, d)
	}
	return out, nil
}
