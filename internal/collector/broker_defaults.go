package collector

import (
	"context"
	"slices"
	"sync"

	"koncierge/internal/source"
	"koncierge/internal/store"
)

// What a release says of the settings of a broker (type, default) is the same for every broker that runs it: it is asked
// of one broker per release present, again when a release appears, and held for the run of the process.
type defaultsState struct {
	mu sync.Mutex
	by map[string]map[string]source.BrokerDefault // by release; a broker whose release is not known has none
}

// releaseKey names a release: the patch when an agent says it, else the line.
func releaseKey(line, patch string) string {
	if patch != "" {
		return patch
	}
	return line
}

// releaseOf is the release each broker runs, as last read.
func (c *Cluster) releaseOf() map[int32]string {
	c.rel.mu.Lock()
	defer c.rel.mu.Unlock()
	out := make(map[int32]string, len(c.rel.last))
	for id, r := range c.rel.last {
		out[id] = releaseKey(r.Line, r.Patch)
	}
	return out
}

// readDefaults reads the releases of the brokers of topo not read yet, each from the first broker that runs it and whose
// configuration was read, then gives every broker those of its release. A reading that fails is asked again next time.
func (c *Cluster) readDefaults(ctx context.Context, topo *source.Topology) {
	release := c.releaseOf()
	d := &c.defaults
	d.mu.Lock()
	defer d.mu.Unlock()
	asked := map[string]bool{}
	for i := range topo.Brokers {
		b := &topo.Brokers[i]
		key := release[b.ID]
		if key != "" && d.by[key] == nil && !asked[key] && len(b.Settings) > 0 {
			asked[key] = true
			entries, err := c.src.BrokerConfig(ctx, b.ID)
			if err != nil {
				c.log.Debug("broker defaults", "broker", b.ID, "err", err)
				asked[key] = false // the next broker of the release may answer
			} else {
				if d.by == nil {
					d.by = map[string]map[string]source.BrokerDefault{}
				}
				d.by[key] = defaultsOf(entries)
			}
		}
		b.Defaults = d.by[key]
	}
}

// defaultsOf keeps of a configuration what belongs to the release: nothing of a secret nor of a path.
func defaultsOf(entries []source.ConfigEntry) map[string]source.BrokerDefault {
	out := make(map[string]source.BrokerDefault, len(entries))
	for _, e := range entries {
		if source.Kind(e.Key, e.Sensitive) != source.KindOrdinary {
			continue
		}
		def := source.BrokerDefault{Type: e.Type, ReadOnly: e.ReadOnly}
		for _, s := range e.Synonyms {
			if s.Source == source.ConfigDefault {
				def.Value = &s.Value
			}
		}
		out[e.Key] = def
	}
	return out
}

// FillDefaults gives a copy of the brokers of a past date with the defaults of the release each one ran then; a release
// whose defaults were not read, being gone, leaves them unknown.
func (c *Cluster) FillDefaults(ctx context.Context, brokers []source.Broker, at int64) []source.Broker {
	release := map[int32]string{}
	if st, ok := c.relStore.(interface {
		Releases(ctx context.Context, cluster string, from, to int64) ([]store.BrokerRelease, error)
	}); ok {
		rows, err := st.Releases(ctx, c.cfg.ID, at, at)
		if err != nil {
			c.log.Debug("releases", "err", err)
			return brokers
		}
		for _, r := range rows {
			release[r.Broker] = releaseKey(r.Line, r.Patch)
		}
	}
	out := slices.Clone(brokers)
	c.defaults.mu.Lock()
	defer c.defaults.mu.Unlock()
	for i := range out {
		out[i].Defaults = c.defaults.by[release[out[i].ID]]
	}
	return out
}
