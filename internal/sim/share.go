package sim

import (
	"fmt"
	"math"
	"time"

	"koncierge/internal/source"
)

// The groups of Kafka 4.x in the simulator. A group has a type: classic (the default), consumer
// (KIP-848, see rebalance.go), streams (KIP-1071: no assignor, commits like any group) or share. A
// share group has no commit: the broker counts the messages not acknowledged, which is its lag
// (OffsetsSample.Share), and several members may hold one partition.

// shareState is what a share group is given by its spec.
type shareState struct {
	lag        int64
	swing      float64
	unreadable string
}

// shareSwingPeriod is the period of the swing of the lag of a share group: shorter than the fewest samples that
// call a lag growing (8 samples at 15 s, 105 s), so that a lag that swings around its level is one that fluctuates,
// not one that grows for half of each period.
const shareSwingPeriod = 90 * time.Second

// shareWeights are the proportions of the lag over the partitions of a share group, from the first
// one on; a partition at 0 is up to date.
var shareWeights = []int64{5, 3, 4, 0, 7, 1}

// shareOf reads the type of a group from its spec, and what a share group is given.
func shareOf(gs GroupSpec) (string, shareState, error) {
	switch gs.Type {
	case "", "classic", "consumer":
		return "", shareState{}, nil
	case "streams":
		return "streams", shareState{}, nil
	case "share":
		if gs.ShareLag < 0 || gs.ShareSwing < 0 || gs.ShareSwing >= 1 {
			return "", shareState{}, fmt.Errorf("sim: group %q: negative share lag or swing out of [0, 1)", gs.Name)
		}
		return "share", shareState{lag: gs.ShareLag, swing: gs.ShareSwing, unreadable: gs.ShareUnreadable}, nil
	}
	return "", shareState{}, fmt.Errorf("sim: group %q: unknown type %q", gs.Name, gs.Type)
}

// describeType gives a group of the type streams or share what a reading of the groups shows of
// it (mu held). The type consumer is given by the rebalances.
func (c *Cluster) describeType(g *group, out *source.Group) {
	switch g.typ {
	case "streams":
		out.Type, out.ProtocolType, out.Protocol = "streams", "streams", ""
	case "share":
		out.Type, out.ProtocolType, out.Protocol = "share", "share", "simple"
		// The epoch of the group is the one of its stable members.
		out.Epoch = int32(g.generation) + 1
		if len(out.Members) > 0 {
			c.shareMembers(g, out.Members)
			for i := range out.Members {
				ep := out.Epoch
				out.Members[i].MemberEpoch = &ep
			}
		}
	}
}

// shareMembers deals the partitions of g over its members again: each partition goes to one member
// or more, in turn, so that several of them read it.
func (c *Cluster) shareMembers(g *group, members []source.Member) {
	for i := range members {
		members[i].Assigned = map[string][]int32{}
	}
	k := 0
	for _, name := range g.topics {
		for i := range c.byName[name].parts {
			id := c.byName[name].parts[i].id
			for j := 0; j < 1+(k*3+1)%len(members); j++ {
				m := members[(k+j)%len(members)].Assigned
				m[name] = append(m[name], id)
			}
			k++
		}
	}
}

// addShare puts the reading of a share group in s (mu held): its lag, and for each partition where
// it stands. The start of the share stays behind what was acknowledged, so the end minus the start
// is not the lag.
func (c *Cluster) addShare(s *source.OffsetsSample, g *group, now time.Time) {
	if s.Share == nil {
		s.Share = map[string]source.ShareLag{}
	}
	if g.share.unreadable != "" {
		s.Share[g.name] = source.ShareLag{Unreadable: g.share.unreadable}
		return
	}
	n := 0
	var sum int64
	for _, name := range g.topics {
		for range c.byName[name].parts {
			sum += shareWeights[n%len(shareWeights)]
			n++
		}
	}
	// The rounding remainder goes to the first partition that has a share.
	left, first := g.share.lag, -1
	lags := make([]int64, 0, n)
	for i := 0; i < n; i++ {
		w := shareWeights[i%len(shareWeights)]
		base := g.share.lag * w / max(sum, 1)
		if first < 0 && w > 0 {
			first = i
		}
		left -= base
		lags = append(lags, base)
	}
	if first >= 0 {
		lags[first] += left
	}
	sl := source.ShareLag{Topics: make(map[string]map[int32]source.SharePartition, len(g.topics))}
	secs := float64(now.UnixNano()) / float64(time.Second)
	i := 0
	for _, name := range g.topics {
		tp := c.byName[name]
		parts := make(map[int32]source.SharePartition, len(tp.parts))
		for k := range tp.parts {
			p := &tp.parts[k]
			lag := lags[i]
			if g.share.swing > 0 {
				wave := math.Sin(2*math.Pi*secs/shareSwingPeriod.Seconds() + 0.3*float64(i))
				lag = int64(math.Round(float64(lag) * (1 + g.share.swing*wave)))
			}
			i++
			if p.leader < 0 {
				continue
			}
			end, logStart := p.endAt(now), tp.startAt(p, now)
			lag = min(lag, end-logStart)
			start := end
			if lag > 0 {
				start = max(logStart, end-lag-(25+lag/9+int64(p.id)*3))
			}
			parts[p.id] = source.SharePartition{Start: start, Lag: lag}
		}
		sl.Topics[name] = parts
	}
	s.Share[g.name] = sl
}

// kafka4Groups gives the preset kafka4 the groups of Kafka 4.x: classic, consumer, streams and share.
func kafka4Groups(s *Spec) {
	const (
		longName = "logistics-parcel-tracking-enrichment-carrier-customs-status-projector-eu-west-prod-03"
		denied   = "GROUP_AUTHORIZATION_FAILED: Group authorization failed."
	)
	s.Topics = append(s.Topics,
		TopicSpec{Name: "paiements.fraude.demandes", Partitions: 6, RF: 3, RateMsgsPerSec: 25},
		TopicSpec{Name: "commandes.v1.validees", Partitions: 6, RF: 3, RateMsgsPerSec: 15},
		TopicSpec{Name: "stock.v1.mouvements", Partitions: 6, RF: 3, RateMsgsPerSec: 10},
		TopicSpec{Name: "reporting.v1.evenements", Partitions: 4, RF: 3, RateMsgsPerSec: 6},
		TopicSpec{Name: "logistique.colis.suivi", Partitions: 6, RF: 3, RateMsgsPerSec: 20},
		TopicSpec{Name: "prod.paiements.ordres", Partitions: 4, RF: 3, RateMsgsPerSec: 12},
		TopicSpec{Name: "notifications.mail.a-envoyer", Partitions: 6, RF: 3, RateMsgsPerSec: 8},
		TopicSpec{Name: "prod.paiements.relances", Partitions: 3, RF: 3, RateMsgsPerSec: 1},
		TopicSpec{Name: "securite.alertes.a-traiter", Partitions: 3, RF: 3, RateMsgsPerSec: 3})
	s.Groups = append(s.Groups,
		// classic: two assignors, a Kafka Streams application of before KIP-1071, a consumer that
		// assigns itself, a group that stopped
		GroupSpec{Name: "fraud-scorer", Protocol: "cooperative-sticky", Members: 3, Topics: []string{"paiements.fraude.demandes"}},
		GroupSpec{Name: "commandes-facturation", Protocol: "range", Members: 2, Behaviour: Lagging, Lag: 400, Topics: []string{"commandes.v1.validees"}},
		GroupSpec{Name: "legacy-kstreams-reporting-app", Protocol: "stream", Members: 2, Behaviour: Lagging, Lag: 150, Topics: []string{"reporting.v1.evenements"}},
		GroupSpec{Name: "flink-commandes-agregation", Manual: true, Behaviour: Stopped, Lag: 300, Topics: []string{"commandes.v1.validees"}},
		GroupSpec{Name: "audit-archivage-2024", Protocol: "range", Behaviour: Stopped, Lag: 200, Topics: []string{"audit-log"}},
		// consumer (KIP-848), assignor uniform; one of them has a name too long for a column
		GroupSpec{Name: "inventory-sync", Type: "consumer", Members: 3, Topics: []string{"stock.v1.mouvements"}},
		GroupSpec{Name: longName, Type: "consumer", Members: 2, Topics: []string{"logistique.colis.suivi"}},
		// streams (KIP-1071): members, no assignor
		GroupSpec{Name: "prod-paiements-ordres-enrichment-app", Type: "streams", Members: 3, Topics: []string{"prod.paiements.ordres"}},
		// share: members that read the same partitions and a lag that varies gently around its level (a few per
		// cent: a healthy group does not double its lag in two minutes); no member and a lag that stays; a lag
		// that cannot be read
		GroupSpec{Name: "notifications-mail-dispatch", Type: "share", Members: 4, ShareLag: 11_500, ShareSwing: 0.08, Topics: []string{"notifications.mail.a-envoyer"}},
		GroupSpec{Name: "paiements-relances-batch", Type: "share", Behaviour: Stopped, ShareLag: 2_310, Topics: []string{"prod.paiements.relances"}},
		GroupSpec{Name: "securite-alertes-triage", Type: "share", Members: 2, ShareUnreadable: denied, Topics: []string{"securite.alertes.a-traiter"}})
}
