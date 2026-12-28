package clusters

import (
	"bytes"
	"cmp"
	"context"
	"encoding/hex"
	"encoding/json"
	"errors"
	"math"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"sync/atomic"
	"time"
	"unicode/utf8"

	"koncierge/internal/api"
	"koncierge/internal/auth"
	"koncierge/internal/collector"
	"koncierge/internal/diag"
	"koncierge/internal/jsonindent"
	"koncierge/internal/kafkaclient"
	"koncierge/internal/offsetstream"
	"koncierge/internal/registry/decode"
	kshape "koncierge/internal/shape"
	"koncierge/internal/source"
)

// Bounds of a reading: a page of messages must not read a whole topic, and a
// filter that finds nothing must stop by itself and say where it stopped.
const (
	// The page of a reading is the blocks of the screen, 100, 500 or 1,000 messages
	// (any number up to the greatest is taken), 100 by default.
	defaultMessages = 100
	maxMessages     = 1000
	// maxReadBytes bounds what a reading keeps, counted on the bytes that Kafka gave
	// (keys, values and headers, before any decoding): a page of 1,000 messages of
	// 1 MiB is not a page. The message that would cross it is left to the next page,
	// except when it is the first one, which a page always gives.
	maxReadBytes = 8 << 20
	maxScanned   = 200_000
	// maxShown cuts a value for display; the message itself is not changed.
	maxShown = 64 << 10
	// maxLogGroups bounds the markers on the log of a topic.
	maxLogGroups = 20
	// maxLogPartitions bounds the partitions asked by name, whose log gives every group.
	maxLogPartitions = 100
	// The bounds of an export, which chains the pages of a reading in one request: the
	// messages it keeps, the size of its answer in JSON (to one message) and its time.
	exportMessages = 10_000
	exportBytes    = 50 << 20
	exportBudget   = 2 * time.Minute
)

// scanBudget is how long a reading of messages may take; a variable so that a test can lengthen it under load.
var scanBudget = 5 * time.Second

// registerMessages adds the routes of the contents and configurations.
func registerMessages(s *api.Server, h *handlers) {
	s.Handle("GET /api/v1/clusters/{id}/topics/{name}/log", api.Reader, h.topicLog)
	// While the masking rules are not in force (the repair mode) none of them answers: see WhenMaskingHolds.
	s.Handle("GET /api/v1/clusters/{id}/topics/{name}/messages", api.Reader, s.WhenMaskingHolds(h.messages))
	s.Handle("GET /api/v1/clusters/{id}/topics/{name}/messages/estimate", api.Reader, h.estimate)
	// The batches: the GET gives what was kept and asks nothing of the cluster; the POST reads it, and is closed with the other readings.
	s.Handle("GET /api/v1/clusters/{id}/topics/{name}/batches", api.Reader, h.batchesGet)
	s.Handle("POST /api/v1/clusters/{id}/topics/{name}/batches", api.Reader, s.WhenMaskingHolds(h.batchesPost))
	s.Handle("GET /api/v1/clusters/{id}/topics/{name}/messages/progress", api.Reader, s.WhenMaskingHolds(h.progress))
	s.Handle("DELETE /api/v1/clusters/{id}/topics/{name}/messages/running/{run}", api.Reader, s.WhenMaskingHolds(h.stopReading))
	s.Handle("GET /api/v1/clusters/{id}/topics/{name}/messages/raw", api.Reader, s.WhenMaskingHolds(h.rawDownload))
	s.Handle("GET /api/v1/clusters/{id}/topics/{name}/messages/export", api.Reader, s.WhenMaskingHolds(h.messagesExport))
	s.Handle("POST /api/v1/clusters/{id}/topics/{name}/messages/export/selection", api.Reader, s.WhenMaskingHolds(h.exportSelection))
	s.Handle("GET /api/v1/clusters/{id}/topics/{name}/tail", api.Reader, s.WhenMaskingHolds(h.tail))
	// The comparison of the forms and the saved readings: the same closing, 503 in the repair mode.
	base := "/api/v1/clusters/{id}/topics/{name}/messages/"
	s.Handle("GET "+base+"analysis", api.Reader, s.WhenMaskingHolds(h.analysisGet))
	s.Handle("POST "+base+"keys", api.Reader, s.WhenMaskingHolds(h.keysPost))
	s.Handle("GET "+base+"readings", api.Reader, s.WhenMaskingHolds(h.readingsList))
	s.Handle("POST "+base+"readings", api.Reader, s.WhenMaskingHolds(h.readingsPost))
	s.Handle("PUT "+base+"readings/{reading}", api.Reader, s.WhenMaskingHolds(h.readingsPut))
	s.Handle("DELETE "+base+"readings/{reading}", api.Reader, s.WhenMaskingHolds(h.readingsDelete))
	s.Handle("GET /api/v1/clusters/{id}/topics/{name}/masking", api.Reader, h.topicMasking)
	registerConfigRoutes(s, h)
	registerChecks(s, h)
}

// canRead says whether the caller may see the contents of the topics: an
// operator of the cluster, or anyone who has a role on it where the cluster
// opens them to the readers.
func (h *handlers) canRead(r *http.Request, c *Cluster) bool { return canReadAs(h.s.User(r), c) }

// canReadAs is canRead for a caller that is already known.
func canReadAs(u auth.User, c *Cluster) bool {
	return c.Cfg.MessagesEnabled() && u.RoleOn(c.Cfg.ID) != auth.RoleNone && (u.RoleOn(c.Cfg.ID) == auth.RoleOperator || c.Cfg.MessagesOpenToReaders())
}

// logGroup is the position of a group on a partition.
type logGroup struct {
	Group  string `json:"group"`
	Offset int64  `json:"offset"`
	Lag    int64  `json:"lag"`
	Active bool   `json:"active"`
	// Behind is the age (ms) of the oldest message not read: 0 when nothing waits, null when it is not dated or the view is at a date.
	Behind *int64 `json:"behind"`
	// Given only when the partitions are asked by name. Rate is what the group reads of the partition (msg/s), absent when not
	// measured; Member (the client.id), Host and Rack (client.rack) are those of the member that holds it; WaitMs is how long it
	// takes to read what waits at that rate.
	Rate   *float64 `json:"rate,omitempty"`
	Member string   `json:"member,omitempty"`
	Host   string   `json:"host,omitempty"`
	Rack   string   `json:"rack,omitempty"`
	WaitMs *int64   `json:"wait_ms,omitempty"`
	held   bool
	noEnd  bool // the end of the partition is not known, and so neither is Lag
}

// MarshalJSON leaves lag out where it is not known: 0 would read "up to date".
func (g logGroup) MarshalJSON() ([]byte, error) {
	type plain logGroup
	out := struct {
		plain
		Lag *int64 `json:"lag,omitempty"`
	}{plain: plain(g)}
	if !g.noEnd {
		out.Lag = &g.Lag
	}
	return json.Marshal(out)
}

// logPartition is the extent of a partition with the groups on it.
type logPartition struct {
	Partition int32      `json:"partition"`
	Start     *int64     `json:"start,omitempty"`
	End       *int64     `json:"end,omitempty"`
	Groups    []logGroup `json:"groups"`
}

// topicLog gives the extent of each partition and where the groups stand:
// what the strip of the log draws. It shows no content.
func (h *handlers) topicLog(w http.ResponseWriter, r *http.Request) {
	c, ok := h.cluster(w, r)
	if !ok {
		return
	}
	v, ok := h.resolve(w, r, c)
	if !ok {
		return
	}
	tp := v.Topology.Topic(r.PathValue("name"))
	if tp == nil {
		h.s.Fail(w, r, api.NotFound("unknown topic"))
		return
	}
	named := r.URL.Query().Has("partition")
	partitions := tp.Partitions
	if named {
		var err error
		if partitions, err = logPartitions(tp, r.URL.Query().Get("partition")); err != nil {
			h.s.Fail(w, r, err)
			return
		}
	}
	in, err := c.input(r.Context(), v)
	if err != nil {
		h.s.Fail(w, r, err)
		return
	}
	var names []string
	waiting := map[string]int64{}
	for _, g := range in.Lags {
		if g.Topic == tp.Name {
			names = append(names, g.Group)
			waiting[g.Group] = g.Lag
		}
	}
	// A group with no position here (a share group never has one) is not listed, so it takes no place in the cut.
	names = slices.DeleteFunc(names, func(name string) bool {
		if !v.Live {
			g := v.Topology.Group(name)
			return g != nil && g.Type == "share"
		}
		s := v.Snapshot.Offsets
		return s == nil || !slices.ContainsFunc(partitions, func(p source.Partition) bool {
			_, ok := s.Commits[name][tp.Name][p.ID]
			return ok
		})
	})
	// The most behind first, so that the cut keeps them.
	slices.SortFunc(names, func(a, b string) int { return cmp.Or(cmp.Compare(waiting[b], waiting[a]), cmp.Compare(a, b)) })
	var behindOf func(group, topic string, p int32) (int64, bool)
	if v.Live && v.Snapshot.Offsets != nil {
		behindOf = c.behindOf(v)
	}
	total := len(names)
	if !named {
		names = names[:min(total, maxLogGroups)]
	}
	// At a date, every series of the strip in one reading per kind.
	var ends, starts, commits map[string]int64
	if !v.Live {
		keys := partitionKeys(&source.Topic{Name: tp.Name, Partitions: partitions})
		ends = h.pastValues(r.Context(), c, collector.KindEnd, keys, v.At)
		starts = h.pastValues(r.Context(), c, collector.KindStart, keys, v.At)
		var commitKeys []string
		for _, name := range names {
			for i := range partitions {
				commitKeys = append(commitKeys, source.CommitKey(name, tp.Name, partitions[i].ID))
			}
		}
		commits = h.pastValues(r.Context(), c, collector.KindCommit, commitKeys, v.At)
	}
	out := make([]logPartition, 0, len(partitions))
	for i := range partitions {
		p := logPartition{Partition: partitions[i].ID, Groups: []logGroup{}}
		key := source.PartitionKey(tp.Name, p.Partition)
		if s := v.Snapshot.Offsets; v.Live && s != nil {
			if e, ok := s.End[tp.Name][p.Partition]; ok {
				p.End = &e
			}
			if b, ok := s.Start[tp.Name][p.Partition]; ok {
				p.Start = &b
			}
		} else if !v.Live {
			if e, ok := ends[key]; ok {
				p.End = &e
			}
			if b, ok := starts[key]; ok {
				p.Start = &b
			}
		}
		for _, name := range names {
			var commit int64
			var found bool
			if s := v.Snapshot.Offsets; v.Live && s != nil {
				commit, found = s.Commits[name][tp.Name][p.Partition]
			} else if !v.Live {
				commit, found = commits[source.CommitKey(name, tp.Name, p.Partition)]
			}
			if !found {
				continue
			}
			g := logGroup{Group: name, Offset: commit, noEnd: p.End == nil}
			if p.End != nil && *p.End > commit {
				g.Lag = *p.End - commit
			}
			g.Active = diag.GroupReads(v.Topology.Group(name), in.Manual)
			if behindOf != nil && p.End != nil {
				if age, ok := behindOf(name, tp.Name, p.Partition); ok {
					g.Behind = &age
				}
			}
			p.Groups = append(p.Groups, g)
		}
		out = append(out, p)
	}
	if named {
		if err := addReaders(r.Context(), c, v, tp.Name, out); err != nil {
			h.s.Fail(w, r, err)
			return
		}
	}
	var offsetsAt int64
	incomplete := false
	if v.Live && v.Snapshot.Offsets != nil {
		offsetsAt, incomplete = v.Snapshot.Offsets.At, groupsMissing(v.Snapshot)
	}
	api.WriteJSON(w, http.StatusOK, struct {
		At          int64          `json:"at"`
		Live        bool           `json:"live"`
		Partitions  []logPartition `json:"partitions"`
		GroupsTotal int            `json:"groups_total"`
		// Readable says whether this caller may open the contents.
		Readable bool `json:"readable"`
		Enabled  bool `json:"enabled"`
		// OffsetsAt is when the offsets were read, which Behind is counted from: live only.
		OffsetsAt        int64 `json:"offsets_at,omitempty"`
		GroupsIncomplete bool  `json:"groups_incomplete,omitempty"`
	}{v.At, v.Live, out, total, h.canRead(r, c), c.Cfg.MessagesEnabled(), offsetsAt, incomplete})
}

// logPartitions gives the partitions of the topic that a list such as "3,7" names, in the order of the topic.
func logPartitions(tp *source.Topic, list string) ([]source.Partition, error) {
	wanted := map[int32]bool{}
	for _, s := range strings.Split(list, ",") {
		id, err := strconv.ParseInt(s, 10, 32)
		if err != nil || !slices.ContainsFunc(tp.Partitions, func(p source.Partition) bool { return p.ID == int32(id) }) {
			return nil, api.BadRequest("partition is a list of partitions of the topic, such as 3,7")
		}
		wanted[int32(id)] = true
	}
	if len(wanted) > maxLogPartitions {
		return nil, api.BadRequest("partition names " + strconv.Itoa(maxLogPartitions) + " partitions at most")
	}
	return slices.DeleteFunc(slices.Clone(tp.Partitions), func(p source.Partition) bool { return !wanted[p.ID] }), nil
}

// addReaders completes the positions of the log with who holds each partition, at what pace it is read and how long
// what waits takes to read. The pace is that of the group over the last minutes (Snapshot.ConsumeRate), measured live only.
func addReaders(ctx context.Context, c *Cluster, v *view, topic string, partitions []logPartition) error {
	// The positions of each group, and where each one stands in the answer.
	where := map[string][]*logGroup{}
	positions := map[string][]positionOut{}
	for i := range partitions {
		for j := range partitions[i].Groups {
			g, id := &partitions[i].Groups[j], partitions[i].Partition
			po := positionOut{Topic: topic, Partition: id}
			if v.Live {
				if rate, ok := v.Snapshot.ConsumeRate(g.Group, topic, id); ok {
					po.Rate = &rate
				}
			}
			where[g.Group] = append(where[g.Group], g)
			positions[g.Group] = append(positions[g.Group], po)
		}
	}
	for name, at := range positions {
		g := v.Topology.Group(name)
		if g == nil {
			continue
		}
		holders := map[int32]source.Member{}
		for _, m := range g.Members {
			for _, id := range m.Assigned[topic] {
				holders[id] = m
			}
		}
		for i, po := range at {
			out := where[name][i]
			out.Rate = po.Rate
			m, held := holders[po.Partition]
			if held {
				out.held, out.Member, out.Host, out.Rack = true, m.ClientID, diag.CleanHost(m.ClientHost), m.Rack
			}
		}
	}
	for i := range partitions {
		if partitions[i].End == nil { // what waits is not known
			continue
		}
		for j := range partitions[i].Groups {
			g := &partitions[i].Groups[j]
			switch {
			case g.Lag == 0:
				g.WaitMs = new(int64)
			case g.held && g.Rate != nil && *g.Rate > 0:
				wait := int64(float64(g.Lag) / *g.Rate * 1000)
				g.WaitMs = &wait
			}
		}
	}
	return nil
}

// knownTopic fails the request when the latest reading does not know the topic.
func (h *handlers) knownTopic(w http.ResponseWriter, r *http.Request, c *Cluster, name string) bool {
	if topo := c.coll.Latest().Topology; topo != nil && topo.Topic(name) == nil {
		h.s.Fail(w, r, api.NotFound("unknown topic"))
		return false
	}
	return true
}

// shownValue is a key or a value made fit for a screen.
type shownValue struct {
	Text string `json:"text"`
	// Format is json, text, binary (shown in hexadecimal) or empty for none.
	Format string `json:"format,omitempty"`
	// Size is the size of the original, in bytes.
	Size      int  `json:"size"`
	Truncated bool `json:"truncated,omitempty"`
	// Unindented says that a JSON nested deeper than jsonindent.MaxDepth is shown compact, as written,
	// and as text: nothing of it is cut for that (Truncated says what is cut).
	Unindented bool `json:"unindented,omitempty"`
	// AsFailed says that the caller asked for a format (key_as, value_as) that this key or value does not fit: it is shown as it is.
	AsFailed bool `json:"as_failed,omitempty"`
	// Schema says which schema of the registry it was decoded with; Format is json then.
	Schema *shownSchema `json:"schema,omitempty"`
	// Undecoded says why a value that has the header of the registry is shown
	// in hexadecimal.
	Undecoded string `json:"undecoded,omitempty"`
	// UndecodedWhy says whose the failure is, for the interface to say it in its language: "registry" when the Schema
	// Registry could not be reached, did not answer or ran out of time (reading again may work), "message" when the
	// message or its schema are to blame (an identifier the registry does not know, bytes that do not fit): reading again
	// changes nothing. Undecoded keeps the English sentence. Set with Undecoded.
	UndecodedWhy string `json:"undecoded_why,omitempty"`
	// Reason is set on a value that the masking hid whole for want of a way to reach
	// the field a rule aims at (undecodable): Text is then the mask alone, as text.
	Reason string `json:"reason,omitempty"`
}

// show prepares bytes for display: indented when it is JSON, as text when it
// is valid text, in hexadecimal otherwise. It is how a cluster without a Schema
// Registry shows everything; with one, see decodes first.
func show(b []byte) shownValue {
	out := shownValue{Size: len(b)}
	if b == nil {
		return out
	}
	if len(b) > maxShown {
		b, out.Truncated = b[:maxShown], true
	}
	// A cut may split the last character: text is judged without it, so that
	// a long binary value still shows in hexadecimal.
	judged := b
	if out.Truncated {
		for i := len(b) - 1; i >= 0 && i >= len(b)-utf8.UTFMax; i-- {
			if utf8.RuneStart(b[i]) {
				if !utf8.FullRune(b[i:]) {
					judged = b[:i]
				}
				break
			}
		}
	}
	switch {
	case !utf8.Valid(judged):
		out.Format, out.Text = "binary", hex.Dump(b[:min(len(b), 4096)])
	case json.Valid(b) && len(bytes.TrimSpace(b)) > 0 && strings.ContainsAny(string(b[:1]), "{["):
		if text, deep, ok := jsonindent.Indent(b); ok {
			out.Format, out.Text = "json", text
			if deep {
				// Shown as it is written, compact and as text: the screen would not draw it as a tree either.
				// Nothing is cut: b holds at most maxShown bytes.
				out.Format, out.Unindented = "text", true
			} else {
				out.cut()
			}
			break
		}
		fallthrough
	default:
		out.Format, out.Text = "text", strings.ToValidUTF8(string(b), "�")
	}
	return out
}

// messageOut is one message.
type messageOut struct {
	Partition int32             `json:"partition"`
	Offset    int64             `json:"offset"`
	Timestamp int64             `json:"timestamp"`
	Key       shownValue        `json:"key"`
	Value     shownValue        `json:"value"`
	Headers   map[string]string `json:"headers,omitempty"`
	// Size is the size of the whole message, decompressed: its key, its value and its headers (see recordBytes), the
	// measure that the block "size at least" judges.
	Size int `json:"size,omitempty"`
	// KeyNull and ValueNull say that the message has no key, or no value (a tombstone): not an empty one.
	KeyNull   bool `json:"key_null,omitempty"`
	ValueNull bool `json:"value_null,omitempty"`
	// SchemaID is the identifier of the schema that the header of the value names (see valueSchemaID); left out when the
	// value has none, or when the masking hides it.
	SchemaID *int `json:"schema_id,omitempty"`
	// Meta says how the batch of the message was written (see metaOut); absent when the source does not tell it, and on a bare reading.
	Meta *metaOut `json:"meta,omitempty"`
	// InvalidJSON says where a value that begins like JSON stops being JSON.
	InvalidJSON *jsonFault `json:"invalid_json,omitempty"`
	// Masked lists the fields that the masking hid in this message, for a caller
	// that is not exempted.
	Masked []maskedOut `json:"masked,omitempty"`
	// Cells are the fields of the decoded value, by path, for the table; cellOrder is their order.
	// Left out when the value is not an object, or is cut for the display.
	Cells     map[string]cellOut `json:"cells,omitempty"`
	cellOrder []string
	// form is the form of the value as the caller reads it, and sides what the masking hid whole: the page draws neither (the structure
	// of the reading says them), the export gives none.
	form     *kshape.Form
	sides    maskedSides
	declared *decode.Declared // the names that the schema of the value declares: read by structureOf, then dropped
	// Shape is the index of the shape of the value in the structure of the page, absent when it has no form; ShapeMasked says which
	// sides the masking hid whole (they are not compared).
	Shape       *int     `json:"shape,omitempty"`
	ShapeMasked []string `json:"shape_masked,omitempty"`
	// read is the size of the record as Kafka gave it (see recordBytes): what a reading of every
	// partition counts against its 8 MiB.
	read int
	// Raw is the RAW view, left out when a masking rule aims at the topic (see rawShown).
	Raw *rawOut `json:"raw,omitempty"`
}

func containsFold(hay []byte, needle string) bool {
	return bytes.Contains(bytes.ToLower(hay), []byte(needle))
}

// messageAccess checks that the caller may read the messages of the topic of the
// request and gives the cluster and the topic.
func (h *handlers) messageAccess(w http.ResponseWriter, r *http.Request) (c *Cluster, topic string, ok bool) {
	return h.topicAccess(w, r, true)
}

// topicAccess is messageAccess; needRead false leaves out the right to read the contents, for a route that gives numbers
// already kept (the GET of the batches).
func (h *handlers) topicAccess(w http.ResponseWriter, r *http.Request, needRead bool) (c *Cluster, topic string, ok bool) {
	c, ok = h.cluster(w, r)
	if !ok {
		return nil, "", false
	}
	if !c.Cfg.MessagesEnabled() {
		h.s.Fail(w, r, api.Error(http.StatusForbidden, "messages_disabled", "reading messages is disabled on this cluster"))
		return nil, "", false
	}
	if needRead && !h.canRead(r, c) {
		h.s.Fail(w, r, api.Error(http.StatusForbidden, "forbidden", "reading messages needs the operator role"))
		return nil, "", false
	}
	topic = r.PathValue("name")
	if !h.knownTopic(w, r, c, topic) {
		return nil, "", false
	}
	return c, topic, true
}

// partitionParam gives the partition that the request asks for.
func (h *handlers) partitionParam(w http.ResponseWriter, r *http.Request) (int32, bool) {
	partition64, err := strconv.ParseInt(r.URL.Query().Get("partition"), 10, 32)
	if err != nil || partition64 < 0 {
		h.s.Fail(w, r, api.BadRequest("partition is required"))
		return 0, false
	}
	return int32(partition64), true
}

// partitionRange is the partitions from and to, both included.
type partitionRange struct{ from, to int32 }

// partitionRanges reads a list of numbers and ranges such as "5,8-15". Nothing is unrolled here: a range is two bounds.
func partitionRanges(list string) ([]partitionRange, bool) {
	var out []partitionRange
	for _, item := range strings.Split(list, ",") {
		first, last, ranged := strings.Cut(item, "-")
		if !ranged {
			last = first
		}
		from, err1 := strconv.ParseUint(first, 10, 31)
		to, err2 := strconv.ParseUint(last, 10, 31)
		if err1 != nil || err2 != nil || from > to {
			return nil, false
		}
		out = append(out, partitionRange{int32(from), int32(to)})
	}
	return out, true
}

// idsInRanges gives the ids (sorted) that the ranges hold, or not ok when a bound of a range is not one of them.
func idsInRanges(ranges []partitionRange, ids []int32) ([]int32, bool) {
	for _, r := range ranges {
		_, from := slices.BinarySearch(ids, r.from)
		_, to := slices.BinarySearch(ids, r.to)
		if !from || !to {
			return nil, false
		}
	}
	slices.SortFunc(ranges, func(a, b partitionRange) int { return cmp.Compare(a.from, b.from) })
	var out []int32
	next, reach := 0, int32(-1)
	for _, id := range ids {
		for ; next < len(ranges) && ranges[next].from <= id; next++ {
			reach = max(reach, ranges[next].to)
		}
		if id <= reach {
			out = append(out, id)
		}
	}
	return out, true
}

// partitionList writes sorted ids back as "5,8-15": the same subset is always written the same.
func partitionList(ids []int32) string {
	var out []string
	for i := 0; i < len(ids); {
		j := i
		for j+1 < len(ids) && ids[j+1] == ids[j]+1 {
			j++
		}
		s := strconv.Itoa(int(ids[i]))
		if j > i {
			s += "-" + strconv.Itoa(int(ids[j]))
		}
		out = append(out, s)
		i = j + 1
	}
	return strings.Join(out, ",")
}

// messageTarget is messageAccess for a route that reads one partition: it also gives the partition.
func (h *handlers) messageTarget(w http.ResponseWriter, r *http.Request) (c *Cluster, topic string, partition int32, ok bool) {
	if c, topic, ok = h.messageAccess(w, r); !ok {
		return nil, "", 0, false
	}
	if partition, ok = h.partitionParam(w, r); !ok {
		return nil, "", 0, false
	}
	return c, topic, partition, true
}

// pageSpec is one reading of a page: where to start, the window, the filters, the
// masking of the caller and the bounds of the page. maxBytes, when above 0, stops
// the page once the messages it keeps weigh that much in JSON (the one that crosses
// it is kept).
type pageSpec struct {
	topic     string
	partition int32
	from      int64
	until     *untilBound
	want      filters
	mv        *maskView
	limit     int
	maxBytes  int
	// raw adds the RAW view to each message (see rawShown).
	raw bool
	// cells adds the cells of the table to each message: the page draws them, the export does not give them
	// (the file takes the value), so that they do not count in what the export holds.
	cells bool
	// readCeiling, when above 0, stops the page before the message whose bytes, added
	// to those of the messages kept, would go over it (stopped: bytes). The record is
	// not decoded: the bytes are counted as they come.
	readCeiling int
	// scanCeiling, when above 0, replaces maxScanned: the share of the messages judged that a reading
	// of every partition gives to this one.
	scanCeiling int
	// shared, when not nil, is the messages that a reading of every partition may still judge, in all: each
	// message judged takes one (stopped: scan when none is left), whichever partition reads it.
	shared *atomic.Int64
	// progress, when not nil, counts what the reading does for the screen that watches it.
	progress *partCounters
	// scan, when not nil, reads the partition in place of the source (a Reader that a reading of every
	// partition keeps for its partitions).
	scan scanFunc
	// keep, when not nil, takes the messages kept in place of items: it holds the newest under the ceiling
	// (a reading of last). readCeiling is then 0: the page does not stop on its bytes, the keeper drops.
	keep *newestKeeper
	// visit, when not nil, is the whole of the judgment: the page calls it with each record and its bytes, and neither decodes, filters nor
	// keeps. It says false to stop the page (stopped: visit); limit then counts the records visited.
	visit func(rec source.Record, size int) bool
}

// scanFunc reads a partition from an offset, as Source.Scan does.
type scanFunc func(ctx context.Context, topic string, partition int32, from int64, fn func(source.Record) bool) error

// pageRead is what a reading of a page found. stopped is limit, bytes (maxBytes is
// reached), scan, time, idle (silence), disconnected (the connection was lost after
// messages), connecting (the connection to a broker was not made yet) or end, until;
// cause is what ended a disconnected or connecting page, broker the one that was not
// connected yet. err of readPage is the failure of the reading that no page
// can tell.
type pageRead struct {
	items   []messageOut
	next    int64
	scanned int
	// scannedBytes is the size, decompressed, of the messages judged (see recordBytes), kept or not.
	scannedBytes int
	notJSON      int
	bytes        int
	// read is the size, as Kafka gave it, of the messages kept.
	read    int
	stopped string
	cause   error
	broker  *int32
	// reached is the date of the last message judged, kept or not: the partition is known up to it,
	// when judged says that one was.
	reached int64
	judged  bool
	// stats counts the messages judged: their sizes, their schemas and their dates (see readStats).
	stats *readStats
}

// recordBytes is what a record weighs as Kafka gave it: its key, its value and its headers.
func recordBytes(rec source.Record) int {
	n := len(rec.Key) + len(rec.Value)
	for _, h := range rec.Headers {
		n += len(h.Key) + len(h.Value)
	}
	return n
}

// readPage reads one page of a partition: it stops at the end of the page, of the
// window, of the log, of its budget of messages or of its budget of time (ctx), and
// says which; next is where to go on. It is the reading of /messages and, chained,
// that of the export.
func (h *handlers) readPage(ctx context.Context, c *Cluster, sp pageSpec) (pageRead, error) {
	res := pageRead{items: make([]messageOut, 0, min(sp.limit, maxMessages)), next: sp.from, stopped: "end", stats: newReadStats(sp.mv)}
	res.stats.internal = offsetstream.InternalTopic(sp.topic)
	// ended is the end of ctx met by the page itself: a client gives a whole batch to the
	// callback without a look at the context, so that the page must look, or the messages
	// that follow the fall of its budget would be judged by a registry that cannot answer.
	var ended error
	scan := c.src.Scan
	if sp.scan != nil {
		scan = sp.scan
	}
	err := scan(ctx, sp.topic, sp.partition, sp.from, func(rec source.Record) bool {
		if sp.until != nil && sp.until.reached(rec) {
			// The end of the window, excluded: it wins over the budgets, the page is whole.
			res.stopped = "until"
			res.next = max(res.next, sp.until.stopAt(rec))
			return false
		}
		if (sp.visit == nil && len(res.items) == sp.limit) || (sp.visit != nil && res.scanned == sp.limit) {
			res.stopped = "limit"
			return false
		}
		if sp.maxBytes > 0 && res.bytes >= sp.maxBytes {
			res.stopped = "bytes"
			return false
		}
		size := recordBytes(rec)
		if sp.readCeiling > 0 && len(res.items) > 0 && res.read+size > sp.readCeiling {
			res.stopped = "bytes"
			return false
		}
		if res.scanned == cmp.Or(sp.scanCeiling, maxScanned) {
			res.stopped = "scan"
			return false
		}
		if ended = ctx.Err(); ended != nil {
			// This message is not judged: the page ends on it, and the next one begins with it.
			res.next = rec.Offset
			return false
		}
		if sp.shared != nil && sp.shared.Add(-1) < 0 {
			sp.shared.Add(1)
			res.stopped = "scan"
			return false
		}
		res.scanned++
		res.scannedBytes += size
		res.next = rec.Offset + 1
		if sp.progress != nil {
			sp.progress.scanned.Add(1)
			sp.progress.bytes.Add(int64(size))
		}
		if sp.visit != nil {
			res.reached, res.judged = rec.Timestamp, true
			if !sp.visit(rec, size) {
				res.stopped = "visit"
				return false
			}
			return true
		}
		// A filter looks at the text a message decodes to, where it decodes; only
		// the keys and values that are asked for, or kept, are decoded.
		key, value, ok, notJSON := c.passes(ctx, sp.topic, rec, sp.want, sp.mv)
		if sp.want.any() && (!ok || key.pending || value.pending) {
			if ended = ctx.Err(); ended != nil {
				// The budget fell while the message was judged, and a registry that gets no time
				// to answer is no judge: it is given back to the next page, not dropped, nor
				// shown undecoded for want of time. With no filter nothing is judged, and a message
				// that the registry did not decode is shown undecoded, as it always was: given back,
				// it would be given back again by a registry that stays mute, page after page,
				// with the same next.
				res.scanned--
				if sp.shared != nil {
					sp.shared.Add(1)
				}
				res.next = rec.Offset
				return false
			}
		}
		res.reached, res.judged = rec.Timestamp, true
		res.stats.add(rec, size)
		if !ok {
			if notJSON {
				res.notJSON++
			}
			return true
		}
		headers, hidden := sp.mv.headersOf(rec)
		m := message(rec, key, value, hidden)
		m.read = size
		if len(headers) > 0 {
			m.Headers = headers
		}
		if sp.raw {
			m.Raw = rawOf(rec)
		}
		if sp.cells {
			m.drawCells(value)
			m.sides = sidesOf(key, value, hidden)
			if f, ok := formOf(value, sp.mv); ok {
				m.form = &f
				m.declared = c.schemaDeclares(ctx, value, sp.mv)
			}
		}
		if sp.keep != nil {
			sp.keep.add(m)
		} else {
			res.items = append(res.items, m)
		}
		if sp.progress != nil {
			sp.progress.kept.Add(1)
		}
		res.read += size
		if sp.maxBytes > 0 {
			b, _ := json.Marshal(m)
			res.bytes += len(b) + 1
		}
		return true
	})
	if err == nil {
		err = ended
	}
	switch {
	case err != nil && stoppedByAuthor(ctx):
		// Its author ended it: what it found is given, and next says where it stopped.
		res.stopped = "stopped"
		err = nil
	case errors.Is(err, context.DeadlineExceeded):
		res.stopped = "time"
	case errors.Is(err, kafkaclient.ErrConnecting):
		// The dial of the leader goes on (a firewall that drops the packets): neither the silence
		// of the topic nor a refusal. The page can go on, the next one will see the connection made.
		res.stopped, res.cause = "connecting", err
		if node, ok := kafkaclient.ConnectingBroker(err); ok {
			res.broker = &node
		}
	case errors.Is(err, kafkaclient.ErrScanIdle):
		// Nothing came before the end of the log: a slow leader, or holes
		// left by compaction. Not the end: the page says it can go on.
		res.stopped = "idle"
	case errors.Is(err, kafkaclient.ErrUnreachable) && res.scanned > 0:
		// The connection was lost after messages were read: they are given, and the page can go on
		// from where it stopped; the next page says why it cannot, if it still cannot.
		res.stopped, res.cause = "disconnected", err
	case err != nil:
		return res, err
	}
	return res, nil
}

// messages reads a page of one partition, from an offset or a date, filtered
// on the key and the value; without a partition it reads every one (see messagesAll). It stops at the end of the page, of the log, of
// its budget of messages or of its budget of time, and says which: next is
// where to go on. Every reading goes to the audit trail: the contents of the
// topics are the business data of the teams.
func (h *handlers) messages(w http.ResponseWriter, r *http.Request) {
	c, topic, ok := h.messageAccess(w, r)
	if !ok {
		return
	}
	if !r.URL.Query().Has("partition") {
		h.messagesAll(w, r, c, topic, nil)
		return
	}
	// A list or a range is read as every partition is, merged by date; a single number is read alone.
	if list := r.URL.Query().Get("partition"); strings.ContainsAny(list, ",-") {
		subset, ok := partitionRanges(list)
		if !ok {
			h.s.Fail(w, r, api.BadRequest("partition is a number, or a list of numbers and ranges such as 5,8-15"))
			return
		}
		h.messagesAll(w, r, c, topic, subset)
		return
	}
	partition, ok := h.partitionParam(w, r)
	if !ok {
		return
	}
	if r.URL.Query().Has("cursor") {
		h.s.Fail(w, r, api.BadRequest("cursor goes with no partition: it is the position of a reading of every partition"))
		return
	}
	q := r.URL.Query()
	limit, err := api.IntParam(r, "limit", defaultMessages, 1, maxMessages)
	if err != nil {
		h.s.Fail(w, r, err)
		return
	}
	// The last N offsets are a page of N: what the window holds is read whole.
	last, hasLast, err := lastParam(r)
	if err != nil {
		h.s.Fail(w, r, err)
		return
	}
	if hasLast {
		limit = last
	}
	// Taken before the masking: what a reading keeps of its structure is kept only if the masking did not change meanwhile.
	gone := h.reg.MaskingWatch()
	mv := h.maskView(r, topic)
	ctx, cancel := context.WithTimeout(r.Context(), scanBudget)
	defer cancel()
	ctx, run, end, ok := h.watch(w, r, c, topic, ctx)
	if !ok {
		return
	}
	defer end()
	from, until, err := h.resolveWindow(ctx, r, c, topic, partition)
	if err != nil {
		if stoppedByAuthor(ctx) { // stopped before it began: nothing found
			api.WriteJSON(w, http.StatusOK, messagePage{Items: []messageOut{}, Stopped: "stopped"})
			return
		}
		h.s.Fail(w, r, err)
		return
	}
	want, err := readFilters(q)
	if err != nil {
		h.s.Fail(w, r, err)
		return
	}
	if h.refuseForcedValue(w, r, want, mv, topic) {
		return
	}
	// bare: the page that a person who looks for a message to jump over reads: the offset, the date, the key and the size of the value,
	// never the value, the headers or the other views of it. The reading goes to the audit trail all the same, and says so. It goes with
	// the other parameters (where, last, id): the filters judge the message, then the value is taken away.
	bare := q.Get("bare") == "true"
	pc := run.part(partition)
	if pc != nil && until != nil {
		pc.todo.Store(max(0, until.resolved-from))
	}
	spec := pageSpec{topic: topic, partition: partition, from: from, until: until, want: want, mv: mv, limit: limit, raw: rawShownFor(mv, want) && !bare, cells: !bare, readCeiling: maxReadBytes, progress: pc}
	if hasLast {
		// Over the ceiling, "last" keeps the newest messages of its window, not the oldest.
		spec.readCeiling = 0
		spec.keep = newNewestKeeper(maxReadBytes, func(a, b messageOut) bool { return a.Offset < b.Offset })
	}
	res, err := h.readPage(ctx, c, spec)
	if hasLast {
		var dropped int
		res.items, dropped = spec.keep.found()
		res.stopped = cutByCeiling(res.stopped, dropped)
	}
	if pc != nil {
		pc.done.Store(true)
	}
	switch {
	case err != nil && r.Context().Err() != nil:
		return // the client left
	case err != nil:
		h.s.Fail(w, r, api.Error(http.StatusBadGateway, "cluster_unreachable", err.Error()))
		return
	}
	if bare {
		res.items = bareOf(res.items)
	}
	details := h.readDetails(q, from, until, want, mv)
	details["next"], details["read"], details["scanned"] = res.next, len(res.items), res.scanned
	if bare {
		details["bare"] = true
	}
	var notJSON *int // told only with a filter on the fields, where 0 is an answer
	if want.countsNotJSON() {
		details["not_json"] = res.notJSON
		notJSON = &res.notJSON
	}
	h.s.Audit(r, "messages.read", c.Cfg.ID+"/"+topic+"/"+strconv.Itoa(int(partition)), details)
	var structure *structureOut
	if !bare {
		structure = structureOf(res.items)
		h.remember(r, c, topic, gone, structure, len(res.items))
	}
	page := pageOf(res.items, from, res.next, res.scanned, res.stopped, notJSON, res.broker, mv)
	page.Structure = structure
	page.ScannedBytes = res.scannedBytes
	page.Last = lastOf(r, from, until)
	if !bare { // the jump over a message reads no more than the places of the messages
		page.ReadAt, page.Stats = h.s.Now().UnixMilli(), res.stats.out()
		page.ScannedFirst, page.ScannedLast = res.stats.dates()
	}
	page.ReadBy = readBy(r, c, topic, res.items)
	api.WriteJSON(w, http.StatusOK, page)
}

// bareOf takes from messages what a reading "bare" does not give: the text of the value (its size stays, and its format), its other
// views, the headers and what the masking says it hid. The key stays, as in any reading.
//
// It is an allowlist: a message of a bare reading is built from the fields that it names, so that a field added to messageOut
// does not reach it unless it is added here, and TestBareHasOnlyTheseFields says which ones these are.
func bareOf(items []messageOut) []messageOut {
	for i := range items {
		m := items[i]
		items[i] = messageOut{
			Partition: m.Partition, Offset: m.Offset, Timestamp: m.Timestamp, Key: m.Key,
			Value: shownValue{Size: m.Value.Size, Format: m.Value.Format, Truncated: m.Value.Truncated},
			read:  m.read,
		}
	}
	return items
}

// messagePage is the answer of a reading of messages: the MessagePage of the API.
type messagePage struct {
	Items []messageOut `json:"items"`
	// Structure is the forms of the messages kept (see structureOf); absent on a bare reading and on the export.
	Structure *structureOut `json:"structure,omitempty"`
	From      int64         `json:"from"`
	Next      int64         `json:"next"`
	Scanned   int           `json:"scanned"`
	// ScannedBytes is the size, decompressed, of the messages judged.
	ScannedBytes int    `json:"scanned_bytes"`
	Stopped      string `json:"stopped"`
	NotJSON      *int   `json:"not_json,omitempty"`
	// Broker is the node whose connection was not made yet (stopped: connecting).
	Broker *int32 `json:"broker,omitempty"`
	// ReadBy is where the groups stand on the partitions of these messages, with readers=1 (see readBy).
	ReadBy *readByOut `json:"read_by,omitempty"`
	// RawMasked says why no message carries its RAW view: a masking rule aims at the topic
	// for this caller. Left out otherwise.
	RawMasked bool `json:"raw_masked,omitempty"`
	// Columns are the fields of the decoded values of the messages (see columnsOf), for the table;
	// ColumnsCut says that more were left out.
	Columns    []columnOut `json:"columns,omitempty"`
	ColumnsCut bool        `json:"columns_cut,omitempty"`
	// Last is what a reading of the last N offsets went over (see lastInfo); left out otherwise.
	Last *lastInfo `json:"last,omitempty"`
	// ReadAt is when the server read the page (ms): the ages that the screen shows are counted from it.
	ReadAt int64 `json:"read_at,omitempty"`
	// ScannedFirst and ScannedLast are the dates (ms) of the oldest and of the newest message that the reading judged, kept or
	// not: the stretch of time that it covers, by the dates that the producers gave.
	ScannedFirst int64 `json:"scanned_first,omitempty"`
	ScannedLast  int64 `json:"scanned_last,omitempty"`
	// Stats counts the messages judged: sizes and schemas.
	Stats *readStatsOut `json:"stats,omitempty"`
}

// pageOf is the answer of a reading of messages.
func pageOf(items []messageOut, from, next int64, scanned int, stopped string, notJSON *int, broker *int32, mv *maskView) messagePage {
	cols, cut := columnsOf(items)
	return messagePage{Items: items, From: from, Next: next, Scanned: scanned, Stopped: stopped, NotJSON: notJSON,
		Broker: broker, RawMasked: !rawShown(mv), Columns: cols, ColumnsCut: cut}
}

// readDetails are the details that the audit trail keeps of a reading, whatever its
// form: where the window starts and ends, the filters, whether the masking applied.
func (h *handlers) readDetails(q url.Values, from int64, until *untilBound, want filters, mv *maskView) map[string]any {
	details := map[string]any{
		"from": from, "key": q.Get("key"), "value": q.Get("value"),
		"masked": mv.applied(),
	}
	switch {
	case q.Has("last"):
		details["last"] = q.Get("last")
		if until != nil {
			details["until_offset"] = until.resolved
		}
	case q.Has("around"):
		details["around"], details["before"], details["after"] = q.Get("around"), q.Get("before"), q.Get("after")
		details["until_offset"] = until.resolved
	case until != nil:
		details["until"], details["until_offset"] = q.Get("until"), until.resolved
	}
	if want.keyAs != "" {
		details["key_as"] = want.keyAs
	}
	if want.valueAs != "" {
		details["value_as"] = want.valueAs
	}
	if want.schemaContext != "" {
		details["schema_context"] = want.schemaContext
	}
	if want.header != nil {
		details["header"] = q.Get("header")
	}
	if want.field != nil {
		details["field"] = q.Get("field")
	}
	if want.decoded != "" {
		details["decoded"] = q.Get("decoded")
	}
	if want.where != nil {
		details["where"] = q.Get("where")
	}
	return details
}

// resolveWindow gives where a reading of a partition starts and, when the caller
// bounds it with until, the offset where it stops (excluded). Both are dates or
// offsets as the caller wrote them: from (a date) wins over offset; until is a
// date, written as from, resolved like it by the first offset at or after it, so
// that the window is [from, until). A bound past the end of the log resolves to
// the end offset, which no message reaches: the reading stops at the end, not at
// the bound. until at or before a from that is a date is a 400. ctx carries the
// budget of time of the reading, shared by the resolutions.
func (h *handlers) resolveWindow(ctx context.Context, r *http.Request, c *Cluster, topic string, partition int32) (from int64, until *untilBound, err error) {
	q := r.URL.Query()
	if q.Has("last") {
		return h.lastWindow(ctx, r, c, topic, partition)
	}
	if q.Has("around") || q.Has("before") || q.Has("after") {
		return aroundWindow(r)
	}
	var fromDate time.Time
	switch {
	case q.Get("from") != "":
		if fromDate, err = h.s.TimeOrSpanParam(r, "from"); err != nil {
			return 0, nil, err
		}
	case q.Get("offset") != "":
		if from, err = strconv.ParseInt(q.Get("offset"), 10, 64); err != nil || from < 0 {
			return 0, nil, api.BadRequest("offset must be a positive number")
		}
	}
	var untilDate time.Time
	if q.Get("until") != "" {
		if untilDate, err = h.s.TimeOrSpanParam(r, "until"); err != nil {
			return 0, nil, err
		}
		if !fromDate.IsZero() && !untilDate.After(fromDate) {
			return 0, nil, api.BadRequest("until must be after from")
		}
	}
	var untilOffset *untilBound
	if q.Get("until_offset") != "" {
		if q.Get("until") != "" {
			return 0, nil, api.BadRequest("until and until_offset are two ends: ask for one")
		}
		end, err := strconv.ParseInt(q.Get("until_offset"), 10, 64)
		if err != nil || end < 0 {
			return 0, nil, api.BadRequest("until_offset must be a positive number")
		}
		untilOffset = &untilBound{byOffset: true, resolved: end, offset: end}
	}
	if !fromDate.IsZero() {
		if from, err = c.src.OffsetAfter(ctx, topic, partition, fromDate.UnixMilli()); err != nil {
			return 0, nil, api.Error(http.StatusBadGateway, "cluster_unreachable", err.Error())
		}
	}
	if !untilDate.IsZero() {
		end, err := c.src.OffsetAfter(ctx, topic, partition, untilDate.UnixMilli())
		if err != nil {
			return 0, nil, api.Error(http.StatusBadGateway, "cluster_unreachable", err.Error())
		}
		until = &untilBound{ms: untilDate.UnixMilli(), resolved: end, offset: end}
	}
	if untilOffset != nil {
		until = untilOffset
	}
	return from, until, nil
}

// The window of a reading around an offset when the request does not say how far: what the
// screen draws.
const (
	defaultBefore = 10
	defaultAfter  = 40
)

// aroundWindow is the window of `around`: before messages before the offset, the offset
// and after messages after it, so that it starts at around-before, bounded by the start of
// the log, and ends after around+after, included. It is the offsets of a log, which
// holes (compaction, markers) may leave with fewer messages. It goes with no other start or
// end.
func aroundWindow(r *http.Request) (from int64, until *untilBound, err error) {
	q := r.URL.Query()
	if !q.Has("around") {
		return 0, nil, api.BadRequest("before and after go with around")
	}
	if q.Get("offset") != "" || q.Get("from") != "" || q.Get("until") != "" || q.Get("until_offset") != "" {
		return 0, nil, api.BadRequest("around is a start and an end: it goes with no offset, from, until or until_offset")
	}
	centre, err := strconv.ParseInt(q.Get("around"), 10, 64)
	if err != nil || centre < 0 {
		return 0, nil, api.BadRequest("around must be a positive number")
	}
	before, err := api.IntParam(r, "before", defaultBefore, 0, maxMessages)
	if err != nil {
		return 0, nil, err
	}
	after, err := api.IntParam(r, "after", defaultAfter, 0, maxMessages)
	if err != nil {
		return 0, nil, err
	}
	end := centre + int64(after) + 1
	if end < 0 { // an offset at the end of what a number holds
		end = math.MaxInt64
	}
	return max(0, centre-int64(before)), &untilBound{byOffset: true, resolved: end, offset: end}, nil
}

// untilBound is the end of a window: the date ms, excluded, and the offset of the
// first message dated at it or after at the time it was resolved. A bound past the
// end of the log resolves to the end offset, where a message that comes later may
// be dated before the bound: the window goes on, and the offset is forgotten.
type untilBound struct {
	// byOffset says that the window ends at an offset, excluded, whatever the dates (around).
	byOffset bool
	ms       int64
	resolved int64 // the offset the bound resolved to, kept for the audit trail
	offset   int64 // the same, or -1 once a message found at it is dated before the bound
}

// reached tells whether a record is out of the window. The first one at the
// resolved offset or after settles it: dated at the bound or after, it is the
// bound found; dated before, the bound was past the end of the log and is now told
// by the dates alone, whatever comes.
func (b *untilBound) reached(rec source.Record) bool {
	if b.byOffset {
		return rec.Offset >= b.offset
	}
	if b.offset >= 0 && rec.Offset >= b.offset {
		if rec.Timestamp >= b.ms {
			return true
		}
		b.offset = -1
	}
	return b.offset < 0 && rec.Timestamp >= b.ms
}

// stopAt is the offset to go on from when reached: the bound, or the record that
// told it when the resolved offset was forgotten.
func (b *untilBound) stopAt(rec source.Record) int64 {
	if b.offset < 0 {
		return rec.Offset
	}
	return b.offset
}
