// Package assistant is the catalogue of question tools that the chat panel
// and the MCP server offer to a language model: the state of the clusters,
// their brokers, topics and groups, what they did between two dates, their
// history and events. Each tool asks the API of Koncierge in process, with
// the identity of the person, and boils the answer down: the model sees
// what the person may see, never more, and a bounded summary rather than a
// screen's worth of JSON. Each object comes with the link of its screen.
// No tool acts on a cluster; the dashboard_* tools write only the person's own board, undoably.
package assistant

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"net/url"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	"koncierge/internal/auth"
)

// MaxResult bounds the JSON of a tool's answer, in bytes.
const MaxResult = 16 << 10

// Caller runs a request of the API in process (api.Server.Call).
type Caller interface {
	Call(ctx context.Context, u auth.User, method, target string, body any) (int, []byte, error)
}

// Env is who asks, and how the answers speak to them.
type Env struct {
	User auth.User
	// Base prefixes the links: "" in the panel, the address of Koncierge for
	// an outside assistant.
	Base string
	// Loc is the time zone of the dates of the answers (UTC when nil).
	Loc *time.Location
	// Now is the date of the question (the clock of the server).
	Now time.Time
	// Lang is "fr" when the diagnostic tools word the evidence and the remedy of
	// their causes in French, which only the diagnosis of the alerts asks for; the
	// panel and the MCP server leave it empty, and the tools answer in English.
	Lang string
	// AnswerLang is "fr" or "en", the language of the person in the panel (explain_screen answers in it); empty over MCP, which is English.
	// Not Lang, which words the diagnoses of the alerts.
	AnswerLang string
	// NoNotes keeps the notes of the organization out of the guide: for the comments
	// on the alerts, which go out to channels and are written as Koncierge, not as a
	// person who may read them.
	NoNotes bool
	// charts receives the charts that the tools deposit: set by the panel only, nil for the MCP
	// server and the comments on the alerts, which draw nothing.
	charts *chartBin
	// page is the address the person looks at, in the panel only.
	page string
}

// Tool is one capability offered to the model.
type Tool struct {
	Name        string
	Description string
	// Params is the JSON schema of the arguments.
	Params map[string]any
	run    func(x *exec, a args) (any, error)
	// prepares marks a tool that prepares an action (a plan, kept for the person to confirm): a
	// platform access, which only reads, is not offered it and cannot call it.
	prepares bool
	// writes marks a tool that changes something of the person (their dashboard): a platform access,
	// which only reads, is not offered it either.
	writes bool
}

// Catalogue holds the tools.
type Catalogue struct {
	api   Caller
	tools []*Tool
	by    map[string]*Tool
	plans *planStore
	// reading is the tools that only read: the state, the lists, the details, the
	// diagnoses and the guide. Not the plan tools, nor the opening of a screen, nor
	// the rights and the teams (accessTools).
	reading []*Tool
}

// New returns the catalogue on the API api.
func New(api Caller) *Catalogue {
	c := &Catalogue{api: api, by: map[string]*Tool{}, plans: newPlanStore()}
	for _, group := range [][]*Tool{readTools(), diagnoseTools(), groupingTools(), compareTools(), {guideTool()}} {
		for _, t := range group {
			c.add(t)
			c.reading = append(c.reading, t)
		}
	}
	// The rights, the quotas and the teams are not for the comments on the alerts
	// (reading): those go out to channels, and an incident does not need them. Nor
	// are the schemas and the connectors: a comment says what the alert already
	// holds, and the start of the trace of a connector that failed is in its
	// diagnosis.
	for _, group := range [][]*Tool{accessTools(), ecosystemTools(), connectHistoryTools(), connectHealthTools(), connectPluginsTools()} {
		for _, t := range group {
			c.add(t)
		}
	}
	c.add(guidanceTool())
	c.add(explainTool()) // not in reading: the comments on the alerts do not explain screens
	for _, t := range planTools() {
		t.prepares = true
		c.add(t)
	}
	for _, t := range slices.Concat(dashboardTools(), clusterWriteTools()) {
		c.add(t)
	}
	return c
}

func (c *Catalogue) add(t *Tool) {
	c.tools = append(c.tools, t)
	c.by[t.Name] = t
}

// Tools lists the tools, in a stable order.
func (c *Catalogue) Tools() []*Tool { return c.tools }

// offered says whether the tools of the catalogue that u may call include t: a person that a
// platform access speaks for reads only, and has no tool that prepares anything.
func offered(t *Tool, u auth.User) bool { return !((t.prepares || t.writes) && u.Platform != "") }

// ToolsFor lists the tools that u may call, in a stable order.
func (c *Catalogue) ToolsFor(u auth.User) []*Tool {
	out := make([]*Tool, 0, len(c.tools))
	for _, t := range c.tools {
		if offered(t, u) {
			out = append(out, t)
		}
	}
	return out
}

// Run calls the tool name with its JSON arguments and returns the JSON of
// its answer, at most MaxResult bytes. An error is meant for the model: a
// bad argument, an object that does not exist, a right that is missing.
func (c *Catalogue) Run(ctx context.Context, env Env, name string, raw json.RawMessage) (json.RawMessage, error) {
	t := c.by[name]
	if t == nil || !offered(t, env.User) {
		return nil, fmt.Errorf("unknown tool %q", name)
	}
	a := args{}
	if len(raw) > 0 && string(raw) != "null" {
		if err := json.Unmarshal(raw, &a); err != nil {
			return nil, fmt.Errorf("arguments: expected a JSON object: %v", err)
		}
	}
	// Refused before the tool runs: its error, its answer or its link would repeat the value. One argument takes the text of a
	// certificate, and its tool refuses a key there itself.
	asked := a
	if _, text := a["certificate"].(string); text && t.Name == "accounts" {
		asked = maps.Clone(a)
		delete(asked, "certificate")
	}
	if name := keyArgument("", asked); name != "" {
		return nil, fmt.Errorf("%s holds what may be a private key: it is refused, and not repeated", name)
	}
	if env.Loc == nil {
		env.Loc = time.UTC
	}
	if env.Now.IsZero() {
		env.Now = time.Now()
	}
	x := &exec{c: c, ctx: ctx, env: env}
	// A tool that fails, whenever it does, leaves no chart behind.
	deposited := env.charts.size()
	v, err := t.run(x, a)
	if err != nil {
		env.charts.cut(deposited)
		return nil, err
	}
	b, err := json.Marshal(v)
	if err != nil {
		env.charts.cut(deposited)
		return nil, err
	}
	if len(b) > MaxResult {
		env.charts.cut(deposited)
		return nil, fmt.Errorf("the answer exceeds %d KB: ask for fewer items (limit) or a narrower filter", MaxResult>>10)
	}
	return b, nil
}

// exec is one call of a tool.
type exec struct {
	c   *Catalogue
	ctx context.Context
	env Env
}

// apiError is the error body of the API.
type apiError struct {
	Error string `json:"error"`
	Code  string `json:"code"`
}

// apiFailure is an error answer of the API, as the model reads it. A tool that has
// something to say of a given failure (a cluster with no registry) reads its code;
// the others pass the words on.
type apiFailure struct {
	code, msg, text string
}

func (e *apiFailure) Error() string { return e.text }

// get asks the API path (under /api/v1) and decodes its answer into v.
func (x *exec) get(path string, q url.Values, v any) error {
	return x.call("GET", path, q, nil, v)
}

func (x *exec) call(method, path string, q url.Values, body, v any) error {
	return x.send(x.c.api.Call, method, path, q, body, v)
}

func (x *exec) send(call func(context.Context, auth.User, string, string, any) (int, []byte, error), method, path string, q url.Values, body, v any) error {
	target := "/api/v1" + path
	if len(q) > 0 {
		target += "?" + q.Encode()
	}
	code, b, err := call(x.ctx, x.env.User, method, target, body)
	if err != nil {
		return err
	}
	if code >= 300 {
		var e apiError
		json.Unmarshal(b, &e)
		switch {
		case code == 403 && e.Code == "forbidden":
			return errors.New("the person who asks has no right to this (operator role required)")
		case e.Error != "":
			return &apiFailure{e.Code, e.Error, fmt.Sprintf("%s (%s)", e.Error, e.Code)}
		default:
			return fmt.Errorf("the API answered %d", code)
		}
	}
	if v == nil {
		return nil
	}
	return json.Unmarshal(b, v)
}

// link is the address of a screen, with its query.
func (x *exec) link(path string, q url.Values) string {
	if len(q) > 0 {
		path += "?" + q.Encode()
	}
	return x.env.Base + path
}

// date writes an epoch millisecond date in the time zone of the person.
func (x *exec) date(ms int64) string {
	if ms <= 0 {
		return ""
	}
	return time.UnixMilli(ms).In(x.env.Loc).Format(time.RFC3339)
}

// when reads a date argument: RFC 3339, epoch milliseconds, "now", or a
// duration before now ("-2h", "-90m"). It returns epoch milliseconds, 0
// when absent.
func (x *exec) when(a args, name string) (int64, error) {
	s := strings.TrimSpace(a.str(name))
	switch {
	case s == "":
		return 0, nil
	case s == "now":
		return x.env.Now.UnixMilli(), nil
	case strings.HasPrefix(s, "-"):
		d, err := time.ParseDuration(s[1:])
		if err != nil || d <= 0 {
			return 0, fmt.Errorf("%s: expected a date (RFC 3339), now, or a duration before now such as -2h", name)
		}
		return x.env.Now.Add(-d).UnixMilli(), nil
	}
	if t, err := time.Parse(time.RFC3339, s); err == nil {
		return t.UnixMilli(), nil
	}
	var ms int64
	if _, err := fmt.Sscan(s, &ms); err == nil && ms > 0 {
		return ms, nil
	}
	return 0, fmt.Errorf("%s: expected a date (RFC 3339 with its offset), now, or a duration before now such as -2h", name)
}

// at adds the at= of a dated reading to q, and to the links.
func (x *exec) at(a args, q url.Values) error {
	ms, err := x.when(a, "at")
	if err != nil {
		return err
	}
	if ms > 0 {
		q.Set("at", fmt.Sprint(ms))
	}
	return nil
}

// cluster returns the cluster argument, or the only cluster when there is
// one and none is given.
func (x *exec) cluster(a args) (string, error) {
	if id := a.str("cluster"); id != "" {
		return id, nil
	}
	var list struct {
		Items []struct{ ID string }
	}
	if err := x.get("/clusters", nil, &list); err != nil {
		return "", err
	}
	if len(list.Items) == 1 {
		return list.Items[0].ID, nil
	}
	ids := make([]string, len(list.Items))
	for i, c := range list.Items {
		ids[i] = c.ID
	}
	return "", fmt.Errorf("cluster is required, one of: %s", strings.Join(ids, ", "))
}

// args are the arguments of a call, as decoded from JSON.
type args map[string]any

func (a args) str(name string) string {
	switch v := a[name].(type) {
	case string:
		return v
	case float64:
		// Every digit: epoch milliseconds given as a number must not come
		// out as 1.73e+12.
		return strconv.FormatFloat(v, 'f', -1, 64)
	}
	return ""
}

func (a args) num(name string) (float64, bool) {
	switch v := a[name].(type) {
	case float64:
		return v, true
	case string:
		var f float64
		if _, err := fmt.Sscan(v, &f); err == nil {
			return f, true
		}
	}
	return 0, false
}

// limit reads the limit argument within [1, hi], def when absent.
func (a args) limit(def, hi int) int {
	n, ok := a.num("limit")
	if !ok || n < 1 {
		return def
	}
	return min(int(n), hi)
}

func (a args) flag(name string) bool {
	v, _ := a[name].(bool)
	return v
}

// esc escapes one segment of a path.
func esc(s string) string { return url.PathEscape(s) }

// Schema helpers: an object of properties, some required.
func object(required []string, props map[string]any) map[string]any {
	o := map[string]any{"type": "object", "properties": props}
	if len(required) > 0 {
		o["required"] = required
	}
	return o
}

func prop(typ, desc string) map[string]any { return map[string]any{"type": typ, "description": desc} }

func enum(desc string, values ...string) map[string]any {
	return map[string]any{"type": "string", "description": desc, "enum": values}
}

// Common arguments.
var (
	argCluster = prop("string", "Id of the cluster (list_clusters); may be left out when there is only one.")
	argAt      = prop("string", "Date of the state to read, RFC 3339 with its offset, or a duration before now such as -2h; now when left out.")
	argLimit   = prop("integer", "How many items at most.")
	argOpen    = prop("boolean", "Also open the screen of this object for the person, in this same call: no open_screen after.")
)

// opening adds to an answer the screen it opens, when the model asked for it
// with open: the panel opens it as it opens that of open_screen.
func opening(a args, ans map[string]any, link string) map[string]any {
	if a.flag("open") {
		ans["opened_link"] = link
	}
	return ans
}

// fit puts items under key in ans, as many as keep the answer within its
// bound: long names (forty characters are common) would otherwise make a
// list of fifty fail, and the model ask again with fewer.
func fit[T any](ans map[string]any, key string, items []T) map[string]any {
	n := len(items)
	for {
		ans[key] = items[:n]
		if b, err := json.Marshal(ans); err != nil || len(b) <= MaxResult-256 || n == 0 {
			break
		}
		n = n * 3 / 4
	}
	if n < len(items) {
		ans["cut"] = fmt.Sprintf("%d more items left out to fit the answer: narrow the filter for the rest", len(items)-n)
	}
	return ans
}

// fitClose is fit leaving out one item at a time, not a quarter of them: for a short list of long rows, which a few
// bytes more would otherwise cut by far more than they take.
func fitClose[T any](ans map[string]any, key string, items []T) map[string]any {
	n := len(items)
	for ; ; n-- {
		ans[key] = items[:n]
		if b, err := json.Marshal(ans); err != nil || len(b) <= MaxResult-256 || n == 0 {
			break
		}
	}
	if n < len(items) {
		ans["cut"] = fmt.Sprintf("%d more items left out to fit the answer: narrow the filter for the rest", len(items)-n)
	}
	return ans
}

// top keeps the n first items of a list.
func top[T any](items []T, n int) []T {
	if len(items) > n {
		return items[:n]
	}
	return items
}

// sortedKeys returns the keys of m in order.
func sortedKeys[V any](m map[string]V) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}
