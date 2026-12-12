package diag

// The three problems of the internal topics of the Streams applications (info, one per cluster; the objects are the topics).
const (
	KindStreamsSingleCopy   = "streams_single_copy"
	KindStreamsNotCompacted = "streams_not_compacted"
	KindStreamsNotPurged    = "streams_not_purged"
)

// StreamsTopic is an internal topic of a Kafka Streams application that a check of the pass names. Since is the date (ms)
// from which the check holds, 0 when it is not dated; Value is the size the check measured in bytes (what the end of a
// repartition advanced, what a changelog holds), 0 when none.
type StreamsTopic struct {
	Name  string
	Since int64
	Value int64
	// Brokers hold the only copy of a changelog of one copy (sorted); none when not known or not that check.
	Brokers []int32
}

// StreamsIssue is one of the problems of the internal topics of the Streams applications: kind is given by the caller
// (KindStreamsSingleCopy, KindStreamsNotCompacted, KindStreamsNotPurged), so that the three share this builder. Info, one per cluster, the objects are the topics; false when none is named.
func StreamsIssue(in Input, kind string, topics []StreamsTopic) (Issue, bool) {
	if len(topics) == 0 {
		return Issue{}, false
	}
	items := make([]Item, 0, len(topics))
	var since int64
	for _, t := range topics {
		items = append(items, Item{Name: t.Name, Since: t.Since, Value: t.Value})
		if t.Since != 0 && (since == 0 || t.Since < since) {
			since = t.Since
		}
	}
	teams := in.ownersOf(kind, nameSeq(items))
	items, n := sortItems(items)
	return Issue{ID: kind, Kind: kind, Severity: Info, Focus: Focus{Topics: names(items)}, Items: items, Total: n, Since: since, Teams: teams}, true
}
