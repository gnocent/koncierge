package clusters

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"maps"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"koncierge/internal/cleanup"
	"koncierge/internal/clock"
	"koncierge/internal/config"
	"koncierge/internal/connect"
	connectfake "koncierge/internal/connect/fake"
	"koncierge/internal/store"
)

func TestTopicsUsedByAConnector(t *testing.T) {
	names := []string{"orders", "orders.eu", "cdc.a", "dlq", "history", "other"}
	for name, tc := range map[string]struct {
		typ, class string
		cfg        map[string]string
		active     []string
		want       []string
		known      bool
	}{
		"named and active":        {typ: connect.Sink, cfg: map[string]string{"topics": "orders, gone"}, active: []string{"other"}, want: []string{"gone", "orders", "other"}, known: true},
		"a pattern":               {typ: connect.Sink, cfg: map[string]string{"topics.regex": "orders.*"}, want: []string{"orders", "orders.eu"}, known: true},
		"a pattern Go refuses":    {typ: connect.Sink, cfg: map[string]string{"topics.regex": "(?!x).*"}, active: []string{"other"}, want: []string{"other"}},
		"mirroring takes regexes": {typ: connect.Source, class: "org.apache.kafka.connect.mirror.MirrorSourceConnector", cfg: map[string]string{"topics": "orders.*,cdc\\..*", "source.cluster.alias": "paris"}, want: []string{"cdc.a", "orders", "orders.eu"}, known: true},
		"the topic of a source":   {typ: connect.Source, cfg: map[string]string{"topic": "orders"}, want: []string{"orders"}, known: true},
		"the prefix of a source":  {typ: connect.Source, cfg: map[string]string{"topic.prefix": "cdc"}, want: []string{"cdc.a"}, known: true},
		"a pattern over nothing":  {typ: connect.Sink, cfg: map[string]string{"topics.regex": "zzz.*"}},
		"a prefix over nothing":   {typ: connect.Source, cfg: map[string]string{"topic.prefix": "zzz"}},
		"nothing yet, but active": {typ: connect.Source, cfg: map[string]string{"topic.prefix": "zzz"}, active: []string{"other"}, want: []string{"other"}, known: true},
		"nothing tells":           {typ: connect.Source, cfg: map[string]string{}},
		"own topics tell no more": {typ: connect.Source, cfg: map[string]string{"schema.history.internal.kafka.topic": "history", "errors.deadletterqueue.topic.name": "dlq"}, want: []string{"dlq", "history"}},
	} {
		used, known := topicsUsedBy(connect.Connector{Type: tc.typ, Class: tc.class, Config: tc.cfg}, tc.active, names)
		if got := slices.Sorted(maps.Keys(used)); !slices.Equal(got, tc.want) || known != tc.known {
			t.Errorf("%s: %v (known %v), want %v (known %v)", name, got, known, tc.want, tc.known)
		}
	}
}

func TestConnectorUses(t *testing.T) {
	sink := connect.Connector{Name: "s", Type: connect.Sink, State: "PAUSED", Config: map[string]string{"topics": "orders"}}
	blind := connect.Connector{Name: "b", Type: connect.Source}
	c := &Cluster{connects: []*connectCluster{
		{cfg: config.Connect{Name: "ok"}, last: connectReading{tried: true, ok: true, list: []connect.Connector{sink, blind}}},
		{cfg: config.Connect{Name: "mute"}, last: connectReading{tried: true, ok: true, err: errors.New("refused"), list: []connect.Connector{{Name: "m", Type: connect.Sink, Config: map[string]string{"topics": "old"}}}}},
		{cfg: config.Connect{Name: "never"}},
	}}
	topics, groups, unknown := c.connectorUses([]string{"orders", "old"})
	use := func(n string) []cleanup.Use { return []cleanup.Use{{Code: cleanup.UseConnector, Name: n}} }
	if !slices.Equal(topics["orders"], use("s")) || !slices.Equal(topics["old"], use("m")) || !slices.Equal(groups["connect-s"], use("s")) {
		t.Errorf("uses: %v %v", topics, groups)
	}
	if want := []cleanup.Use{{Code: cleanup.UseConnector, Name: "b"}, {Code: cleanup.UseConnect, Name: "mute"}, {Code: cleanup.UseConnect, Name: "never"}}; !slices.Equal(unknown, want) {
		t.Errorf("unknown: %v, want %v", unknown, want)
	}
}

// The marks and the replays hold what they name; unreadable, each is named as unknown.
func TestCleanupStoreUses(t *testing.T) {
	ctx := context.Background()
	clk := clock.NewManual(t0)
	st, err := store.Open(ctx, t.TempDir(), clk)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	c := &Cluster{Cfg: config.Cluster{ID: "demo"}, log: slog.New(slog.NewTextHandler(io.Discard, nil))}
	if _, err := st.SetCritical(ctx, "demo", store.CriticalTopic, "marked", "op", true); err != nil {
		t.Fatal(err)
	}
	if _, err := st.SetCritical(ctx, "demo", store.CriticalGroup, "g", "op", true); err != nil {
		t.Fatal(err)
	}
	// One replay at a time for a cluster: one from here to elsewhere, one from elsewhere to here.
	var ids []string
	for _, j := range []store.ReplayJob{
		{Cluster: "demo", Source: "from", Target: "there", TargetCluster: "other"},
		{Cluster: "other", Source: "elsewhere", Target: "into", TargetCluster: "demo"},
	} {
		id, err := st.CreateReplayJob(ctx, j, nil)
		if err != nil {
			t.Fatal(err)
		}
		ids = append(ids, strconv.FormatInt(id, 10))
	}
	read := func() cleanup.Input {
		in := cleanup.Input{Groups: []cleanup.Group{{Name: "g"}}}
		for _, n := range []string{"marked", "from", "there", "elsewhere", "into"} {
			in.Topics = append(in.Topics, cleanup.Topic{Name: n})
		}
		c.storeUses(ctx, st, &in)
		return in
	}
	in := read()
	got := map[string][]cleanup.Use{}
	for _, tp := range in.Topics {
		got[tp.Name] = tp.Uses
	}
	critical := []cleanup.Use{{Code: cleanup.UseCritical}}
	replay := func(i int) []cleanup.Use { return []cleanup.Use{{Code: cleanup.UseReplay, Name: ids[i]}} }
	for name, want := range map[string][]cleanup.Use{"marked": critical, "from": replay(0), "there": nil, "elsewhere": nil, "into": {{Code: cleanup.UseReplay}}} {
		if !slices.Equal(got[name], want) {
			t.Errorf("%s: %v, want %v", name, got[name], want)
		}
	}
	// The replay started on another cluster holds the topic here too, under a number that says nothing here.
	in.Now, in.ObservedSince = t0, t0.Add(-90*24*time.Hour)
	for i := range in.Topics {
		tp := &in.Topics[i]
		tp.User, tp.KeptKnown, tp.Kept, tp.LastWrite, tp.ReadersKnown = true, true, 1, t0.Add(-60*24*time.Hour), true
	}
	for _, h := range cleanup.Find(in, cleanup.Options{IdleDays: 30}).Held {
		if h.Name == "into" && *h.Gates.Used != (cleanup.Gate{State: cleanup.Held, Code: cleanup.UseReplay}) {
			t.Errorf("into: %+v", h.Gates.Used)
		}
	}
	for _, c := range cleanup.Find(in, cleanup.Options{IdleDays: 30}).Candidates {
		if c.Name == "into" || c.Name == "from" {
			t.Errorf("%s proposed", c.Name)
		}
	}
	if !slices.Equal(in.Groups[0].Uses, critical) || len(in.UsesUnknown) != 0 {
		t.Errorf("group %v, unknown %v", in.Groups[0].Uses, in.UsesUnknown)
	}

	for _, tc := range []struct{ table, code string }{{"critical_mark", cleanup.UseCritical}, {"replay_job", cleanup.UseReplay}} {
		if _, err := st.Meta.ExecContext(ctx, "ALTER TABLE "+tc.table+" RENAME TO gone"); err != nil {
			t.Fatal(err)
		}
		if in := read(); !slices.Equal(in.UsesUnknown, []cleanup.Use{{Code: tc.code}}) {
			t.Errorf("%s unreadable: %v", tc.table, in.UsesUnknown)
		}
		if _, err := st.Meta.ExecContext(ctx, "ALTER TABLE gone RENAME TO "+tc.table); err != nil {
			t.Fatal(err)
		}
	}
}

// MirrorMaker names its patterns after the source cluster, its topics here after the alias of that cluster.
func TestMirroredTopicsAreHeld(t *testing.T) {
	names := []string{"paris.orders", "paris.stock", "orders"}
	const source = "org.apache.kafka.connect.mirror.MirrorSourceConnector"
	for name, tc := range map[string]struct {
		cfg    map[string]string
		active []string
		held   string
		known  bool
	}{
		"behind the alias":       {cfg: map[string]string{"topics": "orders.*", "source.cluster.alias": "paris"}, held: "paris.orders", known: true},
		"no topics means all":    {cfg: map[string]string{"source.cluster.alias": "paris"}, active: []string{"paris.orders"}, held: "paris.stock", known: true},
		"the alias not told":     {cfg: map[string]string{"topics": "orders.*"}, active: []string{"paris.stock"}},
		"a policy of one's own":  {cfg: map[string]string{"topics": "orders.*", "source.cluster.alias": "paris", "replication.policy.class": "x.Rename"}},
		"names kept as they are": {cfg: map[string]string{"topics": "orders", "replication.policy.class": "org.apache.kafka.connect.mirror.IdentityReplicationPolicy"}, held: "orders", known: true},
	} {
		used, known := topicsUsedBy(connect.Connector{Type: connect.Source, Class: source, Config: tc.cfg}, tc.active, names)
		if known != tc.known || tc.held != "" && !used[tc.held] {
			t.Errorf("%s: %v (known %v)", name, used, known)
		}
	}
	mm := connect.Connector{Name: "mm", Type: connect.Source, Class: source, Config: map[string]string{"topics": "orders.*", "source.cluster.alias": "paris"}}
	if got := candidatesUnder(connectReading{tried: true, ok: true, list: []connect.Connector{mm}}, "paris.orders"); len(got) != 0 {
		t.Errorf("a mirrored topic proposed: %v", got)
	}
}

// candidatesUnder gives what Find proposes among idle topics without reader, under one Connect cluster as read.
func candidatesUnder(rd connectReading, names ...string) []cleanup.Candidate {
	c := &Cluster{connects: []*connectCluster{{cfg: config.Connect{Name: "c"}, last: rd}}}
	topics, _, unknown := c.connectorUses(names)
	now := t0
	in := cleanup.Input{Now: now, ObservedSince: now.Add(-90 * 24 * time.Hour), UsesUnknown: unknown}
	for _, n := range names {
		in.Topics = append(in.Topics, cleanup.Topic{Name: n, User: true, KeptKnown: true, Kept: 1, LastWrite: now.Add(-60 * 24 * time.Hour), ReadersKnown: true, Uses: topics[n]})
	}
	return cleanup.Find(in, cleanup.Options{IdleDays: 30}).Candidates
}

// noTopics answers every request of the simulated Connect but those for the topics of a connector.
type noTopics struct{ http.RoundTripper }

func (n noTopics) RoundTrip(r *http.Request) (*http.Response, error) {
	if strings.HasSuffix(r.URL.Path, "/topics") {
		return nil, errors.New("refused")
	}
	return n.RoundTripper.RoundTrip(r)
}

// A connector whose topics Connect fails to give may work on any topic.
func TestTopicsNotAnsweredHold(t *testing.T) {
	r := rigWith(t, "clusters:\n  - id: demo\n    name: Demo\n    sim: cleanup\n    connect:\n      - name: c1\n        sim: true\n")
	cc := r.c.connects[0]
	client, err := connect.New(config.Connect{Name: "c1", URLs: []string{connectfake.SimURL}}, noTopics{connectfake.Demo().Transport()})
	if err != nil {
		t.Fatal(err)
	}
	cc.client = client
	r.c.ReadConnectNow(r.ctx)
	rd := cc.snapshot()
	if !rd.ok || rd.err != nil || len(rd.list) == 0 {
		t.Fatalf("reading: %v %v %d", rd.ok, rd.err, len(rd.list))
	}
	_, _, unknown := r.c.connectorUses(nil)
	if len(unknown) != len(rd.list) {
		t.Errorf("unknown %v for %d connectors", unknown, len(rd.list))
	}
	if got := candidatesUnder(rd, "anything"); len(got) != 0 {
		t.Errorf("proposed: %v", got)
	}
}

// MirrorMaker writes the positions of the groups it follows on this cluster, where they have no member.
func TestCheckpointGroupsAreHeld(t *testing.T) {
	names := []string{"app-a", "app-b", "other"}
	for name, tc := range map[string]struct {
		cfg  map[string]string
		want []string
	}{
		"all by default": {map[string]string{"sync.group.offsets.enabled": "true", "groups.exclude": "app-.*"}, names},
		"its patterns":   {map[string]string{"sync.group.offsets.enabled": "true", "groups": "app-.*, x"}, []string{"app-a", "app-b"}},
		"unreadable":     {map[string]string{"sync.group.offsets.enabled": "true", "groups": "${file:/x:g}"}, names},
		"not synced":     {map[string]string{}, nil},
	} {
		cn := connect.Connector{Name: "cp", Class: "org.apache.kafka.connect.mirror.MirrorCheckpointConnector", Type: connect.Source, Config: tc.cfg}
		c := &Cluster{connects: []*connectCluster{{cfg: config.Connect{Name: "mm"}, last: connectReading{tried: true, ok: true, list: []connect.Connector{cn}}}}}
		if got := slices.Sorted(maps.Keys(c.checkpointUses(names))); !slices.Equal(got, tc.want) {
			t.Errorf("%s: %v, want %v", name, got, tc.want)
		}
	}
}

// Without a topic that Connect names, settings that do not tell the real name leave the topics unknown.
func TestSettingsThatDoNotNameTheTopic(t *testing.T) {
	names := []string{"orders", "cdc.a"}
	for name, tc := range map[string]struct {
		typ    string
		cfg    map[string]string
		active []string
		known  bool
	}{
		"a variable":            {typ: connect.Sink, cfg: map[string]string{"topics": "${file:/x:t}"}},
		"a renaming source":     {typ: connect.Source, cfg: map[string]string{"topic.prefix": "cdc", "transforms": "r", "transforms.r.type": "org.apache.kafka.connect.transforms.RegexRouter"}},
		"renamed, but active":   {typ: connect.Source, cfg: map[string]string{"topic.prefix": "cdc", "transforms": "r", "transforms.r.type": "org.apache.kafka.connect.transforms.RegexRouter"}, active: []string{"orders"}, known: true},
		"a sink that renames":   {typ: connect.Sink, cfg: map[string]string{"topics": "orders", "transforms": "r", "transforms.r.type": "org.apache.kafka.connect.transforms.RegexRouter"}, known: true},
		"a transform of fields": {typ: connect.Source, cfg: map[string]string{"topic": "orders", "transforms": "m", "transforms.m.type": "org.apache.kafka.connect.transforms.MaskField$Value"}, known: true},
	} {
		if _, known := topicsUsedBy(connect.Connector{Type: tc.typ, Config: tc.cfg}, tc.active, names); known != tc.known {
			t.Errorf("%s: known %v, want %v", name, known, tc.known)
		}
	}
}
