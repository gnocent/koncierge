package diag

// ReadingInfo says what the problem reading_incomplete tells: what the last reading of the topology lacks against what
// another broker still holds. Broker is that other broker; it is nil in the doubt, when brokers are known and none
// answered the second opinion, or when the reading was the first and the total of another broker could not be had.
type ReadingInfo struct {
	// Topics and Partitions are what the reading lacks: the topics absent or short of partitions, and the partitions
	// missing in them. Topics is 0 at a first reading, which has no reference: Partitions is then the gap to the total
	// of the other broker.
	Topics     int    `json:"topics"`
	Partitions int    `json:"partitions"`
	Broker     *int32 `json:"broker,omitempty"`
}

// ReadingIncompleteIssue is the problem reading_incomplete: a broker that lags behind its peers served the reading of
// the topology, which lists fewer topics or partitions than the cluster has, and a deletion cannot be told from it by
// the metadata alone. A warning, once per cluster: the cluster is read and recorded as ever, the actions that compute
// on the whole cluster are refused (409 reading_incomplete) while it lasts. since is when it was first said (Unix ms).
func ReadingIncompleteIssue(topics, partitions int, broker *int32, since int64) Issue {
	return Issue{
		ID: KindReadingIncomplete, Kind: KindReadingIncomplete, Severity: Warn, Since: since,
		Reading: &ReadingInfo{Topics: topics, Partitions: partitions, Broker: broker},
	}
}
