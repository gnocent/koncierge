package fake

import (
	"cmp"
	"encoding/json"
	"fmt"
	"maps"
	"net/http"
	"slices"
	"sort"
	"strconv"
	"strings"
)

// What changes a connector: the plugins that can be created, the validation of a
// configuration by a plugin, the creation (409 for a name that exists), the replacement
// of a configuration (which creates the connector when there is none, as Connect does) and
// the removal. A configuration that a plugin finds invalid is refused with the codes and the
// words of Connect, which say the values that were sent.

// Field is a setting of a plugin.
type Field struct {
	Name string
	// Type is the one of Connect: STRING, INT, BOOLEAN, LIST, CLASS, PASSWORD...
	Type     string
	Required bool
	Default  string
	// Doc and Group are what the plugin says of the setting; the group is Common by default.
	Doc, Group string
}

// Plugin is a connector that the cluster can create: its class, its type (source or sink)
// and the settings that its validation weighs, besides those that every connector has.
type Plugin struct {
	Class, Type, Version string
	Fields               []Field
}

// common are the settings that every connector has.
var common = []Field{
	{Name: "name", Type: "STRING", Required: true},
	{Name: "connector.class", Type: "STRING", Required: true},
	{Name: "tasks.max", Type: "INT", Default: "1"},
	{Name: "key.converter", Type: "CLASS"},
	{Name: "value.converter", Type: "CLASS"},
}

// addDefaultPlugins gives the cluster the plugins of its distribution (the file connectors) and
// the JDBC ones that Demo uses.
func (c *Connect) addDefaultPlugins() {
	c.plugins = []Plugin{
		{Class: "org.apache.kafka.connect.file.FileStreamSinkConnector", Type: "sink", Version: c.version, Fields: []Field{
			{Name: "file", Type: "STRING"}, {Name: "topics", Type: "LIST"},
		}},
		{Class: "org.apache.kafka.connect.file.FileStreamSourceConnector", Type: "source", Version: c.version, Fields: []Field{
			{Name: "file", Type: "STRING", Doc: "Source filename. If not specified, the standard input will be used."},
			{Name: "topic", Type: "STRING", Required: true, Doc: "The topic to publish data to."}, {Name: "batch.size", Type: "INT", Default: "2000"},
		}},
		{Class: "io.confluent.connect.jdbc.JdbcSinkConnector", Type: "sink", Version: "10.7.4", Fields: []Field{
			{Name: "connection.url", Type: "STRING", Required: true}, {Name: "connection.user", Type: "STRING"},
			{Name: "connection.password", Type: "PASSWORD"}, {Name: "insert.mode", Type: "STRING", Default: "insert"}, {Name: "topics", Type: "LIST"},
		}},
		{Class: "io.confluent.connect.jdbc.JdbcSourceConnector", Type: "source", Version: "10.7.4", Fields: []Field{
			{Name: "connection.url", Type: "STRING", Required: true}, {Name: "connection.user", Type: "STRING"},
			{Name: "connection.password", Type: "PASSWORD"}, {Name: "mode", Type: "STRING"}, {Name: "topic.prefix", Type: "STRING"},
		}},
		{Class: "io.confluent.connect.s3.S3SinkConnector", Type: "sink", Version: "10.5.13", Fields: []Field{
			{Name: "s3.bucket.name", Type: "STRING", Required: true}, {Name: "s3.region", Type: "STRING", Default: "us-west-2"},
			{Name: "aws.secret.access.key", Type: "PASSWORD"}, {Name: "flush.size", Type: "INT"}, {Name: "storage.class", Type: "CLASS"},
			{Name: "format.class", Type: "CLASS"}, {Name: "topics", Type: "LIST"},
		}},
		{Class: "io.confluent.connect.elasticsearch.ElasticsearchSinkConnector", Type: "sink", Version: "14.0.12", Fields: []Field{
			{Name: "connection.url", Type: "LIST", Required: true}, {Name: "key.ignore", Type: "BOOLEAN", Default: "false"}, {Name: "topics", Type: "LIST"},
		}},
	}
}

// Distribution gives a cluster the plugins of another datacenter: every cluster but "main" runs Elasticsearch 14.1.0 and has no S3 sink,
// so that two simulated Connect clusters differ in a version and in a plugin (the comparison of the plugins, e2e).
func (c *Connect) Distribution(name string) {
	if name == "main" {
		return
	}
	defer c.lock()()
	c.plugins = slices.DeleteFunc(c.plugins, func(x Plugin) bool { return strings.HasSuffix(x.Class, ".S3SinkConnector") })
	for i := range c.plugins {
		if strings.HasSuffix(c.plugins[i].Class, ".ElasticsearchSinkConnector") {
			c.plugins[i].Version = "14.1.0"
		}
	}
}

// AddPlugin makes a plugin available, a class that it had being replaced: for a test that
// needs a setting of a type that the default ones do not have.
func (c *Connect) AddPlugin(p Plugin) {
	defer c.lock()()
	c.plugins = slices.DeleteFunc(c.plugins, func(x Plugin) bool { return x.Class == p.Class })
	c.plugins = append(c.plugins, p)
}

// Config gives the configuration of a connector as it is held, secrets in clear: what a test
// checks that a write did not lose.
func (c *Connect) Config(name string) (map[string]string, bool) {
	defer c.lock()()
	cn := c.conns[name]
	if cn == nil {
		return nil, false
	}
	return maps.Clone(cn.config), true
}

func (c *Connect) pluginNamed(class string) *Plugin {
	for i, p := range c.plugins {
		if p.Class == class || strings.HasSuffix(p.Class, "."+class) || strings.TrimSuffix(p.Class[strings.LastIndex(p.Class, ".")+1:], "Connector") == class {
			return &c.plugins[i]
		}
	}
	return nil
}

func (c *Connect) listPlugins(w http.ResponseWriter, req *http.Request) {
	defer c.lock()()
	type one struct {
		Class   string `json:"class"`
		Type    string `json:"type"`
		Version string `json:"version"`
	}
	out := []one{}
	for _, p := range c.plugins {
		out = append(out, one{p.Class, p.Type, p.Version})
	}
	// What is not a connector (a converter, a transformation) is listed when connectorsOnly=false.
	if req.URL.Query().Get("connectorsOnly") == "false" {
		out = append(out, one{"org.apache.kafka.connect.json.JsonConverter", "converter", c.version})
	}
	reply(w, http.StatusOK, out)
}

// definitions are the settings that a plugin validates, the common ones first.
func (p *Plugin) definitions() []Field { return append(slices.Clone(common), p.Fields...) }

// check validates a configuration for a plugin, as Connect does: a message for each setting
// that is missing or does not read as its type, in the words of Connect, with the value sent.
func (p *Plugin) check(cfg map[string]string) map[string][]string {
	errs := map[string][]string{}
	for _, f := range p.definitions() {
		v, set := cfg[f.Name]
		if (!set || v == "") && f.Required && f.Default == "" {
			errs[f.Name] = append(errs[f.Name], fmt.Sprintf("Missing required configuration %q which has no default value.", f.Name))
			continue
		}
		if !set || v == "" {
			continue
		}
		switch f.Type {
		case "INT", "LONG":
			if _, err := strconv.ParseInt(v, 10, 64); err != nil {
				errs[f.Name] = append(errs[f.Name], fmt.Sprintf("Invalid value %s for configuration %s: Not a number of type %s", v, f.Name, f.Type))
			} else if f.Name == "tasks.max" && v == "0" {
				errs[f.Name] = append(errs[f.Name], "Value must be at least 1")
			}
		case "BOOLEAN":
			if v != "true" && v != "false" {
				errs[f.Name] = append(errs[f.Name], fmt.Sprintf("Invalid value %s for configuration %s: Expected value to be either true or false", v, f.Name))
			}
		}
	}
	return errs
}

// configInfo is the answer of a validation: for each setting its definition and its value, the
// value of a PASSWORD hidden by Connect, the others as they were sent.
func (c *Connect) configInfo(p *Plugin, cfg map[string]string) map[string]any {
	errs := p.check(cfg)
	configs := []map[string]any{}
	count := 0
	for i, f := range p.definitions() {
		var def, val any
		if f.Default != "" {
			def = f.Default
		}
		if v, set := cfg[f.Name]; set {
			val = v
			if f.Type == "PASSWORD" && v != "" {
				val = "[hidden]"
			}
		}
		if f.Type == "PASSWORD" && def != nil {
			def = "[hidden]"
		}
		e := errs[f.Name]
		if e == nil {
			e = []string{}
		}
		count += len(e)
		configs = append(configs, map[string]any{
			"definition": map[string]any{"name": f.Name, "type": f.Type, "required": f.Required && f.Default == "", "default_value": def, "importance": "HIGH",
				"documentation": f.Doc, "group": cmp.Or(f.Group, "Common"), "width": "MEDIUM", "display_name": f.Name, "dependents": []string{}, "order": i + 1},
			"value": map[string]any{"name": f.Name, "value": val, "recommended_values": []string{}, "errors": e, "visible": true},
		})
	}
	return map[string]any{"name": p.Class[strings.LastIndex(p.Class, ".")+1:], "error_count": count, "groups": []string{"Common"}, "configs": configs}
}

func (c *Connect) validate(w http.ResponseWriter, req *http.Request) {
	defer c.lock()()
	class := req.PathValue("class")
	p := c.pluginNamed(class)
	if p == nil {
		fail(w, http.StatusBadRequest, "Failed to find any class that implements Connector and which name matches %s", class)
		return
	}
	var cfg map[string]string
	if err := json.NewDecoder(req.Body).Decode(&cfg); err != nil {
		fail(w, http.StatusBadRequest, "the configuration is not a JSON object of strings")
		return
	}
	reply(w, http.StatusOK, c.configInfo(p, cfg))
}

// javaMap writes a configuration as Connect does in its messages, {a=b, c=d}: with the secrets
// in it, as the real one does.
func javaMap(cfg map[string]string) string {
	keys := make([]string, 0, len(cfg))
	for k := range cfg {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	parts := make([]string, len(keys))
	for i, k := range keys {
		parts[i] = k + "=" + cfg[k]
	}
	return "{" + strings.Join(parts, ", ") + "}"
}

// invalid says why a configuration cannot make a connector, answering the error itself:
// no class, an unknown one, or errors of the plugin. It gives the plugin when there is none.
func (c *Connect) invalid(w http.ResponseWriter, cfg map[string]string) *Plugin {
	class := cfg["connector.class"]
	if class == "" {
		fail(w, http.StatusBadRequest, "Connector config %s contains no connector type", javaMap(cfg))
		return nil
	}
	p := c.pluginNamed(class)
	if p == nil {
		fail(w, http.StatusBadRequest, "Failed to find any class that implements Connector and which name matches %s, available connectors are: PluginDesc{...}", class)
		return nil
	}
	errs := p.check(cfg)
	if len(errs) == 0 {
		return p
	}
	var lines []string
	for _, f := range p.definitions() {
		lines = append(lines, errs[f.Name]...)
	}
	fail(w, http.StatusBadRequest, "Connector configuration is invalid and contains the following %d error(s):\n%s\nYou can also find the above list of errors at the endpoint `/connector-plugins/{connectorType}/config/validate`", len(lines), strings.Join(lines, "\n"))
	return nil
}

// build makes a connector of a configuration that passed, running.
func (c *Connect) build(name string, p *Plugin, cfg map[string]string) *connector {
	n := 1
	if v, err := strconv.Atoi(cfg["tasks.max"]); err == nil && v > 0 {
		n = v
	}
	cfg = maps.Clone(cfg)
	delete(cfg, "name")
	cn := &connector{name: name, typ: p.Type, config: cfg, state: Running}
	cn.worker = c.workers[len(c.conns)%len(c.workers)]
	for i := 0; i < n; i++ {
		cn.tasks = append(cn.tasks, &task{state: Running, worker: c.workers[(len(c.conns)+i)%len(c.workers)]})
	}
	c.conns[name] = cn
	return cn
}

func (c *Connect) create(w http.ResponseWriter, req *http.Request) {
	defer c.lock()()
	if c.rebalancing(w) {
		return
	}
	var body struct {
		Name   string            `json:"name"`
		Config map[string]string `json:"config"`
	}
	if err := json.NewDecoder(req.Body).Decode(&body); err != nil || body.Config == nil {
		fail(w, http.StatusBadRequest, "the request is {\"name\": ..., \"config\": {...}}")
		return
	}
	if strings.TrimSpace(body.Name) == "" {
		fail(w, http.StatusBadRequest, "Connector name must not be empty")
		return
	}
	cfg := maps.Clone(body.Config)
	cfg["name"] = body.Name
	if c.conns[body.Name] != nil {
		fail(w, http.StatusConflict, "Connector %s already exists", body.Name)
		return
	}
	p := c.invalid(w, cfg)
	if p == nil {
		return
	}
	reply(w, http.StatusCreated, c.build(body.Name, p, cfg).infoJSON())
}

func (c *Connect) putConfig(w http.ResponseWriter, req *http.Request) {
	defer c.lock()()
	if c.rebalancing(w) {
		return
	}
	name := req.PathValue("name")
	var cfg map[string]string
	if err := json.NewDecoder(req.Body).Decode(&cfg); err != nil {
		fail(w, http.StatusBadRequest, "the configuration is not a JSON object of strings")
		return
	}
	if n, set := cfg["name"]; set && n != name {
		fail(w, http.StatusBadRequest, "Connector name configuration (%s) doesn't match connector name in the URL (%s)", n, name)
		return
	}
	cfg["name"] = name
	p := c.invalid(w, cfg)
	if p == nil {
		return
	}
	if cn := c.conns[name]; cn != nil {
		delete(cfg, "name")
		cn.config = maps.Clone(cfg)
		reply(w, http.StatusOK, cn.infoJSON())
		return
	}
	reply(w, http.StatusCreated, c.build(name, p, cfg).infoJSON())
}

func (c *Connect) deleteConnector(w http.ResponseWriter, req *http.Request) {
	defer c.lock()()
	if c.rebalancing(w) {
		return
	}
	if cn := c.find(w, req); cn != nil {
		delete(c.conns, cn.name)
		w.WriteHeader(http.StatusNoContent)
	}
}
