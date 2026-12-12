package export

// The OTLP sink sends the frames as metrics and the events as logs, by
// OTLP/HTTP in protobuf (gzip) to <url>/v1/metrics and <url>/v1/logs. It is
// built on the generated types of go.opentelemetry.io/proto/otlp alone: no SDK,
// no gRPC. The two envelopes (ExportMetricsServiceRequest and its logs twin) are
// written as MetricsData and LogsData, which have the same single field, number
// 1, and so the same bytes on the wire; the generated package of the services
// would pull gRPC and its gateway into the binary for no more than that.
//
// Each cluster is a resource: kafka.cluster.alias (its name), kafka.cluster.id
// (the cluster.id Kafka gives it, when known), koncierge.cluster (its ID in
// Koncierge), service.name (koncierge) and service.version; an event that
// belongs to no cluster (the audit trail) carries the last two only. The scope is
// koncierge/export. A figure that is Unknown is left out. Sums are cumulative,
// start at the start of the sink and are not monotonic: they count things that
// exist now, as the receiver does. Gauges say how it stands.
//
// Names, types, units and attributes of kafkametrics are those of the
// kafkametrics receiver of the OpenTelemetry collector (its documentation.md,
// checked on 2026-11-06). The attributes are topic, partition (an integer) and
// group.
//
//	name                              type   unit          attributes
//	kafka.brokers                     sum    {brokers}     (brokers online)
//	kafka.topic.partitions            sum    {partitions}  topic
//	kafka.partition.current_offset    gauge  1             topic, partition
//	kafka.partition.oldest_offset     gauge  1             topic, partition
//	kafka.partition.replicas          sum    {replicas}    topic, partition
//	kafka.partition.replicas_in_sync  sum    {replicas}    topic, partition
//	kafka.consumer_group.lag          gauge  1             group, topic, partition
//	kafka.consumer_group.lag_sum      gauge  1             group, topic
//	kafka.consumer_group.offset       gauge  1             group, topic, partition
//	kafka.consumer_group.members      sum    {members}     group
//
// Koncierge adds what that receiver does not say, in the same kafka. namespace.
// The attribute broker is the ID of the broker (an integer), rack comes with it
// when known. A rate is in messages per second, over the period of the frame.
//
//	name                                          type   unit          attributes
//	kafka.brokers.lost                            sum    {brokers}     (named by a replica or the quorum, not answering)
//	kafka.broker.online                           gauge  1             broker, rack (0 or 1)
//	kafka.broker.disk.used                        gauge  By            broker, rack
//	kafka.broker.disk.total                       gauge  By            broker, rack
//	kafka.broker.partitions                       sum    {partitions}  broker, rack (replicas it holds)
//	kafka.broker.leaders                          sum    {partitions}  broker, rack (partitions it leads)
//	kafka.topic.size                              gauge  By            topic (all replicas, as the API)
//	kafka.topic.produce_rate                      gauge  {messages}/s  topic
//	kafka.topic.under_replicated_partitions       sum    {partitions}  topic
//	kafka.partition.size                          gauge  By            topic, partition (all replicas, as the API)
//	kafka.partition.produce_rate                  gauge  {messages}/s  topic, partition
//	kafka.partition.leader                        gauge  {broker}      topic, partition (broker ID, -1 offline)
//	kafka.consumer_group.lag_total                gauge  1             group (lag on all its partitions)
//	kafka.consumer_group.read_rate                gauge  {messages}/s  group (all its topics)
//	kafka.consumer_group.lag_seconds.lower        gauge  s             group
//	kafka.consumer_group.lag_seconds.upper        gauge  s             group (left out when open)
//	kafka.consumer_group.topic.read_rate          gauge  {messages}/s  group, topic
//	kafka.consumer_group.topic.lag_seconds.lower  gauge  s             group, topic
//	kafka.consumer_group.topic.lag_seconds.upper  gauge  s             group, topic (left out when open)
//	kafka.consumer_group.commit_before_log_start  gauge  1             group, topic (0 or 1: messages went unread)
//	kafka.problems                                sum    {problems}    severity (severe, warn, info)
//	kafka.problem.open                            gauge  1             problem.id, problem.kind, severity, subject (objects concerned)
//
// The metrics that the agents of the brokers (kafka.broker.*_rate, request_handler.idle...)
// and of the hosts (system.cpu.utilization, system.filesystem.utilization...) say are
// gauges too, listed with their units in otlp_agents.go.
//
// The delay of a group is bounded, not measured: the true one is between the
// lower and the upper figure, and beyond the lower one when the upper is left
// out. A metric never mixes levels: what a group does on a topic has its own
// names, kafka.consumer_group.topic.*.
//
// A period is cut into requests of at most 20,000 data points and about 4 MiB
// before compression, so that no request is out of proportion whatever the size
// of the cluster. Events are cut the same way.
//
// The answers: 2xx is a success, and its partial_success is counted (Counts) and
// told; 429, 502, 503 and 504 are tried again, after the Retry-After of the
// target when it gives one, as long as the context allows; any other status is a
// failure that is not tried again within the period. Only a refusal of the
// content itself is Permanent: 400 and 422 (and the records that a partial_success
// refuses, which are counted, not retried). A send of events then goes on with
// the next requests, so that one request that is refused holds back nothing but
// itself. Every other status speaks of the way to the target, not of what was
// sent, and the next period or page tries again: 401 and 403 (the credentials),
// 404, 405 and 415 (the url is not an OTLP/HTTP endpoint: a configuration error,
// rejected, visible on /metrics) and 408. A 413 (the target takes smaller requests
// than the 4 MiB these are cut to) is mended by the sink: the events are sent in
// halves, down to one record, which is refused for good if the target takes an
// empty request and not that one; a period of metrics, which comes anew each
// time, fails with it. An error holds a word and a status, never a header, a body
// or an address.

import (
	"bytes"
	"compress/gzip"
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unicode/utf8"

	cpb "go.opentelemetry.io/proto/otlp/common/v1"
	lpb "go.opentelemetry.io/proto/otlp/logs/v1"
	mpb "go.opentelemetry.io/proto/otlp/metrics/v1"
	rpb "go.opentelemetry.io/proto/otlp/resource/v1"
	"google.golang.org/protobuf/encoding/protowire"
	"google.golang.org/protobuf/proto"

	"koncierge/internal/buildinfo"
	"koncierge/internal/config"
)

const (
	// otlpScope names the scope of what Koncierge sends.
	otlpScope = "koncierge/export"
	// otlpMaxItems and otlpMaxBytes cut a period into requests: data points or
	// records, and bytes before compression (estimated, a little under the true
	// size of the encoding).
	otlpMaxItems = 20_000
	otlpMaxBytes = 4 << 20
	// otlpAttempts bounds the tries of a request, whatever the context says.
	otlpAttempts = 5
	// otlpRequestTimeout is the time for one try, at most.
	otlpRequestTimeout = 60 * time.Second
	// otlpMaxRetryAfter bounds the wait that a target asks for.
	otlpMaxRetryAfter = 2 * time.Minute
	// otlpMaxBackoff bounds the wait between two tries when the target says nothing.
	otlpMaxBackoff = 16 * time.Second
	// otlpMaxResponse is how much of an answer is read.
	otlpMaxResponse = 64 << 10
)

// OTLPCounts says what the sink has sent since it started.
type OTLPCounts struct {
	// Requests went through; Points and Records are the data points and the
	// log records they held.
	Requests int64
	Points   int64
	Records  int64
	// RejectedPoints and RejectedRecords are those that the target took in a
	// request and refused (partial_success).
	RejectedPoints  int64
	RejectedRecords int64
}

// otlpSink is the OTLP/HTTP target.
type otlpSink struct {
	metricsURL string
	logsURL    string
	// headers are sent with every request, host replaces the Host of the request.
	headers http.Header
	host    string
	client  *http.Client
	log     *slog.Logger
	// start is when the sums begin.
	start time.Time
	// backoff is the first wait between two tries, doubled at each try; wait
	// sleeps for that long, or until the context ends.
	backoff time.Duration
	wait    func(ctx context.Context, d time.Duration) error

	// names are the names and Kafka IDs of the clusters, as the frames said
	// them: an event only knows the ID of the cluster in Koncierge.
	mu    sync.Mutex
	names map[string]otlpCluster

	requests, points, records, rejectedPoints, rejectedRecords atomic.Int64
}

type otlpCluster struct{ name, kafkaID string }

var otlpGzip = sync.Pool{New: func() any {
	// The fastest level: the period is compressed every minute, on a machine
	// that is busy with the collection.
	w, _ := gzip.NewWriterLevel(io.Discard, gzip.BestSpeed)
	return w
}}

// newOTLP makes the sink of the section: the configuration is validated, its
// header files are read.
func newOTLP(cfg config.ExportOTLP, log *slog.Logger) (Sink, error) {
	u, err := url.Parse(cfg.URL)
	if err != nil || u.Host == "" {
		return nil, errors.New("export.otlp.url: not a URL")
	}
	endpoint := func(signal string) string {
		e := *u
		e.Path = strings.TrimRight(e.Path, "/") + "/v1/" + signal
		e.RawPath = ""
		return e.String()
	}
	tr := http.DefaultTransport.(*http.Transport).Clone()
	tr.ResponseHeaderTimeout = otlpRequestTimeout
	tr.MaxIdleConnsPerHost = 2
	if cfg.CAFile != "" {
		pem, err := os.ReadFile(cfg.CAFile)
		if err != nil {
			return nil, fmt.Errorf("export.otlp.ca_file: %w", err)
		}
		pool := x509.NewCertPool()
		if !pool.AppendCertsFromPEM(pem) {
			return nil, fmt.Errorf("export.otlp.ca_file %s: no readable CA certificate", cfg.CAFile)
		}
		tr.TLSClientConfig = &tls.Config{MinVersion: tls.VersionTLS12, RootCAs: pool}
	}
	if log == nil {
		log = slog.Default()
	}
	s := &otlpSink{
		metricsURL: endpoint("metrics"),
		logsURL:    endpoint("logs"),
		headers:    http.Header{},
		log:        log.With("target", "otlp"),
		start:      time.Now(),
		backoff:    time.Second,
		wait:       otlpSleep,
		names:      map[string]otlpCluster{},
		client: &http.Client{
			Transport: tr,
			// A redirect would take the headers, which may hold a secret, to
			// another place: it is an answer like any other.
			CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
		},
	}
	for name, value := range cfg.Headers {
		if strings.EqualFold(name, "Host") {
			s.host = value
			continue
		}
		s.headers.Set(name, value)
	}
	return s, nil
}

// otlpSleep waits for d, or until the context ends.
func otlpSleep(ctx context.Context, d time.Duration) error {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-t.C:
		return nil
	}
}

func (s *otlpSink) Name() string { return "otlp" }

// Counts says what the sink has sent, and what the target refused of it.
func (s *otlpSink) Counts() OTLPCounts {
	return OTLPCounts{Requests: s.requests.Load(), Points: s.points.Load(), Records: s.records.Load(),
		RejectedPoints: s.rejectedPoints.Load(), RejectedRecords: s.rejectedRecords.Load()}
}

// Counters gives Counts as the figures of the Counter interface.
func (s *otlpSink) Counters() map[string]int64 {
	c := s.Counts()
	return map[string]int64{
		"requests":         c.Requests,
		"points":           c.Points,
		"records":          c.Records,
		"rejected_points":  c.RejectedPoints,
		"rejected_records": c.RejectedRecords,
	}
}

// SendMetrics sends the frames, cut into requests; it stops at the first failure.
func (s *otlpSink) SendMetrics(ctx context.Context, frames []Frame) error {
	s.remember(frames)
	var rejected int64
	b := newOTLPMetricsBatch(uint64(s.start.UnixNano()), func(data *mpb.MetricsData, points int) error {
		n, err := s.export(ctx, "metrics", s.metricsURL, data, points)
		rejected += n
		if err == nil {
			s.points.Add(int64(points))
			s.rejectedPoints.Add(n)
		}
		return err
	})
	for i := range frames {
		b.frame(&frames[i], s.resource(frames[i].Cluster, frames[i].Name, frames[i].KafkaID))
	}
	err := b.done()
	if rejected > 0 {
		s.log.Warn("data points refused by the target", "rejected", rejected)
	}
	return err
}

// SendEvents sends the events as log records, grouped by cluster and cut into
// requests; it stops at the first failure, which leaves the events before it
// sent: the caller sends them again, the target gets them at least once. A
// request that the target refuses for good is the exception: it is not tried
// again, the requests that follow are sent, and the error that comes back says
// how many records were refused, Permanent, if nothing else failed. A target
// that takes smaller requests than these (413) gets them in halves, down to one
// record: that one is refused for good, if the target takes anything else.
func (s *otlpSink) SendEvents(ctx context.Context, events []Event) error {
	var sent otlpSent
	b := newOTLPLogsBatch(time.Now(), s.resourceOf, func(data *lpb.LogsData, records int) error {
		return s.sendRecords(ctx, data, records, &sent)
	})
	for i := range events {
		b.event(&events[i])
	}
	err := b.done()
	if sent.rejected > 0 {
		s.log.Warn("log records refused by the target", "rejected", sent.rejected)
	}
	if err == nil && sent.refusal != nil {
		sent.refusal.Refused = sent.refused
		return sent.refusal
	}
	return err
}

// otlpSent is what a send of events learned of its target besides the requests it took.
type otlpSent struct {
	rejected int64  // the records that the answers said they refused
	refusal  *Error // the first request refused for good
	refused  int    // the records of those requests
}

// sendRecords sends one request of records, in halves when the target refuses its size.
func (s *otlpSink) sendRecords(ctx context.Context, data *lpb.LogsData, records int, sent *otlpSent) error {
	n, err := s.export(ctx, "logs", s.logsURL, data, records)
	sent.rejected += n
	if err == nil {
		s.records.Add(int64(records))
		s.rejectedRecords.Add(n)
		return nil
	}
	var e *Error
	if !errors.As(err, &e) {
		return err
	}
	if e.tooLarge && records > 1 {
		left, right := halveLogs(data, records)
		if err := s.sendRecords(ctx, left, records/2, sent); err != nil {
			return err
		}
		return s.sendRecords(ctx, right, records-records/2, sent)
	}
	// One record too large for a target that takes an empty request: the target
	// works, and this record will never pass. One that takes nothing is a
	// target to mend, and nothing is given up for it.
	if e.tooLarge {
		if _, perr := s.export(ctx, "logs", s.logsURL, &lpb.LogsData{}, 0); perr != nil {
			return err
		}
		e = &Error{Kind: KindRejected, Detail: "logs: status 413 (a record larger than the target takes)", Permanent: true}
		s.rejectedRecords.Add(1)
		s.log.Warn("log record given up: larger than the target takes", "event", recordID(data))
	}
	if !e.Permanent {
		return err
	}
	if sent.refusal == nil {
		sent.refusal = e
	}
	sent.refused += records
	return nil
}

// halveLogs cuts a request of records in two, the first holding records/2 of them,
// in their order and under their resources and scopes.
func halveLogs(data *lpb.LogsData, records int) (left, right *lpb.LogsData) {
	left, right = &lpb.LogsData{}, &lpb.LogsData{}
	before := 0 // records seen
	for _, rl := range data.ResourceLogs {
		l, r := &lpb.ResourceLogs{Resource: rl.Resource, SchemaUrl: rl.SchemaUrl}, &lpb.ResourceLogs{Resource: rl.Resource, SchemaUrl: rl.SchemaUrl}
		for _, sl := range rl.ScopeLogs {
			take := min(max(records/2-before, 0), len(sl.LogRecords))
			before += len(sl.LogRecords)
			if take > 0 {
				l.ScopeLogs = append(l.ScopeLogs, &lpb.ScopeLogs{Scope: sl.Scope, SchemaUrl: sl.SchemaUrl, LogRecords: sl.LogRecords[:take]})
			}
			if take < len(sl.LogRecords) {
				r.ScopeLogs = append(r.ScopeLogs, &lpb.ScopeLogs{Scope: sl.Scope, SchemaUrl: sl.SchemaUrl, LogRecords: sl.LogRecords[take:]})
			}
		}
		if len(l.ScopeLogs) > 0 {
			left.ResourceLogs = append(left.ResourceLogs, l)
		}
		if len(r.ScopeLogs) > 0 {
			right.ResourceLogs = append(right.ResourceLogs, r)
		}
	}
	return left, right
}

// recordID is the event.id of the first record of a request.
func recordID(data *lpb.LogsData) string {
	for _, rl := range data.ResourceLogs {
		for _, sl := range rl.ScopeLogs {
			for _, rec := range sl.LogRecords {
				for _, kv := range rec.Attributes {
					if kv.Key == "event.id" {
						return kv.GetValue().GetStringValue()
					}
				}
			}
		}
	}
	return ""
}

// Check sends an empty request to both endpoints: the target is reached, the
// headers are accepted, and it takes metrics and logs.
func (s *otlpSink) Check(ctx context.Context) error {
	if _, err := s.export(ctx, "metrics", s.metricsURL, &mpb.MetricsData{}, 0); err != nil {
		return err
	}
	_, err := s.export(ctx, "logs", s.logsURL, &lpb.LogsData{}, 0)
	return err
}

// remember keeps the name and the Kafka ID of the clusters of the frames.
func (s *otlpSink) remember(frames []Frame) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for i := range frames {
		s.names[frames[i].Cluster] = otlpCluster{name: frames[i].Name, kafkaID: frames[i].KafkaID}
	}
}

// resourceOf is the resource of a cluster known by its ID, with what the last
// frame said of it.
func (s *otlpSink) resourceOf(cluster string) *rpb.Resource {
	s.mu.Lock()
	n := s.names[cluster]
	s.mu.Unlock()
	return s.resource(cluster, n.name, n.kafkaID)
}

// resource describes a cluster. Koncierge itself is always named; an event that
// belongs to no cluster (an entry of the audit trail) has no cluster attributes,
// rather than empty ones.
func (s *otlpSink) resource(cluster, name, kafkaID string) *rpb.Resource {
	if name == "" {
		name = cluster
	}
	attrs := []*cpb.KeyValue{
		otlpStr("service.name", "koncierge"),
		otlpStr("service.version", buildinfo.Version),
	}
	if cluster == "" {
		return &rpb.Resource{Attributes: attrs}
	}
	attrs = append(attrs, otlpStr("kafka.cluster.alias", name))
	if kafkaID != "" {
		attrs = append(attrs, otlpStr("kafka.cluster.id", kafkaID))
	}
	attrs = append(attrs, otlpStr("koncierge.cluster", cluster))
	return &rpb.Resource{Attributes: attrs}
}

// export sends one request: encoded, compressed, then tried as many times as
// the answers and the context allow. It gives the number of items that the
// target took and refused.
func (s *otlpSink) export(ctx context.Context, signal, endpoint string, msg proto.Message, items int) (rejected int64, err error) {
	raw, err := proto.Marshal(msg)
	if err != nil {
		return 0, &Error{Kind: KindOther, Detail: "the " + signal + " could not be encoded"}
	}
	var body bytes.Buffer
	zw := otlpGzip.Get().(*gzip.Writer)
	zw.Reset(&body)
	_, werr := zw.Write(raw)
	if cerr := zw.Close(); werr == nil {
		werr = cerr
	}
	otlpGzip.Put(zw)
	if werr != nil {
		return 0, &Error{Kind: KindOther, Detail: "the " + signal + " could not be compressed"}
	}
	for attempt := 1; ; attempt++ {
		status, retryAfter, answer, err := s.try(ctx, endpoint, body.Bytes())
		if err != nil {
			return 0, err
		}
		switch {
		case status >= 200 && status < 300:
			s.requests.Add(1)
			return otlpRejected(answer), nil
		case status == http.StatusTooManyRequests, status == http.StatusBadGateway,
			status == http.StatusServiceUnavailable, status == http.StatusGatewayTimeout:
			wait := retryAfter
			if wait <= 0 {
				wait = min(s.backoff<<(attempt-1), otlpMaxBackoff)
			}
			failed := &Error{Kind: KindUnavailable, Detail: fmt.Sprintf("%s: status %d", signal, status)}
			if dl, ok := ctx.Deadline(); attempt == otlpAttempts || (ok && time.Until(dl) <= wait) {
				return 0, failed
			}
			if s.wait(ctx, wait) != nil {
				return 0, failed
			}
		case status == http.StatusUnauthorized, status == http.StatusForbidden:
			return 0, &Error{Kind: KindUnauthorized, Detail: fmt.Sprintf("%s: status %d", signal, status)}
		default:
			// Only a request whose content the target refuses would be refused again.
			// A wrong url (404, 405, 415) or a size limit (413) is mended in the
			// configuration of the target, and nothing may be dropped meanwhile.
			detail := fmt.Sprintf("%s: status %d", signal, status)
			switch status {
			case http.StatusNotFound, http.StatusMethodNotAllowed, http.StatusUnsupportedMediaType:
				detail += " (not an OTLP/HTTP endpoint: check export.otlp.url)"
			case http.StatusRequestEntityTooLarge:
				detail += " (the target takes smaller requests than these)"
			}
			permanent := status == http.StatusBadRequest || status == http.StatusUnprocessableEntity
			return 0, &Error{Kind: KindRejected, Detail: detail, Permanent: permanent, tooLarge: status == http.StatusRequestEntityTooLarge}
		}
	}
}

// try posts the body once. A failure of the network gives its kind only: the
// text of the error names the address.
func (s *otlpSink) try(ctx context.Context, endpoint string, body []byte) (status int, retryAfter time.Duration, answer []byte, err error) {
	ctx, cancel := context.WithTimeout(ctx, otlpRequestTimeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(body))
	if err != nil {
		return 0, 0, nil, &Error{Kind: KindOther, Detail: "the request could not be made"}
	}
	req.Header = s.headers.Clone()
	req.Header.Set("Content-Type", "application/x-protobuf")
	req.Header.Set("Content-Encoding", "gzip")
	if s.host != "" {
		req.Host = s.host
	}
	res, err := s.client.Do(req)
	if err != nil {
		return 0, 0, nil, &Error{Kind: KindOf(err)}
	}
	defer res.Body.Close()
	answer, _ = io.ReadAll(io.LimitReader(res.Body, otlpMaxResponse))
	return res.StatusCode, otlpRetryAfter(res.Header.Get("Retry-After"), time.Now()), answer, nil
}

// otlpRetryAfter reads a Retry-After, in seconds or as a date; 0 when absent or
// not understood.
func otlpRetryAfter(v string, now time.Time) time.Duration {
	v = strings.TrimSpace(v)
	if v == "" {
		return 0
	}
	var d time.Duration
	if secs, err := strconv.Atoi(v); err == nil {
		d = time.Duration(secs) * time.Second
	} else if t, err := http.ParseTime(v); err == nil {
		d = t.Sub(now)
	}
	return min(max(d, 0), otlpMaxRetryAfter)
}

// otlpRejected reads the number of items that an answer says it refused: the
// partial_success of an Export*ServiceResponse is its field 1, and rejected_*
// the field 1 of that. 0 when there is none, or when the answer is not protobuf.
func otlpRejected(answer []byte) (rejected int64) {
	otlpEachField(answer, func(num protowire.Number, _ uint64, value []byte) {
		if num == 1 && value != nil {
			otlpEachField(value, func(num protowire.Number, n uint64, _ []byte) {
				if num == 1 {
					rejected = int64(n)
				}
			})
		}
	})
	return rejected
}

// otlpEachField calls f with the varint fields (value nil) and the length-delimited
// ones of a message, and ignores the others. It stops at the first field it
// cannot read.
func otlpEachField(b []byte, f func(num protowire.Number, varint uint64, value []byte)) {
	for len(b) > 0 {
		num, typ, n := protowire.ConsumeTag(b)
		if n < 0 {
			return
		}
		b = b[n:]
		switch typ {
		case protowire.VarintType:
			v, n := protowire.ConsumeVarint(b)
			if n < 0 {
				return
			}
			f(num, v, nil)
			b = b[n:]
		case protowire.BytesType:
			v, n := protowire.ConsumeBytes(b)
			if n < 0 {
				return
			}
			f(num, 0, v)
			b = b[n:]
		default:
			n := protowire.ConsumeFieldValue(num, typ, b)
			if n < 0 {
				return
			}
			b = b[n:]
		}
	}
}

// otlpUTF8 repairs what is not UTF-8: protobuf refuses it, and a group ID or a
// message that Kafka lets through would hold back the whole request.
func otlpUTF8(s string) string {
	if utf8.ValidString(s) {
		return s
	}
	return strings.ToValidUTF8(s, string(utf8.RuneError))
}

// otlpValue is a string value.
func otlpValue(s string) *cpb.AnyValue {
	return &cpb.AnyValue{Value: &cpb.AnyValue_StringValue{StringValue: otlpUTF8(s)}}
}

// otlpStr is a string attribute.
func otlpStr(key, value string) *cpb.KeyValue {
	return &cpb.KeyValue{Key: otlpUTF8(key), Value: otlpValue(value)}
}

// otlpInt is an integer attribute.
func otlpInt(key string, value int64) *cpb.KeyValue {
	return &cpb.KeyValue{Key: key, Value: &cpb.AnyValue{Value: &cpb.AnyValue_IntValue{IntValue: value}}}
}

// otlpAttrsSize estimates the bytes that attributes take in an encoding.
func otlpAttrsSize(attrs []*cpb.KeyValue) int {
	n := 0
	for _, a := range attrs {
		n += len(a.Key) + 8
		if s, ok := a.Value.Value.(*cpb.AnyValue_StringValue); ok {
			n += len(s.StringValue)
		} else {
			n += 8
		}
	}
	return n
}
