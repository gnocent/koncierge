package clusters

import (
	"net/http"
	"time"

	"koncierge/internal/api"
	"koncierge/internal/auth"
	"koncierge/internal/chronicle"
	"koncierge/internal/config"
	"koncierge/internal/source"
)

// registerChronicle serves what a person writes about a cluster and, later in the lot, the chronicle of an object. The
// annotations are read by whoever has a role on the cluster and written by its operators (the guard of the route says so).
func registerChronicle(s *api.Server, h *handlers) {
	s.Handle("GET /api/v1/clusters/{id}/annotations", api.Reader, h.annotations)
	s.Handle("POST /api/v1/clusters/{id}/annotations", api.Operator, h.annotationAdd)
	s.Handle("GET /api/v1/clusters/{id}/annotations/{annotation}", api.Reader, h.annotationGet)
	s.Handle("PUT /api/v1/clusters/{id}/annotations/{annotation}", api.Operator, h.annotationPut)
	s.Handle("DELETE /api/v1/clusters/{id}/annotations/{annotation}", api.Operator, h.annotationDelete)
	s.Handle("GET /api/v1/clusters/{id}/chronicle", api.Reader, h.chronicle)
	s.Handle("GET /api/v1/clusters/{id}/chronicle/lanes", api.Reader, h.chronicleLanes)
	s.Handle("GET /api/v1/clusters/{id}/chronicle/gestures", api.Operator, h.chronicleGestures)
	s.Handle("GET /api/v1/clusters/{id}/chronicle/gestures/{entry}", api.Operator, h.chronicleGesture)
	s.Handle("GET /api/v1/audit/around", api.Reader, h.auditAround)
	s.Handle("GET /api/v1/audit/gestures", api.OperatorOrSuperAudit, h.auditGestures)
	s.Handle("GET /api/v1/audit/gestures/mine", api.Reader, h.auditGesturesMine)
	s.Handle("GET /api/v1/audit/gestures/{entry}", api.Reader, h.auditGesture) // AuditReader asks for an operator without mine
}

// chronicle serves what happened around an object (kind=, name=), over [from, to], with its neighbours when near=near. The
// gestures of the journal are in it for the operators of the cluster only (arbitrage 7); the answer is kept a minute by the
// right as well.
func (h *handlers) chronicle(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	c, ok := h.reg.Get(id)
	if !ok || h.s.User(r).RoleOn(id) == auth.RoleNone {
		h.s.Fail(w, r, api.NotFound("unknown cluster"))
		return
	}
	q := r.URL.Query()
	self := chronicle.Object{Kind: q.Get("kind"), Name: q.Get("name")}
	switch self.Kind {
	case chronicle.KindCluster:
	case chronicle.KindBroker, chronicle.KindTopic, chronicle.KindGroup, chronicle.KindConnector:
		if self.Name == "" {
			h.s.Fail(w, r, api.BadRequest("name is needed"))
			return
		}
	default:
		h.s.Fail(w, r, api.BadRequest("kind is cluster, broker, topic, group or connector"))
		return
	}
	near := q.Get("near") == "near"
	from, to, ok := h.window(w, r, 24*3600*1000)
	if !ok {
		return
	}
	if q.Get("to") == "" && q.Get("before") == "" { // "now" to the minute, so that the memory of a minute is of use
		up := (to + 59_999) / 60_000 * 60_000
		if q.Get("from") == "" {
			from += up - to
		}
		to = up
	}
	var back int64 // "just before": the window is [before-back, before)
	if r.URL.Query().Get("before") != "" {
		at, err := h.s.TimeParam(r, "before")
		if err != nil {
			h.s.Fail(w, r, err)
			return
		}
		switch q.Get("back") {
		case "", "30m":
			back = 30 * 60 * 1000
		case "2h":
			back = 2 * 3600 * 1000
		case "24h":
			back = 24 * 3600 * 1000
		default:
			h.s.Fail(w, r, api.BadRequest("back is 30m, 2h or 24h"))
			return
		}
		from, to = at.UnixMilli()-back, at.UnixMilli()
	}
	see := h.s.User(r).RoleOn(id) == auth.RoleOperator
	key := chronicleKey(id, self, from, to, near, see, back)
	ans, err := h.reg.chronicleMem.kept(key, h.s.Now().UnixMilli(), func() (ChronicleAnswer, error) {
		d := chronicleDeps{Others: h.s.Store(), Journal: h.s.Store(), Cluster: id}
		if hist := c.History(); hist != nil {
			d.Hist = hist
		}
		if c.coll != nil {
			d.Topo = c.coll.Latest().Topology
			d.SeenUntil, d.Interval = c.lastReadAt(r.Context(), h.s.Now().UnixMilli()), chronicleInterval(c.Cfg.Collect, d.Topo)
		}
		d.Connectors, d.ConnGroups = c.connectorTopics(), c.connectorGroups()
		ts := h.reg.teamsNow()
		switch self.Kind {
		case chronicle.KindTopic:
			d.Teams = []string{ts.Topic(self.Name)}
			d.Subjects = c.subjectsOfTopic(self.Name)
		case chronicle.KindGroup:
			d.Teams = []string{ts.Group(self.Name)}
		}
		ans, err := buildChronicle(r.Context(), d, self, near, from, to, see)
		ans.Collection = collectionOf(d.SeenUntil, d.Interval, h.s.Now().UnixMilli())
		if err != nil || back == 0 {
			return ans, err
		}
		return chronicleBefore(r.Context(), d, ans, to, back)
	})
	if err != nil {
		h.s.Fail(w, r, err)
		return
	}
	api.WriteJSON(w, http.StatusOK, ans)
}

// collectionOf says how fresh the latest capture is: late when it is older than twice the rhythm of the captures.
func collectionOf(last int64, interval time.Duration, now int64) *ChronicleCollection {
	switch {
	case last == 0:
		return &ChronicleCollection{State: "none"}
	case now-last > 2*interval.Milliseconds():
		return &ChronicleCollection{State: "late", LastSeen: last}
	}
	return &ChronicleCollection{State: "ok", LastSeen: last}
}

// chronicleInterval is captureInterval, with the rhythm of the configurations that the collection works out when none is set:
// the one it sets (Config.EveryMs), else the advice for the size of the cluster (a cluster of 25 000 topics is read every ten minutes).
func chronicleInterval(c config.Collect, topo *source.Topology) time.Duration {
	iv := captureInterval(c)
	if topo != nil && c.ConfigInterval == 0 {
		iv = max(iv, time.Duration(max(topo.Config.EveryMs, topo.Config.AdviceMs))*time.Millisecond)
	}
	return iv
}
