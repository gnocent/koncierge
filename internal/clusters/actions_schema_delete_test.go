package clusters

import (
	"encoding/json"
	"errors"
	"net/http"
	"slices"
	"strings"
	"testing"

	"koncierge/internal/registry"
)

func del(subject, scope string, version int, permanent bool) actionBody {
	return actionBody{Kind: actSchemaDelete, Subject: subject, Scope: scope, Version: version, Permanent: permanent}
}

func deletionOf(t *testing.T, raw json.RawMessage) deletionState {
	t.Helper()
	var st deletionState
	if err := json.Unmarshal(raw, &st); err != nil {
		t.Fatalf("state %s: %v", raw, err)
	}
	return st
}

// allVersions reads at the registry the versions of a subject, those deleted softly included.
func (r *rig) allVersions(subject string) []int {
	r.t.Helper()
	v, err := r.c.schemas.AllVersions(r.ctx, subject)
	if err != nil && !registry.NotFound(err) {
		r.t.Fatal(err)
	}
	return v
}

func TestAVersionIsDeletedSoftlyThenForGoodAndRead(t *testing.T) {
	r, _ := writeRig(t)
	body := del("orders-value", "version", 1, false)

	p := r.plan(body)
	if len(p.Blockers) != 0 || p.Destructive || p.Confirm != "" || p.Reversible || p.Target != "orders-value#1" || p.Fingerprint == "" {
		t.Fatalf("plan: %+v", p)
	}
	if got := deletionOf(t, p.Before); !slices.Equal(got.Versions, []versionState{{1, false}, {2, false}}) {
		t.Errorf("before: %+v", got)
	}
	if got := deletionOf(t, p.After); !slices.Equal(got.Versions, []versionState{{1, true}, {2, false}}) {
		t.Errorf("after: %+v", got)
	}
	// A preview deletes nothing.
	if v, _ := r.versionsOf("orders-value"); !slices.Equal(v, []int{1, 2}) {
		t.Fatalf("the plan deleted: %v", v)
	}
	status, out := r.execute(body, p.Fingerprint, "")
	var done struct{ Result deletionResult }
	if status != 200 || json.Unmarshal(out, &done) != nil || !slices.Equal(done.Result.Versions, []int{1}) || done.Result.Permanent || done.Result.Reread {
		t.Fatalf("execute: %d %s", status, out)
	}
	if v, _ := r.versionsOf("orders-value"); !slices.Equal(v, []int{2}) {
		t.Errorf("live versions: %v", v)
	}
	if a := r.allVersions("orders-value"); !slices.Equal(a, []int{1, 2}) {
		t.Errorf("held versions: %v", a)
	}
	if a := r.lastAudit(); a.Action != "action.schema.delete" || a.Target != "demo/orders-value#1" {
		t.Fatalf("audit: %+v", a)
	}

	// The screens read what the registry holds: the version deleted is told, the others are not.
	var subject subjectOut
	if status := r.get("/api/v1/clusters/demo/schemas/orders-value", &subject); status != 200 ||
		!slices.Equal(subject.Versions, []int{2}) || !slices.Equal(subject.DeletedVersions, []int{1}) || subject.Deleted || subject.Version != 2 {
		t.Errorf("subject: %d %+v", status, subject)
	}
	var v1, v2 versionOut
	if status := r.get("/api/v1/clusters/demo/schemas/orders-value/versions/1", &v1); status != 200 || !v1.Deleted || v1.Version != 1 || strings.Contains(v1.Schema, "channel") {
		t.Errorf("deleted version: %d %+v", status, v1)
	}
	if status := r.get("/api/v1/clusters/demo/schemas/orders-value/versions/2", &v2); status != 200 || v2.Deleted {
		t.Errorf("version 2: %d %+v", status, v2)
	}
	if status := r.get("/api/v1/clusters/demo/schemas/orders-value/versions/9", &v2); status != 404 {
		t.Errorf("version 9: %d", status)
	}

	// The same again has nothing to do.
	if again := r.plan(body); !again.blockedBy("already_deleted") {
		t.Errorf("again: %+v", again.Blockers)
	}

	// For good: destructive, and the name of the subject typed again.
	perm := del("orders-value", "version", 1, true)
	pp := r.plan(perm)
	if len(pp.Blockers) != 0 || !pp.Destructive || pp.Confirm != "orders-value" {
		t.Fatalf("permanent plan: %+v", pp)
	}
	if got := deletionOf(t, pp.After); !slices.Equal(got.Versions, []versionState{{2, false}}) {
		t.Errorf("after: %+v", got)
	}
	if status, out := r.execute(perm, pp.Fingerprint, "orders"); status != 400 || !strings.Contains(string(out), "confirm_mismatch") {
		t.Errorf("without the name: %d %s", status, out)
	}
	if a := r.allVersions("orders-value"); !slices.Equal(a, []int{1, 2}) {
		t.Fatalf("a refused deletion deleted: %v", a)
	}
	if status, out := r.execute(perm, pp.Fingerprint, "orders-value"); status != 200 {
		t.Fatalf("permanent: %d %s", status, out)
	}
	if a := r.allVersions("orders-value"); !slices.Equal(a, []int{2}) {
		t.Errorf("held versions: %v", a)
	}
	if a := r.lastAudit(); a.Action != "action.schema.delete" || !strings.Contains(string(a.Details), `"permanent":true`) {
		t.Errorf("audit: %+v %s", a, a.Details)
	}
}

func TestADeletionForGoodWaitsForTheSoftOne(t *testing.T) {
	r, _ := writeRig(t)
	p := r.plan(del("orders-value", "version", 2, true))
	if !p.blockedBy("not_deleted_first") || p.Blockers[0].Detail != "v2" || !p.Destructive {
		t.Fatalf("version: %+v", p)
	}
	if status, out := r.execute(del("orders-value", "version", 2, true), p.Fingerprint, "orders-value"); status != 409 || !strings.Contains(string(out), "plan_blocked") {
		t.Errorf("execute: %d %s", status, out)
	}
	ps := r.plan(del("orders-value", "subject", 0, true))
	if !ps.blockedBy("not_deleted_first") || ps.Blockers[0].Detail != "v1, v2" {
		t.Fatalf("subject: %+v", ps.Blockers)
	}
	// One version deleted softly: the subject still is not.
	r.apply(del("orders-value", "version", 1, false))
	if ps := r.plan(del("orders-value", "subject", 0, true)); !ps.blockedBy("not_deleted_first") || ps.Blockers[0].Detail != "v2" {
		t.Errorf("subject, one version deleted: %+v", ps.Blockers)
	}
}

func TestASubjectIsDeletedSoftlyListedAsDeletedAndThenRemoved(t *testing.T) {
	r, _ := writeRig(t)
	var before schemasOut
	r.get("/api/v1/clusters/demo/schemas", &before)

	body := del("orders-value", "subject", 0, false)
	p := r.plan(body)
	if len(p.Blockers) != 0 || p.Destructive || p.Target != "orders-value" {
		t.Fatalf("plan: %+v", p)
	}
	if got := deletionOf(t, p.After); !slices.Equal(got.Versions, []versionState{{1, true}, {2, true}}) {
		t.Errorf("after: %+v", got)
	}
	r.apply(body)

	// The list keeps the subject, marked: the registry still holds its versions.
	var list schemasOut
	r.get("/api/v1/clusters/demo/schemas", &list)
	by := map[string]schemaItem{}
	for _, it := range list.Items {
		by[it.Subject] = it
	}
	if list.Total != before.Total || !by["orders-value"].Deleted || by["orders-value"].Version != 2 || by["orders-value"].Type != "AVRO" || by["orders-value"].Err != "" || by["orders-key"].Deleted {
		t.Errorf("list: %d %+v", list.Total, by["orders-value"])
	}
	// It reads without a live version, and says so.
	var subject subjectOut
	if status := r.get("/api/v1/clusters/demo/schemas/orders-value", &subject); status != 200 || !subject.Deleted || len(subject.Versions) != 0 || subject.Versions == nil ||
		!slices.Equal(subject.DeletedVersions, []int{1, 2}) || subject.Version != 2 || subject.Type != "AVRO" || subject.ID == 0 || subject.Level.Effective != "BACKWARD" {
		t.Errorf("subject: %d %+v", status, subject)
	}
	var v versionOut
	if status := r.get("/api/v1/clusters/demo/schemas/orders-value/versions/latest", &v); status != 200 || !v.Deleted || v.Version != 2 {
		t.Errorf("latest: %d %+v", status, v)
	}
	var topic struct{ Items []topicSchemaOut }
	if status := r.get("/api/v1/clusters/demo/topics/orders/schemas", &topic); status != 200 || len(topic.Items) != 1 || topic.Items[0].Role != "key" {
		t.Errorf("the topic still has a schema of its value: %d %+v", status, topic)
	}
	if again := r.plan(body); !again.blockedBy("already_deleted") {
		t.Errorf("again: %+v", again.Blockers)
	}

	perm := del("orders-value", "subject", 0, true)
	pp := r.plan(perm)
	if len(pp.Blockers) != 0 || !pp.Destructive || pp.Confirm != "orders-value" {
		t.Fatalf("permanent plan: %+v", pp)
	}
	if status, out := r.execute(perm, pp.Fingerprint, "orders-value"); status != 200 {
		t.Fatalf("permanent: %d %s", status, out)
	}
	r.get("/api/v1/clusters/demo/schemas", &list)
	if list.Total != before.Total-1 || slices.Contains(subjectNames(list.Items), "orders-value") {
		t.Errorf("list after: %d", list.Total)
	}
	if status := r.get("/api/v1/clusters/demo/schemas/orders-value", &subject); status != 404 {
		t.Errorf("subject after: %d", status)
	}
}

func TestASchemaThatOthersReferToIsNotDeletedAndTheyAreNamed(t *testing.T) {
	r, _ := writeRig(t)
	for name, body := range map[string]actionBody{
		"a version": del("common-money", "version", 1, false),
		"a subject": del("common-money", "subject", 0, false),
	} {
		p := r.plan(body)
		if !p.blockedBy("referenced") || p.Blockers[0].Detail != "v1 by payments-value v1" {
			t.Fatalf("%s: %+v", name, p.Blockers)
		}
		if status, out := r.execute(body, p.Fingerprint, ""); status != 409 || !strings.Contains(string(out), "plan_blocked") {
			t.Errorf("%s: %d %s", name, status, out)
		}
	}
	if a := r.allVersions("common-money"); !slices.Equal(a, []int{1}) {
		t.Fatalf("versions: %v", a)
	}
	// What refers to a schema is part of what the plan stands on: the reference goes, the plan is stale.
	pay := del("payments-value", "subject", 0, false)
	stale := del("common-money", "version", 1, false)
	ps := r.plan(stale)
	r.apply(pay)
	if status, out := r.execute(stale, ps.Fingerprint, ""); status != 409 || !strings.Contains(string(out), "plan_stale") {
		t.Errorf("stale: %d %s", status, out)
	}
	// ... and now it goes.
	r.apply(stale)
	if live, _ := r.c.schemas.Versions(r.ctx, "common-money"); len(live) != 0 {
		t.Errorf("common-money: %v", live)
	}
	// A subject whose own versions refer to each other is not held by them.
	fresh := actionBody{Kind: actSchemaRegister, Subject: "mine-value", Schema: orderCompatible}
	r.apply(fresh)
	if p := r.plan(del("mine-value", "subject", 0, false)); len(p.Blockers) != 0 {
		t.Errorf("mine: %+v", p.Blockers)
	}
}

func TestAReadOnlyRegistryDeletesNothingAndTakesNoLevel(t *testing.T) {
	r, reg := writeRig(t)
	reg.SetMode("", "READONLY")
	for name, body := range map[string]actionBody{
		"a version":            del("orders-value", "version", 1, false),
		"a subject":            del("orders-value", "subject", 0, false),
		"a level of a subject": {Kind: actSchemaCompat, Subject: "orders-value", Level: "FULL"},
		"the global level":     {Kind: actSchemaCompat, Level: "FULL"},
		"a reset":              {Kind: actSchemaCompat, Subject: "audit-log-value", Reset: true},
	} {
		p := r.plan(body)
		if !p.blockedBy("registry_readonly") || p.Blockers[0].Detail != "READONLY" {
			t.Errorf("%s: %+v", name, p.Blockers)
		}
		if status, out := r.execute(body, p.Fingerprint, ""); status != 409 {
			t.Errorf("%s: %d %s", name, status, out)
		}
	}
	if a := r.allVersions("orders-value"); !slices.Equal(a, []int{1, 2}) {
		t.Errorf("versions: %v", a)
	}
	if st := r.stateOf("orders-value"); st.Own != "" || st.Global != "BACKWARD" {
		t.Errorf("levels: %+v", st)
	}
	// The mode of the subject wins over the global one.
	reg.SetMode("orders-value", "READWRITE")
	for name, body := range map[string]actionBody{
		"a version": del("orders-value", "version", 1, false),
		"its level": {Kind: actSchemaCompat, Subject: "orders-value", Level: "FULL"},
		"for good":  del("orders-value", "version", 1, true),
	} {
		if p := r.plan(body); p.blockedBy("registry_readonly") {
			t.Errorf("%s in READWRITE of its own: %+v", name, p.Blockers)
		}
	}
	reg.SetMode("", "READWRITE")
	reg.SetMode("orders-key", "READONLY")
	if p := r.plan(del("orders-key", "version", 1, false)); !p.blockedBy("registry_readonly") {
		t.Errorf("READONLY of its own: %+v", p.Blockers)
	}
	if p := r.plan(actionBody{Kind: actSchemaCompat, Subject: "orders-key", Level: "FULL"}); !p.blockedBy("registry_readonly") {
		t.Errorf("a level, READONLY of its own: %+v", p.Blockers)
	}
	if p := r.plan(actionBody{Kind: actSchemaCompat, Level: "FULL"}); p.blockedBy("registry_readonly") {
		t.Errorf("the global level follows the global mode: %+v", p.Blockers)
	}
}

func TestADeletionThatIsNotWellFormedIsRefused(t *testing.T) {
	r, _ := writeRig(t)
	for name, tc := range map[string]struct {
		body   actionBody
		status int
	}{
		"no scope":                     {actionBody{Kind: actSchemaDelete, Subject: "orders-value", Version: 1}, 400},
		"a scope of the moon":          {del("orders-value", "all", 0, false), 400},
		"a version without its number": {del("orders-value", "version", 0, false), 400},
		"a subject with a version":     {del("orders-value", "subject", 1, false), 400},
		"no subject":                   {del("", "subject", 0, false), 400},
		"an unknown subject":           {del("nobody", "subject", 0, false), 404},
		"an unknown version":           {del("orders-value", "version", 9, false), 404},
	} {
		if status, out := r.post("/api/v1/clusters/demo/actions/plan", tc.body); status != tc.status {
			t.Errorf("%s: %d %s", name, status, out)
		}
	}
	bare := rigWith(t, openCluster)
	if status, _ := bare.post("/api/v1/clusters/demo/actions/plan", del("orders-value", "subject", 0, false)); status != 404 {
		t.Errorf("no registry: %d", status)
	}
}

func TestAPlanIsStaleWhenAVersionWasDeletedInTheMeantime(t *testing.T) {
	r, reg := writeRig(t)
	body := del("orders-value", "version", 2, false)
	p := r.plan(body)
	if _, err := r.c.schemas.DeleteVersion(r.ctx, "orders-value", 1, false); err != nil {
		t.Fatal(err)
	}
	if status, out := r.execute(body, p.Fingerprint, ""); status != 409 || !strings.Contains(string(out), "plan_stale") {
		t.Errorf("execute: %d %s", status, out)
	}
	_ = reg
}

// The answer to the deletion is lost after the registry did it: the execution reads what the
// registry holds, and says so. When it did not, the error says that the state was unknown.
func TestALostAnswerOfADeletionIsReadAgain(t *testing.T) {
	lose := func(applied bool) func(http.RoundTripper) http.RoundTripper {
		return func(next http.RoundTripper) http.RoundTripper {
			return roundTripper(func(req *http.Request) (*http.Response, error) {
				if req.Method != http.MethodDelete {
					return next.RoundTrip(req)
				}
				if applied {
					next.RoundTrip(req)
				}
				return nil, errors.New("Client.Timeout exceeded while awaiting headers")
			})
		}
	}
	r, _ := writeRig(t, lose(true))
	body := del("orders-value", "version", 1, false)
	p := r.plan(body)
	status, out := r.execute(body, p.Fingerprint, "")
	var done struct{ Result deletionResult }
	if status != 200 || json.Unmarshal(out, &done) != nil || !done.Result.Reread || !slices.Equal(done.Result.Versions, []int{1}) {
		t.Fatalf("applied: %d %s", status, out)
	}
	if v, _ := r.versionsOf("orders-value"); !slices.Equal(v, []int{2}) {
		t.Errorf("versions: %v", v)
	}

	r, _ = writeRig(t, lose(false))
	p = r.plan(body)
	if status, out := r.execute(body, p.Fingerprint, ""); status != 502 || !strings.Contains(string(out), "state unknown") || !strings.Contains(string(out), `"action_result_unknown"`) {
		t.Fatalf("not applied: %d %s", status, out)
	}
	if v, _ := r.versionsOf("orders-value"); !slices.Equal(v, []int{1, 2}) {
		t.Errorf("versions: %v", v)
	}
}
