package diag

import "slices"

// What the documentation of Apache Kafka says of the lines that can be upgraded to, as read on 2026-12-23. The product never
// goes to the Internet: the table is a constant, and what no page says is not in it.
const (
	kafkaUpgradeDoc   = "https://kafka.apache.org/44/getting-started/upgrade/"
	kafkaRebalanceDoc = "https://kafka.apache.org/44/operations/consumer-rebalance-protocol/"
	kafkaTxnDoc       = "https://kafka.apache.org/44/operations/transaction-protocol/"
)

// KafkaFeature is a feature that a line comes with, and the page that says so.
type KafkaFeature struct {
	ID  string `json:"id"`
	URL string `json:"url"`
}

// KafkaLine is one line of Kafka.
type KafkaLine struct {
	Line string `json:"line"`
	// Opens is what finalising the metadata on this line opens. Brings is what the line comes with and finalising alone does
	// not open, or is not said to.
	Opens  []KafkaFeature `json:"opens,omitempty"`
	Brings []KafkaFeature `json:"brings,omitempty"`
	// Back says whether the metadata can go back once finalised on this line; nil when the documentation does not say.
	Back   *bool  `json:"back,omitempty"`
	Latest bool   `json:"latest,omitempty"`
	URL    string `json:"url"`
}

// Why no line can be reached in one step.
const (
	NextsZooKeeper = "zookeeper" // migrate to KRaft first
	NextsTooOld    = "too_old"   // go through 3.9 first
	NextsUnread    = "unread"
)

// directFrom is the oldest line, of software and of metadata, that goes to any 4.x in one step, under KRaft.
const directFrom = "3.3"

var no, yes = false, true

var kafkaLines = []KafkaLine{
	{Line: "4.0", Back: &no, URL: kafkaUpgradeDoc,
		Opens: []KafkaFeature{{"consumer_protocol", kafkaRebalanceDoc}, {"transactions_v2", kafkaTxnDoc}}},
	{Line: "4.1", URL: kafkaUpgradeDoc, Brings: []KafkaFeature{{"share_groups_preview", kafkaUpgradeDoc}}},
	{Line: "4.2", Back: &yes, URL: kafkaUpgradeDoc,
		Brings: []KafkaFeature{{"share_groups", kafkaUpgradeDoc}, {"streams_protocol", kafkaUpgradeDoc}}},
	{Line: "4.3", Back: &no, URL: kafkaUpgradeDoc},
	{Line: "4.4", Back: &no, Latest: true, URL: kafkaUpgradeDoc, Brings: []KafkaFeature{{"share_groups_dlq", kafkaUpgradeDoc}}},
}

// KafkaPath is what finalising the metadata on the line to means for a cluster whose metadata are finalised on from: what
// opens and what comes adds up over the lines crossed, going back is refused as soon as one of them says so and not known as
// soon as one says nothing. false when from is not read, or to is not a line of the table after it.
func KafkaPath(from, to string) (KafkaLine, bool) {
	out, ok := KafkaLineOf(to)
	if !ok || from == "" || versionCmp(to, from) <= 0 {
		return KafkaLine{}, false
	}
	out.Opens, out.Brings, out.Back = nil, nil, &yes
	for _, l := range kafkaLines {
		if versionCmp(l.Line, from) <= 0 || versionCmp(l.Line, to) > 0 {
			continue
		}
		out.Opens = append(out.Opens, l.Opens...)
		out.Brings = append(out.Brings, l.Brings...)
		switch {
		case l.Back != nil && !*l.Back:
			out.Back = &no
		case l.Back == nil && (out.Back == nil || *out.Back):
			out.Back = nil
		}
	}
	return out, true
}

// KafkaLineOf is what the table says of one line taken alone (KafkaPath says what reaching it means); false for a line the
// table does not have.
func KafkaLineOf(line string) (KafkaLine, bool) {
	i := slices.IndexFunc(kafkaLines, func(l KafkaLine) bool { return l.Line == line })
	if i < 0 {
		return KafkaLine{}, false
	}
	return kafkaLines[i], true
}

// NextKafkaLines are the lines that a cluster whose oldest line is line reaches in one step, oldest first; why is set when
// there is none for a reason (NextsZooKeeper, NextsTooOld, NextsUnread), not for a cluster already on the latest.
func NextKafkaLines(line string, zookeeper bool) (nexts []KafkaLine, why string) {
	switch {
	case zookeeper:
		return nil, NextsZooKeeper
	case line == "":
		return nil, NextsUnread
	case versionCmp(line, directFrom) < 0:
		return nil, NextsTooOld
	}
	for _, l := range kafkaLines {
		if versionCmp(l.Line, line) > 0 {
			nexts = append(nexts, l)
		}
	}
	return nexts, ""
}
