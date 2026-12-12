package offsets

import (
	"errors"
	"fmt"
	"slices"
	"strings"
)

// ResetFile is the file of positions that kafka-consumer-groups and kafka-streams-application-reset read with --from-file: a line
// "topic,partition,offset", no header, for every partition of the topics, the position of the plan for those it moves and the one the
// group holds for the others. The Streams tool wants a line for each partition of the topics it is given (a single line makes it stop
// on a NullPointerException, as the bench of the lot B2b of the v30 showed), and a partial gesture must leave the rest where it is.
//
// topics gives the order; partitions the partitions of each topic (those that a move names are added); moves the changes of the plan
// (lines beyond those of the plan are not the business of a file); current the positions the group holds, by topic and partition.
// It is a pure function: the screen of the plans (web/src/lib/groupGestures.ts, resetFileText) and the tool of the assistant give the same
// file for the same plan, which the cases of testdata/reset_file.json hold on both sides.
//
// It refuses a plan that erases a position (no line says "no offset"), an empty file, and a partition that has neither a move nor a
// position: the tool would stop on it, and the file would not be the gesture.
func ResetFile(topics []string, partitions map[string][]int32, moves []Change, current map[string]map[int32]int64) (string, error) {
	var sb strings.Builder
	seen := map[string]bool{}
	var unknown []string
	lines := 0
	for _, topic := range topics {
		if seen[topic] {
			continue
		}
		seen[topic] = true
		at := map[int32]int64{}
		ids := slices.Clone(partitions[topic])
		for _, m := range moves {
			if m.Topic != topic {
				continue
			}
			if m.New < 0 {
				return "", ErrFileErases
			}
			at[m.Partition] = m.New
			ids = append(ids, m.Partition)
		}
		slices.Sort(ids)
		for _, id := range slices.Compact(ids) {
			offset, moved := at[id]
			if !moved {
				held, ok := current[topic][id]
				if !ok || held < 0 {
					unknown = append(unknown, fmt.Sprintf("%s/%d", topic, id))
					continue
				}
				offset = held
			}
			fmt.Fprintf(&sb, "%s,%d,%d\n", topic, id, offset)
			lines++
		}
	}
	switch {
	case len(unknown) > 0:
		return "", &MissingPositions{Partitions: unknown}
	case lines == 0:
		return "", ErrFileEmpty
	}
	return sb.String(), nil
}

// ErrFileErases refuses a plan that erases positions: a line of the file has an offset, and none says "no offset".
var ErrFileErases = errors.New("the plan erases positions: a file that does not name them would not do it")

// ErrFileEmpty refuses a file of no line.
var ErrFileEmpty = errors.New("the plan has no partition: there is no file")

// MissingPositions refuses a file for partitions that have neither a move nor a position of the group.
type MissingPositions struct{ Partitions []string }

func (m *MissingPositions) Error() string {
	first := m.Partitions[:min(len(m.Partitions), 5)]
	more := ""
	if len(m.Partitions) > len(first) {
		more = ", …"
	}
	return fmt.Sprintf("the group holds no position on %s%s, and the plan does not move it: the tool reads a line for each partition", strings.Join(first, ", "), more)
}
