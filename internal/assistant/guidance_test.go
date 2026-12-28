package assistant

import (
	"context"
	"encoding/json"
	"net/url"
	"os"
	"strings"
	"testing"
)

func TestOpenScreen(t *testing.T) {
	b := newBench(t, "clusters:\n  - id: demo\n    sim: small\n")
	b.collect(4)
	var m struct {
		Racks []struct {
			Name     string
			Machines []struct{ Name string }
		}
	}
	b.apiGet("/clusters/demo/map", &m)
	rack, machine := m.Racks[0].Name, m.Racks[0].Machines[0].Name

	for args, want := range map[string]string{
		`{"screen":"clusters"}`:                                                    "/",
		`{"screen":"overview"}`:                                                    "/c/demo",
		`{"screen":"spread"}`:                                                      "/c/demo/spread",
		`{"screen":"overview","map":"spread","layer":"disk"}`:                      "/c/demo/spread",
		`{"screen":"overview","problem":"no_reader","highlight":"map"}`:            "/c/demo?focus=no_reader&hl=map",
		`{"screen":"overview","by":"disk","as":"time","unit":"msgs"}`:              "/c/demo?as=time&by=disk&unit=msgs",
		`{"screen":"overview","by":"flow","lu":"broker:1"}`:                        "/c/demo?lu=broker%3A1",
		`{"screen":"overview","map":"flow"}`:                                       "/c/demo?by=exchanges",
		`{"screen":"overview","map":"evolution","layer":"disk"}`:                   "/c/demo?as=time&by=disk",
		`{"screen":"overview","map":"table","layer":"flow"}`:                       "/c/demo?as=table",
		`{"screen":"rack","rack":"` + rack + `","by":"leaders","lu":"topic:t"}`:    "/c/demo/rack/" + rack + "?by=leaders&lu=topic%3At",
		`{"screen":"machine","machine":"` + machine + `","lu":"broker:1"}`:         "/c/demo/m/" + machine + "?lu=broker%3A1",
		`{"screen":"topic","topic":"clickstream","tab":"curves","partition":3}`:    "/c/demo/t/clickstream?partition=3&tab=activity&view=curves",
		`{"screen":"group","group":"clickstream-agg","view":"time"}`:               "/c/demo/g/clickstream-agg?view=time",
		`{"screen":"group","group":"clickstream-agg","topic":"clickstream"}`:       "/c/demo/g/clickstream-agg/t/clickstream",
		`{"screen":"broker","broker":2,"highlight":"disks"}`:                       "/c/demo/b/2?hl=disks",
		`{"screen":"broker","broker":2,"highlight":"curves"}`:                      "/c/demo/b/2?hl=curves&tab=health&view=curves",
		`{"screen":"broker","broker":2,"tab":"replicas","view":"rank"}`:            "/c/demo/b/2?tab=replicas&view=rank",
		`{"screen":"broker","broker":2,"tab":"health"}`:                            "/c/demo/b/2?tab=health",
		`{"screen":"broker","broker":2,"tab":"health","view":"repl"}`:              "/c/demo/b/2?tab=health&view=repl",
		`{"screen":"broker","broker":2,"tab":"config","view":"all"}`:               "/c/demo/b/2?tab=config&view=all",
		`{"screen":"rack","rack":"` + rack + `"}`:                                  "/c/demo/rack/" + rack,
		`{"screen":"machine","machine":"` + machine + `"}`:                         "/c/demo/m/" + machine,
		`{"screen":"rack","rack":"` + rack + `","pane":"activity"}`:                "/c/demo/rack/" + rack + "?pane=activity",
		`{"screen":"machine","machine":"` + machine + `","pane":"health"}`:         "/c/demo/m/" + machine + "?pane=health",
		`{"screen":"flow","group":"billing","physical":true}`:                      "/c/demo/flow?group=billing&view=physical",
		`{"screen":"flow","topic":"orders","members":true}`:                        "/c/demo/flow?members=1&topic=orders",
		`{"screen":"flow","as":"table"}`:                                           "/c/demo/flow?as=table",
		`{"screen":"flow","view":"path"}`:                                          "/c/demo/flow?view=path",
		`{"screen":"flow","view":"path","broker":"2"}`:                             "/c/demo/flow?broker=2&lu=broker%3A2&view=path",
		`{"screen":"flow","view":"path","member":"billing/m-1"}`:                   "/c/demo/flow?member=billing%2Fm-1&view=path",
		`{"screen":"topic","topic":"orders","highlight":"flow"}`:                   "/c/demo/t/orders?hl=flow&tab=consumers",
		`{"screen":"group","group":"billing","topic":"orders","highlight":"flow"}`: "/c/demo/g/billing/t/orders?hl=flow&sub=flow&view=topics",
		// The closest zoom: billing reads orders only, clickstream-agg alone
		// reads clickstream.
		`{"screen":"group","group":"billing","highlight":"flow"}`:                "/c/demo/g/billing/t/orders?hl=flow&sub=flow&view=topics",
		`{"screen":"group","group":"billing","view":"flow"}`:                     "/c/demo/g/billing?view=flow",
		`{"screen":"topic","topic":"clickstream","highlight":"flow"}`:            "/c/demo/g/clickstream-agg/t/clickstream?hl=flow&sub=flow&view=topics",
		`{"screen":"topic","topic":"clickstream","tab":"consumers"}`:             "/c/demo/t/clickstream?tab=consumers",
		`{"screen":"group","group":"billing","view":"messages"}`:                 "/c/demo/g/billing?view=messages",
		`{"screen":"group","group":"billing","view":"members","sub":"machines"}`: "/c/demo/g/billing?sub=machines&view=members",
		`{"screen":"group","group":"billing","view":"topics","sub":"retention"}`: "/c/demo/g/billing?sub=retention&view=topics",
		`{"screen":"group","group":"billing","view":"activity","sub":"curves"}`:  "/c/demo/g/billing?sub=curves&view=topics",
		`{"screen":"group","group":"billing","view":"topics","sub":"curves"}`:    "/c/demo/g/billing?sub=curves&view=topics",
		`{"screen":"group","group":"billing","view":"topics","sub":"heatmap"}`:   "/c/demo/g/billing?sub=heatmap&view=topics",
		`{"screen":"group","group":"billing","view":"members","sub":"balance"}`:  "/c/demo/g/billing?sub=balance&view=members",
		`{"screen":"group","group":"billing","sub":"heatmap"}`:                   "/c/demo/g/billing?sub=heatmap&view=topics",
		`{"screen":"group","group":"billing","view":"activity","sub":"heatmap"}`: "/c/demo/g/billing?sub=heatmap&view=topics",
		`{"screen":"group","group":"billing","sub":"balance"}`:                   "/c/demo/g/billing?sub=balance&view=members",
		`{"screen":"group","group":"billing","view":"access"}`:                   "/c/demo/g/billing?view=access",
		// The values of before the tabs: those the page reads as an alias stay, the others give the v34 address of their content.
		`{"screen":"group","group":"billing","view":"time"}`:       "/c/demo/g/billing?view=time",
		`{"screen":"group","group":"billing","view":"history"}`:    "/c/demo/g/billing?sub=curves&view=topics",
		`{"screen":"group","group":"billing","view":"retention"}`:  "/c/demo/g/billing?sub=retention&view=topics",
		`{"screen":"group","group":"billing","view":"rebalances"}`: "/c/demo/g/billing?view=activity",
		// A topic named with a group: their reading.
		`{"screen":"topic","topic":"orders","group":"analytics","highlight":"flow"}`: "/c/demo/g/analytics/t/orders?hl=flow&sub=flow&view=topics",
		`{"screen":"topic","topic":"orders","group":"analytics"}`:                    "/c/demo/g/analytics/t/orders",
		`{"screen":"versions"}`: "/c/demo/versions",
		`{"screen":"events"}`:   "/c/demo/events",
		`{"screen":"moves"}`:    "/c/demo/moves",
		// The screens of a cluster without an object, then those outside any cluster.
		`{"screen":"compare"}`:                                    "/c/demo/compare",
		`{"screen":"messages"}`:                                   "/c/demo/messages",
		`{"screen":"messages","topic":"orders"}`:                  "/c/demo/messages?topic=orders",
		`{"screen":"messages","topic":"orders","mode":"read"}`:    "/c/demo/messages?topic=orders",
		`{"screen":"messages","topic":"orders","mode":"produce"}`: "/c/demo/messages?mode=produce&topic=orders",
		`{"screen":"messages","topic":"orders","view":"json"}`:    "/c/demo/messages?topic=orders&view=json",
		`{"screen":"schemas"}`:                                    "/c/demo/schemas",
		`{"screen":"schemas","as":"table"}`:                       "/c/demo/schemas?as=table",
		`{"screen":"streams"}`:                                    "/c/demo/streams",
		`{"screen":"connect"}`:                                    "/c/demo/connect",
		`{"screen":"connect","as":"workers"}`:                     "/c/demo/connect?as=workers",
		`{"screen":"connect","as":"table"}`:                       "/c/demo/connect?as=table",
		`{"screen":"operations"}`:                                 "/c/demo/operations",
		`{"screen":"replays"}`:                                    "/c/demo/replays",
		`{"screen":"approvals"}`:                                  "/c/demo/approvals",
		`{"screen":"teams"}`:                                      "/c/demo/org?tab=teams",
		`{"screen":"audit"}`:                                      "/audit",
		`{"screen":"settings"}`:                                   "/settings",
		`{"screen":"courriers"}`:                                  "/courriers",
		`{"screen":"health"}`:                                     "/koncierge/health",
		`{"screen":"rights"}`:                                     "/koncierge/rights",
	} {
		out := b.run("open_screen", args)
		if out["link"] != want {
			t.Errorf("%s: %v, want %s", args, out["link"], want)
		}
	}
	// The model cannot open what does not exist, nor invent a zone.
	for args, msg := range map[string]string{
		`{"screen":"topic","topic":"nope"}`:                                  "not_found",
		`{"screen":"connect","as":"tiles"}`:                                  "as of the screen connect must be",
		`{"screen":"group"}`:                                                 "group is required",
		`{"screen":"broker","broker":99}`:                                    "",
		`{"screen":"rack","rack":"` + rack + `","pane":"health"}`:            "pane of the screen rack must be",
		`{"screen":"rack","rack":"nowhere"}`:                                 "no rack",
		`{"screen":"broker","broker":2,"tab":"messages"}`:                    "tab of the screen broker must be",
		`{"screen":"broker","broker":2,"tab":"health","view":"rank"}`:        "view of the tab health of the screen broker must be",
		`{"screen":"broker","broker":2,"view":"now"}`:                        "needs a tab",
		`{"screen":"broker","broker":2,"tab":"config","view":"gaps"}`:        "view of the tab config of the screen broker must be",
		`{"screen":"broker","broker":2,"view":"disk"}`:                       "needs a tab",
		`{"screen":"topic","topic":"orders","tab":"stats"}`:                  "tab must be",
		`{"screen":"broker","broker":1,"highlight":"cpu"}`:                   "highlight on the screen broker",
		`{"screen":"topic","topic":"orders","problem":"x"}`:                  "problem goes with the screen overview",
		`{"screen":"overview","map":"cube"}`:                                 "map must be one of",
		`{"screen":"group","group":"billing","view":"members","sub":"cube"}`: "sub must be one of",
		`{"screen":"overview","layer":"cpu"}`:                                "layer must be one of",
		`{"screen":"topic","topic":"orders","layer":"disk"}`:                 "layer goes with the screen overview",
		`{"screen":"overview","by":"rack"}`:                                  "by of the screen overview must be",
		`{"screen":"overview","as":"list"}`:                                  "as of the screen overview must be",
		`{"screen":"rack","rack":"` + rack + `","by":"exchanges"}`:           "by of the screen rack must be",
		`{"screen":"machine","machine":"` + machine + `","lu":"topic:t"}`:    "lu of the screen machine must be",
		`{"screen":"rack","rack":"` + rack + `","unit":"msgs"}`:              "unit goes with the screen overview",
		`{"screen":"topic","topic":"orders","unit":"msgs"}`:                  "unit goes with the screen overview",
		`{"screen":"messages","topic":"nope"}`:                               "not_found",
		`{"screen":"schemas","view":"history"}`:                              "needs a subject",
		`{"screen":"schemas","as":"list"}`:                                   "must be table",
		`{"screen":"messages","topic":"orders","mode":"tail"}`:               "mode must be one of",
		`{"screen":"messages","mode":"produce"}`:                             "needs a topic",
		`{"screen":"topic","topic":"orders","mode":"read"}`:                  "mode goes with the screen messages",
		`{"screen":"nowhere"}`:                                               "screen must be",
		`{"screen":"stream"}`:                                                "app is required",
		`{"screen":"flow","as":"time"}`:                                      "as must be table",
		`{"screen":"audit","highlight":"map"}`:                               "highlight does not go with the screen audit",
		`{"screen":"settings","problem":"x"}`:                                "problem does not go with the screen settings",
		`{"screen":"health","at":"2026-12-01T10:00:00Z"}`:                    "at does not go with the screen health",
	} {
		_, err := b.cat.Run(context.Background(), b.env(operator), "open_screen", json.RawMessage(args))
		if err == nil || !strings.Contains(err.Error(), msg) {
			t.Errorf("%s: %v, want %q", args, err, msg)
		}
	}
	// The ids of cluster_status are what problem takes.
	status := b.run("cluster_status", `{}`)
	ids := names(status["problems"], "id")
	if len(ids) == 0 {
		t.Fatal("no problem on the demo")
	}
	if out := b.run("open_screen", `{"screen":"overview","problem":"`+ids[0]+`"}`); !strings.Contains(out["link"].(string), "focus="+ids[0]) {
		t.Errorf("problem link: %v", out["link"])
	}
}

// The answer of the panel opens the last screen the model opened.
func TestChatNavigates(t *testing.T) {
	b := newBench(t, "clusters:\n  - id: demo\n    sim: small\n")
	b.collect(4)
	fake := &fakeLLM{}
	fake.script = func(msgs []map[string]any) (int, string) {
		if msgs[len(msgs)-1]["role"] == "tool" {
			return 200, say("Here is broker 2.")
		}
		return 200, callTool("o", "open_screen", `{"screen":"broker","broker":2,"highlight":"disks"}`)
	}
	srv := b.chatServer(fake.serve(t))
	code, ans, raw := ask(t, srv, `{"messages":[{"role":"user","content":"show me the disks of broker 2"}]}`)
	if code != 200 || ans.Navigate != "/c/demo/b/2?hl=disks" {
		t.Errorf("navigate: %d %s", code, raw)
	}
}

// A Kafka Streams application opens on its own page, if it exists.
func TestOpenScreenStream(t *testing.T) {
	b := streams33Bench(t)
	if out := b.run("open_screen", `{"cluster":"demo","screen":"stream","app":"orders-enricher"}`); out["link"] != "/c/demo/streams/orders-enricher" {
		t.Errorf("stream: %v", out["link"])
	}
	for _, v := range []string{"summary", "members", "activity"} {
		if out := b.run("open_screen", `{"cluster":"demo","screen":"stream","app":"orders-enricher","view":"`+v+`"}`); out["link"] != "/c/demo/streams/orders-enricher?view="+v {
			t.Errorf("stream view %s: %v", v, out["link"])
		}
	}
	if _, err := b.cat.Run(context.Background(), b.env(operator), "open_screen", json.RawMessage(`{"cluster":"demo","screen":"stream","app":"orders-enricher","view":"time"}`)); err == nil || !strings.Contains(err.Error(), "view must be one of") {
		t.Errorf("an unknown pane of an application must be refused: %v", err)
	}
	if _, err := b.cat.Run(context.Background(), b.env(operator), "open_screen", json.RawMessage(`{"cluster":"demo","screen":"stream","app":"nobody"}`)); err == nil {
		t.Error("an application that does not exist must be refused")
	}
}

// The screen schemas with a subject: the subject is checked in the collection.
func TestOpenScreenSchemas(t *testing.T) {
	b := newBench(t, ecoYAML)
	b.collect(4)
	for args, want := range map[string]string{
		`{"screen":"schemas","subject":"orders-value"}`:                            "/c/demo/schemas?subject=orders-value",
		`{"screen":"schemas","subject":"orders-value","view":"usage"}`:             "/c/demo/schemas?subject=orders-value&view=full",
		`{"screen":"schemas","subject":"orders-value","view":"diff","as":"table"}`: "/c/demo/schemas?as=table&subject=orders-value&view=diff",
	} {
		if out := b.run("open_screen", `{"cluster":"demo",`+args[1:]); out["link"] != want {
			t.Errorf("%s: %v, want %s", args, out["link"], want)
		}
	}
	if _, err := b.try("open_screen", `{"cluster":"demo","screen":"schemas","subject":"nope-value"}`); err == nil || !strings.Contains(err.Error(), "not_found") {
		t.Errorf("a subject that does not exist must be refused: %v", err)
	}
}

// The parameters of open_screen are declared in one file per domain and merged: the schema the model reads
// is the one of testdata/open_screen_schema.json, byte for byte.
func TestOpenScreenSchemaIsStable(t *testing.T) {
	got, err := json.MarshalIndent(guidanceTool().Params, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	want, err := os.ReadFile("testdata/open_screen_schema.json")
	if err != nil {
		t.Fatal(err)
	}
	if string(got)+"\n" != string(want) {
		t.Errorf("the schema of open_screen changed:\n%s", got)
	}
}

func TestSchemasAddress(t *testing.T) {
	for _, c := range []struct {
		args string
		want string // the query, or a part of the error
		fail bool
	}{
		{`{}`, "", false},
		{`{"as":"table"}`, "as=table", false},
		{`{"subject":"orders-value","view":"history"}`, "view=history", false},
		{`{"subject":"orders-value","view":"version"}`, "view=text", false},
		{`{"subject":"orders-value","view":"text"}`, "view=text", false},
		{`{"subject":"orders-value","view":"full"}`, "view=full", false},
		{`{"subject":"orders-value","view":"diff","as":"table"}`, "as=table&view=diff", false},
		{`{"subject":"orders-value","view":"usage"}`, "view=full", false},
		{`{"view":"history"}`, "needs a subject", true},
		{`{"subject":"orders-value","view":"raw"}`, "must be one of", true},
		{`{"as":"blocks"}`, "must be table", true},
		{`{"as":"map"}`, "must be table", true},
	} {
		var a args
		if err := json.Unmarshal([]byte(c.args), &a); err != nil {
			t.Fatal(err)
		}
		q := url.Values{}
		err := schemasAddress(a, q)
		switch {
		case c.fail && (err == nil || !strings.Contains(err.Error(), c.want)):
			t.Errorf("%s: error %v, want one with %q", c.args, err, c.want)
		case !c.fail && (err != nil || q.Encode() != c.want):
			t.Errorf("%s: %q, %v, want %q", c.args, q.Encode(), err, c.want)
		}
	}
}

func TestTopicAddress(t *testing.T) {
	for _, c := range []struct{ tab, view, wantTab, wantView string }{
		{"placement", "", "partitions", ""},
		{"history", "", "activity", "history"},
		{"curves", "", "activity", "curves"},
		{"schemas", "", "config", "schemas"},
		{"access", "", "config", "access"},
		{"masking", "", "config", "masking"},
		{"history", "changes", "activity", "changes"},
		{"messages", "raw", "messages", "raw"},
		{"consumers", "", "consumers", ""},
		{"config", "", "config", ""},
		{"partitions", "", "partitions", ""},
		{"partitions", "balance", "partitions", "balance"},
		{"partitions", "placement", "partitions", "placement"},
		{"summary", "", "summary", ""},
		{"description", "", "description", ""},
		{"activity", "curves", "activity", "curves"},
	} {
		tab, view, err := topicAddress(c.tab, c.view)
		if err != nil || tab != c.wantTab || view != c.wantView {
			t.Errorf("%s/%s: got %s/%s (%v), want %s/%s", c.tab, c.view, tab, view, err, c.wantTab, c.wantView)
		}
	}
	for _, c := range [][2]string{{"nope", ""}, {"summary", "table"}, {"activity", "raw"}, {"config", "list"}} {
		if _, _, err := topicAddress(c[0], c[1]); err == nil {
			t.Errorf("%v: want an error", c)
		}
	}
}

// The sheet of a connector: its Connect cluster and its name, checked in the collection; the summary of the list (peek=) stays on the screen connect.
func TestOpenScreenConnector(t *testing.T) {
	b := ecoBench(t)
	for args, want := range map[string]string{
		`{"cluster":"demo","screen":"connector","connect":"main","connector":"audit-sink"}`:                  "/c/demo/connect/main/audit-sink",
		`{"cluster":"demo","screen":"connector","connect":"main","connector":"audit-sink","view":"flow"}`:    "/c/demo/connect/main/audit-sink?view=flow",
		`{"cluster":"demo","screen":"connector","connect":"main","connector":"audit-sink","view":"history"}`: "/c/demo/connect/main/audit-sink?view=history",
		`{"cluster":"demo","screen":"connector","connector":"audit-sink"}`:                                   "/c/demo/connect/main/audit-sink",
		`{"cluster":"demo","screen":"connect","peek":"audit-sink"}`:                                          "/c/demo/connect?connect=main&peek=audit-sink",
		`{"cluster":"demo","screen":"connect","connect":"main","peek":"audit-sink"}`:                         "/c/demo/connect?connect=main&in=main&peek=audit-sink",
	} {
		if out := b.run("open_screen", args); out["link"] != want {
			t.Errorf("%s: %v, want %s", args, out["link"], want)
		}
	}
	for args, msg := range map[string]string{
		`{"cluster":"demo","screen":"connector","connect":"main"}`:                                        "connector is required",
		`{"cluster":"demo","screen":"connector","connect":"main","connector":"audit-sink","view":"time"}`: "view must be one of",
		`{"cluster":"demo","screen":"connector","connect":"main","connector":"nobody"}`:                   "not_found",
		`{"cluster":"demo","screen":"connector","connector":"nobody"}`:                                    "not_found: no connector named nobody",
		`{"cluster":"demo","screen":"connector","connect":"nowhere","connector":"audit-sink"}`:            "not_found",
		`{"cluster":"demo","screen":"connect","peek":"nobody"}`:                                           "not_found: no connector named nobody",
		`{"cluster":"demo","screen":"connect","connect":"main","peek":"nobody"}`:                          "not_found",
		`{"cluster":"demo","screen":"connect","peek":"audit-sink","connect_health":"main"}`:               "peek and connect_health cannot go together",
	} {
		if _, err := b.cat.Run(context.Background(), b.env(operator), "open_screen", json.RawMessage(args)); err == nil || !strings.Contains(err.Error(), msg) {
			t.Errorf("%s: %v, want an error with %q", args, err, msg)
		}
	}
}

// Two Connect clusters hold the same connector name: the screen connector and the peek of the screen connect refuse and name them.
func TestOpenScreenConnectorTwoClusters(t *testing.T) {
	b := newBench(t, "clusters:\n  - {id: demo, sim: small, connect: [{name: east, sim: true}, {name: west, sim: true}]}\n")
	b.collect(4)
	for _, args := range []string{
		`{"cluster":"demo","screen":"connector","connector":"orders-source"}`,
		`{"cluster":"demo","screen":"connect","peek":"orders-source"}`,
	} {
		if _, err := b.try("open_screen", args); err == nil || !strings.Contains(err.Error(), "several Kafka Connect clusters (east, west)") {
			t.Errorf("%s: %v", args, err)
		}
	}
	if out := b.run("open_screen", `{"cluster":"demo","screen":"connector","connect":"west","connector":"orders-source"}`); out["link"] != "/c/demo/connect/west/orders-source" {
		t.Errorf("west: %v", out["link"])
	}
	if out := b.run("open_screen", `{"cluster":"demo","screen":"connect","connect":"west","peek":"orders-source"}`); out["link"] != "/c/demo/connect?connect=west&in=west&peek=orders-source" {
		t.Errorf("peek west: %v", out["link"])
	}
}

func TestTopicParams(t *testing.T) {
	for _, c := range []struct {
		tab, view string
		partition int
		want      string
	}{
		{"", "", -1, ""},
		{"", "", 3, "partition=3"},
		{"partitions", "table", -1, "form=table&tab=partitions"},
		{"partitions", "balance", -1, "by=size&tab=partitions"},
		{"partitions", "lag", 3, "by=lag&lu=partition%3A3&tab=partitions"},
		{"placement", "", -1, "tab=partitions"},
		{"partitions", "placement", -1, "tab=partitions"},
		{"config", "table", -1, "form=table&tab=config"},
		{"config", "batches", -1, "tab=config&view=batches"},
		{"history", "", -1, "parts=1&tab=activity"},
		{"activity", "changes", -1, "tab=activity"},
		{"activity", "", 0, "lu=partition%3A0&parts=1&tab=activity"},
		{"curves", "", 3, "partition=3&tab=activity&view=curves"},
		{"messages", "table", 2, "partition=2&tab=messages&view=table"},
		{"messages", "json", -1, "tab=messages&view=json"},
		{"consumers", "table", -1, "form=table&tab=consumers"},
	} {
		q, err := topicParams(c.tab, c.view, c.partition)
		if err != nil || q.Encode() != c.want {
			t.Errorf("%s/%s/%d: %q (%v), want %q", c.tab, c.view, c.partition, q.Encode(), err, c.want)
		}
	}
}
