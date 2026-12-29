package assistant

import (
	"encoding/json"
	"fmt"
	"koncierge/internal/diag"
	"koncierge/internal/store"
	"net/url"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	"koncierge/internal/source"
)

// topicTools are the tools on the topics.
func topicTools() []*Tool {
	return []*Tool{
		{
			Name: "list_topics",
			Description: "Topics of a cluster sorted and filtered on a criterion: size, produced or read rate, lag of their readers, partitions, problems. " +
				"size_bytes is one copy of the data, disk_bytes all its replicas, produced_bytes_s what is produced in bytes, an estimate from the mean size of the messages (mean_size_bytes), live only. By default the topics of the applications are listed: the technical ones (Kafka's own, Kafka Streams, Connect, MirrorMaker 2, those that start with _) are left out and counted by nature in hidden, which comes first; topics_in_cluster counts every topic of the cluster, the technical ones too, and topics_by_nature splits them (without a filter of the list); nature asks for one kind or all of them, internal for all, and a technical topic in trouble stays listed (shown_for_problem). Each topic carries the retention in force as the page of the topic computes it: retention_by is what decides now (size: retention.bytes is reached; time: the time set; size_soon: the size will decide before the time; not_yet: nothing has been deleted yet; unlimited; compacted; unknown), retention_kept_ms the real duration that a message stays (the median over its partitions), retention_fill the highest size over retention.bytes of a partition (1 is the limit), near_max a mean message size of half max.message.bytes or more; none of them at a date in the past. Sort by fill, kept or mean_size to find the topics that are full, that keep the least or that have the biggest messages. Use min_* to list the topics above a threshold " +
				"(\"the topics of more than 50 GB\": min_size_bytes 50e9), max_readers 0 for the topics with no reader (they hold data and no consumer group reads them, internal topics left out; open_screen's readers none; when not all consumer groups answered this is not known and none is listed, which is not zero), max_replication 1 " +
				"for those of a single copy, family, broker, team or tag to narrow, critical for the ones an operator marked critical in Koncierge, reader_names to name their readers. Live, each topic carries activity: its last write seen, and since when Koncierge watches (no write seen: none since that date); newest, only where that last write is open or unknown, the latest date of its messages (not a write date: see the guide, sheet topic-timestamps); last_read, when a consumer group last moved its position on the topic (last_read_open: none within 15 days, last_read_gone: the consumer group that read last no longer exists; none for a topic no consumer group reads); messages_kept_approx. state is the one state of a topic, the first true one of offline, under_min_isr, under_replicated, late (a consumer group that reads it is 5 minutes behind or more), abandoned (nobody reads it any more and a stopped one is that far behind), watch, unmeasured, no_reader, ok; unlike level, it counts what is read late. reader is its worst consumer group, the living ones first (age_s: its oldest unread message, in seconds), erased_in_ms the time before the retention deletes unread messages (erased: it did), at_risk that it is about to. states, late, at_risk and cause (the consumer group at fault on the most late topics) count every topic of the filters, whatever state and limit; they are left out with a min_*, max_* or problems_only filter. Sorted by size or by partitions, the list is a chart (the biggest topics)." + chartHint,
			Params: object(nil, map[string]any{
				"cluster":         argCluster,
				"q":               prop("string", "Only the topics whose name, family or team contains this."),
				"sort":            enum("Criterion of the order, largest first (age: the oldest unread message of the worst reader; name: alphabetical; size: by disk_bytes, every replica counted; fill: the highest fill of retention.bytes; kept: the real duration kept, the shortest first; mean_size: the mean size of a message; skew: the heaviest partition over the median; last_write: the oldest last write first; last_read: when a consumer group last moved its position on the topic, the oldest first; messages: the messages the logs keep).", "size", "rate", "read", "readers", "lag", "age", "partitions", "problems", "name", "fill", "kept", "mean_size", "skew", "last_write", "last_read", "messages"),
				"state":           prop("string", "Only the topics in these states, separated by commas: "+strings.Join(diag.TopicStates, ", ")+"."),
				"split":           enum("Live only: the topics under partitioned (a partition too heavy for the brokers or the consumers), over partitioned (many partitions that carry almost nothing, a load for the brokers), concentrated (held by half of the brokers or fewer, or led from one rack) or that break the rule of the racks (rule). Thresholds of alerts.partitioning; topics_partitioning gives the verdicts with their reasons and proposals.", "under", "over", "concentrated", "rule"),
				"family":          prop("string", "Only the topics of this family (families tool), such as the prefix of their names."),
				"team":            prop("string", "Only the topics this team owns (teams tool); - for those no team owns."),
				"tag":             prop("string", "Only the topics that carry this tag in the catalogue."),
				"critical":        prop("boolean", "Only the topics that an operator marked critical in Koncierge (each listed topic says critical when it is)."),
				"broker":          prop("string", "Only the topics with a replica on this broker (a number; several separated by commas)."),
				"group":           prop("string", "Only the topics that this consumer group has a position on."),
				"min_size_bytes":  prop("number", "Only the topics with at least that much data (one copy), in bytes."),
				"min_readers":     prop("number", "Only the topics read by at least that many consumer groups (\"read by more than one consumer group\": 2)."),
				"max_readers":     prop("number", "Only the topics read by at most that many consumer groups (0: the topics that hold data and no consumer group reads, internal topics left out, as readers none of open_screen)."),
				"max_replication": prop("number", "Only the topics with at most that many copies (1: a single copy)."),
				"reader_names":    prop("boolean", "Name the consumer groups that read each topic listed (the first five)."),
				"min_rate":        prop("number", "Only the topics produced at least that fast, in messages per second."),
				"min_lag":         prop("number", "Only the topics whose readers are at least that many messages behind, added up."),
				"problems_only":   prop("boolean", "Only the topics with partitions offline, under-replicated or under their minimum ISR."),
				"internal":        prop("boolean", "Include the technical topics (__consumer_offsets...): the same as nature all."),
				"nature":          enum("The kind of topics: user (default), kafka (its own topics), streams (Kafka Streams), connect (Connect, MirrorMaker 2), other (a name that starts with _), all.", topicNatures...),
				"min_mean_size":   prop("number", "Only the topics whose messages weigh at least that many bytes on average (a topic whose mean size is not known is left out)."),
				"read_idle":       enum("Only the topics no consumer group has read for more than 24 hours, 7 days or 15 days (a topic no consumer group reads is left out: say that with max_readers 0).", "24h", "7d", "15d"),
				"limit":           argLimit,
				"at":              argAt,
			}),
			run: listTopics,
		},
		{
			Name: "topics_partitioning",
			Description: "The number of partitions of the topics of a cluster, judged on the load: which are under partitioned (one reason is enough: a partition at or over under_rate, or over under_disk_share percent of the disk of a broker that holds it, " +
				"or a consumer group with as many members as partitions whose lag grows), which are over partitioned (many partitions that carry almost nothing but that every broker holds: a load for the brokers; the shares give the part of the replicas against the part of the writes, " +
				"and Koncierge does not measure what a replica costs), which are fine or not judged (not_user: only the topics of the applications are judged; no_rate, no_size), with the thresholds in force (alerts.partitioning, which the person changes on the screen of the alerts), " +
				"a proposal for each (add partitions, a new topic for a compacted one, a copy to fewer partitions, with the terms it takes the highest of; none, with its reason, when a consumer group at the ceiling reads nothing or when the number needed is not above the current one), " +
				"the 50 heaviest partitions of the cluster by messages produced, messages read and size, and the topics held by few brokers. Rates are means over 24 hours, bytes estimated (rate times the mean size of a message). " +
				"Each list gives its total and, when more than half of its topics share a reason, that cause. A skew between partitions is a fact; it says nothing of its cause. Live only. To act: plan_topic_partitions, plan_topic_copy.",
			Params: object(nil, map[string]any{
				"cluster": argCluster,
				"nature":  enum("The kind of topics: user (default, the only one judged), kafka, streams, connect, other, all.", topicNatures...),
				"q":       prop("string", "Only the topics whose name, family or team contains this."),
				"family":  prop("string", "Only the topics of this family."),
				"team":    prop("string", "Only the topics this team owns; - for those no team owns."),
				"broker":  prop("string", "Only the topics with a replica on this broker (a number; several separated by commas)."),
				"group":   prop("string", "Only the topics that this consumer group has a position on."),
				"limit":   argLimit,
			}),
			run: topicsPartitioning,
		},
		{
			Name: "topics_batching",
			Description: "Are my producers sending batches that are too small? For each topic that the agents of the brokers counted writes of (over the last 15 minutes at most, kept in memory only): messages, lots (produce requests, one per partition written) and bytes per second, the messages and bytes in a lot, " +
				"and whether it is to regroup. The topics are judged together, on the 50 most written (the others are not read): the candidates (lots well under the target) are taken from the biggest saving down, with those that spare at least half as much, while what is left is more than 5% of the requests of the cluster (of what the judged topics send when partial); the rest of the candidates are state little. state is regroup, little, few (too few messages to fill a lot, whatever is set) or full; spared is the share of the requests of the cluster the topics to regroup would spare (of the topics judged when partial is true: only the most written are read, others are written too); the top-level state is the cluster's: regroup, else few when the topics with too few messages, filled completely, would spare more than 5%, else little, else full. " +
				"The target is a lot of 16 KiB if 10 messages fit, else 128, 256 or 512 KiB (never over max.message.bytes of the topic), with how long the messages of a lot take to arrive (wait_ms, not the linger to set); keyed_messages is what a lot holds when the messages have keys and none waits more than a second (what one partition receives in that time), when fewer than target_messages: a pipeline_batch_size that takes longer than a second to fill gives larger lots. " +
				"For a topic to regroup, logstash is the block to copy into the Kafka output of Logstash: batch_size is the bytes of a lot (absent when 16 KiB is enough), buffer_memory the memory of the producer for the lots of all the partitions (absent when its default of 32 MiB holds them), linger_ms the wait before sending (20, only with a pipeline_batch_size of at least 500: alone it makes each worker wait at every send and can halve the throughput; absent otherwise), " +
				"pipeline_batch_size the events a pipeline worker takes at once (one setting, shared between the partitions when messages have keys and between the topics when one Logstash feeds several: the same value for all the topics to regroup when the lots aimed at add up to more than a third of 125 messages, so it must hold a lot for each, or the lots leave half empty whatever batch_size says; pipeline_for says which, key or topics; 500 at least, unless a worker would then hold more than 16 MiB: a smaller one comes without linger_ms; absent when its default of 125 is enough, and under 20 messages a second, when a worker sends what it has before any batch fills), pipeline_wait_ms how long a message may wait while that batch fills, at the rate read, with one worker, pipeline_wait_4_workers_ms with four (absent when each would receive under 20 messages a second: its batch then leaves before it is full), worker_bytes what a worker holds with it. " +
				"Compression is not measured: bytes are those the producers send, whatever the codec. Live only: at a past date, or with no agent (or agents that give no counters by topic), measured is false and there is no row; window_s is the span the rates stand on. " +
				"The rows come biggest saving first, cut to limit (total says how many there are). It says nothing of the cause of a small lot (a producer that flushes at once, a linger of 0, a few messages per partition).",
			Params: object(nil, map[string]any{
				"cluster": argCluster,
				"limit":   argLimit,
				"at":      argAt,
			}),
			run: topicsBatching,
		},
		{
			Name: "topics_growth",
			Description: "What topics, families or brokers (their disk) gained or lost between two dates, in bytes, signed: the growth over the period is the last value minus the last one known before it, so a negative figure is a fall (a purge; a topic deleted in the period is not ranked at all) " +
				"and a topic born in the period grows from its first value. The 36 biggest growths come first (with their share of the growth of all the rows that grew), then the biggest falls (up to 12, and limit leaves a quarter of its places to them while there are falls); rest folds the others with its signed sum. " +
				"A broker's figure is the disk it holds (broker_disk), never a percentage. Answers \"what grew most this week\" and \"who filled the disk\"; it says nothing of the cause. Sizes are those of one copy for topics and families. See the guide, sheet topic-timestamps.",
			Params: object([]string{"of"}, map[string]any{
				"cluster": argCluster,
				"of":      enum("What to rank.", "topics", "families", "brokers"),
				"from":    prop("string", "Start, RFC 3339 with its offset or a duration before now such as -7d; 24 hours before when left out."),
				"to":      prop("string", "End; now when left out."),
				"q":       prop("string", "Topics: only those whose name, family or team contains this. Families: those whose name or one of whose topics (name or team) contains this, kept whole."),
				"family":  prop("string", "Topics and families: only the topics of this family."),
				"team":    prop("string", "Topics and families: only the topics this team owns; - for those no team owns."),
				"tag":     prop("string", "Topics and families: only the topics that carry this tag in the catalogue."),
				"limit":   argLimit,
			}),
			run: topicsGrowth,
		},
		{
			Name: "topic_detail",
			Description: "One topic (undescribable true, with a note, when it can no longer be described: nonexistent or the right Describe lost): partitions, replication, minimum ISR, size, produced rate, configuration, the partitions in trouble, " +
				"how its leaders and data spread over the brokers, and the consumer groups that read it, what is wrong first, with their lag, delay and where they stand (stands_at, gap_s between their partitions, far the partitions that trail, lost_messages, retention_left_s before the retention deletes what is not read; a value left out is not measured, never 0; spread_s between the most and the least late reader, undated_readers not measured). Also its team, " +
				"and the description and tags of its entry in the catalogue, each when it has one, and critical when an operator marked it so in Koncierge; declared_by names the Connect cluster that declares it as one of its internal topics, when one does. " +
				"Live, activity gives the last write Koncierge saw into it, kept without a limit (older than the data too), and since when Koncierge watches the cluster: " +
				"a topic with no last write has none seen since that date, not necessarily never. Live, retention says which of the two limits decides now and how long a message really stays " +
				"(the verdict of list_topics, the partitions by verdict, the shortest, median and longest duration, the highest fill, the fullest partitions, and for a size that decides the retention.bytes that would keep the time set, with the disk it costs); " +
				"messages_kept_approx is what the logs hold (offsets: a compacted topic holds fewer messages); produced_bytes_s is produced_msg_s in bytes, an estimate from the mean size of the messages (mean_size_bytes), live only. " +
				"newest (live) is the latest date of its messages, only where the last write is open or unknown, with the clock it comes from (CreateTime: the producer's; LogAppendTime: the broker's): never a write date, and a date in the future is not given as one; " +
				"future names the partitions with a message dated ahead of the threshold and when the purge goes on; newest_first_tour says how far the first reading goes; last_read says when a consumer group last moved its position (see the guide, sheet topic-timestamps). " +
				"" +
				"page_state (the pill of its page) and advice (what to do about it, two at most, the most serious first): advice absent means not judged, [] means nothing to do. A reader that lost messages may have lost_from: when the first one was deleted unread, at the earliest, reckoned, not observed; absent when not known. " +
				"With config true, configuration gives every entry of the configuration of the topic as the cluster says it now: its raw value, " +
				"readable (kind, the value in milliseconds, bytes or percent, a code for a special value such as unlimited), its source, default (what Kafka sets when nothing does) and inherited (what it would become without the override), " +
				"those set on the topic first; when the cluster does not answer, configuration_stale_at dates what the collection knows and configuration_reason says why. notes: the notes of the organization that speak of it (3 at most: title, link, to_review; never the text).",
			Params: object([]string{"topic"}, map[string]any{"cluster": argCluster, "topic": prop("string", "Name of the topic."), "config": prop("boolean", "Add configuration: every entry with its readable value, source, default and inherited value (live; at a date in the past only the keys set on the topic are given, as config). On retention.bytes, retention.ms, min.insync.replicas and unclean.leader.election.enable, effect says what the setting does on this topic: ok, level (warn or bad) when it bites, code and params (size_first: the size erases from these partitions before the time, the shortest keeping kept_ms; reader_at_end: the retention catches up with this consumer group, behind_ms behind; none_may_stop or one_copy: of the minimum ISR; stale_leader: an election may lose messages). Absent: not judged, or not measured."), "placement_history": prop("boolean", "Add placement_history: the leader, the replicas and the in-sync replicas over the 24 hours before at (or now), for the partitions that changed or are not whole (none listed means that no change was seen); the 20 that changed most, with their 10 latest states each, partitions_concerned and states_total counting the others."), "distribution": prop("boolean", "Add distribution: how the partitions share the load on eight axes (size, messages and bytes produced, read, lag, leaders and replicas by broker, replicas by rack), each with its skew (the heaviest over the median, or over the fair share of a broker), its level and, as outliers, what carries twice that reference or more, the heaviest first (never on lag or racks; absent when none, or when more than a third of the partitions would be named), the share of the partitions led by their preferred replica, the partitions that break the rule of the racks and, live, the verdict on the number of partitions with its proposal and, as late, for each partition read late the consumer group whose oldest unread message has waited the longest (an empty list: nobody is late). A skew is a fact about the partitions; it says nothing of the cause (keys, a producer that chooses its partition)."), "profile": prop("boolean", "Add profile: the messages written each day over 15 days in whole days of the zone tz, the median of the complete days, the peak day and, from two complete days, the busiest hour (live or at a date; from the series of the end offsets)."), "tz": prop("string", "With profile: an IANA zone name such as Europe/Paris; UTC when left out."), "batches": prop("boolean", "Add batches: the last count of the record batches of the topic (codec, batches, records, bytes per partition, on up to 8 partitions; median and spread of the messages per batch; the gain of compression: size of the uncompressed batches read and what they would weigh with lz4 and with zstd, absent when none was uncompressed; who examined, for a caller who may read messages) if one was made, examined false otherwise. It is read from the page of the topic by a person, never by this tool: nothing is read from the brokers."), "forms": prop("boolean", "Add forms: the structure (fields met with their genre, shapes, where the shape changed) of the last reading of messages that the caller made on the page of the topic, from memory: nothing is read from the brokers. Field names are given only where a schema declares them, the others are numbered fields; no value, no size. examined false when none was kept."), "keys": prop("boolean", "Add keys: examined false unless the caller counted the keys of a window of time from the page of the topic; then examined true with numbers only (window, date, messages counted, distinct keys, share of the first keys, messages without a key, partitions cut or unread): never a key, a fingerprint or a size. This tool never starts that reading."), "readings": prop("boolean", "Add readings: the saved readings of the caller on the topic (name, scope, link that opens the reading without reading anything); never their filters or their address."), "at": argAt, "open": argOpen}),
			run:    topicDetail,
		},
	}
}

// readerFar is a partition of a reader that trails the others.
type readerFar struct {
	Partition int32  `json:"partition"`
	AgeMs     int64  `json:"age_ms"`
	Lag       *int64 `json:"lag,omitempty"`
}

// topicItem is a topic of the list of the API.
type topicItem struct {
	Name            string           `json:"name"`
	Family          string           `json:"family"`
	Partitions      int              `json:"partitions"`
	Replication     int              `json:"replication"`
	MinISR          int              `json:"min_isr"`
	Offline         int              `json:"offline"`
	UnderReplicated int              `json:"under_replicated"`
	UnderMinISR     int              `json:"under_min_isr"`
	Rate            *float64         `json:"rate"`
	BytesRate       *float64         `json:"bytes_rate"`
	MeanSize        *int64           `json:"mean_size"`
	Bytes           int64            `json:"bytes"`
	Lag             int64            `json:"lag"`
	Read            *float64         `json:"read"`
	Readers         int              `json:"readers"`
	ReadPartial     bool             `json:"read_partial"`
	NoReader        *bool            `json:"no_reader"`
	Brokers         []int32          `json:"brokers"`
	Team            string           `json:"team"`
	Tags            []string         `json:"tags"`
	Critical        bool             `json:"critical"`
	Activity        *topicActivityIn `json:"activity"`
	MessagesApprox  *int64           `json:"messages_approx"`
	LastRead        *int64           `json:"last_read"`
	LastReadOpen    bool             `json:"last_read_open"`
	LastReadGone    bool             `json:"last_read_gone"`
	Newest          *topicNewestIn   `json:"newest"`
	// The retention in force (live only) and the nature of the topic.
	RetentionBy     string      `json:"retention_by"`
	RetentionKeptMs *int64      `json:"retention_kept_ms"`
	RetentionFill   *float64    `json:"retention_fill"`
	NearMax         bool        `json:"near_max"`
	Skew            *float64    `json:"skew"`
	SkewOn          string      `json:"skew_on"`
	Split           string      `json:"split"`
	Concentrated    bool        `json:"concentrated"`
	RuleBroken      int         `json:"rule_broken"`
	Nature          string      `json:"nature"`
	ShownForProblem bool        `json:"shown_for_problem"`
	Level           *diag.Level `json:"level"`
	topicStateIn
}

// topicStateIn is the state of a topic in the API, and what it says of its readers.
type topicStateIn struct {
	State      string                 `json:"state,omitempty"`
	Reader     *diag.TopicReaderWorst `json:"reader,omitempty"`
	ErasedInMs *int64                 `json:"erased_in_ms,omitempty"`
	Erased     bool                   `json:"erased,omitempty"`
	AtRisk     bool                   `json:"at_risk,omitempty"`
}

// topicNatures are the values of nature of the list of topics, those of the API.
var topicNatures = []string{"user", "kafka", "streams", "connect", "other", "all"}

// topicActivityIn is the object activity of the API: what Koncierge has seen of the writes into a topic, kept without
// a limit.
type topicActivityIn struct {
	LastWrite     *int64 `json:"last_write"`
	ObservedSince int64  `json:"observed_since"`
}

// topicNewestIn is the latest date of the messages of a topic in the API (past ones only), with the clock it comes from.
type topicNewestIn struct {
	At      *int64 `json:"at"`
	Clock   string `json:"clock"`
	ReadAt  int64  `json:"read_at"`
	Pending bool   `json:"pending"`
}

// out says it in dates. It is a date of the messages, never a write date, and the clock tells whose it is.
func (n *topicNewestIn) out(x *exec) map[string]any {
	if n == nil {
		return nil
	}
	o := map[string]any{}
	if n.At != nil {
		o["latest_message_date"] = x.date(*n.At)
	}
	if n.Clock != "" {
		o["clock"] = n.Clock // CreateTime: the producer's clock; LogAppendTime: the broker's
	}
	if n.ReadAt > 0 {
		o["read_at"] = x.date(n.ReadAt)
	}
	if n.Pending {
		o["partitions_not_read_yet"] = true
	}
	return o
}

// topicActivityOut says it in dates: the last write seen and since when Koncierge has watched; without a write seen,
// the answer says that none was, and since when.
func (x *exec) topicActivity(in *topicActivityIn) map[string]any {
	if in == nil {
		return nil
	}
	out := map[string]any{}
	if in.ObservedSince > 0 {
		out["observed_since"] = x.date(in.ObservedSince)
	}
	if in.LastWrite != nil {
		out["last_write"] = x.date(*in.LastWrite)
	} else if in.ObservedSince > 0 {
		out["no_write_seen_since_observed_since"] = true
	}
	return out
}

// lastReadNote says what an absent or open last_read means, so that it is not read as never.
func lastReadNote(t topicItem) string {
	switch {
	case t.LastReadOpen:
		return "no reading seen within 15 days (the data stop there): older than that, not never"
	case t.LastReadGone && t.LastRead != nil:
		return "the consumer group that read last no longer exists"
	}
	return ""
}

func listTopics(x *exec, a args) (any, error) {
	id, err := x.cluster(a)
	if err != nil {
		return nil, err
	}
	q := url.Values{}
	if err := x.at(a, q); err != nil {
		return nil, err
	}
	link := url.Values{}
	if v := q.Get("at"); v != "" {
		link.Set("at", v)
	}
	minSize, hasSize := a.num("min_size_bytes")
	minRate, hasRate := a.num("min_rate")
	minLag, hasLag := a.num("min_lag")
	minReaders, hasReaders := a.num("min_readers")
	maxReaders, hasMaxReaders := a.num("max_readers")
	maxRepl, hasMaxRepl := a.num("max_replication")
	// Filters that the order does not follow: the whole list is read.
	other := hasMaxReaders || hasMaxRepl
	problems := a.flag("problems_only")
	sortBy := a.str("sort")
	sortAsked := sortBy != "" // a chart only for an order that was asked for: the default order is no question about the biggest
	// A threshold sorts on its measure, so that the matches come first and
	// the reading stops below it.
	switch {
	case sortBy != "":
	case hasSize:
		sortBy = "size"
	case hasRate:
		sortBy = "rate"
	case hasLag:
		sortBy = "lag"
	case hasReaders:
		sortBy = "readers"
	case problems:
		sortBy = "problems"
	default:
		sortBy = "size"
	}
	key := map[string]string{"size": "bytes"}[sortBy]
	if key == "" {
		key = sortBy
	}
	q.Set("sort", key)
	if sortBy != "name" && sortBy != "kept" { // the shortest duration kept comes first
		q.Set("desc", "true")
	}
	if s := a.str("q"); s != "" {
		q.Set("q", s)
	}
	if s := a.str("family"); s != "" {
		q.Set("family", s)
	}
	if s := a.str("team"); s != "" {
		q.Set("team", s)
	}
	if s := a.str("group"); s != "" {
		q.Set("group", s)
	}
	if a.given("broker") { // a number would stop at the comma of several
		v := strings.ReplaceAll(a.str("broker"), " ", "")
		if !brokerList.MatchString(v) {
			return nil, fmt.Errorf("broker must be a broker number, or several separated by commas")
		}
		q.Set("broker", v)
	}
	if s := strings.TrimSpace(a.str("tag")); s != "" {
		q.Set("tag", s)
	}
	if a.flag("critical") {
		q.Set("critical", "true")
	}
	if a.flag("internal") {
		q.Set("internal", "true")
	}
	if a.given("nature") {
		v := strings.ToLower(strings.TrimSpace(a.str("nature")))
		if !slices.Contains(topicNatures, v) {
			return nil, fmt.Errorf("nature must be one of %v", topicNatures)
		}
		q.Set("nature", v)
	}
	if a.given("min_mean_size") {
		n, err := whole(a, "min_mean_size")
		if err != nil {
			return nil, err
		}
		if n > 0 {
			q.Set("min_mean_size", strconv.FormatInt(n, 10))
		}
	}
	if a.given("read_idle") {
		v := strings.ToLower(strings.TrimSpace(a.str("read_idle")))
		if !slices.Contains([]string{"24h", "7d", "15d"}, v) {
			return nil, fmt.Errorf("read_idle must be one of 24h, 7d, 15d")
		}
		q.Set("read_idle", v)
	}
	if a.given("split") {
		v := strings.ToLower(strings.TrimSpace(a.str("split")))
		if !slices.Contains([]string{"under", "over", "concentrated", "rule"}, v) {
			return nil, fmt.Errorf("split must be one of under, over, concentrated, rule")
		}
		q.Set("split", v)
	}
	if v := strings.ToLower(strings.ReplaceAll(a.str("state"), " ", "")); v != "" {
		for _, s := range strings.Split(v, ",") {
			if !slices.Contains(diag.TopicStates, s) {
				return nil, fmt.Errorf("state must be among %s", strings.Join(diag.TopicStates, ", "))
			}
		}
		q.Set("state", v)
	}
	q.Set("activity", "true")
	limit := a.limit(20, 50)
	type out struct {
		Name        string   `json:"name"`
		Family      string   `json:"family,omitempty"`
		Partitions  int      `json:"partitions"`
		Replication int      `json:"replication"`
		SizeBytes   int64    `json:"size_bytes"`
		DiskBytes   int64    `json:"disk_bytes"`
		Produced    *float64 `json:"produced_msg_s,omitempty"`
		// ProducedBytes is Produced in bytes, an estimate, live only.
		ProducedBytes *float64 `json:"produced_bytes_s,omitempty"`
		MeanSize      *int64   `json:"mean_size_bytes,omitempty"`
		Read          *float64 `json:"read_msg_s,omitempty"`
		Readers       int      `json:"readers"`
		ReadPartial   bool     `json:"read_partial,omitempty"`
		ReadBy        []ref    `json:"read_by,omitempty"`
		Team          string   `json:"team,omitempty"`
		Tags          []string `json:"tags,omitempty"`
		Critical      bool     `json:"critical,omitempty"`
		Lag           int64    `json:"lag,omitempty"`
		Problems      int      `json:"partitions_in_trouble,omitempty"`
		// Activity is the last write seen into the topic, and since when Koncierge watches (live only).
		Activity map[string]any `json:"activity,omitempty"`
		// The latest date of the messages, where the last write is open or unknown; when a group last read; the messages the logs keep.
		Newest       map[string]any `json:"newest,omitempty"`
		LastRead     string         `json:"last_read,omitempty"`
		LastReadNote string         `json:"last_read_note,omitempty"`
		MessagesKept *int64         `json:"messages_kept_approx,omitempty"`
		// The retention in force and what the topic is (see the description of the tool).
		Nature          string   `json:"nature,omitempty"`
		ShownForProblem bool     `json:"shown_for_problem,omitempty"`
		Level           string   `json:"level,omitempty"`
		Cause           string   `json:"cause,omitempty"`
		RetentionBy     string   `json:"retention_by,omitempty"`
		RetentionKeptMs *int64   `json:"retention_kept_ms,omitempty"`
		RetentionFill   *float64 `json:"retention_fill,omitempty"`
		NearMax         bool     `json:"near_max,omitempty"`
		// The distribution of the partitions (live only): the skew, what it is measured on, the verdict on the number of partitions.
		Skew         *float64 `json:"skew,omitempty"`
		SkewOn       string   `json:"skew_on,omitempty"`
		Split        string   `json:"split,omitempty"`
		Concentrated bool     `json:"concentrated,omitempty"`
		RuleBroken   int      `json:"partitions_breaking_the_rack_rule,omitempty"`
		Link         string   `json:"link"`
		topicStateIn
	}
	// What the list adds up over the topics of its filters.
	type sums struct {
		States map[string]int `json:"states"`
		Late   int            `json:"late"`
		AtRisk int            `json:"at_risk"`
		Cause  *struct {
			Group  string `json:"group"`
			Topics int    `json:"topics"`
		} `json:"cause"`
	}
	var summary *sums
	res := []out{}
	total, matched := 0, 0
	var hidden, natures map[string]int
	const page = 1000
	for offset := 0; ; offset += page {
		q.Set("offset", fmt.Sprint(offset))
		q.Set("limit", fmt.Sprint(page))
		var list struct {
			Total   int            `json:"total"`
			Hidden  map[string]int `json:"hidden"`
			Natures map[string]int `json:"natures"`
			Items   []topicItem    `json:"items"`
			Summary *sums          `json:"summary"`
		}
		if err := x.get("/clusters/"+esc(id)+"/topics", q, &list); err != nil {
			return nil, err
		}
		total = list.Total
		if offset == 0 {
			hidden, natures, summary = list.Hidden, list.Natures, list.Summary
		}
		below := false
		for _, t := range list.Items {
			size := t.Bytes
			if t.Replication > 0 {
				size = t.Bytes / int64(t.Replication)
			}
			trouble := t.Offline + t.UnderReplicated + t.UnderMinISR
			rate, read := 0.0, 0.0
			if t.Rate != nil {
				rate = *t.Rate
			}
			if t.Read != nil {
				read = *t.Read
			}
			switch {
			case sortBy == "size" && hasSize && t.Bytes < int64(minSize),
				sortBy == "rate" && hasRate && rate < minRate,
				sortBy == "lag" && hasLag && float64(t.Lag) < minLag,
				sortBy == "readers" && hasReaders && float64(t.Readers) < minReaders,
				sortBy == "problems" && problems && trouble == 0:
				below = true
			}
			if below {
				break
			}
			if (hasSize && float64(size) < minSize) || (hasRate && rate < minRate) || (hasLag && float64(t.Lag) < minLag) ||
				(hasReaders && float64(t.Readers) < minReaders) || (problems && trouble == 0) ||
				(hasMaxReaders && float64(t.Readers) > maxReaders) || (hasMaxReaders && maxReaders < 1 && (t.NoReader == nil || !*t.NoReader)) || (hasMaxRepl && float64(t.Replication) > maxRepl) {
				continue
			}
			matched++
			if len(res) < limit {
				o := out{Name: t.Name, Family: t.Family, Partitions: t.Partitions, Replication: t.Replication, SizeBytes: size, DiskBytes: t.Bytes,
					Readers: t.Readers, ReadPartial: t.ReadPartial, Team: t.Team, Tags: t.Tags, Critical: t.Critical, Lag: t.Lag, Problems: trouble, Activity: x.topicActivity(t.Activity), Newest: t.Newest.out(x), MessagesKept: t.MessagesApprox, LastReadNote: lastReadNote(t), Link: x.link("/c/"+esc(id)+"/t/"+esc(t.Name), link),
					Nature: t.Nature, ShownForProblem: t.ShownForProblem, RetentionBy: t.RetentionBy, RetentionKeptMs: t.RetentionKeptMs, RetentionFill: t.RetentionFill, NearMax: t.NearMax,
					Skew: t.Skew, SkewOn: t.SkewOn, Split: t.Split, Concentrated: t.Concentrated, RuleBroken: t.RuleBroken, topicStateIn: t.topicStateIn}
				o.Level, o.Cause = levelOfRow(t.Level)
				if t.LastRead != nil {
					o.LastRead = x.date(*t.LastRead)
				}
				if t.Rate != nil {
					r := round(rate)
					o.Produced = &r
				}
				o.ProducedBytes, o.MeanSize = wholeBytes(t.BytesRate, false), t.MeanSize
				if t.Read != nil {
					r := round(read)
					o.Read = &r
				}
				res = append(res, o)
			}
		}
		if below || offset+page >= list.Total || (!hasSize && !hasRate && !hasLag && !hasReaders && !problems && !other && len(res) >= limit) {
			break
		}
	}
	// The names of the readers: the list of the groups gives the topics of each.
	readersCut := ""
	if a.flag("reader_names") && len(res) > 0 {
		var groups struct {
			Total int `json:"total"`
			Items []struct {
				Name   string   `json:"name"`
				Topics []string `json:"topics"`
			} `json:"items"`
		}
		gq := url.Values{"limit": {"10000"}, "sort": {"name"}}
		if v := q.Get("at"); v != "" {
			gq.Set("at", v)
		}
		if err := x.get("/clusters/"+esc(id)+"/groups", gq, &groups); err != nil {
			return nil, err
		}
		if groups.Total > len(groups.Items) {
			readersCut = fmt.Sprintf("the readers are named from the first %d of %d groups", len(groups.Items), groups.Total)
		}
		by := map[string][]string{}
		for _, g := range groups.Items {
			for _, t := range g.Topics {
				by[t] = append(by[t], g.Name)
			}
		}
		// Each reader with the link of its reading of the topic: the pair.
		for i := range res {
			for _, g := range top(by[res[i].Name], 5) {
				res[i].ReadBy = append(res[i].ReadBy, ref{Name: g, Link: x.link("/c/"+esc(id)+"/g/"+esc(g)+"/t/"+esc(res[i].Name), link)})
			}
		}
	}
	// Without a filter of the tool, the API counted them all; its total is
	// that of the cluster only without q or family.
	if !hasSize && !hasRate && !hasLag && !hasReaders && !problems && !other {
		matched = total
	}
	ans := map[string]any{"cluster": id, "sort": sortBy, "matched": matched}
	if len(hidden) > 0 {
		ans["hidden"] = hidden
		ans["hidden_note"] = "technical topics left out by nature (user by default); nature all or internal lists them, a search by name (q) finds them too"
	}
	// The topics of the cluster, all of them, whatever nature is listed: the list counts them by nature at the filters it was given, so
	// the count holds only without any (a search, a family, a team, a tag, a consumer group, a broker, critical, a threshold of the mean size).
	if q.Get("q") == "" && q.Get("family") == "" && q.Get("team") == "" && q.Get("tag") == "" && q.Get("group") == "" && q.Get("broker") == "" && q.Get("critical") == "" && q.Get("min_mean_size") == "" && q.Get("state") == "" && len(natures) > 0 {
		all := 0
		for _, n := range natures {
			all += n
		}
		ans["topics_in_cluster"] = all
		ans["topics_by_nature"] = natures
	}
	// The counts of the list hold only without a filter that the tool applies itself.
	if summary != nil && !hasSize && !hasRate && !hasLag && !hasReaders && !problems && !other {
		ans["states"], ans["late"], ans["at_risk"] = summary.States, summary.Late, summary.AtRisk
		if summary.Cause != nil {
			ans["cause"] = summary.Cause
		}
	}
	if matched > len(res) {
		ans["note"] = fmt.Sprintf("%d topics match, the first %d are listed", matched, len(res))
	}
	if readersCut != "" {
		ans["warning"] = readersCut
	}
	ans = fit(ans, "topics", res)
	// The list, in the order of its size or of its partitions, drawn as a ranking: when that order was asked for, not
	// when it is the default one, which would deposit a chart at every call.
	if measure := map[string]string{"size": "topics_size", "partitions": "topics_partitions"}[sortBy]; measure != "" && sortAsked {
		at, _ := x.when(a, "at")
		if at == 0 {
			at = x.env.Now.UnixMilli()
		}
		bars := make([]ChartItem, len(res))
		for i, r := range res {
			bars[i] = ChartItem{Label: r.Name, Value: float64(r.SizeBytes), Link: r.Link}
			if sortBy == "partitions" {
				bars[i].Value = float64(r.Partitions)
			}
		}
		unit := map[string]string{"size": "bytes", "partitions": "partitions"}[sortBy]
		if cid := x.deposit(barsChart(measure, unit, id, 0, at, at, bars, matched)); cid != "" {
			ans["chart_id"] = cid
		}
	}
	return ans, nil
}

func topicDetail(x *exec, a args) (any, error) {
	id, err := x.cluster(a)
	if err != nil {
		return nil, err
	}
	name := a.str("topic")
	if name == "" {
		return nil, fmt.Errorf("topic is required")
	}
	q := url.Values{}
	if err := x.at(a, q); err != nil {
		return nil, err
	}
	var t struct {
		At            int64 `json:"at"`
		Undescribable bool  `json:"undescribable"`
		Summary       struct {
			Level       *diag.Level `json:"level"`
			State       string      `json:"state"`
			Partitions  int         `json:"partitions"`
			Replication int         `json:"replication"`
			MinISR      int         `json:"min_isr"`
			Internal    bool        `json:"internal"`
			Rate        *float64    `json:"rate"`
			BytesRate   *float64    `json:"bytes_rate"`
			MeanSize    *int64      `json:"mean_size"`
			End         *int64      `json:"end"`
			// Its team, and its entry in the catalogue (what people say of it in
			// Koncierge): each is left out of the answer when empty.
			Team        string           `json:"team"`
			Description string           `json:"description"`
			Tags        []string         `json:"tags"`
			Critical    bool             `json:"critical"`
			Activity    *topicActivityIn `json:"activity"`
			// Live: what the logs keep (offsets) and the cleanup policy.
			MessagesApprox *int64 `json:"messages_approx"`
			Policy         string `json:"policy"`
			// The latest message date (where the last write is open or unknown), the partitions dated ahead, the last read.
			Newest *topicNewestIn `json:"newest"`
			Future *struct {
				Partitions []int32 `json:"partitions"`
				Until      *int64  `json:"until"`
			} `json:"future"`
			LastRead     *int64 `json:"last_read"`
			LastReadOpen bool   `json:"last_read_open"`
			LastReadGone bool   `json:"last_read_gone"`
			DeclaredBy   string `json:"declared_by"`
		} `json:"summary"`
		// State is the pill of the page and Advice what to do about it, passed as served.
		PageState json.RawMessage `json:"state"`
		Advice    json.RawMessage `json:"advice"`
		Tour      *struct {
			Read  int   `json:"read"`
			Total int   `json:"total"`
			ETA   int64 `json:"eta"`
		} `json:"tour"`
		Retention  *retentionIn      `json:"retention"`
		Config     map[string]string `json:"config"`
		Partitions []struct {
			ID       int32   `json:"id"`
			Leader   int32   `json:"leader"`
			Replicas []int32 `json:"replicas"`
			ISR      []int32 `json:"isr"`
			Adding   []int32 `json:"adding"`
			Rate     float64 `json:"rate"`
			Size     int64   `json:"size"`
			Newest   *struct {
				At     int64 `json:"at"`
				Future bool  `json:"future"`
				Denied bool  `json:"denied"`
			} `json:"newest"`
		} `json:"partitions"`
	}
	base := "/clusters/" + esc(id) + "/topics/" + esc(name)
	topicQ := url.Values{"activity": {"true"}}
	for k, v := range q {
		topicQ[k] = v
	}
	if err := x.get(base, topicQ, &t); err != nil {
		return nil, err
	}
	if t.Undescribable {
		return map[string]any{
			"cluster": id, "topic": name, "at": x.date(t.At), "undescribable": true,
			"note": "undescribable or nonexistent: Koncierge no longer has the right Describe on this topic, or it was deleted; the cluster answers the same code for both, so neither is concluded",
			"link": x.link("/c/"+esc(id)+"/t/"+esc(name), nil),
		}, nil
	}
	var readers struct {
		SpreadMs       *int64 `json:"spread_ms"`
		UndatedReaders int    `json:"undated_readers"`
		Items          []struct {
			Group       string     `json:"group"`
			State       string     `json:"state"`
			Health      string     `json:"health"`
			Members     int        `json:"members"`
			Rate        float64    `json:"rate"`
			RateUnknown bool       `json:"rate_unknown"`
			Lag         *int64     `json:"lag"`
			Delay       *float64   `json:"delay"`
			CatchUp     *catchUpIn `json:"catchup"`
			Growing     bool       `json:"growing"`
			AtRisk      bool       `json:"retention_risk"`
			Positions   *struct {
				AgeS []*int64 `json:"age_s"`
			} `json:"positions"`
			Undated       int    `json:"undated"`
			GapMs         *int64 `json:"gap_ms"`
			LostMessages  *int64 `json:"lost_messages"`
			RetentionLeft *struct {
				Ms       *int64 `json:"ms"`
				Open     bool   `json:"open"`
				LostFrom *int64 `json:"lost_from"`
			} `json:"retention_left"`
			Far []readerFar `json:"far"`
			coordination
		} `json:"items"`
	}
	readersQ := url.Values{"positions": {"1"}}
	for k, v := range q {
		readersQ[k] = v
	}
	if err := x.get(base+"/groups", readersQ, &readers); err != nil {
		return nil, err
	}
	link := url.Values{}
	if v := q.Get("at"); v != "" {
		link.Set("at", v)
	}
	type trouble struct {
		Partition int32   `json:"partition"`
		Leader    int32   `json:"leader"`
		Replicas  []int32 `json:"replicas"`
		ISR       []int32 `json:"isr"`
	}
	var bad []trouble
	leaders := map[int32]int{}
	var size, biggest int64
	var rates []float64
	for _, p := range t.Partitions {
		if p.Leader < 0 || (source.Partition{Replicas: p.Replicas, ISR: p.ISR, Adding: p.Adding}).UnderReplicated() {
			bad = append(bad, trouble{p.ID, p.Leader, p.Replicas, p.ISR})
		}
		if p.Leader >= 0 {
			leaders[p.Leader]++
		}
		size += p.Size
		biggest = max(biggest, p.Size)
		rates = append(rates, p.Rate)
	}
	lead := map[string]int{}
	for b, n := range leaders {
		lead[fmt.Sprint(b)] = n
	}
	type reader struct {
		Group   string `json:"group"`
		State   string `json:"state"`
		Health  string `json:"health"`
		Members int    `json:"members"`
		// Absent, as delay_s and lag, when not measured: never 0.
		Read    *float64    `json:"read_msg_s,omitempty"`
		Lag     *int64      `json:"lag,omitempty"`
		Delay   *float64    `json:"delay_s,omitempty"`
		CatchUp *catchUpOut `json:"catch_up,omitempty"`
		Growing bool        `json:"lag_growing,omitempty"`
		// The retention caught it or is about to.
		AtRisk bool   `json:"retention_risk,omitempty"`
		Link   string `json:"link"`
		// A reader that assigns its partitions itself: no member, its commits say whether it runs.
		Coordination string `json:"coordination,omitempty"`
		Active       string `json:"active,omitempty"`
		// StandsAt is the date of the oldest message not read, Gap how far apart its partitions are.
		StandsAt      any         `json:"stands_at,omitempty"`
		Gap           *int64      `json:"gap_s,omitempty"`
		Lost          *int64      `json:"lost_messages,omitempty"`
		RetentionLeft *int64      `json:"retention_left_s,omitempty"`
		RetentionOpen bool        `json:"retention_left_is_a_most,omitempty"`
		LostFrom      any         `json:"lost_from,omitempty"`
		Far           []readerFar `json:"far,omitempty"`
		Undated       int         `json:"undated,omitempty"`
	}
	seconds := func(ms *int64) *int64 {
		if ms == nil {
			return nil
		}
		s := *ms / 1000
		return &s
	}
	rs := []reader{}
	for _, g := range top(readers.Items, 20) {
		r := reader{Group: g.Group, State: g.State, Health: g.Health, Members: g.Members, Lag: g.Lag, CatchUp: g.CatchUp.out(), Growing: g.Growing, AtRisk: g.AtRisk,
			Link: x.link("/c/"+esc(id)+"/g/"+esc(g.Group)+"/t/"+esc(name), link), Coordination: g.Coordination, Active: g.Active,
			Gap: seconds(g.GapMs), Lost: g.LostMessages, Far: g.Far, Undated: g.Undated}
		if !g.RateUnknown {
			rate := round(g.Rate)
			r.Read = &rate
		}
		// Partitions without a date may be later than the others: under a minute, the delay says nothing.
		if g.Delay != nil && (g.Undated == 0 || *g.Delay >= 60) {
			delay := round(*g.Delay)
			r.Delay = &delay
		}
		if g.RetentionLeft != nil {
			r.RetentionLeft, r.RetentionOpen = seconds(g.RetentionLeft.Ms), g.RetentionLeft.Open
			if from := g.RetentionLeft.LostFrom; from != nil {
				r.LostFrom = x.date(*from)
			}
		}
		if r.Delay != nil && g.Lag != nil && *g.Lag > 0 {
			age := int64(*g.Delay)
			if g.Positions != nil {
				for _, a := range g.Positions.AgeS {
					if a != nil {
						age = max(age, *a)
					}
				}
			}
			if age > 0 {
				r.StandsAt = x.date(t.At - age*1000)
			}
		}
		rs = append(rs, r)
	}
	ans := map[string]any{
		"cluster": id, "topic": name, "at": x.date(t.At), "internal": t.Summary.Internal,
		"partitions": t.Summary.Partitions, "replication": t.Summary.Replication, "min_isr": t.Summary.MinISR,
		"size_bytes_one_copy": size, "largest_partition_bytes": biggest, "config": t.Config,
		"partitions_in_trouble": top(bad, 20), "partitions_in_trouble_total": len(bad),
		"leaders_per_broker": lead, "readers": rs, "readers_total": len(readers.Items),
		"link": x.link("/c/"+esc(id)+"/t/"+esc(name), link),
	}
	if readers.SpreadMs != nil {
		ans["spread_s"] = *readers.SpreadMs / 1000
	}
	if readers.UndatedReaders > 0 {
		ans["undated_readers"] = readers.UndatedReaders
	}
	if t.Summary.Rate != nil {
		ans["produced_msg_s"] = round(*t.Summary.Rate)
	}
	if b := wholeBytes(t.Summary.BytesRate, false); b != nil {
		ans["produced_bytes_s"] = *b
	}
	if v := t.Summary.MeanSize; v != nil {
		ans["mean_size_bytes"] = *v
	}
	if t.Summary.Team != "" {
		ans["team"] = t.Summary.Team
	}
	if t.Summary.Description != "" {
		ans["description"] = t.Summary.Description
	}
	if len(t.Summary.Tags) > 0 {
		ans["tags"] = t.Summary.Tags
	}
	if t.Summary.Critical {
		ans["critical"] = true
	}
	if act := x.topicActivity(t.Summary.Activity); act != nil {
		ans["activity"] = act
	}
	if t.Summary.MessagesApprox != nil {
		ans["messages_kept_approx"] = *t.Summary.MessagesApprox
	}
	if t.Summary.Policy != "" {
		ans["cleanup_policy"] = t.Summary.Policy
	}
	if t.Retention != nil {
		ans["retention"] = t.Retention.out()
	}
	if n := t.Summary.Newest.out(x); n != nil {
		ans["newest"] = n
	}
	if f := t.Summary.Future; f != nil && len(f.Partitions) > 0 {
		fo := map[string]any{"partitions": f.Partitions, "threshold_setting": "alerts.future_timestamp.ahead (1 hour by default)"}
		if f.Until != nil {
			fo["purge_held_until"] = x.date(*f.Until)
		}
		ans["future"] = fo
	}
	var denied []int32
	for _, p := range t.Partitions {
		if p.Newest != nil && p.Newest.Denied {
			denied = append(denied, p.ID)
		}
	}
	if len(denied) > 0 {
		ans["newest_denied_partitions"] = denied
	}
	if t.Tour != nil && t.Tour.Total > 0 {
		ans["newest_first_tour"] = map[string]any{"partitions_read": t.Tour.Read, "partitions_total": t.Tour.Total, "estimated_end": x.date(t.Tour.ETA)}
	}
	if t.Summary.LastRead != nil {
		ans["last_read"] = x.date(*t.Summary.LastRead)
	}
	if t.Summary.LastReadOpen {
		ans["last_read_note"] = "no reading seen within 15 days (the data stop there): older than that, not never"
	} else if t.Summary.LastReadGone && t.Summary.LastRead != nil {
		ans["last_read_note"] = "the consumer group that read last no longer exists"
	}
	if t.Summary.DeclaredBy != "" {
		ans["declared_by"] = t.Summary.DeclaredBy
		ans["declared_by_note"] = "an internal topic of this Connect cluster, as the administrator declared it"
	}
	if a.flag("profile") {
		pq := url.Values{}
		if tz := a.str("tz"); tz != "" {
			pq.Set("tz", tz)
		}
		var prof json.RawMessage
		if err := x.get(base+"/profile", pq, &prof); err != nil {
			return nil, err
		}
		ans["profile"] = prof
	}
	if a.flag("batches") {
		var b json.RawMessage
		if err := x.get(base+"/batches", nil, &b); err != nil {
			return nil, err
		}
		ans["batches"] = b // the last reading of the headers, dated; the person reads again from the page of the topic
	}
	if a.flag("forms") || a.flag("keys") || a.flag("readings") {
		if err := x.comparison(a, id, name, ans); err != nil {
			return nil, err
		}
	}
	if a.flag("config") {
		if q.Get("at") != "" {
			ans["configuration_note"] = "the configuration is read from the cluster now: not given for a date in the past (config holds the keys set on the topic)"
		} else if err := x.topicSettings(id, name, q, ans); err != nil {
			return nil, err
		}
	}
	if a.flag("placement_history") {
		if err := x.placementHistory(base, q, ans); err != nil {
			return nil, err
		}
	}
	if a.flag("distribution") {
		var d json.RawMessage
		if err := x.get(base+"/distribution", q, &d); err != nil {
			return nil, err
		}
		ans["distribution"] = d
	}
	if len(rates) > 1 {
		sort.Float64s(rates)
		ans["partition_rate_min_max"] = []float64{round(rates[0]), round(rates[len(rates)-1])}
	}
	x.putNotes(ans, id, "topic", name, q)
	putLevel(ans, t.Summary.Level)
	ans["state"] = t.Summary.State
	putAdvice(ans, "page_state", t.PageState, t.Advice)
	return opening(a, ans, ans["link"].(string)), nil
}

// retentionIn is the block retention of the detail of a topic in the API (the effective retention).
type retentionIn struct {
	Verdict       string         `json:"verdict"`
	SetMs         int64          `json:"set_ms"`
	SetBytes      int64          `json:"set_bytes"`
	Counts        map[string]int `json:"counts"`
	Unknown       map[string]int `json:"unknown"`
	ShortestMs    *int64         `json:"shortest_ms"`
	MedianMs      *int64         `json:"median_ms"`
	LongestMs     *int64         `json:"longest_ms"`
	FillMax       *float64       `json:"fill_max"`
	RemoteStorage bool           `json:"remote_storage"`
	Proposal      *struct {
		RetentionBytes int64 `json:"retention_bytes"`
		ExtraBytes     int64 `json:"extra_bytes"`
	} `json:"proposal"`
	Partitions []struct {
		Partition int32    `json:"partition"`
		Verdict   string   `json:"verdict"`
		Reason    string   `json:"reason"`
		Fill      *float64 `json:"fill"`
		KeptMs    *int64   `json:"kept_ms"`
	} `json:"partitions"`
}

// out is the block as the tool gives it: the figures of the topic and its five fullest partitions, not all of them.
func (r *retentionIn) out() map[string]any {
	o := map[string]any{"decides_now": r.Verdict, "retention_ms_set": r.SetMs, "retention_bytes_set_per_partition": r.SetBytes, "partitions_by_verdict": r.Counts}
	if len(r.Unknown) > 0 {
		o["unknown_by_reason"] = r.Unknown
	}
	if r.ShortestMs != nil {
		o["kept_ms"] = map[string]int64{"shortest": *r.ShortestMs, "median": *r.MedianMs, "longest": *r.LongestMs}
	}
	if r.FillMax != nil {
		o["fill_max"] = *r.FillMax
	} else if r.RemoteStorage {
		o["fill_note"] = "not calculated: tiered storage (remote.storage.enable)"
	}
	if r.Proposal != nil {
		o["proposal"] = map[string]any{"retention_bytes_per_partition": r.Proposal.RetentionBytes, "extra_disk_bytes_all_replicas": r.Proposal.ExtraBytes}
	}
	type full struct {
		Partition int32   `json:"partition"`
		Verdict   string  `json:"verdict"`
		Reason    string  `json:"reason,omitempty"`
		Fill      float64 `json:"fill"`
		KeptMs    *int64  `json:"kept_ms,omitempty"`
	}
	var fullest []full
	for _, p := range r.Partitions {
		if p.Fill != nil {
			fullest = append(fullest, full{p.Partition, p.Verdict, p.Reason, *p.Fill, p.KeptMs})
		}
	}
	sort.SliceStable(fullest, func(i, j int) bool { return fullest[i].Fill > fullest[j].Fill })
	if len(fullest) > 0 {
		o["fullest_partitions"] = top(fullest, 5)
	}
	o["partitions_total"] = len(r.Partitions)
	return o
}

// placementHistory adds the last day of the leaders and in-sync replicas of the partitions that moved, bounded.
func (x *exec) placementHistory(base string, q url.Values, ans map[string]any) error {
	hq := url.Values{}
	if at := q.Get("at"); at != "" {
		hq.Set("to", at)
	}
	var h struct {
		Items []struct {
			Partition int32                  `json:"partition"`
			States    []store.PartitionState `json:"states"`
		} `json:"items"`
		Truncated bool `json:"truncated"`
	}
	if err := x.get(base+"/partitions/history", hq, &h); err != nil {
		return err
	}
	type state struct {
		From     string  `json:"from"`
		To       string  `json:"to,omitempty"`
		Leader   int32   `json:"leader"`
		Replicas []int32 `json:"replicas"`
		ISR      []int32 `json:"isr"`
		Adding   []int32 `json:"adding,omitempty"`
		Removing []int32 `json:"removing,omitempty"`
	}
	type partition struct {
		Partition   int32   `json:"partition"`
		StatesTotal int     `json:"states_total"`
		States      []state `json:"states"`
	}
	sort.SliceStable(h.Items, func(i, j int) bool { return len(h.Items[i].States) > len(h.Items[j].States) })
	parts := []partition{}
	for _, it := range top(h.Items, 20) {
		p := partition{Partition: it.Partition, StatesTotal: len(it.States)}
		for _, s := range it.States[max(len(it.States)-10, 0):] {
			p.States = append(p.States, state{x.date(s.From), x.date(s.To), s.Leader, s.Replicas, s.ISR, s.Adding, s.Removing})
		}
		parts = append(parts, p)
	}
	to := x.env.Now.UnixMilli()
	if at, err := strconv.ParseInt(q.Get("at"), 10, 64); err == nil {
		to = at
	}
	ans["placement_history"] = map[string]any{"from": x.date(to - 24*time.Hour.Milliseconds()), "to": x.date(to),
		"partitions_concerned": len(h.Items), "partitions": parts, "may_be_incomplete": h.Truncated}
	return nil
}

// topicSettings adds the whole configuration of a topic to the answer, from the route that reads it now.
func (x *exec) topicSettings(id, name string, q url.Values, ans map[string]any) error {
	var cfg struct {
		Items []struct {
			Key       string          `json:"key"`
			Value     string          `json:"value"`
			Source    string          `json:"source"`
			Sensitive bool            `json:"sensitive"`
			Readable  json.RawMessage `json:"readable"`
			Default   *configLinkIn   `json:"default"`
			Inherited *configLinkIn   `json:"inherited"`
			Effect    json.RawMessage `json:"effect"`
		} `json:"items"`
		StaleAt int64  `json:"stale_at"`
		Reason  string `json:"reason"`
		Right   string `json:"right"`
	}
	if err := x.get("/clusters/"+esc(id)+"/topics/"+esc(name)+"/config", q, &cfg); err != nil {
		return err
	}
	type setting struct {
		Key       string          `json:"key"`
		Value     string          `json:"value,omitempty"`
		Source    string          `json:"source,omitempty"`
		Readable  json.RawMessage `json:"readable,omitempty"`
		Default   *configLinkIn   `json:"default,omitempty"`
		Inherited *configLinkIn   `json:"inherited,omitempty"`
		Effect    json.RawMessage `json:"effect,omitempty"`
	}
	var set, rest []setting
	for _, it := range cfg.Items {
		s := setting{Key: it.Key, Value: it.Value, Source: it.Source, Readable: it.Readable, Default: it.Default, Inherited: it.Inherited, Effect: it.Effect}
		if it.Sensitive {
			s.Value = ""
		}
		if it.Source == "DYNAMIC_TOPIC_CONFIG" {
			set = append(set, s)
		} else {
			rest = append(rest, s)
		}
	}
	sort.Slice(set, func(i, j int) bool { return set[i].Key < set[j].Key })
	sort.Slice(rest, func(i, j int) bool { return rest[i].Key < rest[j].Key })
	if cfg.Reason != "" {
		ans["configuration_reason"] = cfg.Reason
		if cfg.Right != "" {
			ans["configuration_missing_right"] = cfg.Right
		}
		if cfg.StaleAt != 0 {
			ans["configuration_stale_at"] = x.date(cfg.StaleAt)
		}
	}
	all := append(set, rest...)
	ans["configuration_set_on_topic"] = len(set)
	// Every setting does not always fit: those set on the topic come first and are never the ones cut.
	n := len(all)
	for ; n > len(set); n = max(len(set), n*3/4) {
		ans["configuration"] = all[:n]
		if b, err := json.Marshal(ans); err == nil && len(b) <= MaxResult-1024 {
			break
		}
		if n == len(set) {
			break
		}
	}
	ans["configuration"] = all[:n]
	if n < len(all) {
		ans["configuration_cut"] = fmt.Sprintf("%d inherited entries left out to fit the answer", len(all)-n)
	}
	return nil
}

// configLinkIn is a link of the chain of a setting: the name it is read under, its value, its source, its readable form.
type configLinkIn struct {
	Name     string          `json:"name"`
	Value    string          `json:"value"`
	Source   string          `json:"source"`
	Readable json.RawMessage `json:"readable,omitempty"`
}

// topicsPartitioning is the view of the partitioning of a cluster, cut to the rows asked.
func topicsPartitioning(x *exec, a args) (any, error) {
	id, err := x.cluster(a)
	if err != nil {
		return nil, err
	}
	q := url.Values{}
	if a.given("nature") {
		v := strings.ToLower(strings.TrimSpace(a.str("nature")))
		if !slices.Contains(topicNatures, v) {
			return nil, fmt.Errorf("nature must be one of %v", topicNatures)
		}
		q.Set("nature", v)
	}
	for _, k := range []string{"q", "family", "team", "broker", "group"} {
		if s := a.str(k); s != "" {
			q.Set(k, s)
		}
	}
	// The screen opens on the same topics of a broker and of a consumer group.
	link := url.Values{"tab": {"topics"}, "by": {"split"}}
	for _, k := range []string{"broker", "group"} {
		if v := q.Get(k); v != "" {
			link.Set(k, v)
		}
	}
	// The API cuts the lists, and says what the whole ones hold.
	limit := a.limit(20, 50)
	q.Set("top", strconv.Itoa(limit))
	type wholeList struct {
		Families []struct {
			Topics int `json:"topics"`
		} `json:"families"`
		Cause json.RawMessage `json:"cause"`
	}
	var view struct {
		Lists struct {
			Under        wholeList `json:"under"`
			Over         wholeList `json:"over"`
			Concentrated wholeList `json:"concentrated"`
		} `json:"lists"`
		Live     bool              `json:"live"`
		Header   json.RawMessage   `json:"header"`
		Under    []json.RawMessage `json:"under"`
		Over     []json.RawMessage `json:"over"`
		Conc     []json.RawMessage `json:"concentrated"`
		Heaviest struct {
			Produced []json.RawMessage `json:"produced"`
			Read     []json.RawMessage `json:"read"`
			Size     []json.RawMessage `json:"size"`
		} `json:"heaviest"`
	}
	if err := x.get("/clusters/"+esc(id)+"/partitioning", q, &view); err != nil {
		return nil, err
	}
	if !view.Live {
		return map[string]any{"live": false, "note": "the verdicts on the number of partitions are live only: they stand on the rates and the lag of the collection"}, nil
	}
	cut := func(rows []json.RawMessage, whole wholeList) map[string]any {
		total := 0
		for _, f := range whole.Families {
			total += f.Topics
		}
		out := map[string]any{"total": total, "rows": rows}
		if whole.Cause != nil {
			out["cause"] = whole.Cause
		}
		return out
	}
	return map[string]any{
		"live": true, "header": view.Header, "under_partitioned": cut(view.Under, view.Lists.Under), "over_partitioned": cut(view.Over, view.Lists.Over), "concentrated": cut(view.Conc, view.Lists.Concentrated),
		"heaviest_partitions": map[string]any{"produced_msg_s": view.Heaviest.Produced, "read_msg_s": view.Heaviest.Read, "size_bytes": view.Heaviest.Size},
		"link":                x.link("/c/"+esc(id)+"/org", link),
	}, nil
}

// topicsBatching is the batching of the topics of a cluster, cut to the rows asked.
func topicsBatching(x *exec, a args) (any, error) {
	id, err := x.cluster(a)
	if err != nil {
		return nil, err
	}
	q := url.Values{}
	if err := x.at(a, q); err != nil {
		return nil, err
	}
	var view map[string]json.RawMessage
	if err := x.get("/clusters/"+esc(id)+"/batching", q, &view); err != nil {
		return nil, err
	}
	var rows []json.RawMessage
	if err := json.Unmarshal(view["topics"], &rows); err != nil {
		return nil, err
	}
	out := map[string]any{"total": len(rows)}
	for k, v := range view {
		if k != "topics" {
			out[k] = v
		}
	}
	rows = rows[:min(len(rows), a.limit(20, 50))]
	out["topics"] = rows
	if len(rows) == 0 {
		out["note"] = "nothing is measured: the counters by topic live in memory, live only, and need agents that give them"
	}
	return out, nil
}

// growthRow is a row of topics_growth.
type growthRow struct {
	Name        string   `json:"name"`
	GrowthBytes int64    `json:"growth_bytes"`
	Share       *float64 `json:"share_of_growth,omitempty"`
	Link        string   `json:"link,omitempty"`
}

// cutGrowth keeps limit rows of the rows sorted from the greatest growth to the greatest fall: the greatest growths and, as long
// as there are falls, a quarter of the places for the greatest falls. cut gives the others.
func cutGrowth(rows []growthRow, limit int) (shown, cut []growthRow) {
	if len(rows) <= limit {
		return rows, nil
	}
	ups := 0
	for _, r := range rows {
		if r.GrowthBytes > 0 {
			ups++
		}
	}
	downs := len(rows) - ups
	down := min(downs, max(limit/4, 1))
	up := min(ups, limit-down)
	down = min(downs, limit-up)
	shown = append(slices.Clone(rows[:up]), rows[len(rows)-down:]...)
	return shown, rows[up : len(rows)-down]
}

// topicsGrowth ranks the growth of the topics, of the families or of the disk of the brokers over a period: one column, signed.
func topicsGrowth(x *exec, a args) (any, error) {
	id, err := x.cluster(a)
	if err != nil {
		return nil, err
	}
	of := a.str("of")
	if of != "topics" && of != "families" && of != "brokers" {
		return nil, fmt.Errorf("of must be topics, families or brokers")
	}
	q := url.Values{"by": {"growth"}, "cols": {"1"}}
	for _, name := range []string{"from", "to"} {
		ms, err := x.when(a, name)
		if err != nil {
			return nil, err
		}
		if ms > 0 {
			q.Set(name, fmt.Sprint(ms))
		}
	}
	limit := a.limit(20, 50)
	type row = growthRow
	ans := map[string]any{"cluster": id, "of": of, "unit": "bytes"}
	var rows []row
	var restCount int // the rows the server folded, then those the limit leaves out
	var restSum int64
	if of == "brokers" {
		var m struct {
			Racks []mapRack `json:"racks"`
		}
		if err := x.get("/clusters/"+esc(id)+"/map", nil, &m); err != nil {
			return nil, err
		}
		for _, r := range m.Racks {
			for _, mc := range r.Machines {
				for _, b := range mc.Brokers {
					q.Add("key", fmt.Sprint(b.ID))
				}
			}
		}
		if len(q["key"]) == 0 {
			return nil, fmt.Errorf("no broker known")
		}
		if len(q["key"]) > 200 {
			q["key"] = q["key"][:200]
			ans["note"] = "the first 200 brokers only"
		}
		q.Set("kind", "broker_disk")
		var g struct {
			Rows []struct {
				Key   string     `json:"key"`
				Cells []*float64 `json:"cells"`
			} `json:"rows"`
		}
		if err := x.get("/clusters/"+esc(id)+"/grid", q, &g); err != nil {
			return nil, err
		}
		for _, r := range g.Rows {
			if len(r.Cells) == 1 && r.Cells[0] != nil {
				rows = append(rows, row{Name: "broker " + r.Key, GrowthBytes: int64(*r.Cells[0]), Link: x.link("/c/"+esc(id)+"/b/"+esc(r.Key), nil)})
			}
		}
		sort.SliceStable(rows, func(i, j int) bool { return rows[i].GrowthBytes > rows[j].GrowthBytes })
		if len(rows) == 0 {
			ans["note"] = "no disk measure of the brokers over this period"
		}
	} else {
		q.Set("of", of)
		for _, name := range []string{"q", "family", "team", "tag"} {
			if s := a.str(name); s != "" {
				q.Set(name, s)
			}
		}
		var h struct {
			Total int `json:"total"`
			Rows  []struct {
				Name  string     `json:"name"`
				Cells []*float64 `json:"cells"`
				Share *float64   `json:"share"`
			} `json:"rows"`
			Rest *struct {
				Count int        `json:"count"`
				Cells []*float64 `json:"cells"`
			} `json:"rest"`
		}
		if err := x.get("/clusters/"+esc(id)+"/org-heat", q, &h); err != nil {
			return nil, err
		}
		ans["matched"] = h.Total
		for _, r := range h.Rows {
			if len(r.Cells) != 1 || r.Cells[0] == nil {
				continue
			}
			o := row{Name: r.Name, GrowthBytes: int64(*r.Cells[0]), Share: r.Share}
			if of == "topics" {
				o.Link = x.link("/c/"+esc(id)+"/t/"+esc(r.Name), nil)
			}
			rows = append(rows, o)
		}
		if h.Rest != nil && len(h.Rest.Cells) == 1 && h.Rest.Cells[0] != nil {
			restCount, restSum = h.Rest.Count, int64(*h.Rest.Cells[0])
		}
	}
	grew := 0
	for _, r := range rows {
		if r.GrowthBytes > 0 {
			grew++
		}
	}
	ans["rows_that_grew"] = grew
	shown, cut := cutGrowth(rows, limit)
	for _, r := range cut {
		restCount++
		restSum += r.GrowthBytes
	}
	if restCount > 0 {
		ans["rest"] = map[string]any{"rows_folded": restCount, "growth_bytes_signed_sum": restSum}
		ans["rows_that_grew_note"] = "counts the rows ranked, the folded rows of the server aside"
	}
	return fit(ans, "ranking", shown), nil
}
