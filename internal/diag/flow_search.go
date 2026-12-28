package diag

import (
	"maps"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"koncierge/internal/model"
	"koncierge/internal/source"
)

// FlowSearch says how the free text of the filter of the flow was understood: the words that are in the name or the family of
// a topic or a consumer group, the words that are a place (the number of a broker, a rack, a machine) and the brokers they
// leave, the consumers (client.id or machine of a member) and how many members they leave, the source connectors, and the
// words that answer to nothing, which empty the flow.
type FlowSearch struct {
	Names []string `json:"names"`
	// Places are the words read as a place; Brokers the brokers all of them leave, empty when there is none in common.
	Places  []string `json:"places,omitempty"`
	Brokers []int32  `json:"brokers"`
	// Consumers are the words read as a consumer, and Members how many members all of them leave.
	Consumers []string `json:"consumers,omitempty"`
	Members   int      `json:"members"`
	// Connectors are the words read as the name of a source connector, which keeps the topics it writes to.
	Connectors []string `json:"connectors,omitempty"`
	Unknown    []string `json:"unknown,omitempty"`

	words     []string        // the words that name a topic or a group
	brokerSet map[int32]bool  // the brokers left, nil when no word is a place
	memberSet map[string]bool // the members left ("group/id"), nil when no word is a consumer
	topicSet  map[string]bool // the topics the connectors write to, nil when no word is a connector
	emptyFlow bool
}

// searchWords splits the text into words, a "broker" followed by a number being one word.
func searchWords(text string) []string {
	fields := strings.Fields(strings.ToLower(text))
	var out []string
	for i := 0; i < len(fields); i++ {
		if fields[i] == "broker" && i+1 < len(fields) && isDigits(fields[i+1]) {
			out = append(out, "broker "+fields[i+1])
			i++
			continue
		}
		out = append(out, fields[i])
	}
	return out
}

func isDigits(s string) bool {
	_, err := strconv.ParseUint(s, 10, 31)
	return err == nil
}

var brokerWord = regexp.MustCompile(`^broker ?(\d+)$`)

// ReadSearch understands the text of the filter of the flow, against the topology, the families and the source connectors
// (the writers of each topic). A word is, in this order: in the name or the family of a topic or a consumer group (a topic
// that answers wins over a rack of the same letters); else a place, the number of a broker ("broker 3", "broker3", or the
// number alone, exactly), a rack or a machine that contains it; else a consumer, in the client.id or the machine of a member;
// else a source connector; else unknown.
func ReadSearch(in Input, f *model.Families, writers map[string][]FlowWriter, text string) FlowSearch {
	s := FlowSearch{Names: []string{}, Brokers: []int32{}}
	words := searchWords(text)
	if len(words) == 0 || in.Topology == nil {
		return s
	}
	names := map[string]bool{}
	for i := range in.Topology.Topics {
		if tp := &in.Topology.Topics[i]; !tp.Internal {
			names[strings.ToLower(tp.Name)], names[strings.ToLower(f.Topic(tp.Name))] = true, true
		}
	}
	for _, g := range in.Lags {
		names[strings.ToLower(g.Group)], names[strings.ToLower(f.Group(g.Group))] = true, true
	}
	for i := range in.Topology.Groups {
		g := in.Topology.Groups[i].Name
		names[strings.ToLower(g)], names[strings.ToLower(f.Group(g))] = true, true
	}
	answers := func(w string) bool {
		for n := range names {
			if strings.Contains(n, w) {
				return true
			}
		}
		return false
	}
	machines := machinesOf(in)
	cross := func(set map[int32]bool, with map[int32]bool) map[int32]bool {
		if set == nil {
			return with
		}
		for id := range set {
			if !with[id] {
				delete(set, id)
			}
		}
		return set
	}
	for _, w := range words {
		if answers(w) {
			s.Names, s.words = append(s.Names, w), append(s.words, w)
			continue
		}
		// A place.
		ids := map[int32]bool{}
		place := false
		if m := brokerWord.FindStringSubmatch(w); m != nil || isDigits(w) {
			place = true
			n := w
			if m != nil {
				n = m[1]
			}
			for _, b := range in.Topology.Brokers {
				if strconv.Itoa(int(b.ID)) == strings.TrimLeft(n, "0") || n == "0" && b.ID == 0 {
					ids[b.ID] = true
				}
			}
			if m == nil && len(ids) == 0 {
				place = false // a number that is no broker is not a place
			}
		} else {
			for _, b := range in.Topology.Brokers {
				machine := machines[b.ID]
				if b.Rack != "" && strings.Contains(strings.ToLower(b.Rack), w) || machine != "" && strings.Contains(strings.ToLower(machine), w) {
					ids[b.ID] = true
				}
			}
			place = len(ids) > 0
		}
		if place {
			s.Places, s.brokerSet = append(s.Places, w), cross(s.brokerSet, ids)
			continue
		}
		// A consumer.
		found := map[string]bool{}
		for i := range in.Topology.Groups {
			g := &in.Topology.Groups[i]
			for j := range g.Members {
				m := &g.Members[j]
				if strings.Contains(strings.ToLower(m.ClientID), w) || strings.Contains(strings.ToLower(CleanHost(m.ClientHost)), w) {
					found[g.Name+"/"+m.ID] = true
				}
			}
		}
		if len(found) > 0 {
			if s.memberSet != nil {
				for k := range s.memberSet {
					if !found[k] {
						delete(s.memberSet, k)
					}
				}
			} else {
				s.memberSet = found
			}
			s.Consumers = append(s.Consumers, w)
			continue
		}
		// A source connector.
		topics := map[string]bool{}
		for topic, ws := range writers {
			if slices.ContainsFunc(ws, func(x FlowWriter) bool { return strings.Contains(strings.ToLower(x.Name), w) }) {
				topics[topic] = true
			}
		}
		if len(topics) > 0 {
			if s.topicSet != nil {
				for k := range s.topicSet {
					if !topics[k] {
						delete(s.topicSet, k)
					}
				}
			} else {
				s.topicSet = topics
			}
			s.Connectors = append(s.Connectors, w)
			continue
		}
		s.Unknown = append(s.Unknown, w)
	}
	s.Brokers = slices.Sorted(func(yield func(int32) bool) {
		for id := range s.brokerSet {
			if !yield(id) {
				return
			}
		}
	})
	if s.Brokers == nil {
		s.Brokers = []int32{}
	}
	s.Members = len(s.memberSet)
	s.emptyFlow = len(s.Unknown) > 0 || s.brokerSet != nil && len(s.brokerSet) == 0 || s.memberSet != nil && len(s.memberSet) == 0 || s.topicSet != nil && len(s.topicSet) == 0
	return s
}

// memberFilter keeps the members that the filter reduces the flow to ("group/member id"); nil keeps all of them.
type memberFilter map[string]bool

// asked narrows the filter to the members asked ("consumer group/member id"); with none asked it is left as it is.
func (m memberFilter) asked(ids []string) memberFilter {
	if len(ids) == 0 {
		return m
	}
	ask := memberFilter{}
	for _, id := range ids {
		ask[id] = true
	}
	if m != nil {
		maps.DeleteFunc(ask, func(k string, _ bool) bool { return !m[k] })
	}
	return ask
}

// count is how many members of the group the filter keeps; all of them when there is no filter.
func (m memberFilter) count(g *source.Group) int {
	if m == nil {
		return len(g.Members)
	}
	n := 0
	for i := range g.Members {
		if m[g.Name+"/"+g.Members[i].ID] {
			n++
		}
	}
	return n
}

// held gives the partitions of the topic that the members kept of the group hold, nil when it holds none.
func (m memberFilter) held(g *source.Group, topic string) map[int32]bool {
	if g == nil {
		return nil
	}
	var out map[int32]bool
	for i := range g.Members {
		if !m[g.Name+"/"+g.Members[i].ID] {
			continue
		}
		for _, p := range g.Members[i].Assigned[topic] {
			if out == nil {
				out = map[int32]bool{}
			}
			out[p] = true
		}
	}
	return out
}
