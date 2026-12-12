// Package metalogtest is a fake controller of a KRaft cluster, for the tests of
// whatever reads __cluster_metadata (internal/metalog, the collector, the
// commands): a TCP server on the loopback that answers the few requests the
// reader sends, from a log held in memory.
//
// Two parts. A Log is the journal: raw record batches that the test loads from
// the captures of internal/metalog/testdata or builds (records.go), then lengthens
// while it runs, with the epoch of the quorum and the high watermark. A
// Controller is one node that serves a Log: ApiVersions, SaslHandshake and
// SaslAuthenticate (PLAIN), DescribeQuorum and Fetch, each at the version
// the client asks for, as a real controller does. It keeps the list of the keys
// it received, can refuse, and can fall silent after ApiVersions. Several
// Controllers can serve the same Log, each with its own refusals.
package metalogtest

import (
	"bufio"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/twmb/franz-go/pkg/kerr"
	"github.com/twmb/franz-go/pkg/kmsg"

	"koncierge/internal/metalog"
)

// ---------------------------------------------------------------- the log

type rawBatch struct {
	first, last int64 // offsets of its first and last records
	epoch       int32
	raw         []byte
}

// Log is the journal that the controllers serve. Its methods are safe for
// concurrent use.
type Log struct {
	mu      sync.Mutex
	batches []rawBatch
	start   int64 // the first offset of the log
	hw      int64
	pinned  bool // hw was set by SetHighWatermark: it no longer follows the end
	epoch   int32
	trimmed int32         // epoch of the last batch dropped from the start, -1 if none: the log remembers it
	leader  int32         // node id of the leader, 0 while nobody was elected: every controller then leads
	changed chan struct{} // closed, then replaced, at each change
}

// NewLog makes an empty log at epoch 1.
func NewLog() *Log { return &Log{epoch: 1, trimmed: -1, changed: make(chan struct{})} }

func (l *Log) touch() {
	close(l.changed)
	l.changed = make(chan struct{})
}

// end is the offset after the last record.
func (l *Log) end() int64 {
	if n := len(l.batches); n > 0 {
		return l.batches[n-1].last + 1
	}
	return l.start
}

func (l *Log) highWatermark() int64 {
	if l.pinned {
		return l.hw
	}
	return l.end()
}

// wait returns a channel that closes at the next change of the log (a batch, the
// epoch, the high watermark).
func (l *Log) wait() <-chan struct{} {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.changed
}

// AppendBatches adds the batches of raw (concatenated, as a Fetch returns them)
// at the end of the log; the first batch of an empty log sets where it starts.
// The epoch of the quorum becomes that of the last batch if it is higher.
func (l *Log) AppendBatches(raw []byte) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	var add []rawBatch
	next := l.end()
	for p := 0; p < len(raw); {
		if len(raw)-p < 27 {
			return errors.New("metalogtest: a batch is cut short")
		}
		length := int(binary.BigEndian.Uint32(raw[p+8:]))
		if length < 49 || p+12+length > len(raw) {
			return fmt.Errorf("metalogtest: bad batch length %d", length)
		}
		b := rawBatch{
			first: int64(binary.BigEndian.Uint64(raw[p:])),
			epoch: int32(binary.BigEndian.Uint32(raw[p+12:])),
			raw:   append([]byte(nil), raw[p:p+12+length]...),
		}
		b.last = b.first + int64(int32(binary.BigEndian.Uint32(raw[p+23:])))
		if len(l.batches) == 0 && len(add) == 0 {
			next = b.first
			l.start = b.first
		}
		if b.first != next {
			return fmt.Errorf("metalogtest: batch at %d, the log ends at %d", b.first, next)
		}
		next = b.last + 1
		add = append(add, b)
		p += 12 + length
	}
	l.batches = append(l.batches, add...)
	if n := len(add); n > 0 && add[n-1].epoch > l.epoch {
		l.epoch = add[n-1].epoch
	}
	l.touch()
	return nil
}

// LoadCapture adds the batches of a file of internal/metalog/testdata
// (<version>/<gesture>.batches).
func (l *Log) LoadCapture(path string) error {
	raw, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	return l.AppendBatches(raw)
}

// Append writes one batch holding the given record values (see records.go) at the
// end of the log, dated timeMs, under the current epoch, and returns the offset of
// its first record.
func (l *Log) Append(timeMs int64, values ...[]byte) int64 {
	l.mu.Lock()
	defer l.mu.Unlock()
	first := l.end()
	l.batches = append(l.batches, rawBatch{
		first: first, last: first + int64(len(values)) - 1, epoch: l.epoch,
		raw: Batch(first, l.epoch, timeMs, values...),
	})
	l.touch()
	return first
}

// End is the offset that the next record will have.
func (l *Log) End() int64 {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.end()
}

// HighWatermark is the offset after the last record that is committed: the end
// of the log unless SetHighWatermark holds it back.
func (l *Log) HighWatermark() int64 {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.highWatermark()
}

// SetHighWatermark holds the high watermark at hw, whatever is appended after,
// until Commit.
func (l *Log) SetHighWatermark(hw int64) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.hw, l.pinned = hw, true
	l.touch()
}

// Commit makes the high watermark follow the end of the log again.
func (l *Log) Commit() {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.pinned = false
	l.touch()
}

// SetEpoch sets the epoch of the quorum, the one DescribeQuorum tells and the one
// a Fetch must name.
func (l *Log) SetEpoch(epoch int32) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.epoch = epoch
	l.touch()
}

// Elect makes the controller of node id the leader of the quorum, in a new epoch
// (the epoch goes up by one): the other controllers that serve the log answer as
// followers do, and a Fetch that names the old epoch is fenced. As a leader of Kafka
// does, it writes a control batch at once under its epoch, which the log then holds.
func (l *Log) Elect(id int32) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.leader = id
	l.epoch++
	first := l.end()
	l.batches = append(l.batches, rawBatch{first: first, last: first, epoch: l.epoch, raw: ControlBatch(first, l.epoch, 0)})
	l.touch()
}

// TrimBefore moves the start of the log up, as retention and snapshots do: the
// batches that end before offset are dropped, and the log starts at the first one
// left (at its end if none is). A Fetch under the new start gets the answer of
// Kafka: a snapshot id and no batch.
func (l *Log) TrimBefore(offset int64) {
	l.mu.Lock()
	defer l.mu.Unlock()
	end := l.end()
	for len(l.batches) > 0 && l.batches[0].last < offset {
		l.trimmed = l.batches[0].epoch
		l.batches = l.batches[1:]
	}
	if len(l.batches) > 0 {
		l.start = l.batches[0].first
	} else {
		l.start = end
	}
	l.touch()
}

// Epoch is the epoch of the quorum.
func (l *Log) Epoch() int32 {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.epoch
}

// endOffsetForEpoch is what Kafka's raft log answers: the largest epoch of the
// log that is not above epoch, and where it ends (-1 and the start when there is
// none).
func (l *Log) endOffsetForEpoch(epoch int32) (int32, int64) {
	found := -1
	for i, b := range l.batches {
		if b.epoch <= epoch {
			found = i
		}
	}
	if found < 0 {
		if l.trimmed >= 0 && l.trimmed <= epoch {
			return l.trimmed, l.start // the epochs of what was dropped are remembered
		}
		return -1, l.start
	}
	ep := l.batches[found].epoch
	for _, b := range l.batches[found+1:] {
		if b.epoch > ep {
			return ep, b.first
		}
	}
	return ep, l.end()
}

// reply is what the log makes of one partition of a Fetch.
type reply struct {
	code      int16
	hw, start int64
	epoch     int32
	divEpoch  int32 // with divEnd: the log of the client diverges (-1 when it does not)
	divEnd    int64
	snapEnd   int64 // with snapEpoch: the offset is under the start of the log (-1 when it is not)
	snapEpoch int32
	raw       []byte
}

// fetch answers a Fetch at offset, as the leader of the raft log does.
func (l *Log) fetch(leaderEpoch int32, offset int64, lastFetchedEpoch int32, maxBytes int32) reply {
	l.mu.Lock()
	defer l.mu.Unlock()
	r := reply{hw: l.highWatermark(), start: l.start, epoch: l.epoch, divEpoch: -1, divEnd: -1, snapEnd: -1, snapEpoch: -1}
	switch {
	case offset < 0 || lastFetchedEpoch < 0 || lastFetchedEpoch > l.epoch:
		// seen on the bench: a Fetch that names no epoch, or one above that of the leader, is refused
		r.code = kerr.InvalidRequest.Code
		return r
	case leaderEpoch >= 0 && leaderEpoch < l.epoch:
		r.code = kerr.FencedLeaderEpoch.Code
		return r
	case leaderEpoch > l.epoch:
		r.code = kerr.UnknownLeaderEpoch.Code
		return r
	case offset < l.start:
		// seen on the bench: no error, the id of a snapshot that ends at the start of
		// the log, no batch
		r.snapEnd, r.snapEpoch = l.start, l.epoch
		return r
	}
	if !(offset == 0 && lastFetchedEpoch == 0) {
		if ep, end := l.endOffsetForEpoch(lastFetchedEpoch); ep != lastFetchedEpoch || end < offset {
			r.divEpoch, r.divEnd = ep, end
			return r
		}
	}
	// The batches that start under the high watermark, from the one that holds the
	// offset; the first is sent whatever maxBytes says.
	for _, b := range l.batches {
		if b.last < offset {
			continue
		}
		if b.first >= r.hw || (len(r.raw) > 0 && len(r.raw)+len(b.raw) > int(maxBytes)) {
			break
		}
		r.raw = append(r.raw, b.raw...)
	}
	return r
}

// ---------------------------------------------------------------- the controller

// Config of a Controller. The zero value is a controller without SASL that
// answers Fetch up to version 16.
type Config struct {
	// User and Password: when User is set, a connection must make a SASL PLAIN
	// exchange with them before any other request.
	User, Password string
	// MaxFetchVersion is the highest version of Fetch advertised, 16 by default.
	MaxFetchVersion int16
	// NodeID is what DescribeQuorum calls the leader, 1 by default.
	NodeID int32
}

// Controller is a node that serves a Log.
type Controller struct {
	cfg  Config
	log  *Log
	ln   net.Listener
	done chan struct{}
	wg   sync.WaitGroup
	once sync.Once

	mu       sync.Mutex
	keys     []int16
	refuse   map[int16]bool // by key: answers CLUSTER_AUTHORIZATION_FAILED
	mute     bool
	noHW     bool // answers a high watermark of -1, as a leader just elected does
	instant  bool // answers a Fetch at once, whatever MaxWaitMillis says
	snapshot bool // answers every Fetch with the id of a snapshot and no batch
	conns    map[net.Conn]struct{}
	accepted int
}

// Start serves log on 127.0.0.1, on a port of the system's choosing, until the
// test ends or Close.
func Start(t testing.TB, log *Log, cfg Config) *Controller {
	t.Helper()
	if cfg.MaxFetchVersion == 0 {
		cfg.MaxFetchVersion = 16
	}
	if cfg.NodeID == 0 {
		cfg.NodeID = 1
	}
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	c := &Controller{cfg: cfg, log: log, ln: ln, done: make(chan struct{}),
		refuse: map[int16]bool{}, conns: map[net.Conn]struct{}{}}
	c.wg.Add(1)
	go c.accept()
	t.Cleanup(c.Close)
	return c
}

// New makes an empty Log and serves it: Start(t, NewLog(), cfg).
func New(t testing.TB, cfg Config) *Controller { t.Helper(); return Start(t, NewLog(), cfg) }

// Addr is host:port.
func (c *Controller) Addr() string { return c.ln.Addr().String() }

// Log is the journal the controller serves.
func (c *Controller) Log() *Log { return c.log }

// Close stops the server and its connections, and waits for them.
func (c *Controller) Close() {
	c.once.Do(func() {
		close(c.done)
		c.ln.Close()
		c.mu.Lock()
		for conn := range c.conns {
			conn.Close()
		}
		c.mu.Unlock()
	})
	c.wg.Wait()
}

// Refuse makes the controller answer CLUSTER_AUTHORIZATION_FAILED to Fetch
// (fetch) and to DescribeQuorum (describe), at the level of the whole response,
// as the authorizer of a controller does; false takes the refusal back.
func (c *Controller) Refuse(fetch, describe bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.refuse[int16(kmsg.Fetch)] = fetch
	c.refuse[int16(kmsg.DescribeQuorum)] = describe
}

// NoHighWatermark makes the controller, while it leads, answer a high
// watermark of -1 without an error, to Fetch and to DescribeQuorum: what a new
// leader does until it has committed something of its term (0.2 to 1.6 s on the
// bench). It still returns the batches it has.
func (c *Controller) NoHighWatermark(on bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.noHW = on
}

// Instant makes the controller answer a Fetch that has nothing to return at once,
// without holding it for MaxWaitMillis: a controller that does not honour the wait.
func (c *Controller) Instant(on bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.instant = on
}

// Snapshot makes the controller answer every Fetch as it answers one under the start
// of its log (no error, the id of a snapshot, no batch), whatever the offset is.
func (c *Controller) Snapshot(on bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.snapshot = on
}

func (c *Controller) mode() (instant, snapshot bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.instant, c.snapshot
}

// leads tells whether the log names this controller as its leader.
func (c *Controller) leads() bool {
	c.log.mu.Lock()
	defer c.log.mu.Unlock()
	return c.log.leader == 0 || c.log.leader == c.cfg.NodeID
}

func (c *Controller) hidesHW() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.noHW
}

// Mute makes the controller read every request but ApiVersions and leave it
// unanswered, on the connections open and on the next ones; false ends it.
func (c *Controller) Mute(on bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.mute = on
}

// Received lists the keys of the requests that came, in order.
func (c *Controller) Received() []int16 {
	c.mu.Lock()
	defer c.mu.Unlock()
	return append([]int16(nil), c.keys...)
}

// Count is the number of requests of a key received.
func (c *Controller) Count(key kmsg.Key) int {
	c.mu.Lock()
	defer c.mu.Unlock()
	n := 0
	for _, k := range c.keys {
		if k == int16(key) {
			n++
		}
	}
	return n
}

// Connections is the number of connections accepted.
func (c *Controller) Connections() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.accepted
}

func (c *Controller) accept() {
	defer c.wg.Done()
	for {
		conn, err := c.ln.Accept()
		if err != nil {
			return
		}
		c.mu.Lock()
		c.conns[conn] = struct{}{}
		c.accepted++
		c.mu.Unlock()
		c.wg.Add(1)
		go func() {
			defer c.wg.Done()
			defer func() {
				conn.Close()
				c.mu.Lock()
				delete(c.conns, conn)
				c.mu.Unlock()
			}()
			c.serve(conn)
		}()
	}
}

// The highest version of each API answered (the lowest is 0).
const (
	maxApiVersions   = 3
	maxSaslHandshake = 1
	maxSaslAuth      = 2
	maxDescribeQ     = 2
)

func (c *Controller) maxVersion(key int16) (int16, bool) {
	switch kmsg.Key(key) {
	case kmsg.ApiVersions:
		return maxApiVersions, true
	case kmsg.SASLHandshake:
		return maxSaslHandshake, true
	case kmsg.SASLAuthenticate:
		return maxSaslAuth, true
	case kmsg.Fetch:
		return c.cfg.MaxFetchVersion, true
	case kmsg.DescribeQuorum:
		return maxDescribeQ, true
	}
	return 0, false
}

// skipTags steps over the tagged fields of a flexible header.
func skipTags(b []byte) ([]byte, bool) {
	n, k := binary.Uvarint(b)
	if k <= 0 {
		return nil, false
	}
	b = b[k:]
	for i := uint64(0); i < n; i++ {
		_, k1 := binary.Uvarint(b)
		if k1 <= 0 {
			return nil, false
		}
		size, k2 := binary.Uvarint(b[k1:])
		if k2 <= 0 || uint64(len(b)-k1-k2) < size {
			return nil, false
		}
		b = b[k1+k2+int(size):]
	}
	return b, true
}

func (c *Controller) serve(conn net.Conn) {
	rd := bufio.NewReader(conn)
	authed := c.cfg.User == ""
	for {
		var sz [4]byte
		if _, err := io.ReadFull(rd, sz[:]); err != nil {
			return
		}
		size := int(binary.BigEndian.Uint32(sz[:]))
		if size < 10 || size > 100<<20 {
			return
		}
		buf := make([]byte, size)
		if _, err := io.ReadFull(rd, buf); err != nil {
			return
		}
		key := int16(binary.BigEndian.Uint16(buf))
		ver := int16(binary.BigEndian.Uint16(buf[2:]))
		corr := binary.BigEndian.Uint32(buf[4:])
		body := buf[8:]
		if n := int(int16(binary.BigEndian.Uint16(body))); n > 0 {
			body = body[2+n:]
		} else {
			body = body[2:]
		}
		c.mu.Lock()
		c.keys = append(c.keys, key)
		mute := c.mute
		c.mu.Unlock()

		req := kmsg.RequestForKey(key)
		maxV, ok := c.maxVersion(key)
		if req == nil || !ok || ver < 0 || ver > req.MaxVersion() {
			return // not a request this fake knows
		}
		var resp kmsg.Response
		if kmsg.Key(key) == kmsg.ApiVersions && ver > maxV {
			// what a broker does with a version it does not know: version 0, an error
			// and its own versions, which the client then asks for
			r := kmsg.NewPtrApiVersionsResponse()
			r.ErrorCode = kerr.UnsupportedVersion.Code
			r.ApiKeys = c.apiKeys()
			resp = r
			ver = 0
		} else {
			if ver > maxV {
				return
			}
			req.SetVersion(ver)
			if req.IsFlexible() {
				var ok bool
				if body, ok = skipTags(body); !ok {
					return
				}
			}
			if err := req.ReadFrom(body); err != nil {
				return
			}
			if mute && kmsg.Key(key) != kmsg.ApiVersions {
				continue
			}
			if !authed && kmsg.Key(key) != kmsg.ApiVersions && kmsg.Key(key) != kmsg.SASLHandshake && kmsg.Key(key) != kmsg.SASLAuthenticate {
				return
			}
			var stop bool
			if resp, stop = c.handle(req, &authed); resp == nil {
				return
			}
			if stop {
				c.write(conn, resp, ver, corr)
				return
			}
		}
		if !c.write(conn, resp, ver, corr) {
			return
		}
	}
}

// write sends a response: its length, the correlation id, the tagged fields of a
// flexible header (not for ApiVersions, whose header never has them), the body.
func (c *Controller) write(conn net.Conn, resp kmsg.Response, ver int16, corr uint32) bool {
	resp.SetVersion(ver)
	out := binary.BigEndian.AppendUint32(nil, 0)
	out = binary.BigEndian.AppendUint32(out, corr)
	if resp.IsFlexible() && resp.Key() != int16(kmsg.ApiVersions) {
		out = append(out, 0)
	}
	out = resp.AppendTo(out)
	binary.BigEndian.PutUint32(out, uint32(len(out)-4))
	_, err := conn.Write(out)
	return err == nil
}

func (c *Controller) apiKeys() []kmsg.ApiVersionsResponseApiKey {
	var out []kmsg.ApiVersionsResponseApiKey
	for _, k := range []kmsg.Key{kmsg.Fetch, kmsg.SASLHandshake, kmsg.ApiVersions, kmsg.SASLAuthenticate, kmsg.DescribeQuorum} {
		mx, _ := c.maxVersion(int16(k))
		out = append(out, kmsg.ApiVersionsResponseApiKey{ApiKey: int16(k), MinVersion: 0, MaxVersion: mx})
	}
	return out
}

// handle answers a request; stop asks to close the connection after the answer.
func (c *Controller) handle(req kmsg.Request, authed *bool) (resp kmsg.Response, stop bool) {
	switch r := req.(type) {
	case *kmsg.ApiVersionsRequest:
		out := kmsg.NewPtrApiVersionsResponse()
		out.ApiKeys = c.apiKeys()
		return out, false
	case *kmsg.SASLHandshakeRequest:
		out := kmsg.NewPtrSASLHandshakeResponse()
		out.SupportedMechanisms = []string{"PLAIN"}
		if r.Mechanism != "PLAIN" {
			out.ErrorCode = kerr.UnsupportedSaslMechanism.Code
		}
		return out, false
	case *kmsg.SASLAuthenticateRequest:
		out := kmsg.NewPtrSASLAuthenticateResponse()
		parts := strings.Split(string(r.SASLAuthBytes), "\x00")
		if len(parts) == 3 && parts[1] == c.cfg.User && parts[2] == c.cfg.Password {
			*authed = true
			return out, false
		}
		out.ErrorCode = kerr.SaslAuthenticationFailed.Code
		msg := "invalid credentials"
		out.ErrorMessage = &msg
		return out, true
	case *kmsg.DescribeQuorumRequest:
		return c.describeQuorum(r), false
	case *kmsg.FetchRequest:
		return c.fetch(r), false
	}
	return nil, true
}

func (c *Controller) refused(key kmsg.Key) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.refuse[int16(key)]
}

func (c *Controller) describeQuorum(r *kmsg.DescribeQuorumRequest) kmsg.Response {
	out := kmsg.NewPtrDescribeQuorumResponse()
	if c.refused(kmsg.DescribeQuorum) {
		out.ErrorCode = kerr.ClusterAuthorizationFailed.Code
		return out
	}
	c.log.mu.Lock()
	epoch, hw := c.log.epoch, c.log.highWatermark()
	c.log.mu.Unlock()
	t := kmsg.NewDescribeQuorumResponseTopic()
	t.Topic = metalog.Topic
	p := kmsg.NewDescribeQuorumResponseTopicPartition()
	if !c.leads() {
		// seen on the bench: a follower says it is not the leader, and nothing else
		p.ErrorCode = kerr.NotLeaderForPartition.Code
		p.LeaderID, p.LeaderEpoch, p.HighWatermark = -1, epoch, -1
		t.Partitions = append(t.Partitions, p)
		out.Topics = append(out.Topics, t)
		return out
	}
	if c.hidesHW() {
		hw = -1
	}
	p.LeaderID, p.LeaderEpoch, p.HighWatermark = c.cfg.NodeID, epoch, hw
	voter := kmsg.NewDescribeQuorumResponseTopicPartitionReplicaState()
	voter.ReplicaID = c.cfg.NodeID
	p.CurrentVoters = append(p.CurrentVoters, voter)
	t.Partitions = append(t.Partitions, p)
	out.Topics = append(out.Topics, t)
	return out
}

func (c *Controller) fetch(r *kmsg.FetchRequest) kmsg.Response {
	out := kmsg.NewPtrFetchResponse()
	if c.refused(kmsg.Fetch) {
		out.ErrorCode = kerr.ClusterAuthorizationFailed.Code
		return out
	}
	instant, snapshot := c.mode()
	wait := time.Duration(max(r.MaxWaitMillis, 0)) * time.Millisecond
	if instant {
		wait = 0
	}
	deadline := time.NewTimer(wait)
	defer deadline.Stop()
	for {
		changed := c.log.wait()
		out.Topics = out.Topics[:0]
		answered := false
		for _, rt := range r.Topics {
			t := kmsg.NewFetchResponseTopic()
			t.Topic, t.TopicID = rt.Topic, rt.TopicID
			known := rt.Topic == metalog.Topic // before Fetch 13 a topic is named
			if r.Version >= 13 {
				known = rt.TopicID == metalog.TopicID
			}
			for _, rp := range rt.Partitions {
				p := kmsg.NewFetchResponseTopicPartition()
				p.Partition = rp.Partition
				switch {
				case !known && r.Version >= 13:
					p.ErrorCode = kerr.UnknownTopicID.Code
				case !known || rp.Partition != 0:
					p.ErrorCode = kerr.UnknownTopicOrPartition.Code
				default:
					rep := c.log.fetch(rp.CurrentLeaderEpoch, rp.FetchOffset, rp.LastFetchedEpoch, min(rp.PartitionMaxBytes, max(r.MaxBytes, 1)))
					p.ErrorCode, p.HighWatermark, p.LastStableOffset, p.LogStartOffset = rep.code, rep.hw, rep.hw, rep.start
					p.DivergingEpoch.Epoch, p.DivergingEpoch.EndOffset = rep.divEpoch, rep.divEnd
					p.SnapshotID.EndOffset, p.SnapshotID.Epoch = rep.snapEnd, rep.snapEpoch
					p.CurrentLeader.LeaderID, p.CurrentLeader.LeaderEpoch = c.cfg.NodeID, rep.epoch
					p.RecordBatches = rep.raw
					if snapshot {
						p.SnapshotID.EndOffset, p.SnapshotID.Epoch = rep.hw, rep.epoch
						p.RecordBatches = nil
					}
					if !c.leads() {
						// seen on the bench: an error of the partition, no high watermark,
						// the leader named exactly
						c.log.mu.Lock()
						leader := c.log.leader
						c.log.mu.Unlock()
						p = kmsg.NewFetchResponseTopicPartition()
						p.Partition = rp.Partition
						p.ErrorCode, p.HighWatermark, p.LastStableOffset, p.LogStartOffset = kerr.NotLeaderForPartition.Code, -1, -1, -1
						p.CurrentLeader.LeaderID, p.CurrentLeader.LeaderEpoch = leader, rep.epoch
					} else if c.hidesHW() {
						p.HighWatermark, p.LastStableOffset = -1, -1
					}
				}
				if p.ErrorCode != 0 || p.DivergingEpoch.EndOffset >= 0 || p.SnapshotID.EndOffset >= 0 || len(p.RecordBatches) > 0 {
					answered = true
				}
				t.Partitions = append(t.Partitions, p)
			}
			out.Topics = append(out.Topics, t)
		}
		if answered {
			return out
		}
		select {
		case <-changed:
		case <-deadline.C:
			return out
		case <-c.done:
			return out
		}
	}
}
