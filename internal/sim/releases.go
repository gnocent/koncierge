package sim

import (
	"context"
	"fmt"
	"time"

	"koncierge/internal/kafkaclient"
	"koncierge/internal/source"
)

// The release that a broker runs when the Spec does not say, and the names of the metadata.version that the lines have (the
// upper bound that a broker of the line supports).
const defaultRelease = "4.0"

var releaseMetadata = map[string]string{"3.8": "3.8-IV0", "3.9": "3.9-IV0", "4.0": "4.0-IV3", "4.1": "4.1-IV1", "4.2": "4.2-IV1", "4.3": "4.3-IV0", "4.4": "4.4-IV2"}

// Releases tells the release of each broker asked, as ApiVersions would: a broker that is stopped, or unknown, does not
// answer. Simulated source.ReleaseReader.
func (c *Cluster) Releases(_ context.Context, ids []int32) []source.Release {
	c.sync()
	c.mu.Lock()
	defer c.mu.Unlock()
	out := make([]source.Release, len(ids))
	for i, id := range ids {
		b := c.byID[id]
		if b == nil || !b.up {
			out[i] = source.Release{Broker: id, Err: fmt.Errorf("broker %d does not answer", id)}
			continue
		}
		line := b.release
		if line == "" {
			line = defaultRelease
		}
		out[i] = source.Release{Broker: id, Line: line, MetadataVersion: releaseMetadata[line], Source: kafkaclient.ReleaseFeatures}
	}
	return out
}

// SetBrokerRelease puts a broker on another line, as an operator who installs the software of the next one.
func (c *Cluster) SetBrokerRelease(id int32, line string) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	b := c.byID[id]
	if b == nil {
		return fmt.Errorf("sim: unknown broker %d", id)
	}
	b.release = line
	return nil
}

// The steps of the preset upgrade: the first broker is restarted on 4.0 after upgradeStart, the next one upgradeEvery later,
// each stopped upgradeDown.
const (
	upgradeStart = 30 * time.Second
	upgradeDown  = 10 * time.Second
	upgradeEvery = 40 * time.Second
)

// upgradeSpec is the cluster of rolling (twelve brokers, six machines) that runs 3.9 and whose operator climbs to 4.0 broker by
// broker: each is stopped, installed, restarted on 4.0. The twelfth is forgotten, and stays in 3.9 for good. The topic ledger
// has a minimum equal to its factor.
func upgradeSpec() Spec { return upgradeSpecAt(upgradeStart, upgradeDown, upgradeEvery) }

// upgradeSpecAt is upgradeSpec with its own pace: the preset upgradepast climbs over hours, so that a replay of a day (the e2e
// cluster `upgrade`) leaves a history in which the mix lasts.
func upgradeSpecAt(start, down, every time.Duration) Spec {
	s := rollingSpec()
	s.Script = nil
	s.Releases = map[int32]string{}
	for id := int32(1); id <= 12; id++ {
		s.Releases[id] = "3.9"
	}
	for id := int32(1); id <= 11; id++ {
		at := start + time.Duration(id-1)*every
		s.Script = append(s.Script,
			Step{After: at, Do: func(c *Cluster) { _ = c.BrokerDown(id) }},
			Step{After: at + down, Do: func(c *Cluster) { _ = c.SetBrokerRelease(id, "4.0"); _ = c.BrokerUp(id) }})
	}
	return s
}
