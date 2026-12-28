package assistant

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"koncierge/internal/auth"
	"koncierge/internal/connect"
	connectfake "koncierge/internal/connect/fake"
)

// The cluster demo declares the Schema Registry and the Kafka Connect that Koncierge
// simulates (fake.Demo of each); plain declares neither.
const ecoYAML = `clusters:
  - {id: demo, sim: small, schema_registry: {sim: true}, connect: [{name: main, sim: true}]}
  - {id: plain, sim: small}
`

func ecoBench(t *testing.T) *bench {
	t.Helper()
	b := newBench(t, ecoYAML)
	b.collect(4)
	return b
}

// try calls a tool as the operator: its answer, or the error the model would read.
func (b *bench) try(name, args string) (map[string]any, error) {
	b.t.Helper()
	out, err := b.cat.Run(context.Background(), b.env(operator), name, json.RawMessage(args))
	if err != nil {
		return nil, err
	}
	if len(out) > MaxResult {
		b.t.Fatalf("%s: %d bytes", name, len(out))
	}
	var m map[string]any
	if err := json.Unmarshal(out, &m); err != nil {
		b.t.Fatalf("%s: %v: %s", name, err, out)
	}
	return m, nil
}

// field reads a field of a decoded answer as a string.
func field(m map[string]any, key string) string { return fmt.Sprint(m[key]) }

// rowsOf gives the items of a list of an answer.
func rowsOf(t *testing.T, ans map[string]any, key string) []map[string]any {
	t.Helper()
	list, ok := ans[key].([]any)
	if !ok {
		t.Fatalf("no %s in %v", key, ans)
	}
	out := make([]map[string]any, len(list))
	for i, it := range list {
		out[i] = it.(map[string]any)
	}
	return out
}

func rowNames(rows []map[string]any, key string) []string {
	out := []string{}
	for _, r := range rows {
		out = append(out, field(r, key))
	}
	return out
}

// The subjects of a topic, a subject with its versions and a schema, the list: what the registry
// holds, as the API of Koncierge says it, each with the link of its screen.
func TestTheSchemasTool(t *testing.T) {
	b := ecoBench(t)

	// "Which schema does orders use?": the two subjects of the topic.
	var topic struct {
		Items []struct {
			Role, Subject, Type, Level string
			Version                    int
		}
	}
	b.apiGet("/clusters/demo/topics/orders/schemas", &topic)
	ans := b.run("schemas", `{"cluster":"demo","topic":"orders"}`)
	rows := rowsOf(t, ans, "subjects")
	if len(rows) != 2 || len(topic.Items) != 2 {
		t.Fatalf("subjects of orders: %v, API %+v", rows, topic)
	}
	for i, want := range topic.Items {
		r := rows[i]
		if field(r, "role") != want.Role || field(r, "subject") != want.Subject || field(r, "type") != want.Type || field(r, "compatibility_level") != want.Level ||
			r["version"] != float64(want.Version) || field(r, "link") != "/c/demo/schemas?subject="+want.Subject {
			t.Errorf("row %d: %v, API %+v", i, r, want)
		}
	}
	if got := rowNames(rows, "subject"); !slices.Equal(got, []string{"orders-key", "orders-value"}) || rows[1]["version"] != 2.0 || field(rows[1], "type") != "AVRO" {
		t.Errorf("orders: %v", rows)
	}
	if ans["link"] != "/c/demo/t/orders?tab=schemas" || ans["note"] != nil {
		t.Errorf("topic link %v, note %v", ans["link"], ans["note"])
	}
	// A topic written without a schema says so, and where else to look.
	ans = b.run("schemas", `{"cluster":"demo","topic":"legacy-events"}`)
	if len(rowsOf(t, ans, "subjects")) != 0 || !strings.Contains(field(ans, "note"), "legacy-events-value") {
		t.Errorf("legacy-events: %v", ans)
	}

	// The subjects, filtered, with the global level.
	var all struct {
		Total       int
		GlobalLevel string `json:"global_level"`
		Items       []struct{ Subject string }
	}
	b.apiGet("/clusters/demo/schemas", &all)
	ans = b.run("schemas", `{"cluster":"demo"}`)
	listed := rowsOf(t, ans, "subjects")
	if ans["subjects_matched"] != float64(all.Total) || all.Total != 8 || len(listed) != 8 || field(ans, "global_level") != all.GlobalLevel || all.GlobalLevel != "BACKWARD" {
		t.Fatalf("subjects: %v, API %+v", ans, all)
	}
	for i, it := range all.Items {
		if field(listed[i], "subject") != it.Subject {
			t.Errorf("subject %d: %v, API %s", i, listed[i], it.Subject)
		}
	}
	if got := rowNames(rowsOf(t, b.run("schemas", `{"cluster":"demo","q":"ORDERS"}`), "subjects"), "subject"); !slices.Equal(got, []string{"orders-key", "orders-value"}) {
		t.Errorf("q=ORDERS: %v", got)
	}
	ans = b.run("schemas", `{"cluster":"demo","limit":3}`)
	if len(rowsOf(t, ans, "subjects")) != 3 || ans["subjects_matched"] != 8.0 || !strings.Contains(field(ans, "note"), "8 subjects match") {
		t.Errorf("limit 3: %v", ans)
	}

	// A subject: its versions, its level, and the schema of the version asked for, as the API gives it.
	var v1, v2 struct{ Formatted string }
	b.apiGet("/clusters/demo/schemas/orders-value/versions/1", &v1)
	b.apiGet("/clusters/demo/schemas/orders-value/versions/2", &v2)
	ans = b.run("schemas", `{"cluster":"demo","subject":"orders-value"}`)
	if fmt.Sprint(ans["versions"]) != "[1 2]" || ans["versions_total"] != 2.0 || ans["latest_version"] != 2.0 || ans["version"] != 2.0 || ans["level_set_on_subject"] != false ||
		field(ans, "compatibility_level") != "BACKWARD" || field(ans, "type") != "AVRO" || ans["schema"] != v2.Formatted || ans["schema_cut"] != nil ||
		ans["link"] != "/c/demo/schemas?subject=orders-value&v=2" || ans["schema_id"] == nil {
		t.Errorf("orders-value: %v", ans)
	}
	ans = b.run("schemas", `{"cluster":"demo","subject":"orders-value","version":1}`)
	if ans["version"] != 1.0 || ans["schema"] != v1.Formatted || v1.Formatted == v2.Formatted || strings.Contains(field(ans, "schema"), "channel") || ans["link"] != "/c/demo/schemas?subject=orders-value&v=1" {
		t.Errorf("orders-value 1: %v", ans)
	}
	// A level set on the subject, and the references of a schema.
	if ans = b.run("schemas", `{"cluster":"demo","subject":"audit-log-value"}`); field(ans, "compatibility_level") != "FULL" || ans["level_set_on_subject"] != true || field(ans, "global_level") != "BACKWARD" {
		t.Errorf("audit-log-value: %v", ans)
	}
	ans = b.run("schemas", `{"cluster":"demo","subject":"payments-value"}`)
	refs := rowsOf(t, ans, "references")
	if field(ans, "type") != "PROTOBUF" || len(refs) != 1 || field(refs[0], "subject") != "common-money" || field(refs[0], "name") != "common/money.proto" || refs[0]["version"] != 1.0 {
		t.Errorf("payments-value: %v", ans)
	}

	// What the registry does not have, or what is asked wrongly: an error for the model, with how to find out.
	if _, err := b.try("schemas", `{"cluster":"demo","subject":"nope-value"}`); err == nil || !strings.Contains(err.Error(), "not_found") || !strings.Contains(err.Error(), "lists the subjects") {
		t.Errorf("unknown subject: %v", err)
	}
	if _, err := b.try("schemas", `{"cluster":"demo","subject":"orders-value","version":9}`); err == nil || !strings.Contains(err.Error(), "not_found") {
		t.Errorf("version 9: %v", err)
	}
	for _, v := range []string{`0`, `-1`, `1.5`, `"x"`} {
		if _, err := b.try("schemas", `{"cluster":"demo","subject":"orders-value","version":`+v+`}`); err == nil || !strings.Contains(err.Error(), "version is a number from 1") {
			t.Errorf("version %s: %v", v, err)
		}
	}
	// The registry is not touched by a reading.
	var after struct{ Versions []int }
	b.apiGet("/clusters/demo/schemas/orders-value", &after)
	if fmt.Sprint(after.Versions) != "[1 2]" {
		t.Errorf("versions after: %v", after.Versions)
	}
}

// A schema too long for an answer is cut at a line, and the answer says how much it gave of how much
// it has; a subject with hundreds of versions names the last ones.
func TestAHugeSchemaIsCutAndSaid(t *testing.T) {
	lines := func(n int, line string) string { return strings.Repeat(line+"\n", n) }
	canned := func(formatted string, versions int) map[string]any {
		list := make([]int, versions)
		for i := range list {
			list[i] = i + 1
		}
		return map[string]any{
			"/clusters/x/schemas/s": map[string]any{"subject": "s", "type": "AVRO", "versions": list, "version": versions, "id": 1,
				"level": map[string]any{"global": "BACKWARD", "effective": "BACKWARD"}},
			"/clusters/x/schemas/s/versions/latest": map[string]any{"subject": "s", "type": "AVRO", "version": versions, "id": 1, "schema": "{}", "formatted": formatted},
		}
	}

	whole := lines(10, `  {"name": "field", "type": "string"},`)
	ans := runFake(t, canned(whole, 2), "schemas", `{"cluster":"x","subject":"s"}`)
	if ans["schema"] != whole || ans["schema_cut"] != nil || ans["schema_chars"] != float64(len(whole)) {
		t.Errorf("a short schema: %v", ans)
	}

	big := lines(5000, `  {"name": "field", "type": "string", "doc": "a field of the record"},`)
	ans = runFake(t, canned(big, 300), "schemas", `{"cluster":"x","subject":"s"}`)
	shown := field(ans, "schema")
	if n := len([]rune(shown)); n > schemaChars || n < schemaChars/2 || !strings.HasSuffix(shown, "},") || ans["schema_chars"] != float64(len(big)) ||
		!strings.Contains(field(ans, "schema_cut"), fmt.Sprintf("the schema has %d characters, the first %d are given", len(big), n)) {
		t.Errorf("a long schema: %d characters given, %v", len(shown), ans["schema_cut"])
	}
	if got := fmt.Sprint(ans["versions"]); !strings.HasPrefix(got, "[251 ") || len(ans["versions"].([]any)) != versionsListed || ans["versions_total"] != 300.0 ||
		!strings.Contains(field(ans, "versions_note"), "only the last 50 of 300") {
		t.Errorf("versions: %v", ans)
	}

	// Characters that JSON writes in six bytes make the schema shorter still, never the answer too long.
	ans = runFake(t, canned(strings.Repeat("<", 20000), 1), "schemas", `{"cluster":"x","subject":"s"}`)
	if n := len(field(ans, "schema")); n >= schemaChars || n == 0 || ans["schema_cut"] == nil || ans["schema_chars"] != 20000.0 {
		t.Errorf("a schema of angle brackets: %d characters, %v", n, ans["schema_cut"])
	}
}

const (
	orderBase         = `{"type":"record","name":"Order","namespace":"shop.orders","fields":[{"name":"id","type":"string"},{"name":"customer","type":"string"},{"name":"amount","type":"double"},{"name":"currency","type":"string"},{"name":"channel","type":"string","default":"web"}`
	orderCompatible   = orderBase + `,{"name":"note","type":"string","default":""}]}`
	orderIncompatible = orderBase + `,{"name":"region","type":"string"}]}`
)

// compat calls the tool with a candidate schema.
func (b *bench) compat(subject, schema string, more map[string]any) (map[string]any, error) {
	body := map[string]any{"cluster": "demo", "subject": subject, "schema": schema}
	for k, v := range more {
		body[k] = v
	}
	raw, _ := json.Marshal(body)
	return b.try("compatibility", string(raw))
}

// The test of a candidate schema: the answer of the registry with its reasons, and nothing registered.
func TestTheCompatibilityTool(t *testing.T) {
	b := ecoBench(t)
	var before struct{ Versions []int }
	b.apiGet("/clusters/demo/schemas/orders-value", &before)
	var subjects struct{ Total int }
	b.apiGet("/clusters/demo/schemas", &subjects)

	ans, err := b.compat("orders-value", orderCompatible, nil)
	if err != nil || ans["tested"] != true || ans["compatible"] != true || field(ans, "compatibility_level") != "BACKWARD" || ans["reasons"] != nil ||
		ans["nothing_registered"] != true || ans["link"] != "/c/demo/schemas?subject=orders-value" {
		t.Fatalf("compatible: %v %v", ans, err)
	}
	// The type is Avro when it is left out, and may be written in lower case; a version may be asked for.
	for _, more := range []map[string]any{nil, {"type": "avro"}, {"type": "AVRO", "version": 2}} {
		if ans, err = b.compat("orders-value", orderCompatible, more); err != nil || ans["compatible"] != true {
			t.Errorf("compatible with %v: %v %v", more, ans, err)
		}
	}

	// Incompatible: with the reason of the registry, naming the field.
	ans, err = b.compat("orders-value", orderIncompatible, nil)
	if ch := rowsOf(t, ans, "changes"); len(ch) == 0 || ans["compared_with_version"] != 2.0 || ans["verdict"] == nil {
		t.Errorf("what the schema tested changes: %v", ans)
	}
	reasons, _ := ans["reasons"].([]any)
	if err != nil || ans["tested"] != true || ans["compatible"] != false || len(reasons) != 1 || !strings.Contains(fmt.Sprint(reasons[0]), "READER_FIELD_MISSING_DEFAULT_VALUE") ||
		!strings.Contains(fmt.Sprint(reasons[0]), "region") {
		t.Errorf("incompatible: %v %v", ans, err)
	}
	// A subject with a level of its own is tested at it.
	if ans, err = b.compat("audit-log-value", `{"type":"record","name":"AuditEntry","namespace":"shop.audit","fields":[{"name":"actor","type":"string"}]}`, nil); err != nil ||
		field(ans, "compatibility_level") != "FULL" || ans["compatible"] != false {
		t.Errorf("audit-log-value: %v %v", ans, err)
	}

	// A subject that does not exist: nothing to be compatible with, and it is not created.
	ans, err = b.compat("brand-new-value", orderIncompatible, nil)
	if err != nil || ans["compatible"] != true || !strings.Contains(field(ans, "note"), "nothing to be compatible with") {
		t.Errorf("new subject: %v %v", ans, err)
	}
	if code, _, _ := b.srv.Call(context.Background(), operator, "GET", "/api/v1/clusters/demo/schemas/brand-new-value", nil); code != 404 {
		t.Errorf("the new subject exists now: %d", code)
	}

	// A text that is not a schema: the registry's refusal, with no test made.
	ans, err = b.compat("orders-value", "{not json", map[string]any{"type": "AVRO"})
	if err != nil || ans["tested"] != false || ans["compatible"] != nil || !strings.Contains(field(ans, "problem"), "does not take this text for a schema of type AVRO") {
		t.Errorf("not a schema: %v %v", ans, err)
	}

	// Wrong arguments are errors for the model.
	for name, tc := range map[string]struct {
		args map[string]any
		want string
	}{
		"a type of the moon": {map[string]any{"type": "XML"}, "type is AVRO, PROTOBUF or JSON"},
		"a version of zero":  {map[string]any{"version": 0.5}, "version is a number from 1"},
		"a version not held": {map[string]any{"version": 9}, "not_found"},
	} {
		if _, err := b.compat("orders-value", orderCompatible, tc.args); err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%s: %v, want %q", name, err, tc.want)
		}
	}
	if _, err := b.compat("", orderCompatible, nil); err == nil || !strings.Contains(err.Error(), "subject is required") {
		t.Errorf("no subject: %v", err)
	}
	if _, err := b.compat("orders-value", "  \n", nil); err == nil || !strings.Contains(err.Error(), "schema is required") {
		t.Errorf("no schema: %v", err)
	}

	// Whatever the answers, the registry holds what it held.
	var after struct{ Versions []int }
	b.apiGet("/clusters/demo/schemas/orders-value", &after)
	var total struct{ Total int }
	b.apiGet("/clusters/demo/schemas", &total)
	if !slices.Equal(after.Versions, before.Versions) || total.Total != subjects.Total {
		t.Errorf("versions %v -> %v, subjects %d -> %d", before.Versions, after.Versions, subjects.Total, total.Total)
	}
}

// The connectors, what failed first, and one with its tasks: what Connect says of them, as the API of
// Koncierge says it, with no configuration.
func TestTheConnectorsTool(t *testing.T) {
	b := ecoBench(t)

	var api struct {
		Counts map[string]int
		Total  int
		Items  []struct{ Connect, Name, Health string }
	}
	b.apiGet("/clusters/demo/connect", &api)
	ans := b.run("connectors", `{"cluster":"demo"}`)
	rows := rowsOf(t, ans, "connectors")
	if ans["connectors_matched"] != float64(api.Total) || len(rows) != len(api.Items) || api.Total != 4 {
		t.Fatalf("connectors: %v, API %+v", ans, api)
	}
	for i, want := range api.Items {
		if field(rows[i], "name") != want.Name || field(rows[i], "health") != want.Health || field(rows[i], "connect") != want.Connect ||
			field(rows[i], "link") != "/c/demo/connect/main/"+want.Name {
			t.Errorf("row %d: %v, API %+v", i, rows[i], want)
		}
	}
	if got := rowNames(rows, "name"); !slices.Equal(got, []string{"audit-sink", "clickstream-archive", "orders-source", "warehouse-sink"}) {
		t.Errorf("order: %v", got)
	}
	// The queue of a sink in the list, as in the API; a source has none.
	var apiDLQ struct {
		Items []struct {
			Name, Type string
			DLQ        *struct {
				Topic string
				In24h int64 `json:"in_24h"`
				Stale bool
			}
		}
	}
	b.apiGet("/clusters/demo/connect", &apiDLQ)
	for i, it := range apiDLQ.Items {
		d, has := rows[i]["dlq"].(map[string]any)
		if it.Type != "sink" || it.DLQ == nil {
			if has {
				t.Errorf("%s has no queue: %v", it.Name, rows[i]["dlq"])
			}
			continue
		}
		if !has || d["in_24h"] != float64(it.DLQ.In24h) || d["stale"] != it.DLQ.Stale || d["topic"] != it.DLQ.Topic {
			t.Errorf("%s: dlq %v, API %+v", it.Name, rows[i]["dlq"], it.DLQ)
		}
	}
	counts, _ := ans["counts_by_health"].(map[string]any)
	if counts["ALL"] != 4.0 || counts["FAILED"] != 1.0 || counts["PAUSED"] != 1.0 || counts["RUNNING"] != 2.0 {
		t.Errorf("counts: %v", counts)
	}
	clusters := rowsOf(t, ans, "connect_clusters")
	if len(clusters) != 1 || field(clusters[0], "name") != "main" || clusters[0]["reachable"] != true || clusters[0]["failed"] != 1.0 || clusters[0]["problem"] != nil {
		t.Errorf("connect clusters: %v", clusters)
	}
	if first := rows[0]; field(first, "state") != "RUNNING" || field(first, "type") != "sink" || !strings.Contains(field(first, "class"), "ElasticsearchSink") ||
		fmt.Sprint(first["topics"]) != "[audit-log]" || fmt.Sprint(first["task_states"]) != "map[FAILED:1 RUNNING:1]" {
		t.Errorf("audit-sink in the list: %v", first)
	}

	// The filters of the route: state (in any case), topic, group, a part of the name or class.
	for args, want := range map[string][]string{
		`{"state":"failed"}`:                       {"audit-sink"},
		`{"state":"PAUSED"}`:                       {"clickstream-archive"},
		`{"topic":"orders"}`:                       {"orders-source"},
		`{"group":"connect-warehouse-sink"}`:       {"warehouse-sink"},
		`{"q":"S3Sink"}`:                           {"clickstream-archive"},
		`{"q":"sink","state":"RUNNING"}`:           {"warehouse-sink"},
		`{"topic":"nothing-reads-this"}`:           {},
		`{"connect":"main","q":"orders"}`:          {"orders-source"},
		`{"state":"RUNNING","topic":"payments"}`:   {"warehouse-sink"},
		`{"state":"FAILED","topic":"payments"}`:    {},
		`{"state":"OTHER"}`:                        {},
		`{"state":"FAILED","group":"audit-group"}`: {},
	} {
		got := rowNames(rowsOf(t, b.run("connectors", `{"cluster":"demo",`+args[1:]), "connectors"), "name")
		if !slices.Equal(got, want) {
			t.Errorf("%s: %v, want %v", args, got, want)
		}
	}
	if ans = b.run("connectors", `{"cluster":"demo","limit":2}`); len(rowsOf(t, ans, "connectors")) != 2 || ans["connectors_matched"] != 4.0 || !strings.Contains(field(ans, "note"), "4 connectors match, the first 2") {
		t.Errorf("limit 2: %v", ans)
	}
	if ans = b.run("connectors", `{"cluster":"demo","state":"failed","q":"audit"}`); ans["link"] != "/c/demo/connect?q=audit&state=FAILED" {
		t.Errorf("link of a filter: %v", ans["link"])
	}

	// A connector that failed: its tasks, and the start of the trace of the one that failed.
	ans = b.run("connectors", `{"cluster":"demo","connector":"audit-sink"}`)
	tasks := rowsOf(t, ans, "tasks")
	failure := connect.TraceStart(connectfake.FailedTrace)
	if field(ans, "connector") != "audit-sink" || field(ans, "health") != "FAILED" || field(ans, "state") != "RUNNING" || ans["failed_tasks"] != 1.0 || len(tasks) != 2 ||
		field(tasks[0], "state") != "RUNNING" || tasks[0]["failure"] != nil || field(tasks[1], "state") != "FAILED" || field(tasks[1], "failure") != failure ||
		!strings.Contains(failure, "Tolerance exceeded") || !strings.Contains(failure, "Schema 7 not found") || len(failure) > 300 ||
		fmt.Sprint(ans["topics"]) != "[audit-log]" || ans["link"] != "/c/demo/connect/main/audit-sink" {
		t.Errorf("audit-sink: %v", ans)
	}
	// The trace is not given whole: its stack is not in the answer.
	if raw, _ := json.Marshal(ans); strings.Contains(string(raw), "WorkerSinkTask") || strings.Contains(string(raw), "at org.apache") {
		t.Errorf("the whole trace is given: %s", raw)
	}
	// As the API says it, task for task.
	var detail struct {
		State string
		Tasks []struct {
			ID    int
			State string
		}
	}
	b.apiGet("/clusters/demo/connect/main/audit-sink", &detail)
	if len(detail.Tasks) != len(tasks) {
		t.Fatalf("tasks: %v, API %+v", tasks, detail)
	}
	for i, tk := range detail.Tasks {
		if tasks[i]["id"] != float64(tk.ID) || field(tasks[i], "state") != tk.State || field(ans, "state") != detail.State {
			t.Errorf("task %d: %v, API %+v", i, tasks[i], tk)
		}
	}
	// A sink with a consumer group of its own that the cluster has, and a connector that is paused.
	ans = b.run("connectors", `{"cluster":"demo","connector":"warehouse-sink","connect":"main"}`)
	if field(ans, "group") != "connect-warehouse-sink" || ans["group_link"] != "/c/demo/g/connect-warehouse-sink" || field(ans, "health") != "RUNNING" || ans["failed_tasks"] != 0.0 {
		t.Errorf("warehouse-sink: %v", ans)
	}
	if ans = b.run("connectors", `{"cluster":"demo","connector":"clickstream-archive"}`); field(ans, "state") != "PAUSED" || field(ans, "health") != "PAUSED" || ans["failure"] != nil {
		t.Errorf("clickstream-archive: %v", ans)
	}
	// A source has no group.
	if ans = b.run("connectors", `{"cluster":"demo","connector":"orders-source"}`); ans["group"] != nil || field(ans, "type") != "source" {
		t.Errorf("orders-source: %v", ans)
	}

	// Never the configuration: no setting of any connector, in the detail of each.
	for _, name := range []string{"orders-source", "warehouse-sink", "clickstream-archive", "audit-sink"} {
		raw, err := b.cat.Run(context.Background(), b.env(operator), "connectors", json.RawMessage(`{"cluster":"demo","connector":"`+name+`"}`))
		if err != nil {
			t.Fatal(err)
		}
		for _, banned := range []string{`"config"`, "connection.", "jdbc:", "shop.internal", "s3.bucket", "shop-clickstream", "tasks.max", "converter", "${file", "********", connectfake.Secret, "AKIA"} {
			if strings.Contains(string(raw), banned) {
				t.Errorf("%s: the answer holds %q: %s", name, banned, raw)
			}
		}
	}

	// A connector that does not exist is an error for the model, with how to find one.
	if _, err := b.try("connectors", `{"cluster":"demo","connector":"nope"}`); err == nil || !strings.Contains(err.Error(), "no connector named nope") || !strings.Contains(err.Error(), "lists them") {
		t.Errorf("unknown connector: %v", err)
	}
	if _, err := b.try("connectors", `{"cluster":"demo","connector":"orders-source","connect":"elsewhere"}`); err == nil || !strings.Contains(err.Error(), "not_found") {
		t.Errorf("unknown Connect cluster: %v", err)
	}
}

// Two Connect clusters with a connector of the same name: it is asked for by its Connect cluster.
func TestTwoConnectClustersAreToldApart(t *testing.T) {
	b := newBench(t, "clusters:\n  - {id: demo, sim: small, connect: [{name: east, sim: true}, {name: west, sim: true}]}\n")
	b.collect(4)
	ans := b.run("connectors", `{"cluster":"demo"}`)
	if ans["connectors_matched"] != 8.0 || len(rowsOf(t, ans, "connect_clusters")) != 2 {
		t.Errorf("both: %v", ans)
	}
	for _, r := range rowsOf(t, b.run("connectors", `{"cluster":"demo","connect":"west"}`), "connectors") {
		if field(r, "connect") != "west" {
			t.Errorf("west: %v", r)
		}
	}
	if _, err := b.try("connectors", `{"cluster":"demo","connector":"orders-source"}`); err == nil || !strings.Contains(err.Error(), "several Kafka Connect clusters (east, west)") {
		t.Errorf("ambiguous: %v", err)
	}
	if ans = b.run("connectors", `{"cluster":"demo","connector":"orders-source","connect":"west"}`); field(ans, "connect") != "west" ||
		ans["link"] != "/c/demo/connect/west/orders-source" {
		t.Errorf("west: %v", ans)
	}
}

// A cluster that has no registry and no Connect, or whose ones do not answer, is told as it is: the
// model gets a state and a reason, not an empty list that would say there is nothing.
func TestTheEcosystemToolsSayWhenThereIsNothingToRead(t *testing.T) {
	b := ecoBench(t)
	calls := map[string]string{
		"schemas":       `{"cluster":"plain","topic":"orders"}`,
		"compatibility": `{"cluster":"plain","subject":"orders-value","schema":"\"string\""}`,
		"connectors":    `{"cluster":"plain"}`,
	}
	for tool, args := range calls {
		ans, err := b.try(tool, args)
		if err != nil || ans["state"] != "none" || !strings.Contains(field(ans, "problem"), "declares no") || ans["cluster"] != "plain" {
			t.Errorf("%s on plain: %v %v", tool, ans, err)
		}
	}
	for _, args := range []string{`{"cluster":"plain"}`, `{"cluster":"plain","subject":"s"}`, `{"cluster":"plain","connector":"c"}`} {
		for _, tool := range []string{"schemas", "connectors"} {
			if ans, err := b.try(tool, args); err != nil || ans["state"] != "none" {
				t.Errorf("%s %s: %v %v", tool, args, ans, err)
			}
		}
	}
	if ans := b.run("schemas", `{"cluster":"plain","topic":"orders"}`); !strings.Contains(field(ans, "problem"), "Schema Registry") {
		t.Errorf("registry words: %v", ans)
	}
	if ans := b.run("connectors", `{"cluster":"plain"}`); !strings.Contains(field(ans, "problem"), "Kafka Connect") {
		t.Errorf("connect words: %v", ans)
	}

	// Declared, and not answering: the address refuses.
	down := newBench(t, `clusters:
  - id: demo
    sim: small
    schema_registry: {urls: ['http://127.0.0.1:1']}
    connect: [{name: main, urls: ['http://127.0.0.1:1']}]
`)
	down.collect(4)
	for tool, args := range map[string]string{
		"schemas":       `{"cluster":"demo","topic":"orders"}`,
		"compatibility": `{"cluster":"demo","subject":"orders-value","schema":"\"string\""}`,
		"connectors":    `{"cluster":"demo"}`,
	} {
		ans, err := down.try(tool, args)
		if err != nil || ans["state"] != "unreachable" || !strings.Contains(field(ans, "problem"), "does not answer") {
			t.Errorf("%s with nothing listening: %v %v", tool, ans, err)
		}
	}
	// And one that Koncierge could not even start (a CA file that is not there).
	broken := newBench(t, `clusters:
  - id: demo
    sim: small
    schema_registry: {urls: ['https://registry:8081'], tls: {ca_file: /nope/ca.pem}}
    connect: [{name: main, urls: ['https://connect:8083'], tls: {ca_file: /nope/ca.pem}}]
`)
	broken.collect(4)
	for tool, args := range map[string]string{"schemas": `{"cluster":"demo"}`, "connectors": `{"cluster":"demo"}`, "connectors detail": `{"cluster":"demo","connector":"x","connect":"main"}`} {
		ans, err := broken.try(strings.Fields(tool)[0], args)
		if err != nil || (ans["state"] != "error" && ans["state"] != "unreachable") || !strings.Contains(field(ans, "problem"), "not started") {
			t.Errorf("%s with a CA that is not there: %v %v", tool, ans, err)
		}
	}
}

// A cluster the person has no role on answers as one that does not exist, and a reader reads the registry,
// tests a schema and reads Connect.
func TestTheEcosystemToolsKeepTheRolesOfThePerson(t *testing.T) {
	b := newBench(t, `clusters:
  - {id: a, sim: small, schema_registry: {sim: true}, connect: [{name: main, sim: true}]}
  - {id: b, sim: small, schema_registry: {sim: true}, connect: [{name: main, sim: true}]}
  - {id: c, sim: small, schema_registry: {sim: true}, connect: [{name: main, sim: true}]}
`)
	b.collect(4)
	alice := auth.User{Name: "alice", Clusters: map[string]auth.Role{"a": auth.RoleOperator, "b": auth.RoleReader, "c": auth.RoleNone}}
	ctx := context.Background()
	run := func(tool, args string) (string, error) {
		out, err := b.cat.Run(ctx, b.env(alice), tool, json.RawMessage(args))
		return string(out), err
	}
	tools := map[string]string{
		"schemas":       `{"cluster":"%s","topic":"orders"}`,
		"compatibility": `{"cluster":"%s","subject":"orders-value","schema":"\"string\""}`,
		"connectors":    `{"cluster":"%s"}`,
	}
	for tool, args := range tools {
		_, zzz := run(tool, fmt.Sprintf(args, "zzz"))
		if zzz == nil || !strings.Contains(zzz.Error(), "unknown cluster") {
			t.Fatalf("%s on a cluster that does not exist: %v", tool, zzz)
		}
		// The cluster where the person has no role: the same error, not a hint that it is there.
		if out, err := run(tool, fmt.Sprintf(args, "c")); err == nil || err.Error() != zzz.Error() || out != "" {
			t.Errorf("%s on c: %q %v", tool, out, err)
		}
		for _, id := range []string{"a", "b"} {
			if out, err := run(tool, fmt.Sprintf(args, id)); err != nil || !strings.Contains(out, `"cluster":"`+id+`"`) {
				t.Errorf("%s on %s: %s %v", tool, id, out, err)
			}
		}
	}
	// Left out, the cluster is a choice among those the person sees: c is not one of them.
	for tool, args := range map[string]string{"schemas": `{"topic":"orders"}`, "compatibility": `{"subject":"orders-value","schema":"\"string\""}`, "connectors": `{}`} {
		if _, err := run(tool, args); err == nil || !strings.Contains(err.Error(), "one of: a, b") {
			t.Errorf("%s without a cluster: %v", tool, err)
		}
	}
}

// The comments on the alerts go out to channels: they are offered the tools that read the state of the cluster,
// not the schemas nor the connectors (the alert holds the start of the trace of a connector that failed).
func TestTheEcosystemToolsAreNotOfferedToAlertComments(t *testing.T) {
	cat := New(nil)
	offered := map[string]bool{}
	for _, tool := range cat.reading {
		offered[tool.Name] = true
	}
	for _, name := range []string{"schemas", "compatibility", "connectors"} {
		if cat.by[name] == nil || offered[name] {
			t.Errorf("%s: in the catalogue %v, offered to the comments %v", name, cat.by[name] != nil, offered[name])
		}
	}
}

// consulted gives what the model was told by the tools, in the order of the requests: the messages of role tool.
func consulted(fake *fakeLLM) []string {
	fake.mu.Lock()
	defer fake.mu.Unlock()
	var out []string
	last := fake.requests[len(fake.requests)-1]
	for _, m := range last["messages"].([]any) {
		if msg := m.(map[string]any); msg["role"] == "tool" {
			out = append(out, msg["content"].(string))
		}
	}
	return out
}

// toolsDone counts the messages of role tool in a conversation.
func toolsDone(msgs []map[string]any) int {
	n := 0
	for _, m := range msgs {
		if m["role"] == "tool" {
			n++
		}
	}
	return n
}

// nothingRan says that the conversations changed nothing: no action in the audit trail, only calls of tools,
// no plan kept.
func (b *bench) nothingRan(calls int) {
	b.t.Helper()
	entries, err := b.st.Audits(context.Background(), 200, 0)
	if err != nil {
		b.t.Fatal(err)
	}
	tools := 0
	for _, e := range entries {
		if e.Action != "assistant.tool" {
			b.t.Errorf("the audit trail holds %s on %s: something ran", e.Action, e.Target)
		}
		tools++
	}
	if tools != calls {
		b.t.Errorf("%d calls in the audit trail, want %d", tools, calls)
	}
	if n := len(b.cat.plans.plans); n != 0 {
		b.t.Errorf("%d plans kept", n)
	}
}

// The two questions of the criterion: "which schema for orders?" and "why does the connector audit-sink
// fail?" go through the tools that read, and nothing is executed.
func TestTheQuestionsOnSchemasAndConnectorsGoThroughTheReadTools(t *testing.T) {
	b := ecoBench(t)
	fake := &fakeLLM{}
	fake.script = func(msgs []map[string]any) (int, string) {
		question := ""
		for _, m := range msgs {
			if m["role"] == "user" {
				question = m["content"].(string)
			}
		}
		done := toolsDone(msgs)
		switch {
		case strings.Contains(question, "schéma"):
			switch done {
			case 0:
				return 200, callTool("c1", "schemas", `{"cluster":"demo","topic":"orders"}`)
			case 1:
				return 200, callTool("c2", "schemas", `{"cluster":"demo","subject":"orders-value"}`)
			}
			return 200, say("orders is written with [orders-value](/c/demo/schemas?subject=orders-value&v=2), version 2.")
		default:
			switch done {
			case 0:
				return 200, callTool("c1", "connectors", `{"cluster":"demo","connector":"audit-sink"}`)
			case 1:
				return 200, callTool("c2", "guide", `{"query":"connector_failed"}`)
			}
			return 200, say("The task 1 of [audit-sink](/c/demo/connect/main/audit-sink) fails on a schema the registry does not have.")
		}
	}
	srv := b.chatServer(fake.serve(t))
	chat := func(question string) chatAnswer {
		t.Helper()
		body, _ := json.Marshal(map[string]any{"messages": []map[string]string{{"role": "user", "content": question}}, "page": "/c/demo", "tz": "UTC", "lang": "fr"})
		code, ans, raw := ask(t, srv, string(body))
		if code != 200 {
			t.Fatalf("%s: %d %s", question, code, raw)
		}
		return ans
	}

	ans := chat("Quel schéma pour orders ?")
	if len(ans.Steps) != 2 || ans.Steps[0].Tool != "schemas" || ans.Steps[1].Tool != "schemas" || !ans.Steps[0].OK || !ans.Steps[1].OK || ans.Rounds != 3 ||
		!strings.Contains(ans.Reply, "orders-value") {
		t.Fatalf("schema question: %+v", ans)
	}
	told := consulted(fake)
	if len(told) != 2 || !strings.Contains(told[0], `"subject":"orders-value"`) || !strings.Contains(told[1], `"schema":"{`) || !strings.Contains(told[1], "currency") {
		t.Errorf("what the model was told: %v", told)
	}
	// The tools offered are all the catalogue's, none that executes: the model had no way to.
	for _, req := range fake.requests {
		for _, name := range toolNames(req) {
			if strings.Contains(name, "execute") || strings.Contains(name, "register") || (strings.Contains(name, "restart") && name != "restart_ready") { // restart_ready reads a verdict (v33, F3a), it restarts nothing
				t.Errorf("offered %s", name)
			}
		}
	}
	b.nothingRan(2)

	fake.requests = nil
	ans = chat("Pourquoi le connecteur audit-sink est en échec ?")
	if len(ans.Steps) != 2 || ans.Steps[0].Tool != "connectors" || ans.Steps[1].Tool != "guide" || !ans.Steps[0].OK || !strings.Contains(ans.Reply, "audit-sink") {
		t.Fatalf("connector question: %+v", ans)
	}
	told = consulted(fake)
	if len(told) != 2 || !strings.Contains(told[0], "Tolerance exceeded") || !strings.Contains(told[0], "Schema 7 not found") || !strings.Contains(told[1], "Deserialization") {
		t.Errorf("what the model was told: %v", told)
	}
	b.nothingRan(4)

	// The connector is as it was: its task still failed, the registry still has its versions.
	var detail struct{ Tasks []struct{ State string } }
	b.apiGet("/clusters/demo/connect/main/audit-sink", &detail)
	if len(detail.Tasks) != 2 || detail.Tasks[1].State != "FAILED" {
		t.Errorf("audit-sink after: %+v", detail)
	}
	var subject struct{ Versions []int }
	b.apiGet("/clusters/demo/schemas/orders-value", &subject)
	if fmt.Sprint(subject.Versions) != "[1 2]" {
		t.Errorf("orders-value after: %v", subject.Versions)
	}
}

// callTools is the answer of a model that calls several tools in one round.
func callTools(calls ...[2]string) string {
	var tcs []any
	for i, c := range calls {
		tcs = append(tcs, map[string]any{"id": fmt.Sprintf("c%d", i+1), "type": "function", "function": map[string]any{"name": c[0], "arguments": c[1]}})
	}
	b, _ := json.Marshal(map[string]any{"choices": []any{map[string]any{"message": map[string]any{"role": "assistant", "content": "", "tool_calls": tcs}}},
		"usage": map[string]int{"prompt_tokens": 100, "completion_tokens": 10}})
	return string(b)
}

// ecoSecrets are what Connect holds in the configuration of the connectors of Demo and must never reach the model.
var ecoSecrets = []string{
	connectfake.Secret, "AKIA-demo-secret-access-key", "${file:/etc/connect/secrets/warehouse.properties:password}",
	"wh.shop.internal:5432/warehouse", "es.shop.internal:9200", "shop-clickstream", "io.confluent.connect.s3.storage.S3Storage",
}

// What goes to the endpoint of the model holds no secret of Connect and no content of a message, whatever the
// tools are asked: the password of a connector, the key of a bucket, the values of the messages of a topic are
// in Connect and in Kafka, and the model is told none of them, even when a failure repeats the password in its trace.
func TestNoSecretNorMessageGoesToTheModel(t *testing.T) {
	secret := connectfake.Secret
	f := connectfake.Demo()
	// The source fails, and its failures repeat the password: in the trace of its task, and in its own.
	f.FailTask("orders-source", 0, "org.postgresql.util.PSQLException: FATAL: password authentication failed for user \"connect\" (password="+secret+")\nCaused by: java.io.IOException: jdbc:postgresql://connect:"+secret+"@db.shop.internal:5432/shop")
	f.FailConnector("orders-source", "could not start with "+secret)
	connectSrv := httptest.NewServer(f)
	t.Cleanup(connectSrv.Close)

	b := newBench(t, fmt.Sprintf("clusters:\n  - {id: demo, sim: small, schema_registry: {sim: true}, connect: [{name: main, urls: ['%s']}]}\n", connectSrv.URL))
	b.collect(4)

	// The search is not empty. The secrets are in Connect: asked for its configuration directly, it gives them.
	resp, err := http.Get(connectSrv.URL + "/connectors/orders-source/config")
	if err != nil {
		t.Fatal(err)
	}
	raw, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if !strings.Contains(string(raw), secret) {
		t.Fatalf("Connect does not hold the password: %s", raw)
	}
	resp, _ = http.Get(connectSrv.URL + "/connectors/clickstream-archive/config")
	raw, _ = io.ReadAll(resp.Body)
	resp.Body.Close()
	if !strings.Contains(string(raw), "AKIA-demo-secret-access-key") {
		t.Fatalf("Connect does not hold the key of the bucket: %s", raw)
	}
	// Koncierge's own route masks them, on the screens.
	var screen struct{ Config map[string]string }
	b.apiGet("/clusters/demo/connect/main/orders-source", &screen)
	if screen.Config["connection.password"] != "********" {
		t.Fatalf("the screen shows %q", screen.Config["connection.password"])
	}

	// The messages of two topics, read as the person could: their keys and values are the needles.
	var needles []string
	var page struct {
		Items []struct {
			Key, Value struct{ Text string }
		}
	}
	b.apiGet("/clusters/demo/topics/orders/messages?partition=2&offset=100&limit=10", &page)
	if len(page.Items) != 10 {
		t.Fatalf("%d messages of orders", len(page.Items))
	}
	for _, m := range page.Items {
		var body map[string]any
		if err := json.Unmarshal([]byte(m.Value.Text), &body); err != nil || body["id"] == nil {
			t.Fatalf("a message of orders: %q %v", m.Value.Text, err)
		}
		needles = append(needles, m.Key.Text, field(body, "id"))
	}
	page.Items = nil
	b.apiGet("/clusters/demo/topics/legacy-events/messages?partition=0&limit=5", &page)
	for _, m := range page.Items {
		needles = append(needles, m.Value.Text)
	}
	if len(needles) != 21 || slices.Contains(needles, "") {
		t.Fatalf("needles: %v", needles)
	}

	// A model that asks everything the new tools give, and what could show a message or a secret around them.
	fake := &fakeLLM{}
	fake.script = func(msgs []map[string]any) (int, string) {
		if toolsDone(msgs) > 0 {
			return 200, say("Done.")
		}
		return 200, callTools(
			[2]string{"schemas", `{"cluster":"demo","topic":"orders"}`},
			[2]string{"schemas", `{"cluster":"demo"}`},
			[2]string{"schemas", `{"cluster":"demo","subject":"orders-value","version":1}`},
			[2]string{"schemas", `{"cluster":"demo","subject":"payments-value"}`},
			[2]string{"compatibility", `{"cluster":"demo","subject":"orders-value","schema":` + jsonString(orderIncompatible) + `}`},
			[2]string{"connectors", `{"cluster":"demo"}`},
			[2]string{"connectors", `{"cluster":"demo","connector":"orders-source"}`},
			[2]string{"connectors", `{"cluster":"demo","connector":"warehouse-sink"}`},
			[2]string{"connectors", `{"cluster":"demo","connector":"clickstream-archive"}`},
			[2]string{"connectors", `{"cluster":"demo","connector":"audit-sink"}`},
			[2]string{"topic_detail", `{"cluster":"demo","topic":"orders"}`},
			[2]string{"list_groups", `{"cluster":"demo"}`},
			[2]string{"cluster_status", `{"cluster":"demo"}`},
			[2]string{"events", `{"cluster":"demo"}`},
			[2]string{"guide", `{"query":"connect"}`},
		)
	}
	srv := b.chatServer(fake.serve(t))
	code, ans, rawAns := ask(t, srv, `{"messages":[{"role":"user","content":"Tell me everything about the schemas and the connectors"}],"page":"/c/demo","tz":"UTC","lang":"en"}`)
	if code != 200 || len(ans.Steps) != 15 {
		t.Fatalf("chat: %d %s", code, rawAns)
	}
	for _, s := range ans.Steps {
		if !s.OK {
			t.Errorf("%s %s failed: %s", s.Tool, s.Args, s.Error)
		}
	}

	// Everything that went to the endpoint, as the endpoint received it.
	var sent strings.Builder
	fake.mu.Lock()
	for _, req := range fake.requests {
		enc := json.NewEncoder(&sent)
		enc.SetEscapeHTML(false)
		enc.Encode(req)
	}
	fake.mu.Unlock()
	body := sent.String()
	for _, want := range []string{"orders-value", "currency", "Tolerance exceeded", "Schema 7 not found", "password=********", "warehouse-sink", `\"state\":\"PAUSED\"`} {
		if !strings.Contains(body, want) {
			t.Errorf("what was sent does not hold %q: the search proves nothing", want)
		}
	}
	for _, sec := range ecoSecrets {
		if strings.Contains(body, sec) {
			t.Errorf("the endpoint of the model received %q", sec)
		}
	}
	for _, needle := range needles {
		if strings.Contains(body, needle) {
			t.Errorf("the endpoint of the model received %q, from a message", needle)
		}
	}
	// Nor does the journal of the assistant: its calls are there, with their arguments and no answer.
	entries, _ := b.st.Audits(context.Background(), 200, 0)
	trail, _ := json.Marshal(entries)
	if !strings.Contains(string(trail), "assistant.tool") {
		t.Fatal("no call in the audit trail: the search proves nothing")
	}
	for _, sec := range ecoSecrets {
		if strings.Contains(string(trail), sec) {
			t.Errorf("the audit trail holds %q", sec)
		}
	}
	for _, needle := range needles {
		if strings.Contains(string(trail), needle) {
			t.Errorf("the audit trail holds %q, from a message", needle)
		}
	}
}

// jsonString writes a string as JSON.
func jsonString(s string) string {
	b, _ := json.Marshal(s)
	return string(b)
}

// The MCP server offers the tools of the registry and of Connect, answers them with absolute links, tells
// a cluster that has neither, keeps a long schema out of the audit trail, and gives no secret.
func TestTheEcosystemToolsAreServedByMCP(t *testing.T) {
	b := ecoBench(t)
	srv := b.mcpServer(true)
	v := map[string]string{"MCP-Protocol-Version": "2025-06-18"}
	call := func(tool, args string) (rpcAnswer, string) {
		t.Helper()
		_, body := post(t, srv, fmt.Sprintf(`{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":%q,"arguments":%s}}`, tool, args), v)
		a := decode(t, body)
		if len(a.Result.Content) != 1 {
			t.Fatalf("%s: %s", tool, body)
		}
		return a, a.Result.Content[0].Text
	}

	_, body := post(t, srv, `{"jsonrpc":"2.0","id":2,"method":"tools/list"}`, v)
	listed := map[string]map[string]any{}
	for _, tool := range decode(t, body).Result.Tools {
		listed[tool.Name] = tool.InputSchema
	}
	for _, name := range []string{"schemas", "compatibility", "connectors"} {
		if listed[name] == nil || listed[name]["type"] != "object" {
			t.Errorf("tools/list lacks %s: %v", name, listed[name])
		}
	}
	if req, _ := listed["compatibility"]["required"].([]any); fmt.Sprint(req) != "[subject schema]" {
		t.Errorf("compatibility requires %v", req)
	}

	a, text := call("schemas", `{"cluster":"demo","topic":"orders"}`)
	if a.Result.IsError || !strings.Contains(text, `"subject":"orders-value"`) || !strings.Contains(text, `"link":"`+srv.URL+`/c/demo/schemas?subject=orders-value"`) {
		t.Errorf("schemas: %s", text)
	}
	a, text = call("compatibility", `{"cluster":"demo","subject":"orders-value","schema":`+jsonString(orderIncompatible)+`}`)
	if a.Result.IsError || !strings.Contains(text, `"compatible":false`) || !strings.Contains(text, "READER_FIELD_MISSING_DEFAULT_VALUE") {
		t.Errorf("compatibility: %s", text)
	}
	a, text = call("connectors", `{"cluster":"demo","state":"FAILED"}`)
	if a.Result.IsError || !strings.Contains(text, `"name":"audit-sink"`) || strings.Contains(text, "orders-source") || !strings.Contains(text, `"link":`+jsonString(srv.URL+"/c/demo/connect/main/audit-sink")) {
		t.Errorf("connectors: %s", text)
	}
	a, text = call("connectors", `{"cluster":"demo","connector":"audit-sink"}`)
	if a.Result.IsError || !strings.Contains(text, "Schema 7 not found") {
		t.Errorf("connector: %s", text)
	}
	a, text = call("connectors", `{"cluster":"demo","connector":"nope"}`)
	if !a.Result.IsError || !strings.Contains(text, "no connector named nope") {
		t.Errorf("unknown connector: %v %s", a.Result.IsError, text)
	}
	a, text = call("schemas", `{"cluster":"plain"}`)
	if a.Result.IsError || !strings.Contains(text, `"state":"none"`) {
		t.Errorf("a cluster with no registry: %s", text)
	}
	for _, tool := range []string{"schemas", "connectors"} {
		for _, args := range []string{`{"cluster":"demo"}`, `{"cluster":"demo","subject":"orders-value"}`, `{"cluster":"demo","connector":"orders-source"}`} {
			if _, text := call(tool, args); strings.Contains(text, connectfake.Secret) || strings.Contains(text, "AKIA") {
				t.Errorf("%s %s gives a secret: %s", tool, args, text)
			}
		}
	}

	// A long candidate schema goes to the registry whole, and to the audit trail cut.
	long := orderCompatible[:len(orderCompatible)-2] + `,"doc":"` + strings.Repeat("a long text ", 400) + `"}`
	if a, text = call("compatibility", `{"cluster":"demo","subject":"orders-value","schema":`+jsonString(long)+`}`); a.Result.IsError {
		t.Errorf("a long schema: %s", text)
	}
	entries, _ := b.st.Audits(context.Background(), 100, 0)
	var logged int
	for _, e := range entries {
		if e.Action == "assistant.tool" && strings.HasSuffix(e.Target, "/compatibility") {
			logged++
			if n := len(e.Details); n > 2000 || !strings.Contains(string(e.Details), "…") && strings.Contains(string(e.Details), "a long text") {
				t.Errorf("the audit trail keeps %d bytes of a call: %.300s", n, e.Details)
			}
		}
	}
	if logged != 2 {
		t.Errorf("%d calls of compatibility in the audit trail", logged)
	}
}

// The events tool tells which keys of a connector changed, never their values, and gives no whole trace.
func TestTheEventsToolHidesTheValuesOfAConnectorHistory(t *testing.T) {
	b := ecoBench(t)
	c, _ := b.reg.Get("demo")
	ctx := context.Background()
	if _, err := c.History().RecordEvent(ctx, "connector.config_changed", "info", "main/a", 0, map[string]any{
		"connect": "main", "connector": "a", "by": "outside",
		"changed": []map[string]any{{"key": "tasks.max", "before": "1", "after": "7000"}},
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := c.History().RecordEvent(ctx, "connector.failed", "warn", "main/a", 0, map[string]any{"connector": "a", "trace_full": "whole stack"}); err != nil {
		t.Fatal(err)
	}
	out, err := b.cat.Run(ctx, b.env(operator), "events", json.RawMessage(`{"cluster":"demo","types":["connector.config_changed","connector.failed"]}`))
	if err != nil {
		t.Fatal(err)
	}
	s := string(out)
	if !strings.Contains(s, "tasks.max") {
		t.Errorf("the key is not named: %s", s)
	}
	for _, leak := range []string{"7000", "whole stack", "trace_full"} {
		if strings.Contains(s, leak) {
			t.Errorf("the events tool leaks %q: %s", leak, s)
		}
	}
}

// The history of a connector: who did what and how it ended, the names of the keys that changed and never their values, the start of a
// trace and never the whole one, the entry of the audit trail for an operator.
func TestTheConnectorHistoryToolTellsWhoAndNeverTheValues(t *testing.T) {
	b := ecoBench(t)
	c, _ := b.reg.Get("demo")
	ctx := context.Background()
	if err := b.st.Audit(ctx, "anne", "action.connector.restart", "demo/main/orders-source", nil); err != nil {
		t.Fatal(err)
	}
	audits, _ := b.st.AuditsOf(ctx, "demo/main/orders-source", 1, 0)
	now := b.clk.Now().UnixMilli()
	rec := func(typ string, d map[string]any) {
		t.Helper()
		d["connect"], d["connector"], d["read_lo"], d["read_hi"] = "main", "orders-source", now-60_000, now-30_000
		if _, err := c.History().RecordEvent(ctx, typ, "info", "main/orders-source", 0, d); err != nil {
			t.Fatal(err)
		}
	}
	rec("connector.failed", map[string]any{"trace": "boom ← cause", "trace_full": "the whole stack, with a message of a customer", "failed_tasks": 1})
	rec("connector.recovered", map[string]any{"by": "koncierge", "actor": "anne", "audit_id": audits[0].ID, "state": "RUNNING"})
	rec("connector.config_changed", map[string]any{"by": "outside", "changed": []map[string]any{{"key": "tasks.max", "before": "1", "after": "9999"}, {"key": "connection.password", "masked": true}}})
	ans, err := b.try("connector_history", `{"cluster":"demo","connector":"orders-source"}`)
	if err != nil {
		t.Fatal(err)
	}
	raw, _ := json.Marshal(ans)
	s := string(raw)
	for _, want := range []string{`"by":"koncierge"`, `"actor":"anne"`, `"audit_id"`, "tasks.max", `"keys_masked":["connection.password"]`, "boom ← cause", `"failures_in_window":1`, `"by":"outside"`} {
		if !strings.Contains(s, want) {
			t.Errorf("the answer lacks %s: %s", want, s)
		}
	}
	for _, leak := range []string{"9999", "whole stack", "customer", "trace_full"} {
		if strings.Contains(s, leak) {
			t.Errorf("the tool tells %q: %s", leak, s)
		}
	}
	// Filtered by kind.
	only, err := b.try("connector_history", `{"cluster":"demo","connector":"orders-source","kinds":["failures"]}`)
	if err != nil || only["events_total"] != 1.0 {
		t.Errorf("kinds: %v %v", only, err)
	}
	// The count is the one of the window asked, not of 7 days: the failure of a minute ago is in a window of a day and in one of 30 seconds
	// it is not, and the window is said.
	day, err := b.try("connector_history", `{"cluster":"demo","connector":"orders-source","since":"-24h","kinds":["restarts"]}`)
	if err != nil || day["failures_in_window"] != 1.0 {
		t.Errorf("a window of a day: %v %v", day["failures_in_window"], err)
	}
	if _, has := day["failures_7d"]; has || day["from"] == nil || day["to"] == nil {
		t.Errorf("the window is not told: %v", day)
	}
	short, err := b.try("connector_history", `{"cluster":"demo","connector":"orders-source","since":"-10s"}`)
	if err != nil || short["failures_in_window"] != 0.0 {
		t.Errorf("a window of 10 seconds: %v %v", short["failures_in_window"], err)
	}
}

// The entry of the audit trail (audit_id) is for an operator: the events tool, which asks the route as the person, gives a
// reader who did it and not the entry, whatever the type that carries it.
func TestTheEventsToolKeepsTheEntryOfTheAuditTrailFromAReader(t *testing.T) {
	b := ecoBench(t)
	c, _ := b.reg.Get("demo")
	ctx := context.Background()
	for _, typ := range []string{"offsets_rewound", "connector.state_changed"} {
		if _, err := c.History().RecordEvent(ctx, typ, "info", "main/a", 0, map[string]any{"by": "koncierge", "actor": "anne", "audit_id": 77, "connector": "a"}); err != nil {
			t.Fatal(typ, err)
		}
	}
	ask := func(u auth.User) string {
		t.Helper()
		out, err := b.cat.Run(ctx, b.env(u), "events", json.RawMessage(`{"cluster":"demo","types":["offsets_rewound","connector.state_changed"]}`))
		if err != nil {
			t.Fatal(err)
		}
		return string(out)
	}
	reader := auth.User{Name: "rita", Role: auth.RoleReader}
	if s := ask(reader); strings.Contains(s, "audit_id") || !strings.Contains(s, `"actor":"anne"`) {
		t.Errorf("a reader: %s", s)
	}
	if s := ask(operator); !strings.Contains(s, `"audit_id":77`) {
		t.Errorf("an operator: %s", s)
	}
}

// The detail of a connector gives the probable causes (code, task and class of exception, never the line of the trace), the offsets of a
// source (positions, from the background reading), the group of a sink by partition, and who drives the connectors.
func TestAConnectorDetailGivesCausesOffsetsAndTheGroupWithoutAnyLine(t *testing.T) {
	f := connectfake.Demo()
	connectSrv := httptest.NewServer(f)
	t.Cleanup(connectSrv.Close)
	b := newBench(t, fmt.Sprintf("clusters:\n  - {id: demo, sim: small, schema_registry: {sim: true}, connect: [{name: main, managed: repository, urls: ['%s']}]}\n", connectSrv.URL))
	b.collect(4)

	ans := b.run("connectors", `{"cluster":"demo","connector":"audit-sink"}`)
	causes, _ := ans["causes"].([]any)
	if len(causes) != 2 || field(causes[0].(map[string]any), "code") != "unreadable_message" || field(causes[0].(map[string]any), "exception") == "" || ans["managed"] != "repository" {
		t.Fatalf("causes: %v managed %v", ans["causes"], ans["managed"])
	}
	for _, c := range causes {
		if _, has := c.(map[string]any)["line"]; has {
			t.Errorf("a line of the trace goes to the model: %v", c)
		}
	}
	raw, _ := json.Marshal(causes)
	if strings.Contains(string(raw), "Schema 7 not found") {
		t.Errorf("the text of a trace is in the causes: %s", raw)
	}
	src := b.run("connectors", `{"cluster":"demo","connector":"orders-source"}`)
	offs, _ := src["offsets"].(map[string]any)
	if offs == nil || len(offs["items"].([]any)) != 1 {
		t.Errorf("offsets of a source: %v", src["offsets"])
	}
	rows := rowsOf(t, b.run("connectors", `{"cluster":"demo","state":"failed"}`), "connectors")
	if len(rows) != 1 || field(rows[0], "cause") != "unreadable_message" {
		t.Errorf("the cause in the list: %v", rows)
	}
}

// The health of Connect, the queue of a sink and the recurrence are told from the last readings, and carry neither a setting nor a message.
func TestTheConnectHealthToolAndTheRecurrenceOfAConnector(t *testing.T) {
	b := ecoBench(t)
	h, err := b.try("connect_health", `{"cluster":"demo"}`)
	if err != nil {
		t.Fatal(err)
	}
	raw, _ := json.Marshal(h)
	for _, want := range []string{`"connect":"main"`, `"workers"`, `"unassigned_tasks"`, `"log_levels_not_put_back"`, `"internal_topics"`, `"normal_wait_minutes"`} {
		if !strings.Contains(string(raw), want) {
			t.Errorf("connect_health lacks %s: %s", want, raw)
		}
	}
	if _, err := b.try("connect_health", `{"cluster":"demo","connect":"nowhere"}`); err == nil {
		t.Error("a Connect cluster that does not exist is not an empty answer")
	}
	d, err := b.try("connectors", `{"cluster":"demo","connector":"orders-source"}`)
	if err != nil {
		t.Fatal(err)
	}
	if _, has := d["dlq"]; has {
		t.Errorf("a source has no queue: %v", d["dlq"])
	}
	r, err := b.try("connector_history", `{"cluster":"demo","connector":"orders-source","recurrence":true}`)
	if err != nil {
		t.Fatal(err)
	}
	rec, _ := r["recurrence"].(map[string]any)
	if rec == nil || rec["weeks"] != 13.0 || rec["note"] == nil {
		t.Errorf("recurrence: %v", r["recurrence"])
	}
	if p, _ := b.try("connector_history", `{"cluster":"demo","connector":"orders-source"}`); p["recurrence"] != nil {
		t.Errorf("recurrence is asked for: %v", p["recurrence"])
	}
}

// No sink of the demonstration names a dead letter queue, so the list of the tool is checked on the JSON of the route for a connector
// that has one: the queue reaches the answer with its topic, its count and its staleness, and a source has none.
func TestTheConnectorsToolKeepsTheQueueOfASink(t *testing.T) {
	const route = `{"total":2,"items":[
		{"connect":"main","name":"shop-sink","type":"sink","health":"RUNNING","dlq":{"topic":"dlq.shop","read":true,"in_24h":7,"stale":true}},
		{"connect":"main","name":"shop-source","type":"source","health":"RUNNING"}]}`
	var r connectList
	if err := json.Unmarshal([]byte(route), &r); err != nil {
		t.Fatal(err)
	}
	raw, err := json.Marshal(fit(map[string]any{}, "connectors", r.Items))
	if err != nil {
		t.Fatal(err)
	}
	var ans map[string]any
	if err := json.Unmarshal(raw, &ans); err != nil {
		t.Fatal(err)
	}
	rows := rowsOf(t, ans, "connectors")
	if len(rows) != 2 {
		t.Fatalf("rows: %v", ans)
	}
	d, _ := rows[0]["dlq"].(map[string]any)
	if d["topic"] != "dlq.shop" || d["in_24h"] != 7.0 || d["stale"] != true || d["read"] != true {
		t.Errorf("the queue of the sink: %v", rows[0])
	}
	if _, has := rows[1]["dlq"]; has {
		t.Errorf("a source has no queue: %v", rows[1])
	}
}

// open_screen connect: in= and health= name a Kafka Connect cluster that the collection knows; the others are refused with the
// known ones, and the lists take neither.
func TestOpenScreenConnectClusters(t *testing.T) {
	b := ecoBench(t)
	for args, want := range map[string]string{
		`{"cluster":"demo","screen":"connect","connect":"main"}`:                                      "/c/demo/connect?in=main",
		`{"cluster":"demo","screen":"connect","connect_health":"main","as":"workers"}`:                "/c/demo/connect?as=workers&health=main",
		`{"cluster":"demo","screen":"connect","connect":"main","connect_health":"main","as":"table"}`: "/c/demo/connect?as=table&health=main&in=main",
	} {
		if out := b.run("open_screen", args); out["link"] != want {
			t.Errorf("%s: %v, want %s", args, out["link"], want)
		}
	}
	for _, arg := range []string{"connect", "connect_health"} {
		_, err := b.cat.Run(context.Background(), b.env(operator), "open_screen", json.RawMessage(`{"cluster":"demo","screen":"connect","`+arg+`":"nope"}`))
		if err == nil || !strings.Contains(err.Error(), `no Kafka Connect named "nope"`) || !strings.Contains(err.Error(), "main") {
			t.Errorf("%s: %v", arg, err)
		}
		for _, screen := range []string{"topics", "groups", "families", "acls", "accounts", "quotas"} {
			_, err := b.cat.Run(context.Background(), b.env(operator), "open_screen", json.RawMessage(`{"cluster":"demo","screen":"`+screen+`","`+arg+`":"main"}`))
			if err == nil || !strings.Contains(err.Error(), arg+" is not an argument of the list "+screen) {
				t.Errorf("%s on %s: %v", arg, screen, err)
			}
		}
	}
}

func TestOpenScreenConnectFilters(t *testing.T) {
	b := ecoBench(t)
	for args, want := range map[string]string{
		`{"cluster":"demo","screen":"connect","q":"jdbc","state":"failed","type":"Sink"}`: "/c/demo/connect?q=jdbc&state=FAILED&type=sink",
		`{"cluster":"demo","screen":"connect","state":"OTHER"}`:                           "/c/demo/connect?state=OTHER",
	} {
		if out := b.run("open_screen", args); out["link"] != want {
			t.Errorf("%s: %v, want %s", args, out["link"], want)
		}
	}
	if out := b.run("open_screen", `{"cluster":"demo","screen":"connect","q":"x"}`); !strings.Contains(fmt.Sprint(out["rows"]), "call connectors with the same filters") {
		t.Errorf("rows: %v", out["rows"])
	}
	for args, msg := range map[string]string{
		`{"cluster":"demo","screen":"connect","state":"Stable"}`:  "state of the screen connect must be one of",
		`{"cluster":"demo","screen":"connect","type":"topic"}`:    "type of the screen connect must be one of",
		`{"cluster":"demo","screen":"groups","state":"RUNNING"}`:  "state must be one of",
		`{"cluster":"demo","screen":"acls","type":"source"}`:      "type must be one of",
		`{"cluster":"demo","screen":"topics","type":"sink"}`:      "type is not a filter of the list topics",
		`{"cluster":"demo","screen":"connect","sort":"size"}`:     "sort of the screen connect must be one of",
		`{"cluster":"demo","screen":"connect","class":"a\nb"}`:    "class must be on one line",
		`{"cluster":"demo","screen":"groups","class":"x"}`:        "class is not a filter of the list groups",
		`{"cluster":"demo","screen":"topics","sort":"lag"}`:       "sort is not a filter of the list topics",
		`{"cluster":"demo","screen":"overview","class":"x"}`:      "class is a filter of the lists",
		`{"cluster":"demo","screen":"overview","state":"FAILED"}`: "state is a filter of the lists",
	} {
		_, err := b.cat.Run(context.Background(), b.env(operator), "open_screen", json.RawMessage(args))
		if err == nil || !strings.Contains(err.Error(), msg) {
			t.Errorf("%s: %v, want %s", args, err, msg)
		}
	}
}

// The flows of a connector are those of its screen: one row by topic, from the collection, with the group of a sink.
func TestConnectorsFlows(t *testing.T) {
	f := connectfake.Demo()
	connectSrv := httptest.NewServer(f)
	t.Cleanup(connectSrv.Close)
	b := newBench(t, fmt.Sprintf("clusters:\n  - {id: demo, sim: small, connect: [{name: main, urls: ['%s']}]}\n", connectSrv.URL))
	b.collect(4)
	for _, name := range []string{"warehouse-sink", "orders-source"} {
		ans := b.run("connectors", `{"cluster":"demo","connector":"`+name+`"}`)
		flows, ok := ans["flows"].([]any)
		if !ok || len(flows) == 0 || len(flows) != int(ans["topics_total"].(float64)) {
			t.Fatalf("%s: flows %v, topics_total %v", name, ans["flows"], ans["topics_total"])
		}
		for _, row := range flows {
			m := row.(map[string]any)
			_, hasSink := m["sink"]
			if m["topic"] == "" || hasSink != (name == "warehouse-sink") {
				t.Errorf("%s: %v", name, m)
			}
			if _, has := m["rate"]; has && m["read"] != true {
				t.Errorf("%s: a rate without series: %v", name, m)
			}
		}
	}
}

// A connector names who reads its topics, five at most by topic, the one of the sink kept; a source says what nobody reads.
func TestConnectorToolNamesTheOtherReaders(t *testing.T) {
	f := connectfake.Demo()
	f.Add(connectfake.Spec{Name: "lag-sink", Type: "sink", Topics: []string{"orders"}, Config: map[string]string{"connector.class": "X", "topics": "orders"}})
	connectSrv := httptest.NewServer(f)
	t.Cleanup(connectSrv.Close)
	b := newBench(t, fmt.Sprintf("clusters:\n  - {id: demo, sim: small, connect: [{name: main, urls: ['%s']}]}\n", connectSrv.URL))
	b.collect(4)
	ans := b.run("connectors", `{"cluster":"demo","connector":"lag-sink"}`)
	flow := ans["flows"].([]any)[0].(map[string]any)
	readers, _ := flow["readers"].([]any)
	if len(readers) == 0 || len(readers) > 5 || readers[0].(map[string]any)["group"] == nil || flow["readers_total"] == nil {
		t.Errorf("readers: %v", flow)
	}
	others, _ := ans["others"].(map[string]any)
	if others == nil || others["total"] == float64(0) {
		t.Errorf("others: %v", ans["others"])
	}
	if ans["first_loss"] == nil {
		t.Errorf("a sink whose group was never read says why it has no date: %v", ans)
	}

	// Seven readers, its own the last: five are kept, its own among them.
	var rows []any
	for i := range 7 {
		rows = append(rows, map[string]any{"group": fmt.Sprint("g", i), "lag": float64(i), "catchup": map[string]any{}})
	}
	rows[6].(map[string]any)["own"] = true
	got := fiveReaders(rows)
	if len(got) != 5 || got[4]["group"] != "g6" || got[0]["group"] != "g0" || got[0]["catchup"] != nil || got[0]["lag"] != float64(0) {
		t.Errorf("five: %v", got)
	}
}

// The connectors tool says since when a connector has been failed, what is at its other end, the setting of its cause and the totals,
// and never turns what is not dated into 0.
func TestConnectorsToolSaysSinceWhen(t *testing.T) {
	f := connectfake.Demo()
	connectSrv := httptest.NewServer(f)
	t.Cleanup(connectSrv.Close)
	b := newBench(t, fmt.Sprintf("clusters:\n  - {id: demo, sim: small, connect: [{name: main, urls: ['%s']}]}\n", connectSrv.URL))
	b.collect(4)

	list := b.run("connectors", `{"cluster":"demo","state":"failed"}`)
	totals, _ := list["totals"].(map[string]any)
	if totals == nil || totals["connectors"].(float64) <= 1 {
		t.Fatalf("totals count every connector, whatever the filter: %v", list["totals"])
	}
	failed, _ := totals["failed"].(map[string]any)
	row := rowsOf(t, list, "connectors")[0]
	out, _ := row["outside"].(map[string]any)
	if out == nil || out["system"] == nil {
		t.Errorf("outside: %v", row)
	}
	for _, m := range []map[string]any{row, failed} {
		key := "failed_since"
		if _, has := m["n"]; has {
			key = "since"
		}
		if s, _ := m[key].(string); !strings.Contains(s, "T") {
			t.Errorf("%s is not a date: %v", key, m)
		}
	}
	one := b.run("connectors", fmt.Sprintf(`{"cluster":"demo","connector":"%v"}`, row["name"]))
	if s, _ := one["failed_since"].(string); s != row["failed_since"] || one["outside"] == nil {
		t.Errorf("detail: %v", one)
	}
	for _, m := range []map[string]any{row, one} {
		if v, has := m["behind_ms"]; has && v == nil {
			t.Errorf("behind_ms null: %v", m)
		}
	}
	src := b.run("connectors", `{"cluster":"demo","connector":"orders-source"}`)
	if _, has := src["behind_ms"]; has {
		t.Errorf("a source has no age: %v", src["behind_ms"])
	}
	if _, has := src["failed_since"]; has && src["health"] != "FAILED" {
		t.Errorf("not failed: %v", src["failed_since"])
	}
}
