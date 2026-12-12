//go:build bench

package recette

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"os/exec"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"
)

// Criteria 2 to 4 of the v14 on a real ecosystem: the writes of Koncierge into the mini-bench
// banc-consoles/eco (the Schema Registry 7.9.1 of Confluent and Kafka Connect, one Kafka broker).
// Koncierge is driven through its API, as the interface does (plan, then execution). The oracles are
// the ecosystem itself:
//   - the REST API of the registry and of Connect, asked without Koncierge: what they hold after
//     each write, and what they say of a request that is refused;
//   - Kafka: the bytes of the messages that were produced, read by a client of franz-go;
//   - the console consumers of the registry (kafka-avro-console-consumer and the ones of Protobuf
//     and JSON Schema), run in its container, which decode what Koncierge encoded.
//
// The facts that the run finds out are logged as "fact: ..." lines.

const (
	// The secrets of the settings of the connectors: no answer of Koncierge, no file of its data
	// directory (the write-ahead log included) and no log may hold them.
	v14SecretFirst   = "Pw-Create-5b2e91"
	v14SecretRotated = "Pw-Rotated-7c0d44"
	v14SecretInvalid = "Pw-Invalid-3a9f17"

	v14SourceClass = "org.apache.kafka.connect.file.FileStreamSourceConnector"

	v14Masked = "********"

	// An invoice: the four logical types that the cadre names. The decimal 118.41 is 0x2e41, which
	// the console consumer of the registry prints as the two ASCII characters ".A" (a decimal is
	// bytes in Avro, and its JSON is the bytes as text).
	v14InvoiceAvro = `{"type":"record","name":"Invoice","namespace":"eco.v14","fields":[` +
		`{"name":"id","type":{"type":"string","logicalType":"uuid"}},` +
		`{"name":"day","type":{"type":"int","logicalType":"date"}},` +
		`{"name":"at","type":{"type":"long","logicalType":"timestamp-millis"}},` +
		`{"name":"total","type":{"type":"bytes","logicalType":"decimal","precision":10,"scale":2}},` +
		`{"name":"note","type":["null","string"],"default":null}]}`
	v14InvoiceAvro2 = `{"type":"record","name":"Invoice","namespace":"eco.v14","fields":[` +
		`{"name":"id","type":{"type":"string","logicalType":"uuid"}},` +
		`{"name":"day","type":{"type":"int","logicalType":"date"}},` +
		`{"name":"at","type":{"type":"long","logicalType":"timestamp-millis"}},` +
		`{"name":"total","type":{"type":"bytes","logicalType":"decimal","precision":10,"scale":2}},` +
		`{"name":"note","type":["null","string"],"default":null},` +
		`{"name":"memo","type":"string","default":""}]}`

	// Two messages in one file: Bill is the second, so that its index is not the single byte 0.
	v14BillProto = "syntax = \"proto3\";\npackage eco.v14;\nmessage Ping {\n  string note = 1;\n}\nmessage Bill {\n  string id = 1;\n  int32 units = 2;\n  repeated string tags = 3;\n  Ping ping = 4;\n}\n"
)

// TestEcosystemWritesOfTheV14 plays the writes of the lot 1 of the v14 on a real bench: see the file's comment.
func TestEcosystemWritesOfTheV14(t *testing.T) {
	b := ecoUp(t)
	t.Logf("fact: image %s, Schema Registry %s, Connect %s", b.image, ecoRegistryVersion(t), ecoConnectVersion(t))

	topics := []string{"v14-lines", "v14-invoice", "v14-bill", "v14-click"}
	for _, tp := range topics {
		b.topic(tp, 1)
	}
	// The source of the connector made by the test.
	b.docker("", "exec", "connect-eco", "sh", "-c", `printf 'one\ntwo\nthree\n' > /tmp/eco/v14.txt`)

	// The topics of the production of a gesture of messages (eco_v26_test.go), and the cluster that reads the configuration of its topics
	// only once an hour, beside the one that does it every 2 s.
	for name, partitions := range v26Topics {
		b.topic(name, partitions)
	}
	s := start(t, "auth:\n  mode: none\n", ecoCluster("eco", "{enabled: true, produce: true}")+v26Cluster("eco-batch"))
	c := s.client()
	c.http.Timeout = 2 * time.Minute
	tp := &tap{next: http.DefaultTransport}
	c.http.Transport = tp
	r := &ecoRun{t: t, b: b, s: s, c: c, tap: tp, image: b.image}
	var sum summary
	waitFor(t, "the first reading", 60*time.Second, func() bool {
		return c.get(r.path("/summary"), &sum) == 200 && sum.Counts.Topics >= len(topics)+len(v26Topics)
	})

	r.registryWrites()
	r.connectWrites()
	r.encodedProduction()
	r.batchProduction()
	r.v14NoLeaks([]string{v14SecretFirst, v14SecretRotated, v14SecretInvalid})
}

// --- helpers --------------------------------------------------------------------------------

// v14Result is what the execution of an action answers, in `result`, for the actions of the lot 1.
type v14Result struct {
	Subject   string `json:"subject"`
	Version   int    `json:"version"`
	Versions  []int  `json:"versions"`
	ID        int    `json:"id"`
	Reread    bool   `json:"reread"`
	Partition int32  `json:"partition"`
	Offset    int64  `json:"offset"`
}

// applied previews an action on the cluster eco, requires that nothing blocks it, runs it and gives its result.
func (r *ecoRun) applied(a action) (actionPlan, v14Result) {
	r.t.Helper()
	p, raw := r.apply(a)
	var out struct {
		Result v14Result `json:"result"`
	}
	if err := json.Unmarshal(raw, &out); err != nil {
		r.t.Fatalf("result of %v: %v: %s", a["kind"], err, raw)
	}
	return p, out.Result
}

// v14Blockers tells the blockers of a plan as "code: detail".
func v14Blockers(p actionPlan) []string {
	var out []string
	for _, n := range p.Blockers {
		out = append(out, n.Code+": "+n.Detail)
	}
	return out
}

// blocked previews an action that must be blocked for the reason code, and requires that the
// execution of that plan is refused (409 plan_blocked) as well.
func (r *ecoRun) blocked(a action, code string) actionPlan {
	r.t.Helper()
	status, p := r.plan("eco", a)
	if status != 200 {
		r.t.Fatalf("plan %v: %d", a, status)
	}
	if !p.blockedBy(code) {
		r.t.Errorf("plan %v: blocked by %v, wanted %s", a, v14Blockers(p), code)
	}
	if status, raw := r.execute("eco", a, p); status != 409 || !strings.Contains(string(raw), "plan_blocked") {
		r.t.Errorf("execute %v of a blocked plan: %d %s", a, status, raw)
	}
	return p
}

// v14Registry calls the registry without Koncierge.
func v14Registry(t *testing.T, method, path string, body any) (int, []byte) {
	t.Helper()
	return ecoHTTP(t, method, ecoRegistry+path, ecoRegistryType, body)
}

// v14RegistryInts reads a list of numbers from the registry; nil for a 404.
func v14RegistryInts(t *testing.T, path string) []int {
	t.Helper()
	status, raw := v14Registry(t, "GET", path, nil)
	if status == 404 {
		return nil
	}
	var out []int
	if status != 200 || json.Unmarshal(raw, &out) != nil {
		t.Fatalf("%s at the registry: %d %s", path, status, raw)
	}
	return out
}

// v14Subjects lists the subjects of the registry, with the ones deleted softly when asked.
func v14Subjects(t *testing.T, deleted bool) []string {
	t.Helper()
	status, raw := v14Registry(t, "GET", "/subjects?deleted="+strconv.FormatBool(deleted), nil)
	var out []string
	if status != 200 || json.Unmarshal(raw, &out) != nil {
		t.Fatalf("subjects at the registry: %d %s", status, raw)
	}
	return out
}

// v14Version reads a version of a subject at the registry (the last one for 0): its identifier.
func v14Version(t *testing.T, subject string, version int) (int, int) {
	t.Helper()
	which := "latest"
	if version > 0 {
		which = strconv.Itoa(version)
	}
	status, raw := v14Registry(t, "GET", "/subjects/"+subject+"/versions/"+which, nil)
	var out struct {
		Version int `json:"version"`
		ID      int `json:"id"`
	}
	if status != 200 || json.Unmarshal(raw, &out) != nil {
		t.Fatalf("version %s of %s at the registry: %d %s", which, subject, status, raw)
	}
	return out.Version, out.ID
}

// v14Mode sets the mode of a subject (the global one for none) at the registry.
func v14Mode(t *testing.T, subject, mode string) {
	t.Helper()
	path := "/mode"
	if subject != "" {
		path += "/" + subject
	}
	if status, raw := v14Registry(t, "PUT", path, map[string]string{"mode": mode}); status != 200 {
		t.Fatalf("mode %s of %q at the registry: %d %s", mode, subject, status, raw)
	}
}

type v14SubjectView struct {
	Versions        []int `json:"versions"`
	DeletedVersions []int `json:"deleted_versions"`
	Deleted         bool  `json:"deleted"`
}

// subject reads a subject through Koncierge.
func (r *ecoRun) subject(name string) (int, v14SubjectView) {
	r.t.Helper()
	var v v14SubjectView
	return r.c.get(r.path("/schemas/"+name), &v), v
}

// v14ErrorCode gives the code of an error of the API.
func v14ErrorCode(raw []byte) string {
	var e struct {
		Code string `json:"code"`
	}
	json.Unmarshal(raw, &e)
	return e.Code
}

// --- criterion 2: the registry written ---------------------------------------------------------

func (r *ecoRun) registryWrites() {
	t := r.t
	t.Logf("--- criterion 2: the registry written")
	const orders = "v14-orders-value"

	// A version registered: the identifier of the execution is the one the registry gives it.
	p, res := r.applied(action{"kind": "schema.register", "subject": orders, "schema": ecoAvroV1, "schema_type": "AVRO"})
	if len(p.Warnings) != 1 || p.Warnings[0].Code != "new_subject" {
		t.Errorf("the plan of the first version of a subject warns %+v", p.Warnings)
	}
	version, id := v14Version(t, orders, 1)
	if res.Version != 1 || res.ID == 0 || res.ID != id || version != 1 {
		t.Errorf("registered: Koncierge says version %d id %d, the registry holds version %d id %d", res.Version, res.ID, version, id)
	}
	status, raw := v14Registry(t, "GET", fmt.Sprintf("/schemas/ids/%d", id), nil)
	if status != 200 || !strings.Contains(string(raw), "customer") {
		t.Errorf("the schema of the identifier %d at the registry: %d %s", id, status, raw)
	}
	t.Logf("fact: schema.register made %s version 1 (new subject warned), the registry holds it with the identifier %d that the execution gave", orders, id)

	// A compatible version (a field with a default).
	_, res = r.applied(action{"kind": "schema.register", "subject": orders, "schema": ecoAvroV2})
	_, id2 := v14Version(t, orders, 2)
	if res.Version != 2 || res.ID != id2 || id2 == id {
		t.Errorf("the second version: Koncierge says %+v, the registry holds id %d (the first was %d)", res, id2, id)
	}
	// The same schema again: the registry registers nothing, the plan says which version and identifier it has.
	status, p = r.plan("eco", action{"kind": "schema.register", "subject": orders, "schema": ecoAvroV2})
	want := fmt.Sprintf("version 2, id %d", id2)
	if status != 200 || len(p.Warnings) != 1 || p.Warnings[0].Code != "already_registered" || p.Warnings[0].Detail != want {
		t.Errorf("a schema registered already: %d %+v, wanted already_registered %q", status, p.Warnings, want)
	}
	_, res = r.applied(action{"kind": "schema.register", "subject": orders, "schema": ecoAvroV2})
	if res.ID != id2 || !slices.Equal(v14RegistryInts(t, "/subjects/"+orders+"/versions"), []int{1, 2}) {
		t.Errorf("registering the same schema again: %+v, the versions at the registry %v", res, v14RegistryInts(t, "/subjects/"+orders+"/versions"))
	}
	t.Logf("fact: the second version (a field added with a default) took the identifier %d; the same schema again is told 'already registered, %s' by the plan and registers nothing", id2, want)

	// An incompatible version: refused with the reasons of the registry, as it gives them, nothing registered.
	no := action{"kind": "schema.register", "subject": orders, "schema": ecoAvroNo}
	p = r.blocked(no, "incompatible")
	_, reg := r.testSchema(orders, "AVRO", ecoAvroNo, nil)
	var reasons []string
	for _, n := range p.Blockers {
		if n.Code == "incompatible" {
			reasons = append(reasons, n.Detail)
		}
	}
	if reg.Compatible || len(reg.Messages) == 0 || !slices.Equal(reasons, reg.Messages) {
		t.Errorf("the reasons of the plan %q are not those of the registry %+v", reasons, reg)
	}
	if got := v14RegistryInts(t, "/subjects/"+orders+"/versions"); !slices.Equal(got, []int{1, 2}) {
		t.Errorf("an incompatible schema went in: the versions are %v", got)
	}
	t.Logf("fact: a field added without a default is refused at BACKWARD with the reasons of the registry, word for word: %q; the execution of that plan is refused (409 plan_blocked) and the versions at the registry are still [1 2]", reasons)

	// A schema that the registry cannot read is a blocker with its message.
	if ecoKarapace {
		r.karapaceBrokenSchema()
	} else {
		p = r.blocked(action{"kind": "schema.register", "subject": "v14-broken-value", "schema": `{"type":"record","name":`}, "invalid_schema")
		t.Logf("fact: a schema that does not parse is blocked as invalid_schema with %q", v14Blockers(p))
	}

	// A schema with a reference (Protobuf), registered through its reference.
	r.applied(action{"kind": "schema.register", "subject": "v14-common.proto", "schema": ecoMoneyProto, "schema_type": "PROTOBUF"})
	refs := []map[string]any{{"name": "eco-common.proto", "subject": "v14-common.proto", "version": 1}}
	_, res = r.applied(action{"kind": "schema.register", "subject": "v14-payment-value", "schema": ecoPaymentProto, "schema_type": "PROTOBUF", "references": refs})
	if _, got := v14Version(t, "v14-payment-value", 1); got != res.ID {
		t.Errorf("v14-payment-value: Koncierge says the identifier %d, the registry %d", res.ID, got)
	}

	// The version that another schema refers to is not deleted: the plan says by whom, and the registry says no by itself.
	for _, a := range []action{
		{"kind": "schema.delete", "subject": "v14-common.proto", "scope": "version", "version": 1},
		{"kind": "schema.delete", "subject": "v14-common.proto", "scope": "subject"},
	} {
		p = r.blocked(a, "referenced")
		if !slices.Contains(v14Blockers(p), "referenced: v1 by v14-payment-value v1") {
			t.Errorf("the deletion of a version that is referred to is blocked with %v", v14Blockers(p))
		}
	}
	status, raw = v14Registry(t, "DELETE", "/subjects/v14-common.proto/versions/1", nil)
	if status < 400 || !slices.Equal(v14RegistryInts(t, "/subjects/v14-common.proto/versions"), []int{1}) {
		t.Errorf("the registry deletes a version that is referred to: %d %s", status, raw)
	}
	t.Logf("fact: the deletion of v14-common.proto version 1, referred to by v14-payment-value, is blocked ('referenced: v1 by v14-payment-value v1') for the version and for the subject; the registry refuses it too: HTTP %d %.150s", status, raw)

	// A permanent deletion first is refused: the plan, and the registry.
	perm := action{"kind": "schema.delete", "subject": orders, "scope": "version", "version": 2, "permanent": true}
	p = r.blocked(perm, "not_deleted_first")
	if !p.Destructive || p.Confirm != orders || !slices.Contains(v14Blockers(p), "not_deleted_first: v2") {
		t.Errorf("a permanent deletion: destructive %v, confirm %q, blockers %v", p.Destructive, p.Confirm, v14Blockers(p))
	}
	status, raw = v14Registry(t, "DELETE", "/subjects/"+orders+"/versions/2?permanent=true", nil)
	if status < 400 || !slices.Equal(v14RegistryInts(t, "/subjects/"+orders+"/versions"), []int{1, 2}) {
		t.Errorf("the registry removes for good a version that was not deleted first: %d %s", status, raw)
	}
	t.Logf("fact: a permanent deletion before the soft one is blocked ('not_deleted_first: v2'); the registry refuses it too: HTTP %d %.150s", status, raw)

	// A version deleted softly: out of sight, still held.
	soft := action{"kind": "schema.delete", "subject": orders, "scope": "version", "version": 2}
	p, res = r.applied(soft)
	if p.Destructive || !slices.Equal(res.Versions, []int{2}) {
		t.Errorf("the soft deletion of a version: destructive %v, result %+v", p.Destructive, res)
	}
	if live, all := v14RegistryInts(t, "/subjects/"+orders+"/versions"), v14RegistryInts(t, "/subjects/"+orders+"/versions?deleted=true"); !slices.Equal(live, []int{1}) || !slices.Equal(all, []int{1, 2}) {
		t.Errorf("after the soft deletion of version 2 the registry lists %v, and %v with the deleted ones", live, all)
	}
	if status, _ := v14Registry(t, "GET", "/subjects/"+orders+"/versions/2", nil); status != 404 {
		t.Errorf("a version deleted softly is read without asking for it: %d", status)
	}
	if status, _ := v14Registry(t, "GET", "/subjects/"+orders+"/versions/2?deleted=true", nil); status != 200 {
		t.Errorf("a version deleted softly is not read when asked for: %d", status)
	}
	if status, v := r.subject(orders); status != 200 || !slices.Equal(v.Versions, []int{1}) || !slices.Equal(v.DeletedVersions, []int{2}) {
		t.Errorf("Koncierge on %s after the soft deletion: %d %+v", orders, status, v)
	}
	r.blocked(soft, "already_deleted")
	t.Logf("fact: the soft deletion of version 2 (not destructive) leaves [1] to the registry and [1 2] with ?deleted=true; Koncierge lists 2 as deleted; deleting it softly again is blocked (already_deleted)")

	// The permanent one: the name of the subject typed again, then the version is gone.
	_, p = r.plan("eco", perm)
	if !p.Destructive || p.Confirm != orders || len(p.Blockers) != 0 {
		t.Fatalf("the permanent deletion of a version deleted softly: %+v", p)
	}
	for what, confirm := range map[string]any{"without it": nil, "a wrong name": "v14-orders"} {
		body := action{"kind": "schema.delete", "subject": orders, "scope": "version", "version": 2, "permanent": true, "fingerprint": p.Fingerprint}
		if confirm != nil {
			body["confirm"] = confirm
		}
		if status, raw := r.c.do("POST", "/api/v1/clusters/eco/actions/execute", body); status != 400 || v14ErrorCode(raw) != "confirm_mismatch" {
			t.Errorf("a permanent deletion with the name of the subject %s: %d %s", what, status, raw)
		}
	}
	if got := v14RegistryInts(t, "/subjects/"+orders+"/versions?deleted=true"); !slices.Equal(got, []int{1, 2}) {
		t.Errorf("a permanent deletion not confirmed removed something: %v", got)
	}
	if status, raw := r.execute("eco", perm, p); status != 200 {
		t.Fatalf("the permanent deletion of version 2: %d %s", status, raw)
	}
	if got := v14RegistryInts(t, "/subjects/"+orders+"/versions?deleted=true"); !slices.Equal(got, []int{1}) {
		t.Errorf("after the permanent deletion of version 2 the registry lists %v with the deleted ones", got)
	}
	if status, _ := v14Registry(t, "GET", "/subjects/"+orders+"/versions/2?deleted=true", nil); status != 404 {
		t.Errorf("a version removed for good is still read: %d", status)
	}
	t.Logf("fact: the permanent deletion of version 2 asks for the name of the subject typed again (refused without it and with another, 400 confirm_mismatch) and removes it: it is not even read with ?deleted=true")

	// A subject: soft, then for good.
	_, res = r.applied(action{"kind": "schema.delete", "subject": orders, "scope": "subject"})
	if !slices.Equal(res.Versions, []int{1}) || slices.Contains(v14Subjects(t, false), orders) || !slices.Contains(v14Subjects(t, true), orders) {
		t.Errorf("after the soft deletion of %s: result %+v, the subjects %v and %v with the deleted ones", orders, res, v14Subjects(t, false), v14Subjects(t, true))
	}
	status, raw = v14Registry(t, "GET", "/subjects/"+orders+"/versions/latest?deleted=true", nil)
	t.Logf("fact: the registry on GET /subjects/%s/versions/latest?deleted=true, every version being deleted softly: HTTP %d %.120s", orders, status, raw)
	if status, v := r.subject(orders); status != 200 || !v.Deleted || len(v.Versions) != 0 || !slices.Equal(v.DeletedVersions, []int{1}) {
		t.Errorf("Koncierge on a subject deleted softly: %d %+v", status, v)
	}
	var listed struct {
		Items []struct {
			Subject string `json:"subject"`
			Deleted bool   `json:"deleted"`
			Version int    `json:"version"`
			Err     string `json:"err"`
		} `json:"items"`
	}
	if status := r.c.get(r.path("/schemas?limit=200&q="+orders), &listed); status != 200 {
		t.Errorf("Koncierge lists the subjects with %s deleted softly: %d", orders, status)
	}
	found := false
	for _, it := range listed.Items {
		if it.Subject == orders {
			found = true
			if !it.Deleted || it.Version != 1 || it.Err != "" {
				t.Errorf("Koncierge lists a subject deleted softly as %+v", it)
			}
		}
	}
	if !found {
		t.Errorf("Koncierge does not list %s, deleted softly: %+v", orders, listed.Items)
	}
	r.applied(action{"kind": "schema.delete", "subject": orders, "scope": "subject", "permanent": true})
	if slices.Contains(v14Subjects(t, true), orders) {
		t.Errorf("%s is still held by the registry after its permanent deletion: %v", orders, v14Subjects(t, true))
	}
	if status, _ := r.subject(orders); status != 404 {
		t.Errorf("Koncierge on a subject removed for good: %d", status)
	}
	t.Logf("fact: the subject %s, deleted softly, is out of the list of the registry and in its list with the deleted; deleted for good, it is in neither", orders)

	// What referred to the schema is gone: the schema it referred to goes too.
	for _, subject := range []string{"v14-payment-value", "v14-common.proto"} {
		r.applied(action{"kind": "schema.delete", "subject": subject, "scope": "subject"})
		r.applied(action{"kind": "schema.delete", "subject": subject, "scope": "subject", "permanent": true})
		if slices.Contains(v14Subjects(t, true), subject) {
			t.Errorf("%s is still held by the registry after its permanent deletion", subject)
		}
	}
	t.Logf("fact: once v14-payment-value is deleted, softly and for good, v14-common.proto, which it referred to, is deleted in its turn")

	r.readOnly()
}

// readOnly plays the mode READONLY of a subject, and of the registry.
func (r *ecoRun) readOnly() {
	t := r.t
	if ecoKarapace {
		r.karapaceNoReadOnly()
		return
	}
	const subject = "v14-ro-value"
	r.applied(action{"kind": "schema.register", "subject": subject, "schema": ecoAvroV1})
	registerV2 := action{"kind": "schema.register", "subject": subject, "schema": ecoAvroV2}

	v14Mode(t, subject, "READONLY")
	r.blocked(registerV2, "registry_readonly")
	r.blocked(action{"kind": "schema.delete", "subject": subject, "scope": "subject"}, "registry_readonly")
	p := r.blocked(action{"kind": "schema.compat", "subject": subject, "level": "NONE"}, "registry_readonly")
	status, raw := v14Registry(t, "POST", "/subjects/"+subject+"/versions", map[string]any{"schema": ecoAvroV2})
	if status < 400 {
		t.Errorf("the registry registers a schema into a subject that is READONLY: %d %s", status, raw)
	}
	if got := v14RegistryInts(t, "/subjects/"+subject+"/versions"); !slices.Equal(got, []int{1}) {
		t.Errorf("the versions of a subject that is READONLY: %v", got)
	}
	t.Logf("fact: with the subject %s READONLY (set at the registry), schema.register, schema.delete and schema.compat are blocked (registry_readonly: %v) and refused on execution; the registry refuses by itself: HTTP %d %.150s", subject, v14Blockers(p), status, raw)

	// The mode of the subject wins over the one of the registry: READWRITE on the subject, READONLY for the rest.
	v14Mode(t, subject, "READWRITE")
	v14Mode(t, "", "READONLY")
	defer v14Mode(t, "", "READWRITE")
	r.blocked(action{"kind": "schema.register", "subject": "v14-other-value", "schema": ecoAvroV1}, "registry_readonly")
	_, res := r.applied(registerV2)
	if _, id := v14Version(t, subject, 2); res.Version != 2 || res.ID != id {
		t.Errorf("the registration into a subject READWRITE under a registry READONLY: %+v, the registry holds the identifier %d", res, id)
	}
	if status, raw := v14Registry(t, "POST", "/subjects/v14-other-value/versions", map[string]any{"schema": ecoAvroV1}); status < 400 {
		t.Errorf("the registry READONLY registers into another subject: %d %s", status, raw)
	}
	t.Logf("fact: with the registry itself READONLY, a subject set READWRITE takes a new version (the registry accepted it) and every other subject is blocked: the mode of the subject wins, as at the registry")

	// Put back: the mode of the registry, and the plan is free again.
	v14Mode(t, "", "READWRITE")
	if status, p := r.plan("eco", action{"kind": "schema.register", "subject": "v14-other-value", "schema": ecoAvroV1}); status != 200 || len(p.Blockers) != 0 {
		t.Errorf("the plan of a registration once the registry is READWRITE again: %d %v", status, v14Blockers(p))
	}
}

// --- criterion 3: Kafka Connect written -------------------------------------------------------------

// v14Validate has Connect itself validate a configuration of the source, and gives its errors by field as
// Koncierge tells them: "<setting>: <reasons>".
func v14Validate(t *testing.T, cfg map[string]string) []string {
	t.Helper()
	status, raw := ecoHTTP(t, "PUT", ecoConnect+"/connector-plugins/"+v14SourceClass+"/config/validate", "application/json", cfg)
	var out struct {
		Configs []struct {
			Value struct {
				Name   string   `json:"name"`
				Errors []string `json:"errors"`
			} `json:"value"`
		} `json:"configs"`
	}
	if status != 200 || json.Unmarshal(raw, &out) != nil {
		t.Fatalf("validation at Connect: %d %s", status, raw)
	}
	var fields []string
	for _, c := range out.Configs {
		if len(c.Value.Errors) > 0 {
			fields = append(fields, c.Value.Name+": "+strings.Join(c.Value.Errors, "; "))
		}
	}
	slices.Sort(fields)
	return fields
}

// v14Config reads the configuration of a connector from Connect itself, the secrets in the clear.
func v14Config(t *testing.T, name string) (map[string]string, bool) {
	t.Helper()
	cn, ok := ecoConnectors(t)[name]
	return cn.Info.Config, ok
}

// v14Running waits for a connector and its tasks to run, according to Connect.
func v14Running(t *testing.T, name string) {
	t.Helper()
	waitFor(t, "Connect to run "+name, 90*time.Second, func() bool {
		cn, ok := ecoConnectors(t)[name]
		if !ok || cn.Status.Connector.State != "RUNNING" || len(cn.Status.Tasks) == 0 {
			return false
		}
		for _, tk := range cn.Status.Tasks {
			if tk.State != "RUNNING" {
				return false
			}
		}
		return true
	})
}

func (r *ecoRun) connectWrites() {
	t, b := r.t, r.b
	t.Logf("--- criterion 3: Kafka Connect written")
	const name = "v14-source"
	settings := map[string]string{
		"file": "/tmp/eco/v14.txt", "topic": "v14-lines", "tasks.max": "1",
		"value.converter": "org.apache.kafka.connect.storage.StringConverter", "connection.password": v14SecretFirst,
	}
	create := action{"kind": "connector.create", "connect": "eco", "connector": name, "plugin": v14SourceClass, "settings": settings}

	// A configuration with errors: told by field, as Connect tells them, and nothing is made.
	bad := map[string]string{"file": "/tmp/eco/v14.txt", "batch.size": "many", "connection.password": v14SecretInvalid}
	status, p := r.plan("eco", action{"kind": "connector.create", "connect": "eco", "connector": "v14-bad", "plugin": v14SourceClass, "settings": bad})
	var fields []string
	for _, n := range p.Blockers {
		if n.Code != "invalid_setting" {
			t.Errorf("a configuration with errors is blocked by %s: %s", n.Code, n.Detail)
		}
		fields = append(fields, n.Detail)
	}
	slices.Sort(fields)
	oracle := v14Validate(t, map[string]string{"connector.class": v14SourceClass, "name": "v14-bad", "file": "/tmp/eco/v14.txt", "batch.size": "many", "connection.password": v14SecretInvalid})
	if status != 200 || len(fields) != 2 || !slices.Equal(fields, oracle) {
		t.Errorf("a configuration with errors: %d, Koncierge says %q, Connect says %q", status, fields, oracle)
	}
	if status, raw := r.execute("eco", action{"kind": "connector.create", "connect": "eco", "connector": "v14-bad", "plugin": v14SourceClass, "settings": bad}, p); status != 409 {
		t.Errorf("the creation of a connector whose configuration has errors: %d %s", status, raw)
	}
	if _, ok := v14Config(t, "v14-bad"); ok {
		t.Errorf("Connect has a connector made from a configuration with errors")
	}
	t.Logf("fact: a configuration without its topic and with batch.size=many is blocked by field, as Connect validates it: %q; the secret in it is in none of the answers; nothing is made", fields)
	// A plugin that Connect does not have, and a name that it has.
	if status, p := r.plan("eco", action{"kind": "connector.create", "connect": "eco", "connector": "v14-x", "plugin": "org.example.Nope", "settings": map[string]string{"topic": "t"}}); status != 200 || !p.blockedBy("unknown_plugin") {
		t.Errorf("an unknown plugin: %d %v", status, v14Blockers(p))
	}

	// The connector is made, with its secret at Connect and masked at Koncierge.
	p, _ = r.apply(create)
	if raw, _ := json.Marshal(p.After); !strings.Contains(string(raw), v14Masked) || strings.Contains(string(raw), v14SecretFirst) {
		t.Errorf("what the plan of a creation says of the secret: %s", raw)
	}
	v14Running(t, name)
	cfg, _ := v14Config(t, name)
	want := map[string]string{"connector.class": v14SourceClass, "name": name}
	for k, v := range settings {
		want[k] = v
	}
	if fmt.Sprint(cfg) != fmt.Sprint(want) {
		t.Errorf("Connect holds %v, wanted %v", cfg, want)
	}
	waitFor(t, "the lines of the file in the topic", 60*time.Second, func() bool { return b.total("v14-lines") == 3 })
	var values []string
	for _, rec := range b.fetch("v14-lines", 0) {
		values = append(values, string(rec.Value))
	}
	if !slices.Equal(values, []string{"one", "two", "three"}) {
		t.Errorf("the connector made by Koncierge copied %q", values)
	}
	waitFor(t, "Koncierge to list the connector", 60*time.Second, func() bool {
		items, _ := r.connectList("")
		return len(items) == 1 && items[0].Name == name && items[0].Health == "RUNNING"
	})
	d := r.connectDetail(name)
	if d.Config["connection.password"] != v14Masked || d.Config["file"] != settings["file"] || d.Config["connector.class"] != v14SourceClass {
		t.Errorf("Koncierge gives the configuration %v", d.Config)
	}
	t.Logf("fact: connector.create made %s (FileStreamSource) with the secret in connection.password: Connect holds it in the clear, runs the connector and its task, and the three lines of the file are in the topic; Koncierge shows %q", name, d.Config["connection.password"])

	// A configuration changed while the secret comes back masked, as it was read.
	sent := map[string]string{}
	for k, v := range d.Config {
		sent[k] = v
	}
	sent["batch.size"] = "500"
	p, _ = r.apply(action{"kind": "connector.config", "connect": "eco", "connector": name, "settings": sent})
	var after struct {
		Changes []struct {
			Key    string `json:"key"`
			Kind   string `json:"kind"`
			Secret bool   `json:"secret"`
		} `json:"changes"`
	}
	if err := json.Unmarshal(p.After, &after); err != nil || len(after.Changes) != 1 || after.Changes[0].Key != "batch.size" || after.Changes[0].Kind != "added" || after.Changes[0].Secret {
		t.Errorf("the changes that the plan shows when the secret is sent back masked: %s (%v)", p.After, err)
	}
	cfg, _ = v14Config(t, name)
	if cfg["connection.password"] != v14SecretFirst || cfg["batch.size"] != "500" || cfg["file"] != settings["file"] {
		t.Errorf("after the change of batch.size, Connect holds %v", cfg)
	}
	v14Running(t, name)
	t.Logf("fact: connector.config with batch.size=500 and connection.password sent back as %s: the only change is batch.size (added), the secret at Connect is still the one of the creation", v14Masked)

	// A secret that is entered again.
	sent["connection.password"] = v14SecretRotated
	p, _ = r.apply(action{"kind": "connector.config", "connect": "eco", "connector": name, "settings": sent})
	after.Changes = nil
	json.Unmarshal(p.After, &after)
	if len(after.Changes) != 1 || after.Changes[0].Key != "connection.password" || !after.Changes[0].Secret {
		t.Errorf("the changes that the plan shows of a secret entered again: %s", p.After)
	}
	if raw, _ := json.Marshal(p); strings.Contains(string(raw), v14SecretRotated) || strings.Contains(string(raw), v14SecretFirst) {
		t.Errorf("the plan of a change of secret holds a secret: %s", raw)
	}
	cfg, _ = v14Config(t, name)
	if cfg["connection.password"] != v14SecretRotated || cfg["batch.size"] != "500" {
		t.Errorf("after the secret was entered again, Connect holds %v", cfg)
	}
	v14Running(t, name)
	if d := r.connectDetail(name); d.Config["connection.password"] != v14Masked {
		t.Errorf("Koncierge gives %q for the secret entered again", d.Config["connection.password"])
	}
	t.Logf("fact: a secret entered again is a change (secret, shown %s on both sides), Connect holds the new value, Koncierge still shows %s", v14Masked, v14Masked)

	// A masked value changed in part is refused, and nothing changes.
	for _, piece := range []string{"pre-" + v14Masked, v14Masked + "-x"} {
		sent["connection.password"] = piece
		status, raw := r.c.do("POST", "/api/v1/clusters/eco/actions/plan", action{"kind": "connector.config", "connect": "eco", "connector": name, "settings": sent})
		if status != 400 || v14ErrorCode(raw) != "masked_value" {
			t.Errorf("a masked value changed in part (%q): %d %s", piece, status, raw)
		}
	}
	if cfg, _ = v14Config(t, name); cfg["connection.password"] != v14SecretRotated {
		t.Errorf("a masked value changed in part touched the secret: %v", cfg)
	}
	t.Logf("fact: connection.password sent as %q or as %q is refused (400 masked_value: enter the secret whole); the secret at Connect is unchanged", "pre-"+v14Masked, v14Masked+"-x")

	// Deleted, with its name typed again.
	del := action{"kind": "connector.delete", "connect": "eco", "connector": name}
	_, p = r.plan("eco", del)
	if !p.Destructive || p.Confirm != name || len(p.Blockers) != 0 {
		t.Fatalf("the plan of the deletion: %+v", p)
	}
	if raw, _ := json.Marshal(p); strings.Contains(string(raw), v14SecretRotated) {
		t.Errorf("the plan of the deletion holds the secret: %s", raw)
	}
	for what, confirm := range map[string]any{"without it": nil, "a wrong name": "v14"} {
		body := action{"kind": "connector.delete", "connect": "eco", "connector": name, "fingerprint": p.Fingerprint}
		if confirm != nil {
			body["confirm"] = confirm
		}
		if status, raw := r.c.do("POST", "/api/v1/clusters/eco/actions/execute", body); status != 400 || v14ErrorCode(raw) != "confirm_mismatch" {
			t.Errorf("the deletion of a connector with its name %s: %d %s", what, status, raw)
		}
	}
	if _, ok := v14Config(t, name); !ok {
		t.Fatalf("Connect lost the connector although its deletion was not confirmed")
	}
	if status, raw := r.execute("eco", del, p); status != 200 {
		t.Fatalf("the deletion of the connector: %d %s", status, raw)
	}
	if _, ok := v14Config(t, name); ok {
		t.Errorf("Connect still has %s after its deletion", name)
	}
	waitFor(t, "Koncierge to stop listing the connector", 60*time.Second, func() bool {
		items, _ := r.connectList("")
		return len(items) == 0
	})
	t.Logf("fact: connector.delete asks for the name typed again (refused without it and with another), then Connect no longer has %s and Koncierge no longer lists it; the topic and its three messages stay (%d)", name, b.total("v14-lines"))
}

// --- criterion 4: the messages encoded by the registry ------------------------------------------------------

// v14Consume reads what the console consumer of the registry (kafka-avro-console-consumer and its
// siblings), run in its container, decodes of the first n messages of a topic: the lines it prints.
func (b *ecoBench) v14Consume(tool, topic string, n int) []string {
	b.t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()
	cmd := exec.CommandContext(ctx, "docker", "exec", "-e", "KAFKA_HEAP_OPTS=-Xmx256m", "registry-eco", tool,
		"--bootstrap-server", "kafka-eco:9092", "--topic", topic, "--from-beginning", "--max-messages", strconv.Itoa(n),
		"--timeout-ms", "60000", "--property", "schema.registry.url="+ecoToolsRegistry)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		b.t.Fatalf("%s on %s: %v\nstdout: %s\nstderr: %.2000s", tool, topic, err, out, stderr.String())
	}
	var lines []string
	// The logs of the tools go to the same stream: the lines that matter are the JSON objects.
	for _, l := range strings.Split(string(out), "\n") {
		if l = strings.TrimSpace(l); strings.HasPrefix(l, "{") {
			lines = append(lines, l)
		}
	}
	if len(lines) != n {
		b.t.Fatalf("%s on %s printed %d lines, wanted %d:\n%s\nstderr: %.2000s", tool, topic, len(lines), n, out, stderr.String())
	}
	return lines
}

// v14Encoded is what the plan of a message.produce says of the bytes it sends.
type v14Encoded struct {
	Size        int `json:"size"`
	ValueSchema struct {
		ID      int    `json:"id"`
		Subject string `json:"subject"`
		Version int    `json:"version"`
		Type    string `json:"type"`
		Message string `json:"message"`
		Size    int    `json:"size"`
	} `json:"value_schema"`
	KeySchema struct {
		ID      int    `json:"id"`
		Subject string `json:"subject"`
		Size    int    `json:"size"`
	} `json:"key_schema"`
}

// produced runs a message.produce with schemas and gives what its plan said and the message that Kafka holds.
func (r *ecoRun) produced(a action) (v14Encoded, v14Result) {
	r.t.Helper()
	p, res := r.applied(a)
	var shown v14Encoded
	if err := json.Unmarshal(p.After, &shown); err != nil {
		r.t.Fatalf("the plan of %v: %v: %s", a, err, p.After)
	}
	return shown, res
}

// wire reads the id of the schema that a message of the wire format of the registry carries.
func v14Wire(t *testing.T, raw []byte) int {
	t.Helper()
	if len(raw) < 6 || raw[0] != 0 {
		t.Fatalf("not the wire format of the registry: % x", raw[:min(len(raw), 12)])
	}
	return int(raw[1])<<24 | int(raw[2])<<16 | int(raw[3])<<8 | int(raw[4])
}

func (r *ecoRun) encodedProduction() {
	t, b := r.t, r.b
	t.Logf("--- criterion 4: the messages encoded by the registry")

	// --- Avro, with the logical types, the value and the key
	r.applied(action{"kind": "schema.register", "subject": "v14-invoice-value", "schema": v14InvoiceAvro})
	r.applied(action{"kind": "schema.register", "subject": "v14-invoice-key", "schema": `{"type":"string"}`})
	_, valueID := v14Version(t, "v14-invoice-value", 1)
	_, keyID := v14Version(t, "v14-invoice-key", 1)

	// The same invoice typed in the plain forms (with "latest"), then in the raw ones (a version named).
	plain := `{"id":"123e4567-e89b-12d3-a456-426614174000","day":"2026-11-13","at":"2026-11-13T12:20:30.123+02:00","total":118.41,"note":"gift"}`
	raw := `{"id":"123e4567-e89b-12d3-a456-426614174000","day":20770,"at":1794565230123,"total":"118.41","note":"gift"}`
	var sizes []int
	for i, c := range []struct {
		value string
		ref   map[string]any
	}{{plain, map[string]any{"subject": "v14-invoice-value", "latest": true}}, {raw, map[string]any{"subject": "v14-invoice-value", "version": 1}}} {
		shown, res := r.produced(action{"kind": "message.produce", "topic": "v14-invoice", "key": `"inv-1"`, "value": c.value, "value_schema": c.ref, "key_schema": map[string]any{"subject": "v14-invoice-key", "version": 1}})
		if shown.ValueSchema.ID != valueID || shown.ValueSchema.Subject != "v14-invoice-value" || shown.ValueSchema.Version != 1 || shown.ValueSchema.Type != "AVRO" || shown.KeySchema.ID != keyID {
			t.Errorf("the plan of the invoice %d says %+v, the registry has the identifiers %d and %d", i, shown, valueID, keyID)
		}
		if res.Offset != int64(i) {
			t.Errorf("the invoice %d was written at the offset %d", i, res.Offset)
		}
		sizes = append(sizes, shown.Size)
		rec := b.fetch("v14-invoice", 0)[i]
		if len(rec.Value) != shown.Size || len(rec.Key) != shown.KeySchema.Size || v14Wire(t, rec.Value) != valueID || v14Wire(t, rec.Key) != keyID {
			t.Errorf("the invoice %d in Kafka: value %d bytes (id %d), key %d bytes (id %d); the plan said %d (id %d) and %d (id %d)",
				i, len(rec.Value), v14Wire(t, rec.Value), len(rec.Key), v14Wire(t, rec.Key), shown.Size, shown.ValueSchema.ID, shown.KeySchema.Size, shown.KeySchema.ID)
		}
	}
	t.Logf("fact: Avro with the logical types, the value typed in plain forms (date 2026-11-13, timestamp with a +02:00 zone, decimal as a number) and in raw ones (days, milliseconds, decimal as a string): the plan said the identifiers %d and %d and the sizes %v, the bytes in Kafka are those (magic byte, identifier, data)", valueID, keyID, sizes)

	// Read back by Koncierge: the reading form of every logical type, the same for both messages.
	const read = `{"id":"123e4567-e89b-12d3-a456-426614174000","day":"2026-11-13T00:00:00Z","at":"2026-11-13T10:20:30.123Z","total":"118.41","note":"gift"}`
	msgs := r.messages("v14-invoice", 0, "")
	if len(msgs) != 2 {
		t.Fatalf("v14-invoice: %d messages", len(msgs))
	}
	for i, m := range msgs {
		ecoSameJSON(t, fmt.Sprintf("the invoice %d read by Koncierge", i), m.Value.Text, read)
		ecoSameJSON(t, fmt.Sprintf("the key of the invoice %d read by Koncierge", i), m.Key.Text, `"inv-1"`)
		if m.Value.Schema == nil || m.Value.Schema.ID != valueID || m.Value.Schema.Subject != "v14-invoice-value" || m.Value.Format != "json" || m.Key.Schema == nil || m.Key.Schema.ID != keyID {
			t.Errorf("the invoice %d: schemas %+v and %+v, format %s", i, m.Value.Schema, m.Key.Schema, m.Value.Format)
		}
	}
	t.Logf("fact: both invoices are read by Koncierge as %s", read)

	// Read back by the console consumer of the registry: what the Avro of Java makes of the bytes.
	// Without the converters of logical types it prints the underlying values: the days, the milliseconds,
	// the bytes of the decimal as text (118.41 = 0x2e41 = ".A"), the string of the uuid, a union as {"string": ...}.
	const javaRead = `{"id":"123e4567-e89b-12d3-a456-426614174000","day":20770,"at":1794565230123,"total":".A","note":{"string":"gift"}}`
	for i, line := range b.v14Consume("kafka-avro-console-consumer", "v14-invoice", 2) {
		ecoSameJSON(t, fmt.Sprintf("the invoice %d read by kafka-avro-console-consumer", i), line, javaRead)
	}
	t.Logf("fact: kafka-avro-console-consumer, in the container of the registry, reads both invoices as %s (days since 1970, milliseconds since 1970, the decimal as its bytes)", javaRead)

	// A value that the schema refuses: the field is named, nothing is written.
	end := b.total("v14-invoice")
	badDay := action{"kind": "message.produce", "topic": "v14-invoice", "value": strings.Replace(plain, `"2026-11-13"`, `"13/11/2026"`, 1), "value_schema": map[string]any{"subject": "v14-invoice-value", "latest": true}}
	p := r.blocked(badDay, "encode_failed")
	if got := v14Blockers(p); len(got) != 1 || !strings.HasPrefix(got[0], "encode_failed: value: day: ") {
		t.Errorf("a date that is not one is blocked as %v", got)
	}
	if now := b.total("v14-invoice"); now != end {
		t.Errorf("a value refused by its schema was written: %d messages, %d before", now, end)
	}
	t.Logf("fact: a date written 13/11/2026 is blocked and names its field: %q; nothing was written", v14Blockers(p))

	// A version registered after the preview, with "latest": the plan is stale.
	latest := action{"kind": "message.produce", "topic": "v14-invoice", "value": plain, "value_schema": map[string]any{"subject": "v14-invoice-value", "latest": true}}
	status, p := r.plan("eco", latest)
	if status != 200 || len(p.Blockers) != 0 {
		t.Fatalf("the plan with latest: %d %v", status, v14Blockers(p))
	}
	r.applied(action{"kind": "schema.register", "subject": "v14-invoice-value", "schema": v14InvoiceAvro2})
	if status, raw := r.execute("eco", latest, p); status != 409 || v14ErrorCode(raw) != "plan_stale" {
		t.Errorf("an execution after a version was registered, with latest: %d %s", status, raw)
	}
	if now := b.total("v14-invoice"); now != end {
		t.Errorf("a stale plan wrote a message: %d messages, %d before", now, end)
	}
	shown, _ := r.produced(latest)
	if _, id := v14Version(t, "v14-invoice-value", 2); shown.ValueSchema.Version != 2 || shown.ValueSchema.ID != id {
		t.Errorf("the new plan with latest says %+v, the registry has the identifier %d for the version 2", shown.ValueSchema, id)
	}
	t.Logf("fact: with latest, a version registered after the preview makes the plan stale (409 plan_stale, nothing written); the plan made again says version 2 (identifier %d)", shown.ValueSchema.ID)

	// --- Protobuf: the second message of a file with two
	r.applied(action{"kind": "schema.register", "subject": "v14-bill-value", "schema": v14BillProto, "schema_type": "PROTOBUF"})
	var protoSchema struct {
		Messages []string `json:"messages"`
	}
	r.getJSON(r.path("/schemas/v14-bill-value/versions/1"), &protoSchema)
	if !slices.Equal(protoSchema.Messages, []string{"eco.v14.Ping", "eco.v14.Bill"}) {
		t.Errorf("the messages of the Protobuf file as Koncierge lists them: %v", protoSchema.Messages)
	}
	const bill = `{"id":"B-1","units":42,"tags":["a","b"],"ping":{"note":"hi"}}`
	shown, _ = r.produced(action{"kind": "message.produce", "topic": "v14-bill", "value": bill, "value_schema": map[string]any{"subject": "v14-bill-value", "version": 1, "message": "eco.v14.Bill"}})
	_, billID := v14Version(t, "v14-bill-value", 1)
	if shown.ValueSchema.ID != billID || shown.ValueSchema.Type != "PROTOBUF" || shown.ValueSchema.Message != "eco.v14.Bill" {
		t.Errorf("the plan of the Protobuf message says %+v", shown.ValueSchema)
	}
	rec := b.fetch("v14-bill", 0)[0]
	if len(rec.Value) != shown.Size || v14Wire(t, rec.Value) != billID || rec.Value[5] != 2 || rec.Value[6] != 2 {
		t.Errorf("the Protobuf message in Kafka: % x (the plan said %d bytes); its index should be the array [1], written 02 02", rec.Value[:min(len(rec.Value), 12)], shown.Size)
	}
	got := r.messages("v14-bill", 0, "")
	if len(got) != 1 {
		t.Fatalf("v14-bill: %d messages", len(got))
	}
	ecoSameJSON(t, "the Protobuf message read by Koncierge", got[0].Value.Text, bill)
	if s := got[0].Value.Schema; s == nil || s.Type != "PROTOBUF" || s.ID != billID {
		t.Errorf("the Protobuf message: schema %+v", s)
	}
	ecoSameJSON(t, "the Protobuf message read by kafka-protobuf-console-consumer", b.v14Consume("kafka-protobuf-console-consumer", "v14-bill", 1)[0], bill)
	t.Logf("fact: Protobuf, the message eco.v14.Bill (the second of its file, index [1] written %02x %02x after the identifier %d): read by Koncierge and by kafka-protobuf-console-consumer as %s", rec.Value[5], rec.Value[6], billID, bill)

	// --- JSON Schema: checked against the schema, then written with the identifier
	r.applied(action{"kind": "schema.register", "subject": "v14-click-value", "schema": ecoJSONSchema, "schema_type": "JSON"})
	const click = `{"session":"s-9","page":"/cart","ms":12}`
	p, _ = r.apply(action{"kind": "message.produce", "topic": "v14-click", "value": click, "value_schema": map[string]any{"subject": "v14-click-value", "latest": true}})
	if len(p.Blockers) != 0 || len(p.Warnings) != 0 {
		t.Errorf("the plan of a message that conforms to its JSON Schema has neither blocker nor warning: %+v %+v", p.Blockers, p.Warnings)
	}
	_, clickID := v14Version(t, "v14-click-value", 1)
	if rec := b.fetch("v14-click", 0)[0]; v14Wire(t, rec.Value) != clickID || !bytes.Equal(rec.Value[5:], []byte(click)) {
		t.Errorf("the JSON Schema message in Kafka: % x", rec.Value[:min(len(rec.Value), 12)])
	}
	got = r.messages("v14-click", 0, "")
	if len(got) != 1 {
		t.Fatalf("v14-click: %d messages", len(got))
	}
	ecoSameJSON(t, "the JSON Schema message read by Koncierge", got[0].Value.Text, click)
	if s := got[0].Value.Schema; s == nil || s.Type != "JSON" || s.ID != clickID {
		t.Errorf("the JSON Schema message: schema %+v", s)
	}
	ecoSameJSON(t, "the JSON Schema message read by kafka-json-schema-console-consumer", b.v14Consume("kafka-json-schema-console-consumer", "v14-click", 1)[0], click)
	t.Logf("fact: JSON Schema, the identifier %d written before the JSON, after the check of the message against the schema: read by Koncierge and by kafka-json-schema-console-consumer as %s", clickID, click)
}

// --- the secrets, the audit -----------------------------------------------------------------------------------

func (r *ecoRun) v14NoLeaks(secrets []string) {
	t := r.t
	t.Logf("--- criterion 3: no secret anywhere, the audit")
	var trail []struct {
		Action  string          `json:"action"`
		Details json.RawMessage `json:"details"`
	}
	r.getJSON("/api/v1/audit?cluster=eco&limit=500", &trail)
	seen := map[string]int{}
	for _, e := range trail {
		seen[e.Action]++
		if e.Action == "action.connector.create" && !strings.Contains(string(e.Details), `"connection.password":"`+v14Masked+`"`) {
			t.Errorf("the journal of the creation of the connector does not keep the masked form: %s", e.Details)
		}
	}
	t.Logf("fact: the audit holds %d entries: %v", len(trail), seen)
	registered := 12
	if ecoKarapace {
		registered -= 2 // the two registrations of readOnly, which Karapace cannot play (no mode READONLY)
	}
	for action, n := range map[string]int{
		"action.schema.register": registered, "action.schema.delete": 8, "action.connector.create": 1, "action.connector.config": 2,
		"action.connector.delete": 1, "action.message.produce": 5,
	} {
		if seen[action] < n {
			t.Errorf("the audit holds %d entries %s, wanted %d at least", seen[action], action, n)
		}
	}
	for _, path := range []string{r.path("/connect"), r.path("/issues"), r.path("/events?limit=500"), "/api/v1/alerts", r.path("/schemas")} {
		r.getJSON(path, nil)
	}

	r.tap.mu.Lock()
	for _, resp := range r.tap.seen {
		for _, secret := range secrets {
			if bytes.Contains(resp.body, []byte(secret)) {
				t.Errorf("a secret of Connect is in the answer to %s %s", resp.method, resp.path)
			}
		}
	}
	t.Logf("fact: %d responses of the API read", len(r.tap.seen))
	r.tap.mu.Unlock()

	// The files and the log, with Koncierge stopped.
	r.s.cmd.Process.Kill()
	r.s.cmd.Wait()
	hits, files, size := scanFor(r.s.dataDir, secrets)
	t.Logf("fact: %d files of the data directory read (%d bytes)", files, size)
	if files == 0 {
		t.Errorf("no file in the data directory %s", r.s.dataDir)
	}
	if len(hits) > 0 {
		t.Errorf("secrets of Connect in the files: %v", hits)
	}
	logged := r.s.log.String()
	for _, secret := range secrets {
		if strings.Contains(logged, secret) {
			t.Errorf("a secret of Connect is in the log of Koncierge")
		}
	}
	t.Logf("fact: %d bytes of log read", len(logged))
}
