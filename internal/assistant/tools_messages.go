package assistant

import (
	"encoding/json"
	"fmt"
	"net/url"
	"regexp"
	"slices"
	"strconv"
)

// messageTools are the tools on the reading of messages. None of them gives the content of a message: the
// content stays on the screen, where the masking and the audit trail of Koncierge stand.
func messageTools() []*Tool {
	return []*Tool{
		{
			Name: "message_reading",
			Description: "Prepares a reading of the messages of a topic and says what it would cost, with the link of the screen where the person reads it. " +
				"It reads no message and gives no content of a message, never: it tells how many messages and bytes the reading goes through, the rate, the time it is given, " +
				"and what is not known (notes). Mode: last (the last N offsets, of a partition or of every one), date (between two dates), around (around an offset of a partition), " +
				"from_offset (from an offset of a partition), tail (what is written from now on). where is the filter in blocks, the same object as the API: " +
				"{\"and\":[{\"on\":\"key|value|field|header|message\",\"name\":\"path or header\",\"op\":\"eq|ne|contains|null|fields_contain|gt|absent|present|size_ge|schema_id|undecodable|tombstone\",\"value\":\"...\"}],\"or\":[...]} " +
				"(8 blocks in and, 4 in or at most). Kafka does not filter on the broker: a filter goes through the whole window. " +
				"key_as sets the format that the key is read in (auto, text, long, uuid, hex); with one block key eq on a key read as text, the answer gives key_partition, the partition of that key, and its reserve. " +
				"partition also takes a list such as 5,8-15: these partitions, merged by date (mode last or date). With one partition number, readers says where each consumer group stands on it: offset, unread messages, date of the message it has reached, wait_ms to read what waits, and the member (client.id) and machine that hold the partition; what is not known is left out; readers_incomplete says that some consumer groups did not answer, so that readers may be missing. unknown_partitions names the partitions whose end is not known: held leaves them out, and the cost in messages and bytes is not told. " +
				"Same rights and same refusals as the screen. The link opens the reading when it names a partition and an offset with no filter (around, from_offset); any other link fills the form, and the person clicks Lire.",
			Params: object([]string{"topic", "mode"}, map[string]any{
				"cluster":        argCluster,
				"topic":          prop("string", "Name of the topic."),
				"mode":           enum("How the reading is asked.", "last", "date", "around", "from_offset", "tail"),
				"partition":      prop("string", "A partition number, a list such as 5,8-15 (mode last or date), or all (the default). around and from_offset need one number."),
				"last":           map[string]any{"type": "integer", "description": "With last: N offsets, one of 50, 100, 500 or 1000 (100 by default): the values that the screen offers.", "enum": []int{50, 100, 500, 1000}},
				"from":           prop("string", "With date: the start, RFC 3339 with its offset, epoch milliseconds, or a duration before now such as -2h."),
				"until":          prop("string", "With date: the end (now when left out), as from."),
				"around":         prop("integer", "With around: the offset."),
				"before":         prop("integer", "With around: messages before it (10 by default)."),
				"after":          prop("integer", "With around: messages after it (40 by default)."),
				"offset":         prop("integer", "With from_offset: the first offset (the start of the log when left out)."),
				"where":          map[string]any{"type": "object", "description": "The filter in blocks, as the API takes it (see the description of the tool)."},
				"value_as":       enum("Only kafka is named, to be refused: reading the internal records of Kafka (__consumer_offsets, __transaction_state) decodes the key and the value, and nothing of it goes through MCP; the person reads it on the screen (Lire comme, Interne à Kafka).", "kafka"),
				"schema_context": prop("string", "The context of the Schema Registry whose schema identifiers the reading follows, like .paris (the default context when left out). Not a filter; the same identifier can be another schema in each context."),
				"key_as":         enum("The format that the key is read in: auto (the default), text, long (8 bytes), uuid (16 bytes) or hex. It is not a filter: the link still reads on open. With one block key eq and a key read as text, the cost gives key_partition.", "auto", "text", "long", "uuid", "hex"),
			}),
			run: messageReading,
		},
	}
}

// messageReading asks the API for the cost of a reading, with the rights of the person, and gives the link that fills the screen.
func messageReading(x *exec, a args) (any, error) {
	id, err := x.cluster(a)
	if err != nil {
		return nil, err
	}
	topic, mode := a.str("topic"), a.str("mode")
	if topic == "" {
		return nil, fmt.Errorf("topic is required")
	}
	if a.str("value_as") != "" {
		return nil, fmt.Errorf("value_as=kafka is not available through MCP: nothing of the internal records of Kafka goes through it; read them on the screen, in « Lire comme »")
	}
	q := url.Values{"mode": {mode}}
	screen := url.Values{"tab": {"messages"}}
	partition := a.str("partition")
	if partition == "" {
		partition = "all"
	}
	number, err := strconv.Atoi(partition)
	single := err == nil && number >= 0
	if partition != "all" && !single {
		if !subsetOfPartitions.MatchString(partition) {
			return nil, fmt.Errorf("partition is a number, a list such as 5,8-15, or all")
		}
		// An offset means a message on one partition, and the follow of the new messages takes one or every one.
		if mode != "last" && mode != "date" {
			return nil, fmt.Errorf("a list of partitions goes with the mode last or date; %s takes one partition number%s", mode, map[bool]string{true: " or all"}[mode == "tail"])
		}
	}
	q.Set("partition", partition)
	screen.Set("partition", partition)
	// where goes as the API takes it: the JSON of the object.
	where := ""
	if w, ok := a["where"]; ok && w != nil {
		b, err := json.Marshal(w)
		if err != nil {
			return nil, fmt.Errorf("where: %v", err)
		}
		where = string(b)
		q.Set("where", where)
		screen.Set("where", where)
	}
	if c := a.str("schema_context"); c != "" {
		q.Set("schema_context", c)
		screen.Set("schema_context", c)
	}
	if k := a.str("key_as"); k != "" {
		q.Set("key_as", k)
		screen.Set("key_as", k)
	}
	opens := single && where == "" && (mode == "around" || mode == "from_offset")
	switch mode {
	case "last":
		n := "100"
		if v, ok := a.num("last"); ok {
			// The screen offers these four only: a link with another N would fill a form that cannot show the N, and the cost told would not be the reading proposed.
			if !slices.Contains([]int{50, 100, 500, 1000}, int(v)) || v != float64(int(v)) {
				return nil, fmt.Errorf("last is 50, 100, 500 or 1000")
			}
			n = strconv.Itoa(int(v))
		}
		q.Set("last", n)
		screen.Set("last", n)
	case "date":
		from, err := x.when(a, "from")
		if err != nil {
			return nil, err
		}
		if from == 0 {
			return nil, fmt.Errorf("from is required for the mode date")
		}
		until, err := x.when(a, "until")
		if err != nil {
			return nil, err
		}
		q.Set("from", strconv.FormatInt(from, 10))
		screen.Set("from", strconv.FormatInt(from, 10))
		if until > 0 {
			q.Set("until", strconv.FormatInt(until, 10))
			screen.Set("until", strconv.FormatInt(until, 10))
		}
	case "around":
		if _, ok := a.num("around"); !ok {
			return nil, fmt.Errorf("around is required for the mode around")
		}
		for _, k := range []string{"around", "before", "after"} {
			if v, ok := a.num(k); ok {
				q.Set(k, strconv.Itoa(int(v)))
				screen.Set(k, strconv.Itoa(int(v)))
			}
		}
	case "from_offset":
		if v, ok := a.num("offset"); ok {
			q.Set("offset", strconv.Itoa(int(v)))
			screen.Set("offset", strconv.Itoa(int(v)))
		} else {
			screen.Set("offset", "0")
		}
	case "tail":
		screen.Set("tail", "1")
	default:
		return nil, fmt.Errorf("mode must be one of: last, date, around, from_offset, tail")
	}
	var est map[string]any
	if err := x.get("/clusters/"+esc(id)+"/topics/"+esc(topic)+"/messages/estimate", q, &est); err != nil {
		return nil, err
	}
	est["cluster"], est["topic"] = id, topic
	est["link"] = x.link("/c/"+esc(id)+"/t/"+esc(topic), screen)
	if _, ok := est["key_partition"]; ok {
		// The same reserve as the screen: the partition is that of the default partitioner, for the key as typed.
		est["key_partition_reserve"] = "key_partition is the partition of the key with the default partitioner of Java clients (murmur2), for the number of partitions the topic has now, the key as typed (the block ignores the case); key_partition_crc32, when it is there, is the partition for librdkafka (CRC32 of the key, to be verified) and means that the two clients do not agree; a producer with a partitioner of its own writes elsewhere"
	}
	if single {
		readers, incomplete, err := x.readersOf(id, topic, partition)
		if err != nil {
			return nil, err
		}
		est["readers"] = readers
		if incomplete {
			est["readers_incomplete"] = true
		}
	}
	est["reads_on_open"] = opens
	if opens {
		est["how"] = "the link reads when the person opens it: a partition and an offset, with no filter"
	} else {
		est["how"] = "the link fills the form of the reading and waits: the person clicks Lire"
	}
	return est, nil
}

// subsetOfPartitions is the form of a list of partitions, "5,8-15"; the API says whether the topic has them.
var subsetOfPartitions = regexp.MustCompile(`^\d+(-\d+)?(,\d+(-\d+)?)*$`)

// reader is where a consumer group stands on a partition: positions and dates, never a content.
type reader struct {
	Group  string `json:"group"`
	Offset int64  `json:"offset"`
	// Unread is left out when the end of the partition is not known.
	Unread *int64 `json:"unread,omitempty"`
	// Date is that of the message the group has reached, when something waits and it can be dated.
	Date   string `json:"date,omitempty"`
	WaitMs *int64 `json:"wait_ms,omitempty"`
	Member string `json:"member,omitempty"`
	Host   string `json:"host,omitempty"`
}

// readersOf reads from the log of a partition where every group stands on it: from the collection, no call to the cluster.
func (x *exec) readersOf(id, topic, partition string) ([]reader, bool, error) {
	var log struct {
		OffsetsAt        int64 `json:"offsets_at"`
		GroupsIncomplete bool  `json:"groups_incomplete"`
		Partitions       []struct {
			End    *int64 `json:"end"`
			Groups []struct {
				Group  string `json:"group"`
				Offset int64  `json:"offset"`
				Lag    int64  `json:"lag"`
				Behind *int64 `json:"behind"`
				WaitMs *int64 `json:"wait_ms"`
				Member string `json:"member"`
				Host   string `json:"host"`
			} `json:"groups"`
		} `json:"partitions"`
	}
	if err := x.get("/clusters/"+esc(id)+"/topics/"+esc(topic)+"/log", url.Values{"partition": {partition}}, &log); err != nil {
		return nil, false, err
	}
	out := []reader{}
	for _, p := range log.Partitions {
		for _, g := range p.Groups {
			r := reader{Group: g.Group, Offset: g.Offset, WaitMs: g.WaitMs, Member: g.Member, Host: g.Host}
			if p.End != nil {
				r.Unread = &g.Lag
				if g.Lag > 0 && g.Behind != nil {
					r.Date = x.date(log.OffsetsAt - *g.Behind)
				}
			}
			out = append(out, r)
		}
	}
	return out, log.GroupsIncomplete, nil
}

// comparison adds to the detail of a topic what the comparison of messages keeps: forms, keys and readings. None of them reads the cluster
// or gives a value, a key, a header or a size that a rule could hide.
func (x *exec) comparison(a args, id, name string, ans map[string]any) error {
	base := "/clusters/" + esc(id) + "/topics/" + esc(name) + "/messages"
	if a.flag("forms") || a.flag("keys") {
		var all map[string]json.RawMessage
		if err := x.get(base+"/analysis", url.Values{"plain": {"1"}}, &all); err != nil {
			return err
		}
		keys, seen := all["keys"]
		delete(all, "keys")
		if a.flag("forms") {
			ans["forms"] = all
		}
		if a.flag("keys") {
			if seen {
				ans["keys"] = map[string]any{"examined": true, "counts": keys, "note": "numbers only, from the count a person made on the page of the topic: never a key; this tool never starts that reading"}
			} else {
				ans["keys"] = map[string]any{"examined": false, "note": "the keys of a window of time are counted by a person from the page of the topic; this tool never starts that reading"}
			}
		}
	}
	if a.flag("readings") {
		var page struct {
			Items []struct {
				ID     int64  `json:"id"`
				Name   string `json:"name"`
				Shared bool   `json:"shared"`
				Mine   bool   `json:"mine"`
			} `json:"items"`
		}
		if err := x.get(base+"/readings", nil, &page); err != nil {
			return err
		}
		type saved struct {
			Name   string `json:"name"`
			Shared bool   `json:"shared"`
			Link   string `json:"link"`
		}
		out := []saved{}
		for _, r := range page.Items {
			if r.Mine { // the name of another account's reading is free text
				out = append(out, saved{Name: r.Name, Shared: r.Shared, Link: x.link("/c/"+esc(id)+"/t/"+esc(name), url.Values{"tab": {"messages"}, "saved": {strconv.FormatInt(r.ID, 10)}})})
			}
		}
		ans["readings"] = out
	}
	return nil
}
