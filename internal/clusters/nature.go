package clusters

import (
	"sync/atomic"

	"koncierge/internal/config"
	"koncierge/internal/diag"
	"koncierge/internal/source"
)

// The natures of a topic are those of diag.NatureOf; NatureAll is a filter value, never the nature of a topic.
const (
	NatureUser    = diag.NatureUser
	NatureKafka   = diag.NatureKafka
	NatureStreams = diag.NatureStreams
	NatureConnect = diag.NatureConnect
	NatureOther   = diag.NatureOther
	NatureAll     = "all"
)

// topicNatures are the values of the parameter nature of the list of topics.
var topicNatures = []string{NatureUser, NatureKafka, NatureStreams, NatureConnect, NatureOther, NatureAll}

// topicNatureOf gives the nature of a topic.
func topicNatureOf(tp *source.Topic) string { return diag.NatureOf(tp) }

// declaredRuns counts the sets of declared topics computed: a test asserts one per request, never one per topic.
var declaredRuns atomic.Int64

// declaredTopics is the set of the topics that the administrator declared as internal to a Connect cluster (nil when none).
// It comes from the configuration, computed once per request.
func (c *Cluster) declaredTopics() declaredTopics {
	declaredRuns.Add(1)
	cfgs := make([]config.Connect, len(c.connects))
	for i, cc := range c.connects {
		cfgs[i] = cc.cfg
	}
	return declaredTopicsOf(cfgs)
}

// natureOf gives the nature of a topic: "connect" for a topic that a Connect cluster declares, topicNatureOf otherwise. A triplet
// recognised by its name changes nothing here.
func (d declaredTopics) natureOf(tp *source.Topic) string {
	if _, ok := d[tp.Name]; ok {
		return NatureConnect
	}
	return topicNatureOf(tp)
}

// declaredBy gives the Connect cluster that declares the topic as internal, "" when none does.
func (d declaredTopics) declaredBy(name string) string { return d[name] }
