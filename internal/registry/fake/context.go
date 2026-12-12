package fake

import (
	"net/http"
	"slices"
	"strings"
)

// AddContext gives the registry a context besides the default one (named like ".paris"), with its own schemas by identifier: the same
// identifier can be another schema in each context. A registry that has none lists only the default context, like Confluent's.
func (r *Registry) AddContext(name string, schemas map[int]Schema) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.contexts == nil {
		r.contexts = map[string]map[int]schema{}
	}
	m := map[int]schema{}
	for id, s := range schemas {
		m[id] = schema{typ: s.Type, text: s.Text}
	}
	r.contexts[name] = m
}

// Schema is a schema given to AddContext.
type Schema struct{ Type, Text string }

func (r *Registry) listContexts(w http.ResponseWriter, _ *http.Request) {
	r.mu.Lock()
	defer r.mu.Unlock()
	out := []string{"."}
	for name := range r.contexts {
		out = append(out, name)
	}
	slices.Sort(out[1:])
	reply(w, http.StatusOK, out)
}

// contextOf reads the context out of the subject that qualifies a read (":.ctx:", or ":.ctx:subject"); ok is false for any other subject.
func contextOf(subject string) (string, bool) {
	rest, found := strings.CutPrefix(subject, ":")
	if !found {
		return "", false
	}
	name, _, found := strings.Cut(rest, ":")
	if !found || name == "" || name == "." {
		return "", false
	}
	return name, true
}

// DemoContexts is Demo with two contexts more: ".paris" and ".reprise-2025", where the identifier 1 is a schema of their own (and the 3 of the second).
func DemoContexts() *Registry {
	r := Demo()
	r.AddContext(".paris", map[int]Schema{1: {Avro, `{"type":"record","name":"Paris","fields":[{"name":"id","type":"string"}]}`}})
	// The identifier 3 is that of the second version of orders-value: the reprise keeps the same fields under another name, so the orders of a
	// topic read in this context decode (the identifier 2, the first version, is not in it).
	r.AddContext(".reprise-2025", map[int]Schema{
		1: {Avro, `{"type":"record","name":"Reprise","fields":[{"name":"ref","type":"long"}]}`},
		3: {Avro, `{"type":"record","name":"OrderReprise","namespace":"shop.reprise","fields":[{"name":"id","type":"string"},{"name":"customer","type":"string"},{"name":"amount","type":"double"},{"name":"currency","type":"string"},{"name":"channel","type":"string","default":"web"}]}`},
	})
	return r
}
