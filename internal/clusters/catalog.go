package clusters

import (
	"errors"
	"fmt"
	"net/http"
	"regexp"
	"slices"
	"strings"
	"unicode/utf8"

	"koncierge/internal/api"
	"koncierge/internal/store"
)

// The catalogue is what people say of a topic in Koncierge: a description and
// tags, by cluster and topic name. It is not Kafka's, and it is not part of the
// history: it is as it is now. Reading it is open to the readers, writing it to
// the operators of the cluster.

// Bounds of an entry.
const (
	maxDescription = 2000 // characters
	maxTags        = 20
	maxTagLength   = 32
)

var tagPattern = regexp.MustCompile(`^[a-z0-9._-]+$`)

// catalogOut is the entry of a topic, in the answers of the catalogue.
type catalogOut struct {
	Topic       string   `json:"topic"`
	Description string   `json:"description"`
	Tags        []string `json:"tags"`
	// Author saved it last, at Updated (Unix ms); both are empty for a topic without entry.
	Author  string `json:"author,omitempty"`
	Updated int64  `json:"updated,omitempty"`
	// Orphan says that the topic is gone: its entry stays until someone empties it.
	Orphan bool `json:"orphan,omitempty"`
}

func catalogOf(e store.CatalogEntry, orphan bool) catalogOut {
	return catalogOut{Topic: e.Topic, Description: e.Description, Tags: e.Tags, Author: e.Author, Updated: e.Updated, Orphan: orphan}
}

func registerCatalog(s *api.Server, h *handlers) {
	s.Handle("GET /api/v1/clusters/{id}/catalog", api.Reader, h.catalog)
	s.Handle("PUT /api/v1/clusters/{id}/topics/{name}/catalog", api.Operator, h.catalogPut)
}

// tagParam reads the tag asked for, in lower case as the tags are kept.
func tagParam(r *http.Request) string {
	return strings.ToLower(strings.TrimSpace(r.URL.Query().Get("tag")))
}

// catalogByTopic reads the entries of a cluster, by topic.
func (h *handlers) catalogByTopic(r *http.Request, cluster string) (map[string]store.CatalogEntry, error) {
	entries, err := h.s.Store().CatalogEntries(r.Context(), cluster)
	if err != nil {
		return nil, err
	}
	out := make(map[string]store.CatalogEntry, len(entries))
	for _, e := range entries {
		out[e.Topic] = e
	}
	return out, nil
}

// catalog lists the entries of a cluster, by topic: orphan=true keeps those whose
// topic is gone.
func (h *handlers) catalog(w http.ResponseWriter, r *http.Request) {
	c, ok := h.cluster(w, r)
	if !ok {
		return
	}
	v, ok := h.resolve(w, r, c)
	if !ok {
		return
	}
	entries, err := h.s.Store().CatalogEntries(r.Context(), c.Cfg.ID)
	if err != nil {
		h.s.Fail(w, r, err)
		return
	}
	onlyOrphans := api.BoolParam(r, "orphan", false)
	items := make([]catalogOut, 0, len(entries))
	for _, e := range entries {
		orphan := v.Topology.Topic(e.Topic) == nil
		if onlyOrphans && !orphan {
			continue
		}
		items = append(items, catalogOf(e, orphan))
	}
	page, err := api.Paginate(r, items)
	if err != nil {
		h.s.Fail(w, r, err)
		return
	}
	api.WriteJSON(w, http.StatusOK, page)
}

// catalogPut replaces the entry of a topic. An empty entry removes it, which is
// how one of a topic that is gone is cleared; a topic that does not exist takes
// no new entry.
func (h *handlers) catalogPut(w http.ResponseWriter, r *http.Request) {
	c, ok := h.cluster(w, r)
	if !ok {
		return
	}
	var body struct {
		Description string   `json:"description"`
		Tags        []string `json:"tags"`
	}
	if err := api.DecodeJSON(r, &body); err != nil {
		h.s.Fail(w, r, err)
		return
	}
	description, tags, err := cleanCatalog(body.Description, body.Tags)
	if err != nil {
		h.s.Fail(w, r, err)
		return
	}
	v, ok := h.resolve(w, r, c)
	if !ok {
		return
	}
	name := r.PathValue("name")
	entry := store.CatalogEntry{Cluster: c.Cfg.ID, Topic: name, Description: description, Tags: tags, Author: h.s.User(r).Name}
	if v.Topology.Topic(name) == nil && !entry.Empty() {
		h.s.Fail(w, r, api.NotFound("unknown topic"))
		return
	}
	before, err := h.s.Store().CatalogEntry(r.Context(), c.Cfg.ID, name)
	if err != nil && !errors.Is(err, store.ErrNotFound) {
		h.s.Fail(w, r, err)
		return
	}
	saved, err := h.s.Store().PutCatalogEntry(r.Context(), entry)
	if err != nil {
		h.s.Fail(w, r, err)
		return
	}
	// What the entry said, and what it says now; the author and the date are the audit's own.
	h.s.Audit(r, "catalog.update", c.Cfg.ID+"/"+name, map[string]any{"before": catalogText(before), "after": catalogText(saved)})
	api.WriteJSON(w, http.StatusOK, catalogOf(saved, v.Topology.Topic(name) == nil))
}

// catalogText is what an entry says, for the audit trail.
func catalogText(e store.CatalogEntry) map[string]any {
	tags := e.Tags
	if tags == nil {
		tags = []string{}
	}
	return map[string]any{"description": e.Description, "tags": tags}
}

// cleanCatalog checks an entry: a description of reasonable length, and a few
// tags in lower case, which are sorted and kept once each.
func cleanCatalog(description string, tags []string) (string, []string, error) {
	description = strings.TrimSpace(description)
	if utf8.RuneCountInString(description) > maxDescription {
		return "", nil, api.BadRequest(fmt.Sprintf("the description is at most %d characters", maxDescription))
	}
	out := make([]string, 0, len(tags))
	for _, tag := range tags {
		tag = strings.TrimSpace(tag)
		switch {
		case tag == "":
			continue
		case len(tag) > maxTagLength:
			return "", nil, api.BadRequest(fmt.Sprintf("tag %q: at most %d characters", tag, maxTagLength))
		case !tagPattern.MatchString(tag):
			return "", nil, api.BadRequest(fmt.Sprintf("tag %q: lower case letters, digits, dots, dashes and underscores only", tag))
		}
		out = append(out, tag)
	}
	slices.Sort(out)
	out = slices.Compact(out)
	if len(out) > maxTags {
		return "", nil, api.BadRequest(fmt.Sprintf("at most %d tags", maxTags))
	}
	return description, out, nil
}
