package clusters

import (
	"sort"
	"strings"
)

// The trail under the verdict of a crossing says where to look next: the events and the history of the subjects before the stop, and
// who is told and on which channel. The server gives what only it knows: the team and its channel, the subjects of the registry.

// crossingTeam is the team that owns the group, or else the topic, and how it is told: the type of its channel and the addresses of
// its mail. The address of a webhook holds a secret: it is never served.
type crossingTeam struct {
	Name string `json:"name"`
	// Channel is "webhook" when the team has one, else "mail" when it has addresses, else empty.
	Channel string   `json:"channel"`
	Mail    []string `json:"mail"`
}

// crossingTeam gives the team of the group, or of the topic when the group has none; nil when neither has one.
func (r *Registry) crossingTeam(group, topic string) *crossingTeam {
	ts := r.teamsNow()
	name := ts.Group(group)
	if name == "" {
		name = ts.Topic(topic)
	}
	if name == "" {
		return nil
	}
	out := &crossingTeam{Name: name, Mail: []string{}}
	if list := r.teamCfg.Load(); list != nil {
		for _, t := range *list {
			if t.Name != name {
				continue
			}
			out.Mail = append(out.Mail, t.Mail.To...)
			switch {
			case t.Webhook.URL != "":
				out.Channel = "webhook"
			case len(t.Mail.To) > 0:
				out.Channel = "mail"
			}
			break
		}
	}
	return out
}

// subjectsOfTopic gives the subjects of the registry that the name of each ties to the topic (what the usage of a subject says the other
// way round): <topic>-key and <topic>-value, and the subjects named after a record, <topic>-<record with a dot>. Empty, never nil,
// without a registry or before it was read.
func (c *Cluster) subjectsOfTopic(topic string) []string {
	out := []string{}
	if c.Cfg.SchemaRegistry == nil {
		return out
	}
	snap := c.schemaSnapshot()
	if snap.unavailable() != nil {
		return out
	}
	names := snap.names.names
	for i := sort.SearchStrings(names, topic+"-"); i < len(names) && strings.HasPrefix(names[i], topic+"-"); i++ {
		rest := names[i][len(topic)+1:]
		if rest == "key" || rest == "value" || strings.Contains(rest, ".") {
			out = append(out, names[i])
		}
	}
	return out
}
