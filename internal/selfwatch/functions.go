package selfwatch

// Function is something Koncierge does on a cluster (or through a service of its ecosystem), with what it asks and the right it needs.
// The table is read in the code, request by request (the column "status" of the plan of the lot: C = a request read in the code of
// Koncierge, K = the rule of authorization read in the source of Kafka 3.9, B = to confirm on a bench): a function that the code
// does and that the table does not hold is a defect the tests catch (see functions_test.go here and in internal/clusters).
type Function struct {
	// ID names the function; the interface and the tools word it from it.
	ID string `json:"id"`
	// Group says what the function is for: read (what the collection and the screens read), write (a gesture of a person) or service
	// (the REST services and the agents, which ask no ACL of Kafka).
	Group string `json:"group"`
	// Requests are the Kafka requests it sends (as the franz-go client names them), or the verbs of the REST calls for a service.
	Requests []string `json:"requests"`
	// Needs are the ACLs it asks of the account of Koncierge, the minimum: the operation on the type of resource.
	Needs []Need `json:"needs"`
	// Actions are the kinds of the actions (actions/plan) that run through it.
	Actions []string `json:"actions,omitempty"`
	// Status says how the line was established: C (code), K (Kafka source), B (to be confirmed on a bench).
	Status string `json:"status"`
}

// Need is one ACL: an operation on a type of resource (Name is "*" for all, or the name of an internal topic).
type Need struct {
	Operation string `json:"operation"`
	Resource  string `json:"resource"`
	Name      string `json:"name,omitempty"`
}

func (n Need) String() string {
	if n.Name == "" || n.Name == "*" {
		return n.Operation + " on " + n.Resource
	}
	return n.Operation + " on " + n.Resource + " " + n.Name
}

func need(op, res string) Need         { return Need{Operation: op, Resource: res} }
func needAt(op, res, name string) Need { return Need{Operation: op, Resource: res, Name: name} }
func reqs(r ...string) []string        { return r }
func needs(n ...Need) []Need           { return n }

// SchemaTopicName is the topic that the function schema-history asks for in the table. The name that a cluster sets
// (schema_registry.history_topic) replaces it in the rights of that cluster (ComputeRights).
const SchemaTopicName = "_schemas"

// Functions is the table: the 33 things Koncierge does, in the order of the screens. The Group "write" functions are the gestures
// that need an operator's click; the others read.
var Functions = []Function{
	{ID: "connection", Group: "read", Requests: reqs("ApiVersions"), Status: "C"},
	{ID: "metadata", Group: "read", Requests: reqs("Metadata", "DescribeCluster", "DescribeTopicPartitions"), Needs: needs(need("Describe", "Topic")), Status: "C,K,B"},
	{ID: "topic-configs", Group: "read", Requests: reqs("DescribeConfigs"), Needs: needs(need("DescribeConfigs", "Topic")), Status: "C"},
	{ID: "broker-configs", Group: "read", Requests: reqs("DescribeConfigs"), Needs: needs(need("DescribeConfigs", "Cluster")), Status: "C"},
	{ID: "log-dirs", Group: "read", Requests: reqs("DescribeLogDirs"), Needs: needs(need("Describe", "Cluster")), Status: "C,K"},
	{ID: "reassignments-read", Group: "read", Requests: reqs("ListPartitionReassignments"), Needs: needs(need("Describe", "Cluster")), Status: "C,K"},
	{ID: "quorum", Group: "read", Requests: reqs("DescribeQuorum"), Needs: needs(need("Describe", "Cluster")), Status: "C,B"},
	{ID: "groups", Group: "read", Requests: reqs("ListGroups", "DescribeGroups", "ConsumerGroupDescribe", "ShareGroupDescribe", "StreamsGroupDescribe"), Needs: needs(need("Describe", "Group")), Status: "C,K,B"},
	{ID: "group-offsets", Group: "read", Requests: reqs("ListOffsets", "FindCoordinator", "OffsetFetch", "DescribeShareGroupOffsets"), Needs: needs(need("Describe", "Topic"), need("Describe", "Group")), Status: "C,K"},
	{ID: "offsets-stream", Group: "read", Requests: reqs("Metadata", "ListOffsets", "Fetch"), Needs: needs(needAt("Read", "Topic", "__consumer_offsets")), Status: "C"},
	{ID: "metadata-log", Group: "read", Requests: reqs("ApiVersions", "DescribeQuorum", "Fetch"), Needs: needs(need("Describe", "Cluster"), need("ClusterAction", "Cluster")), Status: "C,B"},
	{ID: "schema-history", Group: "read", Requests: reqs("Metadata", "ListOffsets", "Fetch"), Needs: needs(needAt("Describe", "Topic", SchemaTopicName), needAt("Read", "Topic", SchemaTopicName)), Status: "C,K,B"},
	{ID: "producers", Group: "read", Requests: reqs("Metadata", "DescribeProducers"), Needs: needs(need("Read", "Topic")), Status: "C,K"},
	{ID: "scram-read", Group: "read", Requests: reqs("DescribeUserScramCredentials"), Needs: needs(need("Describe", "Cluster")), Status: "C,K"},
	{ID: "acl-read", Group: "read", Requests: reqs("DescribeAcls", "DescribeCluster"), Needs: needs(need("Describe", "Cluster")), Status: "C,B"},
	{ID: "quotas-read", Group: "read", Requests: reqs("DescribeClientQuotas"), Needs: needs(need("DescribeConfigs", "Cluster")), Status: "C,K"},
	{ID: "messages-read", Group: "read", Requests: reqs("Metadata", "ListOffsets", "Fetch"), Needs: needs(need("Read", "Topic")), Status: "C"},
	{ID: "messages-batches", Group: "read", Requests: reqs("Metadata", "ListOffsets", "Fetch"), Needs: needs(need("Read", "Topic")), Status: "C"},
	{ID: "messages-produce", Group: "write", Requests: reqs("InitProducerId", "Produce"), Needs: needs(need("Write", "Topic")), Actions: reqs("message.produce"), Status: "C,K,B"},
	{ID: "replay", Group: "write", Requests: reqs("Fetch", "Produce"), Needs: needs(need("Read", "Topic"), need("Write", "Topic")), Actions: reqs("topic.replay", "topic.copy"), Status: "C"},
	{ID: "offsets-write", Group: "write", Requests: reqs("FindCoordinator", "OffsetCommit"), Needs: needs(need("Read", "Group"), need("Read", "Topic")), Actions: reqs("offsets.reset", "offsets.align", "offsets.restore", "offsets.transfer", "offsets.skip"), Status: "C,K"},
	{ID: "offsets-delete", Group: "write", Requests: reqs("OffsetDelete"), Needs: needs(need("Delete", "Group"), need("Read", "Topic")), Actions: reqs("offsets.delete", "offsets.clean"), Status: "C,K"},
	{ID: "group-delete", Group: "write", Requests: reqs("DeleteGroups"), Needs: needs(need("Delete", "Group")), Actions: reqs("group.delete"), Status: "C,B"},
	{ID: "group-member-remove", Group: "write", Requests: reqs("LeaveGroup"), Needs: needs(need("Read", "Group")), Actions: reqs("group.remove_member"), Status: "C,B"},
	{ID: "placement", Group: "write", Requests: reqs("AlterPartitionReassignments", "ListPartitionReassignments", "IncrementalAlterConfigs"), Needs: needs(need("Alter", "Cluster"), need("Describe", "Cluster"), need("AlterConfigs", "Cluster"), need("AlterConfigs", "Topic")), Actions: reqs("placement.move", "placement.drain", "placement.replication", "placement.rebalance", "placement.undo", "placement.cancel", "placement.unthrottle", "placement.retry"), Status: "C,K"},
	{ID: "leaders", Group: "write", Requests: reqs("ElectLeaders"), Needs: needs(need("Alter", "Cluster")), Actions: reqs("placement.leaders"), Status: "C,K"},
	{ID: "topic-create", Group: "write", Requests: reqs("CreateTopics"), Needs: needs(need("Create", "Topic")), Actions: reqs("topic.create"), Status: "C,K"},
	{ID: "topic-config", Group: "write", Requests: reqs("IncrementalAlterConfigs"), Needs: needs(need("AlterConfigs", "Topic")), Actions: reqs("topic.config"), Status: "C,K"},
	{ID: "topic-partitions", Group: "write", Requests: reqs("CreatePartitions"), Needs: needs(need("Alter", "Topic")), Actions: reqs("topic.partitions"), Status: "C,K"},
	{ID: "topic-delete", Group: "write", Requests: reqs("DeleteTopics"), Needs: needs(need("Delete", "Topic"), need("Describe", "Topic")), Actions: reqs("topic.delete"), Status: "C,K"},
	{ID: "topic-purge", Group: "write", Requests: reqs("DeleteRecords"), Needs: needs(need("Delete", "Topic")), Actions: reqs("topic.purge"), Status: "C,K"},
	{ID: "scram-write", Group: "write", Requests: reqs("AlterUserScramCredentials"), Needs: needs(need("Alter", "Cluster")), Actions: reqs("scram.upsert", "scram.delete"), Status: "C,K"},
	{ID: "acl-write", Group: "write", Requests: reqs("CreateAcls", "DeleteAcls"), Needs: needs(need("Alter", "Cluster")), Actions: reqs("acl.create", "acl.delete"), Status: "C,B"},
	{ID: "quotas-write", Group: "write", Requests: reqs("AlterClientQuotas"), Needs: needs(need("AlterConfigs", "Cluster")), Actions: reqs("quota.set", "quota.delete"), Status: "C,K"},
	{ID: "connect", Group: "service", Requests: reqs("GET /", "GET /connectors", "GET /connector-plugins", "PUT pause", "PUT resume", "PUT stop", "PUT config", "POST restart", "POST /connectors", "GET offsets", "PATCH offsets", "DELETE offsets", "DELETE", "GET /health", "GET /admin/loggers", "PUT /admin/loggers"), Actions: reqs("connector.pause", "connector.resume", "connector.restart", "task.restart", "connector.create", "connector.config", "connector.delete", "connector.stop", "connector.offsets", "connector.bulk", "connector.log"), Status: "C"},
	{ID: "registry", Group: "service", Requests: reqs("GET /subjects", "GET /schemas/ids", "GET /config", "GET /mode", "POST versions", "PUT /config", "DELETE /config", "DELETE subject", "DELETE version"), Actions: reqs("schema.compat", "schema.register", "schema.delete"), Status: "C"},
}
