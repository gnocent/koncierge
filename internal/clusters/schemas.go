package clusters

import (
	"cmp"
	"context"
	"errors"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"

	"koncierge/internal/api"
	"koncierge/internal/clock"
	"koncierge/internal/config"
	"koncierge/internal/registry"
	"koncierge/internal/registry/fake"
	"koncierge/internal/registry/semdiff"
	"koncierge/internal/sim"
	"koncierge/internal/source"
	"koncierge/internal/store"
)

// schemaPageMax bounds a page of subjects, drawn from the collection.
const schemaPageMax = 1000

// schemaWorkers is how many subjects of a page are asked about at once.
const schemaWorkers = 8

// openSchemas builds the client of the Schema Registry of a cluster; nil when it
// has none. A simulated cluster can have one that lives in the process, with a
// few subjects named after the topics of its presets.
func openSchemas(cfg config.Cluster, src source.Source, clk clock.Clock) (*registry.Client, error) {
	sr := cfg.SchemaRegistry
	if sr == nil {
		return nil, nil
	}
	if sr.Sim {
		simulated := *sr
		simulated.URLs = []string{fake.SimURL}
		reg := fake.Demo()
		if sr.SimContexts {
			reg = fake.DemoContexts()
		}
		if s, ok := simOf(src); ok && sr.SimHistory {
			if sr.SimSubjects > 0 {
				reg = keepSimHistory(s, clk, fake.Crowd(simTopics(s), sr.SimSubjects))
			} else {
				reg = simRegistryHistory(s, clk)
			}
		}
		return registry.New(simulated, reg.Transport())
	}
	return registry.New(*sr, nil)
}

func registerSchemas(s *api.Server, h *handlers) {
	s.Handle("GET /api/v1/clusters/{id}/schemas", api.Reader, h.schemas)
	s.Handle("GET /api/v1/clusters/{id}/schemas/{subject}", api.Reader, h.schemaSubject)
	s.Handle("GET /api/v1/clusters/{id}/schemas/{subject}/versions/{version}", api.Reader, h.schemaVersion)
	s.Handle("GET /api/v1/clusters/{id}/topics/{name}/schemas", api.Reader, h.topicSchemas)
	// A test, not a change: nothing is registered, so a reader may ask.
	s.Handle("POST /api/v1/clusters/{id}/schemas/{subject}/compatibility", api.Reader, h.schemaCompatibility)
	registerSchemaRefresh(s, h)
	registerSchemaHistory(s, h)
	registerSchemaUsage(s, h)
	registerSchemaByID(s, h)
	registerSchemaDiff(s, h)
}

// schemaCluster resolves {id} for a route of the registry: a cluster that has
// none answers 404 no_schema_registry.
func (h *handlers) schemaCluster(w http.ResponseWriter, r *http.Request) (*Cluster, bool) {
	c, ok := h.cluster(w, r)
	if !ok {
		return nil, false
	}
	if err := c.needRegistry(); err != nil {
		h.s.Fail(w, r, err)
		return nil, false
	}
	return c, true
}

// needRegistry says why a cluster has no registry to ask: it declares none, or
// the one it declares could not be built.
func (c *Cluster) needRegistry() error {
	if c.Cfg.SchemaRegistry == nil {
		return api.Error(http.StatusNotFound, "no_schema_registry", "this cluster has no Schema Registry")
	}
	if c.schemasErr != nil {
		return api.Error(http.StatusBadGateway, "schema_registry_error", "Schema Registry not started: "+c.schemasErr.Error())
	}
	return nil
}

// schemaError turns what the registry did into an answer: 404 for what it does
// not have, 502 with its reason for the rest (unreachable, a refusal, a fault).
func schemaError(err error) error {
	switch {
	case registry.NotFound(err):
		return api.NotFound(err.Error())
	case registry.Unreachable(err):
		return api.Error(http.StatusBadGateway, "schema_registry_unreachable", err.Error())
	}
	var he *registry.Error
	if errors.As(err, &he) {
		return api.Error(http.StatusBadGateway, "schema_registry_error", err.Error())
	}
	return err
}

// registrySubjects are the subjects of the registry, sorted, and among them those that were deleted
// without being removed (a soft deletion): the registry still holds their versions.
type registrySubjects struct {
	names   []string
	deleted map[string]bool
}

// mergeSubjects joins the live subjects with all of them, deleted ones included: a registry that
// does not know the parameter gives the live subjects only. A set keeps it linear, a registry
// holding 10,000 subjects or more.
func mergeSubjects(live, all []string) registrySubjects {
	out := registrySubjects{names: slices.Clone(all), deleted: map[string]bool{}}
	known := make(map[string]bool, len(all)+len(live))
	for _, name := range all {
		known[name] = true
	}
	liveSet := make(map[string]bool, len(live))
	for _, name := range live {
		liveSet[name] = true
		if !known[name] {
			known[name] = true
			out.names = append(out.names, name)
		}
	}
	for _, name := range out.names {
		if !liveSet[name] {
			out.deleted[name] = true
		}
	}
	slices.Sort(out.names)
	return out
}

// collected says how fresh what a screen shows is: the registry is read by the collection, not when the screen draws.
type collected struct {
	// Reading says that the registry was never read: the first pass is under way.
	Reading bool `json:"reading,omitempty"`
	// ReadAt is when what is shown was read (ms).
	ReadAt int64 `json:"read_at,omitempty"`
	// StaleSince is when the passes began to fail (ms): what is shown is the last that was read. StaleReason says why, classed:
	// unreachable (nobody answers), refused (the registry refuses the account), error (any other answer).
	StaleSince  int64  `json:"stale_since,omitempty"`
	StaleReason string `json:"stale_reason,omitempty"`
	// FailedTries are the passes that failed in a row, NextTryAt when the next one is due (ms) and Addresses where the
	// registry is asked; all absent while it answers.
	FailedTries int      `json:"failed_tries,omitempty"`
	NextTryAt   int64    `json:"next_try_at,omitempty"`
	Addresses   []string `json:"addresses,omitempty"`
}

// schemaStaleReason classes why the passes fail.
func schemaStaleReason(err error) string {
	var re *registry.Error
	switch {
	case err == nil:
		return ""
	case registry.Unreachable(err):
		return "unreachable"
	case errors.As(err, &re) && (re.Status == http.StatusUnauthorized || re.Status == http.StatusForbidden):
		return "refused"
	}
	return "error"
}

func (s schemaSnap) collected(readAt int64) collected {
	out := collected{Reading: s.Reading(), ReadAt: readAt}
	if s.FailingSince != 0 {
		out.StaleSince, out.StaleReason = s.FailingSince, schemaStaleReason(s.Err)
		out.FailedTries, out.NextTryAt, out.Addresses = s.FailedTries, s.TriedMs+probeEvery.Milliseconds(), s.Addresses
	}
	return out
}

// bareAddresses are the addresses without the credentials they may carry; one that cannot be read is left out.
func bareAddresses(urls []string) []string {
	var out []string
	for _, raw := range urls {
		if u, err := url.Parse(raw); err == nil && u.Host != "" {
			u.User, u.RawQuery = nil, ""
			out = append(out, u.String())
		}
	}
	return out
}

// unavailable is the answer for a registry that has never been read and whose last pass failed: nothing is shown but why.
func (s schemaSnap) unavailable() error {
	if s.ListedMs == 0 && s.Err != nil {
		return schemaError(s.Err)
	}
	return nil
}

// schemaItem is a subject in a list: its last version, with its type and the
// compatibility level that applies to it.
type schemaItem struct {
	Subject string `json:"subject"`
	Type    string `json:"type,omitempty"`
	Version int    `json:"version,omitempty"`
	ID      int    `json:"id,omitempty"`
	Level   string `json:"level,omitempty"`
	// Own is the level set on the subject itself; absent when it follows the global one.
	Own string `json:"own,omitempty"`
	// Versions counts the versions the registry holds, live or deleted without being removed.
	Versions int `json:"versions,omitempty"`
	// ChangedAt is the date of its last change (ms); absent when it is not known. Unsigned says that this change has no
	// author: it was seen, not made by a gesture of Koncierge.
	ChangedAt int64 `json:"changed_at,omitempty"`
	Unsigned  bool  `json:"unsigned,omitempty"`
	// Change is what that last change was: registered, soft_deleted, hard_deleted, level or mode.
	Change string `json:"change,omitempty"`
	// ChangeVersion is the version that this change touched; absent for a level or a mode, or when it is not known.
	ChangeVersion int `json:"change_version,omitempty"`
	// VersionAt is when the latest version was registered (ms); absent when it was before the following of the registry.
	VersionAt int64 `json:"version_at,omitempty"`
	// Deleted says that every version of the subject was deleted without being removed (a soft
	// deletion): the registry still holds them, and the fields above are those of the last one.
	Deleted bool `json:"deleted,omitempty"`
	// Err is why its details are missing: it left the registry since the list was made.
	Err string `json:"err,omitempty"`
	// Unread says that the subject is listed and that the collection has not read its detail yet.
	Unread bool `json:"unread,omitempty"`
	// ReadAt is when its detail was read (ms).
	ReadAt int64 `json:"read_at,omitempty"`
	// Topics is how many topics of the cluster the name of the subject ties it to; absent when the cluster was not read.
	Topics *int `json:"topics,omitempty"`
	// Log is the last versions in numbers of fields, the oldest first, when log asks for them.
	Log []schemaShape `json:"log,omitempty"`
	// Broken is the direction its level asks that the last version does not hold: backward, forward or both; absent when
	// it reads, or is not judged.
	Broken string `json:"broken,omitempty"`
	// NoTopic is why no topic is tied to the name (the codes of the usage); absent when one is, or the cluster was not read.
	NoTopic string `json:"no_topic,omitempty"`
	// ReferencedBy counts the subjects whose last version refers to it.
	ReferencedBy int `json:"referenced_by,omitempty"`
	// unjudged: whether the last version reads what its level asks could not be told; only the summary says it.
	unjudged bool
}

// shapeJudged says whether the shape tells every direction that brokenOf looks at for this level.
func shapeJudged(level string, sh schemaShape) bool {
	family := levelFamily(level)
	return (family == "FORWARD" || sh.Backward != nil) && (family != "FORWARD" && family != "FULL" || sh.Forward != nil)
}

// brokenOf says which of the directions that a level asks the version does not hold. NONE asks nothing of the registry:
// what is told then is whether the new version reads what was written.
func brokenOf(level string, sh schemaShape) string {
	family := levelFamily(level)
	back := family != "FORWARD" && sh.Backward != nil && !*sh.Backward
	forward := (family == "FORWARD" || family == "FULL") && sh.Forward != nil && !*sh.Forward
	switch {
	case back && forward:
		return "both"
	case back:
		return "backward"
	case forward:
		return "forward"
	}
	return ""
}

// referencedBy counts, for each subject, the subjects whose last version refers to it.
func (s schemaSnap) referencedBy() map[string]int {
	out := map[string]int{}
	for _, name := range s.names.names {
		seen := map[string]bool{}
		for _, ref := range s.subject[name].Detail.Refs {
			if !seen[ref.Subject] {
				seen[ref.Subject] = true
				out[ref.Subject]++
			}
		}
	}
	return out
}

// item describes a subject by its last version, as the collection read it.
func (s schemaSnap) item(subject string) schemaItem {
	st := s.subject[subject]
	it := schemaItem{Subject: subject, Deleted: s.names.deleted[subject]}
	switch {
	case st.Err != "":
		it.Err, it.unjudged = st.Err, true
	case st.ReadMs == 0:
		it.Unread, it.unjudged = true, true
	default:
		d := st.Detail
		it.Type, it.Version, it.ID, it.ReadAt = d.Type, d.Latest.Version, d.Latest.ID, st.ReadMs
		it.Level = cmp.Or(d.OwnLevel, s.GlobalLevel)
		it.Own, it.Versions = d.OwnLevel, len(d.Versions)+len(d.DeletedVersions)
		it.unjudged = it.Versions > 1
		for i, sh := range d.Shapes {
			if sh.Version == d.Latest.Version {
				it.Broken = brokenOf(it.Level, sh)
				// a version with nothing before it has nothing to read back
				it.unjudged = !shapeJudged(it.Level, sh) && againstOf(d.Shapes, i) != 0
			}
		}
	}
	return it
}

// schemasOut is a page of subjects, with the global level and the mode of the registry.
type schemasOut struct {
	api.Page[schemaItem]
	collected
	GlobalLevel string `json:"global_level,omitempty"`
	// Contexts are the contexts of the registry, the default one "." first; absent for a registry without (Karapace).
	Contexts []string `json:"contexts,omitempty"`
	// Mode is READWRITE, READONLY or IMPORT; absent when the registry does not say.
	Mode string `json:"mode,omitempty"`
	// Listed is how many subjects the registry has, DetailKnown how many of them the collection has read the detail of.
	Listed      int `json:"listed"`
	DetailKnown int `json:"detail_known"`
	// Summary counts the whole registry, Levels the listed subjects by family of level.
	Summary *schemaSummary `json:"summary,omitempty"`
	Levels  map[string]int `json:"levels,omitempty"`
	// ChangedSince is the start of the period that changed, unsigned, registered and new count (ms).
	ChangedSince int64 `json:"changed_since"`
}

func (h *handlers) schemas(w http.ResponseWriter, r *http.Request) {
	c, ok := h.schemaCluster(w, r)
	if !ok {
		return
	}
	if _, err := api.IntParam(r, "limit", 200, 1, schemaPageMax); err != nil {
		h.s.Fail(w, r, err)
		return
	}
	logged, err := api.IntParam(r, "log", 0, 0, 100)
	if err != nil {
		h.s.Fail(w, r, err)
		return
	}
	snap := c.schemaSnapshot()
	if err := snap.unavailable(); err != nil {
		h.s.Fail(w, r, err)
		return
	}
	query, err := schemaQueryOf(r, c.nowMs())
	if err != nil {
		h.s.Fail(w, r, err)
		return
	}
	var topo *source.Topology
	if c.coll != nil {
		topo = c.coll.Latest().Topology
	}
	var last map[string]store.SchemaLastChange // from the history of the cluster, read once
	var lastErr error
	if c.hist != nil {
		read := c.schemaSt.lastChanges
		if read == nil {
			read = c.hist.SchemaLastChanges
		}
		if last, lastErr = read(r.Context(), query.SinceMs); lastErr != nil {
			c.log.Warn("schemas: the last changes could not be read", "cluster", c.Cfg.ID, "err", lastErr)
		}
	}
	topicsOf := func(name string) int {
		if topo == nil {
			return -1
		}
		n, _ := topicsOfSubject(topo, name)
		return len(n)
	}
	// Every subject is described from the collection; the filters and the counts are made on them, then the page is cut.
	all := make([]schemaItem, 0, len(snap.names.names))
	registered := 0
	referenced := snap.referencedBy()
	for _, name := range snap.names.names {
		it := snap.item(name)
		it.ReferencedBy = referenced[name]
		if topo != nil {
			it.NoTopic = noTopicOf(topo, name)
		}
		if l, ok := last[name]; ok {
			it.ChangedAt, it.Unsigned, it.VersionAt = l.LastMs, l.Unsigned, l.VersionMs
			if l.LastMs > 0 {
				it.Change = l.Kind
				if l.Kind != store.SchemaLevel && l.Kind != store.SchemaMode {
					it.ChangeVersion = l.Version
				}
			}
			registered += l.Versions
		}
		all = append(all, it)
	}
	var tied func(string) int
	if topo != nil {
		tied = topicsOf
	}
	q := strings.ToLower(r.URL.Query().Get("q"))
	// The counts by level leave the level filter aside: the choice of one must not empty the others.
	anyLevel := query
	anyLevel.Levels = nil
	subjects := make([]schemaItem, 0, len(all))
	var leveled []schemaItem
	for _, it := range all {
		if (q == "" || strings.Contains(strings.ToLower(it.Subject), q)) && anyLevel.keeps(it, tied) {
			leveled = append(leveled, it)
			if query.keeps(it, tied) {
				subjects = append(subjects, it)
			}
		}
	}
	sortSchemas(subjects, query.Sort)
	page, err := api.Paginate(r, subjects)
	if err != nil {
		h.s.Fail(w, r, err)
		return
	}
	summary := summarize(all, query, registered, func(n string) int64 { return snap.subject[n].FirstMs }, snap.Since)
	if topo == nil {
		summary.TopicAbsent = nil
	}
	summary.changesUnread = lastErr != nil
	out := schemasOut{Page: api.Page[schemaItem]{Total: page.Total, Offset: page.Offset, Items: make([]schemaItem, 0, len(page.Items))},
		collected: snap.collected(snap.ListedMs), GlobalLevel: snap.GlobalLevel, Contexts: snap.Contexts, Mode: snap.Mode, Listed: len(snap.names.names),
		Summary: &summary, Levels: schemaLevels(leveled), ChangedSince: query.SinceMs}
	var unread []string
	for i, it := range page.Items {
		if i < logged {
			it.Log = shapeLog(snap.subject[it.Subject].Detail.Shapes, shapesInList)
		}
		if topo != nil {
			count := topicsOf(it.Subject)
			it.Topics = &count
		}
		if it.Unread {
			unread = append(unread, it.Subject)
		}
		out.Items = append(out.Items, it)
	}
	for _, st := range snap.subject {
		if st.ReadMs > 0 {
			out.DetailKnown++
		}
	}
	c.schemaSt.markDirty(unread...) // what a person looks at is read first
	api.WriteJSON(w, http.StatusOK, out)
}

// levelOut says which level applies to a subject: Subject is the one set on it,
// absent when it follows the global one.
type levelOut struct {
	Subject   string `json:"subject,omitempty"`
	Global    string `json:"global"`
	Effective string `json:"effective"`
}

// subjectOut is a subject: its versions, and the last one in short.
type subjectOut struct {
	Subject  string `json:"subject"`
	Type     string `json:"type"`
	Versions []int  `json:"versions"`
	// DeletedVersions are the versions deleted without being removed (a soft deletion), which
	// the registry still holds; Deleted says that every version is one of them (Versions is then empty,
	// and the fields of the last version are those of the last deleted one).
	DeletedVersions []int                `json:"deleted_versions,omitempty"`
	Deleted         bool                 `json:"deleted,omitempty"`
	Version         int                  `json:"version"`
	ID              int                  `json:"id"`
	References      []registry.Reference `json:"references,omitempty"`
	Level           levelOut             `json:"level"`
	collected
	// Unread says that the subject is listed and that its detail has not been read yet.
	Unread bool `json:"unread,omitempty"`
	// Log is every version in numbers of fields, the oldest first.
	Log []schemaShape `json:"log,omitempty"`
}

func (h *handlers) schemaSubject(w http.ResponseWriter, r *http.Request) {
	c, ok := h.schemaCluster(w, r)
	if !ok {
		return
	}
	subject := r.PathValue("subject")
	snap := c.schemaSnapshot()
	if err := snap.unavailable(); err != nil {
		h.s.Fail(w, r, err)
		return
	}
	out := subjectOut{Subject: subject, Versions: []int{}, collected: snap.collected(0)}
	if snap.Reading() {
		api.WriteJSON(w, http.StatusOK, out)
		return
	}
	if _, listed := slices.BinarySearch(snap.names.names, subject); !listed {
		h.s.Fail(w, r, api.NotFound("Subject '"+subject+"' not found."))
		return
	}
	st := snap.subject[subject]
	switch {
	case st.Err != "":
		h.s.Fail(w, r, api.NotFound(st.Err))
		return
	case st.ReadMs == 0:
		out.Unread = true
		c.schemaSt.markDirty(subject)
		api.WriteJSON(w, http.StatusOK, out)
		return
	}
	d := st.Detail
	out.ReadAt = st.ReadMs
	out.Type, out.DeletedVersions, out.Deleted = d.Type, d.DeletedVersions, d.Deleted()
	if d.Versions != nil {
		out.Versions = d.Versions
	}
	out.Version, out.ID, out.References = d.Latest.Version, d.Latest.ID, d.Refs
	out.Log = shapeLog(d.Shapes, 0)
	out.Level = levelOut{Subject: d.OwnLevel, Global: snap.GlobalLevel, Effective: cmp.Or(d.OwnLevel, snap.GlobalLevel)}
	api.WriteJSON(w, http.StatusOK, out)
}

// versionOut is one version of a subject: the schema as the registry holds it,
// and laid out for reading.
type versionOut struct {
	Subject    string               `json:"subject"`
	Type       string               `json:"type"`
	Version    int                  `json:"version"`
	ID         int                  `json:"id"`
	References []registry.Reference `json:"references,omitempty"`
	Schema     string               `json:"schema"`
	Formatted  string               `json:"formatted"`
	// Deleted says that the version was deleted without being removed (a soft deletion): the
	// registry still holds it.
	Deleted bool `json:"deleted,omitempty"`
	// Messages are the messages of a Protobuf schema by their qualified names, the first of the
	// file first: the ones a message.produce can encode with. Absent for the other types.
	Messages []string `json:"messages,omitempty"`
	// Fields are the fields of the schema in its order; absent when the text cannot be read.
	Fields []semdiff.Field `json:"fields,omitzero"`
}

func (h *handlers) schemaVersion(w http.ResponseWriter, r *http.Request) {
	c, ok := h.schemaCluster(w, r)
	if !ok {
		return
	}
	version := registry.Latest
	if v := r.PathValue("version"); v != "latest" {
		n, err := strconv.Atoi(v)
		if err != nil || n < 1 {
			h.s.Fail(w, r, api.BadRequest("invalid version "+v+" (expected a number or latest)"))
			return
		}
		version = n
	}
	subject := r.PathValue("subject")
	// What the collection knows of the subject says which version is the last and which are deleted; the text is the one thing
	// asked of the registry (schema_text.go), and what was read of it is kept.
	st := c.schemaSnapshot().subject[subject]
	if version == registry.Latest && st.ReadMs > 0 {
		version = st.Detail.Latest.Version
	}
	t, err := c.schemaTextOf(r.Context(), subject, version)
	if err != nil {
		h.s.Fail(w, r, schemaError(err))
		return
	}
	s, deleted := t.s, t.deleted
	if st.ReadMs > 0 {
		deleted = slices.Contains(st.Detail.DeletedVersions, s.Version)
	}
	out := versionOut{
		Subject: subject, Type: s.Type, Version: s.Version, ID: s.ID, References: s.References,
		Schema: s.Schema, Formatted: registry.Pretty(s.Type, s.Schema), Deleted: deleted,
	}
	var refs semdiff.Refs
	if len(s.References) > 0 {
		ctx, cancel := context.WithTimeout(r.Context(), schemaTextWait)
		defer cancel()
		refs = c.refTextsCached(ctx, s.References)
	}
	if fields, err := semdiff.Fields(schemaTypeOf(s.Type), s.Schema, refs); err == nil {
		out.Fields = fields
	}
	if s.Type == registry.Protobuf && c.decoder != nil {
		// A schema the decoder cannot read has no messages to choose among: the list stays empty.
		ctx, cancel := context.WithTimeout(r.Context(), schemaTextWait)
		defer cancel()
		out.Messages, _ = c.decoder.Messages(ctx, s.ID)
	}
	api.WriteJSON(w, http.StatusOK, out)
}

// topicSchemaOut is a subject of a topic, for its key or for its value.
type topicSchemaOut struct {
	Role string `json:"role"`
	schemaItem
}

// topicSchemas gives the subjects <topic>-key and <topic>-value that exist, the
// names that the usual strategy of the serializers gives: a schema registered
// under another name is not found from here.
func (h *handlers) topicSchemas(w http.ResponseWriter, r *http.Request) {
	c, ok := h.schemaCluster(w, r)
	if !ok {
		return
	}
	snap := c.schemaSnapshot()
	if err := snap.unavailable(); err != nil {
		h.s.Fail(w, r, err)
		return
	}
	out := struct {
		Items []topicSchemaOut `json:"items"`
		collected
	}{Items: []topicSchemaOut{}, collected: snap.collected(snap.ListedMs)}
	for _, role := range []string{"key", "value"} {
		name := r.PathValue("name") + "-" + role
		if _, listed := slices.BinarySearch(snap.names.names, name); !listed {
			continue
		}
		it := snap.item(name)
		if it.Unread {
			c.schemaSt.markDirty(name)
		}
		if it.Err != "" || it.Deleted {
			continue // it left the registry since the list was made, or every version was deleted: the topic has no schema of that name
		}
		out.Items = append(out.Items, topicSchemaOut{Role: role, schemaItem: it})
	}
	api.WriteJSON(w, http.StatusOK, out)
}

// compatIn is a schema to test against a subject. The type is the registry's
// (AVRO, PROTOBUF or JSON), Avro when it is left out; the version is the last one
// when it is left out.
type compatIn struct {
	Schema     string               `json:"schema"`
	Type       string               `json:"type"`
	References []registry.Reference `json:"references"`
	Version    int                  `json:"version"`
}

// compatOut is what the registry says of a schema tested against a subject.
type compatOut struct {
	Compatible bool `json:"compatible"`
	// Messages are the reasons of the registry when it is not.
	Messages []string `json:"messages"`
	// Level is the compatibility level that applied.
	Level string `json:"level"`
	// Note is new_subject when the registry has no such subject: there is nothing
	// to be compatible with, and the schema is not looked at.
	Note string `json:"note,omitempty"`
	// Diff is the tested schema laid against the version it was tested against, its "to" 0: it is not registered.
	Diff *diffOut `json:"diff,omitempty"`
}

// schemaCompatibility tests a schema against the last version of a subject, or
// the one asked for, without registering it.
func (h *handlers) schemaCompatibility(w http.ResponseWriter, r *http.Request) {
	c, ok := h.schemaCluster(w, r)
	if !ok {
		return
	}
	var in compatIn
	if err := api.DecodeJSON(r, &in); err != nil {
		h.s.Fail(w, r, err)
		return
	}
	if in.Type == "" {
		in.Type = registry.Avro
	}
	switch {
	case strings.TrimSpace(in.Schema) == "":
		h.s.Fail(w, r, api.BadRequest("schema is required"))
		return
	case in.Type != registry.Avro && in.Type != registry.Protobuf && in.Type != registry.JSONSchema:
		h.s.Fail(w, r, api.BadRequest("type is AVRO, PROTOBUF or JSON"))
		return
	case in.Version < 0:
		h.s.Fail(w, r, api.BadRequest("version is a number from 1, or absent for the last one"))
		return
	}
	version := registry.Latest
	if in.Version > 0 {
		version = in.Version
	}
	ctx, subject := r.Context(), r.PathValue("subject")
	out := compatOut{Messages: []string{}}
	tested := registry.Schema{Type: in.Type, Schema: in.Schema, References: in.References}
	res, err := c.schemas.Compatibility(ctx, subject, version, tested)
	switch {
	case registry.SubjectNotFound(err):
		out.Compatible, out.Note = true, "new_subject"
	case registry.Refused(err):
		h.s.Fail(w, r, api.Error(http.StatusUnprocessableEntity, "invalid_schema", err.Error()))
		return
	case err != nil:
		h.s.Fail(w, r, schemaError(err))
		return
	default:
		out.Compatible = res.Compatible
		out.Messages = append(out.Messages, res.Messages...)
		// A registry that does not have the subject may say "compatible" for the last version
		// (Confluent does) instead of 404: there is still nothing to be compatible with.
		if res.Compatible && version == registry.Latest {
			if _, err := c.schemas.Versions(ctx, subject); registry.SubjectNotFound(err) {
				out.Note = "new_subject"
			}
		}
	}
	if out.Level, err = c.schemas.Level(ctx, subject); err != nil {
		h.s.Fail(w, r, schemaError(err))
		return
	}
	if out.Note != "new_subject" {
		out.Diff = c.testedDiff(ctx, subject, version, tested)
	}
	api.WriteJSON(w, http.StatusOK, out)
}

// simRegistryHistory is the simulated registry of a cluster that keeps its history in _schemas: the topic is made, its
// records written with the dates of the past that the history gives them, and every change after is written as it is made.
func simRegistryHistory(s *sim.Cluster, clk clock.Clock) *fake.Registry {
	return keepSimHistory(s, clk, fake.DemoHistory())
}

// simTopics are the topics that a simulated cluster has for its applications: those that subjects can be named after.
func simTopics(s *sim.Cluster) []string {
	var names []string
	if topo, err := s.Topology(context.Background()); err == nil {
		for _, t := range topo.Topics {
			if !t.Internal && !strings.HasPrefix(t.Name, "_") {
				names = append(names, t.Name)
			}
		}
	}
	return names
}

// keepSimHistory writes the past of a simulated registry in _schemas, and every change after.
func keepSimHistory(s *sim.Cluster, clk clock.Clock, reg *fake.Registry) *fake.Registry {
	ctx := context.Background()
	compact := "compact"
	if err := s.TopicCreate(ctx, fake.TopicName, 1, 3, map[string]*string{"cleanup.policy": &compact}); err != nil {
		return reg // no history: the registry works all the same
	}
	for _, d := range reg.History(clk.Now()) {
		_, _, _ = s.ProduceAt(ctx, fake.TopicName, source.Record{Partition: 0, Key: d.Key, Value: d.Value}, d.At)
	}
	reg.SetJournal(func(r fake.Record) {
		_, _, _ = s.Produce(ctx, fake.TopicName, source.Record{Partition: 0, Key: r.Key, Value: r.Value})
	})
	return reg
}
