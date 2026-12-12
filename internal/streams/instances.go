package streams

import (
	"regexp"
	"slices"
	"sort"
)

// the suffix that Kafka Streams adds to the client.id of each thread of an instance
// (<client.id>-StreamThread-<n>-consumer); copied from diag.ClientRoot, which also erases the UUID and so
// would merge the instances.
var threadSuffix = regexp.MustCompile(`-(StreamThread-\d+)-consumer$`)

// Member is one member of the group of an application, as the coordinator describes it.
type Member struct {
	ID       string
	ClientID string
	Host     string
	Assigned map[string][]int32 // topic -> partitions
}

// Thread is one thread of an instance: the member that carries it and what it was assigned.
type Thread struct {
	Name     string // "StreamThread-1"; empty when the client.id has no thread suffix
	MemberID string
	Assigned map[string][]int32
}

// Instance is one instance of an application: the client.id before the thread suffix and the address.
type Instance struct {
	ID   string
	Host string
	// Threads by name.
	Threads []Thread
	// NoSuffix: the client.id has no thread suffix, so the member is taken for an instance of one thread.
	NoSuffix bool
	// AtLeast: several members shared one client.id and one address and were counted as one thread, so the
	// instance may be more than one (two instances of the same identifier and address cannot be told apart).
	AtLeast bool
}

// Partitions is the number of partitions assigned to the instance, over its threads.
func (i Instance) Partitions() int {
	n := 0
	for _, t := range i.Threads {
		for _, ps := range t.Assigned {
			n += len(ps)
		}
	}
	return n
}

// Assigned is what the instance carries, per topic, sorted.
func (i Instance) Assigned() map[string][]int32 {
	out := map[string][]int32{}
	for _, t := range i.Threads {
		for topic, ps := range t.Assigned {
			out[topic] = append(out[topic], ps...)
		}
	}
	for _, ps := range out {
		slices.Sort(ps)
	}
	return out
}

func assignedCount(m map[string][]int32) int {
	n := 0
	for _, ps := range m {
		n += len(ps)
	}
	return n
}

// Instances groups the members of an application into instances and threads. An instance is the client.id
// before "-StreamThread-n-consumer" and the address. Two members of the same client.id and the same address are
// one thread (the older waits for its session to end): the one that carries partitions is kept, and the
// instance is marked AtLeast. A client.id without the suffix gives one instance of one thread per member, said
// by NoSuffix. Sorted by identifier then address; threads by name.
func Instances(members []Member) []Instance {
	type key struct{ id, host string }
	byKey := map[key]*Instance{}
	var order []key
	for _, m := range members {
		var k key
		var name string
		noSuffix := false
		if loc := threadSuffix.FindStringSubmatchIndex(m.ClientID); loc != nil {
			k = key{m.ClientID[:loc[0]], m.Host}
			name = m.ClientID[loc[2]:loc[3]]
		} else {
			// one instance per member: the member id tells them apart
			k = key{m.ClientID + "\x00" + m.ID, m.Host}
			noSuffix = true
		}
		in := byKey[k]
		if in == nil {
			id := k.id
			if noSuffix {
				id = m.ClientID
			}
			in = &Instance{ID: id, Host: m.Host, NoSuffix: noSuffix}
			byKey[k] = in
			order = append(order, k)
		}
		th := Thread{Name: name, MemberID: m.ID, Assigned: m.Assigned}
		if i := slices.IndexFunc(in.Threads, func(t Thread) bool { return t.Name == name }); i >= 0 {
			in.AtLeast = true
			if assignedCount(th.Assigned) > assignedCount(in.Threads[i].Assigned) {
				in.Threads[i] = th
			}
			continue
		}
		in.Threads = append(in.Threads, th)
	}
	out := make([]Instance, 0, len(order))
	for _, k := range order {
		in := *byKey[k]
		sort.Slice(in.Threads, func(a, b int) bool { return in.Threads[a].Name < in.Threads[b].Name })
		out = append(out, in)
	}
	sort.SliceStable(out, func(a, b int) bool {
		if out[a].ID != out[b].ID {
			return out[a].ID < out[b].ID
		}
		return out[a].Host < out[b].Host
	})
	return out
}
