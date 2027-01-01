// Package kafkaclient wraps franz-go for one cluster: connection options
// (SASL, TLS in PEM or PKCS12), metadata with racks, offsets, groups and
// commits, with partial errors reported per broker or per group rather than
// failing the whole call. Ported from kafkabeat and kcg.
package kafkaclient

import (
	"bytes"
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/base64"
	"encoding/pem"
	"errors"
	"fmt"
	"maps"
	"os"
	"slices"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/twmb/franz-go/pkg/kadm"
	"github.com/twmb/franz-go/pkg/kerr"
	"github.com/twmb/franz-go/pkg/kgo"
	"github.com/twmb/franz-go/pkg/kmsg"
	"github.com/twmb/franz-go/pkg/sasl/plain"
	"github.com/twmb/franz-go/pkg/sasl/scram"
	pkcs12 "software.sslmate.com/src/go-pkcs12"

	"koncierge/internal/buildinfo"
	"koncierge/internal/config"
)

// StepTimeout bounds each step of a reading that asks every broker at once
// (the groups and their members, the configurations, the log dirs, the end and
// start offsets, the commits). Such a step lasts as long as its slowest
// broker, and the client keeps asking a broker that has gone mute: it waits
// 10 s for an answer, then asks again until RetryTimeout (25 s) is spent. Two
// of those steps would fill the budget of an offsets cycle (one minute), four
// the budget of a topology cycle (two minutes), and one slow broker would cost
// the whole cycle. Past this delay the brokers that answered are kept and the
// others are told in the errors, like a broker that fails. The context of the
// step stops a request, but not the opening of a connection that the broker
// takes and never answers: heardDialer ends that one with the step too.
// Writes are not bounded by it.
const StepTimeout = 15 * time.Second

// withStep gives ctx the delay of one step.
func withStep(ctx context.Context) (context.Context, context.CancelFunc) {
	return context.WithTimeout(ctx, StepTimeout)
}

// RefreshMetadata has the client read the leaders again, in the background (franz-go keeps
// the ones it has until its metadata ages, and a request that ended on its delay does not
// tell it that its leader has changed).
func (c *Client) RefreshMetadata() { c.cl.ForceMetadataRefresh() }

// Client is a connection to one cluster.
type Client struct {
	cl    *kgo.Client
	adm   *kadm.Client
	cfg   config.Cluster
	meter *meter
	known brokerIDs
	// readOpts are added to the options of the clients that the reads open for themselves
	// (scans, tails); only the tests set them, to make a connection fail.
	readOpts []kgo.Opt
	// quorumWait is the delay of the request for the quorum when it is not quorumStep (tests).
	quorumWait time.Duration
	// newestOK is the instant (ns) of the last ApiVersions that said every broker knows ListOffsets v7; 0: not known.
	newestOK atomic.Int64
	// leftDenied holds the partitions whose last NothingLeft was refused for lack of the right to read (read.go).
	leftDenied sync.Map
}

// Options builds the franz-go options from the cluster configuration.
func Options(cfg config.Cluster) ([]kgo.Opt, error) { return options(cfg, heardTimeout) }

// options is Options with the wait of a connection for the handshake of a broker.
func options(cfg config.Cluster, heard time.Duration) ([]kgo.Opt, error) {
	opts := []kgo.Opt{
		kgo.SeedBrokers(cfg.Bootstrap...),
		kgo.ClientID(cfg.ClientID),
		// Koncierge says who it is to the brokers (KIP-511: they keep the name and version of the client software, which an operator
		// reads in their metrics): "koncierge" and its version, cleaned of what the protocol does not allow.
		kgo.SoftwareNameAndVersion("koncierge", softwareVersion(buildinfo.Version)),
		kgo.RequestTimeoutOverhead(10 * time.Second),
		// an unreachable cluster must fail fast: the next cycle retries and
		// the cluster health carries the error. Past the read timeout all the
		// same, or a broker that went mute is never asked of another one.
		kgo.RetryTimeout(25 * time.Second),
	}
	if cfg.TLS.Enabled {
		tc, err := TLSConfig(cfg.TLS)
		if err != nil {
			return nil, err
		}
		// not kgo.DialTLSConfig, which franz-go refuses next to a dialer
		opts = append(opts, kgo.Dialer(heardDialerSeen(heard, tc, seenFor(cfg.ID))))
	} else {
		opts = append(opts, kgo.Dialer(heardDialer(heard)))
	}
	switch strings.ToUpper(cfg.SASL.Mechanism) {
	case "":
	case "PLAIN":
		opts = append(opts, kgo.SASL(plain.Auth{User: cfg.SASL.Username, Pass: cfg.SASL.Password}.AsMechanism()))
	case "SCRAM-SHA-256":
		opts = append(opts, kgo.SASL(scram.Auth{User: cfg.SASL.Username, Pass: cfg.SASL.Password}.AsSha256Mechanism()))
	case "SCRAM-SHA-512":
		opts = append(opts, kgo.SASL(scram.Auth{User: cfg.SASL.Username, Pass: cfg.SASL.Password}.AsSha512Mechanism()))
	default:
		return nil, fmt.Errorf("unsupported SASL mechanism: %q", cfg.SASL.Mechanism)
	}
	return opts, nil
}

// New opens the connection; nothing is sent until the first request.
func New(cfg config.Cluster) (*Client, error) {
	opts, err := Options(cfg)
	if err != nil {
		return nil, err
	}
	m := &meter{brokers: map[int32]*BrokerLoad{}}
	cl, err := kgo.NewClient(append(opts, kgo.WithHooks(m))...)
	if err != nil {
		return nil, err
	}
	return &Client{cl: cl, adm: kadm.NewClient(cl), cfg: cfg, meter: m}, nil
}

// TLSConfig builds the transport from PEM files or PKCS12 stores. The file of authorities is read
// again when it changes (see CAReloader): the handshakes of the dialer and the probes judge the servers
// by the authorities of the moment, and tc.RootCAs is the pool of the start.
func TLSConfig(t config.TLS) (*tls.Config, error) {
	tc := &tls.Config{MinVersion: tls.VersionTLS12}
	var ca *CAReloader
	if t.CAFile != "" || t.TruststoreFile != "" {
		file := t.CAFile
		if file == "" {
			file = t.TruststoreFile
		}
		var err error
		ca, err = NewCAReloader("kafka authorities", file, func() (*x509.CertPool, error) { return readAuthorities(file, t.TruststorePassword) })
		if err != nil {
			return nil, err
		}
		tc.RootCAs = ca.Current()
		watchAuthorities(tc, ca)
	}
	var rl *CertReloader
	var err error
	switch {
	case t.CertFile != "":
		rl, err = NewCertReloader("kafka client certificate", []string{t.CertFile, t.KeyFile}, func() (tls.Certificate, error) {
			return tls.LoadX509KeyPair(t.CertFile, t.KeyFile)
		})
	case t.KeystoreFile != "":
		rl, err = NewCertReloader("kafka client keystore", []string{t.KeystoreFile}, func() (tls.Certificate, error) {
			data, err := os.ReadFile(t.KeystoreFile)
			if err != nil {
				return tls.Certificate{}, err
			}
			return keyPair(t.KeystoreFile, data, t.KeystorePassword)
		})
	}
	if err != nil {
		return nil, err
	}
	if rl != nil {
		// not tc.Certificates: the files are read again when they change
		tc.GetClientCertificate = rl.GetClientCertificate
	}
	if t.SkipHostnameVerify {
		// the chain is still verified, the host name is not (Kafka's empty
		// ssl.endpoint.identification.algorithm)
		tc.InsecureSkipVerify = true
		tc.VerifyConnection = func(cs tls.ConnectionState) error {
			var roots *x509.CertPool
			if ca != nil {
				roots = ca.Current() // the pool that the handshake took, or a newer one
			}
			_, err := VerifyChain(roots, cs)
			return err
		}
	}
	return tc, nil
}

// readAuthorities reads a file of authorities: PEM, or a PKCS12 truststore. A file that holds none is an error.
func readAuthorities(file, password string) (*x509.CertPool, error) {
	pool := x509.NewCertPool()
	data, err := os.ReadFile(file)
	if err != nil {
		return nil, err
	}
	if isPEM(data) {
		if !pool.AppendCertsFromPEM(data) {
			return nil, fmt.Errorf("%s: no readable CA certificate", file)
		}
		return pool, nil
	}
	certs, err := pkcs12.DecodeTrustStore(data, password)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", file, err)
	}
	if len(certs) == 0 {
		return nil, fmt.Errorf("%s: no readable CA certificate", file)
	}
	for _, c := range certs {
		pool.AddCert(c)
	}
	return pool, nil
}

func isPEM(data []byte) bool { return bytes.Contains(data, []byte("-----BEGIN")) }

// keyPair reads a PEM file holding the key and its chain, or a PKCS12 store.
func keyPair(file string, data []byte, password string) (tls.Certificate, error) {
	if !isPEM(data) {
		if bytes.HasPrefix(data, []byte{0xFE, 0xED, 0xFE, 0xED}) {
			return tls.Certificate{}, fmt.Errorf("%s: JKS is not supported, convert it to PKCS12 or PEM (keytool -importkeystore -deststoretype PKCS12)", file)
		}
		key, cert, cas, err := pkcs12.DecodeChain(data, password)
		if err != nil {
			return tls.Certificate{}, fmt.Errorf("%s: %w", file, err)
		}
		c := tls.Certificate{PrivateKey: key, Leaf: cert, Certificate: [][]byte{cert.Raw}}
		for _, ca := range cas {
			c.Certificate = append(c.Certificate, ca.Raw)
		}
		return c, nil
	}
	for rest := data; ; {
		var b *pem.Block
		b, rest = pem.Decode(rest)
		if b == nil {
			break
		}
		if b.Type == "ENCRYPTED PRIVATE KEY" || b.Headers["Proc-Type"] != "" {
			return tls.Certificate{}, fmt.Errorf("%s: encrypted PEM keys are not supported, use an unencrypted key or PKCS12", file)
		}
	}
	cert, err := tls.X509KeyPair(data, data)
	if err != nil {
		return tls.Certificate{}, fmt.Errorf("%s: %w", file, err)
	}
	return cert, nil
}

// Close closes the connection.
func (c *Client) Close() { c.cl.Close() }

// PartitionMeta describes a partition.
type PartitionMeta struct {
	ID              int32
	Leader          int32
	LeaderEpoch     int32
	Replicas        []int32
	ISR             []int32
	OfflineReplicas []int32
}

// TopicMeta describes a topic; ID is the Kafka topic ID in base64, as
// kafka-topics --describe prints it.
type TopicMeta struct {
	ID         string
	Internal   bool
	Partitions []PartitionMeta
	Err        error
}

// BrokerMeta describes a broker; Rack is empty when the broker has none.
type BrokerMeta struct {
	ID   int32
	Host string
	Port int32
	Rack string
}

// Metadata is the cluster inventory.
type Metadata struct {
	ClusterID string
	Brokers   []BrokerMeta
	Topics    map[string]TopicMeta
	// answeredBy is the broker that gave this answer, answered says it is known by its ID (it is not when a
	// seed answered).
	answeredBy int32
	answered   bool
}

// AnsweredBy gives the broker that answered the request for this metadata, ok false when it is not known by
// its ID (a seed answered): a second opinion is then asked of any broker.
func (m Metadata) AnsweredBy() (id int32, ok bool) { return m.answeredBy, m.answered }

// Metadata reads the whole inventory: brokers with racks and every topic
// with its partitions. It asks a broker each time: kadm would
// answer from a cache of 5 s, which ignores a topic just created and keeps one
// just deleted, under a preview that must start from the cluster as it is.
func (c *Client) Metadata(ctx context.Context) (Metadata, error) {
	md, _, err := c.metadata(ctx)
	return md, err
}

// ClusterID reads the id of the cluster alone: the metadata of no topic, a request that a broker answers
// from what it holds, whatever the number of topics. A cluster that gives none gives "".
func (c *Client) ClusterID(ctx context.Context) (string, error) {
	req := kmsg.NewPtrMetadataRequest()
	req.Topics = []kmsg.MetadataRequestTopic{} // none: not null, which asks for all of them
	kresp, _, err := c.askFrom(ctx, req, true, noBroker)
	if err != nil {
		return "", err
	}
	if id := kresp.(*kmsg.MetadataResponse).ClusterID; id != nil {
		return *id, nil
	}
	return "", nil
}

// seedBudget bounds the reading of the id at the seed addresses (SeedClusterIDs), whatever the number of seeds, which are
// asked together: a seed that answers does so in milliseconds, one that takes the connection and says nothing costs this much
// to the topology cycle that asks, once.
const seedBudget = 5 * time.Second

// SeedClusterIDs reads the id of the cluster at each seed address of the configuration, the address as the YAML gives it
// (a balancer, a DNS name), by the request of ClusterID. The client does not ask the seeds once it knows its brokers by
// their ID, and an address that moves to another cluster while the first one lives goes unseen by it: this asks the
// addresses themselves, on connections of its own, opened for the reading and closed after it (a connection kept open stays
// with the cluster it was opened to, whatever the address says later). The ids that answered are given, distinct, in order,
// and none of them empty. A seed that does not answer within seedBudget, or answers an error or no id, says nothing; no
// answer at all gives an empty list and no error: an address in default is not a reason to stop what the other readings do.
func (c *Client) SeedClusterIDs(ctx context.Context) []string {
	opts, err := options(c.cfg, heardTimeout)
	if err != nil {
		return nil
	}
	cl, err := kgo.NewClient(opts...)
	if err != nil {
		return nil
	}
	defer cl.Close()
	rctx, cancel := context.WithTimeout(ctx, seedBudget)
	defer cancel()
	seeds := cl.SeedBrokers()
	got := make([]string, len(seeds))
	var wg sync.WaitGroup
	for i, b := range seeds {
		wg.Add(1)
		go func() {
			defer wg.Done()
			req := kmsg.NewPtrMetadataRequest()
			req.Topics = []kmsg.MetadataRequestTopic{}
			resp, err := b.Request(rctx, req)
			if err != nil {
				return
			}
			if id := resp.(*kmsg.MetadataResponse).ClusterID; id != nil {
				got[i] = *id
			}
		}()
	}
	wg.Wait()
	slices.Sort(got)
	return slices.Compact(slices.DeleteFunc(got, func(id string) bool { return id == "" }))
}

// metadata is Metadata that says which broker answered (noBroker when it is not known by its ID).
func (c *Client) metadata(ctx context.Context) (Metadata, int32, error) {
	kresp, from, err := c.askFrom(ctx, kmsg.NewPtrMetadataRequest(), true, noBroker)
	if err != nil {
		return Metadata{}, noBroker, err
	}
	resp := kresp.(*kmsg.MetadataResponse)
	out := Metadata{answeredBy: from, answered: from != noBroker}
	if resp.ClusterID != nil {
		out.ClusterID = *resp.ClusterID
	}
	for _, b := range resp.Brokers {
		bm := BrokerMeta{ID: b.NodeID, Host: b.Host, Port: b.Port}
		if b.Rack != nil {
			bm.Rack = *b.Rack
		}
		out.Brokers = append(out.Brokers, bm)
	}
	sort.Slice(out.Brokers, func(i, j int) bool { return out.Brokers[i].ID < out.Brokers[j].ID })
	// In a cycle the answer comes from a broker asked by ID, which franz-go does not
	// read for its own list of addresses: a broker added, gone or moved has it
	// refresh that list, in the background.
	if c.known.set(slices.Clone(out.Brokers)) && muteOf(ctx) != nil {
		c.cl.ForceMetadataRefresh()
	}
	out.Topics = topicMetas(resp)
	return out, from, nil
}

// topicMetas reads the topics of an answer of metadata, partitions sorted by ID.
func topicMetas(resp *kmsg.MetadataResponse) map[string]TopicMeta {
	topics := make(map[string]TopicMeta, len(resp.Topics))
	for _, t := range resp.Topics {
		if t.Topic == nil {
			continue
		}
		tm := TopicMeta{ID: TopicIDString(t.TopicID), Internal: t.IsInternal, Err: kerr.ErrorForCode(t.ErrorCode)}
		for _, p := range t.Partitions {
			tm.Partitions = append(tm.Partitions, PartitionMeta{ID: p.Partition, Leader: p.Leader, LeaderEpoch: p.LeaderEpoch, Replicas: p.Replicas, ISR: p.ISR, OfflineReplicas: p.OfflineReplicas})
		}
		sort.Slice(tm.Partitions, func(i, j int) bool { return tm.Partitions[i].ID < tm.Partitions[j].ID })
		topics[*t.Topic] = tm
	}
	return topics
}

// Refused lists, among the given topics, those the cluster refuses to describe:
// asked by name, it tells a topic out of reach from a topic gone, which the
// list of all the topics does not.
func (c *Client) Refused(ctx context.Context, topics []string) ([]string, error) {
	req := kmsg.NewPtrMetadataRequest()
	for _, name := range topics {
		t := kmsg.NewMetadataRequestTopic()
		t.Topic = kmsg.StringPtr(name)
		req.Topics = append(req.Topics, t)
	}
	kresp, err := c.ask(ctx, req, false)
	if err != nil {
		return nil, err
	}
	resp := kresp.(*kmsg.MetadataResponse)
	var out []string
	for _, t := range resp.Topics {
		if t.Topic != nil && t.ErrorCode == kerr.TopicAuthorizationFailed.Code {
			out = append(out, *t.Topic)
		}
	}
	return out, nil
}

// TopicIDString encodes a topic ID the way Kafka prints it.
func TopicIDString(id [16]byte) string {
	if id == [16]byte{} {
		return ""
	}
	return base64.RawURLEncoding.EncodeToString(id[:])
}

// Offsets: topic -> partition -> offset.
type Offsets map[string]map[int32]int64

func (o Offsets) set(topic string, partition int32, offset int64) {
	m := o[topic]
	if m == nil {
		m = make(map[int32]int64)
		o[topic] = m
	}
	m[partition] = offset
}

// Get returns the offset of a partition.
func (o Offsets) Get(topic string, partition int32) (int64, bool) {
	v, ok := o[topic][partition]
	return v, ok
}

// EndOffsets returns the end offsets (LEO) of the given topics, or of all
// topics when none is given, one request per broker (in a cycle, the partitions
// whose broker is not their leader any more are asked once more). Partial errors
// (partition or broker) come back apart; err is set only if nothing could
// be read.
func (c *Client) EndOffsets(ctx context.Context, topics []string) (Offsets, []error, error) {
	if muteOf(ctx) != nil {
		return c.offsetsAtLeaders(ctx, topics, -1)
	}
	ctx, cancel := withStep(ctx)
	defer cancel()
	lo, err := c.adm.ListEndOffsets(ctx, topics...)
	return listed(lo, err)
}

// CommittedOffsets returns the last stable offsets: the end that a consumer in
// read_committed reaches, before the first transaction still open. It is the end
// offset when there is none.
func (c *Client) CommittedOffsets(ctx context.Context, topics []string) (Offsets, []error, error) {
	ctx, cancel := withStep(ctx)
	defer cancel()
	lo, err := c.adm.ListCommittedOffsets(ctx, topics...)
	return listed(lo, err)
}

// StartOffsets returns the start offsets (oldest message).
func (c *Client) StartOffsets(ctx context.Context, topics []string) (Offsets, []error, error) {
	if muteOf(ctx) != nil {
		return c.offsetsAtLeaders(ctx, topics, -2)
	}
	ctx, cancel := withStep(ctx)
	defer cancel()
	lo, err := c.adm.ListStartOffsets(ctx, topics...)
	return listed(lo, err)
}

func listed(lo kadm.ListedOffsets, err error) (Offsets, []error, error) {
	var partial []error
	if err != nil {
		var se *kadm.ShardErrors
		if !errors.As(err, &se) || se.AllFailed {
			return nil, nil, err
		}
		for _, e := range se.Errs {
			partial = append(partial, fmt.Errorf("broker %d: %w", e.Broker.NodeID, e.Err))
		}
	}
	out := make(Offsets, len(lo))
	lo.Each(func(l kadm.ListedOffset) {
		if l.Err != nil {
			if l.Partition >= 0 {
				partial = append(partial, fmt.Errorf("%s/%d: %w", l.Topic, l.Partition, l.Err))
			}
			return
		}
		out.set(l.Topic, l.Partition, l.Offset)
	})
	return out, partial, nil
}

// Group summarizes a listed group. Type comes from ListGroups v5 (Kafka
// 3.8+): classic, consumer (KIP-848), share or streams; empty before.
type Group struct {
	State       string
	Coordinator int32
	Type        string
}

// ListGroups lists every group with its state (Empty, Stable, Dead...) and
// its type, which kadm drops: one raw request per broker. Failed brokers
// come back apart (their groups are missing); err is set only if all failed.
func (c *Client) ListGroups(ctx context.Context) (map[string]Group, []error, error) {
	var (
		shards []kgo.ResponseShard
		errs   []error // the brokers set aside come first
		aside  int     // how many
	)
	if live, off, ok := c.roster(ctx); ok {
		shards = c.atBrokers(ctx, live, func(int32) kmsg.Request { return kmsg.NewPtrListGroupsRequest() })
		errs, aside = asideErrs(off), len(off)
	} else {
		sctx, cancel := withStep(ctx)
		defer cancel()
		shards = c.cl.RequestSharded(sctx, kmsg.NewPtrListGroupsRequest())
	}
	if len(shards) == 0 {
		return nil, nil, errors.New("no reachable broker")
	}
	out := make(map[string]Group)
	for _, sh := range shards {
		if sh.Err != nil {
			errs = append(errs, fmt.Errorf("broker %d: %w", sh.Meta.NodeID, sh.Err))
			continue
		}
		resp, ok := sh.Resp.(*kmsg.ListGroupsResponse)
		if !ok {
			continue
		}
		if err := kerr.ErrorForCode(resp.ErrorCode); err != nil {
			errs = append(errs, fmt.Errorf("broker %d: %w", sh.Meta.NodeID, err))
			continue
		}
		for _, g := range resp.Groups {
			out[g.Group] = Group{State: g.GroupState, Coordinator: sh.Meta.NodeID, Type: g.GroupType}
		}
	}
	if len(errs) > 0 && len(errs) == len(shards)+aside {
		return nil, nil, errors.Join(errs...)
	}
	return out, errs, nil
}

// Member is a member of a classic group. Assigned (topic -> partitions) is
// only known for the consumer protocol, Rack only when the client declares one
// (subscription metadata v3, KIP-881, or the RackID of KIP-848).
type Member struct {
	ID         string
	InstanceID string
	ClientID   string
	ClientHost string
	Rack       string
	Assigned   map[string][]int32
	// Epoch is the member epoch of a member of a group of the consumer or share protocol (Kafka 4.x);
	// 0 for the others, which have none. A member whose epoch is below the epoch of its group has not
	// yet taken the changes of the group.
	Epoch int32
	// Target is what the group has decided the member should hold (topic -> partitions), HasTarget that
	// the coordinator said it: false for a group that says no target (classic, share). A member that has to
	// give up everything has HasTarget with an empty Target, not no target.
	Target    map[string][]int32
	HasTarget bool
	// Worker is what a member of a group of Connect workers says of itself (protocol type connect); nil for any other group.
	Worker *ConnectWorker
}

// GroupView describes a group's members, as DescribeGroups reports them;
// assignments are only reliable in the Stable state.
type GroupView struct {
	ProtocolType string
	Protocol     string
	State        string
	Coordinator  int32
	Members      []Member
	// Epoch is the group epoch of a group of the consumer protocol (KIP-848), which rises at each
	// change of its members or of its subscriptions; 0 for the others, which have no such epoch.
	Epoch int32
	// AssignmentEpoch is the epoch of the target assignment the coordinator has computed, the one the
	// members converge to; it stays under Epoch until the target is computed again. 0 when not given.
	AssignmentEpoch int32
}

// Members describes the given groups (DescribeGroups, one request per
// coordinator), by a raw request: kadm gives up on the whole answer at the
// first group refused, and a principal may see every group and describe some.
// Groups in error come back in the map of errors, one gone since its listing
// nowhere; err may come with a partial result (failed coordinators). franz-go
// looks for the coordinators on any broker, a silent one included: a cycle
// that knows them asks MembersAt.
func (c *Client) Members(ctx context.Context, groups []string) (map[string]GroupView, map[string]error, error) {
	if len(groups) == 0 {
		return map[string]GroupView{}, nil, nil
	}
	req := kmsg.NewPtrDescribeGroupsRequest()
	req.Groups = groups
	sctx, cancel := withStep(ctx)
	defer cancel()
	shards := c.cl.RequestSharded(sctx, req)
	setAsideShards(ctx, shards)
	return classicViews(shards)
}

// MembersAt is Members for groups whose coordinators are known (ListGroups gave them). In a cycle, each coordinator is
// asked directly, as the members of the share groups are: one that the cycle has set aside is not asked (it would cost the
// delay of a step, every cycle, as long as the failure lasts), and its groups come back in the map of errors with the cause
// ErrAside. Outside a cycle it is Members.
func (c *Client) MembersAt(ctx context.Context, groups map[string]int32) (map[string]GroupView, map[string]error, error) {
	return c.describeAt(ctx, groups, c.Members, classicViews, func(groups []string) kmsg.Request {
		req := kmsg.NewPtrDescribeGroupsRequest()
		req.Groups = groups
		return req
	})
}

// describeAt is MembersAt and ConsumerMembersAt: outside asks the groups outside a cycle, mk builds the request for the
// groups of a coordinator, and views reads the shards that answer.
func (c *Client) describeAt(ctx context.Context, groups map[string]int32,
	outside func(context.Context, []string) (map[string]GroupView, map[string]error, error),
	views func([]kgo.ResponseShard) (map[string]GroupView, map[string]error, error),
	mk func(groups []string) kmsg.Request,
) (map[string]GroupView, map[string]error, error) {
	s := muteOf(ctx)
	if s == nil {
		return outside(ctx, slices.Sorted(maps.Keys(groups)))
	}
	if len(groups) == 0 {
		return map[string]GroupView{}, nil, nil
	}
	ids, by := byCoordinator(groups)
	skipped := map[string]error{}
	live := ids[:0:0]
	for _, id := range ids {
		if s.muted(id) {
			refuseGroups(skipped, by[id], fmt.Errorf("broker %d: %w", id, ErrAside))
		} else {
			live = append(live, id)
		}
	}
	var (
		out  map[string]GroupView
		errs map[string]error
		lost error
	)
	if len(live) > 0 {
		out, errs, lost = views(c.atBrokers(ctx, live, func(id int32) kmsg.Request { return mk(by[id]) }))
	}
	if out == nil && lost == nil {
		out = map[string]GroupView{}
	}
	if errs == nil {
		errs = map[string]error{}
	}
	maps.Copy(errs, skipped)
	return out, errs, lost
}

// classicViews reads the answers of DescribeGroups, one shard per coordinator.
func classicViews(shards []kgo.ResponseShard) (map[string]GroupView, map[string]error, error) {
	out := make(map[string]GroupView)
	errs := map[string]error{}
	lost, none := lostCoordinators(shards)
	if none {
		return nil, nil, lost
	}
	for _, sh := range shards {
		if req, ok := sh.Req.(*kmsg.DescribeGroupsRequest); ok && errors.Is(sh.Err, kerr.GroupAuthorizationFailed) {
			refuseGroups(errs, req.Groups, sh.Err)
		}
		resp, ok := sh.Resp.(*kmsg.DescribeGroupsResponse)
		if sh.Err != nil || !ok {
			continue
		}
		for _, g := range resp.Groups {
			if refusedGroup(errs, g.Group, g.ErrorCode) {
				continue
			}
			v := GroupView{ProtocolType: g.ProtocolType, Protocol: g.Protocol, State: g.State, Coordinator: sh.Meta.NodeID}
			for _, m := range g.Members {
				// Kafka returns "/address" (InetAddress.toString)
				mm := Member{ID: m.MemberID, ClientID: m.ClientID, ClientHost: strings.TrimPrefix(m.ClientHost, "/")}
				if m.InstanceID != nil {
					mm.InstanceID = *m.InstanceID
				}
				if a := kmsg.NewConsumerMemberAssignment(); g.ProtocolType == "consumer" && a.ReadFrom(m.MemberAssignment) == nil {
					mm.Assigned = assignedMap(&a)
				}
				if md := kmsg.NewConsumerMemberMetadata(); g.ProtocolType == "consumer" && md.ReadFrom(m.ProtocolMetadata) == nil && md.Rack != nil {
					mm.Rack = *md.Rack
				}
				if g.ProtocolType == "connect" {
					mm.Worker = decodeConnectWorker(m.ProtocolMetadata, m.MemberAssignment)
				}
				v.Members = append(v.Members, mm)
			}
			out[g.Group] = v
		}
	}
	return out, errs, lost
}

// ConsumerMembers describes groups of the consumer protocol (KIP-848), which
// DescribeGroups does not: ConsumerGroupDescribe, one request per coordinator.
// It answers like Members, and by a raw request for the same reason.
func (c *Client) ConsumerMembers(ctx context.Context, groups []string) (map[string]GroupView, map[string]error, error) {
	if len(groups) == 0 {
		return map[string]GroupView{}, nil, nil
	}
	req := kmsg.NewPtrConsumerGroupDescribeRequest()
	req.Groups = groups
	sctx, cancel := withStep(ctx)
	defer cancel()
	shards := c.cl.RequestSharded(sctx, req)
	setAsideShards(ctx, shards)
	return consumerViews(shards)
}

// ConsumerMembersAt is ConsumerMembers as MembersAt is Members.
func (c *Client) ConsumerMembersAt(ctx context.Context, groups map[string]int32) (map[string]GroupView, map[string]error, error) {
	return c.describeAt(ctx, groups, c.ConsumerMembers, consumerViews, func(groups []string) kmsg.Request {
		req := kmsg.NewPtrConsumerGroupDescribeRequest()
		req.Groups = groups
		return req
	})
}

// consumerViews reads the answers of ConsumerGroupDescribe, one shard per coordinator.
func consumerViews(shards []kgo.ResponseShard) (map[string]GroupView, map[string]error, error) {
	out := make(map[string]GroupView)
	errs := map[string]error{}
	lost, none := lostCoordinators(shards)
	if none {
		return nil, nil, lost
	}
	for _, sh := range shards {
		if req, ok := sh.Req.(*kmsg.ConsumerGroupDescribeRequest); ok && errors.Is(sh.Err, kerr.GroupAuthorizationFailed) {
			refuseGroups(errs, req.Groups, sh.Err)
		}
		resp, ok := sh.Resp.(*kmsg.ConsumerGroupDescribeResponse)
		if sh.Err != nil || !ok {
			continue
		}
		for _, g := range resp.Groups {
			if refusedGroup(errs, g.Group, g.ErrorCode) {
				continue
			}
			v := GroupView{ProtocolType: "consumer", Protocol: g.AssignorName, State: g.State, Coordinator: sh.Meta.NodeID, Epoch: g.Epoch, AssignmentEpoch: g.AssignmentEpoch}
			for _, m := range g.Members {
				mm := Member{ID: m.MemberID, ClientID: m.ClientID, ClientHost: strings.TrimPrefix(m.ClientHost, "/"), Assigned: make(map[string][]int32, len(m.Assignment.TopicPartitions))}
				if m.InstanceID != nil {
					mm.InstanceID = *m.InstanceID
				}
				if m.RackID != nil {
					mm.Rack = *m.RackID
				}
				for _, tp := range m.Assignment.TopicPartitions {
					mm.Assigned[tp.Topic] = slices.Sorted(slices.Values(tp.Partitions))
				}
				mm.Epoch, mm.HasTarget = m.MemberEpoch, true
				mm.Target = make(map[string][]int32, len(m.TargetAssignment.TopicPartitions))
				for _, tp := range m.TargetAssignment.TopicPartitions {
					mm.Target[tp.Topic] = slices.Sorted(slices.Values(tp.Partitions))
				}
				v.Members = append(v.Members, mm)
			}
			out[g.Group] = v
		}
	}
	return out, errs, lost
}

// lostCoordinators says which coordinators did not answer; none says that no
// coordinator did. A group refused is not a coordinator lost: a real Kafka
// refuses it at the search of its coordinator, which asks the same right.
func lostCoordinators(shards []kgo.ResponseShard) (lost error, none bool) {
	var failed []error
	for _, sh := range shards {
		if sh.Err != nil && !errors.Is(sh.Err, kerr.GroupAuthorizationFailed) {
			failed = append(failed, sh.Err)
		}
	}
	return errors.Join(failed...), len(failed) > 0 && len(failed) == len(shards)
}

func refuseGroups(errs map[string]error, groups []string, err error) {
	for _, group := range groups {
		errs[group] = err
	}
}

// refusedGroup notes the error of a group, if it has one.
func refusedGroup(errs map[string]error, group string, code int16) bool {
	err := kerr.ErrorForCode(code)
	if err != nil && !errors.Is(err, kerr.GroupIDNotFound) {
		errs[group] = err
	}
	return err != nil
}

func assignedMap(a *kmsg.ConsumerMemberAssignment) map[string][]int32 {
	out := make(map[string][]int32, len(a.Topics))
	for _, t := range a.Topics {
		out[t.Topic] = append(out[t.Topic], t.Partitions...)
	}
	return out
}

// Commit is a committed offset.
type Commit struct {
	Offset int64
}

// GroupCommits: group -> topic -> partition -> commit.
type GroupCommits map[string]map[string]map[int32]Commit

// Set records a commit.
func (g GroupCommits) Set(group, topic string, partition int32, c Commit) {
	t := g[group]
	if t == nil {
		t = make(map[string]map[int32]Commit)
		g[group] = t
	}
	p := t[topic]
	if p == nil {
		p = make(map[int32]Commit)
		t[topic] = p
	}
	p[partition] = c
}

// Commits reads the committed offsets of every topic for the given groups
// (OffsetFetch v8+, several groups per request, one request per
// coordinator). Errors per group come back apart; a group that does not
// exist is no error, it has no commits. In a cycle, the coordinators are asked
// of a live broker and a silent one is left out, its groups said in the errors;
// a group whose coordinator is not available, is loading or has moved is asked
// once more after a short pause, as franz-go does outside a cycle.
func (c *Client) Commits(ctx context.Context, groups []string) (GroupCommits, map[string]error, error) {
	out := make(GroupCommits, len(groups))
	groupErrs := make(map[string]error)
	if len(groups) == 0 {
		return out, groupErrs, nil
	}
	req := kmsg.NewPtrOffsetFetchRequest()
	for _, g := range groups {
		rg := kmsg.NewOffsetFetchRequestGroup()
		rg.Group = g
		req.Groups = append(req.Groups, rg)
	}
	var shards []kgo.ResponseShard
	fetched := false
	if muteOf(ctx) != nil {
		var err error
		if shards, fetched, err = c.offsetFetchAtCoordinators(ctx, groups, groupErrs); err != nil {
			return nil, groupErrs, fmt.Errorf("coordinators: %w", err)
		}
	}
	if !fetched {
		sctx, cancel := withStep(ctx)
		defer cancel()
		shards = c.cl.RequestSharded(sctx, req)
	}
	var failed int
	for _, sh := range shards {
		sent, _ := sh.Req.(*kmsg.OffsetFetchRequest)
		if sh.Err != nil {
			failed++
			if sent != nil {
				for _, g := range sent.Groups {
					groupErrs[g.Group] = sh.Err
				}
				if sent.Group != "" {
					groupErrs[sent.Group] = sh.Err
				}
			}
			continue
		}
		resp, ok := sh.Resp.(*kmsg.OffsetFetchResponse)
		if !ok {
			continue
		}
		if len(resp.Groups) > 0 {
			for _, g := range resp.Groups {
				if err := kerr.ErrorForCode(g.ErrorCode); err != nil {
					// A group that does not exist has no commits: nothing failed.
					if !errors.Is(err, kerr.GroupIDNotFound) {
						groupErrs[g.Group] = err
					}
					continue
				}
				for _, t := range g.Topics {
					for _, p := range t.Partitions {
						if err := kerr.ErrorForCode(p.ErrorCode); err != nil || p.Offset < 0 {
							continue
						}
						out.Set(g.Group, t.Topic, p.Partition, Commit{Offset: p.Offset})
					}
				}
			}
			continue
		}
		// v0-7 response: one group per request
		group := ""
		if sent != nil {
			group = sent.Group
		}
		if err := kerr.ErrorForCode(resp.ErrorCode); err != nil {
			if !errors.Is(err, kerr.GroupIDNotFound) {
				groupErrs[group] = err
			}
			continue
		}
		for _, t := range resp.Topics {
			for _, p := range t.Partitions {
				if err := kerr.ErrorForCode(p.ErrorCode); err != nil || p.Offset < 0 {
					continue
				}
				out.Set(group, t.Topic, p.Partition, Commit{Offset: p.Offset})
			}
		}
	}
	if len(shards) > 0 && failed == len(shards) {
		return nil, groupErrs, fmt.Errorf("OffsetFetch: all requests failed (%d)", failed)
	}
	return out, groupErrs, nil
}

// softwareVersion cleans a version for KIP-511, which accepts letters, digits, dots and hyphens, starting and ending with a letter or
// a digit: anything else becomes a hyphen ("v29-I1-base-7-gaa68735c-dirty" is kept, "1.2+build 3" becomes "1.2-build-3"), and an empty
// result is "unknown".
func softwareVersion(v string) string {
	var b strings.Builder
	for _, r := range v {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9', r == '.', r == '-':
			b.WriteRune(r)
		default:
			b.WriteByte('-')
		}
	}
	out := strings.Trim(b.String(), ".-")
	if out == "" {
		return "unknown"
	}
	return out
}
