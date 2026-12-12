// Package offsets computes the changes of consumer group offsets: align a
// group on another or on the log, clean the groups of a topic, delete, restore.
// The logic comes from kcg, whose behaviour it keeps; it reads a state and
// writes nothing.
package offsets

import (
	"fmt"
	"sort"
	"strconv"
	"strings"
)

// tp désigne une partition d'un topic.
type tp struct {
	topic     string
	partition int32
}

func (a tp) less(b tp) bool {
	if a.topic != b.topic {
		return a.topic < b.topic
	}
	return a.partition < b.partition
}

// none marque l'absence d'offset committé.
const none int64 = -1

type group struct {
	name    string
	state   string // état Kafka : Empty, Stable, Assigning…
	matched bool   // passe le filtre --group (sinon nommé par --from, --to ou une sauvegarde)
	offsets map[tp]int64
}

// active reprend la règle de kafka-consumer-groups : un groupe ni Empty ni
// Dead a des membres, et Kafka refuse d'en modifier les offsets.
func (g *group) active() bool {
	return g.state != "Empty" && g.state != "Dead" && g.state != ""
}

func (g *group) offset(p tp) int64 {
	if o, ok := g.offsets[p]; ok {
		return o
	}
	return none
}

// state est la photographie lue sur le cluster pour les topics et les groupes
// filtrés.
type state struct {
	partitions []tp // toutes les partitions des topics filtrés, triées
	start, end map[tp]int64
	groups     map[string]*group // groupes filtrés, existants ou non
}

// sortedGroups renvoie les groupes filtrés ayant au moins un offset sur les
// topics filtrés, triés par nom.
func (s *state) sortedGroups() []*group {
	var gs []*group
	for _, g := range s.groups {
		if g.matched && len(g.offsets) > 0 {
			gs = append(gs, g)
		}
	}
	sort.Slice(gs, func(i, j int) bool { return gs[i].name < gs[j].name })
	return gs
}

func (s *state) group(name string) *group {
	if g, ok := s.groups[name]; ok {
		return g
	}
	g := &group{name: name, offsets: map[tp]int64{}}
	s.groups[name] = g
	return g
}

// change décrit l'écriture prévue d'un offset ; none en old signifie qu'il n'y
// avait pas d'offset, none en new que l'offset est supprimé.
type change struct {
	group    string
	p        tp
	old, new int64
}

func sortChanges(cs []change) {
	sort.Slice(cs, func(i, j int) bool {
		if cs[i].group != cs[j].group {
			return cs[i].group < cs[j].group
		}
		return cs[i].p.less(cs[j].p)
	})
}

// alignChanges calcule les écritures de align. from vaut oldest, newest,
// earliest, latest, un offset ou un nom de groupe ; to vaut all ou un nom de
// groupe. Une partition sans offset de référence est ignorée.
func alignChanges(s *state, from, to string) ([]change, error) {
	ref := map[tp]int64{}
	source := ""
	switch from {
	case "oldest", "newest":
		for _, g := range s.sortedGroups() {
			for p, o := range g.offsets {
				r, ok := ref[p]
				if !ok || (from == "oldest" && o < r) || (from == "newest" && o > r) {
					ref[p] = o
				}
			}
		}
	case "earliest", "latest":
		src := s.start
		if from == "latest" {
			src = s.end
		}
		for _, p := range s.partitions {
			ref[p] = src[p]
		}
	default:
		if n, err := strconv.ParseInt(from, 10, 64); err == nil {
			// Hors du log, le consumer repartirait selon auto.offset.reset.
			var out []string
			for _, p := range s.partitions {
				if n < s.start[p] || n > s.end[p] {
					out = append(out, fmt.Sprintf("%s/%d [%d, %d]", p.topic, p.partition, s.start[p], s.end[p]))
				}
				ref[p] = n
			}
			if len(out) > 0 {
				return nil, refusal("outside_log", fmt.Sprintf("offset %d is outside the log of:\n  %s", n, strings.Join(out, "\n  ")), append([]string{strconv.FormatInt(n, 10)}, out...)...)
			}
			break
		}
		source = from
		g := s.groups[from]
		if g == nil || len(g.offsets) == 0 {
			return nil, NoOffsets(from)
		}
		for p, o := range g.offsets {
			ref[p] = o
		}
	}

	var dests []*group
	if to == "all" {
		for _, g := range s.sortedGroups() {
			if g.name != source {
				dests = append(dests, g)
			}
		}
		if len(dests) == 0 {
			return nil, refusal("no_group", "no matched group with committed offsets")
		}
	} else {
		if to == source {
			return nil, SameGroup(to)
		}
		dests = []*group{s.group(to)}
	}

	var cs []change
	for _, g := range dests {
		for _, p := range s.partitions {
			r, ok := ref[p]
			if !ok || r == g.offset(p) {
				continue
			}
			cs = append(cs, change{g.name, p, g.offset(p), r})
		}
	}
	sortChanges(cs)
	return cs, nil
}

// deleteChanges supprime les offsets des groupes filtrés sur les topics
// filtrés, limités aux partitions données si la liste n'est pas vide.
func deleteChanges(s *state, partitions map[int32]bool) []change {
	var cs []change
	for _, g := range s.sortedGroups() {
		for p, o := range g.offsets {
			if len(partitions) == 0 || partitions[p.partition] {
				cs = append(cs, change{g.name, p, o, none})
			}
		}
	}
	sortChanges(cs)
	return cs
}

// cleanChanges garde, topic par topic, un seul groupe de référence parmi les
// groupes filtrés et supprime les offsets des autres :
//   - les groupes actifs sont gardés (avertissement si l'un d'eux est en retard) ;
//   - sinon le groupe désigné par keep ;
//   - sinon le plus avancé, s'il l'est sur toutes les partitions.
//
// En cas d'ambiguïté, l'erreur liste les partitions en conflit et rien n'est
// supprimé.
func cleanChanges(s *state, keep string) (cs []change, warnings []*Refusal, err error) {
	byTopic := map[string][]*group{}
	var topics []string
	for _, g := range s.sortedGroups() {
		seen := map[string]bool{}
		for p := range g.offsets {
			if !seen[p.topic] {
				seen[p.topic] = true
				if byTopic[p.topic] == nil {
					topics = append(topics, p.topic)
				}
				byTopic[p.topic] = append(byTopic[p.topic], g)
			}
		}
	}
	sort.Strings(topics)
	if keep != "" {
		if g := s.groups[keep]; g == nil || len(g.offsets) == 0 {
			return nil, nil, refusal("keep_no_offsets", fmt.Sprintf("keep %s: group has no committed offsets on the matched topics", keep), keep)
		}
	}

	var conflicts []*Refusal
	for _, t := range topics {
		gs := byTopic[t]
		if len(gs) < 2 {
			continue
		}
		var parts []tp
		for _, p := range s.partitions {
			if p.topic == t {
				parts = append(parts, p)
			}
		}
		best := map[tp]int64{}
		for _, p := range parts {
			best[p] = none
			for _, g := range gs {
				best[p] = max(best[p], g.offset(p))
			}
		}
		leads := func(g *group) bool {
			for _, p := range parts {
				if best[p] != none && g.offset(p) != best[p] {
					return false
				}
			}
			return true
		}

		kept := map[string]bool{}
		for _, g := range gs {
			if g.active() {
				kept[g.name] = true
				if !leads(g) {
					lead := leaders(parts, gs, best)
					warnings = append(warnings, refusal("active_behind", fmt.Sprintf("active group %s is not the most advanced on topic %s (%s)", g.name, t, lead), g.name, t, lead))
				}
			}
		}
		if keep != "" && inGroups(gs, keep) {
			kept[keep] = true
		}
		if len(kept) == 0 {
			switch {
			case keep != "":
				conflicts = append(conflicts, refusal("clean_keep_absent", fmt.Sprintf("topic %s: keep %s has no offsets here", t, keep), t, keep))
				continue
			default:
				var cands []string
				for _, g := range gs {
					if leads(g) {
						cands = append(cands, g.name)
					}
				}
				switch len(cands) {
				case 1:
					kept[cands[0]] = true
				case 0:
					lead := leaders(parts, gs, best)
					conflicts = append(conflicts, refusal("clean_no_leader", fmt.Sprintf("topic %s: no group is the most advanced on every partition (%s)", t, lead), t, lead))
					continue
				default:
					conflicts = append(conflicts, refusal("clean_identical", fmt.Sprintf("topic %s: groups %s have identical offsets", t, strings.Join(cands, ", ")), append([]string{t}, cands...)...))
					continue
				}
			}
		}
		for _, g := range gs {
			if kept[g.name] {
				continue
			}
			for _, p := range parts {
				if o := g.offset(p); o != none {
					cs = append(cs, change{g.name, p, o, none})
				}
			}
		}
	}
	if len(conflicts) > 0 {
		lines := make([]string, len(conflicts))
		for i, c := range conflicts {
			lines[i] = c.msg
		}
		rf := refusal("clean_refused", "clean refused, use keep <group> to choose:\n  "+strings.Join(lines, "\n  "))
		rf.Parts = conflicts
		return nil, warnings, rf
	}
	sortChanges(cs)
	return cs, warnings, nil
}

func inGroups(gs []*group, name string) bool {
	for _, g := range gs {
		if g.name == name {
			return true
		}
	}
	return false
}

// leaders décrit, par partition, le ou les groupes les plus avancés.
func leaders(parts []tp, gs []*group, best map[tp]int64) string {
	var out []string
	for _, p := range parts {
		if best[p] == none {
			continue
		}
		var names []string
		for _, g := range gs {
			if g.offset(p) == best[p] {
				names = append(names, g.name)
			}
		}
		out = append(out, fmt.Sprintf("p%d: %s=%d", p.partition, strings.Join(names, "="), best[p]))
	}
	return strings.Join(out, ", ")
}

// backupEntry est une ligne de sauvegarde.
type backupEntry struct {
	group  string
	p      tp
	offset int64
}

// restoreChanges ramène chaque groupe de la sauvegarde à l'offset noté. Une
// partition introuvable fait tout refuser : la restauration serait partielle.
func restoreChanges(s *state, es []backupEntry) ([]change, error) {
	exists := map[tp]bool{}
	for _, p := range s.partitions {
		exists[p] = true
	}
	var missing []string
	for _, e := range es {
		if !exists[e.p] {
			missing = append(missing, fmt.Sprintf("%s/%d", e.p.topic, e.p.partition))
		}
	}
	if len(missing) > 0 {
		return nil, refusal("partitions_gone", "partitions not found in the cluster: "+strings.Join(missing, ", "), missing...)
	}
	var cs []change
	for _, e := range es {
		cur := s.group(e.group).offset(e.p)
		if cur != e.offset {
			cs = append(cs, change{e.group, e.p, cur, e.offset})
		}
	}
	sortChanges(cs)
	return cs, nil
}
