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
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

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
	return &Client{rest: rest, addresses: len(cfg.URLs), passwords: map[string]passwordNames{}, secret: secret}, nil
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

// get reads path from the first address that answers.
func (c *Client) get(ctx context.Context, path string, out any) error {
	return c.do(ctx, http.MethodGet, path, nil, out)
}

// do sends a request to the first address that answers. It is for the reads, which asked twice
// do no harm; what changes Connect goes through write, which is not sent again.
func (c *Client) do(ctx context.Context, method, path string, body []byte, out any) error {
	status, data, err := c.rest.Do(ctx, method, path, body)
	var down *restclient.Down
	switch {
	case errors.As(err, &down):
		return &Error{Message: down.Message}
	case err != nil:
		return err
	}
	return answer(status, data, out)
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
	var secrets []string
	if info != nil {
		c.Type = info.Type
		var names []string
		names, c.TypesKnown = cl.passwordNamesKnown(ctx, info.Config)
		c.Config, secrets = maskWith(info.Config, names)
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
	if err := c.get(ctx, "/connectors?expand=status&expand=info", &all); err != nil {
		return nil, err
	}
	out := make([]Connector, 0, len(all))
	for name, one := range all {
		out = append(out, c.build(ctx, name, one.Status, one.Info))
	}
	slices.SortFunc(out, func(a, b Connector) int { return strings.Compare(a.Name, b.Name) })
	return out, nil
}

// Connector reads one connector: its description and its status.
func (c *Client) Connector(ctx context.Context, name string) (Connector, error) {
	var info infoJSON
	if err := c.get(ctx, "/connectors/"+segment(name), &info); err != nil {
		return Connector{}, err
	}
	var st statusJSON
	if err := c.get(ctx, "/connectors/"+segment(name)+"/status", &st); err != nil {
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
	if err := c.get(ctx, "/connectors/"+segment(name)+"/topics", &raw); err != nil {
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
	return c.write(ctx, http.MethodPut, "/connectors/"+segment(name)+"/pause", nil, nil)
}

// Resume asks Connect to resume a connector that is paused (or stopped) and its tasks.
func (c *Client) Resume(ctx context.Context, name string) error {
	return c.write(ctx, http.MethodPut, "/connectors/"+segment(name)+"/resume", nil, nil)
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
	return c.write(ctx, http.MethodPost, path, nil, nil)
}

// RestartTask asks Connect to restart one task of a connector.
func (c *Client) RestartTask(ctx context.Context, name string, id int) error {
	return c.write(ctx, http.MethodPost, "/connectors/"+segment(name)+"/tasks/"+strconv.Itoa(id)+"/restart", nil, nil)
}

// --- the secrets -----------------------------------------------------------------

// Masked is what takes the place of a value that is not shown.
const Masked = "********"

// sensitiveWords are the words that make the name of a setting one of a secret.
var sensitiveWords = []string{"password", "pwd", "passwd", "secret", "token", "credential", "jaas"}

// Sensitive says whether the value of a setting of that name is a secret: the
// name holds password, pwd, passwd, secret, token, credential or jaas, whatever the case.
func Sensitive(name string) bool {
	name = strings.ToLower(name)
	for _, w := range sensitiveWords {
		if strings.Contains(name, w) {
			return true
		}
	}
	return false
}

// reference is a value that points at a secret and is not one: ${file:...},
// the reference to a config provider.
var reference = regexp.MustCompile(`^\$\{[^}]*\}$`)

// userinfo is the password of an address such as scheme://user:password@host.
var userinfo = regexp.MustCompile(`(\b[A-Za-z][A-Za-z0-9+.-]*://[^/\s:@]+:)([^/\s@]+)@`)

// oracle is the password of an address of the Oracle driver, jdbc:oracle:thin:user/password@host
// (also jdbc:oracle:thin:user/password@//host:1521/service), which has no ://.
var oracle = regexp.MustCompile(`(?i)(\bjdbc:oracle:[a-z0-9]+:[^/\s@:]+/)([^@\s]+)@`)

// inValue is a secret written inside a value, as name=value or name: value: the
// parameters of a JDBC address (password=..., sslpassword=...), a login line
// (password="..."). It has no word boundary before the name, which may end a longer
// word (trustStorePassword); a value that merely holds the word, such as
// token.endpoint=https://..., has no = or : after it and stays.
var inValue = regexp.MustCompile(`(?i)(password|passwd|pwd|secret|token|credentials?)(["']?\s*[=:]\s*["']?)([^\s"',;&)]+)`)

// minSecret is the shortest secret that is looked for in the traces: a shorter
// one would mask words.
const minSecret = 4

// MaskConfig copies a configuration with its secrets hidden: the value of a setting
// whose name is sensitive (except a ${...} reference, which is shown as it is),
// and, in any other setting, the passwords written inside the value (the address
// with credentials, the parameters of a JDBC address, the Oracle form). It
// gives the secrets it hid, so that the traces can be cleaned of them. A secret
// found in a value may mask more than it should, such as the text after a
// "password:" in a sentence: better than a leak.
func MaskConfig(cfg map[string]string) (map[string]string, []string) {
	if cfg == nil {
		return nil, nil
	}
	out := make(map[string]string, len(cfg))
	var secrets []string
	for k, v := range cfg {
		switch {
		case v == "" || reference.MatchString(v):
		case Sensitive(k):
			secrets = append(secrets, v)
			v = Masked
		default:
			v = userinfo.ReplaceAllStringFunc(v, func(m string) string {
				sub := userinfo.FindStringSubmatch(m)
				secrets = append(secrets, sub[2])
				return sub[1] + Masked + "@"
			})
			v = oracle.ReplaceAllStringFunc(v, func(m string) string {
				sub := oracle.FindStringSubmatch(m)
				secrets = append(secrets, sub[2])
				return sub[1] + Masked + "@"
			})
			v = inValue.ReplaceAllStringFunc(v, func(m string) string {
				sub := inValue.FindStringSubmatch(m)
				if sub[3] == Masked || reference.MatchString(sub[3]) {
					return m
				}
				secrets = append(secrets, sub[3])
				return sub[1] + sub[2] + Masked
			})
		}
		out[k] = v
	}
	return out, secrets
}

// hideIn takes the secrets out of a text that Connect wrote: the values that were sent as
// secrets, the credentials of an address (scheme://user:password@host, the Oracle form) and
// what is written as password=...
func hideIn(text string, secrets []string) string {
	for _, s := range secrets {
		if len(s) >= minSecret {
			text = strings.ReplaceAll(text, s, Masked)
		}
	}
	text = userinfo.ReplaceAllString(text, "${1}"+Masked+"@")
	text = oracle.ReplaceAllString(text, "${1}"+Masked+"@")
	return inline.ReplaceAllString(text, "${1}${2}"+Masked)
}

// inline is a secret written in a trace as name=value or name: value.
var inline = regexp.MustCompile(`(?i)\b(password|passwd|pwd|secret|token|credentials?)(["']?\s*[=:]\s*["']?)([^\s"',;&)]+)`)

// scrub takes the secrets out of a trace: the values of the configuration that were
// hidden, and what is written as password=...; then it cuts it to maxTrace.
func scrub(trace string, secrets []string) string {
	if trace == "" {
		return ""
	}
	for _, s := range secrets {
		if len(s) >= minSecret {
			trace = strings.ReplaceAll(trace, s, Masked)
		}
	}
	trace = inline.ReplaceAllString(trace, "${1}${2}"+Masked)
	if len(trace) > maxTrace {
		cut := maxTrace
		for cut > 0 && !utf8.RuneStart(trace[cut]) {
			cut--
		}
		trace = trace[:cut] + "…"
	}
	return trace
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
