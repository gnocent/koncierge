package clusters

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"

	"koncierge/internal/offsets"
	"koncierge/internal/placement"
	"koncierge/internal/registry"
	"koncierge/internal/security"
	"koncierge/internal/source"
	"koncierge/internal/store"
)

// Kinds of action.
const (
	actTopicCreate       = "topic.create"
	actTopicConfig       = "topic.config"
	actTopicPartitions   = "topic.partitions"
	actTopicDelete       = "topic.delete"
	actTopicPurge        = "topic.purge"
	actTopicCopy         = "topic.copy"
	actTopicReplay       = "topic.replay"
	actProduce           = "message.produce"
	actOffsetsReset      = "offsets.reset"
	actOffsetsAlign      = "offsets.align"
	actOffsetsDelete     = "offsets.delete"
	actOffsetsClean      = "offsets.clean"
	actOffsetsRestore    = "offsets.restore"
	actOffsetsTransfer   = "offsets.transfer"
	actOffsetsSkip       = "offsets.skip"
	actGroupDelete       = "group.delete"
	actGroupRemoveMember = "group.remove_member"
	actMove              = "placement.move"
	actDrain             = "placement.drain"
	actReplication       = "placement.replication"
	actLeaders           = "placement.leaders"
	actRebalance         = "placement.rebalance"
	actUndo              = "placement.undo"
	actCancel            = "placement.cancel"
	actRetry             = "placement.retry"
	actUnthrottle        = "placement.unthrottle"
	actACLCreate         = "acl.create"
	actACLDelete         = "acl.delete"
	actSCRAMUpsert       = "scram.upsert"
	actSCRAMDelete       = "scram.delete"
	actQuotaSet          = "quota.set"
	actQuotaDelete       = "quota.delete"
	actSchemaCompat      = "schema.compat"
	actSchemaRegister    = "schema.register"
	actSchemaDelete      = "schema.delete"
	actConnectorPause    = "connector.pause"
	actConnectorResume   = "connector.resume"
	actConnectorRestart  = "connector.restart"
	actTaskRestart       = "task.restart"
	actConnectorCreate   = "connector.create"
	actConnectorConfig   = "connector.config"
	actConnectorDelete   = "connector.delete"
	actConnectorStop     = "connector.stop"
	actConnectorOffsets  = "connector.offsets"
	actConnectorBulk     = "connector.bulk"
	actConnectorLog      = "connector.log"
)

// actionBudget is what a request of preview or execution may last; a bulk gives it to each connector instead (see runBulk). A variable
// so that a test can shorten it.
var actionBudget = 30 * time.Second

// budget is what a request of preview or execution of this cluster may last: actionBudget, or more when the last
// reading of the topology was slow (the second opinion of the preview takes the time of it).
func (c *Cluster) budget() time.Duration {
	if c.coll == nil {
		return actionBudget
	}
	return c.coll.ActionBudget(actionBudget)
}

const (
	refreshWait = 5 * time.Second
	// shownChanges bounds the changes of offsets a preview shows.
	shownChanges = 1000
)

// actionLocks serializes the writes on a cluster: a second operator sees the
// state left by the first.
var actionLocks sync.Map // cluster id -> *sync.Mutex

func actionLock(id string) *sync.Mutex {
	m, _ := actionLocks.LoadOrStore(id, &sync.Mutex{})
	return m.(*sync.Mutex)
}

// lockActions takes the locks of the clusters of an action that acts on several (a replay onto
// another cluster), in the order of their ids and never the same one twice (a mutex does not
// nest), so that two actions that cross each other, a to b and b to a, never wait for each other.
// An empty id is no cluster. It gives what releases them.
func lockActions(ids ...string) (unlock func()) {
	ids = slices.DeleteFunc(slices.Clone(ids), func(id string) bool { return id == "" })
	slices.Sort(ids)
	ids = slices.Compact(ids)
	for _, id := range ids {
		actionLock(id).Lock()
	}
	return func() {
		for _, id := range slices.Backward(ids) {
			actionLock(id).Unlock()
		}
	}
}

var topicName = regexp.MustCompile(`^[a-zA-Z0-9._-]{1,249}$`)

// actionBody says what to do. Every field does not apply to every kind.
type actionBody struct {
	Kind        string             `json:"kind"`
	Topic       string             `json:"topic,omitempty"`
	Topics      []string           `json:"topics,omitempty"`
	Group       string             `json:"group,omitempty"`
	Groups      []string           `json:"groups,omitempty"` // an alignment or a deletion of offsets of several groups at once, on Topics
	Partitions  int32              `json:"partitions,omitempty"`
	Replication int16              `json:"replication,omitempty"`
	Config      map[string]*string `json:"config,omitempty"`
	Partition   *int32             `json:"partition,omitempty"`
	// Only limits a reset, a deletion of offsets, a purge or a move to these partitions.
	Only []int32 `json:"only,omitempty"`
	// Parts are the partitions of several topics that a move takes, in one job: they replace
	// Topic and Only (sending both is refused). A topic is named once, and each of its
	// partitions once.
	Parts []topicParts `json:"parts,omitempty"`
	// Streams, on a reset or a jump of a group that is a Kafka Streams application, says that the warning was read.
	Streams bool `json:"streams,omitempty"`
	// Positions are, on an offsets.reset or an offsets.skip, positions given by partition (see positionIn).
	Positions []positionIn `json:"positions,omitempty"`
	// Fresh, on an offsets.reset, makes a group that does not exist yet, positioned by Positions (v30, B2b): see checkFresh and freshChecks.
	// Source is then only the label of the group the positions were taken from.
	Fresh bool `json:"fresh,omitempty"`
	// Member and Instance, on a group.remove_member, are the member to remove: its identifier and its static identity, both read at
	// the preview (see planGroupRemoveMember).
	Member   string            `json:"member,omitempty"`
	Instance string            `json:"instance,omitempty"`
	Key      string            `json:"key,omitempty"`
	Value    string            `json:"value,omitempty"`
	Headers  map[string]string `json:"headers,omitempty"`
	// Messages are, on a message.produce, the messages of the gesture (1 to maxProducedMessages): each
	// has its own key, value and headers, and the partition, the value schema and the key schema of the
	// body hold for all of them. Without it, Key, Value and Headers are the one message of the gesture
	// (the first form of the action, kept); the two forms are not mixed.
	Messages []producedMessage `json:"messages,omitempty"`
	// ValueSchema and KeySchema, on a message.produce, say that the value (and the key) typed is
	// JSON that a schema of the Schema Registry encodes: see producedSchema.
	ValueSchema *producedSchema `json:"value_schema,omitempty"`
	KeySchema   *producedSchema `json:"key_schema,omitempty"`
	// To is the target of a reset: earliest, latest, an offset, or date:<ms>.
	// On a purge, it is where the messages are deleted up to: date:<ms>,
	// keep:<n> (the last n messages of each partition stay) or an offset, the
	// same for every partition.
	To string `json:"to,omitempty"`
	// Source is a group, oldest or newest; on a copy, the topic copied.
	Source string `json:"source,omitempty"`
	Keep   string `json:"keep,omitempty"`
	// Force allows moving offsets back; Erase deletes the offsets of the
	// source of a transfer once they are copied; Balance has an election of
	// the leaders reorder the replicas first, so that the leaders spread.
	Force   bool  `json:"force,omitempty"`
	Erase   bool  `json:"erase,omitempty"`
	Balance bool  `json:"balance,omitempty"`
	AuditID int64 `json:"audit_id,omitempty"`
	// From are the brokers that the replicas of a move leave, Brokers those
	// they may reach, Broker the one a drain empties, Job the one an undo
	// takes back, Rate the throttle in bytes per second; 0 is the default. On a replay, Rate is
	// the most messages per second (0 to 100,000; 0 is no brake).
	From    []int32 `json:"from,omitempty"`
	Brokers []int32 `json:"brokers,omitempty"`
	// Away are the brokers that a placement.leaders takes the leaders from (a demotion); ReadyOnly makes a
	// placement.undo of such a job give back only the partitions whose old first replica is in sync.
	Away      []int32 `json:"away,omitempty"`
	ReadyOnly bool    `json:"ready_only,omitempty"`
	Broker    *int32  `json:"broker,omitempty"`
	Job       int64   `json:"job,omitempty"`
	Rate      int64   `json:"rate,omitempty"`
	// Criteria orders what a plan of moves evens out, each with its tolerance;
	// none keeps the default order, disk, replicas, then leaders.
	Criteria []placement.Criterion `json:"criteria,omitempty"`
	// CapCPU and CapNet are ceilings for the destinations of a rebalance or a drain: a broker
	// whose recent CPU (a share from 0 to 1, that of its process, else of its host) is over
	// CapCPU, or whose host moves more than CapNet bytes per second on its network, receives no
	// copy. 0 is no ceiling.
	CapCPU float64 `json:"cap_cpu,omitempty"`
	CapNet int64   `json:"cap_net,omitempty"`
	// Within limits a rebalance to a family, a team or some topics (see placementScope; named so because Scope is the one of a
	// schema.delete); Avoid are brokers that it sends no copy to, as Capped brokers receive none. Both are for a rebalance only.
	Within *placementScope `json:"within,omitempty"`
	Avoid  []int32         `json:"avoid,omitempty"`
	// Reassigned are, on a placement.cancel, the reassignments to cancel, which no job of Koncierge started: see reassignedTopic.
	Reassigned []reassignedTopic `json:"reassigned,omitempty"`

	// The security. ACLs are exact entries; a Recipe makes those of a producer
	// or a consumer. User, Mechanism and Iterations name a SCRAM credential; the
	// Password is the one typed, only read by the execution (without it,
	// Koncierge makes one and gives it once). Entity and Limits name a quota,
	// Keys the limits that quota.delete removes (none: all of them).
	ACLs       []security.ACL         `json:"acls,omitempty"`
	Recipe     *security.Recipe       `json:"recipe,omitempty"`
	Copy       *aclCopy               `json:"copy,omitempty"`
	User       string                 `json:"user,omitempty"`
	Mechanism  string                 `json:"mechanism,omitempty"`
	Iterations int32                  `json:"iterations,omitempty"`
	Password   string                 `json:"password,omitempty"`
	Entity     []security.QuotaEntity `json:"entity,omitempty"`
	Limits     map[string]float64     `json:"limits,omitempty"`
	Keys       []string               `json:"keys,omitempty"`

	// The Schema Registry. A schema.compat sets the compatibility Level of a
	// Subject, the global one when it is empty; Reset removes the level set on a
	// subject instead, which follows the global one again.
	Subject string `json:"subject,omitempty"`
	Level   string `json:"level,omitempty"`
	Reset   bool   `json:"reset,omitempty"`
	// A schema.register registers Schema, of the type SchemaType (AVRO, PROTOBUF or JSON, AVRO
	// when empty) and with its References, as a new version of Subject.
	Schema     string               `json:"schema,omitempty"`
	SchemaType string               `json:"schema_type,omitempty"`
	References []registry.Reference `json:"references,omitempty"`
	// A schema.delete deletes a Version of Subject (Scope "version") or the subject with all its versions
	// (Scope "subject"): always said, never guessed. The registry does it in two times, which Permanent
	// chooses: without it the versions are kept out of sight, with it a deleted version is removed.
	Scope     string `json:"scope,omitempty"`
	Version   int    `json:"version,omitempty"`
	Permanent bool   `json:"permanent,omitempty"`

	// Kafka Connect. A connector.pause, connector.resume or connector.restart acts on
	// the Connector of the Connect cluster named Connect, a task.restart on its Task
	// (a number, 0 being the first). IncludeTasks has a restart take the tasks of the
	// connector too, OnlyFailed those that failed only (and the connector itself if it
	// failed).
	Connect      string `json:"connect,omitempty"`
	Connector    string `json:"connector,omitempty"`
	Task         *int   `json:"task,omitempty"`
	IncludeTasks bool   `json:"include_tasks,omitempty"`
	OnlyFailed   bool   `json:"only_failed,omitempty"`
	// A connector.create makes Connector of the class Plugin with Settings (the secrets in
	// the clear: they are typed here), a connector.config replaces the settings of Connector by
	// Settings, a value read masked and sent back as it was keeping the one in place. Settings
	// are not Config, which is the configuration of a topic.
	Plugin   string            `json:"plugin,omitempty"`
	Settings map[string]string `json:"settings,omitempty"`
	// A connector.offsets of a source (Connector) that is stopped erases all its offsets (ResetOffsets) or changes the
	// partitions named in SourceOffsets (an offset null erases the partition). A connector.bulk does Op (restart_failed,
	// pause, resume or stop) on the Connectors, 1 to 200 names of the one Connect cluster.
	ResetOffsets  bool               `json:"reset_offsets,omitempty"`
	SourceOffsets []sourceOffsetBody `json:"source_offsets,omitempty"`
	Op            string             `json:"op,omitempty"`
	Connectors    []string           `json:"connectors,omitempty"`
	// A connector.log sets the level LogLevel of the Logger of the Connect cluster named Connect for Minutes (5, 15, 30 or 60); to
	// close a level that is still set, it names the original level and no Minutes.
	Logger   string `json:"logger,omitempty"`
	LogLevel string `json:"log_level,omitempty"`
	Minutes  int    `json:"minutes,omitempty"`

	// The replay of a topic. A topic.replay produces again the messages of Topic on
	// the topic Target of the same cluster, Topic itself included. Start and End bound
	// the range of every partition chosen by Only (all by default): none, an offset
	// (the first one read, and the one the range stops before), or date:<ms> (the first
	// message at or after the date, resolved by partition). Key and Value are the filters of a
	// reading of the messages, on the text they decode to.
	Target string `json:"target,omitempty"`
	Start  string `json:"start,omitempty"`
	End    string `json:"end,omitempty"`
	// TargetCluster is the cluster that Target is on, another one of the configuration, of which the
	// caller is an operator and which is open to actions; absent, or the cluster of the source, it is
	// the same cluster (the plan brings the second back to the first, which it leaves out).
	TargetCluster string `json:"target_cluster,omitempty"`

	// to is the cluster of TargetCluster, resolved for the caller (see replayTo): a plan is never
	// computed on a cluster that the caller did not reach. Nil for a replay on the same cluster.
	to *Cluster

	// fpPerson is, for a message.produce, the person that the fingerprint of the plan is made for (see produceKey): the one
	// who previews or executes it, and the author for the preview of a request that waits (an approver is never served it).
	fpPerson string
	// At the execution: who acts, and the plan they saw.
	actor string
	seen  string
	// NoTry asks for a preview that tries nothing on the cluster (the panel asks one without a click: address, seed,
	// reload); the next click on Preview tries. It is not part of the plan, nor of its fingerprint.
	NoTry bool `json:"no_try,omitempty"`
	// Draft asks for the preview of a message.produce still being typed: made of the last reading, without a call to
	// the cluster and without an execution token. It is neither executed nor submitted.
	Draft bool `json:"draft,omitempty"`
	// validate has the cluster try the plan without writing it: set at the preview and at the approval, never at a
	// review of a request, at the rendering or at the execution.
	validate bool
	// readFrom is the instant taken just before the cluster is read to prepare a placement.cancel (ms): the reassignments read
	// before it are an old state.
	readFrom int64
	// derived is, for the approval of a scram.upsert, the salted password that the request kept
	// in place of the password: the execution uses it and never makes a password.
	derived *security.SCRAMSecret
	// unmasked says that whoever the plan is computed for reads the masked fields in the
	// clear (auth.User.Unmasked): a plan for the one who looks, an execution for the one who
	// acts, an approval for the one who approves. Left false it masks, which is the safe side.
	unmasked bool
}

// topicParts is the partitions of one topic that an action takes.
type topicParts struct {
	Topic      string  `json:"topic"`
	Partitions []int32 `json:"partitions"`
}

// executeBody is an action with what the operator saw and typed.
type executeBody struct {
	actionBody
	Fingerprint string `json:"fingerprint"`
	Confirm     string `json:"confirm,omitempty"`
	// Reason is the optional line that goes with a request for approval, when the action
	// is of a family that the cluster submits (actions.approval); it is ignored otherwise.
	Reason string `json:"reason,omitempty"`
	// RequireApproval says that the caller means the action to wait for a second operator: when the cluster would run it at
	// once instead, it is refused with 409 approval_not_required and nothing runs.
	RequireApproval bool `json:"require_approval,omitempty"`
	// ExecutionToken is the one the preview of a message.produce gave: the gesture runs once, and a second call with
	// the same token never writes (see produce_once.go). Ignored by the other kinds.
	ExecutionToken string `json:"execution_token,omitempty"`
}

// noteNames are the names that a note speaks of. In the API they are a list of strings (`names`); in the code they are
// held in a string, so that a note stays comparable with == (the plans and their tests compare them, and slices.Contains
// needs it).
type noteNames string

const namesSep = "\x1f"

func namesOf(names []string) noteNames { return noteNames(strings.Join(names, namesSep)) }

// MarshalJSON writes the names as an array.
func (n noteNames) MarshalJSON() ([]byte, error) {
	return json.Marshal(strings.Split(string(n), namesSep))
}

// UnmarshalJSON reads an array of names.
func (n *noteNames) UnmarshalJSON(b []byte) error {
	var names []string
	if err := json.Unmarshal(b, &names); err != nil {
		return err
	}
	*n = namesOf(names)
	return nil
}

// note is a warning or a reason not to go on: the interface words the code.
type note struct {
	Code   string `json:"code"`
	Detail string `json:"detail,omitempty"`
	// Side is what a note that concerns one of the two clusters of a replay says of it when the detail does
	// not: "source" or "target" (schema_ids_untranslated, for the cluster that has no registry).
	Side string `json:"side,omitempty"`
	// Index, on a message.produce of several messages, is the message (from 0) that the note is about.
	Index *int `json:"index,omitempty"`
	// Reason, on an offsets_refused or an offsets_warning, is the cause that the interface words in its language, and
	// Names what it names (a group, a topic, partitions), in the order of the sentence. Detail is then the English sentence.
	Reason string    `json:"reason,omitempty"`
	Names  noteNames `json:"names,omitempty"`
	// Part, on a note about the schema of the key or of the value of a message.produce, says which: "key" or "value".
	Part string `json:"part,omitempty"`
	// Fields, on an encode_failed, are the fields that the schema refuses, the first decode.MaxRefusals of them, and
	// FieldsMore how many more there are. A pointer, so that a note stays comparable.
	Fields     *[]noteField `json:"fields,omitempty"`
	FieldsMore int          `json:"fields_more,omitempty"`
	// safe is the detail without what the person wrote, when the detail cites it (a value that
	// the schema refuses): it is what an approver reads in place of Detail (see hideValues). It
	// never goes out as it is.
	safe       string
	safeFields *[]noteField
}

// noteField is one field that a schema refuses (see decode.Refusal).
type noteField struct {
	Path     string `json:"path"`
	Code     string `json:"code"`
	Expected string `json:"expected,omitempty"`
	Detail   string `json:"detail"`
}

// planOut is what an action would do. Nothing is written to compute it.
type planOut struct {
	Kind   string `json:"kind"`
	Target string `json:"target"`
	// Destructive actions take the name in Confirm, typed again.
	Destructive bool   `json:"destructive"`
	Confirm     string `json:"confirm,omitempty"`
	// Reversible says that the journal can undo it.
	Reversible bool `json:"reversible"`
	// Blockers stop the action, Warnings do not.
	Blockers []note           `json:"blockers"`
	Warnings []note           `json:"warnings"`
	Before   any              `json:"before,omitempty"`
	After    any              `json:"after,omitempty"`
	Changes  []offsets.Change `json:"changes,omitempty"`
	// ChangesTotal counts the changes when Changes shows only the first ones.
	ChangesTotal int `json:"changes_total,omitempty"`
	// Fingerprint is the state the plan was computed on: the action refuses
	// to run if the cluster moved in the meantime.
	Fingerprint string `json:"fingerprint"`
	// ExecutionToken is, for a message.produce, what the execution needs besides the fingerprint: the plan runs once,
	// and the execution consumes the token before it writes (see produce_once.go). Only the answer to a preview gives
	// it, never a plan kept or computed again for a request.
	ExecutionToken string `json:"execution_token,omitempty"`
	// SchemaReaders, on a schema.compat or a schema.register, tells who reads the subject and which side to update first. It is
	// information: outside the fingerprint, and read from the collection.
	SchemaReaders *schemaReaders `json:"schema_readers,omitempty"`
	// Validated says what the cluster accepted of the plan without writing it (ValidateOnly), at a preview or an approval.
	Validated *validated `json:"validated,omitempty"`
	// Kafka is, on a gesture on the rights, the accounts or the quotas, the command of the tools of Kafka that does the same. Only
	// the answer to a preview gives it (see withKafka), and never while the plan is blocked.
	Kafka *kafkaOut `json:"kafka,omitempty"`
}

// prepared is a plan with what runs it.
type prepared struct {
	plan planOut
	// undone is the job that an undo takes back; nil for the other kinds.
	undone *store.MoveJob
	run    func(context.Context) (any, error)
	// try asks the cluster, without writing (ValidateOnly), whether it would take the write; what names it in
	// validated.what. Nil for a plan that Kafka cannot try (see validateWrite).
	try  func(context.Context, source.WriteValidator) error
	what string
	// hold, for a try that must not be made when the quota of mutations could be spent, gives the reason (a code of
	// not_validated) why it is not made; empty: the try is made.
	hold func(context.Context) string
	// runAudited replaces run for an action that writes records, whose entry of the journal is written
	// before the writing (state started), so that the number of the entry goes with every record: it is
	// given that number. If the entry cannot be written, nothing is run.
	runAudited func(ctx context.Context, entry int64) (any, error)
	// child, given by the execution before the run, writes an entry of the audit trail for one part of an action that holds several
	// (one connector of a bulk), at once and under the author and the approver of the action itself. Nil outside a run.
	child func(action, target string, details map[string]any)
	// basis is what the plan depends on, when it is not Changes: what Before
	// shows may move by itself (the size of a topic under traffic).
	basis any
	// journal replaces the value in the audit trail, for what must not be
	// copied there.
	journal any
	// shown says that a reading carries the change, for what the next reading
	// could still miss.
	shown func(*source.Topology) bool
	// keep has the plan remembered under its fingerprint, for a plan that the
	// same request could not compute twice.
	keep func(fingerprint string)
	// partial says that a rebalance stopped at the ceiling of partitions of a plan (set while the plan is computed).
	partial bool
	// budget says that it is the budget of the computation that ended it, not the ceiling.
	budget bool
	// scope is the part of the cluster that a rebalance is limited to; nil: the whole cluster.
	scope *scopeSel
	// content, for a message.produce, reads the messages of the gesture as an approver reads them: through
	// the masking mv (nil: as typed). It is for the preview of a request that waits, never for the audit
	// trail. Nil for the others.
	content func(ctx context.Context, mv *maskView) []producedContent
	// kept, for a message.produce, is the `after` that a request keeps of its preview (see journalAfter, and withoutContent, which
	// takes the keys out of it). Nil for the others: the plan is kept.
	kept any
	// forAuthor, for a message.produce, gives the plan as the person who previews it reads it: with the digests of what is sent.
	// Only the answer to their preview uses it. Nil for the others.
	forAuthor func(planOut) planOut
	// done, for a gesture of the registry, is told who the author is once the gesture is journaled (schema_gesture.go). Nil for the others.
	done func(actor, approver string, approval int64)
	// request is what was asked: a plan holds for the request it was shown for,
	// not for another one sent under its fingerprint.
	request actionBody
	// copySeen, for a copy of rights, is what the plan saw of the source: the request keeps it (copy.seen).
	copySeen string
	// changes are all those of the plan, which shows the first ones only.
	changes []offsets.Change
	// wrote, for an action on offsets, are the groups of which a write went through in the last run, and
	// attempted those it began to write, a failure included (the collector holds their rewinds back until the
	// audit entry is written, see collector.WritingOffsets).
	wrote, attempted []string
	// failed are those of which a write was refused, wholly or in part: with wrote, they tell the groups written
	// in part (see writeOutcome).
	failed []string
	// unknown are those of which a write failed with no refusal of the broker (the delay ended, the connection
	// was cut): Kafka may have applied it (see writeOutcome).
	unknown []string
	// derive, for a scram.upsert, makes what a request keeps in place of the password: the
	// salted form of the one given, or of one that it makes when none is. Nil for the others.
	derive func(password string) (secret security.SCRAMSecret, generated string, err error)
	// kafka, for the gestures on the rights, the accounts and the quotas, writes the command of the tools of Kafka that does the
	// same, given the address of a broker. Nil for the others.
	kafka func(broker string) kafkaOut
	// reveal gives what only the answer to the execution carries, and no trail
	// keeps: the password that Koncierge made for an account. Nil: nothing.
	reveal func() any
	// left is, for an undo of partitions picked one by one, where their job left each of them.
	left map[source.PartitionRef][]int32
	// extra is added to the details of the journal.
	extra map[string]any
	// quiet says that the action changes nothing the collection reads, so that
	// no new reading follows it.
	quiet bool
	// settings is, for a connector.create or a connector.config, the form of the settings of the
	// request that the fingerprint covers in place of them: the secrets masked, so that no
	// hash of a secret leaves. Nil for the others.
	settings map[string]string
	// fpKey, for a message.produce, is the secret that signs the fingerprint in place of a plain hash: the plan covers
	// the content of the messages. Nil for the others.
	fpKey []byte
	// once, for a message.produce run by an execution, is the token that the run consumes with its first entry of the
	// journal; entry is the number of that entry once it is written (0 before: nothing was consumed).
	once  *execToken
	entry int64
}

// fingerprint covers what the action starts from and what was asked, not where
// it goes: "latest" moves all the time, and that does not make a plan stale.
func fingerprint(p *prepared) string {
	type start struct {
		Group     string
		Topic     string
		Partition int32
		Old       int64
	}
	starts := make([]start, len(p.plan.Changes))
	for i, c := range p.plan.Changes {
		starts[i] = start{c.Group, c.Topic, c.Partition, c.Old}
	}
	request := p.request
	if p.settings != nil {
		request.Settings = p.settings
	}
	b, _ := json.Marshal(struct {
		Kind, Target string
		Basis        any
		Starts       []start
		Request      actionBody
	}{p.plan.Kind, p.plan.Target, p.basis, starts, request})
	if p.fpKey != nil {
		m := hmac.New(sha256.New, p.fpKey)
		m.Write(b)
		return hex.EncodeToString(m.Sum(nil))
	}
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}
