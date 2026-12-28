package config

import (
	"time"
)

// Cluster is one Kafka cluster.
type Cluster struct {
	// ID is the stable identifier used in URLs and file names: lowercase
	// letters, digits and dashes.
	ID string `yaml:"id"`
	// Name is shown in the interface, ID by default.
	Name string `yaml:"name"`
	// Environment is what the cluster is for: one of Environments, or empty when the
	// cluster does not declare it. It gives the cluster its priority (EnvironmentRank).
	Environment string   `yaml:"environment"`
	Bootstrap   []string `yaml:"bootstrap"`
	// ClientID is koncierge by default.
	ClientID string `yaml:"client_id"`
	SASL     SASL   `yaml:"sasl"`
	TLS      TLS    `yaml:"tls"`
	// Principal is the name Kafka gives Koncierge when it signs in by a client
	// certificate without SASL, as the ACLs write it ("User:CN=koncierge,O=Banc,C=FR",
	// or "User:koncierge" when ssl.principal.mapping.rules reduce it; "User:" may be
	// left out). Nothing is guessed from the certificate: it is required for such a
	// cluster, and what keeps Koncierge from taking its own rights away reads it.
	Principal string    `yaml:"principal"`
	Hosts     Hosts     `yaml:"hosts"`
	Messages  Messages  `yaml:"messages"`
	Actions   Actions   `yaml:"actions"`
	Families  Families  `yaml:"families"`
	Collect   Collect   `yaml:"collect"`
	Retention Retention `yaml:"retention"`
	// Access, when set (directory authentication only), gives this cluster
	// groups of its own: the roles of the people on it come from them and
	// no longer from auth.ldap. Without it, the global roles apply.
	Access *Access `yaml:"access"`
	// Sim, when set, replaces the Kafka connection by the in-process
	// simulator (preset name); Bootstrap is then ignored.
	Sim string `yaml:"sim"`
	// SimReplay starts a simulated cluster that far in the past: its
	// scenario plays at SimSpeed times real time until it catches up, then
	// it runs live. Meant for demos, on an empty data_dir.
	SimReplay time.Duration `yaml:"sim_replay"`
	// SimSpeed is 60 by default.
	SimSpeed float64 `yaml:"sim_speed"`
	// SimFetchDelay makes the simulated cluster slow to answer a read: each fetch of a partition (500 records) takes this long,
	// as a distant broker would. Meant for tests of what a reading that goes on shows; none by default.
	SimFetchDelay time.Duration `yaml:"sim_fetch_delay"`
	// SchemaRegistry, when set, joins the Schema Registry of the cluster
	// (Confluent REST API): its schemas are shown. Without it nothing changes.
	SchemaRegistry *SchemaRegistry `yaml:"schema_registry"`
	// Connect lists the Kafka Connect clusters that work on the cluster, joined by
	// their REST API: their connectors are shown and followed. Without it nothing
	// changes.
	Connect []Connect `yaml:"connect"`
	// Metrics, when set, reads the internal metrics of the brokers from the agent of
	// their JVM (the jmx_exporter or Jolokia); the metrics of their machines come with
	// Hosts. Without it nothing changes.
	Metrics *Metrics `yaml:"metrics"`
	// Controller, when set, reads the log of the metadata (__cluster_metadata) on the listener
	// of the controllers of a KRaft cluster, to date the events at the time of their record.
	// Without it nothing changes.
	Controller *Controller `yaml:"controller"`
}

// Controller is the listener of the controllers of a KRaft cluster: where the log of the
// metadata is read, and how. Its TLS and its SASL are its own: those of the cluster are not
// taken for it, the listener of the controllers is often set up apart.
type Controller struct {
	Addresses []string `yaml:"addresses"`
	SASL      SASL     `yaml:"sasl"`
	TLS       TLS      `yaml:"tls"`
}

// ControllerCluster is the connection to the controllers, in the form that
// kafkaclient.Options takes: their addresses as bootstrap, their TLS and their SASL, and
// nothing of the TLS and the SASL of the cluster. Call it when Controller is set.
func (c Cluster) ControllerCluster() Cluster {
	cc := Cluster{ID: c.ID, Name: c.Name, ClientID: c.ClientID}
	if k := c.Controller; k != nil {
		cc.Bootstrap, cc.SASL, cc.TLS = k.Addresses, k.SASL, k.TLS
	}
	return cc
}

// Agent is where and how an agent of metrics is joined over HTTP: the same settings
// for the agents of the brokers and for those of the hosts. The address of an agent is
// the host name of its broker (or machine) and Port, unless a setting overrides it.
type Agent struct {
	// Port is the port of the agents; 9100 for the node_exporter of the hosts when left
	// out. Required for the agents of the brokers: it depends on how the agent was started.
	Port int `yaml:"port"`
	// Path is where the agent serves: /metrics for a jmx_exporter or a node_exporter,
	// /jolokia/ for Jolokia, when left out.
	Path string `yaml:"path"`
	// Scheme is http (the default) or https.
	Scheme string `yaml:"scheme"`
	// Username and PasswordFile make a basic authentication; the password is read from
	// the file.
	Username     string `yaml:"username"`
	PasswordFile string `yaml:"password_file"`
	Password     string `yaml:"-" json:"-"`
	// TLS verifies an https agent, and gives the client certificate it may ask for.
	TLS ClientTLS `yaml:"tls"`
	// Sim reads the agents of a simulated cluster (sim) in the process, with no
	// network: it replaces everything above.
	Sim bool `yaml:"sim"`
}

// set says that a setting of the agents is there.
func (a Agent) set() bool {
	return a.Port != 0 || a.Path != "" || a.Scheme != "" || a.Username != "" || a.PasswordFile != "" || a.TLS.Set() || a.Sim
}

// Metrics is the source of the internal metrics of the brokers of a cluster.
type Metrics struct {
	// Source is prometheus (the page of a jmx_exporter) or jolokia (a Jolokia agent).
	Source string `yaml:"source"`
	Agent  `yaml:",inline"`
	// Brokers gives the address of a broker's agent, host:port, where it is not its
	// host name and Port.
	Brokers map[int32]string `yaml:"brokers"`
}

// Metric sources.
const (
	MetricsPrometheus = "prometheus"
	MetricsJolokia    = "jolokia"
)

// DefaultHostPort is the port of the node_exporter.
const DefaultHostPort = 9100

// ReadsHosts says that the machines of the brokers are read for their own metrics
// (their node_exporter): some setting of the reading is there. The grouping settings
// (pattern, map) alone read nothing.
func (h Hosts) ReadsHosts() bool { return h.Agent.set() || len(h.Names) > 0 }

// SchemaRegistry is the Schema Registry of a cluster, joined by its REST API
// (the default context only).
type SchemaRegistry struct {
	// URLs are the addresses tried in turn, such as https://registry:8081.
	URLs []string `yaml:"urls"`
	// Username and Password (basic authentication), or Token (Bearer): one kind
	// of authentication, or none. The secrets may come from files.
	Username     string    `yaml:"username"`
	Password     string    `yaml:"password"`
	PasswordFile string    `yaml:"password_file"`
	Token        string    `yaml:"token"`
	TokenFile    string    `yaml:"token_file"`
	TLS          ClientTLS `yaml:"tls"`
	// Sim replaces the registry by one that Koncierge simulates in its own
	// process, with a few subjects; for a simulated cluster only.
	Sim bool `yaml:"sim"`
	// SimHistory makes the simulated registry keep its history in a topic of the simulated cluster, as a Schema
	// Registry does in _schemas: versions registered over twenty months, and every gesture after. Only with sim.
	SimHistory bool `yaml:"sim_history"`
	// SimContexts (simulator only, not a production option) gives the simulated registry two contexts besides the default one (.paris and .reprise-2025), for the choice of the context
	// of the schema of a reading. Only with sim.
	SimContexts bool `yaml:"sim_contexts"`
	// SimSubjects (simulator only, not a production option) gives the simulated registry that many subjects, named after the topics of
	// the cluster, two a topic and three more at most; 0 or absent: the few of the demonstration. It wants sim_history, which dates them.
	SimSubjects int `yaml:"sim_subjects"`
	// HistoryTopic is the topic where the registry keeps its schemas, which Koncierge reads to date the versions
	// (_schemas for Confluent, Karapace and Redpanda). Absent: _schemas; empty: none is read, the dates come from what
	// Koncierge sees of the registry between two readings.
	HistoryTopic *string `yaml:"history_topic"`
	// HistoryCluster is the cluster that holds that topic, one of the file; absent: this one.
	HistoryCluster string `yaml:"history_cluster"`
}

// DefaultHistoryTopic is the topic of the registry that Koncierge reads when history_topic says nothing.
const DefaultHistoryTopic = "_schemas"

// Connect is a Kafka Connect cluster, joined by its REST API.
type Connect struct {
	// Name tells it from the other Connect clusters of the cluster, and stands in
	// the addresses of the interface and of the API: letters, digits and hyphens.
	Name string `yaml:"name"`
	// URLs are the addresses tried in turn, such as https://connect:8083: any worker
	// of the Connect cluster answers for all of it.
	URLs []string `yaml:"urls"`
	// Username and Password (basic authentication), or Token (Bearer): one kind
	// of authentication, or none. The secrets may come from files.
	Username     string    `yaml:"username"`
	Password     string    `yaml:"password"`
	PasswordFile string    `yaml:"password_file"`
	Token        string    `yaml:"token"`
	TokenFile    string    `yaml:"token_file"`
	TLS          ClientTLS `yaml:"tls"`
	// Sim replaces the Connect cluster by one that Koncierge simulates in its own
	// process, with a few connectors; for a simulated cluster only.
	Sim bool `yaml:"sim"`
	// SecretSettings are names of connector settings whose value is a secret, besides those
	// that the name (password, token...) or the plugin (type PASSWORD) already say: exact
	// names, the case not mattering.
	SecretSettings []string `yaml:"secret_settings"`
	// Managed says whether the connectors of this Connect cluster are driven from a repository (Strimzi,
	// Terraform, kcctl): ManagedRepository, ManagedNone, or empty for "not known". The gestures of Koncierge
	// warn of an overwrite when it is ManagedRepository.
	Managed string `yaml:"managed"`
	// InternalTopics are the three topics of the workers of this Connect cluster (config.storage.topic, offset.storage.topic,
	// status.storage.topic), when the administrator says them: all three or none. Said, they win over the recognition by name.
	InternalTopics ConnectInternalTopics `yaml:"internal_topics"`
}

// ConnectInternalTopics are the names of the internal topics of a Connect cluster: the configurations, the positions and the states.
type ConnectInternalTopics struct {
	Config  string `yaml:"config"`
	Offsets string `yaml:"offsets"`
	Status  string `yaml:"status"`
}

// Declared says that the three topics are named.
func (t ConnectInternalTopics) Declared() bool {
	return t.Config != "" && t.Offsets != "" && t.Status != ""
}

// The values of Connect.Managed.
const (
	ManagedRepository = "repository"
	ManagedNone       = "none"
)

// ClientTLS is the transport of a client of a REST API of the ecosystem, over
// https: PEM files.
type ClientTLS struct {
	CAFile   string `yaml:"ca_file"`
	CertFile string `yaml:"cert_file"`
	KeyFile  string `yaml:"key_file"`
	// SkipHostnameVerify keeps the chain verification but not the host name.
	SkipHostnameVerify bool `yaml:"skip_hostname_verify"`
}

// Set says that a setting of the transport is there.
func (t ClientTLS) Set() bool {
	return t.CAFile != "" || t.CertFile != "" || t.KeyFile != "" || t.SkipHostnameVerify
}

// Access names, for one cluster, the directory groups (DNs) of its operators
// and of its readers. A person in none of them has no role on the cluster, and
// does not see it.
type Access struct {
	ReaderGroups   []string `yaml:"reader_groups"`
	OperatorGroups []string `yaml:"operator_groups"`
}

// SASL is the client authentication to Kafka.
type SASL struct {
	// Mechanism is PLAIN, SCRAM-SHA-256 or SCRAM-SHA-512; empty disables SASL.
	Mechanism    string `yaml:"mechanism"`
	Username     string `yaml:"username"`
	Password     string `yaml:"password"`
	PasswordFile string `yaml:"password_file"`
}

// TLS is the client transport to Kafka. Certificates come either as PEM
// files (ca_file, cert_file, key_file) or as PKCS12 stores, whose passwords
// may come from files (truststore_password_file, keystore_password_file).
type TLS struct {
	Enabled                bool   `yaml:"enabled"`
	CAFile                 string `yaml:"ca_file"`
	CertFile               string `yaml:"cert_file"`
	KeyFile                string `yaml:"key_file"`
	TruststoreFile         string `yaml:"truststore_file"`
	TruststorePassword     string `yaml:"truststore_password"`
	TruststorePasswordFile string `yaml:"truststore_password_file"`
	KeystoreFile           string `yaml:"keystore_file"`
	KeystorePassword       string `yaml:"keystore_password"`
	KeystorePasswordFile   string `yaml:"keystore_password_file"`
	// SkipHostnameVerify keeps the chain verification but not the host name,
	// like an empty ssl.endpoint.identification.algorithm in Kafka.
	SkipHostnameVerify bool `yaml:"skip_hostname_verify"`
}

// Hosts says how brokers are grouped into physical hosts. By default the
// host is the advertised host name (several brokers on one host announce
// the same name on different ports).
type Hosts struct {
	// Pattern is a regular expression applied to the advertised host name;
	// its first group (or the named group host) is the host.
	Pattern string `yaml:"pattern"`
	// Map gives the host of a broker by node ID and wins over Pattern.
	Map map[int32]string `yaml:"map"`
	// The node_exporter of the hosts: with any of these settings the CPU, memory,
	// disks and network of each host are read. Agent says how it is joined (the port is
	// 9100 when left out), Names where a host is not at its name and that port.
	Agent `yaml:",inline"`
	// Names gives the address of the node_exporter of a host, host:port, by the name of
	// the host as the map shows it.
	Names map[string]string `yaml:"names"`
}

// Families says how topics and groups gather into families on the flows.
// By default a family is the first segments of the name, separated by . - or _.
type Families struct {
	// Depth is the number of segments of a topic family, 2 by default.
	Depth int `yaml:"depth"`
	// GroupDepth is the number of segments of a group family, 1 by default.
	GroupDepth int `yaml:"group_depth"`
	// Rules come first: the first match names the family.
	Rules []FamilyRule `yaml:"rules"`
}

// FamilyRule names the family of the topics matching a regular expression;
// Name may use its groups ($1).
type FamilyRule struct {
	Match string `yaml:"match"`
	Name  string `yaml:"name"`
}

// Messages controls the reading of topic contents, which needs the Read
// ACL on every topic.
type Messages struct {
	// Enabled is true by default.
	Enabled *bool `yaml:"enabled"`
	// Readers opens the contents to the reader role; by default only the
	// operators see them. Every reading goes to the audit trail.
	Readers bool `yaml:"readers"`
}

// Collect is the sampling cadence.
type Collect struct {
	// TopologyInterval is the probe period for brokers and partitions, 30s by
	// default.
	TopologyInterval time.Duration `yaml:"topology_interval"`
	// OffsetsInterval is the period for end offsets and commits, 15s by default.
	OffsetsInterval time.Duration `yaml:"offsets_interval"`
	// ConfigInterval and LogDirInterval are the periods of the topic and broker
	// configurations and of the log dirs. Left out, they follow the size of the
	// cluster: see source.ConfigAdvice and source.LogDirAdvice.
	ConfigInterval time.Duration `yaml:"config_interval"`
	LogDirInterval time.Duration `yaml:"logdir_interval"`
	// ConsumerOffsets reads the commits and the rebalances of the groups as they are
	// written in the internal topic __consumer_offsets, in a stream of its own: true by
	// default on a real cluster. It needs Read on that topic; without it the captures
	// are used instead, as before. A simulated cluster has no stream unless this is
	// true, and the simulator then plays one. Read it with ReadsConsumerOffsets.
	ConsumerOffsets *bool `yaml:"consumer_offsets"`
}

// ReadsConsumerOffsets says whether the stream of __consumer_offsets is read.
func (cl Cluster) ReadsConsumerOffsets() bool {
	if cl.Collect.ConsumerOffsets != nil {
		return *cl.Collect.ConsumerOffsets
	}
	return cl.Sim == ""
}

// Retention is how long each kind of history is kept.
type Retention struct {
	// Fine keeps every offsets sample per partition, 3h by default.
	Fine time.Duration `yaml:"fine"`
	// Coarse keeps one offsets sample per partition per minute, 72h by default.
	Coarse time.Duration `yaml:"coarse"`
	// Aggregates keeps the per-topic and per-group aggregates, 360h by default.
	Aggregates time.Duration `yaml:"aggregates"`
	// Topology keeps the topology intervals, 360h by default.
	Topology time.Duration `yaml:"topology"`
	// Events keeps the journal of the events (the changes of the cluster: brokers, topics, groups, ACL, log
	// directories...) beyond Topology: 4320h (180 days) by default, never under Topology. The events that are
	// told per partition (leader_changed, isr_shrunk...) are not kept past Topology (retention.go).
	Events time.Duration `yaml:"events"`
}

// ByCertificate says whether Kafka tells the cluster's client by its certificate, with no SASL:
// the case where its principal is not its user name, and where the principal key is required.
func (c Cluster) ByCertificate() bool {
	return c.SASL.Mechanism == "" && c.Sim == "" && (c.TLS.CertFile != "" || c.TLS.KeystoreFile != "")
}

// MessagesOpenToReaders says whether the reader role sees the contents.
func (cl Cluster) MessagesOpenToReaders() bool { return cl.Messages.Readers }

// MessagesEnabled says whether topic contents may be read on this cluster.
func (cl Cluster) MessagesEnabled() bool {
	return cl.Messages.Enabled == nil || *cl.Messages.Enabled
}
