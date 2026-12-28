package alerts

import (
	"fmt"
	"net/url"
	"slices"
	"strings"
)

// The alerts of one object: the Go side of web/src/lib/alertsOn.ts (parseOn, onParam and about), which the screen, the
// routes of the alerts and the assistant read alike.

// On is one object whose alerts are asked for.
type On struct{ Kind, Name string }

// OnKinds are the kinds of object whose alerts can be asked for alone.
var OnKinds = []string{"topic", "group", "broker", "host", "rack", "connector"}

// A name may hold a comma: it is written escaped, so that a comma always stands between two objects.
var onEscape = strings.NewReplacer("%", "%25", ",", "%2C")

// String writes the object as onParam does: kind:name.
func (o On) String() string { return o.Kind + ":" + onEscape.Replace(o.Name) }

// ParseOn reads kind:name, separated by commas; one that is not of this form refuses all.
func ParseOn(v string) ([]On, error) {
	var out []On
	for _, one := range strings.Split(v, ",") {
		kind, name, found := strings.Cut(one, ":")
		kind, name = strings.TrimSpace(kind), strings.TrimSpace(name)
		// A name typed by hand with a percent sign that escapes nothing is kept as it is.
		if plain, err := url.PathUnescape(name); err == nil {
			name = plain
		}
		if !found || name == "" || !slices.Contains(OnKinds, kind) {
			return nil, fmt.Errorf("must be kind:name (kinds: %s), separated by commas, a comma in a name written %%2C", strings.Join(OnKinds, ", "))
		}
		out = append(out, On{kind, name})
	}
	return out, nil
}

// The kinds of alert by what they are about (OF_BROKER, OF_GROUP and OF_TOPIC of web/src/lib/alertKinds.ts).
var (
	brokerAlerts = []string{"rack_lost", "machine_lost", "broker_lost", "broker_mute", "disk_full", "disk_imbalance", "log_dir_offline", "leaders_not_preferred"}
	groupAlerts  = []string{"stopped_with_lag", "growing_lag", "group_late", "retention_risk", "group_no_position"}
	topicAlerts  = []string{"partitions_offline", "under_min_isr", "replicas_out_of_isr", "reassignment", "exposed_broker", "exposed_machine", "exposed_rack", "no_reader", "move_paused", "replay_paused"}
)

// objectOf gives what an alert is about, by its kind, else by the object it says; empty for the cluster itself.
func objectOf(a Alerted) string {
	switch {
	case slices.Contains(brokerAlerts, a.Kind):
		return "broker"
	case slices.Contains(groupAlerts, a.Kind):
		return "group"
	case slices.Contains(topicAlerts, a.Kind):
		return "topic"
	}
	return a.ObjectKind
}

// Alerted is what an alert says of its object. Items are all the objects it names, not the first of an answer.
type Alerted struct {
	Kind, Subject, ObjectKind, ObjectName string
	Items                                 []string
}

// About says whether the alert is about the object. The names it lists are those of the objects of its kind: a disk that
// fills lists brokers by their number, which is no topic; a broker out of the ISR is its subject and lists its topics.
// A topic and a consumer group may bear the same name: an alert says nothing of the one by naming the other.
func About(a Alerted, o On) bool {
	switch of := objectOf(a); {
	case o.Kind == "topic" && of == "group", o.Kind == "group" && (of == "topic" || of == "broker"):
		return false
	}
	names := func(match func(string) bool) bool {
		return a.Subject != "" && match(a.Subject) || a.ObjectName != "" && match(a.ObjectName) || slices.ContainsFunc(a.Items, match)
	}
	ofBroker := slices.Contains(brokerAlerts, a.Kind)
	switch o.Kind {
	case "host":
		return names(func(n string) bool {
			return n == o.Name || strings.HasPrefix(n, o.Name+" ") || strings.HasPrefix(n, o.Name+":")
		})
	case "broker":
		if a.ObjectKind == "broker" {
			return a.ObjectName == o.Name || a.Subject == o.Name
		}
		lists := ofBroker || a.ObjectKind == "" || a.ObjectKind == "cluster"
		return lists && slices.Contains(a.Items, o.Name)
	}
	numbered := func(n string) bool {
		if a.ObjectKind == "broker" {
			return n == a.ObjectName || n == a.Subject
		}
		return (ofBroker || a.ObjectKind == "cluster") && n != "" && strings.Trim(n, "0123456789") == ""
	}
	return names(func(n string) bool { return n == o.Name && !numbered(n) })
}

// AboutWhich gives the objects of on that the alert is about, written as On.String does. An alert about one of the
// objects of also[o] is about o too: the machine and the rack of a broker.
func AboutWhich(a Alerted, on []On, also map[On][]On) []string {
	var out []string
	for _, o := range on {
		if About(a, o) || slices.ContainsFunc(also[o], func(x On) bool { return About(a, x) }) {
			out = append(out, o.String())
		}
	}
	return out
}
