package config

import (
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"koncierge/internal/rules"
)

// Every key of alerts is a threshold that a running server changes, or waits for a restart: none is left
// unsaid, and the two lists do not overlap.
func TestEveryKeyOfAlertsIsHotOrColdOnPurpose(t *testing.T) {
	var keys []string
	typ := reflect.TypeOf(Alerts{})
	for i := range typ.NumField() {
		key, _, _ := strings.Cut(typ.Field(i).Tag.Get("yaml"), ",")
		keys = append(keys, key)
	}
	for _, k := range keys {
		if hot, cold := slices.Contains(HotAlertKeys, k), slices.Contains(ColdAlertKeys, k); hot == cold {
			t.Errorf("alerts.%s is in %s of the lists of hot and cold keys", k, map[bool]string{true: "both", false: "neither"}[hot])
		}
	}
	for _, k := range slices.Concat(HotAlertKeys, ColdAlertKeys) {
		if !slices.Contains(keys, k) {
			t.Errorf("%s is listed and is not a key of alerts", k)
		}
	}
}

func TestAlertsChangeSaysWhichKeysAreHotAndWhichWait(t *testing.T) {
	zero := 0
	base := Alerts{MinDuration: time.Minute}
	next := base
	next.MinDuration = 5 * time.Minute
	next.SaturationDays = &zero
	next.ProducerSilent = ProducerSilent{}
	next.Webhook.URL = "http://x"
	next.Exclude = []string{"no_reader"}
	hot, cold := AlertsChange(base, next)
	if !slices.Equal(hot, []string{"min_duration", "saturation_days"}) || !slices.Equal(cold, []string{"exclude", "webhook"}) {
		t.Errorf("hot %v, cold %v", hot, cold)
	}
	if hot, cold := AlertsChange(base, base); hot != nil || cold != nil {
		t.Errorf("nothing changes: %v %v", hot, cold)
	}
	// With the thresholds of next, base differs from it by its cold keys only.
	if hot, cold := AlertsChange(base.WithThresholds(next), next); hot != nil || !slices.Equal(cold, []string{"exclude", "webhook"}) {
		t.Errorf("after the thresholds: %v %v", hot, cold)
	}
}

// The rules are put in force at once: a change of them is a hot key, and the thresholds of a running server
// carry them.
func TestTheRulesOfTheAlertsAreHot(t *testing.T) {
	v := 1.0
	base := Alerts{}
	next := base
	next.Rules = []rules.Spec{{Name: "late", Metric: "group.lag_seconds", Op: ">", Value: &v}}
	if hot, cold := AlertsChange(base, next); !slices.Equal(hot, []string{"rules"}) || cold != nil {
		t.Errorf("hot %v cold %v", hot, cold)
	}
	if hot, cold := AlertsChange(base.WithThresholds(next), next); hot != nil || cold != nil {
		t.Errorf("after the thresholds: %v %v", hot, cold)
	}
}

// The rules on events are put in force at once too: a hot key, carried by the thresholds of a running server.
func TestTheRulesOnEventsAreHot(t *testing.T) {
	base := Alerts{}
	next := base
	next.Events = []EventRule{{Name: "gone", Types: []string{"broker_left"}, Except: "^3$", OffIn: []string{"development"}}}
	if hot, cold := AlertsChange(base, next); !slices.Equal(hot, []string{"events"}) || cold != nil {
		t.Errorf("hot %v cold %v", hot, cold)
	}
	if hot, cold := AlertsChange(base.WithThresholds(next), next); hot != nil || cold != nil {
		t.Errorf("after the application: %v %v", hot, cold)
	}
}
