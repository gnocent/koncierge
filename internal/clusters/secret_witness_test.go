package clusters

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/twmb/franz-go/pkg/kfake"
	"github.com/twmb/franz-go/pkg/kmsg"

	"koncierge/internal/diag"
	"koncierge/internal/export"
	"koncierge/internal/operations"
	"koncierge/internal/sim"
)

// Witness secrets and paths of key stores set on a broker, then changed: their texts are looked for in everything kept and
// served. A secret is nowhere; a path is only on the screen of the configuration.
func TestNoSecretLeaves(t *testing.T) {
	fc, err := kfake.NewCluster(kfake.NumBrokers(1), kfake.SeedTopics(1, "t"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(fc.Close)
	var round atomic.Int32
	fc.ControlKey(int16(kmsg.DescribeConfigs), func(req kmsg.Request) (kmsg.Response, error, bool) {
		fc.KeepControl()
		r := req.(*kmsg.DescribeConfigsRequest)
		if len(r.Resources) == 0 || r.Resources[0].ResourceType != kmsg.ConfigResourceTypeBroker {
			return nil, nil, false
		}
		resp := r.ResponseKind().(*kmsg.DescribeConfigsResponse)
		n := strconv.Itoa(int(round.Load()))
		for _, res := range r.Resources {
			out := kmsg.NewDescribeConfigsResponseResource()
			out.ResourceType, out.ResourceName = res.ResourceType, res.ResourceName
			add := func(name, value string, sensitive bool) {
				e := kmsg.NewDescribeConfigsResponseResourceConfig()
				e.Name, e.Value, e.IsSensitive, e.Source = name, &value, sensitive, kmsg.ConfigSourceStaticBrokerConfig
				sy := kmsg.NewDescribeConfigsResponseResourceConfigConfigSynonym()
				sy.Name, sy.Value, sy.Source = name, &value, e.Source
				e.ConfigSynonyms = append(e.ConfigSynonyms, sy)
				sy.Source = kmsg.ConfigSourceDefaultConfig // two origins, so that the chain is kept
				e.ConfigSynonyms = append(e.ConfigSynonyms, sy)
				out.Configs = append(out.Configs, e)
			}
			add("ssl.keystore.password", "witness-secret-"+n, true)
			add("super.users", "witness-secret-users-"+n, true) // a key that the history keeps when it is not sensitive
			add("ssl.keystore.location", "/witness-path-"+n+".jks", false)
			add("listener.name.ext.ssl.truststore.location", "/witness-path-ext-"+n+".jks", false)
			add("num.io.threads", n, false) // a change that the history does tell
			resp.Resources = append(resp.Resources, out)
		}
		return resp, nil, true
	})
	r := rigWith(t, fmt.Sprintf("clusters:\n  - id: demo\n    name: Demo\n    bootstrap: [%s]\n", fc.ListenAddrs()[0]))
	r.run(4)
	round.Store(1)
	r.clk.Advance(time.Hour)
	r.run(4)

	held := fmt.Sprintf("%+v", r.c.coll.Latest().Topology.Broker(0).Settings)
	if strings.Contains(held, "witness-secret") || !strings.Contains(held, "DEFAULT_CONFIG") {
		t.Errorf("the settings held in memory have the chains and no secret: %s", held)
	}
	outputs := keptAndServed(t, r, "/brokers/0")
	if !bytes.Contains(outputs["/brokers/0/settings"], []byte(`"synonyms"`)) {
		t.Errorf("the settings tell the chains: %s", outputs["/brokers/0/settings"])
	}
	if !bytes.Contains(outputs["/events"], []byte("num.io.threads")) {
		t.Fatalf("the change was not told, nothing is proved: %s", outputs["/events"])
	}
	noWitness(t, outputs, "/brokers/0/settings")
	if !bytes.Contains(outputs["/brokers/0/settings"], []byte("witness-path-1.jks")) {
		t.Errorf("the settings show the path: %s", outputs["/brokers/0/settings"])
	}
}

// The same with the witnesses of the simulator, whose reading holds every setting.
func TestNoSecretLeavesTheSimulator(t *testing.T) {
	r := newRig(t)
	r.run(4)
	r.c.coll.CollectReleases(r.ctx) // the defaults are those of a release known
	for key, v := range map[string]string{
		"ssl.keystore.password": sim.SimSecret + "-changed",
		"ssl.keystore.location": "/etc/kafka/witness-path/changed.jks",
		"num.io.threads":        "12",
	} {
		if err := r.sim.SetBrokerConfig(1, key, v); err != nil {
			t.Fatal(err)
		}
	}
	r.clk.Advance(time.Hour)
	r.run(4)
	outputs := keptAndServed(t, r, "/brokers/1")
	if !bytes.Contains(outputs["/events"], []byte("num.io.threads")) {
		t.Fatalf("the change was not told, nothing is proved: %s", outputs["/events"])
	}
	noWitness(t, outputs, "/brokers/1/settings")
	if !bytes.Contains(outputs["/brokers/1/settings"], []byte("witness-path/changed.jks")) {
		t.Errorf("the settings show the path: %s", outputs["/brokers/1/settings"])
	}
	held := fmt.Sprintf("%+v", r.c.coll.Latest().Topology.Broker(1).Settings)
	if strings.Contains(held, "witness-secret") || !strings.Contains(held, "witness-path/changed.jks") {
		t.Errorf("the settings held in memory have the path and no secret: %s", held)
	}
	var defaults []byte
	for _, b := range r.c.coll.Latest().Topology.Brokers {
		j, err := json.Marshal(b.Defaults)
		if err != nil || len(b.Defaults) == 0 {
			t.Fatalf("broker %d: no defaults: %v", b.ID, err)
		}
		defaults = append(defaults, j...)
	}
	if bytes.Contains(defaults, []byte("witness-")) {
		t.Error("a secret or a path among the defaults")
	}
}

// keptAndServed is everything that leaves the first reading: the answers, the events, the audit, the export, the photo of an
// operation, the memory as it is served, and every file written, the database of the application included.
func keptAndServed(t *testing.T, r *rig, broker string) map[string][]byte {
	t.Helper()
	outputs := map[string][]byte{}
	for _, p := range []string{"/events", broker, "/brokers/config-gaps", broker + "/settings"} {
		st, b := r.rawGet("/api/v1/clusters/demo" + p)
		if st != 200 {
			t.Fatalf("GET %s: %d %s", p, st, b)
		}
		outputs[p] = b
	}
	// The route that tries a name reads the settings too: it is given a name, and says nothing of a secret or a path.
	if st, b := r.post("/api/v1/clusters/demo/security/certificate", map[string]string{"name": "CN=orders,OU=Shop,O=Example"}); st != 200 {
		t.Fatalf("POST certificate: %d %s", st, b)
	} else {
		outputs["/security/certificate"] = b
	}
	st, audit := r.rawGet("/api/v1/audit?limit=200")
	if st != 200 {
		t.Fatalf("GET /audit: %d %s", st, audit)
	}
	outputs["/audit"] = audit
	topo := r.c.coll.Latest().Topology
	mem, err := json.Marshal(topo)
	if err != nil {
		t.Fatal(err)
	}
	outputs["memory"] = mem
	if outputs["photo of an operation"], err = json.Marshal(operations.TakeSnapshot(diag.Input{Topology: topo}, nil)); err != nil {
		t.Fatal(err)
	}
	page, err := r.reg.EventFeed(nil).readHistory(r.ctx, "demo", export.Cursor{}, 1000)
	if err != nil {
		t.Fatal(err)
	}
	if outputs["export"], err = json.Marshal(page); err != nil {
		t.Fatal(err)
	}
	// Every temporary directory of a test is under one parent: the history and the database of the application.
	files := 0
	err = filepath.WalkDir(filepath.Dir(t.TempDir()), func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		files++
		b, err := os.ReadFile(path)
		outputs["file "+path] = b
		return err
	})
	if err != nil || files < 2 {
		t.Fatalf("%d files read: %v", files, err)
	}
	return outputs
}

// screens are the answers that show the paths of the key stores.
func noWitness(t *testing.T, outputs map[string][]byte, screens ...string) {
	t.Helper()
	for name, b := range outputs {
		if bytes.Contains(b, []byte("witness-secret")) {
			t.Errorf("a secret in %s", name)
		}
		if !slices.Contains(screens, name) && bytes.Contains(b, []byte("witness-path")) {
			t.Errorf("a path in %s", name)
		}
	}
}
