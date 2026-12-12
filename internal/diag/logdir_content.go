package diag

import (
	"cmp"
	"slices"

	"koncierge/internal/source"
)

// sameDiskShare is how far apart the free space of two directories may be, as a share of their total, to be taken for one disk:
// two disks of the same model have the same total and nearly never the same free space.
const sameDiskShare = 0.001

// DirContent is what one log directory of a broker holds, as the last reading of the sizes says it (live only: the history keeps
// no directory of a replica).
type DirContent struct {
	Dir string `json:"dir"`
	// Replicas is the number of replicas in the directory, Led how many of them the broker leads, Bytes their sizes.
	Replicas int   `json:"replicas"`
	Led      int   `json:"led"`
	Bytes    int64 `json:"bytes"`
	// Offline is a directory the broker reports as failed; Total and Usable are -1 then, or when the broker does not say.
	Offline bool  `json:"offline,omitempty"`
	Total   int64 `json:"total"`
	Usable  int64 `json:"usable"`
	// SameDisk is true when another directory of the broker is, by its figures, on the same disk (SameDisk).
	SameDisk bool `json:"same_disk,omitempty"`
}

// SameDisk says whether two directories of a broker are on one disk: the same total and a free space equal to 0.1 % of the total
// near (the total alone would take two disks of one model for one). A directory whose figures are not read is on no disk.
func SameDisk(a, b source.LogDir) bool {
	if a.Total <= 0 || b.Total <= 0 || a.Usable < 0 || b.Usable < 0 || a.Offline || b.Offline || a.Err != "" || b.Err != "" {
		return false
	}
	if a.Total != b.Total {
		return false
	}
	diff := a.Usable - b.Usable
	if diff < 0 {
		diff = -diff
	}
	return float64(diff) <= sameDiskShare*float64(a.Total)
}

// LogDirContent lists the log directories of the broker with what each holds, sorted by directory. With a single directory every
// replica of the broker is in it (the sizes then name none); with several, a replica that names none is in none of them. A broker
// with no directory read gives nothing.
func LogDirContent(t *source.Topology, id int32) []DirContent {
	var out []DirContent
	for _, d := range t.LogDirs {
		if d.Broker == id {
			out = append(out, DirContent{Dir: d.Dir, Offline: d.Offline, Total: d.Total, Usable: d.Usable})
		}
	}
	if len(out) == 0 {
		return nil
	}
	slices.SortFunc(out, func(a, b DirContent) int { return cmp.Compare(a.Dir, b.Dir) })
	led := map[string]map[int32]bool{} // topic -> partitions that the broker leads
	for i := range t.Topics {
		for _, p := range t.Topics[i].Partitions {
			if p.Leader == id {
				if led[t.Topics[i].Name] == nil {
					led[t.Topics[i].Name] = map[int32]bool{}
				}
				led[t.Topics[i].Name][p.ID] = true
			}
		}
	}
	for _, s := range t.ReplicaSizes {
		if s.Broker != id {
			continue
		}
		at := 0
		if len(out) > 1 {
			var found bool
			if at, found = slices.BinarySearchFunc(out, s.Dir, func(c DirContent, dir string) int { return cmp.Compare(c.Dir, dir) }); !found {
				continue
			}
		}
		out[at].Replicas++
		out[at].Bytes += s.Size
		if led[s.Topic][s.Partition] {
			out[at].Led++
		}
	}
	if len(out) > 1 {
		dirs := make(map[string]source.LogDir, len(out))
		for _, d := range t.LogDirs {
			if d.Broker == id {
				dirs[d.Dir] = d
			}
		}
		for i := range out {
			for j := range out {
				if i != j && SameDisk(dirs[out[i].Dir], dirs[out[j].Dir]) {
					out[i].SameDisk = true
				}
			}
		}
	}
	return out
}
