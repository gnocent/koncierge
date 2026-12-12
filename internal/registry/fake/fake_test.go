package fake

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"slices"
	"strconv"
	"strings"
	"testing"
)

// call serves a request to the registry and decodes the JSON answer.
func call(t *testing.T, r *Registry, method, path, body string) (int, map[string]any) {
	t.Helper()
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	var out map[string]any
	_ = json.Unmarshal(w.Body.Bytes(), &out) // a list is not an object: out stays nil
	return w.Code, out
}

func schemaBody(typ, text string) string {
	b, _ := json.Marshal(map[string]string{"schemaType": typ, "schema": text})
	return string(b)
}

const (
	userV1 = `{"type":"record","name":"User","fields":[{"name":"id","type":"string"}]}`
	// userDefault adds a field with a default, userRequired one without.
	userDefault  = `{"type":"record","name":"User","fields":[{"name":"id","type":"string"},{"name":"mail","type":"string","default":""}]}`
	userRequired = `{"type":"record","name":"User","fields":[{"name":"id","type":"string"},{"name":"mail","type":"string"}]}`
	userRetyped  = `{"type":"record","name":"User","fields":[{"name":"id","type":"int"}]}`
	userDropped  = `{"type":"record","name":"User","fields":[]}`
)

func TestAnIdentifierIsTheSameWhereverTheSchemaIs(t *testing.T) {
	r := New()
	a, va := r.Add("a-value", Avro, userV1)
	b, vb := r.Add("b-value", Avro, userV1)
	again, vAgain := r.Add("a-value", Avro, userV1)
	other, _ := r.Add("a-value", Avro, userDefault)
	if a != b || a != again || va != 1 || vb != 1 || vAgain != 1 || other == a {
		t.Errorf("ids %d %d %d %d, versions %d %d %d", a, b, again, other, va, vb, vAgain)
	}
	if _, out := call(t, r, "GET", "/subjects/a-value/versions/2", ""); out["id"] != float64(other) || out["version"] != float64(2) || out["subject"] != "a-value" {
		t.Errorf("version 2: %v", out)
	}
	// Avro leaves its type out, the others say it.
	r.Add("p", Protobuf, `syntax = "proto3";`, Ref{Name: "x.proto", Subject: "x", Version: 1})
	_, out := call(t, r, "GET", "/subjects/p/versions/latest", "")
	if out["schemaType"] != "PROTOBUF" || out["references"] == nil {
		t.Errorf("protobuf: %v", out)
	}
	if _, out = call(t, r, "GET", "/subjects/a-value/versions/1", ""); out["schemaType"] != nil {
		t.Errorf("avro says its type: %v", out)
	}
}

func TestTheErrorsAreTheOnesOfTheRegistry(t *testing.T) {
	r := Demo()
	for _, c := range []struct {
		method, path string
		status, code int
	}{
		{"GET", "/subjects/nobody/versions", 404, 40401},
		{"GET", "/subjects/nobody/versions/1", 404, 40401},
		{"GET", "/subjects/orders-value/versions/9", 404, 40402},
		{"GET", "/subjects/orders-value/versions/zero", 422, 42202},
		{"GET", "/schemas/ids/9999", 404, 40403},
		{"GET", "/config/orders-value", 404, 40408},
		{"DELETE", "/config/orders-value", 404, 40408},
		{"PUT", "/config", 422, 42203},
	} {
		if status, out := call(t, r, c.method, c.path, `{"compatibility":"SOMETIMES"}`); status != c.status || out["error_code"] != float64(c.code) || out["message"] == "" {
			t.Errorf("%s %s: %d %v", c.method, c.path, status, out)
		}
	}
}

func TestTheLevelsAreSetAndRemoved(t *testing.T) {
	r := Demo()
	level := func(path string) string {
		_, out := call(t, r, "GET", path, "")
		s, _ := out["compatibilityLevel"].(string)
		return s
	}
	if level("/config") != "BACKWARD" || level("/config/orders-value?defaultToGlobal=true") != "BACKWARD" || level("/config/audit-log-value") != "FULL" {
		t.Error("the levels of the start")
	}
	if status, out := call(t, r, "PUT", "/config/orders-value", `{"compatibility":"FORWARD"}`); status != 200 || out["compatibility"] != "FORWARD" {
		t.Errorf("put: %d %v", status, out)
	}
	if level("/config/orders-value") != "FORWARD" || level("/config") != "BACKWARD" {
		t.Error("a subject level leaves the global one alone")
	}
	if status, out := call(t, r, "DELETE", "/config/orders-value", ""); status != 200 || out["compatibilityLevel"] != "FORWARD" {
		t.Errorf("delete: %d %v", status, out)
	}
	if status, _ := call(t, r, "GET", "/config/orders-value", ""); status != 404 {
		t.Errorf("after the delete: %d", status)
	}
	call(t, r, "PUT", "/config", `{"compatibility":"FULL_TRANSITIVE"}`)
	if level("/config") != "FULL_TRANSITIVE" || level("/config/orders-value?defaultToGlobal=true") != "FULL_TRANSITIVE" {
		t.Error("the global level moves the subjects that follow it")
	}
	if status, out := call(t, r, "GET", "/mode", ""); status != 200 || out["mode"] != "READWRITE" {
		t.Errorf("mode: %d %v", status, out)
	}
}

func TestAnIncompatibleSchemaIsRefusedAndNotKept(t *testing.T) {
	r := New()
	r.Add("user-value", Avro, userV1)
	versions := func() []any {
		w := httptest.NewRecorder()
		r.ServeHTTP(w, httptest.NewRequest("GET", "/subjects/user-value/versions", nil))
		var out []any
		_ = json.Unmarshal(w.Body.Bytes(), &out)
		return out
	}
	compatible := func(body string) (bool, any) {
		status, out := call(t, r, "POST", "/compatibility/subjects/user-value/versions/latest?verbose=true", body)
		if status != 200 {
			t.Fatalf("compatibility: %d %v", status, out)
		}
		return out["is_compatible"] == true, out["messages"]
	}

	// BACKWARD (the default): a field with a default is read, one without is not.
	if ok, _ := compatible(schemaBody(Avro, userDefault)); !ok {
		t.Error("a field with a default is compatible")
	}
	ok, messages := compatible(schemaBody(Avro, userRequired))
	if ok || !strings.Contains(strings.Join(toStrings(messages), " "), "READER_FIELD_MISSING_DEFAULT_VALUE") || !strings.Contains(strings.Join(toStrings(messages), " "), "mail") {
		t.Errorf("a field without a default: %v %v", ok, messages)
	}
	if ok, _ := compatible(schemaBody(Avro, userRetyped)); ok {
		t.Error("a type that changes is not compatible")
	}
	if ok, _ := compatible(schemaBody(Avro, userDropped)); !ok {
		t.Error("dropping a field is backward compatible")
	}
	// A check writes nothing.
	if len(versions()) != 1 {
		t.Fatalf("versions after the checks: %v", versions())
	}

	// Registering follows the same rule: refused with the reason, and not kept.
	status, out := call(t, r, "POST", "/subjects/user-value/versions", schemaBody(Avro, userRequired))
	if status != 409 || !strings.Contains(out["message"].(string), "READER_FIELD_MISSING_DEFAULT_VALUE") {
		t.Errorf("incompatible: %d %v", status, out)
	}
	if len(versions()) != 1 || len(r.schemas) != 1 {
		t.Errorf("an incompatible schema was kept: %v, %d schemas", versions(), len(r.schemas))
	}
	status, out = call(t, r, "POST", "/subjects/user-value/versions", schemaBody(Avro, userDefault))
	if status != 200 || out["id"] != float64(2) || len(versions()) != 2 {
		t.Errorf("compatible: %d %v %v", status, out, versions())
	}
	// The same schema again is the same version.
	if _, out = call(t, r, "POST", "/subjects/user-value/versions", schemaBody(Avro, userDefault)); out["id"] != float64(2) || len(versions()) != 2 {
		t.Errorf("again: %v %v", out, versions())
	}

	// FORWARD asks the old schema to read the new one: a dropped field is refused, an added one is not.
	call(t, r, "PUT", "/config/user-value", `{"compatibility":"FORWARD"}`)
	if ok, _ := compatible(schemaBody(Avro, userDropped)); ok {
		t.Error("dropping a field is not forward compatible")
	}
	if ok, _ := compatible(schemaBody(Avro, userRequired)); !ok {
		t.Error("adding a field is forward compatible")
	}
	// NONE lets everything through, TRANSITIVE looks at every version.
	call(t, r, "PUT", "/config/user-value", `{"compatibility":"NONE"}`)
	if ok, _ := compatible(schemaBody(Avro, userRetyped)); !ok {
		t.Error("NONE is compatible with anything")
	}
	// The last version has the field, the first does not: BACKWARD reads the last one only.
	call(t, r, "PUT", "/config/user-value", `{"compatibility":"BACKWARD"}`)
	if ok, _ := compatible(schemaBody(Avro, userRequired)); !ok {
		t.Error("the field is in the last version")
	}
	call(t, r, "PUT", "/config/user-value", `{"compatibility":"BACKWARD_TRANSITIVE"}`)
	if ok, _ := compatible(schemaBody(Avro, userRequired)); ok {
		t.Error("the field is in none of the first version")
	}
	// A schema of another type than the subject's is told, and what is not a schema is refused.
	if ok, _ := compatible(schemaBody(JSONSchema, `{}`)); ok {
		t.Error("another type of schema")
	}
	for _, body := range []string{`not json`, `{"schema":""}`, schemaBody(Avro, "not json"), schemaBody("XML", "<a/>")} {
		if status, _ := call(t, r, "POST", "/subjects/user-value/versions", body); status != 422 {
			t.Errorf("%q: %d", body, status)
		}
	}
	if status, _ := call(t, r, "POST", "/compatibility/subjects/nobody/versions/latest", schemaBody(Avro, userV1)); status != 404 {
		t.Errorf("unknown subject: %d", status)
	}
}

func toStrings(v any) []string {
	var out []string
	list, _ := v.([]any)
	for _, x := range list {
		if s, ok := x.(string); ok {
			out = append(out, s)
		}
	}
	return out
}

func TestAFirstSchemaIsAlwaysCompatible(t *testing.T) {
	r := New()
	if status, out := call(t, r, "POST", "/subjects/new-value/versions", schemaBody(Protobuf, `syntax = "proto3";`)); status != 200 || out["id"] != float64(1) {
		t.Errorf("register: %d %v", status, out)
	}
	// Protobuf and JSON Schema are let through at every level.
	if status, out := call(t, r, "POST", "/compatibility/subjects/new-value/versions/latest", schemaBody(Protobuf, `syntax = "proto3"; message A {}`)); status != 200 || out["is_compatible"] != true {
		t.Errorf("protobuf: %d %v", status, out)
	}
}

func TestDemoHoldsTheSubjectsOfTheSimulatedTopics(t *testing.T) {
	r := Demo()
	w := httptest.NewRecorder()
	r.ServeHTTP(w, httptest.NewRequest("GET", "/subjects", nil))
	var subjects []string
	if err := json.Unmarshal(w.Body.Bytes(), &subjects); err != nil || w.Code != http.StatusOK {
		t.Fatalf("subjects: %d %v", w.Code, err)
	}
	for _, want := range []string{"orders-key", "orders-value", "payments-value", "clickstream-value", "audit-log-value"} {
		if !slices.Contains(subjects, want) {
			t.Errorf("%s is missing from %v", want, subjects)
		}
	}
	// The second version of orders adds a field that has a default, and is a compatible one.
	_, v2 := call(t, r, "GET", "/subjects/orders-value/versions/2", "")
	_, v1 := call(t, r, "GET", "/subjects/orders-value/versions/1", "")
	if !strings.Contains(v2["schema"].(string), "channel") || strings.Contains(v1["schema"].(string), "channel") {
		t.Error("the field added by the second version of orders")
	}
	if status, out := call(t, r, "POST", "/compatibility/subjects/orders-value/versions/latest", schemaBody(Avro, orderV2)); status != 200 || out["is_compatible"] != true {
		t.Errorf("orders: %d %v", status, out)
	}
}

func TestTheSubjectsAndVersionsOfASchema(t *testing.T) {
	r := Demo()
	// orders-key and payments-key hold the same text: one identifier, two places.
	id := r.ID("orders-key", 1)
	if id == 0 || id != r.ID("payments-key", 1) || r.ID("orders-value", 9) != 0 || r.ID("nobody", 1) != 0 {
		t.Fatalf("identifiers: %d %d", id, r.ID("payments-key", 1))
	}
	req := httptest.NewRequest("GET", "/schemas/ids/"+strconv.Itoa(id)+"/versions", nil)
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	var places []map[string]any
	if err := json.Unmarshal(w.Body.Bytes(), &places); err != nil || w.Code != 200 || len(places) != 2 ||
		places[0]["subject"] != "orders-key" || places[1]["subject"] != "payments-key" || places[0]["version"] != float64(1) {
		t.Errorf("places: %d %s", w.Code, w.Body.String())
	}
	if code, out := call(t, r, "GET", "/schemas/ids/999/versions", ""); code != 404 || out["error_code"] != float64(40403) {
		t.Errorf("unknown: %d %v", code, out)
	}
}

func TestDemoWireWritesThreeTopicsAsASerializerWould(t *testing.T) {
	wire := DemoWire()
	r := Demo()
	for topic, want := range map[string]int{"orders": r.ID("orders-value", 2), "payments": r.ID("payments-value", 1), "clickstream": r.ID("clickstream-value", 1)} {
		b, ok := wire(topic, 1, 42, "K")
		if !ok || len(b) < 6 || b[0] != 0 || int(b[3])<<8|int(b[4]) != want {
			t.Errorf("%s: %v %v, want identifier %d", topic, ok, b, want)
		}
		again, _ := wire(topic, 1, 42, "K")
		if string(again) != string(b) {
			t.Errorf("%s: the same message is not the same bytes", topic)
		}
	}
	// A message in four is in the first version of the schema of orders.
	var first, second int
	for h := uint64(0); h < 40; h++ {
		b, _ := wire("orders", h, int64(h), "K")
		switch id := int(b[4]); id {
		case r.ID("orders-value", 1):
			first++
		case r.ID("orders-value", 2):
			second++
		}
	}
	if first != 10 || second != 30 {
		t.Errorf("versions: %d and %d", first, second)
	}
	for _, topic := range []string{"audit-log", "legacy-events", "hot-events", "nothing"} {
		if b, ok := wire(topic, 1, 1, "K"); ok || b != nil {
			t.Errorf("%s is written for a registry: %v", topic, b)
		}
	}
}
