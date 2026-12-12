package config

import (
	"reflect"
	"strings"
)

// The keys of alerts that a running server puts in force when they change, without a restart: the
// thresholds, which the registry and the alert engine hold as values that they can replace while they
// are read (min_duration, saturation_days, disk_target, abandoned_days, producer_silent, partitioning, future_timestamp), how the channels notify
// (notify: the base of the links, the least severity and the reminders of each channel), and the rules
// of the operators (rules: compiled and swapped under their readers, the state of those that did not change
// kept), where the shipped problems are cut (shipped), the links of the team (procedures), and the rules on events (events: the follower of each journal reads the list
// again at each pass). The others wait for a restart: certificates, exclude, and the
// channels (webhook, mail), which are connections made at the start. Every key of Alerts is in one of
// the two lists, which a test checks: a new key must be put in one of them on purpose.
var (
	HotAlertKeys  = []string{"min_duration", "saturation_days", "disk_target", "abandoned_days", "producer_silent", "partitioning", "future_timestamp", "notify", "rules", "shipped", "events", "procedures"}
	ColdAlertKeys = []string{"exclude", "certificates", "webhook", "mail"}
)

// AlertsChange compares two alerts sections and names the keys that differ, as the file writes them:
// hot are the thresholds that a running server puts in force, cold those that wait for a restart.
func AlertsChange(live, next Alerts) (hot, cold []string) {
	a, b := reflect.ValueOf(live), reflect.ValueOf(next)
	t := a.Type()
	for i := range t.NumField() {
		key, _, _ := strings.Cut(t.Field(i).Tag.Get("yaml"), ",")
		if key == "" || key == "-" || reflect.DeepEqual(a.Field(i).Interface(), b.Field(i).Interface()) {
			continue
		}
		if isKey(HotAlertKeys, key) {
			hot = append(hot, key)
		} else {
			cold = append(cold, key)
		}
	}
	return hot, cold
}

// WithThresholds gives the alerts section a with the thresholds of b: what a running server's section
// becomes once b's thresholds are in force and its other keys wait.
func (a Alerts) WithThresholds(b Alerts) Alerts {
	a.MinDuration, a.SaturationDays, a.DiskTargets, a.AbandonedDays, a.ProducerSilent, a.Partitioning, a.FutureTimestamp, a.Notify, a.Rules, a.Shipped, a.Events, a.Procedures = b.MinDuration, b.SaturationDays, b.DiskTargets, b.AbandonedDays, b.ProducerSilent, b.Partitioning, b.FutureTimestamp, b.Notify, b.Rules, b.Shipped, b.Events, b.Procedures
	return a
}
