// Command record plays a small scenario against one Schema Registry (Confluent or Karapace), then writes what its
// topic (_schemas) holds, record by record, as JSON lines, and what the REST API said along the way. A second mode
// tries the rights that reading a topic without a group takes, against a broker with ACLs.
//
// It is the second half of banc-consoles/eco/record-schemas.sh, which starts the containers. It lives in testdata so
// that no build of the module sees it.
package main

import (
	"bufio"
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"runtime"
	"strings"
	"time"

	"github.com/twmb/franz-go/pkg/kadm"
	"github.com/twmb/franz-go/pkg/kerr"
	"github.com/twmb/franz-go/pkg/kgo"
	"github.com/twmb/franz-go/pkg/kmsg"
	"github.com/twmb/franz-go/pkg/sasl/plain"
)

// Line is one record of the topic. Key and value are the text the registry wrote (JSON); a null value is a deletion.
type Line struct {
	Partition int32   `json:"p"`
	Offset    int64   `json:"o"`
	TimeMs    int64   `json:"ts"`
	Key       string  `json:"k"`
	Value     *string `json:"v"`
}

// Call is one request of the scenario and what came back.
type Call struct {
	Step     string          `json:"step"`
	Method   string          `json:"method"`
	Path     string          `json:"path"`
	Body     string          `json:"body,omitempty"`
	Status   int             `json:"status"`
	Response json.RawMessage `json:"response"`
	FromMs   int64           `json:"from_ms"` // the clock of this machine, before the request
	ToMs     int64           `json:"to_ms"`   // and after
}

var (
	registry = flag.String("registry", "", "base URL of the registry")
	topic    = flag.String("topic", "_schemas", "topic of the registry")
	boot     = flag.String("bootstrap", "127.0.0.1:29660", "broker")
	out      = flag.String("out", "", "JSON lines of the topic")
	calls    = flag.String("calls", "", "JSON file for the requests and their answers")
	rights   = flag.Bool("rights", false, "try the rights instead (SASL PLAIN, admin/admin and probe/probe)")
	rightsTo = flag.String("rights-out", "", "JSON file for the rights tried")
)

func main() {
	flag.Parse()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()
	if *rights {
		tryRights(ctx)
		return
	}
	if *registry == "" || *out == "" || *calls == "" {
		log.Fatal("-registry, -out and -calls are required")
	}
	var all []Call
	do := func(step, method, path, body string, headers ...string) Call {
		from := time.Now().UnixMilli()
		req, err := http.NewRequestWithContext(ctx, method, *registry+path, strings.NewReader(body))
		check(err)
		req.Header.Set("Content-Type", "application/vnd.schemaregistry.v1+json")
		for i := 0; i+1 < len(headers); i += 2 {
			req.Header.Set(headers[i], headers[i+1])
		}
		resp, err := http.DefaultClient.Do(req)
		check(err)
		b, _ := io.ReadAll(resp.Body)
		resp.Body.Close()
		c := Call{Step: step, Method: method, Path: path, Body: body, Status: resp.StatusCode, FromMs: from, ToMs: time.Now().UnixMilli()}
		if json.Valid(b) {
			c.Response = b
		} else {
			c.Response, _ = json.Marshal(string(b))
		}
		all = append(all, c)
		time.Sleep(1200 * time.Millisecond) // the timestamps of the records differ by more than the clock's grain
		return c
	}
	avro := func(fields ...string) string {
		s := `{"type":"record","name":"Order","namespace":"shop","fields":[` + strings.Join(fields, ",") + `]}`
		b, _ := json.Marshal(map[string]string{"schema": s})
		return string(b)
	}
	f := func(name, typ string) string { return fmt.Sprintf(`{"name":%q,"type":%s}`, name, typ) }

	waitFor(ctx)
	do("v1", "POST", "/subjects/orders-value/versions", avro(f("id", `"string"`), f("amount", `"long"`)))
	do("v2", "POST", "/subjects/orders-value/versions", avro(f("id", `"string"`), f("amount", `"long"`), `{"name":"channel","type":"string","default":"web"}`))
	do("v3", "POST", "/subjects/orders-value/versions", avro(f("id", `"string"`), f("amount", `"long"`), `{"name":"channel","type":"string","default":"web"}`, `{"name":"note","type":["null","string"],"default":null}`))
	do("other", "POST", "/subjects/payments-value/versions", avro(f("id", `"string"`)))
	do("level-subject", "PUT", "/config/orders-value", `{"compatibility":"FULL"}`)
	do("level-global", "PUT", "/config", `{"compatibility":"BACKWARD_TRANSITIVE"}`)
	do("mode-global", "PUT", "/mode", `{"mode":"READONLY"}`)
	do("mode-back", "PUT", "/mode", `{"mode":"READWRITE"}`)
	do("level-removed", "DELETE", "/config/orders-value", "")
	do("soft-v2", "DELETE", "/subjects/orders-value/versions/2", "")
	do("soft-v1", "DELETE", "/subjects/orders-value/versions/1", "")
	do("hard-v1", "DELETE", "/subjects/orders-value/versions/1?permanent=true", "")
	do("soft-subject", "DELETE", "/subjects/payments-value", "")
	do("hard-subject", "DELETE", "/subjects/payments-value?permanent=true", "")
	do("context", "POST", "/subjects/:.ctx1:orders-value/versions", avro(f("id", `"string"`)))
	do("again-v4", "POST", "/subjects/orders-value/versions", avro(f("id", `"string"`), f("amount", `"long"`), `{"name":"tag","type":"string","default":""}`))

	// what the API says of the end state, with the header that makes it render ts
	h := []string{"Confluent-Accept-Unknown-Properties", "true"}
	do("end-subjects", "GET", "/subjects?deleted=true", "")
	do("end-versions", "GET", "/subjects/orders-value/versions?deleted=true", "")
	for _, v := range []int{2, 3, 4} {
		do(fmt.Sprintf("end-version-%d", v), "GET", fmt.Sprintf("/subjects/orders-value/versions/%d?deleted=true", v), "", h...)
	}
	do("end-version-3-plain", "GET", "/subjects/orders-value/versions/3", "")
	do("end-config", "GET", "/config", "")
	do("end-mode", "GET", "/mode", "")
	do("end-subject-level", "GET", "/config/orders-value?defaultToGlobal=true", "")

	b, _ := json.MarshalIndent(all, "", "  ")
	check(os.WriteFile(*calls, append(b, '\n'), 0o644))
	dump(ctx)
}

func check(err error) {
	if err != nil {
		_, _, line, _ := runtime.Caller(1)
		log.Fatalf("line %d: %v", line, err)
	}
}

func waitFor(ctx context.Context) {
	for deadline := time.Now().Add(2 * time.Minute); time.Now().Before(deadline); time.Sleep(time.Second) {
		resp, err := http.Get(*registry + "/subjects")
		if err != nil {
			continue
		}
		resp.Body.Close()
		if resp.StatusCode != 200 {
			continue
		}
		// Karapace answers the reads before it has elected a master, and then every write fails
		if m, err := http.Get(*registry + "/master_available"); err == nil {
			var v struct {
				Available *bool `json:"master_available"`
			}
			json.NewDecoder(m.Body).Decode(&v)
			m.Body.Close()
			if m.StatusCode == 200 && v.Available != nil && !*v.Available {
				continue
			}
		}
		return
	}
	log.Fatal("the registry does not answer")
}

// dump reads the topic from its start to the end it has now.
func dump(ctx context.Context) {
	cl, err := kgo.NewClient(kgo.SeedBrokers(*boot), kgo.ClientID("kc-schemalog-dump"))
	check(err)
	defer cl.Close()
	adm := kadm.NewClient(cl)
	ends, err := adm.ListEndOffsets(ctx, *topic)
	check(err)
	parts := map[int32]kgo.Offset{}
	want := map[int32]int64{}
	ends.Each(func(o kadm.ListedOffset) {
		check(o.Err)
		parts[o.Partition] = kgo.NewOffset().AtStart()
		want[o.Partition] = o.Offset
	})
	rd, err := kgo.NewClient(kgo.SeedBrokers(*boot), kgo.ClientID("kc-schemalog-dump-read"),
		kgo.ConsumePartitions(map[string]map[int32]kgo.Offset{*topic: parts}), kgo.FetchIsolationLevel(kgo.ReadUncommitted()))
	check(err)
	defer rd.Close()
	f, err := os.Create(*out)
	check(err)
	defer f.Close()
	w := bufio.NewWriter(f)
	defer w.Flush()
	enc := json.NewEncoder(w)
	enc.SetEscapeHTML(false)
	pending := 0
	for _, e := range want {
		if e > 0 {
			pending++
		}
	}
	dctx, cancel := context.WithTimeout(ctx, 60*time.Second)
	defer cancel()
	done := map[int32]bool{}
	n := 0
	for pending > 0 {
		fetches := rd.PollFetches(dctx)
		if dctx.Err() != nil {
			log.Fatalf("dump: %d partitions not at their end", pending)
		}
		check(fetches.Err0())
		fetches.EachRecord(func(r *kgo.Record) {
			l := Line{Partition: r.Partition, Offset: r.Offset, TimeMs: r.Timestamp.UnixMilli(), Key: string(r.Key)}
			if r.Value != nil {
				v := string(r.Value)
				l.Value = &v
			}
			check(enc.Encode(l))
			n++
			if r.Offset+1 >= want[r.Partition] && !done[r.Partition] {
				done[r.Partition] = true
				pending--
			}
		})
	}
	log.Printf("%d records of %s written to %s", n, *topic, *out)
}

// Right is what one request of a user answered.
type Right struct {
	User   string `json:"user"`
	ACLs   string `json:"acls"`
	Step   string `json:"step"`
	Answer string `json:"answer"`
}

// tryRights asks, as a user with some ACLs on the topic and as one with none, what reading the topic without a
// group needs: Metadata, ListOffsets, Fetch, for a topic that exists and for one that does not.
func tryRights(ctx context.Context) {
	client := func(user string) *kgo.Client {
		cl, err := kgo.NewClient(kgo.SeedBrokers(*boot), kgo.ClientID("kc-schemalog-rights-"+user),
			kgo.SASL(plain.Auth{User: user, Pass: user}.AsMechanism()), kgo.AllowAutoTopicCreation())
		check(err)
		return cl
	}
	admin := client("admin")
	defer admin.Close()
	adm := kadm.NewClient(admin)
	var err error
	for deadline := time.Now().Add(90 * time.Second); time.Now().Before(deadline); time.Sleep(2 * time.Second) {
		var res kadm.CreateTopicResponse
		if res, err = adm.CreateTopic(ctx, 1, 1, nil, *topic); err == nil {
			err = res.Err
		}
		if err == nil {
			break
		}
	}
	check(err)
	check(admin.ProduceSync(ctx, &kgo.Record{Topic: *topic, Key: []byte("k"), Value: []byte("v")}).FirstErr())

	acl := func(op kmsg.ACLOperation) {
		r := kmsg.NewPtrCreateACLsRequest()
		c := kmsg.NewCreateACLsRequestCreation()
		c.ResourceType, c.ResourceName, c.ResourcePatternType = kmsg.ACLResourceTypeTopic, *topic, kmsg.ACLResourcePatternTypeLiteral
		c.Principal, c.Host, c.Operation, c.PermissionType = "User:probe", "*", op, kmsg.ACLPermissionTypeAllow
		r.Creations = append(r.Creations, c)
		resp, err := r.RequestWith(ctx, admin)
		check(err)
		for _, x := range resp.Results {
			check(kerr.ErrorForCode(x.ErrorCode))
		}
	}
	var all []Right
	probe := func(acls string) {
		cl := client("probe")
		defer cl.Close()
		say := func(step string, code int16) {
			text := "ok"
			if err := kerr.ErrorForCode(code); err != nil {
				text = err.Error()
			}
			all = append(all, Right{User: "probe", ACLs: acls, Step: step, Answer: text})
		}
		for _, name := range []string{*topic, "kc-schemalog-absent"} {
			md := kmsg.NewPtrMetadataRequest()
			mt := kmsg.NewMetadataRequestTopic()
			mt.Topic = kmsg.StringPtr(name)
			md.Topics = append(md.Topics, mt)
			md.AllowAutoTopicCreation = false
			mr, err := md.RequestWith(ctx, cl)
			check(err)
			for _, t := range mr.Topics {
				say("metadata "+name, t.ErrorCode)
			}
			lo := kmsg.NewPtrListOffsetsRequest()
			lt := kmsg.NewListOffsetsRequestTopic()
			lt.Topic = name
			lp := kmsg.NewListOffsetsRequestTopicPartition()
			lp.Partition, lp.Timestamp = 0, -1
			lt.Partitions = append(lt.Partitions, lp)
			lo.Topics = append(lo.Topics, lt)
			lr, err := lo.RequestWith(ctx, cl)
			if err != nil { // the client reads the metadata of the topic to shard the request, and says what it was answered
				all = append(all, Right{User: "probe", ACLs: acls, Step: "list offsets " + name, Answer: err.Error()})
				lr = kmsg.NewPtrListOffsetsResponse()
			}
			for _, t := range lr.Topics {
				for _, p := range t.Partitions {
					say("list offsets "+name, p.ErrorCode)
				}
			}
			rc, err := kgo.NewClient(kgo.SeedBrokers(*boot), kgo.ClientID("kc-schemalog-rights-fetch"),
				kgo.SASL(plain.Auth{User: "probe", Pass: "probe"}.AsMechanism()),
				kgo.ConsumePartitions(map[string]map[int32]kgo.Offset{name: {0: kgo.NewOffset().AtStart()}}))
			check(err)
			fctx, cancel := context.WithTimeout(ctx, 8*time.Second)
			fs := rc.PollFetches(fctx)
			cancel()
			rc.Close()
			text := "ok"
			if e := fs.Errors(); len(e) > 0 {
				text = e[0].Err.Error()
			} else if fs.NumRecords() == 0 {
				text = "no record"
			}
			all = append(all, Right{User: "probe", ACLs: acls, Step: "fetch " + name, Answer: text})
		}
	}
	probe("none")
	acl(kmsg.ACLOperationDescribe)
	probe("Describe")
	acl(kmsg.ACLOperationRead)
	probe("Describe, Read")
	b, _ := json.MarshalIndent(all, "", "  ")
	check(os.WriteFile(*rightsTo, append(b, '\n'), 0o644))
}
