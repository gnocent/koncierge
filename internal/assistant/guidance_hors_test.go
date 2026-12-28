package assistant

import (
	"context"
	"encoding/json"
	"net/url"
	"strings"
	"testing"
)

func TestParcAddress(t *testing.T) {
	for _, c := range []struct {
		args string
		want string // the query, or a part of the error
		fail bool
	}{
		{`{}`, "", false},
		{`{"environment":"Production","q":"pay"}`, "env=production&q=pay", false},
		{`{"sort":"sick"}`, "", false},
		{`{"sort":"activity","view":"dense"}`, "dense=1&sort=activity", false},
		{`{"view":"table","cluster":"demo"}`, "as=table&cluster=demo", false},
		{`{"environment":"prod"}`, "environment must be one of", true},
		{`{"sort":"lag"}`, "sort of the screen clusters", true},
		{`{"view":"blocks"}`, "view of the screen clusters", true},
	} {
		var a args
		if err := json.Unmarshal([]byte(c.args), &a); err != nil {
			t.Fatal(err)
		}
		q := url.Values{}
		err := parcAddress(nil, a, q) // a cluster given is not read: x is not reached
		if c.fail {
			if err == nil || !strings.Contains(err.Error(), c.want) {
				t.Errorf("%s: err %v, want %q", c.args, err, c.want)
			}
			continue
		}
		if err != nil || q.Encode() != c.want {
			t.Errorf("%s: got %q, %v, want %q", c.args, q.Encode(), err, c.want)
		}
	}
}

func TestOpenScreenClusters(t *testing.T) {
	b := newBench(t, "clusters:\n  - id: demo\n    sim: small\n")
	b.collect(4)
	for args, want := range map[string]string{
		`{"screen":"clusters","environment":"production"}`:      "/?env=production",
		`{"screen":"clusters","q":"pay","sort":"activity"}`:     "/?q=pay&sort=activity",
		`{"screen":"clusters","view":"dense"}`:                  "/?dense=1",
		`{"screen":"clusters","view":"table","cluster":"demo"}`: "/?as=table&cluster=demo",
	} {
		if out := b.run("open_screen", args); out["link"] != want {
			t.Errorf("%s: got %v, want %s", args, out["link"], want)
		}
	}
	for args, want := range map[string]string{
		`{"screen":"clusters","highlight":"map"}`: "highlight does not go with",
		`{"screen":"clusters","at":"2026-01-01"}`: "at does not go with",
		`{"screen":"clusters","as":"table"}`:      "as is a filter of the lists",
	} {
		if _, err := b.cat.Run(context.Background(), b.env(operator), "open_screen", json.RawMessage(args)); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: err %v, want %q", args, err, want)
		}
	}
}

func TestHealthAndRightsAddress(t *testing.T) {
	for _, c := range []struct {
		screen string
		args   string
		want   string // the query, or a part of the error
		fail   bool
	}{
		{"health", `{}`, "", false},
		{"health", `{"cluster":"demo"}`, "cluster=demo", false},
		{"health", `{"cluster":"demo","source":"Offsets"}`, "cluster=demo&source=offsets", false},
		{"health", `{"cluster":"demo","source":"registry"}`, "cluster=demo&source=registry", false},
		{"health", `{"cluster":"demo","source":"zookeeper"}`, "source must be one of", true},
		{"health", `{"source":"metadata"}`, "source needs a cluster", true},
		{"rights", `{}`, "", false},
		{"rights", `{"cluster":"demo"}`, "cluster=demo", false},
		{"rights", `{"cluster":"demo","as":"table","lu":"Describe.Group"}`, "as=table&cluster=demo&lu=Describe.Group", false},
		{"rights", `{"lu":"log-dirs"}`, "lu=log-dirs", false},
		{"rights", `{"lu":"Read.__consumer_offsets"}`, "lu=Read.__consumer_offsets", false},
		{"rights", `{"lu":"Read.my_schemas"}`, "lu=Read.my_schemas", false},
		{"rights", `{"lu":"Fly.Topic"}`, "lu of the screen rights", true},
		{"rights", `{"as":"list"}`, "as of the screen rights", true},
	} {
		var a args
		if err := json.Unmarshal([]byte(c.args), &a); err != nil {
			t.Fatal(err)
		}
		q := url.Values{}
		var err error
		if c.screen == "health" {
			err = healthAddress(nil, a, q) // a cluster given is not read: x is not reached
		} else {
			err = rightsViewAddress(nil, a, q)
		}
		if c.fail {
			if err == nil || !strings.Contains(err.Error(), c.want) {
				t.Errorf("%s %s: err %v, want %q", c.screen, c.args, err, c.want)
			}
			continue
		}
		if err != nil || q.Encode() != c.want {
			t.Errorf("%s %s: got %q, %v, want %q", c.screen, c.args, q.Encode(), err, c.want)
		}
	}
}

func TestSettingsAddress(t *testing.T) {
	for _, c := range []struct {
		args string
		want string // the query, or a part of the error
		fail bool
	}{
		{`{}`, "", false},
		{`{"section":"alerts"}`, "section=alerts", false},
		{`{"section":"nowhere","view":"versions"}`, "section=nowhere&view=versions", false},
		{`{"view":"Exchange"}`, "view=exchange", false},
		{`{"section":"alerts","tab":"yaml"}`, "section=alerts&tab=yaml", false},
		{`{"view":"history"}`, "view of the screen settings", true},
		{`{"tab":"form"}`, "", false}, // adapted: the form is the default tab, accepted and nothing written
		{`{"view":"sections"}`, "", false},
		{`{"view":"Sections","tab":"form","section":"alerts"}`, "section=alerts", false},
		{`{"tab":"config"}`, "tab of the screen settings", true},
		{`{"section":"clusters","edit":"demo","lu":"disk_full"}`, "edit=demo&lu=disk_full&section=clusters", false},
	} {
		var a args
		if err := json.Unmarshal([]byte(c.args), &a); err != nil {
			t.Fatal(err)
		}
		q := url.Values{}
		err := settingsAddress(a, q)
		if c.fail {
			if err == nil || !strings.Contains(err.Error(), c.want) {
				t.Errorf("%s: err %v, want %q", c.args, err, c.want)
			}
			continue
		}
		if err != nil || q.Encode() != c.want {
			t.Errorf("%s: got %q, %v, want %q", c.args, q.Encode(), err, c.want)
		}
	}
}

func TestOpenScreenSettings(t *testing.T) {
	b := newBench(t, "clusters:\n  - id: demo\n    sim: small\n")
	b.collect(4)
	for args, want := range map[string]string{
		`{"screen":"settings","section":"alerts"}`:              "/settings?section=alerts",
		`{"screen":"settings","view":"versions"}`:               "/settings?view=versions",
		`{"screen":"settings","section":"alerts","tab":"yaml"}`: "/settings?section=alerts&tab=yaml",
	} {
		if out := b.run("open_screen", args); out["link"] != want {
			t.Errorf("%s: got %v, want %s", args, out["link"], want)
		}
	}
	for args, want := range map[string]string{
		`{"screen":"settings","view":"history"}`: "view of the screen settings",
		`{"screen":"settings","tab":"config"}`:   "tab of the screen settings", // adapted: form is now accepted, config stays refused
	} {
		if _, err := b.cat.Run(context.Background(), b.env(operator), "open_screen", json.RawMessage(args)); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: err %v, want %q", args, err, want)
		}
	}
}

func TestCourriersAddress(t *testing.T) {
	for _, c := range []struct {
		args string
		want string // the query, or a part of the error
		fail bool
	}{
		{`{}`, "", false},
		{`{"tab":"draft"}`, "tab=draft", false},
		{`{"draft":12}`, "draft=12", false},
		{`{"draft":"12","tab":"Draft"}`, "draft=12&tab=draft", false},
		{`{"tab":"sent"}`, "", false},
		{`{"tab":"history"}`, "tab of the screen courriers", true},
		{`{"tab":"yaml"}`, "tab of the screen courriers", true},
		{`{"draft":"abc"}`, "draft must be a positive whole number", true},
		{`{"draft":1.5}`, "draft must be a positive whole number", true},
		{`{"draft":0}`, "draft must be a positive whole number", true},
		{`{"draft":-3}`, "draft must be a positive whole number", true},
		{`{"draft":"7abc"}`, "draft must be a positive whole number", true},
		{`{"draft":"7 8"}`, "draft must be a positive whole number", true},
		{`{"draft":"0x10"}`, "draft must be a positive whole number", true},
		{`{"draft":" 7 "}`, "draft=7", false},
		{`{"draft":12,"tab":"sent"}`, "draft does not go with the tab sent", true},
	} {
		var a args
		if err := json.Unmarshal([]byte(c.args), &a); err != nil {
			t.Fatal(err)
		}
		q := url.Values{}
		err := courriersAddress(a, q)
		if c.fail {
			if err == nil || !strings.Contains(err.Error(), c.want) {
				t.Errorf("%s: err %v, want %q", c.args, err, c.want)
			}
			continue
		}
		if err != nil || q.Encode() != c.want {
			t.Errorf("%s: got %q, %v, want %q", c.args, q.Encode(), err, c.want)
		}
	}
}

func TestOpenScreenCourriers(t *testing.T) {
	b := newBench(t, "clusters:\n  - id: demo\n    sim: small\n")
	b.collect(4)
	for args, want := range map[string]string{
		`{"screen":"courriers"}`:               "/courriers",
		`{"screen":"courriers","draft":7}`:     "/courriers?draft=7",
		`{"screen":"courriers","tab":"sent"}`:  "/courriers",
		`{"screen":"courriers","tab":"draft"}`: "/courriers?tab=draft",
	} {
		if out := b.run("open_screen", args); out["link"] != want {
			t.Errorf("%s: got %v, want %s", args, out["link"], want)
		}
	}
	for args, want := range map[string]string{
		`{"screen":"courriers","tab":"yaml"}`:           "tab of the screen courriers",
		`{"screen":"courriers","draft":"x"}`:            "draft must be a positive whole number",
		`{"screen":"courriers","draft":7,"tab":"sent"}`: "draft does not go with the tab sent",
		`{"screen":"settings","tab":"sent"}`:            "tab of the screen settings",
	} {
		if _, err := b.cat.Run(context.Background(), b.env(operator), "open_screen", json.RawMessage(args)); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: err %v, want %q", args, err, want)
		}
	}
}
