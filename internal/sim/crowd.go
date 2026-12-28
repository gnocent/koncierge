package sim

import (
	"fmt"
	"math"
	"time"
)

// CrowdReplay is how long before the present the preset crowd starts (sim_replay): its cases are dated from it.
const CrowdReplay = 48 * time.Hour

// The consumer groups of the preset crowd. All but CrowdPods read every table.
const (
	CrowdHealthy = "warehouse-loader"
	CrowdSlow    = "lakehouse-sink"
	CrowdRange   = "search-indexer"
	CrowdStopped = "legacy-archiver"
	CrowdPods    = "fraud-scorer"
)

// CrowdPodsTopic is the topic of 200 partitions of the preset crowd, the only one that is not the copy of a table.
const CrowdPodsTopic = "payments.events.v1"

// crowdMembers is the number of members of the groups of the preset crowd that have some.
const crowdMembers = 50

// crowdServices are the databases that the preset crowd copies, with their number of tables: 2,000 in all.
var crowdServices = []struct {
	name   string
	tables int
}{
	{"erp", 240}, {"crm", 180}, {"billing", 160}, {"orders", 150}, {"payments", 130}, {"inventory", 130},
	{"logistics", 120}, {"catalog", 110}, {"pricing", 100}, {"hr", 90}, {"support", 90}, {"loyalty", 80},
	{"marketing", 80}, {"returns", 70}, {"suppliers", 60}, {"fraud", 50}, {"stores", 40}, {"identity", 30},
	{"search", 24}, {"consent", 16}, {"gifts", 14}, {"tax", 12}, {"kiosk", 12}, {"vouchers", 12},
}

var (
	crowdNouns = []string{
		"account", "address", "agreement", "allocation", "approval", "attachment", "batch", "calendar", "carrier", "category",
		"channel", "claim", "comment", "contact", "contract", "currency", "customer", "delivery", "device", "discount",
		"document", "employee", "event", "invoice", "item", "journal", "ledger", "location", "member", "note",
		"order", "package", "payment", "plan", "price", "product", "project", "quote", "rate", "receipt",
	}
	crowdForms = []string{"", "_history", "_line", "_status", "_type", "_audit"}
)

// crowdSpec is a platform that copies the databases of a company: 2,000 topics of one or two partitions, one per table, read by groups of
// 50 members, and a topic of 200 partitions read by 50 pods. It is the size at which a line by topic, or by member, no longer fits:
//   - CrowdHealthy keeps up;
//   - one machine of ten of CrowdSlow reads too slowly since 3 hours before the end of the replay: 300 partitions late, in every database;
//   - CrowdRange is dealt its partitions by the range assignor: two members read everything, 48 nothing;
//   - CrowdStopped has no member since 6 hours before the end;
//   - one pod of CrowdPods reads too slowly since an hour before the end.
func crowdSpec() Spec {
	var topics []TopicSpec
	var names []string
	for _, sv := range crowdServices {
		for i := range sv.tables {
			// A few tables of each database take most of the changes, one in twelve takes none.
			ts := TopicSpec{
				Name:       fmt.Sprintf("cdc.%s.%s%s", sv.name, crowdNouns[i%len(crowdNouns)], crowdForms[i/len(crowdNouns)]),
				Partitions: 1 + (i+1)%2, MsgBytes: 900, Messages: 4000,
				RateMsgsPerSec: 45 / math.Pow(float64(1+(i*7)%sv.tables), 0.8),
			}
			if i%12 == 11 {
				ts.RateMsgsPerSec = 0
			}
			topics, names = append(topics, ts), append(names, ts.Name)
		}
	}
	topics = append(topics,
		TopicSpec{Name: CrowdPodsTopic, Partitions: 200, MsgBytes: 700, RateMsgsPerSec: 6000},
		TopicSpec{Name: offsetsTopic, Partitions: 50, Compact: true, Internal: true})
	return Spec{
		Seed:              31,
		Racks:             []string{"par1-a", "par1-b", "par1-c"},
		MachinesPerRack:   2,
		BrokersPerMachine: 2,
		Runs:              true,
		Swing:             0.35,
		Topics:            topics,
		Groups: []GroupSpec{
			{Name: CrowdHealthy, Topics: names, Members: crowdMembers, Hosts: 10, RackPerHost: true},
			{Name: CrowdSlow, Topics: names, Members: crowdMembers, Hosts: 10, RackPerHost: true},
			{Name: CrowdRange, Topics: names, Members: crowdMembers, Hosts: 10, RackPerHost: true, Protocol: "range", Range: true},
			{Name: CrowdStopped, Topics: names, Members: 6, Hosts: 2},
			{Name: CrowdPods, Topics: []string{CrowdPodsTopic}, Members: crowdMembers, Hosts: crowdMembers},
		},
		Script: Script{
			{CrowdReplay - 6*time.Hour, func(c *Cluster) { _ = c.SetGroupBehaviour(CrowdStopped, Stopped) }},
			{CrowdReplay - 3*time.Hour, func(c *Cluster) { _ = c.SetGroupSlowHost(CrowdSlow, 3, 0.4) }},
			{CrowdReplay - time.Hour, func(c *Cluster) { _ = c.SetGroupSlowHost(CrowdPods, 17, 0.5) }},
		},
	}
}
