package model

import (
	"testing"

	"koncierge/internal/config"
)

func TestFamiliesByPrefix(t *testing.T) {
	f := NewFamilies(config.Families{})
	for name, want := range map[string]string{
		"sales.orders.eu":    "sales.orders",
		"sales.orders":       "sales.orders",
		"sales-orders_eu-v2": "sales-orders",
		"orders":             "orders",
		"audit-log":          "audit-log",
		"__consumer_offsets": "__consumer_offsets",
		"_schemas.v1.x":      "_schemas.v1",
	} {
		if got := f.Topic(name); got != want {
			t.Errorf("Topic(%q) = %q, want %q", name, got, want)
		}
	}
	for name, want := range map[string]string{"clickstream-agg": "clickstream", "billing": "billing", "payments-svc-2": "payments"} {
		if got := f.Group(name); got != want {
			t.Errorf("Group(%q) = %q, want %q", name, got, want)
		}
	}
}

func TestFamiliesDepthAndRules(t *testing.T) {
	f := NewFamilies(config.Families{Depth: 1, GroupDepth: 2, Rules: []config.FamilyRule{
		{Match: `^prod\.([a-z]+)\.`, Name: "$1"},
		{Match: `^legacy-`, Name: "historique"},
	}})
	for name, want := range map[string]string{
		"prod.sales.orders": "sales",
		"legacy-events":     "historique",
		"sales.orders":      "sales",
	} {
		if got := f.Topic(name); got != want {
			t.Errorf("Topic(%q) = %q, want %q", name, got, want)
		}
	}
	if got := f.Group("a-b-c"); got != "a-b" {
		t.Errorf("Group = %q", got)
	}
}
