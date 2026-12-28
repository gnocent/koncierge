package clusters

import (
	"net/http"
	"slices"
	"strings"

	"koncierge/internal/api"
	"koncierge/internal/diag"
	"koncierge/internal/source"
)

func registerSchemaUsage(s *api.Server, h *handlers) {
	s.Handle("GET /api/v1/clusters/{id}/schemas/{subject}/usage", api.Reader, h.schemaUsage)
}

// How a subject is tied to a topic: by the names that the serializers give (strategies of K15).
const (
	matchTopicName   = "topic_name"   // <topic>-key or <topic>-value
	matchTopicRecord = "topic_record" // <topic>-<full name of the record>: a dot in what follows the topic
)

// Why a subject is tied to no topic.
const (
	noTopicRecordName    = "record_name"      // no topic in its name: the serializer may name it by the record alone, which only the messages tell (not read)
	noTopicAbsent        = "topic_absent"     // it is named after a topic that this cluster does not have
	noTopicClusterUnread = "cluster_not_read" // the cluster was not read yet
)

// topicsOfSubject gives the topics of the cluster that the name of a subject ties it to, with how: the topics are those of the last reading.
func topicsOfSubject(topo *source.Topology, subject string) (names, matches []string) {
	if topo == nil {
		return nil, nil
	}
	subject = withoutContext(subject)
	for _, suffix := range []string{"-key", "-value"} {
		if topic, ok := strings.CutSuffix(subject, suffix); ok && topo.Topic(topic) != nil {
			names, matches = append(names, topic), append(matches, matchTopicName)
		}
	}
	if len(names) > 0 {
		return names, matches
	}
	for i := range topo.Topics {
		t := topo.Topics[i].Name
		if rest, ok := strings.CutPrefix(subject, t+"-"); ok && strings.Contains(rest, ".") && !topo.Topics[i].Internal {
			names, matches = append(names, t), append(matches, matchTopicRecord)
		}
	}
	return names, matches
}

// usageTopic is a topic that uses the subject, with who writes it and who reads it, as the collection holds them.
type usageTopic struct {
	Name  string `json:"name"`
	Match string `json:"match"`
	// Role is key or value for a topic named by the usual strategy, empty for a record name.
	Role string `json:"role,omitempty"`
	// Rate is what is produced into it, in messages per second; absent when not known.
	Rate *float64 `json:"rate,omitempty"`
	// MeanSize is the mean size of its messages, in bytes; absent when not known (a compacted topic).
	MeanSize *int64 `json:"mean_size,omitempty"`
	// LastWrite is the date of the last message (ms); Never says that none was written.
	LastWrite int64              `json:"last_write,omitempty"`
	Never     bool               `json:"never,omitempty"`
	Readers   []diag.TopicReader `json:"readers"`
	// RetentionMs is the retention in force, -1 for no limit; absent when not read.
	RetentionMs *int64 `json:"retention_ms,omitempty"`
	// Compacted says that the topic is compacted and nothing is deleted by age or size.
	Compacted bool `json:"compacted,omitempty"`
}

// usageRef is a schema that refers to the subject, or that the subject refers to.
type usageRef struct {
	Subject string `json:"subject"`
	Version int    `json:"version"`
	Name    string `json:"name,omitempty"`
}

type usageOut struct {
	Subject string `json:"subject"`
	collected
	// At is the reading of the cluster that the topics and the groups come from (ms); 0 when it was not read.
	At     int64        `json:"at,omitempty"`
	Topics []usageTopic `json:"topics"`
	// NoTopic says why there is no topic (see the constants above); absent when there is one.
	NoTopic string `json:"no_topic,omitempty"`
	// References are what the last version of the subject refers to.
	References []usageRef `json:"references"`
	// ReferencedBy are the schemas that refer to the subject. Only the last version of each subject is looked at: the registry does not give the
	// references of the others without asking for each (ReferencesScope says so).
	ReferencedBy    []usageRef `json:"referenced_by"`
	ReferencesScope string     `json:"references_scope"`
}

func (h *handlers) schemaUsage(w http.ResponseWriter, r *http.Request) {
	c, ok := h.schemaCluster(w, r)
	if !ok {
		return
	}
	subject := r.PathValue("subject")
	snap := c.schemaSnapshot()
	if err := snap.unavailable(); err != nil {
		h.s.Fail(w, r, err)
		return
	}
	out := usageOut{Subject: subject, collected: snap.collected(snap.ListedMs), Topics: []usageTopic{}, References: []usageRef{}, ReferencedBy: []usageRef{},
		ReferencesScope: "latest"}
	if !snap.Reading() {
		if _, listed := slices.BinarySearch(snap.names.names, subject); !listed {
			h.s.Fail(w, r, api.NotFound("Subject '"+subject+"' not found."))
			return
		}
	}
	for _, ref := range snap.subject[subject].Detail.Refs {
		out.References = append(out.References, usageRef{Subject: ref.Subject, Version: ref.Version, Name: ref.Name})
	}
	for _, name := range snap.names.names {
		d := snap.subject[name].Detail
		for _, ref := range d.Refs {
			if ref.Subject == subject {
				out.ReferencedBy = append(out.ReferencedBy, usageRef{Subject: name, Version: d.Latest.Version, Name: ref.Name})
			}
		}
	}
	latest := c.coll.Latest()
	if latest.Topology == nil {
		out.NoTopic = noTopicClusterUnread
		api.WriteJSON(w, http.StatusOK, out)
		return
	}
	out.At = latest.Topology.At
	topics, matches := topicsOfSubject(latest.Topology, subject)
	if out.NoTopic = noTopicOf(latest.Topology, subject); out.NoTopic != "" {
		api.WriteJSON(w, http.StatusOK, out)
		return
	}
	v := &view{Live: true, At: latest.Topology.At, Topology: latest.Topology, Snapshot: latest}
	in, err := c.input(r.Context(), v)
	if err != nil {
		h.s.Fail(w, r, err)
		return
	}
	writes, _ := c.topicWrites(r.Context(), latest.Topology, latest.Offsets)
	for i, topic := range topics {
		u := usageTopic{Name: topic, Match: matches[i], Readers: diag.TopicReaders(in, topic)}
		if matches[i] == matchTopicName {
			u.Role = "value"
			if strings.HasSuffix(subject, "-key") {
				u.Role = "key"
			}
		}
		if rate, ok := in.Rates[topic]; ok && !in.RateUnknown[topic] {
			u.Rate = &rate
		}
		if mean, ok := in.Means[topic]; ok {
			u.MeanSize = &mean
		}
		if tp := latest.Topology.Topic(topic); tp != nil {
			u.Compacted = compactsOnly(tp.CleanupPolicy)
			u.RetentionMs = usageRetention(tp)
		}
		if lw, ok := writes[topic]; ok {
			u.LastWrite, u.Never = lw.At, lw.Never
		}
		out.Topics = append(out.Topics, u)
	}
	api.WriteJSON(w, http.StatusOK, out)
}

// noTopicOf says why no topic is tied to the name of a subject; "" when one is.
func noTopicOf(topo *source.Topology, subject string) string {
	if topics, _ := topicsOfSubject(topo, subject); len(topics) > 0 {
		return ""
	}
	if base, ok := cutRole(withoutContext(subject)); ok && topo.Topic(base) == nil {
		return noTopicAbsent
	}
	return noTopicRecordName
}

// compactsOnly says that a cleanup.policy compacts and deletes nothing by age or size.
func compactsOnly(policy string) bool {
	return strings.Contains(policy, "compact") && !strings.Contains(policy, "delete")
}

// usageRetention is how long a topic keeps its messages; nil when its configuration did not come, or when nothing is deleted by age.
func usageRetention(tp *source.Topic) *int64 {
	switch {
	case tp.ConfigUnread || tp.Undescribable || compactsOnly(tp.CleanupPolicy):
		return nil
	case tp.RetentionRead || tp.RetentionMs != 0:
		return &tp.RetentionMs
	}
	ms := unresolvedRetentionMs(tp)
	return &ms
}

// withoutContext is the name of a subject without the context of the registry it is in (":.paris:orders-value").
func withoutContext(subject string) string {
	if rest, ok := strings.CutPrefix(subject, ":."); ok {
		if _, name, ok := strings.Cut(rest, ":"); ok {
			return name
		}
	}
	return subject
}

// cutRole gives the name that a subject has before -key or -value.
func cutRole(subject string) (string, bool) {
	for _, suffix := range []string{"-key", "-value"} {
		if base, ok := strings.CutSuffix(subject, suffix); ok {
			return base, true
		}
	}
	return "", false
}
