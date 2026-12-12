package clusters

import (
	"koncierge/internal/placement"
)

// shownRefused is how many partitions a group of refusals names: the export of the preview writes them all, the screen names three.
const shownRefused = 5000

// refusedGroup counts the partitions that a plan cannot place for one reason, and names the first few.
type refusedGroup struct {
	Reason     string             `json:"reason"`
	N          int                `json:"n"`
	Partitions []refusedPartition `json:"partitions"`
}

type refusedPartition struct {
	Topic     string `json:"topic"`
	Partition int32  `json:"partition"`
}

// groupRefused groups the refusals of a plan by reason, in the order of the first of each.
func groupRefused(list []placement.Refusal) []refusedGroup {
	var out []refusedGroup
	at := map[string]int{}
	for _, r := range list {
		i, ok := at[r.Reason]
		if !ok {
			i = len(out)
			at[r.Reason] = i
			out = append(out, refusedGroup{Reason: r.Reason, Partitions: []refusedPartition{}})
		}
		out[i].N++
		if len(out[i].Partitions) < shownRefused {
			out[i].Partitions = append(out[i].Partitions, refusedPartition{r.Topic, r.Partition})
		}
	}
	return out
}
