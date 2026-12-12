//go:build bench

package recette

import "strings"

// What differs on Karapace (KC_REGISTRY=karapace, C15.2 of the v15) in the writes of the v14, written as what
// is asserted there instead of what Confluent does. Each one is a limit of Koncierge in front of Karapace 6.2.4,
// not a wrong display.

// karapaceBrokenSchema: Karapace reads the lookup of a schema in a subject that it does not have (the
// last step of the plan of a registration) as "subject not found" before it reads the schema, so the plan of
// a schema that does not parse into a new subject is not blocked: the registration is refused at the execution,
// with the reason of the registry, and nothing is registered.
func (r *ecoRun) karapaceBrokenSchema() {
	t := r.t
	broken := action{"kind": "schema.register", "subject": "v14-broken-value", "schema": `{"type":"record","name":`}
	status, p := r.plan("eco", broken)
	if status != 200 || len(p.Blockers) != 0 {
		t.Errorf("plan of a schema that does not parse into a new subject: %d, blocked by %v", status, v14Blockers(p))
	}
	status, raw := r.execute("eco", broken, p)
	if status < 400 || !strings.Contains(string(raw), "Invalid AVRO schema") {
		t.Errorf("execution of a schema that does not parse: %d %s", status, raw)
	}
	if st, _ := v14Registry(t, "GET", "/subjects/v14-broken-value/versions", nil); st != 404 {
		t.Errorf("the registry has a subject v14-broken-value after the refusal: %d", st)
	}
	t.Logf("fact: Karapace, a schema that does not parse into a new subject: the plan is not blocked (the lookup of the schema answers subject not found before the schema is read), the execution is refused with the reason of the registry (%d: %.90s) and nothing is registered", status, strings.ReplaceAll(string(raw), `\\"`, `"`))
}

// karapaceNoReadOnly: the modes of Karapace are READWRITE and IMPORT, the mode READONLY that the trial of the
// v14 sets at the registry to see Koncierge block the writes does not exist there.
func (r *ecoRun) karapaceNoReadOnly() {
	t := r.t
	status, raw := v14Registry(t, "PUT", "/mode", map[string]string{"mode": "READONLY"})
	if status != 422 {
		t.Errorf("the registry takes the mode READONLY: %d %s", status, raw)
	}
	t.Logf("fact: Karapace has no mode READONLY (PUT /mode answers %d %.80s): the blockers registry_readonly of the plans cannot be tried against it", status, raw)
}
