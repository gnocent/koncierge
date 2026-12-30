package clusters

import (
	"encoding/json"
	"errors"
	"net/http"
	"slices"
	"strings"
	"testing"

	"koncierge/internal/config"
	"koncierge/internal/registry"
	"koncierge/internal/registry/fake"
)

// writeRig is a compatRig whose registry is one that the test keeps hold of: it sets its modes and
// registers what a colleague would. wrap, when given, stands between the cluster and the registry.
func writeRig(t *testing.T, wrap ...func(http.RoundTripper) http.RoundTripper) (*rig, *fake.Registry) {
	t.Helper()
	r := compatRig(t)
	reg := fake.Demo()
	var rt http.RoundTripper = reg.Transport()
	for _, w := range wrap {
		rt = w(rt)
	}
	client, err := registry.New(config.SchemaRegistry{URLs: []string{fake.SimURL}}, rt)
	if err != nil {
		t.Fatal(err)
	}
	r.c.schemas = client
	return r, reg
}

type roundTripper func(*http.Request) (*http.Response, error)

func (f roundTripper) RoundTrip(req *http.Request) (*http.Response, error) { return f(req) }

// stateIn reads the state of a subject that a plan shows, before or after.
func stateIn(t *testing.T, raw json.RawMessage) registerState {
	t.Helper()
	var st registerState
	if err := json.Unmarshal(raw, &st); err != nil {
		t.Fatalf("state %s: %v", raw, err)
	}
	return st
}

func register(subject, schema string) actionBody {
	return actionBody{Kind: actSchemaRegister, Subject: subject, Schema: schema}
}

func TestAVersionIsRegisteredThroughAPreviewAndItsIdentifierIsGiven(t *testing.T) {
	r, reg := writeRig(t)
	body := register("orders-value", orderCompatible)

	p := r.plan(body)
	if len(p.Blockers) != 0 || len(p.Warnings) != 0 || p.Target != "orders-value" || p.Destructive || p.Reversible || p.Fingerprint == "" {
		t.Fatalf("plan: %+v", p)
	}
	if got := stateIn(t, p.Before); got.Version != 2 || got.Type != "AVRO" || got.Level != "BACKWARD" || got.Mode != "READWRITE" || got.ID != reg.ID("orders-value", 2) {
		t.Errorf("before: %+v", got)
	}
	if got := stateIn(t, p.After); got.Version != 3 || got.Type != "AVRO" || got.ID != 0 {
		t.Errorf("after: %+v", got)
	}
	// A preview registers nothing.
	if v, _ := r.versionsOf("orders-value"); !slices.Equal(v, []int{1, 2}) {
		t.Fatalf("the plan registered: %v", v)
	}

	status, out := r.execute(body, p.Fingerprint, "")
	if status != 200 {
		t.Fatalf("execute: %d %s", status, out)
	}
	var done struct{ Result registered }
	if err := json.Unmarshal(out, &done); err != nil || done.Result.Subject != "orders-value" || done.Result.Version != 3 || done.Result.ID == 0 || done.Result.Reread {
		t.Fatalf("answer: %s (%v)", out, err)
	}
	if v, _ := r.versionsOf("orders-value"); !slices.Equal(v, []int{1, 2, 3}) {
		t.Errorf("versions: %v", v)
	}
	if reg.ID("orders-value", 3) != done.Result.ID {
		t.Errorf("identifier %d, the registry says %d", done.Result.ID, reg.ID("orders-value", 3))
	}
	a := r.lastAudit()
	if a.Action != "action.schema.register" || a.Target != "demo/orders-value" {
		t.Fatalf("audit: %+v", a)
	}
	// The same again is a schema that the subject holds: told, with its version and its identifier, not blocked.
	again := r.plan(body)
	if len(again.Blockers) != 0 || !again.warns("already_registered") {
		t.Fatalf("again: %+v", again)
	}
	if n := again.Warnings[0]; n.Detail != "version 3, id "+itoaID(done.Result.ID) {
		t.Errorf("warning: %+v", n)
	}
	if got := stateIn(t, again.After); got.Version != 3 || got.ID != done.Result.ID {
		t.Errorf("after: %+v", got)
	}
	if status, out := r.execute(body, again.Fingerprint, ""); status != 200 || !strings.Contains(string(out), `"version":3`) {
		t.Fatalf("again: %d %s", status, out)
	}
	if v, _ := r.versionsOf("orders-value"); !slices.Equal(v, []int{1, 2, 3}) {
		t.Errorf("versions after the same again: %v", v)
	}
}

func itoaID(n int) string {
	b, _ := json.Marshal(n)
	return string(b)
}

func TestARegistrationThatTheRegistryRefusesIsBlockedWithItsOwnWords(t *testing.T) {
	r, _ := writeRig(t)
	p := r.plan(register("orders-value", orderIncompatible))
	if len(p.Blockers) != 1 || p.Blockers[0].Code != "incompatible" || !strings.Contains(p.Blockers[0].Detail, "READER_FIELD_MISSING_DEFAULT_VALUE") || !strings.Contains(p.Blockers[0].Detail, "region") {
		t.Fatalf("blockers: %+v", p.Blockers)
	}
	status, out := r.execute(register("orders-value", orderIncompatible), p.Fingerprint, "")
	if status != 409 || !strings.Contains(string(out), "plan_blocked") {
		t.Errorf("execute: %d %s", status, out)
	}
	// A schema that is not one: the registry says so.
	bad := r.plan(register("orders-value", "{not json"))
	if len(bad.Blockers) != 1 || bad.Blockers[0].Code != "invalid_schema" || !strings.Contains(bad.Blockers[0].Detail, "42201") && !strings.Contains(bad.Blockers[0].Detail, "422") {
		t.Errorf("invalid: %+v", bad.Blockers)
	}
	if v, n := r.versionsOf("orders-value"); !slices.Equal(v, []int{1, 2}) || n != 8 {
		t.Errorf("versions %v, subjects %d", v, n)
	}
}

func TestAFirstVersionCreatesTheSubjectAndItsNameIsInTheListAtOnce(t *testing.T) {
	r, _ := writeRig(t)
	var before schemasOut
	r.get("/api/v1/clusters/demo/schemas", &before)
	body := actionBody{Kind: actSchemaRegister, Subject: "fresh-value", SchemaType: "PROTOBUF",
		Schema:     "syntax = \"proto3\";\nimport \"common/money.proto\";\nmessage Fresh { common.Money m = 1; }\n",
		References: []registry.Reference{{Name: "common/money.proto", Subject: "common-money", Version: 1}}}
	p := r.plan(body)
	if len(p.Blockers) != 0 || !p.warns("new_subject") {
		t.Fatalf("plan: %+v", p)
	}
	if got := stateIn(t, p.Before); got.Version != 0 || got.Level != "BACKWARD" {
		t.Errorf("before: %+v", got)
	}
	if got := stateIn(t, p.After); got.Version != 1 || got.Type != "PROTOBUF" {
		t.Errorf("after: %+v", got)
	}
	if status, out := r.execute(body, p.Fingerprint, ""); status != 200 {
		t.Fatalf("execute: %d %s", status, out)
	}
	var after schemasOut
	r.get("/api/v1/clusters/demo/schemas", &after)
	if after.Total != before.Total+1 || !slices.Contains(subjectNames(after.Items), "fresh-value") {
		t.Errorf("list: %d -> %d", before.Total, after.Total)
	}
	var v versionOut
	if status := r.get("/api/v1/clusters/demo/schemas/fresh-value/versions/1", &v); status != 200 || v.Type != "PROTOBUF" || len(v.References) != 1 {
		t.Errorf("version: %d %+v", status, v)
	}
}

func TestAReadOnlyRegistryTakesNothingAndTheModeOfTheSubjectWins(t *testing.T) {
	r, reg := writeRig(t)
	reg.SetMode("", "READONLY")
	p := r.plan(register("orders-value", orderCompatible))
	if !p.blockedBy("registry_readonly") || p.Blockers[0].Detail != "READONLY" {
		t.Fatalf("global READONLY: %+v", p.Blockers)
	}
	if got := stateIn(t, p.Before); got.Mode != "READONLY" {
		t.Errorf("mode: %+v", got)
	}
	if status, _ := r.execute(register("orders-value", orderCompatible), p.Fingerprint, ""); status != 409 {
		t.Errorf("execute in READONLY: %d", status)
	}
	// The subject's own mode wins, one way or the other.
	reg.SetMode("orders-value", "READWRITE")
	if p := r.plan(register("orders-value", orderCompatible)); len(p.Blockers) != 0 {
		t.Errorf("READWRITE of its own: %+v", p.Blockers)
	}
	reg.SetMode("", "READWRITE")
	reg.SetMode("orders-key", "READONLY")
	if p := r.plan(register("orders-key", `{"type":"int"}`)); !p.blockedBy("registry_readonly") {
		t.Errorf("READONLY of its own: %+v", p.Blockers)
	}
}

func TestAPlanIsStaleWhenASchemaWasRegisteredInTheMeantime(t *testing.T) {
	r, reg := writeRig(t)
	body := register("orders-value", orderCompatible)
	p := r.plan(body)
	reg.Add("orders-value", fake.Avro, orderCompatible+" ") // a colleague
	if status, out := r.execute(body, p.Fingerprint, ""); status != 409 || !strings.Contains(string(out), "plan_stale") {
		t.Errorf("execute: %d %s", status, out)
	}
	// The level is part of what the plan depends on too.
	r2, _ := writeRig(t)
	p2 := r2.plan(register("orders-value", orderCompatible))
	if err := r2.c.schemas.SetLevel(r2.ctx, "orders-value", "FULL"); err != nil {
		t.Fatal(err)
	}
	if status, out := r2.execute(register("orders-value", orderCompatible), p2.Fingerprint, ""); status != 409 || !strings.Contains(string(out), "plan_stale") {
		t.Errorf("level moved: %d %s", status, out)
	}
}

func TestARegistrationThatIsNotWellFormedIsRefused(t *testing.T) {
	r, _ := writeRig(t)
	for name, body := range map[string]actionBody{
		"no subject":                        {Kind: actSchemaRegister, Schema: orderCompatible},
		"a subject with a space at its end": {Kind: actSchemaRegister, Subject: "orders-value ", Schema: orderCompatible},
		"a dot subject":                     {Kind: actSchemaRegister, Subject: ".", Schema: orderCompatible},
		"a double dot subject":              {Kind: actSchemaRegister, Subject: "..", Schema: orderCompatible},
		"no schema":                         {Kind: actSchemaRegister, Subject: "orders-value"},
		"a blank schema":                    {Kind: actSchemaRegister, Subject: "orders-value", Schema: " \n"},
		"a type of the moon":                {Kind: actSchemaRegister, Subject: "orders-value", Schema: orderCompatible, SchemaType: "XML"},
		"a lower case type":                 {Kind: actSchemaRegister, Subject: "orders-value", Schema: orderCompatible, SchemaType: "avro"},
		"a reference without a version":     {Kind: actSchemaRegister, Subject: "orders-value", Schema: orderCompatible, References: []registry.Reference{{Name: "a", Subject: "b"}}},
	} {
		if status, out := r.post("/api/v1/clusters/demo/actions/plan", body); status != 400 {
			t.Errorf("%s: %d %s", name, status, out)
		}
	}
	// A cluster without a registry says so.
	bare := rigWith(t, openCluster)
	if status, _ := bare.post("/api/v1/clusters/demo/actions/plan", register("orders-value", orderCompatible)); status != 404 {
		t.Errorf("no registry: %d", status)
	}
}

// The answer to the registration is lost after the registry took it: the execution reads what
// the registry holds, and says so.
func TestALostAnswerIsReadAgain(t *testing.T) {
	lose := func(next http.RoundTripper) http.RoundTripper {
		return roundTripper(func(req *http.Request) (*http.Response, error) {
			resp, err := next.RoundTrip(req)
			if err == nil && req.Method == http.MethodPost && strings.HasSuffix(req.URL.Path, "/versions") {
				return nil, errors.New("Client.Timeout exceeded while awaiting headers")
			}
			return resp, err
		})
	}
	r, _ := writeRig(t, lose)
	body := register("orders-value", orderCompatible)
	p := r.plan(body)
	status, out := r.execute(body, p.Fingerprint, "")
	var done struct{ Result registered }
	if status != 200 || json.Unmarshal(out, &done) != nil || !done.Result.Reread || done.Result.Version != 3 || done.Result.ID == 0 {
		t.Fatalf("execute: %d %s", status, out)
	}
}

// A write that was not answered and that the registry did not take is an error that says the state
// was unknown; nothing was registered.
func TestALostWriteThatDidNotGoInIsAnError(t *testing.T) {
	r, _ := writeRig(t, func(next http.RoundTripper) http.RoundTripper {
		return roundTripper(func(req *http.Request) (*http.Response, error) {
			if req.Method == http.MethodPost && strings.HasSuffix(req.URL.Path, "/versions") {
				return nil, errors.New("connection reset")
			}
			return next.RoundTrip(req)
		})
	})
	body := register("orders-value", orderCompatible)
	p := r.plan(body)
	status, out := r.execute(body, p.Fingerprint, "")
	if status != 502 || !strings.Contains(string(out), "state unknown") || !strings.Contains(string(out), `"action_result_unknown"`) {
		t.Fatalf("execute: %d %s", status, out)
	}
	if v, _ := r.versionsOf("orders-value"); !slices.Equal(v, []int{1, 2}) {
		t.Errorf("versions: %v", v)
	}
	if a := r.lastAudit(); a.Action != "action.failed.schema.register" {
		t.Errorf("audit: %+v", a)
	}
}

func TestAReferenceToAnUnknownSubjectOrVersionBlocksBeforeTheRegistryIsAskedToLookTheSchemaUp(t *testing.T) {
	var lookups int
	count := func(rt http.RoundTripper) http.RoundTripper {
		return roundTripper(func(req *http.Request) (*http.Response, error) {
			if req.Method == http.MethodPost && strings.HasPrefix(req.URL.Path, "/subjects/") {
				lookups++
			}
			return rt.RoundTrip(req)
		})
	}
	r, _ := writeRig(t, count)
	for name, ref := range map[string]registry.Reference{
		"subject absent": {Name: "com.x.Money", Subject: "money-nowhere", Version: 1},
		"version absent": {Name: "com.x.Order", Subject: "orders-value", Version: 9},
	} {
		body := register("refs-value", orderCompatible)
		body.References = []registry.Reference{ref}
		p := r.plan(body)
		if len(p.Blockers) != 1 || p.Blockers[0].Code != "reference_unknown" || p.Blockers[0].Detail != ref.Name {
			t.Fatalf("%s: %+v", name, p.Blockers)
		}
		names, _ := json.Marshal(p.Blockers[0].Names)
		want := `["com.x.Money","money-nowhere","1",""]`
		if ref.Subject == "orders-value" {
			want = `["com.x.Order","orders-value","9","2"]`
		}
		if string(names) != want {
			t.Errorf("%s: names %s, want %s", name, names, want)
		}
	}
	if lookups != 0 {
		t.Errorf("the registry was asked to look the schema up %d times", lookups)
	}
}
