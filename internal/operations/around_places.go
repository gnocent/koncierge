package operations

// Where an event type goes in "Pendant la fenêtre" (what happened near an operation, without saying that it caused it).
const (
	placeGrouped = "grouped" // grouped with the operation: its brokers, and the changes of the window
	placeHead    = "head"    // not part of it, put first: the operation never expects it
	placeRest    = "rest"    // not part of it, listed after
	placeMissing = "missing" // says that something is not known
	placeLeft    = "left"    // not taken up: readable in the journal
)

// place is where a type goes, and why when it is left out.
type place struct{ Where, Why string }

// aroundPlaces holds every type of the journal (a test keeps it equal to config.EventTypes: a type added without a place fails).
var aroundPlaces = map[string]place{
	"broker_joined": {Where: placeGrouped}, "broker_left": {Where: placeGrouped}, "broker_restarted": {Where: placeGrouped},
	"broker_log_dirs_changed": {Where: placeGrouped},
	"leader_changed":          {Where: placeGrouped}, "isr_shrunk": {Where: placeGrouped}, "isr_expanded": {Where: placeGrouped},

	"partition_offline": {Where: placeHead}, "partition_online": {Where: placeHead},
	"log_dir_offline": {Where: placeHead}, "log_dir_online": {Where: placeHead},

	"group_rebalanced": {Where: placeRest}, "acl_added": {Where: placeRest}, "acl_removed": {Where: placeRest},
	"topic_config_changed": {Where: placeRest}, "broker_config_changed": {Where: placeRest},
	"topic_created": {Where: placeRest}, "topic_deleted": {Where: placeRest}, "partitions_added": {Where: placeRest},
	"group_deleted": {Where: placeRest}, "offsets_rewound": {Where: placeRest}, "offsets_removed": {Where: placeRest},
	"offset_beyond_end": {Where: placeRest}, "quorum_leader_changed": {Where: placeRest}, "quorum_voters_changed": {Where: placeRest},
	"connector.failed": {Where: placeRest}, "connector.recovered": {Where: placeRest}, "connector.created": {Where: placeRest},
	"connector.deleted": {Where: placeRest}, "connector.config_changed": {Where: placeRest}, "connector.state_changed": {Where: placeRest},
	"schema.registered": {Where: placeRest}, "schema.deleted": {Where: placeRest}, "schema.level_changed": {Where: placeRest},
	"schema.mode_changed": {Where: placeRest}, "broker_release_changed": {Where: placeRest},
	"replicas_changed": {Where: placeRest}, // outside Koncierge only: the bars say it (the moves of Koncierge are told by their jobs)

	"collection_gap": {Where: placeMissing}, "capture_failed": {Where: placeMissing},

	"reassignment_started": {Where: placeLeft, Why: "told by the bars and the jobs"}, "reassignment_finished": {Where: placeLeft, Why: "told by the bars and the jobs"},
	"group_created": {Where: placeLeft, Why: "told by group_rebalanced"}, "group_state_changed": {Where: placeLeft, Why: "told by group_rebalanced"},
	"group_members_changed": {Where: placeLeft, Why: "told by group_rebalanced"},
	"capture_partial":       {Where: placeLeft, Why: "readable in the journal"}, "metadata_log_gap": {Where: placeLeft, Why: "readable in the journal"},
	"connect.gap": {Where: placeLeft, Why: "readable in the journal"}, "group_clients_changed": {Where: placeLeft, Why: "readable in the journal"},
}

// restOrder is the order of the lines "not part of it", the types of aroundPlaces listed after (a map has none).
var restOrder = []string{
	"replicas_changed", "group_rebalanced", "acl_added", "acl_removed", "topic_config_changed", "broker_config_changed",
	"topic_created", "topic_deleted", "partitions_added", "group_deleted", "offsets_rewound", "offsets_removed", "offset_beyond_end",
	"quorum_leader_changed", "quorum_voters_changed",
	"connector.failed", "connector.recovered", "connector.created", "connector.deleted", "connector.config_changed", "connector.state_changed",
	"schema.registered", "schema.deleted", "schema.level_changed", "schema.mode_changed",
	"broker_release_changed",
}

var (
	headOrder    = []string{"partition_offline", "partition_online", "log_dir_offline", "log_dir_online"}
	groupedOrder = []string{"leader_changed", "isr_shrunk", "isr_expanded"}
)
