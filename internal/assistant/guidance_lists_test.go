package assistant

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"
)

// open_screen opens a list with its filters: typed arguments, checked by the server, and an
// address made of exactly the parameters that the screen reads, in a fixed order.

const listsConfig = `clusters:
  - id: demo
    sim: small
teams:
  - name: billing
    groups: ['^billing']
`

func TestOpenScreenLists(t *testing.T) {
	b := newBench(t, listsConfig)
	b.collect(4)
	at := b.clk.Now().Add(-30 * time.Second).UnixMilli()

	for args, want := range map[string]string{
		// What the person asked, in the words of the filters.
		`{"screen":"topics","min_bytes":1073741824,"readers":"none"}`:                        "/c/demo/org?tab=topics&readers=none&min_bytes=1073741824",
		`{"screen":"groups","broker":"1,2"}`:                                                 "/c/demo/org?tab=groups&broker=1%2C2",
		`{"screen":"topics","broker":3}`:                                                     "/c/demo/org?tab=topics&broker=3",
		`{"screen":"topics","broker":"1, 2","group":"billing"}`:                              "/c/demo/org?tab=topics&broker=1%2C2&group=billing",
		`{"screen":"groups","min_lag":10000,"team":"billing"}`:                               "/c/demo/org?tab=groups&team=billing&min_lag=10000",
		`{"screen":"accounts","no_acl":true}`:                                                "/c/demo/security?tab=users&no_acl=1&as=table",
		`{"screen":"accounts","mechanism":"scram-sha-256","no_acl":true}`:                    "/c/demo/security?tab=users&mechanism=SCRAM-SHA-256&no_acl=1&as=table",
		`{"screen":"topics"}`:                                                                "/c/demo/org?tab=topics",
		`{"screen":"topics","as":"map","color":"Under_Replicated"}`:                          "/c/demo/org?tab=topics&as=map&color=under_replicated",
		`{"screen":"topics","as":"split","split":"over"}`:                                    "/c/demo/org?tab=topics&split=over&by=split",
		`{"screen":"topics","by":"batches"}`:                                                 "/c/demo/org?tab=topics&by=batches",
		`{"screen":"topics","by":"Lag","as":"time"}`:                                         "/c/demo/org?tab=topics&by=lag&as=time",
		`{"screen":"families","by":"lag","as":"table"}`:                                      "/c/demo/org?tab=families&by=lag&as=table",
		`{"screen":"groups","as":"topology","team":"billing"}`:                               "/c/demo/org?tab=groups&team=billing&by=host",
		`{"screen":"groups","as":"Blocks"}`:                                                  "/c/demo/org?tab=groups",
		`{"screen":"groups","as":"time"}`:                                                    "/c/demo/org?tab=groups",
		`{"screen":"groups","as":"topology","by":"broker"}`:                                  "/c/demo/org?tab=groups&by=broker",
		`{"screen":"groups","by":"Topic","as":"table"}`:                                      "/c/demo/org?tab=groups&by=topic&as=table",
		`{"screen":"groups","as":"table"}`:                                                   "/c/demo/org?tab=groups&as=table",
		`{"screen":"families","as":"time"}`:                                                  "/c/demo/org?tab=families&as=time",
		`{"screen":"families","health":"bad","min_lag":0,"min_bytes":"2048"}`:                "/c/demo/org?tab=families&health=bad&min_bytes=2048",
		`{"screen":"families","q":"order"}`:                                                  "/c/demo/org?tab=families&q=order",
		`{"screen":"acls","operation":"read","permission":"deny","type":"topic","team":"-"}`: "/c/demo/security?tab=acls&type=topic&permission=deny&operation=Read&team=-&as=table",
		`{"screen":"acls","host":"10.1.2.3","host_text":"10.1"}`:                             "/c/demo/security?tab=acls&host=10.1.2.3&host_text=10.1&as=table",
		`{"screen":"acls","principal":"User:orders","name":"orders."}`:                       "/c/demo/security?tab=acls&principal=User%3Aorders&name=orders.&as=table",
		`{"screen":"quotas","entity":"client-id","q":"etl","team":"billing"}`:                "/c/demo/security?tab=quotas&q=etl&entity=client-id&team=billing",
		`{"screen":"groups","topic":"orders","state":"empty","health":"warn","min_lag":1}`:   "/c/demo/org?tab=groups&topic=orders&state=Empty&health=warn&min_lag=1",
		`{"screen":"topics","q":"a b&c","family":"x","tag":"pii","health":"under_min_isr"}`:  "/c/demo/org?tab=topics&q=a+b%26c&family=x&tag=pii&health=under_min_isr",
		`{"screen":"topics","min_partitions":6,"min_lag":5,"min_bytes":7,"readers":"any"}`:   "/c/demo/org?tab=topics&readers=any&min_bytes=7&min_lag=5&min_partitions=6",
		fmt.Sprintf(`{"screen":"topics","health":"ok","at":"-30s","team":"%s"}`, "billing"):  fmt.Sprintf("/c/demo/org?tab=topics&team=billing&health=ok&at=%d", at),
		`{"screen":"acls","open":"p:User:ops"}`:                                              "/c/demo/security?tab=acls&open=p%3AUser%3Aops&as=table",
		`{"screen":"accounts","no_acl":true,"open":"who"}`:                                   "/c/demo/security?tab=users&no_acl=1&open=who&as=table",
		`{"screen":"quotas","open":"settings"}`:                                              "/c/demo/security?tab=quotas&open=settings",
		`{"screen":"quotas","open":"q:user=alice"}`:                                          "/c/demo/security?tab=quotas&open=q%3Auser%3Dalice",
		`{"cluster":"demo","screen":"quotas"}`:                                               "/c/demo/security?tab=quotas",
		`{"screen":"acls","by":"account"}`:                                                   "/c/demo/security?tab=acls&by=account",
		`{"screen":"acls","by":"team"}`:                                                      "/c/demo/security?tab=acls&by=team",
		`{"screen":"acls","by":"team","open":"team:sales"}`:                                  "/c/demo/security?tab=acls&by=team&open=team%3Asales",
		`{"screen":"acls","by":"team","open":"team:-"}`:                                      "/c/demo/security?tab=acls&by=team&open=team%3A-",
		`{"screen":"acls","by":"resource","type":"topic"}`:                                   "/c/demo/security?tab=acls&type=topic",
		`{"screen":"accounts","review":"no_acl"}`:                                            "/c/demo/security?tab=users&review=no_acl&as=table",
		`{"screen":"quotas","as":"table"}`:                                                   "/c/demo/security?tab=quotas&as=table",
	} {
		out := b.run("open_screen", args)
		if out["link"] != want {
			t.Errorf("%s:\n got  %v\n want %s", args, out["link"], want)
		}
		if _, ok := out["total"].(float64); !ok || out["opened"] != true {
			t.Errorf("%s: %v", args, out)
		}
		// The result holds the count, and says that it does not hold the rows.
		if rows, _ := out["rows"].(string); !strings.HasPrefix(rows, "not included") {
			t.Errorf("%s: rows %q", args, out["rows"])
		}
	}
	// The screen teams: the axis, the table, the team and the object chosen; the former views are translated.
	for args, want := range map[string]string{
		`{"screen":"teams","as":"table"}`:                       "/c/demo/org?as=table&tab=teams",
		`{"screen":"teams","as":"portfolios"}`:                  "/c/demo/org?as=table&tab=teams",
		`{"screen":"teams","as":"flow","team":"billing"}`:       "/c/demo/org?tab=teams&team=billing",
		`{"screen":"teams","by":"object","team":"-"}`:           "/c/demo/org?by=object&tab=teams&team=-",
		`{"screen":"teams","as":"list","team":"-"}`:             "/c/demo/org?by=object&tab=teams&team=-",
		`{"screen":"teams","by":"object","type":"group"}`:       "/c/demo/org?by=object&tab=teams&type=group",
		`{"screen":"teams","open":"team:billing"}`:              "/c/demo/org?lu=team%3Abilling&tab=teams",
		`{"screen":"teams","open":"t:orders","team":"billing"}`: "/c/demo/org?lu=topic%3Aorders&tab=teams&team=billing",
		`{"screen":"teams","open":"g:billing-app"}`:             "/c/demo/org?lu=group%3Abilling-app&tab=teams",
		`{"screen":"notes"}`:                                    "/c/demo/org?tab=notes",
		`{"screen":"notes","by":"keyword","as":"table"}`:        "/c/demo/org?as=table&by=keyword&tab=notes",
		`{"screen":"notes","as":"subjects"}`:                    "/c/demo/org?by=subject&tab=notes",
		`{"screen":"notes","as":"list","about":"team:billing"}`: "/c/demo/org?about=team%3Abilling&as=table&by=subject&tab=notes",
		`{"screen":"notes","kw":"runbook","q":"lag"}`:           "/c/demo/org?kw=runbook&q=lag&tab=notes",
		`{"screen":"notes","about":"general"}`:                  "/c/demo/org?about=general&tab=notes",
	} {
		if out := b.run("open_screen", args); out["link"] != want {
			t.Errorf("%s: got %v, want %s", args, out["link"], want)
		}
	}
	for _, args := range []string{`{"screen":"notes","as":"map"}`, `{"screen":"notes","about":"billing"}`, `{"screen":"notes","about":"team:"}`, `{"screen":"notes","team":"x"}`} {
		if _, err := b.try("open_screen", args); err == nil {
			t.Errorf("%s must be refused", args)
		}
	}
	for _, args := range []string{`{"screen":"teams","as":"map"}`, `{"screen":"teams","open":"p:User:alice"}`, `{"screen":"teams","open":"t:"}`, `{"screen":"teams","type":"topic"}`, `{"screen":"teams","as":"table","type":"topic"}`, `{"screen":"teams","by":"object","type":"principal"}`, `{"screen":"teams","by":"subject"}`, `{"screen":"teams","q":"x"}`} {
		if _, err := b.try("open_screen", args); err == nil {
			t.Errorf("%s must be refused", args)
		}
	}
	// Where a tool reads the items, the result says which.
	for screen, tool := range map[string]string{"topics": "list_topics", "groups": "list_groups", "families": "families", "acls": "acls", "accounts": "accounts", "quotas": "quotas"} {
		if rows, _ := b.run("open_screen", `{"screen":"`+screen+`"}`)["rows"].(string); !strings.Contains(rows, "call "+tool+" with the same filters") {
			t.Errorf("%s: rows %q", screen, rows)
		}
	}
}

// What a model plausibly sends for the same filter is accepted: a number as a digit string or
// in scientific notation, the case of a word, a flag as its word.
func TestOpenScreenListsAcceptThePlausibleForms(t *testing.T) {
	b := newBench(t, listsConfig)
	b.collect(2)
	const gib = "/c/demo/org?tab=topics&readers=none&min_bytes=1073741824"
	for args, want := range map[string]string{
		`{"screen":"topics","readers":"none","min_bytes":1073741824}`:       gib,
		`{"screen":"topics","readers":"none","min_bytes":"1073741824"}`:     gib,
		`{"screen":"topics","readers":"None","min_bytes":1.073741824e9}`:    gib,
		`{"screen":"topics","readers":" NONE ","min_bytes":" 1073741824 "}`: gib,
		`{"screen":"topics","readers":"none","min_bytes":1073741824.0}`:     gib,
		`{"screen":"topics","readers":"none","min_bytes":1000000000}`:       "/c/demo/org?tab=topics&readers=none&min_bytes=1000000000",
		`{"screen":"topics","readers":"none","min_bytes":"1e9"}`:            "/c/demo/org?tab=topics&readers=none&min_bytes=1000000000",
		`{"screen":"topics","readers":"none","min_bytes":null,"team":""}`:   "/c/demo/org?tab=topics&readers=none",
		`{"screen":"accounts","no_acl":"true"}`:                             "/c/demo/security?tab=users&no_acl=1&as=table",
		`{"screen":"accounts","no_acl":"false"}`:                            "/c/demo/security?tab=users&as=table",
		`{"screen":"accounts","no_acl":false}`:                              "/c/demo/security?tab=users&as=table",
		`{"screen":"groups","min_lag":"10000","state":"stable"}`:            "/c/demo/org?tab=groups&state=Stable&min_lag=10000",
	} {
		if out := b.run("open_screen", args); out["link"] != want {
			t.Errorf("%s: got %v, want %s", args, out["link"], want)
		}
	}
}

// Every value that the tool offers is one that the API takes: a list of values copied here
// cannot drift from the API without this test saying so.
func TestOpenScreenListValuesAreTheAPIs(t *testing.T) {
	b := newBench(t, listsConfig)
	b.collect(2)
	for screen, l := range lists {
		for name, values := range l.enums {
			for _, v := range values {
				args, _ := json.Marshal(map[string]any{"screen": screen, name: v})
				if _, err := b.cat.Run(context.Background(), b.env(operator), "open_screen", args); err != nil {
					t.Errorf("%s: %v", args, err)
				}
			}
		}
	}
}

func TestOpenScreenListsRefuse(t *testing.T) {
	b := newBench(t, listsConfig)
	b.collect(2)
	long := strings.Repeat("x", 300)
	for args, msg := range map[string]string{
		`{"screen":"topics","health":"warn"}`:             "health must be one of",
		`{"screen":"groups","health":"under_replicated"}`: "health must be one of [ok warn bad]",
		`{"screen":"groups","state":"Running"}`:           "state must be one of",
		`{"screen":"groups","trend":"sideways"}`:          "trend must be one of [rising stable falling up_to_date]",
		`{"screen":"groups","nature":"kafka"}`:            "nature must be one of [app connect streams]",
		`{"screen":"topics","trend":"rising"}`:            "trend is not a filter of the list topics",
		`{"screen":"topics","readers":"some"}`:            "readers must be one of [any none]",
		`{"screen":"acls","open":"p:"}`:                   "open must be p:<principal>",
		`{"screen":"acls","open":"team:sales"}`:           "open must be p:<principal>",
		`{"screen":"acls","by":"team","open":"team:"}`:    "open must be p:<principal>",
		`{"screen":"quotas","open":"everything"}`:         "open must be p:<principal>",
		`{"screen":"topics","open":"who"}`:                "open is not a filter of the list topics",
		`{"screen":"accounts","mechanism":"PLAIN"}`:       "mechanism must be one of",
		`{"screen":"acls","operation":"Fly"}`:             "operation must be one of",
		`{"screen":"acls","type":"table"}`:                "type must be one of",
		`{"screen":"acls","permission":"maybe"}`:          "permission must be one of [allow deny]",
		`{"screen":"quotas","entity":"topic"}`:            "entity must be one of [user client-id ip]",
		`{"screen":"acls","by":"broker"}`:                 "by must be one of [resource account team]",
		`{"screen":"accounts","review":"weak"}`:           "review must be one of",
		`{"screen":"quotas","as":"map"}`:                  "as must be one of [table]",
		`{"screen":"topics","min_bytes":-1}`:              "min_bytes: expected a whole number, 0 or more",
		`{"screen":"topics","min_lag":1.5}`:               "min_lag: expected a whole number",
		`{"screen":"topics","min_partitions":"a lot"}`:    "min_partitions: expected a whole number",
		`{"screen":"topics","min_bytes":"1 Gio"}`:         "min_bytes: expected a whole number",
		`{"screen":"topics","min_bytes":true}`:            "min_bytes: expected a whole number",
		`{"screen":"accounts","no_acl":"maybe"}`:          "no_acl must be true or false",
		`{"screen":"topics","q":"` + long + `"}`:          "q is too long",
		// A filter that the list does not take is never dropped without a word.
		// The names of the tools that list (max_readers, min_size_bytes) are not filters here: no silent drop.
		`{"screen":"topics","readers":"none","max_readers":0}`: "unknown argument max_readers",
		`{"screen":"topics","min_size_bytes":1000}`:            "unknown argument min_size_bytes",
		`{"screen":"topics","state":"Stable"}`:                 "state is not a filter of the list topics",
		`{"screen":"topics","topic":"orders"}`:                 "topic is not a filter of the list topics",
		`{"screen":"groups","group":"billing"}`:                "group is not a filter of the list groups",
		`{"screen":"families","broker":1}`:                     "broker is not an argument of the list families",
		`{"screen":"topics","broker":"b1"}`:                    "broker must be a broker number",
		`{"screen":"topics","broker":1.5}`:                     "broker must be a broker number",
		`{"screen":"topics","broker":"1,"}`:                    "broker must be a broker number",
		`{"screen":"topics","group":"nope"}`:                   "not_found",
		`{"screen":"broker","broker":"1,2"}`:                   "one broker",
		`{"screen":"families","readers":"none"}`:               "readers is not a filter of the list families",
		`{"screen":"families","as":"split"}`:                   "as must be one of [map time table]",
		`{"screen":"families","color":"lag"}`:                  "color is not a filter of the list families",
		`{"screen":"topics","color":"red"}`:                    "color must be one of [throughput lag under_replicated retention unread]",
		`{"screen":"acls","no_acl":true}`:                      "no_acl is not a filter of the list acls",
		`{"screen":"accounts","type":"topic"}`:                 "type is not a filter of the list accounts",
		`{"screen":"topic","topic":"orders","q":"x"}`:          "q is a filter of the lists",
		`{"screen":"broker","broker":1,"team":"x"}`:            "team is a filter of the lists",
		`{"screen":"groups","topic":"nope"}`:                   "not_found",
		`{"cluster":"nowhere","screen":"topics"}`:              "",
	} {
		_, err := b.cat.Run(context.Background(), b.env(operator), "open_screen", json.RawMessage(args))
		if err == nil || !strings.Contains(err.Error(), msg) {
			t.Errorf("%s: %v, want %q", args, err, msg)
		}
	}
	// The brokers stay on the map: no list of them.
	if _, err := b.cat.Run(context.Background(), b.env(operator), "open_screen", json.RawMessage(`{"screen":"brokers"}`)); err == nil || !strings.Contains(err.Error(), "screen must be") {
		t.Errorf("brokers: %v", err)
	}
}

// Every filter that the tool takes is described in its schema, one line each.
func TestOpenScreenListFiltersAreDescribed(t *testing.T) {
	props := guidanceTool().Params["properties"].(map[string]any)
	taken := map[string]bool{}
	for _, l := range lists {
		for _, f := range l.takes {
			taken[f] = true
		}
	}
	for f := range taken {
		p, ok := props[f].(map[string]any)
		if !ok {
			t.Errorf("filter %s is not in the schema of open_screen", f)
			continue
		}
		if d, _ := p["description"].(string); d == "" || strings.Contains(d, "\n") {
			t.Errorf("filter %s: description %q", f, d)
		}
	}
	for _, name := range []string{"topics", "groups", "families", "acls", "accounts", "quotas"} {
		if !strings.Contains(fmt.Sprint(props["screen"]), name) {
			t.Errorf("screen %s is not in the schema", name)
		}
	}
}

// A small model finds the filter of the unread topics from the descriptions: the filters of each
// list in one phrase of open_screen, and the words of the person leading to readers none.
func TestOpenScreenDescriptionsLeadToReadersNone(t *testing.T) {
	tool := guidanceTool()
	for _, want := range []string{
		"topics: q, family, team, tag, health, readers, min_bytes, min_lag, min_partitions",
		"accounts: q, mechanism, team, no_acl",
		"unread, no reader, no consumer, sans lecteur): screen topics with readers none",
	} {
		if !strings.Contains(tool.Description, want) {
			t.Errorf("open_screen does not say %q:\n%s", want, tool.Description)
		}
	}
	readers := tool.Params["properties"].(map[string]any)["readers"].(map[string]any)["description"].(string)
	if !strings.Contains(readers, "none = read by no consumer group") {
		t.Errorf("readers: %q", readers)
	}
	for _, c := range readTools() {
		if c.Name == "list_topics" && !strings.Contains(c.Description, "readers none") {
			t.Errorf("list_topics does not link max_readers 0 to readers none: %s", c.Description)
		}
	}
}

// The accounts without ACL are named by no ACL, but the ACLs on User:* (everyone) apply to them
// too: the result says so, so that "no ACL" is not told as "no rights".
func TestOpenScreenAccountsWithoutACLSayWhenEveryoneApplies(t *testing.T) {
	b := newBench(t, listsConfig)
	b.collect(2)
	w := b.run("open_screen", `{"screen":"accounts","no_acl":true}`)
	if n, _ := w["wildcard_acls"].(float64); n == 0 || w["total"].(float64) == 0 ||
		!strings.Contains(fmt.Sprint(w["note"]), fmt.Sprintf("the %d ACLs on User:*", int(n))) || !strings.Contains(fmt.Sprint(w["note"]), "no ACL of their own") {
		t.Errorf("accounts without ACL: %v", w)
	}
	if w := b.run("open_screen", `{"screen":"accounts"}`); w["wildcard_acls"] != nil || w["note"] != nil {
		t.Errorf("accounts: %v", w)
	}
}

// The panel: a question, the model opens a filtered list, the answer carries the address
// that the panel opens; a filter that means nothing is an error the model reads, and no
// screen opens.
func TestChatOpensAFilteredList(t *testing.T) {
	b := newBench(t, listsConfig)
	b.collect(4)
	cases := []struct{ ask, args, link string }{
		{"les topics sans lecteur de plus de 1 Gio", `{"screen":"topics","readers":"none","min_bytes":1073741824}`, "/c/demo/org?tab=topics&readers=none&min_bytes=1073741824"},
		{"les groupes en retard de plus de 10 000 messages de l'équipe billing", `{"screen":"groups","team":"billing","min_lag":10000}`, "/c/demo/org?tab=groups&team=billing&min_lag=10000"},
		{"les comptes SCRAM sans ACL", `{"screen":"accounts","no_acl":true}`, "/c/demo/security?tab=users&no_acl=1&as=table"},
		{"les topics en alerte", `{"screen":"topics","health":"warn"}`, ""},
	}
	var seen string
	fake := &fakeLLM{}
	fake.script = func(msgs []map[string]any) (int, string) {
		if last := msgs[len(msgs)-1]; last["role"] == "tool" {
			seen, _ = last["content"].(string)
			return 200, say("Voici la liste.")
		}
		asked, _ := msgs[len(msgs)-1]["content"].(string)
		for _, c := range cases {
			if asked == c.ask {
				return 200, callTool("o", "open_screen", c.args)
			}
		}
		return 200, say("?")
	}
	srv := b.chatServer(fake.serve(t))
	for _, c := range cases {
		seen = ""
		body, _ := json.Marshal(map[string]any{"messages": []any{map[string]string{"role": "user", "content": c.ask}}})
		code, ans, raw := ask(t, srv, string(body))
		if code != 200 || ans.Navigate != c.link {
			t.Errorf("%s: %d navigate %q, want %q\n%s", c.ask, code, ans.Navigate, c.link, raw)
		}
		// A filter that means nothing is an error that the model reads.
		if c.link == "" && !strings.Contains(seen, "health must be one of") {
			t.Errorf("%s: the model read %q", c.ask, seen)
		}
	}
}

// A list that cannot be read has no total: "0" would be reported as "no ACL" when the cluster
// refused to say. The state of the reading goes to the model, as the tools on the security give it.
func TestOpenScreenListUnreadableGivesItsStateNotATotal(t *testing.T) {
	b := newBench(t, "clusters:\n  - {id: demo, sim: small}\n  - {id: wide, sim: wide}\n")
	b.collect(2)
	// The ACLs, and the accounts without ACL (which need them to be told), of a cluster with no authorizer.
	for _, args := range []string{`{"cluster":"wide","screen":"acls"}`, `{"cluster":"wide","screen":"accounts","no_acl":true}`} {
		w := b.run("open_screen", args)
		if _, has := w["total"]; has || w["state"] != "no_authorizer" || !strings.Contains(fmt.Sprint(w["problem"]), "no authorizer") {
			t.Errorf("%s: %v", args, w)
		}
		if w["link"] == nil || w["opened"] != true {
			t.Errorf("%s: the screen still opens, it says why: %v", args, w)
		}
		if _, has := w["rows"]; has {
			t.Errorf("%s: no rows to point at: %v", args, w)
		}
	}
	// A part that reads (even an empty one) gives its total, with no state to carry.
	for _, args := range []string{`{"cluster":"demo","screen":"acls"}`, `{"cluster":"demo","screen":"quotas"}`, `{"cluster":"wide","screen":"accounts"}`, `{"cluster":"wide","screen":"topics"}`} {
		w := b.run("open_screen", args)
		if _, ok := w["total"].(float64); !ok || w["state"] != nil {
			t.Errorf("%s: %v", args, w)
		}
	}
}

// What a list does not take is refused, even when it is an argument of open_screen: broker 3 on
// the families would open the list of every family, and the model would announce the families of broker 3.
func TestOpenScreenListRefusesTheArgumentsOfOtherScreens(t *testing.T) {
	b := newBench(t, listsConfig)
	b.collect(2)
	for _, arg := range []string{`"broker":3`, `"partition":0`, `"tab":"messages"`, `"view":"time"`, `"highlight":"flow"`, `"rack":"r1"`, `"machine":"h1"`, `"note":1`, `"problem":"p1"`, `"physical":true`} {
		for _, screen := range []string{"topics", "groups", "families", "acls", "accounts", "quotas"} {
			if arg == `"broker":3` && (screen == "topics" || screen == "groups") { // a filter of these lists
				continue
			}
			args := `{"screen":"` + screen + `",` + arg + `}`
			_, err := b.cat.Run(context.Background(), b.env(operator), "open_screen", json.RawMessage(args))
			name := strings.Trim(strings.SplitN(arg, ":", 2)[0], `"`)
			if err == nil || !strings.Contains(err.Error(), name+" is not an argument of the list "+screen) || !strings.Contains(err.Error(), "takes "+strings.Join(lists[screen].takes, ", ")) {
				t.Errorf("%s: %v", args, err)
			}
		}
	}
	// Not given, or given as nothing: no refusal. The date stays.
	for _, args := range []string{`{"screen":"topics","broker":null,"physical":false,"tab":""}`, `{"screen":"topics","cluster":"demo","at":"-30s"}`} {
		if out := b.run("open_screen", args); out["opened"] != true {
			t.Errorf("%s: %v", args, out)
		}
	}
}
