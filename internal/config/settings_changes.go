package config

import (
	"maps"
	"slices"
	"strings"
)

// NamedChange is how many things of a section are added, removed or changed, and the first names.
type NamedChange struct {
	Count int      `json:"count"`
	Names []string `json:"names"`
}

const maxChangeNames = 5

func (c *NamedChange) add(name string) {
	if c.Count++; len(c.Names) < maxChangeNames {
		c.Names = append(c.Names, name)
	}
}

// namedLists are the lists whose items are told apart, and the field that names each.
var namedLists = map[string]string{"clusters": "id", "teams": "name", "masking.rules": "name", "alerts.rules": "name", "alerts.events": "name"}

type namedThing struct {
	id, name string
	value    any
}

// namedThings are the items of the named lists of a section, and its other keys of the first level.
func namedThings(document, key string) ([]namedThing, error) {
	value, err := SectionValue(document, key)
	if err != nil {
		return nil, err
	}
	var out []namedThing
	items := func(path string, list any) {
		l, _ := list.([]any)
		for _, x := range l {
			m, _ := x.(map[string]any)
			if name, ok := m[namedLists[path]].(string); ok {
				out = append(out, namedThing{id: path + "/" + name, name: name, value: x})
			}
		}
	}
	if m, ok := value.(map[string]any); ok {
		for _, k := range []string{"rules", "events"} {
			if path := key + "." + k; namedLists[path] != "" {
				items(path, m[k])
			}
		}
		for _, k := range slices.Sorted(maps.Keys(m)) {
			if namedLists[key+"."+k] == "" {
				out = append(out, namedThing{id: k, name: k, value: m[k]})
			}
		}
	} else if namedLists[key] != "" {
		items(key, value)
	}
	return out, nil
}

// orderedLists are the named lists whose order decides: the first pattern that matches wins.
var orderedLists = map[string]bool{"teams": true, "masking.rules": true}

// reordered names the things of an ordered list that change of rank among those that stay, in their new order.
func reordered(before, after []namedThing) NamedChange {
	out := NamedChange{Names: []string{}}
	ranked := func(list, other []namedThing) []namedThing {
		var kept []namedThing
		for _, t := range list {
			path, _, _ := strings.Cut(t.id, "/")
			if orderedLists[path] && slices.ContainsFunc(other, func(o namedThing) bool { return o.id == t.id }) {
				kept = append(kept, t)
			}
		}
		return kept
	}
	was, is := ranked(before, after), ranked(after, before)
	for i := range min(len(was), len(is)) {
		if was[i].id != is[i].id {
			out.add(is[i].name)
		}
	}
	return out
}

// SectionChanges names what differs in a section from a document of settings to another, in the
// order of the text for the items of a list. It gives names, never a value.
func SectionChanges(from, to, key string) (added, removed, changed, moved NamedChange, err error) {
	added, removed, changed, moved = NamedChange{Names: []string{}}, NamedChange{Names: []string{}}, NamedChange{Names: []string{}}, NamedChange{Names: []string{}}
	before, err := namedThings(from, key)
	if err != nil {
		return
	}
	after, err := namedThings(to, key)
	if err != nil {
		return
	}
	had := map[string]any{}
	for _, t := range before {
		had[t.id] = t.value
	}
	has := map[string]bool{}
	for _, t := range after {
		has[t.id] = true
		if old, ok := had[t.id]; !ok {
			added.add(t.name)
		} else if !sameValue(old, t.value) {
			changed.add(t.name)
		}
	}
	moved = reordered(before, after)
	for _, t := range before {
		if !has[t.id] {
			removed.add(t.name)
		}
	}
	return
}
