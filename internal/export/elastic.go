package export

import (
	"bytes"
	"compress/gzip"
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"

	"koncierge/internal/config"
	"koncierge/internal/netsafe"
)

// esKindVersion is the kind of the errors of the Elastic sink that no other
// sink has, in addition to those of errors.go (unauthorized for 401 and 403,
// rejected for a request or documents that are refused, unavailable when every
// node answers 502, 503 or 504, or a 403 says that the index is blocked for
// writing): Elasticsearch is too old.
const esKindVersion = "version"

const (
	esDefaultPrefix = "koncierge"
	esDefaultBulk   = 2000
	// esRetries bounds the times a document that Elasticsearch could not take
	// now (429, 5xx) is offered again, after esRetryWait and each time twice as
	// long, as long as the send has time.
	esRetries   = 3
	esRetryWait = 500 * time.Millisecond
	// esTimeout bounds one request, whatever the time that is left to the send.
	esTimeout = 30 * time.Second
	// esMaxAnswer bounds what is read of an answer.
	esMaxAnswer = 16 << 20
	// esBulkQuery keeps from the answer of a _bulk what the sink uses.
	esBulkQuery = "?filter_path=errors,items.*.status,items.*.error.type,items.*.error.reason"
)

// esStats counts what the Elastic sink did, since it started.
type esStats struct {
	Requests int64
	// Sent are the documents Elasticsearch took, Duplicates those it already had
	// (409: the same series at the same timestamp, or the same event again),
	// Rejected those it refused for good or could not take after the retries, and
	// Retried the times a document was offered again.
	Sent       int64
	Duplicates int64
	Rejected   int64
	Retried    int64
}

// elastic writes the frames and the events into Elasticsearch with _bulk, to the
// data streams <prefix>-metrics and <prefix>-lag (time series) and
// <prefix>-events. It has the templates, the mappings and the lifecycle policies
// put in place at the first send when the setup is on, and never changes a
// policy that exists.
type elastic struct {
	urls    []string
	auth    string // the Authorization header, empty without credentials
	prefix  string
	maxDocs int
	setup   bool
	client  *http.Client
	log     *slog.Logger
	// retryWait is the first wait before a document is offered again.
	retryWait time.Duration

	setupMu   sync.Mutex
	setupDone bool

	mu    sync.Mutex
	next  int // the node that answered last
	stats esStats
}

// newElastic makes the sink of the section. It reaches nothing: the nodes are
// tried at the first send, or by Check.
func newElastic(cfg config.ExportElastic, log *slog.Logger) (*elastic, error) {
	if len(cfg.URLs) == 0 {
		return nil, errors.New("export.elastic.urls is required")
	}
	e := &elastic{prefix: cfg.Prefix, maxDocs: cfg.BulkMaxDocs, setup: cfg.SetupEnabled(), retryWait: esRetryWait,
		log: log.With("target", "elastic")}
	if e.prefix == "" {
		e.prefix = esDefaultPrefix
	}
	if e.maxDocs <= 0 {
		e.maxDocs = esDefaultBulk
	}
	for _, u := range cfg.URLs {
		e.urls = append(e.urls, strings.TrimRight(u, "/"))
	}
	switch {
	case cfg.APIKey != "":
		key := cfg.APIKey
		if strings.Contains(key, ":") { // id:key, which Elasticsearch wants in base64
			key = base64.StdEncoding.EncodeToString([]byte(key))
		}
		e.auth = "ApiKey " + key
	case cfg.Username != "":
		e.auth = "Basic " + base64.StdEncoding.EncodeToString([]byte(cfg.Username+":"+cfg.Password))
	}
	tr := http.DefaultTransport.(*http.Transport).Clone()
	if cfg.CAFile != "" {
		pem, err := os.ReadFile(cfg.CAFile)
		if err != nil {
			return nil, fmt.Errorf("export.elastic.ca_file: %w", err)
		}
		pool := x509.NewCertPool()
		if !pool.AppendCertsFromPEM(pem) {
			return nil, fmt.Errorf("export.elastic.ca_file %s: no PEM certificate", cfg.CAFile)
		}
		tr.TLSClientConfig = &tls.Config{RootCAs: pool, MinVersion: tls.VersionTLS12}
	}
	e.client = &http.Client{Transport: tr, Timeout: esTimeout, CheckRedirect: netsafe.SameOrigin}
	return e, nil
}

func (e *elastic) Name() string { return "elastic" }

// Stats gives the counters of the sink.
func (e *elastic) Stats() esStats {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.stats
}

// Counters gives Stats as the figures of the Counter interface.
func (e *elastic) Counters() map[string]int64 {
	s := e.Stats()
	return map[string]int64{
		"bulk_requests":  s.Requests,
		"docs":           s.Sent,
		"docs_duplicate": s.Duplicates,
		"docs_rejected":  s.Rejected,
		"docs_retried":   s.Retried,
	}
}

func (e *elastic) stream(name string) string { return e.prefix + "-" + name }

// SendMetrics sends the frames, every document of which is made, sent in
// requests of at most bulk_max_docs and forgotten.
func (e *elastic) SendMetrics(ctx context.Context, frames []Frame) error {
	if err := e.ensureSetup(ctx); err != nil {
		return err
	}
	b := e.newBatch(ctx)
	for i := range frames {
		if esFrameDocs(&frames[i], b.add) != nil {
			break // nothing can be sent: the error is told by finish
		}
	}
	err := b.finish()
	if Permanent(err) {
		// Some documents were refused one by one, for good, and Elasticsearch took
		// the others. Offering the period again would change nothing and send it all
		// again each time: it went through. The refusals are counted (Stats) and told
		// once, by their first reason.
		e.log.Warn("documents refused by Elasticsearch for good", "refused", b.refused, "first", b.first)
		return nil
	}
	return err
}

// SendEvents sends the events, each with its own _id: the event that was sent
// before meets a 409, which is not an error.
func (e *elastic) SendEvents(ctx context.Context, events []Event) error {
	if err := e.ensureSetup(ctx); err != nil {
		return err
	}
	b := e.newBatch(ctx)
	for i := range events {
		id, doc := esEventDoc(&events[i])
		if b.add(esStreamEvents, id, doc) != nil {
			break
		}
	}
	return b.finish()
}

// Check reaches the nodes and authenticates, without sending any figure.
func (e *elastic) Check(ctx context.Context) error {
	status, body, err := e.call(ctx, http.MethodGet, "/", "", nil, false)
	if err != nil {
		return err
	}
	if failure := esFailure(status, body); failure != nil {
		return failure
	}
	var info struct {
		Version struct {
			Number string `json:"number"`
		} `json:"version"`
	}
	if json.Unmarshal(body, &info) != nil || info.Version.Number == "" {
		return &Error{Kind: KindRejected, Detail: "the answer is not that of Elasticsearch"}
	}
	if major, _, _ := strings.Cut(info.Version.Number, "."); major != "" {
		if n, err := strconv.Atoi(major); err == nil && n < 8 {
			return &Error{Kind: esKindVersion, Detail: "Elasticsearch " + info.Version.Number + ": version 8 or later is required (time series data streams)"}
		}
	}
	return nil
}

// ---- requests ----

// call sends a request to the nodes in turn, from the one that answered last. A
// node that does not answer, or answers 502, 503 or 504, hands over to the next;
// any other answer, an error of Elasticsearch included, is given back. When no
// node answered, the error says why in a word and holds no URL.
func (e *elastic) call(ctx context.Context, method, path, contentType string, body []byte, gzipped bool) (int, []byte, error) {
	e.mu.Lock()
	start := e.next
	e.mu.Unlock()
	kind, refused := KindOther, ""
	for i := range e.urls {
		idx := (start + i) % len(e.urls)
		req, err := http.NewRequestWithContext(ctx, method, e.urls[idx]+path, bytes.NewReader(body))
		if err != nil {
			return 0, nil, &Error{Kind: KindOther, Detail: "the request could not be made"}
		}
		if contentType != "" {
			req.Header.Set("Content-Type", contentType)
		}
		if gzipped {
			req.Header.Set("Content-Encoding", "gzip")
		}
		if e.auth != "" {
			req.Header.Set("Authorization", e.auth)
		}
		resp, err := e.client.Do(req)
		var data []byte
		if err == nil {
			data, err = io.ReadAll(io.LimitReader(resp.Body, esMaxAnswer))
			resp.Body.Close()
		}
		switch {
		case err != nil && ctx.Err() != nil:
			return 0, nil, ctx.Err()
		case err != nil:
			kind = KindOf(err)
		case resp.StatusCode >= 300 && resp.StatusCode < 400 && resp.Header.Get("Location") != "":
			kind, refused = KindOther, "; a redirection to another origin is refused"
		case resp.StatusCode == http.StatusBadGateway, resp.StatusCode == http.StatusServiceUnavailable, resp.StatusCode == http.StatusGatewayTimeout:
			kind = KindUnavailable
		default:
			e.mu.Lock()
			e.next = idx
			e.mu.Unlock()
			return resp.StatusCode, data, nil
		}
		e.mu.Lock()
		e.next = (idx + 1) % len(e.urls)
		e.mu.Unlock()
	}
	return 0, nil, &Error{Kind: kind, Detail: fmt.Sprintf("none of the %d Elasticsearch nodes answers", len(e.urls)) + refused}
}

// esBlocked is the type of the error that a 403 carries when the index or the
// cluster is blocked for writing (a disk past its flood stage, a block set by hand):
// not a refusal of the credentials, and it ends when the block is lifted.
const esBlocked = "cluster_block_exception"

// esFailure turns the answer that is not a success into an error, nil for one that is.
func esFailure(status int, body []byte) error {
	switch {
	case status < 300:
		return nil
	case status == http.StatusForbidden && esErrorType(body) == esBlocked:
		return &Error{Kind: KindUnavailable, Detail: "Elasticsearch blocks the writes (" + esBlocked + ", HTTP 403)"}
	case status == http.StatusUnauthorized, status == http.StatusForbidden:
		return &Error{Kind: KindUnauthorized, Detail: fmt.Sprintf("Elasticsearch refuses the credentials or the privileges (HTTP %d)", status)}
	}
	detail := "HTTP " + strconv.Itoa(status)
	if reason := esReason(body); reason != "" {
		detail += ": " + reason
	}
	return &Error{Kind: KindRejected, Detail: detail}
}

// esErrorType reads the type of the error object of an answer, empty when it has
// none.
func esErrorType(body []byte) string {
	typ, _ := esErrorOf(body)
	return typ
}

// esReason reads "type: reason" from the error object of an answer, whose size
// is bounded.
func esReason(body []byte) string {
	typ, reason := esErrorOf(body)
	if typ == "" {
		return ""
	}
	return esShort(typ + ": " + reason)
}

func esErrorOf(body []byte) (typ, reason string) {
	var answer struct {
		Error struct {
			Type   string `json:"type"`
			Reason string `json:"reason"`
		} `json:"error"`
	}
	if json.Unmarshal(body, &answer) != nil {
		return "", ""
	}
	return answer.Error.Type, answer.Error.Reason
}

func esShort(s string) string {
	const limit = 200
	if r := []rune(s); len(r) > limit {
		return string(r[:limit]) + "..."
	}
	return s
}

// ---- setup ----

// ensureSetup puts the templates and the policies in place, once: the first
// send does it, and the others find it done. It is tried again at each send
// until it goes through.
func (e *elastic) ensureSetup(ctx context.Context) error {
	if !e.setup {
		return nil
	}
	e.setupMu.Lock()
	defer e.setupMu.Unlock()
	if e.setupDone {
		return nil
	}
	if err := e.install(ctx); err != nil {
		return err
	}
	e.setupDone = true
	return nil
}

// esSetupError says in what step the setup failed, keeping the kind of the cause.
func esSetupError(step string, err error) error {
	detail := "setup, " + step
	if d := detailOf(err); d != "" {
		detail += ": " + d
	}
	return &Error{Kind: KindOf(err), Detail: detail}
}

// install creates the policies that are absent, and never touches one that is
// there: it belongs to the person who runs Elasticsearch. It puts the template of
// each stream again when its version is older, rolls the stream over to it, and
// creates the data stream so that a dashboard that reads it does not fail.
func (e *elastic) install(ctx context.Context) error {
	timeSeries, events := e.stream("timeseries"), e.stream("events")
	policies := []struct {
		name string
		body map[string]any
	}{{timeSeries, esTimeSeriesPolicy()}, {events, esEventsPolicy()}}
	for _, p := range policies {
		found, err := e.exists(ctx, "/_ilm/policy/"+p.name)
		if err != nil {
			return esSetupError("lifecycle policy "+p.name, err)
		}
		if found {
			continue
		}
		if err := e.put(ctx, "/_ilm/policy/"+p.name, p.body); err != nil {
			return esSetupError("lifecycle policy "+p.name, err)
		}
		e.log.Info("lifecycle policy created", "policy", p.name)
	}

	streams := []struct {
		name, policy string
		mapping      map[string]any
		dimensions   []string
	}{
		{esStreamMetrics, timeSeries, esMetricsMapping(), esMetricsDimensions},
		{esStreamLag, timeSeries, esLagMapping(), esLagDimensions},
		{esStreamEvents, events, esEventsMapping(), nil},
	}
	for _, s := range streams {
		name := e.stream(s.name)
		version, err := e.templateVersion(ctx, name)
		if err != nil {
			return esSetupError("index template "+name, err)
		}
		found, err := e.exists(ctx, "/_data_stream/"+name)
		if err != nil {
			return esSetupError("data stream "+name, err)
		}
		if version < esTemplateVersion {
			if err := e.put(ctx, "/_index_template/"+name, esIndexTemplate(name, s.policy, s.mapping, s.dimensions)); err != nil {
				return esSetupError("index template "+name, err)
			}
			e.log.Info("index template installed", "template", name, "version", esTemplateVersion)
			// A stream that exists keeps the old mapping until its next rollover.
			// Rolling it over takes a privilege (manage) that the template and policy
			// ones do not give: its lack is no reason to stop. A stream that does not
			// exist yet is not rolled over: there is nothing to roll, and the call
			// would only tell, with a key that lacks the privilege, that it was refused.
			if found {
				status, body, err := e.call(ctx, http.MethodPost, "/"+name+"/_rollover", "", nil, false)
				if err == nil && status != http.StatusNotFound {
					err = esFailure(status, body)
				}
				if err != nil {
					e.log.Warn("data stream not rolled over to the new mapping", "stream", name, "kind", KindOf(err), "detail", detailOf(err))
				}
			}
		}
		if !found {
			if err := e.put(ctx, "/_data_stream/"+name, nil); err != nil {
				return esSetupError("data stream "+name, err)
			}
		}
	}
	return nil
}

// exists says whether a GET finds something (200) or nothing (404).
func (e *elastic) exists(ctx context.Context, path string) (bool, error) {
	status, body, err := e.call(ctx, http.MethodGet, path, "", nil, false)
	switch {
	case err != nil:
		return false, err
	case status == http.StatusNotFound:
		return false, nil
	}
	return true, esFailure(status, body)
}

// put sends a PUT whose answer has to be a success.
func (e *elastic) put(ctx context.Context, path string, body any) error {
	var data []byte
	contentType := ""
	if body != nil {
		var err error
		if data, err = json.Marshal(body); err != nil {
			return &Error{Kind: KindOther, Detail: "the body could not be encoded"}
		}
		contentType = "application/json"
	}
	status, answer, err := e.call(ctx, http.MethodPut, path, contentType, data, false)
	if err != nil {
		return err
	}
	return esFailure(status, answer)
}

// templateVersion reads the version of an installed template, 0 when it is absent.
func (e *elastic) templateVersion(ctx context.Context, name string) (int, error) {
	status, body, err := e.call(ctx, http.MethodGet, "/_index_template/"+name, "", nil, false)
	switch {
	case err != nil:
		return 0, err
	case status == http.StatusNotFound:
		return 0, nil
	}
	if err := esFailure(status, body); err != nil {
		return 0, err
	}
	var got struct {
		Templates []struct {
			IndexTemplate struct {
				Version int `json:"version"`
			} `json:"index_template"`
		} `json:"index_templates"`
	}
	if json.Unmarshal(body, &got) != nil || len(got.Templates) == 0 {
		return 0, nil // read as absent: the template is put again, which is harmless
	}
	return got.Templates[0].IndexTemplate.Version, nil
}

// ---- bulk ----

// esBatch is the _bulk requests of one send. A document is encoded as soon as it
// is added and kept in its two lines until the request that carries it is done.
type esBatch struct {
	e       *elastic
	ctx     context.Context
	lines   [][]byte // action and source of each document, ready to send
	actions map[string][]byte
	buf     bytes.Buffer
	enc     *json.Encoder

	sent, dups, rejected, retried, requests int64
	// refused are the documents among the rejected that Elasticsearch refused for
	// good (a 4xx of their own, or a document that cannot be encoded): offering
	// them again would change nothing. The others were lost to the retries.
	refused int64
	// denied are those that it refused for lack of a right (a 4xx of 401 or 403): the
	// credentials can be mended, so they are not refused for good either.
	denied int64
	// blocked are those it refused because the index is blocked for writing (a 403
	// that is not about a right): that is lifted in time, not by the credentials.
	blocked int64
	// first is the first reason a document was refused, in a few words.
	first string
	// fatal is why nothing more can be sent: no node, no right, a request that is
	// refused as a whole. The documents that follow are not even made.
	fatal error
}

func (e *elastic) newBatch(ctx context.Context) *esBatch {
	b := &esBatch{e: e, ctx: ctx, actions: map[string][]byte{}}
	b.enc = json.NewEncoder(&b.buf)
	b.enc.SetEscapeHTML(false)
	return b
}

// add encodes a document and sends the requests that are full. An error means
// that nothing can be sent any more.
func (b *esBatch) add(stream, id string, doc map[string]any) error {
	if b.fatal != nil {
		return b.fatal
	}
	b.buf.Reset()
	b.buf.Write(b.action(stream, id))
	if err := b.enc.Encode(doc); err != nil {
		b.rejected++
		b.refused++
		b.note("the document could not be encoded")
		return nil
	}
	b.lines = append(b.lines, bytes.Clone(b.buf.Bytes()))
	if len(b.lines) >= b.e.maxDocs {
		return b.flush()
	}
	return nil
}

// action makes the line of a create. Without an _id it is the same for all the
// documents of a stream.
func (b *esBatch) action(stream, id string) []byte {
	if id == "" {
		if a, ok := b.actions[stream]; ok {
			return a
		}
	}
	var act struct {
		Create struct {
			Index string `json:"_index"`
			ID    string `json:"_id,omitempty"`
		} `json:"create"`
	}
	act.Create.Index, act.Create.ID = b.e.stream(stream), id
	line, _ := json.Marshal(act)
	line = append(line, '\n')
	if id == "" {
		b.actions[stream] = line
	}
	return line
}

// note keeps the first reason a document was refused.
func (b *esBatch) note(reason string) {
	if b.first == "" {
		b.first = reason
	}
}

// finish sends what is left, adds up the counters and says how the send went:
// nil when Elasticsearch took, or already had, every document. When it refused
// documents for good and took all the others, the error is Permanent and counts
// them: sending them again would change nothing. One document lost to the retries
// (429, 5xx) makes it an error that a new try may cure.
func (b *esBatch) finish() error {
	if b.fatal == nil && len(b.lines) > 0 {
		b.flush()
	}
	e := b.e
	e.mu.Lock()
	e.stats.Requests += b.requests
	e.stats.Sent += b.sent
	e.stats.Duplicates += b.dups
	e.stats.Rejected += b.rejected
	e.stats.Retried += b.retried
	e.mu.Unlock()
	switch {
	case b.fatal != nil:
		return b.fatal
	case b.rejected > 0:
		err := &Error{Kind: KindRejected, Detail: fmt.Sprintf("%d documents refused, first: %s", b.rejected, b.first)}
		switch {
		case b.denied > 0:
			err.Kind = KindUnauthorized
		case b.blocked > 0:
			err.Kind = KindUnavailable
		case b.refused == b.rejected:
			err.Permanent, err.Refused = true, int(b.refused)
		}
		return err
	}
	return nil
}

type esItem struct {
	Status int `json:"status"`
	Error  *struct {
		Type   string `json:"type"`
		Reason string `json:"reason"`
	} `json:"error"`
}

// flush sends the documents that wait. The ones that Elasticsearch cannot take
// now (429 and 5xx, for the request or for the document) are offered again, at
// most esRetries times and while the send has time; the others are counted: taken,
// already there (409) or refused for good.
func (b *esBatch) flush() error {
	lines := b.lines
	b.lines = make([][]byte, 0, cap(lines))
	for attempt := 0; len(lines) > 0; attempt++ {
		retry, reason, err := b.post(lines)
		if err != nil {
			b.fatal = err
			b.rejected += int64(len(lines))
			return err
		}
		if len(retry) == 0 {
			return nil
		}
		if attempt >= esRetries || !b.pause(attempt) {
			b.rejected += int64(len(retry))
			b.note(reason)
			return nil
		}
		b.retried += int64(len(retry))
		lines = retry
	}
	return nil
}

// pause waits before a new try, and says whether the send still has the time.
func (b *esBatch) pause(attempt int) bool {
	t := time.NewTimer(b.e.retryWait << attempt)
	defer t.Stop()
	select {
	case <-t.C:
		return true
	case <-b.ctx.Done():
		return false
	}
}

// post sends one request and counts its documents. It gives back the lines to
// offer again and why, or an error when nothing more can be sent.
func (b *esBatch) post(lines [][]byte) (retry [][]byte, reason string, err error) {
	var raw bytes.Buffer
	zw, _ := gzip.NewWriterLevel(&raw, gzip.BestSpeed)
	for _, l := range lines {
		zw.Write(l)
	}
	if err := zw.Close(); err != nil {
		return nil, "", &Error{Kind: KindOther, Detail: "the request could not be compressed"}
	}
	b.requests++
	status, body, err := b.e.call(b.ctx, http.MethodPost, "/_bulk"+esBulkQuery, "application/x-ndjson", raw.Bytes(), true)
	if err != nil {
		return nil, "", err
	}
	switch {
	case status == http.StatusTooManyRequests || status >= 500:
		reason = "HTTP " + strconv.Itoa(status)
		if r := esReason(body); r != "" {
			reason += ": " + r
		}
		return lines, reason, nil
	case status >= 300:
		return nil, "", esFailure(status, body)
	}
	var answer struct {
		Errors bool                `json:"errors"`
		Items  []map[string]esItem `json:"items"`
	}
	if json.Unmarshal(body, &answer) != nil || (answer.Errors && len(answer.Items) != len(lines)) {
		// Taken or not, nobody can tell which: offering them again does no harm,
		// a document that is already there meets a 409.
		return lines, "the answer could not be read", nil
	}
	if !answer.Errors {
		b.sent += int64(len(lines))
		return nil, "", nil
	}
	for i, item := range answer.Items {
		var it esItem
		for _, v := range item { // one entry, the action
			it = v
		}
		switch {
		case it.Status < 300:
			b.sent++
		case it.Status == http.StatusConflict:
			b.dups++
		case it.Status == http.StatusTooManyRequests || it.Status >= 500:
			retry = append(retry, lines[i])
			reason = esItemReason(it)
		case it.Status == http.StatusForbidden && it.Error != nil && it.Error.Type == esBlocked:
			b.rejected++
			b.blocked++
			b.note(esItemReason(it))
		case it.Status == http.StatusUnauthorized || it.Status == http.StatusForbidden:
			b.rejected++
			b.denied++
			b.note(esItemReason(it))
		default: // a 4xx of its own: the same document would be refused again
			b.rejected++
			b.refused++
			b.note(esItemReason(it))
		}
	}
	return retry, reason, nil
}

func esItemReason(it esItem) string {
	if it.Error == nil {
		return "HTTP " + strconv.Itoa(it.Status)
	}
	return esShort(it.Error.Type + ": " + it.Error.Reason)
}
