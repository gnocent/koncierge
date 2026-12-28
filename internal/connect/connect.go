// Package connect is the client of a Kafka Connect cluster, joined by its REST
// API: the connectors with their state, their tasks (worker, state, trace) and
// their configuration, and the topics a connector works on. Several addresses
// can be given and are tried in turn: any worker answers for the whole cluster.
//
// A configuration is never handed out as the cluster gave it: the values whose
// name says they are secrets, or that the plugin of the connector types PASSWORD, are
// masked here, before they leave the client, so that nothing downstream (the API, the
// journal, the history, the alerts, the assistant) can see them.
package connect

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"net/http"
	"net/url"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"koncierge/internal/config"
	"koncierge/internal/restclient"
)

// maxTrace bounds the trace of a failure, which is a Java stack: the cause is at
// its start and at the end of its "Caused by" lines.
const maxTrace = 16 << 10

// The states of a connector or of a task, as Connect names them.
const (
	Running    = "RUNNING"
	Paused     = "PAUSED"
	Failed     = "FAILED"
	Stopped    = "STOPPED"
	Unassigned = "UNASSIGNED"
)

// The kinds of connector.
const (
	Source = "source"
	Sink   = "sink"
)

// classKey is the setting that names the class of a connector.
const classKey = "connector.class"

// Info is what the root of the API says of the cluster.
type Info struct {
	Version        string `json:"version"`
	Commit         string `json:"commit"`
	KafkaClusterID string `json:"kafka_cluster_id"`
}

// Task is a task of a connector, as the status says it.
type Task struct {
	ID     int    `json:"id"`
	State  string `json:"state"`
	Worker string `json:"worker_id"`
	// Trace is the stack of the failure, when it failed.
	Trace string `json:"trace,omitempty"`
}

// Connector is a connector with its state. Config is masked (see MaskConfig), and the
// traces do not hold the secrets of the configuration.
type Connector struct {
	Name string
	// Type is Source or Sink.
	Type  string
	Class string
	// State is the one of the connector itself; its tasks have their own.
	State  string
	Worker string
	Trace  string
	Tasks  []Task
	Config map[string]string
	// TypesKnown says that the plugin of the class was asked which settings are passwords, so that Config is masked for
	// good: with false (the plugin does not answer, the class is not installed) only the names and the shapes of the
	// values were masked, and a password that its name does not give away may be in Config.
	TypesKnown bool
}

// Failed says whether the connector, or one of its tasks, is in the state FAILED.
func (c Connector) Failed() bool { return c.FailedTasks() > 0 || c.State == Failed }

// FailedTasks counts the tasks in the state FAILED.
func (c Connector) FailedTasks() int {
	n := 0
	for _, t := range c.Tasks {
		if t.State == Failed {
			n++
		}
	}
	return n
}

// Error is what Connect answered, or why no address did (Status 0).
type Error struct {
	Status  int
	Message string
	// Unknown says that a write was sent and its outcome was not heard (the time ran out, the
	// address dropped it): Connect may have done it, and the state is to be read again.
	Unknown bool
	// names says that the message, before it was masked, spoke of a connector (see Unsupported).
	names bool
}

func (e *Error) Error() string {
	if e.Status == 0 {
		return e.Message
	}
	s := fmt.Sprintf("Kafka Connect: HTTP %d", e.Status)
	if e.Message != "" {
		s += ": " + e.Message
	}
	return s
}

// NotFound says that Connect has no such connector (or no such route: a cluster
// older than the route says the same).
func NotFound(err error) bool {
	var e *Error
	return errors.As(err, &e) && e.Status == http.StatusNotFound
}

// Unreachable says that no address answered: Connect was not asked, or not heard.
func Unreachable(err error) bool {
	var e *Error
	return errors.As(err, &e) && e.Status == 0 && !e.Unknown
}

// StateUnknown says that a write was sent and that what came of it was not heard: the
// connector is to be read again, not the write sent again.
func StateUnknown(err error) bool {
	var e *Error
	return errors.As(err, &e) && e.Unknown
}

// Client talks to one Connect cluster. It is safe for concurrent use.
type Client struct {
	rest *restclient.Client
	// addresses is how many the cluster has: a write probes them only when there are several.
	addresses int

	mu sync.Mutex
	// passwords holds, by class of connector, the settings that its plugin types PASSWORD (see
	// passwordNames).
	passwords map[string]passwordNames
	// secret holds, in lower case, the names that the configuration of the cluster gives as
	// secrets besides the others (secret_settings).
	secret map[string]bool
	// hidden holds, by connector, the secrets of its configuration as it was last read or sent, and those that they
	// replaced, which the trace of a task that failed before may show: what Connect says of the
	// connector afterwards (a refusal, a restart that fails) is cleaned of them.
	hidden map[string]kept
	// told counts what was kept in hidden.
	told int
}

// kept are the secrets of a connector: those of its configuration, then those that they replaced.
type kept struct {
	secrets [2][]string
	// at is the count of told when they were kept last.
	at int
}

// passwordNames are the settings of a class that its plugin types PASSWORD, as they were
// read, until when they are valid.
type passwordNames struct {
	names []string
	// until is when to ask again; zero for a reading that holds as long as the client lives.
	until time.Time
}

// retryAfter is how long a class whose plugin could not be asked is left alone before it is
// asked again, so that a plugin that does not answer is not asked at every reading.
const retryAfter = time.Minute

// New builds the client of a Connect cluster. A nil transport is the network,
// with the TLS settings of the configuration; a simulated Connect gives its own,
// which serves without any network.
func New(cfg config.Connect, rt http.RoundTripper) (*Client, error) {
	opts := restclient.Options{
		Label: "Kafka Connect", Where: "connect " + cfg.Name, URLs: cfg.URLs,
		Username: cfg.Username, Password: cfg.Password, Token: cfg.Token, TLS: cfg.TLS,
		Accept: "application/json", ContentType: "application/json",
	}
	rest, err := restclient.New(opts, rt)
	if err != nil {
		return nil, err
	}
	secret := make(map[string]bool, len(cfg.SecretSettings))
	for _, name := range cfg.SecretSettings {
		secret[strings.ToLower(name)] = true
	}
	return &Client{rest: rest, addresses: len(cfg.URLs), passwords: map[string]passwordNames{}, secret: secret, hidden: map[string]kept{}}, nil
}

// hide keeps the secrets of a connector for what is said of it later, and hiddenOf gives them. What it gives back undoes
// it: a change that Connect refused is none, and the secret replaced before it is still looked for.
func (c *Client) hide(name string, secrets []string) (undo func()) {
	c.mu.Lock()
	defer c.mu.Unlock()
	secrets = slices.Clone(secrets)
	slices.Sort(secrets) // they come in the order of a map
	was := c.hidden[name].secrets
	c.told++
	if slices.Equal(was[0], secrets) {
		c.hidden[name] = kept{was, c.told}
		return func() {}
	}
	c.hidden[name] = kept{[2][]string{secrets, was[0]}, c.told}
	return func() {
		c.mu.Lock()
		defer c.mu.Unlock()
		// A reading, or another change, may have come since: what it kept stays, first.
		now := c.hidden[name]
		var left [][]string
		for _, l := range [][]string{now.secrets[0], now.secrets[1], was[0], was[1]} {
			if !slices.Equal(l, secrets) && !slices.ContainsFunc(left, func(o []string) bool { return slices.Equal(o, l) }) {
				left = append(left, l)
			}
		}
		now.secrets = [2][]string{}
		copy(now.secrets[:], left)
		c.hidden[name] = now
	}
}

func (c *Client) hiddenOf(name string) []string {
	c.mu.Lock()
	defer c.mu.Unlock()
	was := c.hidden[name].secrets
	return slices.Concat(was[0], was[1])
}

// named gives the settings of cfg that the configuration of the cluster says are secrets
// (secret_settings): the same names, the case not mattering, as they are written in cfg.
func (c *Client) named(cfg map[string]string) []string {
	var out []string
	for k := range cfg {
		if c.secret[strings.ToLower(k)] {
			out = append(out, k)
		}
	}
	sort.Strings(out)
	return out
}

// OnCert has f told of the chain that the https answers of Connect showed (see restclient.Client.OnCert).
func (c *Client) OnCert(f restclient.CertSeen) { c.rest.OnCert(f) }

// passwordNames gives the settings of the configuration cfg of a connector that are secrets
// without their name saying it: those that the cluster names (secret_settings, see named), and
// those that the plugin of the class of cfg types PASSWORD, whatever their name: what a name says
// is not enough (azblob.account.key, snowflake.private.key). The types are asked of the plugin
// once by class for as long as the client lives (the validation of the class alone, see Fields).
// When the plugin cannot be asked (the class is not installed, the validation fails) the types
// are not known: the named settings and those whose name is sensitive are masked alone, and the
// class is asked again after retryAfter, not at every reading. A reading that ended with the
// context is not kept.
func (c *Client) passwordNames(ctx context.Context, cfg map[string]string) []string {
	names, _ := c.passwordNamesKnown(ctx, cfg)
	return names
}

// passwordNamesKnown is passwordNames, saying too whether the types of the class are known.
func (c *Client) passwordNamesKnown(ctx context.Context, cfg map[string]string) ([]string, bool) {
	typed, known := c.typed(ctx, cfg[classKey])
	return append(typed, c.named(cfg)...), known
}

// typed gives the settings of a class that its plugin types PASSWORD (see passwordNames), and whether the plugin said.
func (c *Client) typed(ctx context.Context, class string) ([]string, bool) {
	if class == "" {
		return nil, true
	}
	c.mu.Lock()
	known, ok := c.passwords[class]
	c.mu.Unlock()
	if ok && (known.until.IsZero() || time.Now().Before(known.until)) {
		return slices.Clone(known.names), known.until.IsZero()
	}
	fields, err := c.Fields(ctx, class)
	if err != nil {
		if ctx.Err() == nil {
			c.mu.Lock()
			c.passwords[class] = passwordNames{until: time.Now().Add(retryAfter)}
			c.mu.Unlock()
		}
		return nil, false
	}
	var names []string
	for _, f := range fields {
		if f.Type == PasswordType {
			names = append(names, f.Name)
		}
	}
	c.mu.Lock()
	c.passwords[class] = passwordNames{names: names}
	c.mu.Unlock()
	return slices.Clone(names), true
}

// get reads path from the first address that answers. The reason of a refusal is cleaned of secrets.
func (c *Client) get(ctx context.Context, path string, out any, secrets ...string) error {
	return c.do(ctx, http.MethodGet, path, nil, out, secrets...)
}

// Right after a change, the workers are about to share the connectors out again: until they do, a fraction of a second later, a
// read is answered 500 with rebalanceSoon. It is asked again, rebalanceTries times at most.
const (
	rebalanceSoon  = "a rebalance is expected"
	rebalanceTries = 6
	rebalancePause = 300 * time.Millisecond
)

// do sends a request to the first address that answers. It is for the reads, which asked twice
// do no harm; what changes Connect goes through write, which is not sent again.
func (c *Client) do(ctx context.Context, method, path string, body []byte, out any, secrets ...string) error {
	for try := 1; ; try++ {
		status, data, err := c.rest.Do(ctx, method, path, body)
		var down *restclient.Down
		switch {
		case errors.As(err, &down):
			return &Error{Message: hideIn(down.Message, secrets)}
		case err != nil:
			return err
		}
		if status >= 400 && try < rebalanceTries && bytes.Contains(data, []byte(rebalanceSoon)) {
			select {
			case <-time.After(rebalancePause):
				continue
			case <-ctx.Done():
			}
		}
		return answer(status, data, out, secrets...)
	}
}

// answer decodes a successful answer into out, or turns the error of Connect
// ({"error_code": 404, "message": "..."}) into an Error. A nil out leaves the
// answer unread. The reason of a refusal is cleaned of the secrets that were sent
// (secrets), of the credentials of an address and of what is written as password=...
func answer(status int, data []byte, out any, secrets ...string) error {
	if status >= 200 && status < 300 {
		if out == nil || len(bytes.TrimSpace(data)) == 0 {
			return nil
		}
		if err := json.Unmarshal(data, out); err != nil {
			return &Error{Status: status, Message: "the answer is not what the API says (" + err.Error() + ")"}
		}
		return nil
	}
	e := &Error{Status: status}
	var body struct {
		Message string `json:"message"`
	}
	if json.Unmarshal(data, &body) == nil && body.Message != "" {
		e.Message = body.Message
	} else if text := strings.Join(strings.Fields(string(data)), " "); text != "" {
		e.Message = text
	}
	e.names = strings.Contains(strings.ToLower(e.Message), "connector")
	// The refusal of an action goes to the audit trail: no secret goes with it.
	e.Message = hideIn(e.Message, secrets)
	if len(e.Message) > 300 {
		e.Message = e.Message[:300] + "…"
	}
	return e
}

var segment = url.PathEscape

// --- what Connect says -----------------------------------------------------------

// statusJSON is the status of a connector, as the API gives it.
type statusJSON struct {
	Name      string `json:"name"`
	Type      string `json:"type"`
	Connector struct {
		State  string `json:"state"`
		Worker string `json:"worker_id"`
		Trace  string `json:"trace"`
	} `json:"connector"`
	Tasks []Task `json:"tasks"`
}

// infoJSON is a connector as the API describes it: its configuration, its type.
type infoJSON struct {
	Name   string            `json:"name"`
	Type   string            `json:"type"`
	Config map[string]string `json:"config"`
}

// build joins what the status and the description say of a connector, masking
// the secrets of its configuration (by name or by the type of the plugin) and of its traces.
func (cl *Client) build(ctx context.Context, name string, st *statusJSON, info *infoJSON) Connector {
	c := Connector{Name: name}
	secrets := cl.hiddenOf(name)
	if info != nil {
		c.Type = info.Type
		var names []string
		names, c.TypesKnown = cl.passwordNamesKnown(ctx, info.Config)
		c.Config, secrets = maskWith(info.Config, names)
		cl.hide(name, secrets)
		secrets = cl.hiddenOf(name)
		c.Class = c.Config[classKey]
	}
	if st != nil {
		c.Type = cmp.Or(st.Type, c.Type)
		c.State, c.Worker = st.Connector.State, st.Connector.Worker
		c.Trace = scrub(st.Connector.Trace, secrets)
		for _, t := range st.Tasks {
			t.Trace = scrub(t.Trace, secrets)
			c.Tasks = append(c.Tasks, t)
		}
		slices.SortFunc(c.Tasks, func(a, b Task) int { return a.ID - b.ID })
	}
	return c
}

// Info reads the version of the cluster.
func (c *Client) Info(ctx context.Context) (Info, error) {
	var out Info
	err := c.get(ctx, "/", &out)
	return out, err
}

// Connectors lists the connectors with their state, their tasks and their
// configuration (masked), by name. It is one call, however many there are.
func (c *Client) Connectors(ctx context.Context) ([]Connector, error) {
	var all map[string]struct {
		Status *statusJSON `json:"status"`
		Info   *infoJSON   `json:"info"`
	}
	c.mu.Lock()
	asked := c.told
	c.mu.Unlock()
	if err := c.get(ctx, "/connectors?expand=status&expand=info", &all); err != nil {
		return nil, err
	}
	out := make([]Connector, 0, len(all))
	for name, one := range all {
		out = append(out, c.build(ctx, name, one.Status, one.Info))
	}
	slices.SortFunc(out, func(a, b Connector) int { return strings.Compare(a.Name, b.Name) })
	// The secrets of a connector that is no more are not kept; one that was created since the list was asked for is not in it.
	c.mu.Lock()
	maps.DeleteFunc(c.hidden, func(name string, k kept) bool { _, ok := all[name]; return !ok && k.at <= asked })
	c.mu.Unlock()
	return out, nil
}

// Connector reads one connector: its description and its status.
func (c *Client) Connector(ctx context.Context, name string) (Connector, error) {
	var info infoJSON
	if err := c.get(ctx, "/connectors/"+segment(name), &info, c.hiddenOf(name)...); err != nil {
		return Connector{}, err
	}
	var st statusJSON
	if err := c.get(ctx, "/connectors/"+segment(name)+"/status", &st, c.hiddenOf(name)...); err != nil {
		return Connector{}, err
	}
	return c.build(ctx, name, &st, &info), nil
}

// Topics lists the topics a connector has worked on since it started (or since
// they were reset), sorted. A cluster that is older than the route answers 404,
// as it does for a connector it does not have.
func (c *Client) Topics(ctx context.Context, name string) ([]string, error) {
	var raw map[string]struct {
		Topics []string `json:"topics"`
	}
	if err := c.get(ctx, "/connectors/"+segment(name)+"/topics", &raw, c.hiddenOf(name)...); err != nil {
		return nil, err
	}
	out := slices.Clone(raw[name].Topics)
	slices.Sort(out)
	return out, nil
}

// --- what is asked of Connect ----------------------------------------------------

// Pause asks Connect to pause a connector and its tasks that run. Connect answers
// 202: the state changes a moment later, as the status shows. Like every request that changes
// Connect it is sent to one address and not sent again (see write).
func (c *Client) Pause(ctx context.Context, name string) error {
	return c.write(ctx, http.MethodPut, "/connectors/"+segment(name)+"/pause", nil, c.hiddenOf(name))
}

// Resume asks Connect to resume a connector that is paused (or stopped) and its tasks.
func (c *Client) Resume(ctx context.Context, name string) error {
	return c.write(ctx, http.MethodPut, "/connectors/"+segment(name)+"/resume", nil, c.hiddenOf(name))
}

// Restart asks Connect to restart a connector: its instance alone; with
// includeTasks its tasks too; with onlyFailed too only what failed, the instance
// itself if it failed and the tasks that failed. Connect answers 204 for the
// instance alone and 202 for the rest, the work going on afterwards.
func (c *Client) Restart(ctx context.Context, name string, includeTasks, onlyFailed bool) error {
	path := "/connectors/" + segment(name) + "/restart"
	var query []string
	if includeTasks {
		query = append(query, "includeTasks=true")
	}
	if onlyFailed {
		query = append(query, "onlyFailed=true")
	}
	if len(query) > 0 {
		path += "?" + strings.Join(query, "&")
	}
	return c.write(ctx, http.MethodPost, path, nil, c.hiddenOf(name))
}

// RestartTask asks Connect to restart one task of a connector.
func (c *Client) RestartTask(ctx context.Context, name string, id int) error {
	return c.write(ctx, http.MethodPost, "/connectors/"+segment(name)+"/tasks/"+strconv.Itoa(id)+"/restart", nil, c.hiddenOf(name))
}

// TraceStart gives the start of a trace in a few words: its first line, which
// names the failure, and the last of its "Caused by" lines, which names the
// cause. At most 300 characters.
func TraceStart(trace string) string {
	lines := strings.Split(strings.TrimSpace(trace), "\n")
	first := strings.TrimSpace(lines[0])
	if first == "" {
		return ""
	}
	for i := len(lines) - 1; i > 0; i-- {
		if cause, ok := strings.CutPrefix(strings.TrimSpace(lines[i]), "Caused by: "); ok {
			first += " ← " + cause
			break
		}
	}
	if r := []rune(first); len(r) > 300 {
		first = string(r[:299]) + "…"
	}
	return first
}

// Group names the consumer group of a sink: the one it sets, connect-<name> by default. Empty for a source.
func (c Connector) Group() string {
	if c.Type != Sink {
		return ""
	}
	return cmp.Or(c.Config["consumer.override.group.id"], "connect-"+c.Name)
}
