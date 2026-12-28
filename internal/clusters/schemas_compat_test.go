package clusters

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"koncierge/internal/auth"
	"koncierge/internal/registry/fake"
)

// The schemas of these tests are the second version of orders-value (see
// fake.Demo) with one more field: one that has a default, which the registry
// takes at the level BACKWARD, and one that has none, which it refuses.
const (
	orderBase         = `{"type":"record","name":"Order","namespace":"shop.orders","fields":[{"name":"id","type":"string"},{"name":"customer","type":"string"},{"name":"amount","type":"double"},{"name":"currency","type":"string"},{"name":"channel","type":"string","default":"web"}`
	orderCompatible   = orderBase + `,{"name":"note","type":"string","default":""}]}`
	orderIncompatible = orderBase + `,{"name":"region","type":"string"}]}`
)

// compatRig serves a simulated cluster open to actions, whose registry is the
// demonstration one.
func compatRig(t *testing.T) *rig {
	t.Helper()
	r := rigWith(t, "clusters:\n  - id: demo\n    name: Demo\n    sim: small\n    actions: {enabled: true}\n    schema_registry: {sim: true}\n")
	r.run(2)
	return r
}

// compat tests a schema against a subject, as the interface does.
func (r *rig) compat(subject string, body map[string]any) (int, compatOut) {
	r.t.Helper()
	status, out := r.post("/api/v1/clusters/demo/schemas/"+subject+"/compatibility", body)
	var got compatOut
	if status == 200 {
		if err := json.Unmarshal(out, &got); err != nil {
			r.t.Fatalf("compatibility %s: %v: %s", subject, err, out)
		}
	}
	return status, got
}

// versionsOf reads at the registry itself the versions of a subject, and the
// number of subjects it holds: what a test must leave as it found it.
func (r *rig) versionsOf(subject string) (versions []int, subjects int) {
	r.t.Helper()
	names, err := r.c.schemas.Subjects(r.ctx)
	if err != nil {
		r.t.Fatal(err)
	}
	versions, _ = r.c.schemas.Versions(r.ctx, subject)
	return versions, len(names)
}

func TestACompatibleSchemaIsSaidCompatibleAndNothingIsRegistered(t *testing.T) {
	r := compatRig(t)
	before, total := r.versionsOf("orders-value")
	status, got := r.compat("orders-value", map[string]any{"schema": orderCompatible, "type": "AVRO"})
	if status != 200 || !got.Compatible || got.Note != "" || got.Level != "BACKWARD" || got.Messages == nil || len(got.Messages) != 0 {
		t.Fatalf("compatible: %d %+v", status, got)
	}
	// The type is Avro when it is left out, and the last version when no version is asked for.
	if status, got = r.compat("orders-value", map[string]any{"schema": orderCompatible}); status != 200 || !got.Compatible {
		t.Errorf("without a type: %d %+v", status, got)
	}
	// The same, asked for a version.
	if status, got = r.compat("orders-value", map[string]any{"schema": orderCompatible, "version": 2}); status != 200 || !got.Compatible {
		t.Errorf("version 2: %d %+v", status, got)
	}
	// A test registers nothing, even a compatible schema.
	if after, n := r.versionsOf("orders-value"); !slices.Equal(after, before) || n != total {
		t.Errorf("versions %v -> %v, subjects %d -> %d", before, after, total, n)
	}
}

func TestAnIncompatibleSchemaIsToldWithTheReasonsOfTheRegistry(t *testing.T) {
	r := compatRig(t)
	before, total := r.versionsOf("orders-value")
	status, got := r.compat("orders-value", map[string]any{"schema": orderIncompatible, "type": "AVRO"})
	if status != 200 || got.Compatible || got.Level != "BACKWARD" || len(got.Messages) != 1 {
		t.Fatalf("incompatible: %d %+v", status, got)
	}
	// The reason is the registry's, and names the field.
	if m := got.Messages[0]; !strings.Contains(m, "READER_FIELD_MISSING_DEFAULT_VALUE") || !strings.Contains(m, "region") {
		t.Errorf("reason: %s", m)
	}
	// A subject with a level of its own is tested at that level.
	if status, got = r.compat("audit-log-value", map[string]any{"schema": `{"type":"record","name":"AuditEntry","namespace":"shop.audit","fields":[{"name":"actor","type":"string"}]}`}); status != 200 || got.Level != "FULL" || got.Compatible {
		t.Errorf("audit-log-value: %d %+v", status, got)
	}
	if after, n := r.versionsOf("orders-value"); !slices.Equal(after, before) || n != total {
		t.Errorf("versions %v -> %v, subjects %d -> %d", before, after, total, n)
	}
}

// A subject that the registry does not have has nothing to be compatible with.
func TestASchemaForANewSubjectIsCompatibleByDefinition(t *testing.T) {
	r := compatRig(t)
	status, got := r.compat("brand-new-value", map[string]any{"schema": orderIncompatible})
	if status != 200 || !got.Compatible || got.Note != "new_subject" || got.Level != "BACKWARD" || got.Messages == nil || len(got.Messages) != 0 {
		t.Fatalf("new subject: %d %+v", status, got)
	}
	if _, n := r.versionsOf("brand-new-value"); n != 8 {
		t.Errorf("the registry holds %d subjects, it held 8", n)
	}
	if status := r.get("/api/v1/clusters/demo/schemas/brand-new-value", nil); status != 404 {
		t.Errorf("the new subject exists now: %d", status)
	}
	// A version that the subject does not have is not a new subject.
	if status, _ := r.compat("orders-value", map[string]any{"schema": orderCompatible, "version": 9}); status != 404 {
		t.Errorf("version 9: %d", status)
	}
}

func TestACandidateThatIsNotASchemaIsRefused(t *testing.T) {
	r := compatRig(t)
	for name, tc := range map[string]struct {
		body   map[string]any
		status int
	}{
		"no schema":                      {map[string]any{"type": "AVRO"}, 400},
		"a blank schema":                 {map[string]any{"schema": "  \n"}, 400},
		"a type of the moon":             {map[string]any{"schema": orderCompatible, "type": "XML"}, 400},
		"a lower case type":              {map[string]any{"schema": orderCompatible, "type": "avro"}, 400},
		"a negative version":             {map[string]any{"schema": orderCompatible, "version": -1}, 400},
		"a field not known":              {map[string]any{"schema": orderCompatible, "level": "NONE"}, 400},
		"an Avro that is not JSON":       {map[string]any{"schema": "{not json", "type": "AVRO"}, 422},
		"a JSON Schema that is not JSON": {map[string]any{"schema": "{not json", "type": "JSON"}, 422},
		"a negative version, no type":    {map[string]any{"schema": orderCompatible, "version": -3}, 400},
	} {
		status, out := r.post("/api/v1/clusters/demo/schemas/orders-value/compatibility", tc.body)
		if status != tc.status {
			t.Errorf("%s: %d %s, want %d", name, status, out, tc.status)
		}
		if tc.status == 422 && !strings.Contains(string(out), `"invalid_schema"`) {
			t.Errorf("%s: %s", name, out)
		}
	}
}

// The test is open to every role: it reads, and writes nothing.
func TestAReaderMayTestASchemaButOnlyWhereTheClusterHasARegistry(t *testing.T) {
	rr := serveRoles(t, `
auth:
  mode: local
clusters:
  - {id: a, sim: small, schema_registry: {sim: true}}
  - {id: b, sim: small}
  - {id: c, sim: small, schema_registry: {sim: true}}
`)
	rr.addLocal("rita", auth.RoleNone, map[string]auth.Role{"a": auth.RoleReader, "b": auth.RoleReader, "c": auth.RoleNone})
	rita := rr.must("rita", localPassword)
	body := map[string]any{"schema": orderCompatible}
	_, unknown := rita.do("POST", "/api/v1/clusters/zzz/schemas/orders-value/compatibility", body)
	for id, want := range map[string]int{"a": 200, "b": 404, "c": 404} {
		status, out := rita.do("POST", "/api/v1/clusters/"+id+"/schemas/orders-value/compatibility", body)
		if status != want {
			t.Errorf("%s: %d %s, want %d", id, status, out, want)
		}
		// A cluster of which she has no role is a cluster that does not exist; one without a registry says so.
		if id == "b" && !strings.Contains(out, `"no_schema_registry"`) || id == "c" && out != unknown {
			t.Errorf("%s: %s", id, out)
		}
	}
}

func TestARegistryThatDoesNotAnswerIsABadGatewayForTheTestToo(t *testing.T) {
	down := httptest.NewServer(http.NotFoundHandler())
	down.Close()
	r := rigWith(t, fmt.Sprintf("clusters:\n  - id: demo\n    sim: small\n    schema_registry: {urls: ['%s']}\n", down.URL))
	r.run(2)
	status, out := r.post("/api/v1/clusters/demo/schemas/orders-value/compatibility", map[string]any{"schema": orderCompatible})
	if status != 502 || !strings.Contains(string(out), `"schema_registry_unreachable"`) {
		t.Errorf("registry down: %d %s", status, out)
	}
}

// --- schema.compat -------------------------------------------------------------------------

// stateOf reads the levels at the registry, as an operator who looks there would.
func (r *rig) stateOf(subject string) compatState {
	r.t.Helper()
	st, err := r.c.readCompat(r.ctx, subject)
	if err != nil {
		r.t.Fatal(err)
	}
	return st
}

func decodeState(t *testing.T, raw json.RawMessage) compatState {
	t.Helper()
	var st compatState
	if err := json.Unmarshal(raw, &st); err != nil {
		t.Fatalf("state %s: %v", raw, err)
	}
	return st
}

func TestTheLevelOfASubjectIsChangedThroughAPreviewThenGoesBackToTheGlobalOne(t *testing.T) {
	r := compatRig(t)
	body := actionBody{Kind: actSchemaCompat, Subject: "orders-value", Level: "FULL"}

	p := r.plan(body)
	if len(p.Blockers) != 0 || len(p.Warnings) != 0 || p.Target != "orders-value" || !p.Reversible || p.Destructive || p.Fingerprint == "" {
		t.Fatalf("plan: %+v", p)
	}
	if got := decodeState(t, p.Before); got != (compatState{Subject: "orders-value", Global: "BACKWARD", Effective: "BACKWARD"}) {
		t.Errorf("before: %+v", got)
	}
	if got := decodeState(t, p.After); got != (compatState{Subject: "orders-value", Own: "FULL", Global: "BACKWARD", Effective: "FULL"}) {
		t.Errorf("after: %+v", got)
	}
	// A preview writes nothing.
	if st := r.stateOf("orders-value"); st.Own != "" {
		t.Fatalf("the plan wrote: %+v", st)
	}

	status, out := r.execute(body, p.Fingerprint, "")
	if status != 200 {
		t.Fatalf("execute: %d %s", status, out)
	}
	// What the registry says now is what the preview showed, and what the answer reads back.
	want := compatState{Subject: "orders-value", Own: "FULL", Global: "BACKWARD", Effective: "FULL"}
	if got := r.stateOf("orders-value"); got != want {
		t.Errorf("registry: %+v", got)
	}
	var done struct{ Result compatState }
	if err := json.Unmarshal(out, &done); err != nil || done.Result != want {
		t.Errorf("answer: %s", out)
	}
	var subject subjectOut
	r.get("/api/v1/clusters/demo/schemas/orders-value", &subject)
	if subject.Level != (levelOut{Subject: "FULL", Global: "BACKWARD", Effective: "FULL"}) {
		t.Errorf("level of the subject: %+v", subject.Level)
	}
	// The versions are untouched.
	if !slices.Equal(subject.Versions, []int{1, 2}) {
		t.Errorf("versions: %v", subject.Versions)
	}

	// It is in the audit trail, with what was seen and what was read back.
	a := r.lastAudit()
	var details struct {
		Before, After, Result compatState
	}
	if a.Action != "action.schema.compat" || a.Target != "demo/orders-value" {
		t.Fatalf("audit: %+v", a)
	}
	if err := json.Unmarshal(a.Details, &details); err != nil || details.Before.Own != "" || details.After.Own != "FULL" || details.Result != want {
		t.Errorf("audit details: %s", a.Details)
	}

	// The same again has nothing to do, and the execution refuses it as the preview does.
	again := r.plan(body)
	if !again.blockedBy("no_change") {
		t.Errorf("again: %+v", again.Blockers)
	}
	if status, out := r.execute(body, again.Fingerprint, ""); status != 409 || !strings.Contains(string(out), "plan_blocked") {
		t.Errorf("execute again: %d %s", status, out)
	}

	// Back to the global level: the level of the subject goes, and the registry says so.
	reset := actionBody{Kind: actSchemaCompat, Subject: "orders-value", Reset: true}
	p = r.plan(reset)
	// FULL goes back to BACKWARD: the registry checks less than it did, and the plan says so.
	if len(p.Blockers) != 0 || len(p.Warnings) != 1 || !p.warns("compat_looser") {
		t.Fatalf("reset plan: %+v", p)
	}
	if got := decodeState(t, p.After); got != (compatState{Subject: "orders-value", Global: "BACKWARD", Effective: "BACKWARD"}) {
		t.Errorf("reset after: %+v", got)
	}
	if status, out := r.execute(reset, p.Fingerprint, ""); status != 200 {
		t.Fatalf("execute reset: %d %s", status, out)
	}
	if got := r.stateOf("orders-value"); got != (compatState{Subject: "orders-value", Global: "BACKWARD", Effective: "BACKWARD"}) {
		t.Errorf("registry after the reset: %+v", got)
	}
	if !r.plan(reset).blockedBy("no_change") {
		t.Error("a subject that follows the global level has nothing to reset")
	}
	if a := r.lastAudit(); a.Action != "action.schema.compat" || a.Target != "demo/orders-value" {
		t.Errorf("audit of the reset: %+v", a)
	}
}

func TestTheGlobalLevelIsChangedAndTheSubjectsThatHaveTheirOwnKeepIt(t *testing.T) {
	r := compatRig(t)
	body := actionBody{Kind: actSchemaCompat, Level: "FORWARD"}
	p := r.plan(body)
	if p.Target != globalTarget || len(p.Blockers) != 0 {
		t.Fatalf("plan: %+v", p)
	}
	if got := decodeState(t, p.Before); got != (compatState{Global: "BACKWARD", Effective: "BACKWARD"}) {
		t.Errorf("before: %+v", got)
	}
	if got := decodeState(t, p.After); got != (compatState{Global: "FORWARD", Effective: "FORWARD"}) {
		t.Errorf("after: %+v", got)
	}
	// BACKWARD to FORWARD stops checking what BACKWARD checked.
	if !p.warns("compat_looser") || p.Warnings[0].Detail != "BACKWARD → FORWARD" {
		t.Errorf("warnings: %+v", p.Warnings)
	}
	if status, out := r.execute(body, p.Fingerprint, ""); status != 200 {
		t.Fatalf("execute: %d %s", status, out)
	}
	var list schemasOut
	r.get("/api/v1/clusters/demo/schemas", &list)
	levels := map[string]string{}
	for _, it := range list.Items {
		levels[it.Subject] = it.Level
	}
	if list.GlobalLevel != "FORWARD" || levels["orders-value"] != "FORWARD" || levels["audit-log-value"] != "FULL" {
		t.Errorf("global %s, levels %v", list.GlobalLevel, levels)
	}
	if a := r.lastAudit(); a.Action != "action.schema.compat" || a.Target != "demo/"+globalTarget {
		t.Errorf("audit: %+v", a)
	}
	if !r.plan(body).blockedBy("no_change") {
		t.Error("the global level is already FORWARD")
	}
	// The registry has no level of the registry to reset: the subjects have.
	if status, _ := r.post("/api/v1/clusters/demo/actions/plan", actionBody{Kind: actSchemaCompat, Reset: true}); status != 400 {
		t.Errorf("reset of the global level: %d", status)
	}
}

// NONE and the levels that check less warn; those that check as much or more do not.
func TestAWeakerLevelIsWarnedOf(t *testing.T) {
	r := compatRig(t)
	type want struct {
		warns, detail string
		noChange      bool
	}
	set := func(subject, level string) actionBody {
		return actionBody{Kind: actSchemaCompat, Subject: subject, Level: level}
	}
	reset := func(subject string) actionBody {
		return actionBody{Kind: actSchemaCompat, Subject: subject, Reset: true}
	}
	for name, tc := range map[string]struct {
		body actionBody
		want want
	}{
		"NONE on a subject":             {set("orders-value", "NONE"), want{warns: "compat_none"}},
		"NONE for all":                  {set("", "NONE"), want{warns: "compat_none"}},
		"FULL where it is FULL already": {set("audit-log-value", "FULL"), want{noChange: true}},
		"FULL to BACKWARD":              {set("audit-log-value", "BACKWARD"), want{warns: "compat_looser", detail: "FULL → BACKWARD"}},
		"FULL to FORWARD":               {set("audit-log-value", "FORWARD"), want{warns: "compat_looser", detail: "FULL → FORWARD"}},
		"BACKWARD to FORWARD":           {set("orders-value", "FORWARD"), want{warns: "compat_looser", detail: "BACKWARD → FORWARD"}},
		"BACKWARD to FULL":              {set("orders-value", "FULL"), want{}},
		"BACKWARD to transitive":        {set("orders-value", "BACKWARD_TRANSITIVE"), want{}},
		"a reset that loosens":          {reset("audit-log-value"), want{warns: "compat_looser", detail: "FULL → BACKWARD"}},
		"a reset of a level not set":    {reset("orders-value"), want{noChange: true}},
		"the global level, pinned":      {set("orders-value", "BACKWARD"), want{}},
	} {
		p := r.plan(tc.body)
		switch {
		case tc.want.warns == "" && len(p.Warnings) != 0:
			t.Errorf("%s: warns %+v", name, p.Warnings)
		case tc.want.warns != "" && (len(p.Warnings) != 1 || !p.warns(tc.want.warns) || p.Warnings[0].Detail != tc.want.detail):
			t.Errorf("%s: wanted %s %q, got %+v", name, tc.want.warns, tc.want.detail, p.Warnings)
		}
		if p.blockedBy("no_change") != tc.want.noChange {
			t.Errorf("%s: blockers %+v", name, p.Blockers)
		}
	}
	// A level of its own that equals the global one is a change: the subject stops following it.
	p := r.plan(set("orders-value", "BACKWARD"))
	if got := decodeState(t, p.After); got.Own != "BACKWARD" || got.Effective != "BACKWARD" {
		t.Errorf("pinned: %+v", got)
	}
}

func TestWhichLevelsLoosen(t *testing.T) {
	for _, tc := range []struct {
		from, to string
		want     bool
	}{
		{"BACKWARD", "NONE", true},
		{"NONE", "BACKWARD", false},
		{"NONE", "NONE", false},
		{"FULL", "BACKWARD", true},
		{"BACKWARD", "FULL", false},
		{"FULL_TRANSITIVE", "FULL", true},
		{"FULL", "FULL_TRANSITIVE", false},
		{"BACKWARD_TRANSITIVE", "BACKWARD", true},
		{"BACKWARD", "FORWARD", true},
		{"FORWARD", "BACKWARD", true},
		{"BACKWARD", "BACKWARD", false},
	} {
		if got := loosens(tc.from, tc.to); got != tc.want {
			t.Errorf("%s -> %s: %v, want %v", tc.from, tc.to, got, tc.want)
		}
	}
}

// The level is what the registry judges by: the same schema is refused, then taken, then refused again.
func TestTheNewLevelDecidesWhatTheRegistryTakesButTheVersionsStay(t *testing.T) {
	r := compatRig(t)
	incompatible := func() bool {
		t.Helper()
		status, got := r.compat("orders-value", map[string]any{"schema": orderIncompatible})
		if status != 200 {
			t.Fatalf("compatibility: %d", status)
		}
		return !got.Compatible
	}
	if !incompatible() {
		t.Fatal("the schema is taken at BACKWARD")
	}
	none := actionBody{Kind: actSchemaCompat, Subject: "orders-value", Level: "NONE"}
	p := r.plan(none)
	if !p.warns("compat_none") {
		t.Fatalf("warnings: %+v", p.Warnings)
	}
	r.apply(none)
	if incompatible() {
		t.Error("the schema is refused at NONE")
	}
	status, got := r.compat("orders-value", map[string]any{"schema": orderIncompatible})
	if status != 200 || got.Level != "NONE" {
		t.Errorf("level told by the test: %d %+v", status, got)
	}
	r.apply(actionBody{Kind: actSchemaCompat, Subject: "orders-value", Reset: true})
	if !incompatible() {
		t.Error("the schema is taken again once the subject follows the global level")
	}
	if versions, subjects := r.versionsOf("orders-value"); !slices.Equal(versions, []int{1, 2}) || subjects != 8 {
		t.Errorf("versions %v, subjects %d: the tests registered something", versions, subjects)
	}
}

func TestASubjectWithoutASchemaYetCanHaveItsLevelSet(t *testing.T) {
	r := compatRig(t)
	p := r.plan(actionBody{Kind: actSchemaCompat, Subject: "later-value", Level: "FULL"})
	if len(p.Blockers) != 0 || !p.warns("subject_unknown") {
		t.Fatalf("plan: %+v", p)
	}
	r.apply(actionBody{Kind: actSchemaCompat, Subject: "later-value", Level: "FULL"})
	if st := r.stateOf("later-value"); st.Own != "FULL" {
		t.Errorf("state: %+v", st)
	}
	// It makes no subject: the registry lists the subjects that have a schema.
	if _, n := r.versionsOf("later-value"); n != 8 {
		t.Errorf("subjects: %d", n)
	}
}

func TestAPlanOfALevelThatIsNotOneIsRefused(t *testing.T) {
	r := compatRig(t)
	for name, body := range map[string]actionBody{
		"no level":            {Kind: actSchemaCompat, Subject: "orders-value"},
		"a level of the moon": {Kind: actSchemaCompat, Subject: "orders-value", Level: "STRICT"},
		"lower case":          {Kind: actSchemaCompat, Subject: "orders-value", Level: "full"},
		"a level and a reset": {Kind: actSchemaCompat, Subject: "orders-value", Level: "FULL", Reset: true},
		"a reset of nothing":  {Kind: actSchemaCompat, Reset: true},
	} {
		if status, out := r.post("/api/v1/clusters/demo/actions/plan", body); status != 400 {
			t.Errorf("%s: %d %s", name, status, out)
		}
	}
}

// What was previewed is not run on a registry that moved.
func TestTheFingerprintChangesWithTheLevelsBetweenThePlanAndTheExecution(t *testing.T) {
	r := compatRig(t)
	body := actionBody{Kind: actSchemaCompat, Subject: "orders-value", Level: "FULL"}

	// The level of the subject is changed by someone else.
	p := r.plan(body)
	if err := r.c.schemas.SetLevel(r.ctx, "orders-value", "FORWARD"); err != nil {
		t.Fatal(err)
	}
	status, out := r.execute(body, p.Fingerprint, "")
	if status != 409 || !strings.Contains(string(out), "plan_stale") {
		t.Fatalf("stale: %d %s", status, out)
	}
	if st := r.stateOf("orders-value"); st.Own != "FORWARD" {
		t.Errorf("the stale plan wrote: %+v", st)
	}
	if fresh := r.plan(body); fresh.Fingerprint == p.Fingerprint {
		t.Error("the fingerprint ignores the level of the subject")
	}

	// So is the global level, which a subject follows.
	r = compatRig(t)
	p = r.plan(body)
	if err := r.c.schemas.SetLevel(r.ctx, "", "NONE"); err != nil {
		t.Fatal(err)
	}
	if status, out := r.execute(body, p.Fingerprint, ""); status != 409 || !strings.Contains(string(out), "plan_stale") {
		t.Errorf("stale on the global level: %d %s", status, out)
	}

	// Someone sets the very level that was asked for: nothing is left to do.
	r = compatRig(t)
	p = r.plan(body)
	if err := r.c.schemas.SetLevel(r.ctx, "orders-value", "FULL"); err != nil {
		t.Fatal(err)
	}
	if status, out := r.execute(body, p.Fingerprint, ""); status != 409 || !strings.Contains(string(out), "plan_blocked") {
		t.Errorf("already there: %d %s", status, out)
	}

	// A fingerprint is for the request it was shown for.
	r = compatRig(t)
	p = r.plan(body)
	other := actionBody{Kind: actSchemaCompat, Subject: "orders-value", Level: "FULL_TRANSITIVE"}
	if status, out := r.execute(other, p.Fingerprint, ""); status != 409 || !strings.Contains(string(out), "plan_stale") {
		t.Errorf("another request: %d %s", status, out)
	}
	if st := r.stateOf("orders-value"); st.Own != "" {
		t.Errorf("written: %+v", st)
	}
}

// The change needs an operator, an open cluster and a registry: the answers tell which door is shut.
func TestOnlyAnOperatorOfAnOpenClusterChangesALevel(t *testing.T) {
	rr := serveRoles(t, `
auth:
  mode: local
clusters:
  - {id: a, sim: small, actions: {enabled: true}, schema_registry: {sim: true}}
  - {id: b, sim: small, actions: {enabled: true}, schema_registry: {sim: true}}
  - {id: c, sim: small, schema_registry: {sim: true}}
  - {id: d, sim: small, actions: {enabled: true}}
  - {id: e, sim: small, actions: {enabled: true}, schema_registry: {sim: true}}
`)
	rr.addLocal("alice", auth.RoleNone, map[string]auth.Role{"a": auth.RoleOperator, "b": auth.RoleReader, "c": auth.RoleOperator, "d": auth.RoleOperator, "e": auth.RoleNone})
	alice := rr.must("alice", localPassword)
	body := actionBody{Kind: actSchemaCompat, Subject: "orders-value", Level: "FULL"}
	for id, want := range map[string]map[string]int{
		"a": {"plan": 200, "execute": 409}, // the execution wants the fingerprint of a preview
		"b": {"plan": 403, "execute": 403}, // a reader
		"c": {"plan": 403, "execute": 403}, // actions are not enabled
		"d": {"plan": 404, "execute": 404}, // no registry
		"e": {"plan": 404, "execute": 404}, // no role: a cluster that does not exist
	} {
		for path, status := range want {
			got, out := alice.do("POST", "/api/v1/clusters/"+id+"/actions/"+path, body)
			if got != status {
				t.Errorf("%s on %s: %d %s", path, id, got, out)
			}
			switch id {
			case "b":
				if !strings.Contains(out, `"forbidden"`) {
					t.Errorf("%s on b: %s", path, out)
				}
			case "c":
				if !strings.Contains(out, `"actions_disabled"`) {
					t.Errorf("%s on c: %s", path, out)
				}
			case "d":
				if !strings.Contains(out, `"no_schema_registry"`) {
					t.Errorf("%s on d: %s", path, out)
				}
			}
		}
	}
}

// A registry that refuses the write: the failure is told, audited, and the level stays.
func TestARegistryThatRefusesTheWriteLeavesTheLevelAndIsInTheAudit(t *testing.T) {
	reg := fake.Demo()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		if req.Method == http.MethodPut {
			http.Error(w, `{"error_code":42205,"message":"Subject 'orders-value' is in read-only mode"}`, http.StatusUnprocessableEntity)
			return
		}
		reg.ServeHTTP(w, req)
	}))
	t.Cleanup(srv.Close)
	r := rigWith(t, fmt.Sprintf("clusters:\n  - id: demo\n    sim: small\n    actions: {enabled: true}\n    schema_registry: {urls: ['%s']}\n", srv.URL))
	r.run(2)
	body := actionBody{Kind: actSchemaCompat, Subject: "orders-value", Level: "FULL"}
	p := r.plan(body)
	status, out := r.execute(body, p.Fingerprint, "")
	if status != 502 || !strings.Contains(string(out), "action_failed") || !strings.Contains(string(out), "read-only mode") {
		t.Fatalf("refused: %d %s", status, out)
	}
	if st := r.stateOf("orders-value"); st.Own != "" {
		t.Errorf("state: %+v", st)
	}
	if a := r.lastAudit(); a.Action != "action.failed.schema.compat" || a.Target != "demo/orders-value" || !strings.Contains(string(a.Details), "read-only mode") {
		t.Errorf("audit: %+v %s", a, a.Details)
	}
}

// The names of the subjects are kept for a moment; a change of level has them read again.
func TestTheNamesOfTheSubjectsAreReadAgainAfterAChange(t *testing.T) {
	reg := fake.Demo()
	srv := httptest.NewServer(reg)
	t.Cleanup(srv.Close)
	r := rigWith(t, fmt.Sprintf("clusters:\n  - id: demo\n    sim: small\n    actions: {enabled: true}\n    schema_registry: {urls: ['%s']}\n", srv.URL))
	r.run(2)
	total := func() int {
		var list schemasOut
		r.get("/api/v1/clusters/demo/schemas", &list)
		return list.Total
	}
	if n := total(); n != 8 {
		t.Fatalf("subjects: %d", n)
	}
	reg.Add("fresh-value", fake.Avro, `{"type":"string"}`)
	if n := total(); n != 8 {
		t.Fatalf("the names are kept for a moment: %d", n)
	}
	r.apply(actionBody{Kind: actSchemaCompat, Subject: "orders-value", Level: "FULL"})
	if n := total(); n != 9 {
		t.Errorf("subjects after the change: %d, want 9", n)
	}
}

// The test draws the schema against the version it was tested against; nothing is drawn for a new subject or another type.
func TestATestedSchemaIsDrawn(t *testing.T) {
	r := compatRig(t)
	status, got := r.compat("orders-value", map[string]any{"schema": orderIncompatible})
	d := got.Diff
	if status != 200 || d == nil || d.From != 2 || d.To != 0 || !d.Comparable || d.Result == nil || len(d.Fields) == 0 || d.Order != orderProducersFirst {
		t.Fatalf("%d %+v", status, d)
	}
	if _, got = r.compat("orders-value", map[string]any{"schema": orderCompatible, "version": 1}); got.Diff == nil || got.Diff.From != 1 {
		t.Errorf("version 1: %+v", got.Diff)
	}
	if _, got = r.compat("brand-new-value", map[string]any{"schema": orderCompatible}); got.Diff != nil {
		t.Errorf("a new subject: %+v", got.Diff)
	}
	if _, got = r.compat("orders-value", map[string]any{"schema": `{"type":"object"}`, "type": "JSON"}); got.Diff != nil {
		t.Errorf("another type: %+v", got.Diff)
	}
}
