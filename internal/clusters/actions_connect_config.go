package clusters

import (
	"context"
	"errors"
	"maps"
	"net/http"

	"koncierge/internal/api"
	"koncierge/internal/connect"
)

// The replacement of the configuration of a connector. The settings sent are the whole configuration, as
// the connector shows it (secrets masked) with what the person changed: a value sent back as it was read
// keeps the one in place, which this server never reads out of the package connect; a secret is changed by
// entering it again, whole; what is not sent is removed.

func planConnectorConfig(ctx context.Context, c *Cluster, b actionBody) (*prepared, error) {
	cc, err := connectFor(c, b)
	if err != nil {
		return nil, err
	}
	switch {
	case len(b.Settings) == 0:
		return nil, api.BadRequest("settings is required: the whole configuration of the connector, a value read masked being sent back as it was")
	case b.Settings["name"] != "" && b.Settings["name"] != b.Connector:
		return nil, api.BadRequest("name is the connector: it does not change")
	}
	rev, err := cc.client.Revise(ctx, b.Connector, b.Settings)
	var masked *connect.MaskedError
	if errors.As(err, &masked) {
		return nil, api.Error(http.StatusBadRequest, "masked_value", err.Error())
	}
	if err != nil {
		return nil, connectError(err)
	}
	p := &prepared{plan: planOut{Target: b.Connect + "/" + b.Connector}, quiet: true}
	invalidSettings(p, rev.Validation)
	if len(rev.Changes) == 0 {
		p.plan.Blockers = append(p.plan.Blockers, note{Code: "no_change"})
	}
	class := rev.Merged["connector.class"]
	p.plan.Before = configView{Connect: b.Connect, Connector: b.Connector, Plugin: rev.Current["connector.class"], Settings: rev.Current}
	p.plan.After = configView{Connect: b.Connect, Connector: b.Connector, Plugin: class, Settings: rev.Merged, Changes: rev.Changes, Secrets: rev.Secrets}
	if class != rev.Current["connector.class"] {
		p.plan.Warnings = append(p.plan.Warnings, note{Code: "class_changes", Detail: rev.Current["connector.class"] + " → " + class})
	}
	// What the fingerprint covers of the request: the settings masked, a secret entered again
	// being told from one that was kept; and the digest of the configuration in place, which
	// says that it moved.
	p.settings = maps.Clone(rev.Merged)
	for _, ch := range rev.Changes {
		if ch.Secret && ch.Kind != "removed" {
			p.settings[ch.Key] = connect.Masked + " (entered again)"
		}
	}
	p.basis = rev.Digest
	p.run = func(ctx context.Context) (any, error) {
		defer cc.gesture(b.Connector)()
		return written(ctx, c, cc, b.Connector, cc.client.PutConfig(ctx, b.Connector, b.Settings, rev.Secrets...))
	}
	return p, nil
}
