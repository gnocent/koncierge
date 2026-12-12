package store

// ChangeTypes are the event types that the journal of audit counts as changes: what the collection saw change on a cluster and
// that someone did (not the states, which Events keeps: a leader, an ISR, a broker lost, a rebalance). It is the one place that
// lists them. replicas_changed is one (family moves): it is tied to the jobs of Koncierge that moved the partition, or said to be
// out of Koncierge. reassignment_started and reassignment_finished are states, they stay on Events.
// A lot that writes a new change type to the history adds it here with its family.
var ChangeTypes = []string{
	EvTopicCreated, EvTopicDeleted, EvTopicConfigChanged, EvPartitionsAdded,
	EvBrokerConfigChanged, EvQuorumVotersChanged,
	EvGroupDeleted, EvOffsetsRewound, EvOffsetsRemoved,
	EvACLAdded, EvACLRemoved,
	EvReplicasChanged,
}

var changeFamilies = map[string]string{
	EvTopicCreated: FamilyTopics, EvTopicDeleted: FamilyTopics, EvTopicConfigChanged: FamilyTopics, EvPartitionsAdded: FamilyTopics,
	EvGroupDeleted: FamilyGroups, EvOffsetsRewound: FamilyGroups, EvOffsetsRemoved: FamilyGroups,
	EvACLAdded: FamilyACL, EvACLRemoved: FamilyACL,
	EvReplicasChanged: FamilyMoves,
}

// ChangeFamily is the family of a change type, for the "kind" filter of the page (empty for the changes of a broker or of the
// quorum, which belong to none).
func ChangeFamily(eventType string) string { return changeFamilies[eventType] }

// ChangeTypesOf lists the change types of some families (all of them when none is asked).
func ChangeTypesOf(families []string) []string {
	if len(families) == 0 {
		return append([]string(nil), ChangeTypes...)
	}
	var out []string
	for _, t := range ChangeTypes {
		for _, f := range families {
			if changeFamilies[t] == f {
				out = append(out, t)
				break
			}
		}
	}
	return out
}
