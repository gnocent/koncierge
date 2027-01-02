package assistant

import (
	"cmp"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"koncierge/internal/api"
	"koncierge/internal/security"
)

// The plans: the model prepares an action through the preview of the API
// (/actions/plan, which writes nothing), and the plan is kept an hour for
// its author. The link opens the page of the object with the action's form
// filled with it, its preview, and the usual button: the person corrects,
// confirms or drops it there. No tool executes.

const (
	planLife  = time.Hour
	planCount = 20 // kept per person
	mib       = 1 << 20
	// defaultMiB is the throttle of a move when none is asked, the default
	// of the forms.
	defaultMiB = 50
)

// prepared is a plan kept for its author.
type prepared struct {
	Owner   string         `json:"-"`
	Cluster string         `json:"cluster"`
	Kind    string         `json:"kind"`
	Body    map[string]any `json:"body"`
	At      time.Time      `json:"-"`
}

type planStore struct {
	mu    sync.Mutex
	plans map[string]*prepared
}

func newPlanStore() *planStore { return &planStore{plans: map[string]*prepared{}} }

// put keeps a plan and returns its id; the oldest of the author goes past
// planCount, and every plan past its life.
func (s *planStore) put(p *prepared) string {
	s.mu.Lock()
	defer s.mu.Unlock()
	var oldest string
	n := 0
	for id, q := range s.plans {
		if p.At.Sub(q.At) > planLife {
			delete(s.plans, id)
			continue
		}
		if q.Owner == p.Owner {
			n++
			if oldest == "" || q.At.Before(s.plans[oldest].At) {
				oldest = id
			}
		}
	}
	if n >= planCount {
		delete(s.plans, oldest)
	}
	b := make([]byte, 12)
	rand.Read(b)
	id := base64.RawURLEncoding.EncodeToString(b)
	s.plans[id] = p
	return id
}

// get returns a plan of owner still alive at now.
func (s *planStore) get(id, owner string, now time.Time) (*prepared, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	p, ok := s.plans[id]
	if !ok || p.Owner != owner || now.Sub(p.At) > planLife {
		return nil, false
	}
	return p, true
}

// servePlan gives a prepared plan to its author, for the form to fill.
func (c *Catalogue) servePlan(s *api.Server) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		p, ok := c.plans.get(r.PathValue("id"), s.User(r).Name, s.Now())
		if !ok {
			s.Fail(w, r, api.NotFound("no such plan: it lives one hour, for the person who asked for it"))
			return
		}
		api.WriteJSON(w, http.StatusOK, p)
	}
}

func planTools() []*Tool {
	rate := prop("number", fmt.Sprintf("Throttle of the copy, in MiB/s; %d by default.", defaultMiB))
	return slices.Concat(operationPlanTools(), annotationPlanTools(), alertGestureTools(), outsidePlanTools(), demotionPlanTools(), []*Tool{
		{
			Name: "plan_move",
			Description: "Prepares a reassignment of replicas, without running it: the copies of a topic (all its partitions, or some) " +
				"that leave some brokers, or those of several topics in one job (parts), or every copy of a broker (drain: true empties it to the others). Koncierge puts each copy " +
				"on the least loaded broker allowed among to (all the others by default), keeping the rack rule. Returns the preview " +
				"and the link of the form, filled, where the person checks and confirms (the link opens the page of the first topic of parts). Operators only.",
			Params: object(nil, map[string]any{
				"cluster":    argCluster,
				"topic":      prop("string", "The topic whose copies move; excludes parts."),
				"partitions": map[string]any{"type": "array", "items": map[string]any{"type": "integer"}, "description": "Only these partitions of the topic; all by default. With parts, each entry names its own."},
				"parts": map[string]any{"type": "array", "description": "Instead of topic: the partitions of several topics (100 at most, 10000 partitions in all) that leave the brokers of from, in a single job. " +
					"Each entry names its partitions, all of them listed: an entry without partition is refused, there is no default of every partition here.",
					"items": object([]string{"topic", "partitions"}, map[string]any{
						"topic":      prop("string", "The topic, once in the list."),
						"partitions": map[string]any{"type": "array", "items": map[string]any{"type": "integer"}, "description": "The partitions of this topic that move; at least one."},
					})},
				"from":     map[string]any{"type": "array", "items": map[string]any{"type": "integer"}, "description": "The brokers the copies of the topic leave."},
				"broker":   prop("integer", "Instead of a topic: the broker whose every copy leaves."),
				"drain":    prop("boolean", "With broker: empty it to all the others, Koncierge choosing (a decommission)."),
				"to":       map[string]any{"type": "array", "items": map[string]any{"type": "integer"}, "description": "The brokers that may receive; all the others alive by default."},
				"rate_mib": rate,
			}),
			run: planMove,
		},
		{
			Name: "plan_rebalance",
			Description: "Prepares a rebalancing of the cluster, without running it: the copies badly placed first, then the criteria " +
				"in their order (disk, replicas, leaders, produced, read), each within its tolerance. Returns the preview (copies moved, " +
				"bytes, duration, criteria before and after, and looser: what a tolerance twice as wide on the first criterion of copies " +
				"would copy instead, said only when it spares a fifth of the bytes or more) and the link of the form, filled. A ceiling " +
				"of CPU or network keeps the brokers over it from receiving copies; the warnings say which it left out (capped), or that " +
				"it is inactive because no recent measure exists. It may be limited to one family of topics, one team or some topics " +
				"(family, team or topics, one of them; the internal topics of Kafka are left out unless internal is true), and send no copy " +
				"to some brokers (avoid): the preview then names the part and says how much of the cluster it is. It says its estimated " +
				"duration (estimate: a floor and, when a past job gives it, a high bound: an estimate, not a promise) and, when the plan " +
				"stopped at the ceiling of partitions of a plan, partial: more is left to do. Operators only.",
			Params: object(nil, map[string]any{
				"cluster": argCluster,
				"criteria": map[string]any{"type": "array", "description": "The criteria in their order; disk, replicas, leaders at 10% by default.",
					"items": object([]string{"name"}, map[string]any{
						"name":          enum("The criterion.", "disk", "replicas", "leaders", "produced", "read"),
						"tolerance_pct": prop("number", "The gap tolerated around the mean, in percent; 10 by default."),
					})},
				"cap_cpu_pct": prop("number", "Ceiling of CPU, in percent (the process of the broker, else its host when its agent says none): a broker over it receives no copy. None by default."),
				"cap_net_mib": prop("number", "Ceiling of network, in MiB/s (the greater of the bytes received and sent by the host of the broker): a broker over it receives no copy. None by default."),
				"rate_mib":    rate,
				"family":      prop("string", "Only the topics of this family (the first segments of the name, or the rules of the cluster)."),
				"team":        prop("string", "Only the topics of this team."),
				"topics":      map[string]any{"type": "array", "items": map[string]any{"type": "string"}, "description": "Only these topics (100 at most)."},
				"internal":    prop("boolean", "With family, team or topics: take in the internal topics of Kafka (left out by default)."),
				"avoid":       map[string]any{"type": "array", "items": map[string]any{"type": "integer"}, "description": "Brokers that receive no copy."},
			}),
			run: planRebalance,
		},
		{
			Name: "plan_leaders",
			Description: "Prepares an election of the preferred leaders, of a topic or of the whole cluster, without running it; with " +
				"balance, the replicas are first reordered so that the leaders spread evenly (nothing is copied). Returns the preview " +
				"and the link of the form, filled. Operators only.",
			Params: object(nil, map[string]any{
				"cluster": argCluster,
				"topic":   prop("string", "Only this topic; the whole cluster by default."),
				"balance": prop("boolean", "Balance the leaders over the brokers instead of giving the lead back to the first replica."),
			}),
			run: planLeaders,
		},
		{
			Name: "plan_offsets_reset",
			Description: "Prepares a reset of the positions of a consumer group, without running it: to earliest (read again all " +
				"that is kept), latest (skip all that waits), an offset, or a date. The consumer group must be stopped to run it. Returns the " +
				"preview (positions before and after, messages skipped or read again) and the link of the form, filled. Operators only. " +
				"Relative moves: shift_messages (+N skips, -N reads again) or back_minutes (the first message from N minutes ago). " +
				"Not for a share group (type share in diagnose_group): the broker holds its positions, and the preview is refused; " +
				"a consumer group of the streams type is refused for the relative moves and the partitions. A consumer group that is a Kafka Streams " +
				"application comes back blocked (streams_app): only the person reading the warning lifts it. " +
				"host scopes the move to one machine; new_group makes a consumer group that does not exist, at start/end/at/positions; as_csv adds the plan as a file.",
			Params: object([]string{"group"}, map[string]any{
				"cluster":        argCluster,
				"group":          prop("string", "The consumer group."),
				"to":             prop("string", "earliest, latest, an offset (digits), or a date (RFC 3339 with its offset, or a duration before now such as -2h). Exactly one of to, shift_messages, back_minutes, or positions alone."),
				"shift_messages": prop("integer", "Moves every position by this many messages, from where it stands: negative reads again (a partition with fewer messages before it goes to the start of the log), positive skips (refused beyond the end of the log). A message counts as an offset."),
				"back_minutes":   prop("integer", "Puts every position at the first message from this many minutes ago (message timestamps, not the time they were read). A consumer group late by more than that moves forward, and the preview says so."),
				"positions":      map[string]any{"type": "array", "description": "Positions by partition, each {topic, partition, offset}: alone, only those partitions move; with a target they replace its lines for those partitions.", "items": map[string]any{"type": "object", "properties": map[string]any{"topic": map[string]any{"type": "string"}, "partition": map[string]any{"type": "integer"}, "offset": map[string]any{"type": "integer"}}, "required": []string{"topic", "partition", "offset"}}},
				"topics":         map[string]any{"type": "array", "items": map[string]any{"type": "string"}, "description": "Only these topics of the consumer group; all by default."},
				"partitions":     map[string]any{"type": "array", "items": map[string]any{"type": "integer"}, "description": "With one topic: only these partitions."},
				"host":           prop("string", "Only the partitions that this machine (the address a member connects from, as the page of the consumer group says it) reads, topics mixed, from the last assignment known of the consumer group, dated in the answer; refused when the assignment is not known. Replaces parts, topics and partitions."),
				"new_group":      prop("boolean", "Makes the consumer group, which must not exist, instead of moving one: topics is required, and start says where it begins. Nothing is resolved at the launch: the positions the preview shows are written."),
				"start":          enum("With new_group: where the new consumer group begins: positions (the positions given), start or end of the log of each topic, or at (the date of at).", "positions", "start", "end", "at"),
				"at":             prop("string", "With new_group and start at: a date (RFC 3339 with its offset, or a duration before now such as -2h)."),
				"like_group":     prop("string", "With new_group: the consumer group the positions were taken from, said in the preview and the journal as the origin (it is not read, and not changed)."),
				"as_csv":         prop("boolean", "Gives the plan as the file of the screen (topic,partition,offset, a line for every partition of the topics, no header) that kafka-consumer-groups --from-file reads; refused, with its reason, for a plan that the preview cuts or that erases positions."),
				"parts":          map[string]any{"type": "array", "description": "The partitions of one or several topics to move and no others, each {topic, partitions}; replaces topics and partitions.", "items": map[string]any{"type": "object", "properties": map[string]any{"topic": map[string]any{"type": "string"}, "partitions": map[string]any{"type": "array", "items": map[string]any{"type": "integer"}}}, "required": []string{"topic", "partitions"}}},
			}),
			run: planReset,
		},
		{
			Name: "plan_group_skip",
			Description: "Prepares a jump of a consumer group over messages it has not read, without running it: " +
				"count messages forward from where it stands on each partition named (one or several partitions of the topic, one gesture, one preview), or up_to_offset (the message up to which it jumps, included; one partition). " +
				"The skipped messages are never read by the consumer group; n counts offsets, so on a compacted topic fewer messages are crossed (the " +
				"preview says it). Forward only, never beyond the end of the log, on partitions that have a position; the consumer group must be stopped " +
				"to run it. Returns the preview and the link of the consumer group page, with the panel to skip open. Operators only. Not for a share " +
				"group or a consumer group of the streams type (refused); a Kafka Streams application comes back blocked (streams_app), lifted only by the person.",
			Params: object([]string{"group", "topic", "partitions"}, map[string]any{
				"cluster":      argCluster,
				"group":        prop("string", "The consumer group."),
				"topic":        prop("string", "The topic."),
				"partitions":   map[string]any{"type": "array", "items": map[string]any{"type": "integer"}, "description": "The partitions to jump on, of the one topic: several with count, one with up_to_offset."},
				"count":        prop("integer", "Messages (offsets) to jump over on each partition; 1 or more. One of count and up_to_offset."),
				"up_to_offset": prop("integer", "Jump up to this message, included: the consumer group arrives right after it."),
			}),
			run: planGroupSkip,
		},
		{
			Name: "plan_topic_config",
			Description: "Prepares a change of the configuration of a topic, without running it: set gives the keys and their new raw values (retention.ms in milliseconds, retention.bytes in bytes per partition, " +
				"as Kafka reads them), unset the keys whose override is removed so that they follow the default again. Returns the preview and the link of the page of the topic, where the person checks and confirms. " +
				"config_changes gives, for each key, its value before, after, where it came from, and what it becomes (the value that will apply, the name it is read under and its source: for an override removed, " +
				"the file of the brokers or the default of Kafka; Kafka gives no chain for retention.ms, so it is the value of the brokers, collected or read); becomes is absent, and becomes_unread true, when no source says what applies (the value is the broker's, not read: it is to be checked). before_readable, after_readable and becomes.readable give the values in a form to read. The warnings say that a retention gets shorter (messages older than the new limit are deleted at the next check of " +
				"Kafka, within 5 minutes), also by a return to the default, and that a cleanup.policy changes. topic_detail with config true gives the current values and the readable forms to start from. " +
				"The cluster must be open to actions. Operators only. The messages of the topic never pass through here.",
			Params: object([]string{"topic"}, map[string]any{
				"cluster": argCluster,
				"topic":   prop("string", "The topic."),
				"set":     map[string]any{"type": "object", "description": "The keys to set and their new raw values, such as {\"retention.ms\": \"86400000\"}; a number or a text.", "additionalProperties": map[string]any{"type": []string{"string", "number", "boolean"}}},
				"unset":   map[string]any{"type": "array", "items": map[string]any{"type": "string"}, "description": "The keys whose override on the topic is removed: they follow the default of the brokers again."},
			}),
			run: planTopicConfig,
		},
		{
			Name: "plan_topic_purge",
			Description: "Prepares the purge of a topic, without running it: the messages before a bound are deleted (Kafka DeleteRecords). The bound is one of keep_last (the last n messages of each partition stay), " +
				"date (the first message at or after it), offset (the same for every partition, brought back into the log and said) or consumer group (up to the position that the consumer group has validated on the topic: " +
				"what the consumer group has read goes, nothing it has yet to read; the positions are read now, frozen in the plan and read again when it runs, which refuses if the consumer group was moved back or its positions can no longer be read). " +
				"Returns the preview (the messages that go, the other consumer groups that the purge catches up with what they lose, the blockers and warnings) and the link of the page of the topic, where the person checks, types the name of the topic and confirms. " +
				"Deleted messages cannot be restored. Operators only. A compacted topic is refused; no message passes through here.",
			Params: object([]string{"topic"}, map[string]any{
				"cluster":    argCluster,
				"topic":      prop("string", "The topic."),
				"keep_last":  prop("integer", "The last n messages of each partition stay."),
				"date":       prop("string", "A date (RFC 3339 with its offset): the messages before it go."),
				"offset":     prop("integer", "An offset, the same for every partition."),
				"group":      prop("string", "The positions of this consumer group on the topic are the bound of each partition."),
				"partitions": map[string]any{"type": "array", "items": map[string]any{"type": "integer"}, "description": "Only these partitions; all by default."},
			}),
			run: planTopicPurge,
		},
		{
			Name: "plan_topic_partitions",
			Description: "Prepares the addition of partitions to a topic, without running it: the total is the new number of partitions (it can only grow). The keys of messages then fall in other partitions " +
				"(murmur2 modulo the number), and on a compacted topic an old value stays in its old partition: the preview says so. topics_partitioning and topic_detail (distribution true) give the number that Koncierge proposes. " +
				"Returns the preview and the link of the page of the topic, with the form set at that total. Operators only.",
			Params: object([]string{"topic", "total"}, map[string]any{
				"cluster": argCluster, "topic": prop("string", "The topic."),
				"total": prop("integer", "The number of partitions the topic will have: more than now."),
			}),
			run: planTopicPartitions,
		},
		{
			Name: "plan_topic_copy",
			Description: "Prepares the copy of a topic to a new topic, without running it: its configuration and its factor of replication, no message. With partitions the copy has that number of partitions instead of the source's " +
				"(an over partitioned topic is copied to fewer): the preview warns that a key no longer falls in the same partition (copy_partitions_differ). The switch over (the last write of the old topic, the lag of its consumer groups) and the deletion of the old topic are for the person, in the topic page. " +
				"Returns the preview and the link of the page of the source, with the form filled. Operators only.",
			Params: object([]string{"source", "topic"}, map[string]any{
				"cluster": argCluster, "source": prop("string", "The topic to copy."), "topic": prop("string", "The name of the new topic."),
				"partitions":  prop("integer", "The number of partitions of the copy; those of the source by default."),
				"replication": prop("integer", "The factor of replication of the copy; that of the source by default."),
			}),
			run: planTopicCopy,
		},
		{
			Name: "plan_group_deletion",
			Description: "Prepares the deletion of a consumer group that has no member (group.delete), without running it: its positions are erased (they are kept in " +
				"the journal, from which the consumer group can be made again) and Kafka would erase them by itself after offsets.retention.minutes of the consumer group being empty. " +
				"Returns the preview (the positions erased, what an application that starts again would meet by its auto.offset.reset: earliest rereads, " +
				"latest skips what it had not read, none stops) and the link of the consumer group page; the person types the name of the consumer group there. " +
				"Messages are never touched. Operators only. Not for a share group or a consumer group of the streams type (refused); a consumer group that has members comes back blocked.",
			Params: object([]string{"group"}, map[string]any{"cluster": argCluster, "group": prop("string", "The consumer group.")}),
			run:    planGroupDelete,
		},
		{
			Name: "plan_group_remove_member",
			Description: "Prepares the removal of a static member (one with a group.instance.id) of a consumer group, without running it: Kafka makes it leave and the whole " +
				"group rebalances; no position and no message is touched, and if its application runs it joins again at once. group_detail lists the members with their instance. " +
				"The tool reads the identifier the member holds now; Kafka refuses a member that came back under another identifier. Returns the preview " +
				"(the partitions freed, the members that stay, the declared session timeout) and the link of the consumer group page. Operators only. Not for a share group or a consumer group of the streams type.",
			Params: object([]string{"group", "instance_id"}, map[string]any{"cluster": argCluster, "group": prop("string", "The consumer group."), "instance_id": prop("string", "The static identity of the member (group.instance.id).")}),
			run:    planGroupRemoveMember,
		},
		{
			Name: "plan_offsets_restore",
			Description: "Prepares the restoration of an earlier action of the journal on the positions of consumer groups, without running it: the positions it changed " +
				"come back; for the deletion of a consumer group (plan_group_deletion) the consumer group is made again at its positions, and what it committed since is overwritten (the " +
				"preview says it). Returns the preview and the link of the journal. Operators only.",
			Params: object([]string{"audit_id"}, map[string]any{"cluster": argCluster, "audit_id": prop("integer", "The number of the entry of the journal.")}),
			run:    planOffsetsRestore,
		},
		{
			Name: "plan_acl",
			Description: "Prepares ACLs to create or to delete, without running anything: the recipe of a producer (Write, Describe, Create on a " +
				"topic; with idempotent also IdempotentWrite on the cluster, with transactional_id also Write and Describe on it) or of a consumer " +
				"(Read, Describe on a topic and Read on a consumer group), or exact ACLs (one resource, its operations, allow or deny). Returns the entries " +
				"it would write or remove, its blockers and warnings, a summary of the rights each principal would gain and lose, and the link of " +
				"the Security screen with the form filled in, where the person checks and confirms. To delete, give the ACL exactly as acls lists " +
				"it. The cluster must open its security to changes (actions.security). Operators only. SCRAM accounts and passwords are never " +
				"prepared: they are the person's, in Koncierge. With copy_from, copies the ACLs of an account to principal (refusals first, " +
				"the summary says which rights a refusal left out would give back); removing one ACL from the copy is done on the screen, in the form the link opens, " +
				"and the quotas and the password of the account are never copied.",
			Params: object([]string{"principal"}, map[string]any{
				"cluster":                  argCluster,
				"action":                   enum("create (by default) or delete ACLs.", "create", "delete"),
				"principal":                prop("string", "The principal that gets or loses the rights: User:alice, or alice for a user. With copy_from, the one that receives the copy."),
				"copy_from":                prop("string", "Copy to principal every ACL that names this account (User:contractor, or contractor for a user). Alone: not with recipe, resource_type, name, operations or action delete."),
				"host":                     prop("string", "The address it connects from; * (any) by default."),
				"recipe":                   enum("Create the ACLs of an application that produces or consumes a topic, instead of exact ACLs; creation only.", "producer", "consumer"),
				"topic":                    prop("string", "With a recipe: the topic, or the start of the names of a family of topics (topic_pattern prefixed)."),
				"topic_pattern":            enum("With a recipe: how topic reads.", "literal", "prefixed"),
				"group":                    prop("string", "With the consumer recipe: its consumer group, or the start of the names of its consumer groups (group_pattern prefixed)."),
				"group_pattern":            enum("With the consumer recipe: how group reads.", "literal", "prefixed"),
				"idempotent":               prop("boolean", "With the producer recipe: it writes without duplicates (IdempotentWrite on the cluster)."),
				"transactional_id":         prop("string", "With the producer recipe: it writes in transactions under this ID, or every ID that starts with it."),
				"transactional_id_pattern": enum("With the producer recipe: how transactional_id reads.", "literal", "prefixed"),
				"resource_type":            enum("Exact ACLs: the type of resource.", "topic", "group", "cluster", "transactional_id", "delegation_token", "user"),
				"name":                     prop("string", "Exact ACLs: the name of the resource (left out for cluster)."),
				"pattern":                  enum("Exact ACLs: the name is literal (the default) or a prefix.", "literal", "prefixed"),
				"operations":               map[string]any{"type": "array", "items": map[string]any{"type": "string"}, "description": "Exact ACLs: the operations (Read, Write, Create, Delete, Alter, Describe, DescribeConfigs, AlterConfigs, ClusterAction, IdempotentWrite, or All)."},
				"permission":               enum("Exact ACLs: allow (the default) or deny.", "allow", "deny"),
			}),
			run: planACL,
		},
	})
}

func ints(a args, name string) []int {
	list, _ := a[name].([]any)
	out := []int{}
	for _, v := range list {
		if f, ok := v.(float64); ok {
			out = append(out, int(f))
		}
	}
	slices.Sort(out)
	return slices.Compact(out)
}

// intsStrict is ints that refuses what is not a whole number ("1", 1.9, a boolean): a plan that is not the one asked is not
// prepared. A list left out is empty.
func intsStrict(a args, name string) ([]int, error) {
	if a[name] == nil {
		return []int{}, nil
	}
	list, ok := a[name].([]any)
	if !ok {
		return nil, fmt.Errorf("%s is a list of whole numbers", name)
	}
	out := make([]int, 0, len(list))
	for _, v := range list {
		f, ok := v.(float64)
		if !ok || f != math.Trunc(f) {
			return nil, fmt.Errorf("%s holds %v, which is not a whole number", name, v)
		}
		out = append(out, int(f))
	}
	slices.Sort(out)
	return slices.Compact(out), nil
}

func strs(a args, name string) []string {
	list, _ := a[name].([]any)
	out := []string{}
	for _, v := range list {
		if s, ok := v.(string); ok && s != "" {
			out = append(out, s)
		}
	}
	return out
}

func rateOf(a args) int64 {
	m, ok := a.num("rate_mib")
	if !ok || m <= 0 {
		m = defaultMiB
	}
	return int64(m * mib)
}

// alive lists the brokers alive of a cluster.
func (x *exec) alive(id string) ([]int, error) {
	var m struct {
		Racks []struct {
			Machines []struct {
				Brokers []struct {
					ID   int  `json:"id"`
					Lost bool `json:"lost"`
				} `json:"brokers"`
			} `json:"machines"`
		} `json:"racks"`
	}
	if err := x.get("/clusters/"+esc(id)+"/map", nil, &m); err != nil {
		return nil, err
	}
	var out []int
	for _, r := range m.Racks {
		for _, mc := range r.Machines {
			for _, b := range mc.Brokers {
				if !b.Lost {
					out = append(out, b.ID)
				}
			}
		}
	}
	slices.Sort(out)
	return out, nil
}

func planMove(x *exec, a args) (any, error) {
	id, err := x.cluster(a)
	if err != nil {
		return nil, err
	}
	for _, name := range []string{"family", "team", "topics", "internal", "avoid"} {
		if a.given(name) {
			return nil, fmt.Errorf("%s limits a rebalance: use plan_rebalance (a move names its topic, its brokers in from and to)", name)
		}
	}
	topic := a.str("topic")
	n, hasBroker := a.num("broker")
	body := map[string]any{"rate": rateOf(a)}
	var from []int
	switch {
	case hasBroker && topic == "" && a.given("parts"):
		return nil, fmt.Errorf("parts replaces broker: give one or the other")
	case hasBroker && topic == "" && a.flag("drain"):
		body["kind"], body["broker"] = "placement.drain", int(n)
		return x.prepare(id, body, fmt.Sprintf("/c/%s/b/%d", esc(id), int(n)))
	case hasBroker && topic == "":
		from = []int{int(n)}
	case topic != "" && a.given("parts"):
		return nil, fmt.Errorf("parts replaces topic and partitions: give one or the other")
	case topic != "":
		from = ints(a, "from")
		if len(from) == 0 {
			return nil, fmt.Errorf("from is required with topic: the brokers its copies leave")
		}
		body["topic"] = topic
		if l, ok := a["partitions"].([]any); ok && len(l) == 0 {
			return nil, fmt.Errorf("partitions is empty: leave it out for the whole topic")
		}
		if p := ints(a, "partitions"); len(p) > 0 {
			body["only"] = p
		}
	case a.given("parts"):
		from = ints(a, "from")
		if len(from) == 0 {
			return nil, fmt.Errorf("from is required with parts: the brokers their copies leave")
		}
		parts, err := partsOf(a)
		if err != nil {
			return nil, err
		}
		body["parts"] = parts
		// The form opens on the page of the first topic, the others added beside it.
		topic = parts[0]["topic"].(string)
	default:
		return nil, fmt.Errorf("topic (with from), parts or broker is required")
	}
	to := ints(a, "to")
	if len(to) == 0 {
		alive, err := x.alive(id)
		if err != nil {
			return nil, err
		}
		for _, b := range alive {
			if !slices.Contains(from, b) {
				to = append(to, b)
			}
		}
	}
	body["kind"], body["from"], body["brokers"] = "placement.move", from, to
	page := fmt.Sprintf("/c/%s/b/%d", esc(id), int(n))
	if topic != "" {
		page = "/c/" + esc(id) + "/t/" + esc(topic)
	}
	return x.prepare(id, body, page)
}

// partsOf reads parts: the topics of a move and their partitions, in the order given. The API
// refuses what is wrong with them (unknown topic, none chosen, twice, too many); here only
// the shape is checked, so that the model is told what to write.
func partsOf(a args) ([]map[string]any, error) {
	list, _ := a["parts"].([]any)
	if len(list) == 0 {
		return nil, fmt.Errorf("parts is a list of {topic, partitions}, at least one")
	}
	out := make([]map[string]any, 0, len(list))
	for _, v := range list {
		e, _ := v.(map[string]any)
		topic := args(e).str("topic")
		if topic == "" {
			return nil, fmt.Errorf("each entry of parts names its topic")
		}
		p := ints(args(e), "partitions")
		if len(p) == 0 {
			return nil, fmt.Errorf("no partition chosen for %s: list its partitions in parts, none means nothing here", topic)
		}
		out = append(out, map[string]any{"topic": topic, "partitions": p})
	}
	return out, nil
}

func planRebalance(x *exec, a args) (any, error) {
	id, err := x.cluster(a)
	if err != nil {
		return nil, err
	}
	body := map[string]any{"kind": "placement.rebalance", "rate": rateOf(a)}
	if list, _ := a["criteria"].([]any); len(list) > 0 {
		var crit []map[string]any
		for _, v := range list {
			c, _ := v.(map[string]any)
			name, _ := c["name"].(string)
			tol := 10.0
			if f, ok := c["tolerance_pct"].(float64); ok && f > 0 {
				tol = f
			}
			crit = append(crit, map[string]any{"name": name, "tolerance": tol / 100})
		}
		body["criteria"] = crit
	}
	if pct, ok := a.num("cap_cpu_pct"); ok && pct > 0 {
		body["cap_cpu"] = pct / 100
	}
	if m, ok := a.num("cap_net_mib"); ok && m > 0 {
		body["cap_net"] = int64(m * mib)
	}
	scope := map[string]any{}
	if f := a.str("family"); f != "" {
		scope["family"] = f
	}
	if t := a.str("team"); t != "" {
		scope["team"] = t
	}
	if list := strs(a, "topics"); len(list) > 0 {
		scope["topics"] = list
	}
	if a.flag("internal") {
		scope["internal"] = true
	}
	if len(scope) > 0 {
		body["within"] = scope
	}
	if list := ints(a, "avoid"); len(list) > 0 {
		body["avoid"] = list
	}
	return x.prepare(id, body, "/c/"+esc(id))
}

func planLeaders(x *exec, a args) (any, error) {
	id, err := x.cluster(a)
	if err != nil {
		return nil, err
	}
	body := map[string]any{"kind": "placement.leaders"}
	page := "/c/" + esc(id)
	if t := a.str("topic"); t != "" {
		body["topic"] = t
		page += "/t/" + esc(t)
	}
	if a.flag("balance") {
		body["balance"] = true
	}
	return x.prepare(id, body, page)
}

func planReset(x *exec, a args) (any, error) {
	id, err := x.cluster(a)
	if err != nil {
		return nil, err
	}
	group, to := a.str("group"), a.str("to")
	positions, err := positionsOf(a)
	if err != nil {
		return nil, err
	}
	shift, hasShift := a.num("shift_messages")
	back, hasBack := a.num("back_minutes")
	targets := 0
	for _, given := range []bool{to != "", hasShift, hasBack} {
		if given {
			targets++
		}
	}
	switch {
	case group == "":
		return nil, fmt.Errorf("group is required")
	case targets > 1:
		return nil, fmt.Errorf("give one of to, shift_messages and back_minutes")
	case targets == 0 && positions == nil && !a.flag("new_group"):
		return nil, fmt.Errorf("group and one of to, shift_messages, back_minutes or positions are required")
	}
	body := map[string]any{"kind": "offsets.reset", "group": group}
	scopeAt := int64(0)
	if host := a.str("host"); host != "" {
		if a.given("parts") || len(strs(a, "topics")) > 0 {
			return nil, fmt.Errorf("host replaces parts, topics and partitions: give one or the others")
		}
		if a.flag("new_group") {
			return nil, fmt.Errorf("host is for a consumer group that exists: a new consumer group has no machine")
		}
		parts, at, err := hostParts(x, id, group, host)
		if err != nil {
			return nil, err
		}
		a["parts"] = anySlice(parts)
		scopeAt = at
	}
	if a.flag("new_group") {
		topics := strs(a, "topics")
		switch {
		case len(topics) == 0:
			return nil, fmt.Errorf("topics is required with new_group: a new consumer group names what it will read")
		case targets > 0:
			return nil, fmt.Errorf("a new consumer group starts from start (positions, start, end or at), not from to, shift_messages or back_minutes")
		case a.given("parts"):
			return nil, fmt.Errorf("a new consumer group takes topics, not parts")
		}
		if a.str("start") == "" {
			return nil, fmt.Errorf("start is required with new_group: positions, start, end or at")
		}
		start, err := freshPositions(x, a, id, topics, positions)
		if err != nil {
			return nil, err
		}
		fresh := map[string]any{"kind": "offsets.reset", "group": group, "fresh": true, "topics": topics, "to": "positions", "positions": start}
		if like := a.str("like_group"); like != "" {
			fresh["source"] = like
		}
		out, err := x.prepare(id, fresh, "/c/"+esc(id)+"/g/"+esc(group))
		return withCSV(x, id, a, fresh, out, err, 0)
	}
	switch {
	case hasShift:
		if shift != float64(int64(shift)) || shift == 0 {
			return nil, fmt.Errorf("shift_messages is a whole number of messages other than 0, negative to go back")
		}
		body["to"] = fmt.Sprintf("shift:%+d", int64(shift))
		if shift < 0 {
			body["force"] = true // the direction chosen is the agreement to go back; the person reads the preview
		}
	case hasBack:
		if back <= 0 || back != float64(int64(back)) {
			return nil, fmt.Errorf("back_minutes is a whole number of minutes above 0")
		}
		body["to"] = fmt.Sprintf("date:%d", x.env.Now.Add(-time.Duration(back)*time.Minute).UnixMilli())
		body["force"] = true // a consumer group late by more than that moves forward; the preview says it
	case to == "":
		body["to"] = "positions"
		body["force"] = true // typed positions may go back, the person reads them
	case to == "earliest" || to == "latest":
		body["to"] = to
	case isDigits(to):
		body["to"] = to
	default:
		ms, err := x.when(a, "to")
		if err != nil {
			return nil, fmt.Errorf("to: earliest, latest, an offset, or a date (RFC 3339 with its offset, or -2h)")
		}
		body["to"] = fmt.Sprintf("date:%d", ms)
	}
	if positions != nil {
		body["positions"] = positions
	}
	if parts := resetPartsOf(a); parts != nil {
		if len(strs(a, "topics")) > 0 {
			return nil, fmt.Errorf("parts replaces topics and partitions: give one or the others")
		}
		body["parts"] = parts
	} else if t := strs(a, "topics"); len(t) > 0 {
		body["topics"] = t
		if p := ints(a, "partitions"); len(p) > 0 && len(t) == 1 {
			body["only"] = p
		}
	}
	out, err := x.prepare(id, body, "/c/"+esc(id)+"/g/"+esc(group))
	return withCSV(x, id, a, body, out, err, scopeAt)
}

// withCSV adds to the answer of a plan of a reset what the call asked besides: the file of the plan (as_csv) and the date of the
// assignment that the scope by machine was taken from.
func withCSV(x *exec, id string, a args, body map[string]any, out any, err error, scopeAt int64) (any, error) {
	m, ok := out.(map[string]any)
	if err != nil || !ok {
		return out, err
	}
	if scopeAt > 0 {
		m["scope_assignment_at"] = x.date(scopeAt)
		m["note"] = fmt.Sprint(m["note"]) + " The partitions are those of the machine in the assignment of the date given in scope_assignment_at (the machine is the address its members connect from)."
	}
	if a.flag("as_csv") {
		if file, why := resetCSV(x, id, body); why != "" {
			m["csv_refused"] = why
		} else {
			m["csv"] = file
		}
	}
	return m, nil
}

func anySlice(parts []map[string]any) []any {
	out := make([]any, len(parts))
	for i, p := range parts {
		out[i] = p
	}
	return out
}

// canonicalOp spells an operation as Kafka does, whatever the case the model wrote
// it in; one that Kafka does not know stays as it is, for the plan to refuse.
func canonicalOp(s string) string {
	s = strings.TrimSpace(s)
	for _, op := range security.Operations {
		if strings.EqualFold(string(op), s) {
			return string(op)
		}
	}
	return s
}

// planACL prepares acl.create (the exact ACLs, or the recipe of a producer or of
// a consumer) or acl.delete (exact ACLs): the Security screen opens its form
// filled with them. Never a SCRAM account: no tool prepares one.
func planACL(x *exec, a args) (any, error) {
	id, err := x.cluster(a)
	if err != nil {
		return nil, err
	}
	action := strings.ToLower(cmp.Or(a.str("action"), "create"))
	if action != "create" && action != "delete" {
		return nil, fmt.Errorf("action must be create or delete (ACLs only: SCRAM accounts and their passwords are the person's, from the Security screen of Koncierge)")
	}
	principal := strings.TrimSpace(a.str("principal"))
	if principal == "" {
		return nil, fmt.Errorf("principal is required: User:alice, or alice for a user")
	}
	if !strings.Contains(principal, ":") {
		principal = security.Principal(principal)
	}
	host := cmp.Or(strings.TrimSpace(a.str("host")), security.Wildcard)
	body := map[string]any{"kind": "acl." + action}
	if from := strings.TrimSpace(a.str("copy_from")); from != "" {
		for _, key := range []string{"recipe", "resource_type", "name", "operations", "pattern", "permission", "topic", "topic_pattern", "group", "group_pattern",
			"idempotent", "transactional_id", "transactional_id_pattern", "host"} {
			// "No limit" and "no" ask for nothing.
			if v, ok := a[key]; ok && v != nil && v != "" && v != false && !(key == "host" && v == security.Wildcard) && !isEmptyList(v) {
				return nil, fmt.Errorf("copy_from copies every ACL of an account, with the machines they are limited to: it takes no %s (to leave an ACL out of the copy, remove it in the form the link opens)", key)
			}
		}
		if action != "create" {
			return nil, fmt.Errorf("copy_from creates ACLs: it cannot go with action delete")
		}
		if !strings.Contains(from, ":") {
			from = security.Principal(from)
		}
		body["copy"] = map[string]any{"from": from, "to": principal}
		return x.prepare(id, body, "/c/"+esc(id)+"/security")
	}
	if recipe := strings.ToLower(a.str("recipe")); recipe != "" {
		if action != "create" {
			return nil, fmt.Errorf("a recipe creates ACLs: to delete, give resource_type, name and operations as acls lists them")
		}
		topic := strings.TrimSpace(a.str("topic"))
		if topic == "" {
			return nil, fmt.Errorf("topic is required with a recipe")
		}
		r := map[string]any{"kind": recipe, "principal": principal, "host": host, "topic": topic}
		set := func(key string) {
			if v := strings.TrimSpace(a.str(key)); v != "" {
				r[key] = v
			}
		}
		set("topic_pattern")
		switch recipe {
		case "consumer":
			if strings.TrimSpace(a.str("group")) == "" {
				return nil, fmt.Errorf("group is required with the consumer recipe")
			}
			set("group")
			set("group_pattern")
		case "producer":
			if a.flag("idempotent") {
				r["idempotent"] = true
			}
			set("transactional_id")
			set("transactional_id_pattern")
		default:
			return nil, fmt.Errorf("recipe must be producer or consumer")
		}
		body["recipe"] = r
		return x.prepare(id, body, "/c/"+esc(id)+"/security")
	}
	t := security.ResourceType(strings.ToLower(strings.TrimSpace(a.str("resource_type"))))
	if !t.Valid() {
		return nil, fmt.Errorf("give a recipe (producer or consumer), or resource_type (one of %s), name and operations", security.TypeList())
	}
	name := strings.TrimSpace(a.str("name"))
	if t == security.Cluster {
		name = cmp.Or(name, security.ClusterName)
	}
	ops := strs(a, "operations")
	if name == "" || len(ops) == 0 {
		return nil, fmt.Errorf("name and operations are required with resource_type")
	}
	var entries []security.ACL
	for _, op := range ops {
		entries = append(entries, security.ACL{ResourceType: t, Pattern: security.Pattern(strings.ToLower(cmp.Or(a.str("pattern"), string(security.Literal)))),
			Name: name, Principal: principal, Host: host, Operation: security.Operation(canonicalOp(op)),
			Permission: security.Permission(strings.ToLower(cmp.Or(a.str("permission"), string(security.Allow))))})
	}
	body["acls"] = entries
	return x.prepare(id, body, "/c/"+esc(id)+"/security")
}

func isEmptyList(v any) bool {
	l, ok := v.([]any)
	return ok && len(l) == 0
}

func isDigits(s string) bool {
	for _, r := range s {
		if r < '0' || r > '9' {
			return false
		}
	}
	return s != ""
}

// prepare asks the preview of body, keeps the plan, and returns its summary
// with the link of the form filled with it on page.
func (x *exec) prepare(id string, body map[string]any, page string) (any, error) {
	// A SCRAM account is the person's alone: its password is made and shown by
	// Koncierge to them, and goes through no tool, the assistant's least of all.
	if kind, _ := body["kind"].(string); strings.HasPrefix(kind, "scram.") {
		return nil, errors.New("SCRAM accounts and their passwords are never prepared by the assistant: the person creates or changes them from the Security screen of Koncierge")
	}
	var plan struct {
		Kind        string `json:"kind"`
		Target      string `json:"target"`
		Destructive bool   `json:"destructive"`
		Reversible  bool   `json:"reversible"`
		Blockers    []struct {
			Code   string `json:"code"`
			Detail string `json:"detail"`
			Reason string `json:"reason,omitempty"`
		} `json:"blockers"`
		Warnings []struct {
			Code   string `json:"code"`
			Detail string `json:"detail"`
			Reason string `json:"reason,omitempty"`
		} `json:"warnings"`
		After struct {
			Partitions lenientInt `json:"partitions"`
			Bytes      int64      `json:"bytes"`
			// A purge: what goes, over how many messages, up to which group, and the groups it catches up.
			Removed      int64           `json:"removed"`
			Messages     int64           `json:"messages"`
			Group        string          `json:"group"`
			Caught       json.RawMessage `json:"caught"`
			BetweenRacks int64           `json:"bytes_between_racks"`
			Seconds      int64           `json:"seconds"`
			Elected      int             `json:"elected"`
			LeaderSpread json.RawMessage `json:"leader_spread"`
			Criteria     json.RawMessage `json:"criteria"`
			Looser       json.RawMessage `json:"looser"`
			Capped       json.RawMessage `json:"capped"`
			Estimate     map[string]any  `json:"estimate"`
			Partial      json.RawMessage `json:"partial"`
			Scope        json.RawMessage `json:"scope"`
			Avoid        json.RawMessage `json:"avoid"`
			Moves        []struct {
				Topic     string `json:"topic"`
				Partition int32  `json:"partition"`
				From      []int  `json:"from"`
				To        []int  `json:"to"`
			} `json:"moves"`
			// An ACL plan: the entries it writes or removes, those it leaves, and
			// what it makes of the rights.
			Bindings []security.ACL    `json:"bindings"`
			Skipped  []security.ACL    `json:"skipped"`
			Rights   *security.Preview `json:"rights"`
		} `json:"after"`
		Changes []struct {
			Topic     string `json:"topic"`
			Partition int32  `json:"partition"`
			Old       int64  `json:"old"`
			New       int64  `json:"new"`
		} `json:"changes"`
		ChangesTotal int `json:"changes_total"`
		// A configuration plan: what each key becomes (before is the list of its changes).
		Before json.RawMessage `json:"before"`
		// What the cluster accepted of a reassignment, a cancel or an unthrottle without writing it (ValidateOnly).
		Validated json.RawMessage `json:"validated"`
	}
	if err := x.call("POST", "/clusters/"+esc(id)+"/actions/plan", nil, body, &plan); err != nil {
		return nil, err
	}
	pid := x.c.plans.put(&prepared{Owner: x.env.User.Name, Cluster: id, Kind: plan.Kind, Body: body, At: x.env.Now})
	out := map[string]any{
		"kind": plan.Kind, "target": plan.Target, "blockers": plan.Blockers, "warnings": plan.Warnings,
		"destructive": plan.Destructive, "reversible": plan.Reversible,
		"link": x.link(page, map[string][]string{"plan": {pid}}),
		"note": "Nothing ran. The link opens the form filled with this plan, its preview and its confirmation button: " +
			"the person checks, corrects and confirms there. The guide explains the codes of the blockers and warnings.",
	}
	if len(plan.Validated) > 0 {
		out["validated"] = plan.Validated
		out["validated_note"] = validatedNote(whatOf(plan.Validated))
	}
	var unjudged []string
	for _, w := range plan.Warnings {
		if w.Code == "not_validated" {
			unjudged = append(unjudged, w.Reason)
		}
	}
	if len(unjudged) > 0 {
		out["not_validated_note"] = notValidatedNote(unjudged)
	}
	if plan.Kind == "topic.purge" {
		purge := map[string]any{"messages_in_the_partitions": plan.After.Messages, "messages_removed": plan.After.Removed}
		if plan.After.Group != "" {
			purge["up_to_the_positions_of_group"] = plan.After.Group
		}
		if len(plan.After.Caught) > 0 {
			purge["groups_caught_up"] = plan.After.Caught
		}
		out["purge"] = purge
	}
	if len(plan.After.Moves) > 0 || plan.After.Elected > 0 {
		type move struct {
			Topic     string `json:"topic"`
			Partition int32  `json:"partition"`
			From      []int  `json:"from"`
			To        []int  `json:"to"`
		}
		var moves []move
		for _, m := range top(plan.After.Moves, 10) {
			moves = append(moves, move{m.Topic, m.Partition, m.From, m.To})
		}
		out["copies_moved"] = int(plan.After.Partitions)
		out["bytes_copied"] = plan.After.Bytes
		out["bytes_between_racks"] = plan.After.BetweenRacks
		out["duration_s_at_throttle"] = plan.After.Seconds
		out["first_moves"] = moves
		if plan.After.Elected > 0 {
			out["leaders_elected"] = plan.After.Elected
		}
		if len(plan.After.LeaderSpread) > 0 {
			out["leader_spread_pct"] = plan.After.LeaderSpread
		}
		if len(plan.After.Criteria) > 0 {
			out["criteria"] = plan.After.Criteria
		}
		if len(plan.After.Looser) > 0 {
			out["looser"] = plan.After.Looser
		}
		if e := plan.After.Estimate; e != nil {
			e["estimated"] = true
			e["note"] = "An estimate, not a promise: low_s is a floor (the busiest broker at the throttle, or the lots), high_s, when there is one, follows the part of the throttle that the last job of the cluster held."
			out["estimate"] = e
		}
		if len(plan.After.Partial) > 0 {
			out["partial"] = plan.After.Partial
		}
	}
	if len(plan.After.Scope) > 0 {
		out["scope"] = plan.After.Scope
	}
	if len(plan.After.Avoid) > 0 {
		out["avoid"] = plan.After.Avoid
	}
	if len(plan.After.Capped) > 0 {
		out["capped"] = plan.After.Capped
	}
	if plan.Kind == "topic.config" && len(plan.Before) > 0 {
		out["config_changes"] = plan.Before
	}
	if plan.After.Rights != nil || len(plan.After.Bindings) > 0 {
		summarizeACLs(out, plan.After.Bindings, plan.After.Skipped, plan.After.Rights)
	}
	if len(plan.Changes) > 0 {
		var skipped, again int64
		type change struct {
			Topic     string `json:"topic"`
			Partition int32  `json:"partition"`
			Old       int64  `json:"old"`
			New       int64  `json:"new"`
		}
		var first []change
		for _, ch := range plan.Changes {
			if d := ch.New - ch.Old; d > 0 {
				skipped += d
			} else {
				again -= d
			}
		}
		for _, ch := range top(plan.Changes, 10) {
			first = append(first, change(ch))
		}
		out["positions_changed"] = max(plan.ChangesTotal, len(plan.Changes))
		if plan.ChangesTotal > len(plan.Changes) {
			out["note_changes"] = "messages_skipped and messages_read_again add up the first " + strconv.Itoa(len(plan.Changes)) + " changes only: the preview shows them, the plan writes them all."
		}
		out["messages_skipped"] = skipped
		out["messages_read_again"] = again
		out["first_changes"] = first
	}
	return out, nil
}

// summarizeACLs puts in the summary of a plan on ACLs what it writes or removes,
// and what it makes of the rights: the first rows only, the totals whole.
func summarizeACLs(out map[string]any, bindings, skipped []security.ACL, rights *security.Preview) {
	const shown = 12
	var entries []string
	for _, a := range top(bindings, shown) {
		entries = append(entries, aclText(a))
	}
	out["acls"] = map[string]any{"total": len(bindings), "first": entries, "left_as_they_are": len(skipped)}
	if rights == nil {
		return
	}
	grants := func(gs []security.Grant) []string {
		var l []string
		for _, g := range gs {
			if g.Host != "" {
				l = append(l, string(g.Operation)+" from "+g.Host)
			} else {
				l = append(l, string(g.Operation))
			}
		}
		return l
	}
	type row struct {
		Principal string   `json:"principal"`
		Resource  string   `json:"resource"`
		Covers    int      `json:"resources_covered"`
		Sample    []string `json:"sample,omitempty"`
		Gains     []string `json:"gains,omitempty"`
		Losses    []string `json:"losses,omitempty"`
	}
	var rows []row
	for _, r := range top(rights.Rows, shown) {
		name := r.Name
		if r.Pattern == security.Prefixed {
			name += "*"
		}
		rows = append(rows, row{r.Principal, fmt.Sprintf("%s:%s", r.ResourceType, name), r.Count, r.Sample, grants(r.Gains), grants(r.Losses)})
	}
	summary := map[string]any{"rows_total": rights.Total, "first_rows": rows}
	if rights.Closes.Count > 0 {
		summary["resources_closed_by_their_first_acl"] = rights.Closes
	}
	out["rights_changed"] = summary
}

// lenientInt is a count that the answer of a plan may give as a list (the partitions of a purge): the list reads as 0.
type lenientInt int

func (n *lenientInt) UnmarshalJSON(b []byte) error {
	var v int
	if err := json.Unmarshal(b, &v); err != nil {
		*n = 0
		return nil
	}
	*n = lenientInt(v)
	return nil
}

// demotionPlanTools prepares the demotion of the leaders of brokers (before their restart), and its return: nothing is run, the
// person checks the preview, clicks and, according to the settings, the approval is asked.
func demotionPlanTools() []*Tool {
	return []*Tool{{
		Name: "plan_demote",
		Description: "Prepares a demotion of the leaders of brokers that are to be restarted, without running it: each partition whose first replica or leader is on these brokers gets, as first replica, an in-sync replica elsewhere " +
			"(the one that is first for the fewest partitions), the others keep their order, and the leadership is elected by the job itself (a pause, a cancel or a restart holds the elections as the orders). Nothing is copied. The preview counts what is done and what is left (replica out of sync, reassignment under way, no other replica) " +
			"and the brokers of the demotions still open are never chosen as new first. A second demotion that would take over a partition of an open one is refused until the first is given back. Returns the preview and the link of the form, filled. " +
			"Operators only. Do not restart the brokers before leadership_away says no leader is held.",
		Params: object([]string{"brokers"}, map[string]any{
			"cluster": argCluster,
			"brokers": map[string]any{"type": "array", "items": map[string]any{"type": "integer"}, "description": "The brokers the leaders leave (all those of the machine or rack to restart); no topic, no balance."},
		}),
		run: planDemote,
	}, {
		Name: "plan_demote_back",
		Description: "Prepares the return of a demotion of leaders (the undo of its job), without running it: the old first replicas get their place back. It is refused while a partition to give back has its old first replica out of sync " +
			"(demoted_not_back, with the count). With ready_only the return is partial: only the partitions whose old first replica is in sync are given back, the rest is counted and stays open for a later return. " +
			"Returns the preview and the link of the form, filled. Operators only.",
		Params: object([]string{"job"}, map[string]any{
			"cluster":    argCluster,
			"job":        prop("integer", "The job of the demotion (leadership_away, or moves)."),
			"ready_only": prop("boolean", "Partial return: give back only what is in sync now."),
		}),
		run: planDemoteBack,
	}}
}

func planDemote(x *exec, a args) (any, error) {
	id, err := x.cluster(a)
	if err != nil {
		return nil, err
	}
	brokers, err := intsStrict(a, "brokers")
	if err != nil {
		return nil, err
	}
	if len(brokers) == 0 {
		return nil, fmt.Errorf("brokers is required: the brokers the leaders leave")
	}
	for _, name := range []string{"topic", "topics", "balance", "parts"} {
		if a.given(name) {
			return nil, fmt.Errorf("%s narrows a election of the leaders: a demotion is of whole brokers, use plan_leaders for that", name)
		}
	}
	return x.prepare(id, map[string]any{"kind": "placement.leaders", "away": brokers}, "/c/"+esc(id)+"/operations")
}

func planDemoteBack(x *exec, a args) (any, error) {
	id, err := x.cluster(a)
	if err != nil {
		return nil, err
	}
	job, ok := a.num("job")
	if !ok || job < 1 || job != float64(int64(job)) {
		return nil, fmt.Errorf("job is required: the number of the job of the demotion")
	}
	body := map[string]any{"kind": "placement.undo", "job": int64(job)}
	if a.flag("ready_only") {
		body["ready_only"] = true
	}
	return x.prepare(id, body, "/c/"+esc(id)+"/operations")
}
