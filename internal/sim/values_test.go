package sim

import (
	"encoding/json"
	"maps"
	"math"
	"slices"
	"strings"
	"testing"
	"time"
)

func TestValuesFollowTheAverageOfTheirTopic(t *testing.T) {
	at := time.Date(2026, 10, 26, 12, 0, 0, 0, time.UTC)
	for topic, avg := range map[string]int64{"payments.authorized.v1": 700, "orders.created.v1": 900, "inventory.stock-levels.v1": 300,
		"notifications.email.outbox.v1": 2048, "cdc.erp.account": 900, "web.clickstream.raw.v1": 700, "audit.user-actions.v1": 1500} {
		total, lacks := 0, 0
		for o := range int64(500) {
			r := record(topic, 0, o, at, nil, avg)
			var v map[string]any
			if err := json.Unmarshal(r.Value, &v); err != nil {
				t.Fatalf("%s %d: %v: %s", topic, o, err, r.Value)
			}
			if again := record(topic, 0, o, at, nil, avg); string(again.Value) != string(r.Value) {
				t.Fatalf("%s %d reads differently", topic, o)
			}
			if _, ok := v["risk"]; !ok && topic == "payments.authorized.v1" {
				lacks++
			}
			total += len(r.Key) + len(r.Value)
		}
		mean := float64(total) / 500
		t.Logf("%s: %.0f for %d, %d lack; %s", topic, mean, avg, lacks, record(topic, 0, 1, at, nil, avg).Value)
		if math.Abs(mean-float64(avg)) > 0.15*float64(avg) {
			t.Errorf("%s: average %.0f, announced %d", topic, mean, avg)
		}
		if topic == "payments.authorized.v1" && (lacks < 3 || lacks > 30) {
			t.Errorf("%d messages without risk", lacks)
		}
	}
	for _, topic := range []string{"par1.customers.profiles.v1", "shipments.tracking-events.v1", "metrics.business.hourly.v1", "heartbeats",
		"crm.accounts.snapshot.v1", "billing.invoices", "mm2-offset-syncs.par1.internal", "documents.scannes", "cdc"} {
		for _, avg := range []int64{1, 60, 100, 512, 1 << 20} {
			if v := record(topic, 1, 7, at, nil, avg).Value; !json.Valid(v) || len(v) > maxValue+1024 {
				t.Errorf("%s %d: %d bytes: %.200s", topic, avg, len(v), v)
			}
		}
	}
}

// The journal of the actions of the users has documents of many shapes, none of them in most of the messages.
func TestTheUserActionsHaveNoCommonShape(t *testing.T) {
	at := time.Date(2026, 10, 26, 12, 0, 0, 0, time.UTC)
	forms := map[string]int{}
	for o := range int64(500) {
		var v map[string]any
		if err := json.Unmarshal(record("audit.user-actions.v1", 0, o, at, nil, 1500).Value, &v); err != nil {
			t.Fatal(err)
		}
		forms[strings.Join(slices.Sorted(maps.Keys(v)), " ")]++
	}
	if len(forms) < 8 || len(forms) > 12 {
		t.Errorf("%d shapes: %v", len(forms), forms)
	}
	for form, n := range forms {
		if n > 100 {
			t.Errorf("%d messages of 500 are %s", n, form)
		}
	}
}

// A date written in a value is that of its message, however far the offset is.
func TestTheDatesOfAValueAreThoseOfItsMessage(t *testing.T) {
	at := time.Date(2026, 10, 26, 12, 0, 0, 0, time.UTC)
	for _, topic := range []string{"cdc.erp.account", "heartbeats"} {
		var v struct {
			Ts int64 `json:"ts_ms"`
		}
		if err := json.Unmarshal(record(topic, 0, 10_000_000, at, nil, 900).Value, &v); err != nil || v.Ts != at.UnixMilli() {
			t.Errorf("%s: %d, want %d (%v)", topic, v.Ts, at.UnixMilli(), err)
		}
	}
	dates := 0
	for o := range int64(100) {
		var v struct {
			Expires string
			Filters struct{ From string }
		}
		if err := json.Unmarshal(record("audit.user-actions.v1", 0, o, at, nil, 1500).Value, &v); err != nil {
			t.Fatal(err)
		}
		for got, want := range map[string]string{v.Expires: "2027-10-26", v.Filters.From: "2026-09-26"} {
			if got != "" {
				dates++
				if got != want {
					t.Errorf("offset %d: %s, want %s", o, got, want)
				}
			}
		}
	}
	if dates == 0 {
		t.Error("no date seen")
	}
}
