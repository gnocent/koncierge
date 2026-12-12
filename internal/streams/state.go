package streams

import "sort"

// StoreState is the size of one store: the leader size of each partition of its changelog, summed.
type StoreState struct {
	Name        string
	Changelog   string
	Bytes       int64
	Approx      bool
	Subtopology int
	// Complete: every partition of the changelog has a known size.
	Complete bool
}

// InstanceState is what one instance carries: Floor is its sure stores on the partitions it holds, Ceil adds the
// stores of an approximate sub-topology that share a partition number with it.
type InstanceState struct {
	ID, Host    string
	Floor, Ceil int64
}

// State is the state an application keeps, from the sizes of the leaders of its changelogs (abandoned ones are
// not in Application.Stores: they are excluded before the deduction).
type State struct {
	Total  int64
	Stores []StoreState
	// Complete: every store is complete.
	Complete bool
	// ByInstance is empty when every store is approximate (no share is told) or an instance is unknown.
	ByInstance []InstanceState
	// AllApprox: no store is sure: neither share per instance nor duration.
	AllApprox bool
	// CopiesMin and CopiesMax are the smallest and the largest replication factor among the changelogs of the stores whose
	// factor is known (the topology of the pass); 0 when none is known.
	CopiesMin, CopiesMax int
}

// StateOf computes the state of an application. sizes maps a changelog to the size of its partitions' leaders
// (-1: unknown). Instances give the partitions each one holds.
func StateOf(app Application, sizes map[string][]int64, instances []Instance) State {
	st := State{Complete: true, AllApprox: len(app.Stores) > 0}
	for _, s := range app.Stores {
		ss := StoreState{Name: s.Name, Changelog: s.Changelog, Approx: s.Approx, Subtopology: s.Subtopology, Complete: true}
		for _, b := range sizes[s.Changelog] {
			if b < 0 {
				ss.Complete = false
				continue
			}
			ss.Bytes += b
		}
		if len(sizes[s.Changelog]) == 0 {
			ss.Complete = false
		}
		st.Total += ss.Bytes
		st.Complete = st.Complete && ss.Complete
		if !s.Approx {
			st.AllApprox = false
		}
		st.Stores = append(st.Stores, ss)
	}
	if st.AllApprox || len(st.Stores) == 0 {
		return st
	}
	// the topics each sub-topology reads: its repartition, or the sources for the first
	reads := make([][]string, len(app.Subtopologies))
	for i, sub := range app.Subtopologies {
		if sub.Reads != "" {
			reads[i] = []string{sub.Reads}
		} else if i == 0 {
			for _, src := range app.Sources {
				reads[i] = append(reads[i], src.Topic)
			}
		}
	}
	for _, in := range instances {
		a := in.Assigned()
		is := InstanceState{ID: in.ID, Host: in.Host}
		numbers := map[int32]bool{}
		for _, ps := range a {
			for _, p := range ps {
				numbers[p] = true
			}
		}
		for _, s := range app.Stores {
			sz := sizes[s.Changelog]
			if s.Approx {
				for p := range numbers {
					if int(p) < len(sz) && sz[p] > 0 {
						is.Ceil += sz[p]
					}
				}
				continue
			}
			held := map[int32]bool{}
			if s.Subtopology < len(reads) {
				for _, t := range reads[s.Subtopology] {
					for _, p := range a[t] {
						held[p] = true
					}
				}
			}
			for p := range held {
				if int(p) < len(sz) && sz[p] > 0 {
					is.Floor += sz[p]
				}
			}
		}
		is.Ceil += is.Floor
		st.ByInstance = append(st.ByInstance, is)
	}
	sort.Slice(st.ByInstance, func(a, b int) bool {
		if st.ByInstance[a].ID != st.ByInstance[b].ID {
			return st.ByInstance[a].ID < st.ByInstance[b].ID
		}
		return st.ByInstance[a].Host < st.ByInstance[b].Host
	})
	return st
}
