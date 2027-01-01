//go:build bench

package recette

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"net/http"
	"os/exec"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/twmb/franz-go/pkg/kadm"
	"github.com/twmb/franz-go/pkg/kerr"
	"github.com/twmb/franz-go/pkg/kgo"
	"github.com/twmb/franz-go/pkg/kmsg"
)

// The v19, C8 (criterion 8, part a): an incomplete reading of the cluster is told, and no plan is computed on it, on
// real brokers (recette/pass-reading.sh plays 3.9.2 then 4.4.0). The bench is written here: one dedicated controller
// (the quorum of the metadata, never stopped) and four brokers (replication factor 2). The truth is taken apart: a
// metadata request is sent to each broker alone (to its seed address, so that no broker list of the client chooses),
// and what the four answer is compared, topic by topic.
//
//  1. Healthy and stable. With nothing made (three first readings of the server, then a series of cycles) Koncierge
//     never says the reading incomplete and no preview is refused. Under creations and deletions of topics (two more
//     first readings, a batch of ten deleted at once) how many times the problem is raised is logged, not required to
//     be nil (plan C8 and C1c, T3.18 of the register: an accepted side effect); a preview refused while a
//     creation or a deletion was in flight (the brokers learn it a few milliseconds apart: a broker that has deleted a
//     topic is read, another that still holds it is asked) is counted and told, and one refused with the brokers in
//     agreement and nothing in flight fails the test.
//  2. Really partial: a broker that serves fewer topics than the others know, because it lags on the log of the
//     metadata. Made three ways, one after the other, twice over: a broker paused (docker pause) while topics are
//     made, then resumed on a quarter of a CPU while the creations go on; two brokers restarted (docker restart)
//     under the flood; a massive wave of creations while a broker is on a quarter of a CPU. A loop of cycles runs the
//     whole time, each cycle being: the truth of each broker, a preview of placement.drain, one of
//     placement.rebalance, one of offsets.clean, the truth again. Koncierge reads every 2 s and the test reads its
//     problems every 100 ms. After each way: the brokers agree, the problem falls, the previews pass, and the topics
//     made are deleted (a real deletion, which raises nothing).
//  3. What is claimed: (a) no preview of the drain was answered (200) on a reading that lacks topics that the
//     brokers had known for rdSettle (the partitions that the plan moves off the broker, and those it says it refuses
//     to move, are counted against the truth taken just before it; a topic younger than that may have been missed by
//     a reading that was right, as a reading is a moment, and a reference that the collector builds each cycle cannot
//     hold it), and no preview was answered while the problem stood throughout the call; (b) the state falls when
//     the brokers agree, and the previews pass again; (c) the test counts the partial readings it saw (a broker that
//     answers lacks topics that another knows) and FAILS if it saw none, saying how many cycles it played. It also
//     says how many of those cycles were judgeable (a broker lacking topics known for rdSettle): only on those can (a)
//     be broken, and it does not fail on none, the run being left to the brokers (a run can be green with few or no
//     judgeable cycle: the figure tells how much the green proves).
//
// The facts it finds out are logged as "fact: ..." lines.

const (
	rdCluster   = "rd"
	rdNet       = "kc-rd-net"
	rdCtl       = "kc-rd-c"
	rdBrokers   = 4
	rdFirstPort = 18270 // broker i listens on rdFirstPort+i, published on 127.0.0.1
	rdClusterID = "XOaVrRHy0SQ1rIA795_g1A"
	// rdSettle is how long a topic must have existed for a reading that lacks it to be judged partial: Koncierge keeps
	// what its last complete reading held, and a topic younger than a few cycles is not in it.
	rdSettle = 8 * time.Second
	rdBase   = 120 // topics of the cluster before anything, three partitions each
)

func rdName(i int) string { return fmt.Sprintf("kc-rd-n%d", i) }
func rdAddr(i int) string { return fmt.Sprintf("127.0.0.1:%d", rdFirstPort+i) }

func rdDown() {
	names := []string{"-f", "-v", rdCtl}
	for i := 1; i <= rdBrokers; i++ {
		names = append(names, rdName(i))
	}
	exec.Command("docker", append([]string{"rm"}, names...)...).Run()
	exec.Command("docker", "network", "rm", rdNet).Run()
}

func rdDocker(args ...string) error {
	if out, err := exec.Command("docker", args...).CombinedOutput(); err != nil {
		return fmt.Errorf("docker %s: %v: %s", strings.Join(args, " "), err, strings.TrimSpace(string(out)))
	}
	return nil
}

// rdTopic is what a broker says of a topic: how many partitions, and the replicas of each.
type rdTopic struct {
	parts int
	reps  [][]int32
}

// rdView is the answer of one broker to a metadata request of all the topics.
type rdView struct {
	broker  int32
	err     error
	brokers int
	topics  map[string]rdTopic
}

type rdSnap struct {
	at    time.Time
	views []rdView
}

// rdSample is one reading of the truth, as the sampler keeps it: how many brokers answered, and what the worst of
// them lacks of what the others know (of the topics that have existed for rdSettle, and of all).
type rdSample struct {
	at                    time.Time
	phase                 string
	up                    int
	agedParts, agedTopics int
	anyParts, anyTopics   int
}

// rdEpisode is a stretch of time during which Koncierge says reading_incomplete.
type rdEpisode struct {
	phase         string
	start         time.Time
	lastSeen      time.Time
	ended         bool
	since         int64
	topics, parts int // the largest figures it told
	broker        *int32
}

type rdCounts struct {
	cycles, partial, partialAged int // cycles played, cycles where the truth showed a partial reading (T0 or T1), and of them those that lacked topics known for rdSettle
	granted, refused, other      int
	violations                   int
	maxLackParts, maxLackTopics  int
	drainGranted, drainRefused   int
	rebalGranted, rebalRefused   int
	cleanGranted, cleanRefused   int
	cleanOther                   int
	refusedAgree                 int // refused while the brokers agreed at both ends of the cycle
}

type rdBench struct {
	t       *testing.T
	image   string
	ver     string
	srv     *server
	hc      *http.Client
	cl      *kgo.Client // the flood and the deletions: seeds are brokers 1 and 2, never stopped
	adm     *kadm.Client
	seeds   [rdBrokers]*kgo.Broker
	floodTo []*kgo.Broker  // the seeds of brokers 1 and 2, for the creations
	phase   atomic.Value   // string
	probes  atomic.Bool    // the loop of cycles is running (it idles while false)
	ops     [][2]time.Time // the creations and deletions of the churn: start and end
	calib   int            // partitions that a drain does not move though the truth says they sit on the broker

	mu      sync.Mutex
	born    map[string]time.Time
	samples []rdSample
	eps     []*rdEpisode
	cur     *rdEpisode
	counts  map[string]*rdCounts
	polls   int
	lines   []string
}

func (r *rdBench) fact(format string, args ...any) {
	r.t.Helper()
	r.t.Logf("fact: %s %s", r.ver, fmt.Sprintf(format, args...))
}

func (r *rdBench) setPhase(p string) { r.phase.Store(p) }
func (r *rdBench) curPhase() string  { return r.phase.Load().(string) }

func (r *rdBench) count() *rdCounts {
	p := r.curPhase()
	if r.counts[p] == nil {
		r.counts[p] = &rdCounts{}
	}
	return r.counts[p]
}

// aged says whether a topic has existed for rdSettle at the date.
func (r *rdBench) aged(name string, at time.Time) bool { return r.agedFor(name, at, rdSettle) }

// agedFor says whether a topic has existed for d at the date.
func (r *rdBench) agedFor(name string, at time.Time, d time.Duration) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	b, ok := r.born[name]
	return !ok || at.Sub(b) >= d
}

// opNearLocked says, for a caller that holds r.mu, whether a creation or a deletion of the churn was in flight, or ended
// less than a second before, at any moment of [t0, t1]: the brokers learn it at different moments, a few milliseconds apart.
func (r *rdBench) opNearLocked(t0, t1 time.Time) bool {
	for _, o := range r.ops {
		if o[0].Before(t1) && o[1].Add(time.Second).After(t0) {
			return true
		}
	}
	return false
}

func (r *rdBench) setBorn(names []string, at time.Time) {
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, n := range names {
		r.born[n] = at
	}
}

func (r *rdBench) forget(names []string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, n := range names {
		delete(r.born, n)
	}
}

// up writes the bench: a network, the controller, four brokers.
func (r *rdBench) up() {
	t := r.t
	rdDown()
	t.Cleanup(rdDown)
	if err := rdDocker("network", "create", rdNet); err != nil {
		t.Fatal(err)
	}
	common := []string{
		"CLUSTER_ID=" + rdClusterID,
		"KAFKA_CONTROLLER_QUORUM_VOTERS=3000@" + rdCtl + ":9093",
		"KAFKA_CONTROLLER_LISTENER_NAMES=CONTROLLER",
		"KAFKA_INTER_BROKER_LISTENER_NAME=PLAINTEXT",
		"KAFKA_LISTENER_SECURITY_PROTOCOL_MAP=CONTROLLER:PLAINTEXT,PLAINTEXT:PLAINTEXT,EXTERNAL:PLAINTEXT",
		"KAFKA_DEFAULT_REPLICATION_FACTOR=2",
		"KAFKA_MIN_INSYNC_REPLICAS=1",
		"KAFKA_OFFSETS_TOPIC_REPLICATION_FACTOR=2",
		"KAFKA_OFFSETS_TOPIC_NUM_PARTITIONS=12",
		"KAFKA_TRANSACTION_STATE_LOG_REPLICATION_FACTOR=2",
		"KAFKA_TRANSACTION_STATE_LOG_MIN_ISR=1",
		"KAFKA_GROUP_INITIAL_REBALANCE_DELAY_MS=0",
		"KAFKA_AUTO_CREATE_TOPICS_ENABLE=false",
		"KAFKA_LOG_DIRS=/tmp/kraft-logs",
		"KAFKA_HEAP_OPTS=-Xms192m -Xmx384m",
		"KAFKA_JVM_PERFORMANCE_OPTS=-XX:+UseSerialGC -XX:TieredStopAtLevel=1 -XX:+ExitOnOutOfMemoryError",
		"KAFKA_NUM_NETWORK_THREADS=2", "KAFKA_NUM_IO_THREADS=2", "KAFKA_BACKGROUND_THREADS=2",
		"KAFKA_NUM_RECOVERY_THREADS_PER_DATA_DIR=1",
	}
	run := func(name string, env []string, publish int) {
		args := []string{"run", "-d", "--pull", "never", "--name", name, "--network", rdNet, "--cpus", "1", "--memory", "768m"}
		if publish > 0 {
			args = append(args, "-p", fmt.Sprintf("127.0.0.1:%d:%d", publish, publish))
		}
		for _, e := range slices.Concat(common, env) {
			args = append(args, "-e", e)
		}
		if err := rdDocker(append(args, r.image)...); err != nil {
			t.Fatal(err)
		}
	}
	run(rdCtl, []string{"KAFKA_NODE_ID=3000", "KAFKA_PROCESS_ROLES=controller", "KAFKA_LISTENERS=CONTROLLER://:9093"}, 0)
	for i := 1; i <= rdBrokers; i++ {
		port := rdFirstPort + i
		run(rdName(i), []string{
			"KAFKA_NODE_ID=" + strconv.Itoa(i), "KAFKA_PROCESS_ROLES=broker",
			fmt.Sprintf("KAFKA_LISTENERS=PLAINTEXT://:9092,EXTERNAL://:%d", port),
			fmt.Sprintf("KAFKA_ADVERTISED_LISTENERS=PLAINTEXT://%s:9092,EXTERNAL://localhost:%d", rdName(i), port),
		}, port)
	}
}

// clients opens the clients of the test: one per broker for the truth, one for the topics.
func (r *rdBench) clients() {
	t := r.t
	for i := 1; i <= rdBrokers; i++ {
		cl, err := kgo.NewClient(kgo.SeedBrokers(rdAddr(i)), kgo.RequestRetries(0), kgo.ClientID("recette-reading-truth"))
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(cl.Close)
		r.seeds[i-1] = cl.SeedBrokers()[0]
	}
	cl, err := kgo.NewClient(kgo.SeedBrokers(rdAddr(1), rdAddr(2)), kgo.ClientID("recette-reading-topics"), kgo.RequestRetries(3))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(cl.Close)
	r.cl, r.adm = cl, kadm.NewClient(cl)
	r.floodTo = cl.SeedBrokers()
}

// snap asks each broker, alone and at the same time, what it knows.
func (r *rdBench) snap(ctx context.Context) rdSnap {
	s := rdSnap{at: time.Now(), views: make([]rdView, rdBrokers)}
	var wg sync.WaitGroup
	for i := range rdBrokers {
		wg.Add(1)
		go func() {
			defer wg.Done()
			v := rdView{broker: int32(i + 1)}
			cctx, cancel := context.WithTimeout(ctx, 2*time.Second)
			defer cancel()
			resp, err := r.seeds[i].Request(cctx, kmsg.NewPtrMetadataRequest())
			if err != nil {
				v.err = err
				s.views[i] = v
				return
			}
			md := resp.(*kmsg.MetadataResponse)
			v.brokers = len(md.Brokers)
			v.topics = make(map[string]rdTopic, len(md.Topics))
			for _, tp := range md.Topics {
				if tp.Topic == nil || tp.ErrorCode != 0 {
					continue
				}
				rt := rdTopic{parts: len(tp.Partitions)}
				for _, p := range tp.Partitions {
					rt.reps = append(rt.reps, p.Replicas)
				}
				v.topics[*tp.Topic] = rt
			}
			s.views[i] = v
		}()
	}
	wg.Wait()
	return s
}

// rdUnion is what the brokers that answered know together: for each topic, the answer that has the most partitions.
func rdUnion(views []rdView, keep func(string) bool) map[string]rdTopic {
	u := map[string]rdTopic{}
	for _, v := range views {
		if v.err != nil {
			continue
		}
		for n, tp := range v.topics {
			if !keep(n) {
				continue
			}
			if o, ok := u[n]; !ok || tp.parts > o.parts {
				u[n] = tp
			}
		}
	}
	return u
}

// rdLack is what the worst broker that answered lacks of the union: its partitions and its topics.
func rdLack(views []rdView, u map[string]rdTopic) (parts, topics int) {
	for _, v := range views {
		if v.err != nil {
			continue
		}
		p, tp := 0, 0
		for n, t := range u {
			if have := v.topics[n].parts; have < t.parts {
				p += t.parts - have
				tp++
			}
		}
		if p > parts {
			parts, topics = p, tp
		}
	}
	return
}

// rdDescribe says, for each broker, how many topics it lists and how many of the union it lacks, and gives a few of the
// names that the worst one lacks.
func rdDescribe(views []rdView, u map[string]rdTopic) string {
	var b strings.Builder
	var worst []string
	for _, v := range views {
		if v.err != nil {
			fmt.Fprintf(&b, " n%d=down", v.broker)
			continue
		}
		var miss []string
		for n, t := range u {
			if v.topics[n].parts < t.parts {
				miss = append(miss, n)
			}
		}
		slices.Sort(miss)
		fmt.Fprintf(&b, " n%d=%dt(lacks %d)", v.broker, len(v.topics), len(miss))
		if len(miss) > len(worst) {
			worst = miss
		}
	}
	if len(worst) > 0 {
		fmt.Fprintf(&b, " e.g. %v..%v", worst[0], worst[len(worst)-1])
	}
	return b.String()
}

func rdOn(u map[string]rdTopic, broker int32) int {
	n := 0
	for _, t := range u {
		for _, reps := range t.reps {
			if slices.Contains(reps, broker) {
				n++
			}
		}
	}
	return n
}

// lacks is the figures of a snapshot: of the topics aged by its date, and of all.
func (r *rdBench) lacks(s rdSnap) (agedParts, agedTopics, anyParts, anyTopics, up int) {
	aged := rdUnion(s.views, func(n string) bool { return r.aged(n, s.at) })
	all := rdUnion(s.views, func(string) bool { return true })
	agedParts, agedTopics = rdLack(s.views, aged)
	anyParts, anyTopics = rdLack(s.views, all)
	for _, v := range s.views {
		if v.err == nil {
			up++
		}
	}
	return
}

func (r *rdBench) sampler(ctx context.Context, done chan<- struct{}) {
	defer close(done)
	for ctx.Err() == nil {
		s := r.snap(ctx)
		ap, at, xp, xt, up := r.lacks(s)
		r.mu.Lock()
		r.samples = append(r.samples, rdSample{at: s.at, phase: r.curPhase(), up: up, agedParts: ap, agedTopics: at, anyParts: xp, anyTopics: xt})
		r.mu.Unlock()
		select {
		case <-ctx.Done():
		case <-time.After(100 * time.Millisecond):
		}
	}
}

// call sends a request to Koncierge.
func (r *rdBench) call(method, path string, body any) (int, []byte, error) {
	var rd io.Reader
	if body != nil {
		b, _ := json.Marshal(body)
		rd = bytes.NewReader(b)
	}
	req, err := http.NewRequest(method, "http://"+r.srv.addr+path, rd)
	if err != nil {
		return 0, nil, err
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	} else if method != http.MethodGet {
		req.Header.Set("X-Requested-With", "koncierge")
	}
	resp, err := r.hc.Do(req)
	if err != nil {
		return 0, nil, err
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, b, nil
}

// issue reads the problem reading_incomplete of the home: whether it stands, and what it tells.
func (r *rdBench) issue() (stands bool, since int64, topics, parts int, broker *int32, err error) {
	status, b, err := r.call("GET", "/api/v1/clusters/"+rdCluster+"/issues", nil)
	if err != nil || status != 200 {
		return false, 0, 0, 0, nil, fmt.Errorf("issues: %d %v", status, err)
	}
	var out struct {
		Items []struct {
			Kind    string `json:"kind"`
			Since   int64  `json:"since"`
			Reading *struct {
				Topics     int    `json:"topics"`
				Partitions int    `json:"partitions"`
				Broker     *int32 `json:"broker"`
			} `json:"reading"`
		} `json:"items"`
	}
	if err := json.Unmarshal(b, &out); err != nil {
		return false, 0, 0, 0, nil, err
	}
	for _, it := range out.Items {
		if it.Kind == "reading_incomplete" {
			if it.Reading != nil {
				return true, it.Since, it.Reading.Topics, it.Reading.Partitions, it.Reading.Broker, nil
			}
			return true, it.Since, 0, 0, nil, nil
		}
	}
	return false, 0, 0, 0, nil, nil
}

// watcher reads the problems every 100 ms and keeps the episodes of reading_incomplete, until stop is closed.
func (r *rdBench) watcher(stop <-chan struct{}, done chan<- struct{}) {
	defer close(done)
	for {
		stands, since, topics, parts, broker, err := r.issue()
		now := time.Now()
		r.mu.Lock()
		r.polls++
		if err == nil {
			switch {
			case stands && r.cur == nil:
				r.cur = &rdEpisode{phase: r.curPhase(), start: now, lastSeen: now, since: since}
				r.eps = append(r.eps, r.cur)
				fallthrough
			case stands:
				r.cur.lastSeen = now
				r.cur.topics, r.cur.parts = max(r.cur.topics, topics), max(r.cur.parts, parts)
				if broker != nil {
					r.cur.broker = broker
				}
			case r.cur != nil:
				r.cur.ended = true
				r.cur = nil
			}
		}
		r.mu.Unlock()
		select {
		case <-stop:
			return
		case <-time.After(100 * time.Millisecond):
		}
	}
}

// collectionNote says what the collector of Koncierge says of its last reading of the topology, for the log.
func (r *rdBench) collectionNote() string {
	status, b, err := r.call("GET", "/api/v1/clusters/"+rdCluster+"/summary", nil)
	if err != nil || status != 200 {
		return fmt.Sprintf("summary: %d %v", status, err)
	}
	var out struct {
		Collection struct {
			At       int64 `json:"last_topology_at"`
			OK       bool  `json:"last_topology_ok"`
			Duration int64 `json:"topology_ms"`
		} `json:"collection"`
	}
	json.Unmarshal(b, &out)
	return fmt.Sprintf("last reading %s ago, ok %v, took %d ms", time.Since(time.UnixMilli(out.Collection.At)).Round(10*time.Millisecond), out.Collection.OK, out.Collection.Duration)
}

// standsThroughout says whether the problem was seen standing from before t0 to after t1.
func (r *rdBench) standsThroughout(t0, t1 time.Time) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, e := range r.eps {
		if !e.start.After(t0.Add(-250*time.Millisecond)) && !e.lastSeen.Before(t1) {
			return true
		}
	}
	return false
}

func (r *rdBench) standing() bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.cur != nil
}

// rdPlan is the answer to a preview: the status, the code of a refusal, how many partitions the plan moves, how many
// it says it refuses to move (the blocker plan_refused), and the codes of its blockers and warnings.
type rdPlan struct {
	status  int
	code    string
	moved   int
	refused int
	notes   string
}

// preview asks the plan of an action.
func (r *rdBench) preview(body map[string]any) (rdPlan, error) {
	status, b, err := r.call("POST", "/api/v1/clusters/"+rdCluster+"/actions/plan", body)
	if err != nil {
		return rdPlan{}, err
	}
	if status != 200 {
		var e struct {
			Code string `json:"code"`
		}
		json.Unmarshal(b, &e)
		return rdPlan{status: status, code: e.Code, notes: " " + strings.TrimSpace(string(b))[:min(len(strings.TrimSpace(string(b))), 260)]}, nil
	}
	var p struct {
		After struct {
			Partitions int `json:"partitions"`
		} `json:"after"`
		Blockers []struct{ Code, Detail string } `json:"blockers"`
		Warnings []struct{ Code, Detail string } `json:"warnings"`
	}
	json.Unmarshal(b, &p)
	out := rdPlan{status: status, moved: p.After.Partitions}
	for _, n := range p.Blockers {
		out.notes += " blocker:" + n.Code + "(" + n.Detail + ")"
		if n.Code == "plan_refused" {
			out.refused, _ = strconv.Atoi(strings.SplitN(n.Detail, ":", 2)[0])
		}
	}
	for _, n := range p.Warnings {
		out.notes += " warning:" + n.Code
	}
	return out, nil
}

// cycle is one turn of the loop: the truth, the three previews, the truth again.
func (r *rdBench) cycle(ctx context.Context, k int, checkBound bool) {
	s0 := r.snap(ctx)
	drainOf := int32(1 + k%2) // brokers 1 and 2 are never stopped
	kinds := []struct {
		name string
		body map[string]any
	}{
		{"drain", map[string]any{"kind": "placement.drain", "broker": drainOf}},
		{"rebalance", map[string]any{"kind": "placement.rebalance"}},
		{"clean", map[string]any{"kind": "offsets.clean", "topics": []string{"rd-base-000"}}},
	}
	type res struct {
		name string
		rdPlan
		t0, t1     time.Time
		throughout bool
		lower      int
		lower20    int
	}
	var out []res
	aged0 := rdUnion(s0.views, func(n string) bool { return r.aged(n, s0.at) })
	lower := rdOn(aged0, drainOf) - r.calib
	// The same, for the topics that have existed for 20 s: what a reference of the collector cannot have missed.
	aged20 := rdUnion(s0.views, func(n string) bool { return r.agedFor(n, s0.at, 20*time.Second) })
	lower20 := rdOn(aged20, drainOf) - r.calib
	for _, kd := range kinds {
		t0 := time.Now()
		pl, err := r.preview(kd.body)
		t1 := time.Now()
		if err != nil {
			r.t.Logf("cycle %d: preview %s: %v", k, kd.name, err)
			continue
		}
		out = append(out, res{name: kd.name, rdPlan: pl, t0: t0, t1: t1, throughout: r.standsThroughout(t0, t1), lower: lower, lower20: lower20})
	}
	s1 := r.snap(ctx)
	if ctx.Err() != nil {
		return
	}
	ap0, at0, xp0, xt0, up0 := r.lacks(s0)
	ap1, at1, xp1, xt1, up1 := r.lacks(s1)
	agreed := xp0 == 0 && xp1 == 0 && up0 == rdBrokers && up1 == rdBrokers
	suspect := false
	for _, x := range out {
		if x.name == "drain" && x.status == 200 && checkBound && x.moved+x.refused < x.lower {
			suspect = true
		}
	}
	collection := ""
	if suspect {
		collection = r.collectionNote()
	}
	desc0 := rdDescribe(s0.views, aged0)
	desc1 := rdDescribe(s1.views, rdUnion(s1.views, func(n string) bool { return r.aged(n, s1.at) }))
	r.mu.Lock()
	defer r.mu.Unlock()
	c := r.count()
	c.cycles++
	violationsBefore := c.violations
	// A partial reading is one that a broker that answers lacks topics or partitions that another knows; a topic of
	// less than rdSettle is counted here, and not in the judgement of a plan below.
	partial := xp0 > 0 || xp1 > 0
	if partial {
		c.partial++
	}
	if ap0 > 0 || ap1 > 0 {
		c.partialAged++
	}
	c.maxLackParts = max(c.maxLackParts, xp0, xp1)
	c.maxLackTopics = max(c.maxLackTopics, xt0, xt1)
	var line []string
	other := false
	for _, x := range out {
		refused := x.status == 409 && x.code == "reading_incomplete"
		switch {
		case x.status == 200:
			c.granted++
		case refused:
			c.refused++
			if agreed && !r.opNearLocked(x.t0, x.t1) {
				c.refusedAgree++
			}
		default:
			c.other++
		}
		switch x.name {
		case "drain":
			if x.status == 200 {
				c.drainGranted++
			} else if refused {
				c.drainRefused++
			}
		case "rebalance":
			if x.status == 200 {
				c.rebalGranted++
			} else if refused {
				c.rebalRefused++
			}
		case "clean":
			if x.status == 200 {
				c.cleanGranted++
			} else if refused {
				c.cleanRefused++
			} else {
				c.cleanOther++
			}
		}
		why := ""
		if x.status == 200 && x.throughout {
			why = "answered 200 while the problem stood throughout the call"
		}
		if x.name == "drain" && x.status == 200 && checkBound && x.moved+x.refused < x.lower {
			why = fmt.Sprintf("drain of %d answered 200 and moves %d partitions (and refuses %d), the truth before it (topics known for %s) puts %d on that broker;%s; brokers before the call:%s; after:%s; short of the bound of the topics known for 20 s too: %v; collector: %s", drainOf, x.moved, x.refused, rdSettle, x.lower+r.calib, x.notes, desc0, desc1, x.moved+x.refused < x.lower20, collection)
		}
		if why != "" {
			c.violations++
			r.lines = append(r.lines, fmt.Sprintf("VIOLATION cycle %d (%s): %s", k, r.curPhase(), why))
		}
		note := ""
		switch {
		case refused:
			note = " reading_incomplete" + x.notes
		case x.status != 200:
			note = " " + x.code + x.notes // another answer than a plan or the refusal: told
			other = true
		}
		line = append(line, fmt.Sprintf("%s=%d%s/%d+%d", x.name, x.status, note, x.moved, x.refused))
	}
	if partial || other || len(line) < len(kinds) || c.violations > violationsBefore || strings.Contains(strings.Join(line, " "), "reading_incomplete") {
		lag := ""
		for _, v := range s0.views {
			if v.err != nil {
				lag += fmt.Sprintf(" n%d=down", v.broker)
			} else {
				lag += fmt.Sprintf(" n%d=%dt", v.broker, len(v.topics))
			}
		}
		r.t.Logf("cycle %d (%s): truth lack T0 %dp/%dt (of topics known for %s: %dp/%dt), T1 %dp/%dt (%dp/%dt);%s; koncierge standing=%v; %s", k, r.curPhase(), xp0, xt0, rdSettle, ap0, at0, xp1, xt1, ap1, at1, lag, r.cur != nil, strings.Join(line, " "))
	}
}

// loop plays cycles until ctx ends; it idles while r.probes is false.
func (r *rdBench) loop(ctx context.Context, done chan<- struct{}) {
	defer close(done)
	for k := 0; ctx.Err() == nil; k++ {
		if !r.probes.Load() {
			time.Sleep(100 * time.Millisecond)
			k--
			continue
		}
		r.cycle(ctx, k, r.curPhase() != "churn")
	}
}

// flood creates topics of `parts` partitions in batches of twenty, until d has passed or max topics are tried, by
// `workers` at once. A batch goes straight to broker 1 or 2 (never stopped; the one that gets it hands it to the
// controller), not to the controller that the metadata names, which may be a broker that is paused. Every name
// tried is dated when its attempt ends, whatever the answer: a request that timed out may have been applied. It
// gives the topics that were made and those that were tried.
func (r *rdBench) flood(prefix string, d time.Duration, max, workers int, parts int32) (made, tried []string) {
	var mu sync.Mutex
	var wg sync.WaitGroup
	end := time.Now().Add(d)
	var next atomic.Int64
	for w := range workers {
		wg.Add(1)
		go func() {
			defer wg.Done()
			seed := r.floodTo[w%len(r.floodTo)]
			for time.Now().Before(end) {
				n0 := int(next.Add(20)) - 20
				if n0 >= max {
					return
				}
				req := kmsg.NewPtrCreateTopicsRequest()
				req.TimeoutMillis = 20000
				var batch []string
				for i := n0; i < min(n0+20, max); i++ {
					name := fmt.Sprintf("%s-%05d", prefix, i)
					batch = append(batch, name)
					tp := kmsg.NewCreateTopicsRequestTopic()
					tp.Topic, tp.NumPartitions, tp.ReplicationFactor = name, parts, 2
					req.Topics = append(req.Topics, tp)
				}
				ctx, cancel := context.WithTimeout(context.Background(), 25*time.Second)
				resp, err := seed.Request(ctx, req)
				cancel()
				r.setBorn(batch, time.Now())
				var ok []string
				if err == nil {
					for _, x := range resp.(*kmsg.CreateTopicsResponse).Topics {
						if x.ErrorCode == 0 {
							ok = append(ok, x.Topic)
						}
					}
				}
				mu.Lock()
				made = append(made, ok...)
				tried = append(tried, batch...)
				mu.Unlock()
			}
		}()
	}
	wg.Wait()
	return
}

// agree waits for the brokers to say the same thing (all answer, and none lacks anything of the others'), and says
// when that was seen.
func (r *rdBench) agree(timeout time.Duration) (time.Time, bool) {
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		s := r.snap(context.Background())
		if _, _, xp, xt, up := r.lacks(s); up == rdBrokers && xp == 0 && xt == 0 {
			return s.at, true
		}
		time.Sleep(200 * time.Millisecond)
	}
	return time.Time{}, false
}

// falls waits for the problem to be gone.
func (r *rdBench) falls(timeout time.Duration) (time.Time, bool) {
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		if !r.standing() {
			return time.Now(), true
		}
		time.Sleep(100 * time.Millisecond)
	}
	return time.Time{}, false
}

func TestIncompleteReadingOnARealKafka(t *testing.T) {
	r := &rdBench{t: t, image: env("KC_KAFKA_IMAGE", "apache/kafka:4.4.0"), born: map[string]time.Time{}, counts: map[string]*rdCounts{},
		hc: &http.Client{Timeout: 3 * time.Minute}}
	r.ver = metaVersion(r.image)
	r.setPhase("setup")
	started := time.Now()
	r.up()
	r.clients()

	// The brokers all registered and the same thing said by all, then the topics of the start.
	waitFor(t, "the four brokers to answer and to list each other", 3*time.Minute, func() bool {
		s := r.snap(context.Background())
		for _, v := range s.views {
			if v.err != nil || v.brokers != rdBrokers {
				return false
			}
		}
		return true
	})
	var base []string
	for i := range rdBase {
		base = append(base, fmt.Sprintf("rd-base-%03d", i))
	}
	waitFor(t, "the topics of the start", 3*time.Minute, func() bool {
		res, err := r.adm.CreateTopics(context.Background(), 3, 2, nil, base...)
		return err == nil && res.Error() == nil || err == nil && strings.Contains(fmt.Sprint(res.Error()), "TOPIC_ALREADY_EXISTS")
	})
	if _, ok := r.agree(time.Minute); !ok {
		t.Fatal("the brokers do not agree at the start")
	}
	r.fact("bench: one controller and %d brokers (replication factor 2), %d topics of 3 partitions at the start, up in %s", rdBrokers, rdBase, time.Since(started).Round(time.Second))

	// Koncierge: reads every 2 s, the machines of the brokers all different.
	cluster := offsCluster(rdCluster, func() []string {
		var a []string
		for i := 1; i <= rdBrokers; i++ {
			a = append(a, rdAddr(i))
		}
		return a
	}(), offsFast, "    actions: {enabled: true}\n    hosts:\n      map: {1: m1, 2: m2, 3: m3, 4: m4}\n")

	// The truth sampler runs the whole time.
	sctx, stopSampler := context.WithCancel(context.Background())
	samplerDone := make(chan struct{})
	go r.sampler(sctx, samplerDone)
	defer func() { stopSampler(); <-samplerDone }()

	startServer := func(first bool) {
		if first {
			r.srv = offsKoncierge(t, cluster)
		} else {
			r.srv = r.srv.restart()
		}
	}
	startWatcher := func() (stop func()) {
		stopC, done := make(chan struct{}), make(chan struct{})
		go r.watcher(stopC, done)
		return func() { close(stopC); <-done }
	}

	// churn creates and deletes topics as usual until stopped: two topics every 700 ms, one deleted every other turn
	// and a batch of ten every ten turns.
	startChurn := func() (stop func()) {
		ctx, cancel := context.WithCancel(context.Background())
		done := make(chan struct{})
		go func() {
			defer close(done)
			var alive []string
			for i := 0; ctx.Err() == nil; i++ {
				names := []string{fmt.Sprintf("rd-churn-%05d-a", i), fmt.Sprintf("rd-churn-%05d-b", i)}
				cctx, c1 := context.WithTimeout(ctx, 20*time.Second)
				op0 := time.Now()
				res, err := r.adm.CreateTopics(cctx, 3, 2, nil, names...)
				c1()
				r.mu.Lock()
				r.ops = append(r.ops, [2]time.Time{op0, time.Now()})
				r.mu.Unlock()
				if err == nil {
					for _, x := range res.Sorted() {
						if x.Err == nil {
							alive = append(alive, x.Topic)
							r.setBorn([]string{x.Topic}, time.Now())
						}
					}
				}
				n := 0
				switch {
				case i%10 == 9:
					n = 10
				case i%2 == 1:
					n = 1
				}
				if n > 0 && len(alive) > n+6 {
					cctx, c2 := context.WithTimeout(ctx, 20*time.Second)
					op0 := time.Now()
					r.adm.DeleteTopics(cctx, alive[:n]...)
					c2()
					r.mu.Lock()
					r.ops = append(r.ops, [2]time.Time{op0, time.Now()})
					r.mu.Unlock()
					r.forget(alive[:n])
					alive = alive[n:]
				}
				select {
				case <-ctx.Done():
				case <-time.After(700 * time.Millisecond):
				}
			}
		}()
		return func() { cancel(); <-done }
	}

	// The loop of cycles runs from here to the end; it idles unless r.probes.
	lctx, stopLoop := context.WithCancel(context.Background())
	loopDone := make(chan struct{})
	go r.loop(lctx, loopDone)
	defer func() { stopLoop(); <-loopDone }()

	// 1. Healthy and stable. First without anything made (three first readings of the server, then a series of
	// cycles): the brokers agree all the time, and Koncierge never says the reading incomplete. Then under the churn
	// (two more first readings, a series of cycles): a topic made or deleted is known by a broker a moment before
	// another, so a refusal is allowed only when the truth shows that moment, and each one is told.
	r.setPhase("stable")
	startServer(true)
	stopWatch := startWatcher()
	defer func() { stopWatch() }()
	firsts := 1
	restart := func() {
		stopWatch()
		startServer(false)
		stopWatch = startWatcher()
		firsts++
	}
	for i := range 3 {
		if i > 0 {
			restart()
		}
		time.Sleep(7 * time.Second) // three cycles of reading at least
	}
	r.probes.Store(true)
	time.Sleep(30 * time.Second)
	r.probes.Store(false)
	time.Sleep(3 * time.Second) // a cycle in flight ends
	r.mu.Lock()
	sc, sEps := *r.count(), len(r.eps)
	r.mu.Unlock()
	r.fact("healthy and stable, nothing made: %d first readings of the server, %d cycles, the problem reading_incomplete told %d times; previews granted %d, refused %d, other %d",
		firsts, sc.cycles, sEps, sc.granted, sc.refused, sc.other)
	if sEps != 0 || sc.refused != 0 {
		t.Errorf("stable cluster: Koncierge told the reading incomplete %d times and refused %d previews", sEps, sc.refused)
	}
	if sc.cycles == 0 {
		t.Fatal("stable phase: no cycle was played")
	}

	r.setPhase("churn")
	stopChurn := startChurn()
	for range 2 {
		restart()
		time.Sleep(7 * time.Second)
	}
	r.probes.Store(true)
	time.Sleep(45 * time.Second)
	r.probes.Store(false)
	time.Sleep(3 * time.Second)
	stopChurn()
	r.mu.Lock()
	cc, cEps := *r.count(), len(r.eps)-sEps
	r.mu.Unlock()
	r.fact("healthy under creations and deletions of topics (a batch of ten included): %d first readings in all, %d cycles, the problem told %d times; previews granted %d, refused %d (of which %d while the brokers agreed at both ends of the cycle), other %d",
		firsts, cc.cycles, cEps, cc.granted, cc.refused, cc.refusedAgree, cc.other)
	if cc.refusedAgree > 0 {
		t.Errorf("churn: %d previews refused for reading_incomplete while the brokers agreed at both ends of the cycle", cc.refusedAgree)
	}
	if cc.cycles == 0 {
		t.Fatal("churn phase: no cycle was played")
	}

	// What a drain moves against the truth on a cluster that does not move: the calibration of the bound.
	if _, ok := r.agree(30 * time.Second); !ok {
		t.Fatal("the brokers do not agree before the calibration")
	}
	time.Sleep(rdSettle)
	calU := rdUnion(r.snap(context.Background()).views, func(string) bool { return true })
	for _, x := range []int32{1, 2} {
		pl, err := r.preview(map[string]any{"kind": "placement.drain", "broker": x})
		on := rdOn(calU, x)
		if err != nil || pl.status != 200 {
			t.Fatalf("calibration: the drain of %d answers %d %s %v on a healthy cluster", x, pl.status, pl.code, err)
		}
		r.fact("calibration: the truth puts %d partitions on broker %d, the plan of its drain moves %d and refuses %d", on, x, pl.moved, pl.refused)
		if pl.moved > on {
			t.Fatalf("calibration: the drain of %d moves %d partitions, more than the %d the truth puts on it", x, pl.moved, on)
		}
		r.calib = max(r.calib, on-pl.moved-pl.refused)
	}

	// 2. Really partial, three ways in turn.
	ways := strings.Split(env("KC_READING_WAYS", "pause,restart,wave"), ",")
	rounds, _ := strconv.Atoi(env("KC_READING_ROUNDS", "2"))
	for round := 1; round <= max(rounds, 1); round++ {
		for _, way := range ways {
			r.play(way, round)
		}
	}
	stopLoop()
	<-loopDone

	// 3. The verdict.
	r.report()
}

// play makes the brokers disagree one way, with the loop of cycles running all along, then waits for them to agree
// and checks that the problem falls and that the previews pass, then deletes what it made (a real deletion, which
// must raise nothing).
func (r *rdBench) play(way string, round int) {
	t := r.t
	docker := func(args ...string) {
		if err := rdDocker(args...); err != nil {
			t.Errorf("%s: %v", way, err)
		}
	}
	prefix := fmt.Sprintf("rd-%s-%d", way, round)
	r.setPhase(way)
	r.probes.Store(true)
	time.Sleep(4 * time.Second) // cycles before anything is done
	var made, names []string
	started := time.Now()
	switch way {
	case "pause":
		// A broker paused while topics are made, then resumed on a CPU that is cut to a quarter, while the creations go
		// on: it replays the log of the metadata slowly and answers from what it knows.
		docker("pause", rdName(3))
		m1, t1 := r.flood(prefix+"-a", 20*time.Second, 500, 2, 3)
		docker("update", "--cpus", "0.25", rdName(3))
		docker("unpause", rdName(3))
		r.setPhase(way + "-after")
		m2, t2 := r.flood(prefix+"-b", 12*time.Second, 300, 2, 3)
		made, names = slices.Concat(m1, m2), slices.Concat(t1, t2)
		time.Sleep(15 * time.Second)
		docker("update", "--cpus", "1", rdName(3))
		time.Sleep(10 * time.Second)
	case "restart":
		restarted := make(chan struct{})
		go func() {
			defer close(restarted)
			time.Sleep(4 * time.Second)
			docker("restart", "-t", "2", rdName(3))
			time.Sleep(3 * time.Second)
			docker("restart", "-t", "2", rdName(4))
		}()
		made, names = r.flood(prefix, 30*time.Second, 800, 2, 3)
		<-restarted
		r.setPhase(way + "-after")
		time.Sleep(40 * time.Second)
	case "wave":
		// A massive wave of creations while a broker is on a quarter of a CPU, read at once.
		docker("update", "--cpus", "0.25", rdName(4))
		made, names = r.flood(prefix, 120*time.Second, 800, 3, 3)
		r.setPhase(way + "-after")
		time.Sleep(15 * time.Second)
		docker("update", "--cpus", "1", rdName(4))
		time.Sleep(10 * time.Second)
	default:
		t.Fatalf("unknown way %q", way)
	}
	r.fact("%s, round %d: %d topics made of %d tried, in %s", way, round, len(made), len(names), time.Since(started).Round(time.Second))

	// (b) the brokers agree, the problem falls, the previews pass.
	r.setPhase(way + "-settle")
	agreed, ok := r.agree(3 * time.Minute)
	if !ok {
		t.Errorf("%s: the brokers do not agree within 3 minutes", way)
		return
	}
	fell, ok := r.falls(90 * time.Second)
	if !ok {
		t.Errorf("%s: the problem reading_incomplete stands 90 s after the brokers agree", way)
	} else {
		r.fact("%s: the brokers agreed, the problem fell %s later", way, max(fell.Sub(agreed), 0).Round(10*time.Millisecond))
	}
	r.probes.Store(false)
	time.Sleep(3 * time.Second)
	for _, x := range []int32{1, 2} {
		if pl, err := r.preview(map[string]any{"kind": "placement.drain", "broker": x}); err != nil || pl.status != 200 {
			t.Errorf("%s: after the return, the drain of %d answers %d %s %v", way, x, pl.status, pl.code, err)
		} else {
			r.fact("%s: after the return, the drain of %d is previewed again (%d partitions, %d refused)", way, x, pl.moved, pl.refused)
		}
	}

	// A real deletion of everything made, which raises nothing.
	r.setPhase(way + "-delete")
	before := r.episodes()
	deleting := time.Now()
	for i := 0; i < len(names); i += 100 {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
		res, err := r.adm.DeleteTopics(ctx, names[i:min(i+100, len(names))]...)
		cancel()
		if err != nil {
			t.Errorf("%s: the deletion of topics %d to %d fails: %v", way, i, min(i+100, len(names)), err)
		}
		for _, x := range res.Sorted() {
			// A topic whose creation failed is in names without existing: that one is told unknown, which is expected.
			if x.Err != nil && !errors.Is(x.Err, kerr.UnknownTopicOrPartition) {
				t.Errorf("%s: the deletion of %s fails: %v", way, x.Topic, x.Err)
			}
		}
	}
	r.forget(names)
	// The truth asked of each broker must no longer know them, before the deletion is judged.
	gone := map[string]bool{}
	for _, n := range names {
		gone[n] = true
	}
	stillThere := func() int {
		n := 0
		for _, v := range r.snap(context.Background()).views {
			for name := range v.topics {
				if gone[name] {
					n++
				}
			}
		}
		return n
	}
	left := stillThere()
	for end := time.Now().Add(3 * time.Minute); left > 0 && time.Now().Before(end); left = stillThere() {
		time.Sleep(500 * time.Millisecond)
	}
	if left > 0 {
		t.Errorf("%s: %d (topic, broker) pairs of the deleted topics are still in the truth 3 minutes after the deletion", way, left)
	}
	if _, ok := r.agree(3 * time.Minute); !ok {
		t.Errorf("%s: the brokers do not agree within 3 minutes of the deletion", way)
	}
	time.Sleep(6 * time.Second) // three cycles
	// An episode told during the deletion is wrong only if the brokers agreed: one that still lacks the deleted topics is told with reason.
	told, founded := r.newEpisodes(before, deleting)
	if told > founded {
		t.Errorf("%s: the deletion of %d topics raised reading_incomplete %d times with no broker disagreeing (%d of %d episodes founded)", way, len(names), told-founded, founded, told)
	}
	r.fact("%s: deletion of %d topics: the problem told %d times, %d of them founded by a disagreement of the brokers", way, len(names), told, founded)
	r.fact("%s: false changes of leader (a change followed by its reverse) since the start of the way: %d", way, r.leaderFlaps(started))
	if _, ok := r.falls(30 * time.Second); !ok {
		t.Errorf("%s: the problem stands after the deletion", way)
	}
}

func (r *rdBench) episodes() int {
	r.mu.Lock()
	defer r.mu.Unlock()
	return len(r.eps)
}

// episodeFounded says whether the truth disagreed (a broker not answering, or lacking topics) in the 10 s before the episode began,
// or in the second after, at a date no earlier than since (zero: any date).
func episodeFounded(e *rdEpisode, samples []rdSample, since time.Time) bool {
	for _, s := range samples {
		if s.at.Before(since) {
			continue
		}
		if s.at.After(e.start.Add(-10*time.Second)) && s.at.Before(e.start.Add(time.Second)) && (s.anyParts > 0 || s.agedParts > 0 || s.up < rdBrokers) {
			return true
		}
	}
	return false
}

// foundedLocked is episodeFounded for the samples of the run; the caller holds r.mu.
func (r *rdBench) foundedLocked(e *rdEpisode, since time.Time) bool {
	return episodeFounded(e, r.samples, since)
}

// founded is foundedLocked for a caller that does not hold r.mu.
func (r *rdBench) founded(e *rdEpisode, since time.Time) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.foundedLocked(e, since)
}

// newEpisodes counts the episodes after the first `from`, and those of them that a disagreement of the brokers founds, looked for
// from `since` on: a disagreement before the gesture does not excuse what is told after it.
func (r *rdBench) newEpisodes(from int, since time.Time) (told, founded int) {
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, e := range r.eps[from:] {
		told++
		if r.foundedLocked(e, since) {
			founded++
		}
	}
	return told, founded
}

// leaderFlaps counts the changes of leader of the journal, from `since` on, that the next change of the same partition undoes:
// a broker that lags says its partitions have another leader, then the one they had.
func (r *rdBench) leaderFlaps(since time.Time) int {
	status, b, err := r.call("GET", "/api/v1/clusters/"+rdCluster+"/events?limit=1000&types=leader_changed", nil)
	if err != nil || status != 200 {
		r.t.Logf("the events of the leaders are not read: %d %v", status, err)
		return 0
	}
	var out struct {
		Items []offsEvent `json:"items"`
	}
	if json.Unmarshal(b, &out) != nil {
		return 0
	}
	return leaderFlapsOf(out.Items, since.UnixMilli())
}

// leaderFlapsOf is the count of leaderFlaps on the events (any order) at or after sinceMs.
func leaderFlapsOf(events []offsEvent, sinceMs int64) int {
	byPartition := map[string][]offsEvent{}
	for _, e := range events {
		if e.TsHi >= sinceMs {
			byPartition[e.Subject] = append(byPartition[e.Subject], e)
		}
	}
	flaps := 0
	for _, list := range byPartition {
		sort.SliceStable(list, func(i, j int) bool {
			return list[i].TsHi < list[j].TsHi || list[i].TsHi == list[j].TsHi && list[i].ID < list[j].ID
		})
		for i := 1; i < len(list); i++ {
			if list[i].num("from") == list[i-1].num("to") && list[i].num("to") == list[i-1].num("from") {
				flaps++
			}
		}
	}
	return flaps
}

// report gives the facts of the run, and fails it on a plan computed on a partial reading, or on none seen.
func (r *rdBench) report() {
	t := r.t
	r.mu.Lock()
	defer r.mu.Unlock()
	var total rdCounts
	phases := make([]string, 0, len(r.counts))
	for p := range r.counts {
		phases = append(phases, p)
	}
	slices.Sort(phases)
	for _, p := range phases {
		c := r.counts[p]
		if c.cycles == 0 {
			continue
		}
		t.Logf("fact: %s phase %-14s %3d cycles, %3d with a partial reading in the truth (%d of them judgeable: lacking topics known for %s; up to %d partitions of %d topics lacking at a broker); previews: drain %d granted %d refused, rebalance %d granted %d refused, clean %d granted %d refused %d other; violations %d",
			r.ver, p, c.cycles, c.partial, c.partialAged, rdSettle, c.maxLackParts, c.maxLackTopics, c.drainGranted, c.drainRefused, c.rebalGranted, c.rebalRefused, c.cleanGranted, c.cleanRefused, c.cleanOther, c.violations)
		if p == "stable" || p == "churn" {
			continue
		}
		total.cycles += c.cycles
		total.partial += c.partial
		total.partialAged += c.partialAged
		total.granted += c.granted
		total.refused += c.refused
		total.other += c.other
		total.violations += c.violations
		total.maxLackParts = max(total.maxLackParts, c.maxLackParts)
	}
	// The truth by the sampler, phase by phase.
	type sp struct{ n, down, any, aged, maxAny, maxAged int }
	bySample := map[string]*sp{}
	for _, s := range r.samples {
		x := bySample[s.phase]
		if x == nil {
			x = &sp{}
			bySample[s.phase] = x
		}
		x.n++
		if s.up < rdBrokers {
			x.down++
		}
		if s.anyParts > 0 {
			x.any++
		}
		if s.agedParts > 0 {
			x.aged++
		}
		x.maxAny, x.maxAged = max(x.maxAny, s.anyParts), max(x.maxAged, s.agedParts)
	}
	for _, p := range slices.Sorted(maps.Keys(bySample)) {
		x := bySample[p]
		t.Logf("fact: %s truth samples of phase %-14s %5d (every 100 ms): %d with a broker not answering, %d with a broker lacking topics (up to %d partitions), %d lacking topics known for %s (up to %d partitions)",
			r.ver, p, x.n, x.down, x.any, x.maxAny, x.aged, rdSettle, x.maxAged)
	}
	// The truth by the sampler: how long it saw a partial reading.
	var sampled, sampledAny int
	var firstAt, lastAt time.Time
	for i, s := range r.samples {
		if s.agedParts > 0 {
			sampled++
			if firstAt.IsZero() {
				firstAt = s.at
			}
			lastAt = s.at
		}
		if s.anyParts > 0 {
			sampledAny++
		}
		_ = i
	}
	// What Koncierge said, episode by episode, and what the truth said before.
	say := map[string]int{}
	var told time.Duration
	var unfounded []string
	for _, e := range r.eps {
		d := e.lastSeen.Sub(e.start)
		told += d
		say[e.phase]++
		founded := r.foundedLocked(e, time.Time{})
		b := "none"
		if e.broker != nil {
			b = strconv.Itoa(int(*e.broker))
		}
		t.Logf("episode (%s): %s, %s long, lacking up to %d partitions of %d topics, other broker %s, truth disagreed in the 10 s before: %v",
			e.phase, e.start.Format("15:04:05.000"), d.Round(10*time.Millisecond), e.parts, e.topics, b, founded)
		if !founded {
			unfounded = append(unfounded, e.phase)
		}
	}
	r.fact("the truth saw a partial reading (a broker lacking topics that another knows) in %d cycles of the %d played in the lag phases; JUDGEABLE cycles (a broker lacking topics that the others had known for %s, the only ones where a plan on a partial reading can be told a violation): %d; in samples, %d of %d lacked topics, %d topics known for %s", total.partial, total.cycles, rdSettle, total.partialAged, sampledAny, len(r.samples), sampled, rdSettle)
	if sampled > 0 {
		r.fact("the partial readings of the truth lasted from %s to %s (largest lack at a broker: %d partitions)", firstAt.Format("15:04:05.000"), lastAt.Format("15:04:05.000"), total.maxLackParts)
		// The windows: stretches of samples, a second apart at most, where a broker lacks topics that the others had known.
		var wins []string
		var start, last time.Time
		for _, s := range r.samples {
			if s.anyParts == 0 {
				continue
			}
			if !start.IsZero() && s.at.Sub(last) > time.Second {
				wins = append(wins, last.Sub(start).Round(10*time.Millisecond).String())
				start = time.Time{}
			}
			if start.IsZero() {
				start = s.at
			}
			last = s.at
		}
		if !start.IsZero() {
			wins = append(wins, last.Sub(start).Round(10*time.Millisecond).String())
		}
		r.fact("the partial readings of the truth (any topic lacking, in the lag and the deletion phases) came in %d windows, as long as (a window is at least one sample, 100 ms apart): %v", len(wins), wins)
	}
	r.fact("Koncierge said the reading incomplete %d times (%v), %s in all; unfounded (no disagreement of the brokers seen in the 10 s before): %d %v", len(r.eps), say, told.Round(10*time.Millisecond), len(unfounded), unfounded)
	r.fact("previews in the lag phases: refused %d (reading_incomplete), granted %d, other %d; plans computed on a partial reading: %d", total.refused, total.granted, total.other, total.violations)
	hard := 0
	for _, l := range r.lines {
		if strings.Contains(l, "too: true") {
			hard++
		}
		t.Error(l)
	}
	if len(r.lines) > 0 {
		r.fact("of the %d plans computed on a partial reading, %d were short of the bound of the topics known for 20 s as well (a collector that reads every 2 s cannot have missed those)", len(r.lines), hard)
	}
	if total.partial == 0 {
		t.Errorf("no partial reading seen by the truth in %d cycles of the lag phases (%d samples with a broker lacking topics): the run proves nothing", total.cycles, sampledAny)
	}
	if len(r.eps) > 0 && len(unfounded) > 0 {
		t.Logf("note: %d episodes were told while no broker was seen to disagree in the 10 s before", len(unfounded))
	}
	t.Logf("polls of the problems: %d; duration of the test: all phases above", r.polls)
}

// An episode is founded only by a disagreement of the brokers close before it: one before the deletion does not excuse an episode told
// after it, one during does, and none at all founds nothing. This test needs no bench.
func TestAnEpisodeIsFoundedOnlyByADisagreement(t *testing.T) {
	deleting := time.Date(2026, 12, 31, 12, 0, 30, 0, time.UTC)
	agree := func(at time.Time) rdSample { return rdSample{at: at, up: rdBrokers} }
	lack := func(at time.Time) rdSample { return rdSample{at: at, up: rdBrokers, anyParts: 3, anyTopics: 1} }
	told := func(at time.Time) *rdEpisode { return &rdEpisode{start: at, lastSeen: at.Add(5 * time.Second)} }

	// Before the deletion: a broker lacked topics at :25, then they agreed; the episode begins at :32, 2 s into the deletion.
	before := []rdSample{lack(deleting.Add(-5 * time.Second)), agree(deleting.Add(time.Second)), agree(deleting.Add(2 * time.Second))}
	e := told(deleting.Add(2 * time.Second))
	if !episodeFounded(e, before, time.Time{}) {
		t.Error("with no bound, a disagreement 7 s before founds the episode")
	}
	if episodeFounded(e, before, deleting) {
		t.Error("a disagreement before the deletion excused an episode told after it")
	}
	// During the deletion: a broker lacks the topics at :31, the episode begins at :32.
	during := []rdSample{agree(deleting.Add(-time.Second)), lack(deleting.Add(time.Second)), agree(deleting.Add(3 * time.Second))}
	if !episodeFounded(e, during, deleting) {
		t.Error("a disagreement during the deletion does not found the episode")
	}
	// A broker not answering is a disagreement too.
	down := []rdSample{{at: deleting.Add(time.Second), up: rdBrokers - 1}}
	if !episodeFounded(e, down, deleting) {
		t.Error("a broker that does not answer does not found the episode")
	}
	// Never: the brokers agreed all along.
	never := []rdSample{agree(deleting.Add(-time.Second)), agree(deleting.Add(time.Second)), agree(deleting.Add(2 * time.Second))}
	if episodeFounded(e, never, time.Time{}) {
		t.Error("an episode told while the brokers agreed was founded")
	}
	// A disagreement later than the second after the start does not found it either.
	if episodeFounded(e, []rdSample{lack(deleting.Add(4 * time.Second))}, time.Time{}) {
		t.Error("a disagreement after the episode began founded it")
	}
}

// A change of leader that the next change of the partition undoes is a flap; a change that goes on is not.
func TestAReversedLeaderChangeIsAFlap(t *testing.T) {
	ev := func(id int64, at int64, subject string, from, to float64) offsEvent {
		return offsEvent{ID: id, TsHi: at, Type: "leader_changed", Subject: subject, Details: map[string]any{"from": from, "to": to}}
	}
	events := []offsEvent{ev(2, 20, "a/0", 2, 1), ev(1, 10, "a/0", 1, 2), ev(3, 30, "b/0", 1, 2), ev(4, 40, "b/0", 2, 3), ev(5, 5, "c/0", 1, 2), ev(6, 6, "c/0", 2, 1)}
	if got := leaderFlapsOf(events, 0); got != 2 {
		t.Errorf("flaps %d, want 2", got)
	}
	if got := leaderFlapsOf(events, 10); got != 1 {
		t.Errorf("flaps since 10: %d, want 1", got)
	}
}
