package clusters

import (
	"context"
	"maps"
	"net/http"
	"regexp"
	"slices"
	"strings"

	"koncierge/internal/api"
	"koncierge/internal/connect"
)

// The creation of a connector, the replacement of its configuration and its deletion, at
// Kafka Connect. Like the other actions on Connect they write nothing to Kafka. What they
// handle holds secrets (a password typed in a form, the one in place), which the preview, the
// fingerprint, the journal, the errors and the audit trail never carry in the clear: they carry
// the masked forms. The only place the secrets of a request go is its body, which a request for
// approval keeps until it leaves "pending" (see store.erasedKinds).

// connectorName is a name that this server creates: Connect takes more, but a name outside this
// is awkward in an address, a log, and a consumer group.
var connectorName = regexp.MustCompile(`^[a-zA-Z0-9._-]{1,255}$`)

// configView is a connector with its settings (masked) as a plan shows it; Changes are, in the
// after of a change of configuration, the settings that differ.
type configView struct {
	Connect   string `json:"connect"`
	Connector string `json:"connector"`
	// Plugin is its class, Type is source or sink.
	Plugin   string            `json:"plugin,omitempty"`
	Type     string            `json:"type,omitempty"`
	Settings map[string]string `json:"settings"`
	Changes  []connect.Change  `json:"changes,omitempty"`
	// Secrets, in the after of a plan, are the settings of the connector that hold a secret: the names that the screen hides
	// in the call it shows (also for a setting that no plugin defines, typed by hand).
	Secrets []string `json:"secrets,omitempty"`
}

// connectFor gives the Connect cluster of a request, or the error that says why there is none.
func connectFor(c *Cluster, b actionBody) (*connectCluster, error) {
	if len(c.connects) == 0 {
		return nil, api.Error(http.StatusNotFound, "no_connect", "this cluster has no Kafka Connect")
	}
	switch {
	case b.Connect == "":
		return nil, api.BadRequest("connect is required: the name of a Kafka Connect cluster of this cluster")
	case b.Connector == "":
		return nil, api.BadRequest("connector is required")
	case b.Task != nil || b.IncludeTasks || b.OnlyFailed:
		return nil, api.BadRequest("task, include_tasks and only_failed apply to the restarts")
	}
	cc := c.connectNamed(b.Connect)
	if cc == nil {
		return nil, api.NotFound("unknown Kafka Connect cluster")
	}
	if cc.client == nil {
		return nil, api.Error(http.StatusBadGateway, "connect_unreachable", "Kafka Connect not started: "+cc.err.Error())
	}
	return cc, nil
}

// invalidSettings turns the errors that the plugin found, by field, into blockers.
func invalidSettings(p *prepared, v connect.Validation) {
	for _, f := range v.Invalid() {
		p.plan.Blockers = append(p.plan.Blockers, note{Code: "invalid_setting", Detail: f.Name + ": " + strings.Join(f.Errors, "; ")})
	}
}

// afterWrite reads Connect again once a write was sent, as the pause and the restarts do, and gives
// the state of the connector as it is read, nil when it is not there (or not read).
func afterWrite(ctx context.Context, c *Cluster, cc *connectCluster, name string) any {
	rctx, cancel := context.WithTimeout(ctx, connectSettle)
	defer cancel()
	c.refreshConnect(rctx, cc, true)
	rd := cc.snapshot()
	if rd.err != nil {
		return nil
	}
	for _, read := range rd.list {
		if read.Name == name {
			ids := make([]int, len(read.Tasks))
			for i, t := range read.Tasks {
				ids[i] = t.ID
			}
			return connectViewOf(cc.cfg.Name, read, ids)
		}
	}
	return nil
}

// written closes the run of a write: Connect is read again whatever came of it when the answer was not
// heard (the state is unknown, and the screens must not keep an old one), and the error is passed on.
func written(ctx context.Context, c *Cluster, cc *connectCluster, name string, err error) (any, error) {
	if err != nil && !connect.StateUnknown(err) {
		return nil, err
	}
	view := afterWrite(ctx, c, cc, name)
	return view, err
}

func planConnectorCreate(ctx context.Context, c *Cluster, b actionBody) (*prepared, error) {
	cc, err := connectFor(c, b)
	if err != nil {
		return nil, err
	}
	switch {
	case !connectorName.MatchString(b.Connector):
		return nil, api.BadRequest("a connector name takes letters, digits, dots, dashes and underscores (255 at most)")
	case b.Plugin == "":
		return nil, api.BadRequest("plugin is required: the class of the connector to create")
	case b.Settings["connector.class"] != "" && b.Settings["connector.class"] != b.Plugin:
		return nil, api.BadRequest("connector.class is the plugin: leave it out of settings")
	case b.Settings["name"] != "" && b.Settings["name"] != b.Connector:
		return nil, api.BadRequest("name is the connector: leave it out of settings")
	}
	cfg := maps.Clone(b.Settings)
	if cfg == nil {
		cfg = map[string]string{}
	}
	cfg["connector.class"] = b.Plugin
	// A mask is not a secret: the journal gives the settings of a deleted connector masked, and Connect would take them as they are.
	for _, k := range slices.Sorted(maps.Keys(cfg)) {
		if strings.Contains(cfg[k], connect.Masked) {
			return nil, api.Error(http.StatusBadRequest, "masked_secret", "setting "+k+" holds "+connect.Masked+" in place of its secret: a connector is created with the secret itself")
		}
	}

	plugins, err := cc.client.Plugins(ctx)
	if err != nil {
		return nil, connectError(err)
	}
	p := &prepared{plan: planOut{Target: b.Connect + "/" + b.Connector}, quiet: true}
	// The name is free: Connect says 404 for a connector it does not have.
	if _, err := cc.client.Connector(ctx, b.Connector); err == nil {
		p.plan.Blockers = append(p.plan.Blockers, note{Code: "connector_exists", Detail: b.Connector})
	} else if !connect.NotFound(err) {
		return nil, connectError(err)
	}
	var plugin connect.Plugin
	if i := slices.IndexFunc(plugins, func(x connect.Plugin) bool { return x.Class == b.Plugin }); i >= 0 {
		plugin = plugins[i]
	} else {
		p.plan.Blockers = append(p.plan.Blockers, note{Code: "unknown_plugin", Detail: b.Plugin})
	}
	var val connect.Validation
	if plugin.Class != "" {
		if val, err = cc.client.Validate(ctx, b.Connector, cfg); err != nil {
			return nil, connectError(err)
		}
		invalidSettings(p, val)
	}
	secrets := cc.client.SecretNames(cfg, val)
	p.plan.After = configView{Connect: b.Connect, Connector: b.Connector, Plugin: b.Plugin, Type: plugin.Type, Settings: connect.MaskSettings(cfg, secrets), Secrets: secrets}
	p.settings = connect.MaskSettings(b.Settings, secrets)
	p.basis = struct {
		Plugin connect.Plugin
		Errors int
	}{plugin, val.Errors}

	p.run = func(ctx context.Context) (any, error) {
		defer cc.gesture(b.Connector)()
		return written(ctx, c, cc, b.Connector, cc.client.Create(ctx, b.Connector, cfg, secrets...))
	}
	return p, nil
}

func planConnectorDelete(ctx context.Context, c *Cluster, b actionBody) (*prepared, error) {
	cc, err := connectFor(c, b)
	if err != nil {
		return nil, err
	}
	cn, err := cc.client.Connector(ctx, b.Connector)
	if err != nil {
		return nil, connectError(err)
	}
	digest, err := cc.client.ConfigDigest(ctx, b.Connector)
	if err != nil {
		return nil, connectError(err)
	}
	ids := make([]int, len(cn.Tasks))
	for i, t := range cn.Tasks {
		ids[i] = t.ID
	}
	p := &prepared{plan: planOut{Target: b.Connect + "/" + b.Connector, Destructive: true, Confirm: b.Connector}, quiet: true}
	// The journal keeps the connector as it was, secrets masked, to make it again.
	p.plan.Before = struct {
		connectView
		Plugin   string            `json:"plugin,omitempty"`
		Type     string            `json:"type,omitempty"`
		Settings map[string]string `json:"settings"`
	}{connectViewOf(b.Connect, cn, ids), cn.Class, cn.Type, cn.Config}
	// What it is, not the state it is in, which moves by itself: what the plan holds is its identity.
	p.basis = struct{ Class, Digest string }{cn.Class, digest}
	p.run = func(ctx context.Context) (any, error) {
		defer cc.gesture(b.Connector)()
		return written(ctx, c, cc, b.Connector, cc.client.Delete(ctx, b.Connector))
	}
	return p, nil
}
