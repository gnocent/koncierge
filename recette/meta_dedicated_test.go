//go:build bench

package recette

import (
	"errors"
	"fmt"
	"os/exec"
	"testing"
	"time"

	"github.com/twmb/franz-go/pkg/kadm"
	"github.com/twmb/franz-go/pkg/kerr"
	"github.com/twmb/franz-go/pkg/kgo"
	"github.com/twmb/franz-go/pkg/kmsg"
)

// The v15, C5: a KRaft cluster whose controller is dedicated (banc-consoles/meta/compose.dedicated.yaml:
// node 3000 votes in the quorum and is no broker; nodes 1 to 3 are brokers only). Metadata never lists
// the controller: Koncierge must not take it for a lost broker (it did: a severe broker_lost for ever),
// and a broker that stops is still lost, and it alone. The image is KC_KAFKA_IMAGE (recette/pass-meta.sh
// dedicated plays 3.9.2 and 4.4.0). The facts the run finds out are logged as "fact: ..." lines.

const (
	metadCompose = "../banc-consoles/meta/compose.dedicated.yaml"
	metadID      = "metad"
	metadTopic   = "kc-metad-t"
)

var metadPlain = []string{"127.0.0.1:18145", "127.0.0.1:18146", "127.0.0.1:18147"}

func metadDown() {
	exec.Command("docker", "compose", "-f", metadCompose, "down", "-v").Run()
}

type metadBroker struct {
	ID    int32 `json:"id"`
	Lost  bool  `json:"lost"`
	Voter bool  `json:"voter"`
}

type metadIssue struct {
	Kind     string `json:"kind"`
	Severity string `json:"severity"`
	Subject  string `json:"subject"`
}

func TestDedicatedControllerOnARealKafka(t *testing.T) {
	metadDown()
	t.Cleanup(metadDown)
	image := env("KC_KAFKA_IMAGE", "apache/kafka:4.4.0")
	up := exec.Command("docker", "compose", "-f", metadCompose, "up", "-d", "--wait", "--pull", "never")
	up.Env = append(up.Environ(), "KC_KAFKA_IMAGE="+image)
	if out, err := up.CombinedOutput(); err != nil {
		t.Fatalf("up: %v\n%s", err, out)
	}
	ver := metaVersion(image)
	fact := func(format string, args ...any) { t.Logf("fact: %s %s", ver, fmt.Sprintf(format, args...)) }

	cl, err := kgo.NewClient(kgo.SeedBrokers(metadPlain...), kgo.ClientID("recette-metad"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(cl.Close)
	adm := kadm.NewClient(cl)
	waitFor(t, "the three brokers to be registered and a topic of three replicas to be made", 3*time.Minute, func() bool {
		r, err := adm.CreateTopic(t.Context(), 3, 3, nil, metadTopic)
		return err == nil && (r.Err == nil || errors.Is(r.Err, kerr.TopicAlreadyExists))
	})
	md, err := adm.Metadata(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if len(md.Brokers) != 3 {
		t.Fatalf("Metadata lists %d brokers, wanted 3 (the controller is no broker)", len(md.Brokers))
	}
	fact("Metadata lists brokers %v, never the controller 3000", md.Brokers.NodeIDs())

	srv := offsKoncierge(t, offsCluster(metadID, metadPlain, "topology_interval: 2s, offsets_interval: 2s, config_interval: 2s", ""))
	c := srv.client()

	brokers := func() ([]metadBroker, bool) {
		var out struct {
			Brokers []metadBroker `json:"brokers"`
		}
		if c.get("/api/v1/clusters/"+metadID+"/brokers", &out) != 200 {
			return nil, false
		}
		return out.Brokers, true
	}
	issues := func() []metadIssue {
		var out struct {
			Items []metadIssue `json:"items"`
		}
		c.get("/api/v1/clusters/"+metadID+"/issues", &out)
		return out.Items
	}
	lost := func() (ids []int32) {
		for _, i := range issues() {
			if i.Kind == "broker_lost" {
				var id int32
				fmt.Sscan(i.Subject, &id)
				ids = append(ids, id)
			}
		}
		return ids
	}

	// The quorum Koncierge reads names the controller as the one voter: the test is not empty.
	var sum struct {
		Quorum struct {
			Voters []int32 `json:"voters"`
		} `json:"quorum"`
	}
	waitFor(t, "the quorum in the summary", time.Minute, func() bool {
		return c.get("/api/v1/clusters/"+metadID+"/summary", &sum) == 200 && len(sum.Quorum.Voters) > 0
	})
	if len(sum.Quorum.Voters) != 1 || sum.Quorum.Voters[0] != 3000 {
		t.Fatalf("voters of the quorum: %v, wanted [3000]", sum.Quorum.Voters)
	}
	fact("the quorum read by Koncierge has the voter %v", sum.Quorum.Voters)

	// At rest: the map holds the three brokers, none lost, and no broker_lost, over several captures.
	waitFor(t, "the map of the three brokers", 2*time.Minute, func() bool {
		l, ok := brokers()
		return ok && len(l) == 3
	})
	offsCaptures(t, c, metadID, 3, 2*time.Minute)
	l, _ := brokers()
	for _, b := range l {
		if b.Lost || b.ID >= 3000 || b.Voter {
			t.Errorf("a broker of the map: %+v", b)
		}
	}
	if got := lost(); len(got) != 0 {
		t.Errorf("broker_lost at rest: %v (issues %+v)", got, issues())
	}
	fact("at rest after 3 captures: %d brokers on the map, none lost, no broker_lost", len(l))

	// A broker stops: it is lost, and it alone.
	if out, err := exec.Command("docker", "stop", "-t", "20", "kc-metad-n3").CombinedOutput(); err != nil {
		t.Fatalf("docker stop: %v\n%s", err, out)
	}
	waitFor(t, "broker_lost of the broker 3", 2*time.Minute, func() bool {
		got := lost()
		return len(got) >= 1
	})
	offsCaptures(t, c, metadID, 2, 2*time.Minute)
	got := lost()
	if len(got) != 1 || got[0] != 3 {
		t.Errorf("broker_lost: %v, wanted [3] (issues %+v)", got, issues())
	}
	l, _ = brokers()
	for _, b := range l {
		if (b.ID == 3) != b.Lost {
			t.Errorf("map: %+v", b)
		}
	}
	fact("broker 3 stopped: broker_lost %v only (the controller 3000 is not lost)", got)
}

// The same with three dedicated controllers (banc-consoles/meta/compose.dedicated3.yaml, project kc-metad3):
// what DescribeQuorum gives for the voters that follow (the dates the rule of the silent voter reads), no
// broker_lost at rest, a follower controller stopped is broker_lost by its id within 90 s, and nothing once it
// is back. recette/pass-meta.sh dedicated3 plays it.
const metad3Compose = "../banc-consoles/meta/compose.dedicated3.yaml"

var metad3Plain = []string{"127.0.0.1:18151", "127.0.0.1:18152", "127.0.0.1:18153"}

func metad3Down() {
	exec.Command("docker", "compose", "-f", metad3Compose, "down", "-v").Run()
}

func TestDedicated3ControllersOnARealKafka(t *testing.T) {
	const cluster = "metad3"
	metad3Down()
	t.Cleanup(metad3Down)
	image := env("KC_KAFKA_IMAGE", "apache/kafka:4.4.0")
	up := exec.Command("docker", "compose", "-f", metad3Compose, "up", "-d", "--wait", "--pull", "never")
	up.Env = append(up.Environ(), "KC_KAFKA_IMAGE="+image)
	if out, err := up.CombinedOutput(); err != nil {
		t.Fatalf("up: %v\n%s", err, out)
	}
	ver := metaVersion(image)
	fact := func(format string, args ...any) { t.Logf("fact: %s %s", ver, fmt.Sprintf(format, args...)) }

	cl, err := kgo.NewClient(kgo.SeedBrokers(metad3Plain...), kgo.ClientID("recette-metad3"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(cl.Close)
	adm := kadm.NewClient(cl)
	waitFor(t, "the three brokers to be registered and a topic of three replicas to be made", 3*time.Minute, func() bool {
		r, err := adm.CreateTopic(t.Context(), 3, 3, nil, metadTopic)
		return err == nil && (r.Err == nil || errors.Is(r.Err, kerr.TopicAlreadyExists))
	})

	// What DescribeQuorum says of each voter and observer.
	type node struct {
		id            int32
		fetch, caught int64
	}
	var leader int32
	var voters []node
	quorum := func() bool {
		req := kmsg.NewPtrDescribeQuorumRequest()
		rt := kmsg.NewDescribeQuorumRequestTopic()
		rt.Topic = "__cluster_metadata"
		rp := kmsg.NewDescribeQuorumRequestTopicPartition()
		rt.Partitions = append(rt.Partitions, rp)
		req.Topics = append(req.Topics, rt)
		resp, err := req.RequestWith(t.Context(), cl)
		if err != nil || len(resp.Topics) == 0 || len(resp.Topics[0].Partitions) == 0 {
			return false
		}
		p := resp.Topics[0].Partitions[0]
		leader, voters = p.LeaderID, nil
		for _, v := range p.CurrentVoters {
			voters = append(voters, node{v.ReplicaID, v.LastFetchTimestamp, v.LastCaughtUpTimestamp})
		}
		return len(voters) == 3
	}
	waitFor(t, "the quorum of three voters", time.Minute, quorum)
	quorum()
	for _, v := range voters {
		role := "follower"
		if v.id == leader {
			role = "leader"
		}
		fact("DescribeQuorum voter %d (%s): LastFetchTimestamp %d, LastCaughtUpTimestamp %d, %d ms behind now", v.id, role, v.fetch, v.caught, time.Now().UnixMilli()-max(v.fetch, v.caught))
	}
	var follower int32
	for _, v := range voters {
		if v.id != leader {
			follower = v.id
		}
	}

	srv := offsKoncierge(t, offsCluster(cluster, metad3Plain, "topology_interval: 2s, offsets_interval: 2s, config_interval: 2s", ""))
	c := srv.client()
	lost := func() (ids []int32) {
		var out struct {
			Items []metadIssue `json:"items"`
		}
		c.get("/api/v1/clusters/"+cluster+"/issues", &out)
		for _, i := range out.Items {
			if i.Kind == "broker_lost" {
				var id int32
				fmt.Sscan(i.Subject, &id)
				ids = append(ids, id)
			}
		}
		return ids
	}
	waitFor(t, "the first capture", 2*time.Minute, func() bool { return captureAt(c, cluster) > 0 })
	offsCaptures(t, c, cluster, 4, 2*time.Minute)
	if got := lost(); len(got) != 0 {
		t.Fatalf("broker_lost at rest: %v", got)
	}
	fact("at rest after 4 captures: no broker_lost (the three controllers fetch)")

	// A follower controller stops.
	name := fmt.Sprintf("kc-metad3-c%d", follower-2999)
	stopped := time.Now()
	if out, err := exec.Command("docker", "stop", "-t", "20", name).CombinedOutput(); err != nil {
		t.Fatalf("docker stop: %v\n%s", err, out)
	}
	waitFor(t, "broker_lost of the stopped controller", 90*time.Second, func() bool { return len(lost()) > 0 })
	fact("controller %d (follower, leader %d) stopped: broker_lost %v after %.0f s", follower, leader, lost(), time.Since(stopped).Seconds())
	offsCaptures(t, c, cluster, 2, 2*time.Minute)
	if got := lost(); len(got) != 1 || got[0] != follower {
		t.Errorf("broker_lost: %v, wanted [%d]", got, follower)
	}

	// It is back: the problem falls.
	if out, err := exec.Command("docker", "start", name).CombinedOutput(); err != nil {
		t.Fatalf("docker start: %v\n%s", err, out)
	}
	started := time.Now()
	waitFor(t, "the controller back and the problem fallen", 3*time.Minute, func() bool { return len(lost()) == 0 })
	fact("controller %d restarted: no broker_lost after %.0f s", follower, time.Since(started).Seconds())
	offsCaptures(t, c, cluster, 3, 2*time.Minute)
	if got := lost(); len(got) != 0 {
		t.Errorf("broker_lost after the restart: %v", got)
	}
}
