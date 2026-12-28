package clusters

import (
	"cmp"
	"context"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"koncierge/internal/cleanup"
	"koncierge/internal/connect"
	"koncierge/internal/store"
)

// connectorOwnTopics are the settings that name a topic a connector needs besides the ones it moves data from or to,
// written so rarely that they would look idle. They say nothing of what else it works on.
var connectorOwnTopics = []string{
	"errors.deadletterqueue.topic.name",
	"schema.history.internal.kafka.topic",
	"database.history.kafka.topic",
	"signal.kafka.topic",
	"offsets.storage.topic",
}

// storeUses adds what Koncierge itself holds on to: the objects marked critical, and the topics that a replay reads
// or writes on this cluster. What cannot be read is added to the unknown: it never fails the report.
func (c *Cluster) storeUses(ctx context.Context, st *store.Store, in *cleanup.Input) {
	topics, groups := map[string][]cleanup.Use{}, map[string][]cleanup.Use{}
	marks, err := st.CriticalMarks(ctx, c.Cfg.ID, "")
	if err != nil {
		c.log.Warn("cleanup: the critical marks could not be read", "cluster", c.Cfg.ID, "err", err)
		in.UsesUnknown = append(in.UsesUnknown, cleanup.Use{Code: cleanup.UseCritical})
	}
	for _, m := range marks {
		by := topics
		if m.Kind == store.CriticalGroup {
			by = groups
		}
		by[m.Name] = append(by[m.Name], cleanup.Use{Code: cleanup.UseCritical})
	}
	jobs, err := st.ReplaysHolding(ctx, c.Cfg.ID)
	if err != nil {
		c.log.Warn("cleanup: the replays could not be read", "cluster", c.Cfg.ID, "err", err)
		in.UsesUnknown = append(in.UsesUnknown, cleanup.Use{Code: cleanup.UseReplay})
	}
	for _, j := range jobs {
		use := cleanup.Use{Code: cleanup.UseReplay}
		// The number of a replay of another cluster would tell of it to a reader who may not see it, and names nothing here.
		if j.Cluster == c.Cfg.ID {
			use.Name = strconv.FormatInt(j.ID, 10)
		}
		if j.Cluster == c.Cfg.ID {
			topics[j.Source] = append(topics[j.Source], use)
		}
		// Without a target cluster, the target is on the cluster of the source.
		if cmp.Or(j.TargetCluster, j.Cluster) == c.Cfg.ID && (j.Target != j.Source || j.Cluster != c.Cfg.ID) {
			topics[j.Target] = append(topics[j.Target], use)
		}
	}
	for i := range in.Topics {
		in.Topics[i].Uses = append(slices.Clip(in.Topics[i].Uses), topics[in.Topics[i].Name]...)
	}
	for i := range in.Groups {
		in.Groups[i].Uses = append(slices.Clip(in.Groups[i].Uses), groups[in.Groups[i].Name]...)
	}
}

// connectorUses gives what Kafka Connect depends on, among the topics named and the consumer groups of the sinks, as the
// last reading of each Connect cluster holds it: a paused or stopped connector still depends on them. unknown names the
// Connect clusters that did not answer and the connectors whose topics cannot be told.
func (c *Cluster) connectorUses(names []string) (topics, groups map[string][]cleanup.Use, unknown []cleanup.Use) {
	topics, groups = map[string][]cleanup.Use{}, map[string][]cleanup.Use{}
	for _, cc := range c.connects {
		rd := cc.snapshot()
		if !rd.ok || rd.err != nil {
			unknown = append(unknown, cleanup.Use{Code: cleanup.UseConnect, Name: cc.cfg.Name})
		}
		for _, cn := range rd.list {
			use := cleanup.Use{Code: cleanup.UseConnector, Name: cn.Name}
			used, known := topicsUsedBy(cn, rd.topics[cn.Name], names)
			if !known || rd.topicsFailed[cn.Name] {
				unknown = append(unknown, use)
			}
			for t := range used {
				topics[t] = append(topics[t], use)
			}
			if g := groupOf(cn); g != "" {
				groups[g] = append(groups[g], use)
			}
		}
	}
	return topics, groups, unknown
}

// checkpointUses gives the consumer groups whose positions a MirrorMaker checkpoint connector writes on this cluster,
// among those named: they have no member here as long as the other site serves. groups.exclude is not read, and a list
// of patterns that cannot be read holds them all.
func (c *Cluster) checkpointUses(names []string) map[string][]cleanup.Use {
	out := map[string][]cleanup.Use{}
	for _, cc := range c.connects {
		for _, cn := range cc.snapshot().list {
			sync := strings.TrimSpace(cn.Config["sync.group.offsets.enabled"])
			if !strings.Contains(cn.Class, "MirrorCheckpoint") || !strings.EqualFold(sync, "true") && !strings.Contains(sync, "${") {
				continue
			}
			var res []*regexp.Regexp
			all := strings.TrimSpace(cn.Config["groups"]) == "" || strings.Contains(cn.Config["groups"], "${")
			for _, p := range strings.Split(cn.Config["groups"], ",") {
				if p = strings.TrimSpace(p); p != "" {
					re, err := regexp.Compile("^(?:" + p + ")$")
					if all = all || err != nil; err == nil {
						res = append(res, re)
					}
				}
			}
			for _, name := range names {
				if all || slices.ContainsFunc(res, func(re *regexp.Regexp) bool { return re.MatchString(name) }) {
					out[name] = append(out[name], cleanup.Use{Code: cleanup.UseConnector, Name: cn.Name})
				}
			}
		}
	}
	return out
}

// topicsUsedBy gives the topics a connector depends on, from its settings and from what Connect says it has worked on
// (active). known is false when some of them may be missing: nothing names any, a pattern Go cannot compile, or a
// pattern or a prefix that matches nothing while Connect names no topic.
func topicsUsedBy(cn connect.Connector, active, names []string) (used map[string]bool, known bool) {
	used = map[string]bool{}
	named := topicsOfConnector(cn, active)
	var patterns []string
	// The topics of a MirrorMaker connector are a list of patterns, not of names, all of them when it says none. They
	// name the topics of the source cluster: here, those may stand behind its alias.
	doubt, alias := false, ""
	if strings.Contains(cn.Class, "Mirror") {
		named, patterns = active, strings.Split(cn.Config["topics"], ",")
		if !strings.Contains(cn.Class, "Checkpoint") && !strings.Contains(cn.Class, "Heartbeat") {
			if strings.TrimSpace(cn.Config["topics"]) == "" {
				patterns = []string{".*"}
			}
			alias, doubt = mirrorPrefix(cn.Config)
		}
	}
	if cn.Type == connect.Source {
		if t := strings.TrimSpace(cn.Config["topic"]); t != "" {
			named = append(named[:len(named):len(named)], t)
		}
	}
	for _, t := range named {
		used[t], known = true, true
	}
	match := func(pattern string) {
		if pattern = strings.TrimSpace(pattern); pattern == "" {
			return
		}
		re, err := regexp.Compile("^(?:" + pattern + ")$")
		if err != nil {
			doubt = true
			return
		}
		known = true
		hit := false
		for _, n := range names {
			behind, found := strings.CutPrefix(n, alias)
			if re.MatchString(n) || alias != "" && found && re.MatchString(behind) {
				used[n], hit = true, true
			}
		}
		// Nothing matches and Connect has named no topic: the names may not be those the settings suggest.
		doubt = doubt || !hit && len(active) == 0
	}
	for _, p := range patterns {
		match(p)
	}
	match(cn.Config["topics.regex"])
	if prefix := strings.TrimSpace(cn.Config["topic.prefix"]); prefix != "" && cn.Type == connect.Source {
		known = true
		hit := false
		for _, n := range names {
			if strings.HasPrefix(n, prefix) {
				used[n], hit = true, true
			}
		}
		doubt = doubt || !hit && len(active) == 0
	}
	for _, key := range connectorOwnTopics {
		if t := strings.TrimSpace(cn.Config[key]); t != "" {
			used[t] = true
		}
	}
	doubt = doubt || len(active) == 0 && namesHidden(cn)
	return used, known && !doubt
}

// namesHidden says that the settings do not give the real names of the topics: a variable stands for one, or a source
// renames them on the way (a router, or a transform that sets the topic).
func namesHidden(cn connect.Connector) bool {
	for _, key := range append([]string{"topics", "topics.regex", "topic", "topic.prefix"}, connectorOwnTopics...) {
		if strings.Contains(cn.Config[key], "${") {
			return true
		}
	}
	if cn.Type != connect.Source {
		return false
	}
	for _, name := range strings.Split(cn.Config["transforms"], ",") {
		class := cn.Config["transforms."+strings.TrimSpace(name)+".type"]
		if strings.Contains(class, "${") {
			return true
		}
		class, _, _ = strings.Cut(class[strings.LastIndexByte(class, '.')+1:], "$")
		if strings.Contains(class, "Router") || strings.Contains(class, "Topic") {
			return true
		}
	}
	return false
}

// mirrorPrefix gives what MirrorMaker puts before the name of a topic it copies, empty when it keeps the name. doubt is
// true when the settings do not tell.
func mirrorPrefix(cfg map[string]string) (prefix string, doubt bool) {
	switch policy := cfg["replication.policy.class"]; {
	case strings.HasSuffix(policy, ".IdentityReplicationPolicy"):
		return "", false
	case policy != "" && !strings.HasSuffix(policy, ".DefaultReplicationPolicy"), cfg["source.cluster.alias"] == "":
		return "", true
	}
	return cfg["source.cluster.alias"] + cmp.Or(cfg["replication.policy.separator"], "."), false
}
