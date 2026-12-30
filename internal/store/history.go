package store

import (
	"container/list"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"koncierge/internal/clock"
	"koncierge/internal/config"
	"koncierge/internal/source"
)

// History is the topology history of one cluster: one SQLite file per ISO
// week under <dataDir>/clusters/<id>/, holding the captures, validity
// intervals written only on change, metrics, the events derived from the
// changes and the encoded offset series. The first record of a week starts
// with a keyframe (every open interval and the last metrics copied over),
// so that each file can be read alone and whole weeks can be deleted.
//
// The open intervals are mirrored in memory (cstate), reloaded from the
// latest week when the history is opened; the database stays the
// reference: after any failed write the mirror is dropped and reloaded.
type History struct {
	dir       string // <dataDir>/clusters/<id>
	clusterID string
	clock     clock.Clock
	ret       config.Retention

	mu    sync.Mutex
	weeks map[string]*weekDB // open week databases by key
	keys  []Week             // every week file on disk, oldest first
	// The weeks being opened (under mu), and how many times Close has run: see week.
	opening  map[string]*opening
	closes   uint64           // how many times Close has run: an opening begun before one is closed by its opener (see week)
	waitHook func(key string) // tests: called by a reader that found the week being opened, outside mu, before it waits
	openHook func(key string) // tests: called by the opener of a week, outside mu, before it opens the file

	issueMu  sync.Mutex             // the writes of the issue intervals (history_issues.go)
	carried  string                 // key of the week file whose carry of the issues is known done (under issueMu)
	imu      sync.Mutex             // ingestion: the mirror and the writes
	cs       *cstate                // nil: dropped after an error, reloaded at the next use
	lastSeen atomic.Int64           // last non-failed capture
	gapOver  atomic.Int64           // ms; 0: no gap is told (SetGapOver)
	gapDue   atomic.Bool            // the next stored line tells a gap whatever gapOver says (DeclareGap)
	kept     atomic.Pointer[string] // the cluster id the history keeps, once there is one: it never changes (KafkaID)
	seg      int64                  // series segment of this run (date of opening, ms)

	marks *sql.DB // marks.db

	idMu   sync.Mutex                  // writes of series
	idWeek string                      // the week ids belongs to
	ids    map[string]map[string]int64 // series_key.id of the week being written, by kind and key

	states  *stateCache
	stateMu sync.Mutex // one reading of a state at a time

	susp      sync.RWMutex // held for reading by each write, for writing by Suspend: it waits for those under way
	suspended atomic.Bool  // the writes are stopped (Suspend)

	beforeCommit func() error // test seam: called just before the commit of an ingestion transaction, its error fails it; nil in production
}

// stateCacheSize is how many reconstructed topologies StateAt keeps.
const stateCacheSize = 6

// OpenHistory opens (or creates) the history directory of a cluster and
// reloads the mirror of the open intervals from its latest week.
func OpenHistory(ctx context.Context, dataDir, clusterID string, clk clock.Clock, ret config.Retention) (*History, error) {
	if clusterID == "" || clusterID == "." || clusterID == ".." || strings.ContainsAny(clusterID, `/\`) {
		return nil, fmt.Errorf("invalid cluster id %q", clusterID)
	}
	dir := filepath.Join(dataDir, "clusters", clusterID)
	if err := privateDir(dir); err != nil {
		return nil, err
	}
	marksPath := filepath.Join(dir, "marks.db")
	marks, err := OpenDB(marksPath, true)
	if err != nil {
		return nil, err
	}
	// In series, the clusters being opened one after the other: each rewrite is logged.
	if err := EnsureIncremental(ctx, marks, marksPath, FreeSpace); err != nil {
		marks.Close()
		return nil, err
	}
	if err := Migrate(ctx, marks, marksSchema); err != nil {
		marks.Close()
		return nil, err
	}
	if _, err := marks.ExecContext(ctx, archiveSubjectIndex); err != nil {
		marks.Close()
		return nil, err
	}
	h := &History{dir: dir, clusterID: clusterID, clock: clk, ret: ret, seg: clk.Now().UnixMilli(), marks: marks, weeks: map[string]*weekDB{}, states: newStateCache(stateCacheSize)}
	if err := h.scanWeeks(); err != nil {
		marks.Close()
		return nil, err
	}
	cs, err := h.load(ctx)
	if err != nil {
		h.Close()
		return nil, err
	}
	h.cs = cs
	h.noteKept(cs.kafkaID)
	h.lastSeen.Store(cs.lastSeenTs)
	return h, nil
}

// Dir returns the directory of the week files.
func (h *History) Dir() string { return h.dir }

// Close closes every database.
func (h *History) Close() error {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.closes++ // a week being opened is closed by its opener when it ends; a later call opens the week again
	errs := []error{h.marks.Close()}
	for _, d := range h.weeks {
		errs = append(errs, d.close())
	}
	h.weeks = map[string]*weekDB{}
	return errors.Join(errs...)
}

// --- weeks -----------------------------------------------------------------------

// Week identifies an ISO week (UTC).
type Week struct {
	Key    string `json:"key"`  // 2026-W44
	FromMs int64  `json:"from"` // Monday 00:00 UTC
	ToMs   int64  `json:"to"`   // next Monday 00:00 UTC (exclusive)
}

// WeekOf returns the ISO week containing ms.
func WeekOf(ms int64) Week {
	t := time.UnixMilli(ms).UTC()
	y, w := t.ISOWeek()
	wd := (int(t.Weekday()) + 6) % 7 // Monday = 0
	from := time.Date(t.Year(), t.Month(), t.Day()-wd, 0, 0, 0, 0, time.UTC)
	return Week{Key: fmt.Sprintf("%04d-W%02d", y, w), FromMs: from.UnixMilli(), ToMs: from.AddDate(0, 0, 7).UnixMilli()}
}

// weekOfYear returns ISO week w of year y (January 4 is always in week 1).
func weekOfYear(y, w int) Week {
	jan4 := time.Date(y, 1, 4, 0, 0, 0, 0, time.UTC)
	monday := jan4.AddDate(0, 0, -((int(jan4.Weekday()) + 6) % 7))
	from := monday.AddDate(0, 0, (w-1)*7)
	return Week{Key: fmt.Sprintf("%04d-W%02d", y, w), FromMs: from.UnixMilli(), ToMs: from.AddDate(0, 0, 7).UnixMilli()}
}

var weekFile = regexp.MustCompile(`^(\d{4})-W(\d{2})\.db$`)

// weekDB is one week file with its pools.
type weekDB struct {
	Week
	w *sql.DB // the writing connection
	r *sql.DB // reading connections

	// The starts of the slices of each step, read from the file once and dropped at each write of blocks:
	// the reads of one series look them up in a list, and not through the file each time (history_blocks.go).
	startsMu  sync.Mutex
	startsGen uint64
	starts    map[int64][]int64

	// The group intervals of a closed week that has no index, read once (GroupsSeen): the file is closed to writes.
	namesMu    sync.Mutex
	names      []groupIv
	namesRead  bool
	namesReads int // readings of the file, for the tests
}

func (d *weekDB) close() error { return errors.Join(d.r.Close(), d.w.Close()) }

// scanWeeks lists the week files of the directory.
func (h *History) scanWeeks() error {
	entries, err := os.ReadDir(h.dir)
	if err != nil {
		return err
	}
	var keys []Week
	for _, e := range entries {
		m := weekFile.FindStringSubmatch(e.Name())
		if m == nil {
			continue
		}
		y, _ := strconv.Atoi(m[1])
		w, _ := strconv.Atoi(m[2])
		keys = append(keys, weekOfYear(y, w))
	}
	sort.Slice(keys, func(i, j int) bool { return keys[i].FromMs < keys[j].FromMs })
	h.mu.Lock()
	h.keys = keys
	h.mu.Unlock()
	return nil
}

// weekList returns the weeks on disk, oldest first.
func (h *History) weekList() []Week {
	h.mu.Lock()
	defer h.mu.Unlock()
	return append([]Week(nil), h.keys...)
}

// opening is a week being opened and migrated, outside h.mu. done is closed once d and err are set.
type opening struct {
	done chan struct{}
	d    *weekDB
	err  error
	// deleted: deleteWeek ran while the week was being opened; the opener then publishes nothing.
	deleted bool
	closes  uint64 // h.closes when the opening began
}

// week returns the open database of a week. Without create, a week whose
// file does not exist gives nil, nil. The opening and the migration of a week run outside h.mu, so that a
// large conversion does not freeze weekList, Weeks or the reads of the other weeks: the first caller does
// the work, the others wait for it or for their context (the migration goes on). A failed opening is not
// kept: the next call tries again.
func (h *History) week(ctx context.Context, wk Week, create bool) (*weekDB, error) {
	h.mu.Lock()
	if d, ok := h.weeks[wk.Key]; ok {
		h.mu.Unlock()
		return d, nil
	}
	if o, ok := h.opening[wk.Key]; ok {
		wait := h.waitHook
		h.mu.Unlock()
		if wait != nil {
			wait(wk.Key)
		}
		select {
		case <-o.done:
			return weekOrGone(o.d, o.err, create)
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}
	path := filepath.Join(h.dir, wk.Key+".db")
	_, statErr := os.Stat(path)
	if !create && statErr != nil {
		h.mu.Unlock()
		if errors.Is(statErr, fs.ErrNotExist) {
			return nil, nil
		}
		return nil, statErr
	}
	fresh := create && errors.Is(statErr, fs.ErrNotExist)
	o := &opening{done: make(chan struct{}), closes: h.closes}
	if h.opening == nil {
		h.opening = map[string]*opening{}
	}
	h.opening[wk.Key] = o
	hook := h.openHook
	h.mu.Unlock()

	if hook != nil {
		hook(wk.Key)
	}
	d, err := openWeek(ctx, path, wk, fresh)

	h.mu.Lock()
	delete(h.opening, wk.Key)
	if o.deleted {
		// The retention removed the week during its opening: close the database, leave no file (the opening may
		// have recreated it), and answer "no week", also when the opening failed on the file removed under it.
		if err == nil {
			d.close()
		}
		h.removeFiles(path)
		d, err = nil, nil
	} else if err == nil && h.closes != o.closes {
		// Close came during the opening: nothing is left to hold the database.
		d.close()
		d, err = nil, errors.New("history closed")
	}
	if err == nil && d != nil {
		h.weeks[wk.Key] = d
		i := sort.Search(len(h.keys), func(i int) bool { return h.keys[i].FromMs >= wk.FromMs })
		if i == len(h.keys) || h.keys[i].Key != wk.Key {
			h.keys = append(h.keys, Week{})
			copy(h.keys[i+1:], h.keys[i:])
			h.keys[i] = wk
		}
	}
	o.d, o.err = d, err
	h.mu.Unlock()
	close(o.done)
	return weekOrGone(d, err, create)
}

// weekOrGone: a week removed by the retention during its opening reads as "no week" (nil, nil), which a
// reader expects; a writer (create) expects a database and gets an error instead.
func weekOrGone(d *weekDB, err error, create bool) (*weekDB, error) {
	if d == nil && err == nil && create {
		return nil, errors.New("week removed by the retention during its opening")
	}
	return d, err
}

// openWeek opens the two pools of a week file and migrates it.
func openWeek(ctx context.Context, path string, wk Week, fresh bool) (*weekDB, error) {
	w, err := OpenDB(path, true)
	if err != nil {
		return nil, err
	}
	if err := migrateWeek(ctx, w, fresh); err != nil {
		w.Close()
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	r, err := OpenDB(path, false)
	if err != nil {
		w.Close()
		return nil, err
	}
	return &weekDB{Week: wk, w: w, r: r}, nil
}

// migrateWeek brings the file of a week to the last step of its schema. It runs whole whatever the caller
// does: the conversion of a large file freezes the captures and the reads that wait for this week, so a
// screen left or a read bounded in time that cancelled it would undo all of it, and the next read would start
// again from zero. The copy of a step sorts the whole file, blobs included: its temporary tables go on disk
// for its duration (as vacuum does), not in memory where they would cost as much as the file.
func migrateWeek(ctx context.Context, w *sql.DB, fresh bool) error {
	ctx = context.WithoutCancel(ctx)
	// The writing pool holds one connection: the same one serves the three calls.
	if _, err := w.ExecContext(ctx, `PRAGMA temp_store = FILE`); err != nil {
		return err
	}
	err := Migrate(ctx, w, weekSchema)
	if err == nil && fresh {
		// v33, E4: GroupsSeen reads the groups that existed in a period from this index alone (the table is not visited).
		// Made for a week just created only: building it on a large old week at its first opening would freeze the
		// reads that wait for it, and the weeks without it are read by the table. A failure leaves the week readable.
		_, _ = w.ExecContext(ctx, `CREATE INDEX IF NOT EXISTS group_iv_span ON group_iv (name, valid_from, valid_to)`)
	}
	if _, e := w.ExecContext(ctx, `PRAGMA temp_store = MEMORY`); e != nil && err == nil {
		err = e
	}
	return err
}

// weeksBetween returns the existing weeks overlapping [from, to] (ms),
// oldest first.
func (h *History) weeksBetween(ctx context.Context, from, to int64) ([]*weekDB, error) {
	var out []*weekDB
	for _, wk := range h.weekList() {
		if wk.ToMs <= from || wk.FromMs > to {
			continue
		}
		d, err := h.week(ctx, wk, false)
		if err != nil {
			return nil, err
		}
		if d != nil {
			out = append(out, d)
		}
	}
	return out, nil
}

// removeFiles removes a week file and its journals; the failure of one is not reported (deleteWeek reports its own).
func (h *History) removeFiles(path string) {
	for _, f := range []string{path, path + "-wal", path + "-shm"} {
		_ = os.Remove(f)
	}
}

// deleteWeek closes a week and removes its files. A week being opened (see week) is not waited for: it is marked
// deleted, and its opener closes the database it opened, removes what it recreated and publishes nothing (the
// reader gets "no week"). With the archive cut (keepsEvents false) nothing serializes a reader and the retention.
func (h *History) deleteWeek(wk Week) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	if d, ok := h.weeks[wk.Key]; ok {
		d.close()
		delete(h.weeks, wk.Key)
	}
	if o, ok := h.opening[wk.Key]; ok {
		o.deleted = true
	}
	path := filepath.Join(h.dir, wk.Key+".db")
	for _, f := range []string{path, path + "-wal", path + "-shm"} {
		if err := os.Remove(f); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return err
		}
	}
	for i, k := range h.keys {
		if k.Key == wk.Key {
			h.keys = append(h.keys[:i], h.keys[i+1:]...)
			break
		}
	}
	return nil
}

// WeekInfo describes one week file.
type WeekInfo struct {
	Week
	SizeBytes int64 `json:"size_bytes"` // database + WAL
}

// Weeks lists the week files, oldest first, with their size on disk.
func (h *History) Weeks() []WeekInfo {
	var out []WeekInfo
	for _, wk := range h.weekList() {
		path := filepath.Join(h.dir, wk.Key+".db")
		var size int64
		for _, f := range []string{path, path + "-wal"} {
			if st, err := os.Stat(f); err == nil {
				size += st.Size()
			}
		}
		out = append(out, WeekInfo{Week: wk, SizeBytes: size})
	}
	return out
}

// --- in-memory mirror ------------------------------------------------------------

type brokerIV struct {
	since  int64
	host   string
	port   int32
	rack   string
	config map[string]string
	readAt int64 // when config was last read: see configSince
}

type quorumIV struct {
	since             int64
	leader, epoch     int32
	voters, observers string
}

type topicIV struct {
	since      int64
	id         string
	internal   bool
	partitions int32
	minISR     int32
	config     map[string]string
	unread     bool  // its configuration has not come yet
	readAt     int64 // when config was last read: see configSince
	parts      map[int32]*partIV
}

type partIV struct {
	since                                    int64
	leader, epoch                            int32
	replicas, isr, offline, adding, removing []int32
}

type groupIV struct {
	since                        int64
	state, typ, protoType, proto string
	coordinator                  int32
	members                      string // canonical JSON, "" when none
}

type logdirKey struct {
	broker int32
	dir    string
}

type logdirVal struct {
	ts                  int64
	total, usable, used int64 // -1: unknown
}

type replicaKey struct {
	topic             string
	partition, broker int32
}

// cstate mirrors the open intervals and the last metrics of the cluster.
type cstate struct {
	week       *weekDB // week of the last record (nil: no history yet)
	lastTs     int64   // last capture of any status
	lastSeenTs int64   // last non-failed capture: ts_lo of the events
	configAt   int64   // last full reading of the topics, for the sources that date no reading; 0 after a restart
	movesAt    int64   // last successful reading of the moves in progress, for the sources that date it; kept in meta
	keptAll    bool    // the brokers were stored with every setting away from its default (keptConfig); kept in meta
	runsSaved  string  // the runs as last written in meta, and the week that holds them: written again only when they change
	runsWeek   string
	// absentSince: for a topic held open while a capture lacks it (Exact.HoldAbsent), the last capture that saw it; kept in meta (absent_since)
	absentSince map[string]int64
	absentSaved string
	absentWeek  string
	kafkaID     string               // cluster id reported by Kafka
	metaPos     MetaPos              // where the reader of the log of metadata stood at the last capture; kept in meta
	partial     bool                 // the last capture was partial
	runs        map[int32]*brokerRun // the last run of each broker (history_runs.go); kept in meta (broker_runs)

	brokers map[int32]*brokerIV
	stale   map[int32]source.Stale // the brokers set aside, as the last capture noted them
	quorum  *quorumIV
	topics  map[string]*topicIV
	groups  map[string]*groupIV
	// unlisted holds the groups that a complete reading lacks and that are not closed yet (memory only).
	unlisted map[string]unlistedGroup
	flight   map[string]int64 // groups seen in the middle of a rebalance that the stream tells: when first
	logdirs  map[logdirKey]*logdirVal
	replicas map[replicaKey]int64 // last written size
	dirsOff  map[logdirKey]bool   // the log directories told offline and not yet told back (history_logdir.go)
}

// unlistedGroup is a group that a reading lacks: the complete readings without it that it still takes before it is closed,
// and the last capture that saw it (the lower bound of its deletion; after a restart, the last capture).
type unlistedGroup struct {
	left  int
	since int64
}

func newCState() *cstate {
	return &cstate{absentSince: map[string]int64{}, runs: map[int32]*brokerRun{}, brokers: map[int32]*brokerIV{}, stale: map[int32]source.Stale{}, topics: map[string]*topicIV{}, groups: map[string]*groupIV{}, flight: map[string]int64{}, unlisted: map[string]unlistedGroup{},
		logdirs: map[logdirKey]*logdirVal{}, replicas: map[replicaKey]int64{}, dirsOff: map[logdirKey]bool{}}
}

// counts computes the health counters of the mirror, with the rules of
// source.Topology.Counts: what a capture reports is the state it leaves,
// including what a partial reading did not close.
func (cs *cstate) counts() source.Counts {
	c := source.Counts{Brokers: len(cs.brokers), Topics: len(cs.topics), Groups: len(cs.groups)}
	for _, tv := range cs.topics {
		for _, p := range tv.parts {
			c.Partitions++
			c.Replicas += len(p.replicas)
			switch {
			case p.leader < 0:
				c.Offline++
			case (source.Partition{Replicas: p.replicas, ISR: p.isr, Adding: p.adding}).UnderReplicated():
				c.UnderReplicated++
			}
			if p.leader >= 0 && tv.minISR > 0 && int32(len(p.isr)) < tv.minISR {
				c.UnderMinISR++
			}
		}
	}
	return c
}

// state returns the mirror, reloading it from disk after a failed write.
func (h *History) state(ctx context.Context) (*cstate, error) {
	if h.cs != nil {
		return h.cs, nil
	}
	cs, err := h.load(ctx)
	if err != nil {
		return nil, err
	}
	h.cs = cs
	return cs, nil
}

// ClusterChangedError says that Kafka answered for another cluster than the one the base keeps:
// the history of the first must not take the readings of the second.
type ClusterChangedError struct{ Expected, Received string }

func (e *ClusterChangedError) Error() string {
	return fmt.Sprintf("the cluster answers for the id %q, the history keeps %q", e.Received, e.Expected)
}

// KafkaID gives the cluster id that the history keeps, the one Kafka gave at the first contact: empty
// as long as no capture has carried one (an empty base, or a cluster that gives none). Once there is one it never
// changes, so it is held in memory: the call reads no database and waits for no ingestion, purge or compaction (every
// check of the guard of the collector asks for it). Until then the mirror is read, as ingestion does.
func (h *History) KafkaID(ctx context.Context) (string, error) {
	if id := h.kept.Load(); id != nil {
		return *id, nil
	}
	h.imu.Lock()
	defer h.imu.Unlock()
	cs, err := h.state(ctx)
	if err != nil {
		return "", err
	}
	h.noteKept(cs.kafkaID)
	return cs.kafkaID, nil
}

// noteKept holds the id the history keeps once it is in the database (opened with it, or committed by an ingestion). An empty
// one says nothing, and one held is never replaced.
func (h *History) noteKept(id string) {
	if id != "" {
		h.kept.CompareAndSwap(nil, &id)
	}
}

// --- helpers ---------------------------------------------------------------------

const hourMs = int64(time.Hour / time.Millisecond)

// jsonMap encodes a configuration map canonically (sorted keys); "" when empty.
func jsonMap(m map[string]string) string {
	if len(m) == 0 {
		return ""
	}
	b, _ := json.Marshal(m)
	return string(b)
}

// parseMap decodes jsonMap; nil when empty.
func parseMap(s string) map[string]string {
	if s == "" {
		return nil
	}
	var m map[string]string
	if json.Unmarshal([]byte(s), &m) != nil || len(m) == 0 {
		return nil
	}
	return m
}

// jsonMembers encodes the members of a group canonically (sorted by ID,
// assignments with sorted keys); "" when none. The epoch of a member and its target assignment (Kafka 4.x)
// are left out: they move at each reconciliation and would open an interval each time.
func jsonMembers(members []source.Member) string {
	if len(members) == 0 {
		return ""
	}
	m := append([]source.Member(nil), members...)
	sort.Slice(m, func(i, j int) bool { return m[i].ID < m[j].ID })
	for i := range m {
		m[i].MemberEpoch, m[i].Target = nil, nil
	}
	b, _ := json.Marshal(m)
	return string(b)
}

func parseMembers(s string) []source.Member {
	if s == "" {
		return nil
	}
	var m []source.Member
	if json.Unmarshal([]byte(s), &m) != nil || len(m) == 0 {
		return nil
	}
	return m
}

// joinInt32 writes a list as "1,2,3"; "" when empty.
func joinInt32(v []int32) string {
	if len(v) == 0 {
		return ""
	}
	b := make([]byte, 0, len(v)*3)
	for i, x := range v {
		if i > 0 {
			b = append(b, ',')
		}
		b = strconv.AppendInt(b, int64(x), 10)
	}
	return string(b)
}

// splitInt32 reads joinInt32; nil when empty.
func splitInt32(s string) []int32 {
	if s == "" {
		return nil
	}
	out := make([]int32, 0, 3)
	for len(s) > 0 {
		var part string
		if i := strings.IndexByte(s, ','); i >= 0 {
			part, s = s[:i], s[i+1:]
		} else {
			part, s = s, ""
		}
		if n, err := strconv.Atoi(part); err == nil {
			out = append(out, int32(n))
		}
	}
	return out
}

// diffInt32 returns the elements of a that are not in b, in a's order.
func diffInt32(a, b []int32) []int32 {
	var out []int32
	for _, x := range a {
		found := false
		for _, y := range b {
			if x == y {
				found = true
				break
			}
		}
		if !found {
			out = append(out, x)
		}
	}
	return out
}

func cloneInt32(v []int32) []int32 {
	if len(v) == 0 {
		return nil
	}
	return append([]int32(nil), v...)
}

// orEmpty gives an empty list instead of nil, for JSON: an empty ISR is
// [], not null.
func orEmpty(v []int32) []int32 {
	if v == nil {
		return []int32{}
	}
	return v
}

func boolInt(b bool) int {
	if b {
		return 1
	}
	return 0
}

// nullNeg maps a negative (unknown) value to NULL.
func nullNeg(v int64) any {
	if v < 0 {
		return nil
	}
	return v
}

func orNeg(v sql.NullInt64) int64 {
	if !v.Valid {
		return -1
	}
	return v.Int64
}

// --- state cache ------------------------------------------------------------------

// stateCache is a small LRU of reconstructed topologies by capture date.
type stateCache struct {
	mu    sync.Mutex
	max   int
	items map[int64]*list.Element
	order *list.List
}

type stateEntry struct {
	ts   int64
	topo *source.Topology
}

func newStateCache(max int) *stateCache {
	return &stateCache{max: max, items: map[int64]*list.Element{}, order: list.New()}
}

func (c *stateCache) get(ts int64) *source.Topology {
	c.mu.Lock()
	defer c.mu.Unlock()
	if el, ok := c.items[ts]; ok {
		c.order.MoveToFront(el)
		return el.Value.(*stateEntry).topo
	}
	return nil
}

func (c *stateCache) put(ts int64, topo *source.Topology) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if el, ok := c.items[ts]; ok {
		el.Value.(*stateEntry).topo = topo
		c.order.MoveToFront(el)
		return
	}
	c.items[ts] = c.order.PushFront(&stateEntry{ts: ts, topo: topo})
	for c.order.Len() > c.max {
		last := c.order.Back()
		c.order.Remove(last)
		delete(c.items, last.Value.(*stateEntry).ts)
	}
}

func (c *stateCache) clear() {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.items = map[int64]*list.Element{}
	c.order.Init()
}

// SetGapOver sets the delay over which two consecutive captures stand for a stop of the collection: a
// capture that comes later than d after the one before writes an EvCollectionGap, and the timeline of
// the past says "unknown" between the two. The collector gives a few intervals; zero tells none.
func (h *History) SetGapOver(d time.Duration) { h.gapOver.Store(d.Milliseconds()) }

// DeclareGap asks that the next line stored, a capture or a failure, tell a stop of the collection from the last
// line stored to itself, whatever gapOver says: the caller knows the collection stopped (the history was
// suspended on purpose) and no delay is long enough to tell it. It is told once, and only when the transaction
// commits: a write that fails or says ErrSuspended leaves the request for the next one. With no line stored
// before there is nothing to bracket: nothing is written and the request falls. It is meant to be called while
// no write is running (the history suspended), and a request made during the transaction that serves another may
// be lost with it.
func (h *History) DeclareGap() { h.gapDue.Store(true) }
