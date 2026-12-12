package clusters

import (
	"encoding/json"
	"fmt"
	"os"
	"testing"
)

// readableCase is a line of testdata/readable_cases.json: the file the web plays too (web/e2e/config-readable.spec.ts), so that the
// two readings of a value (the server's for what Kafka has, the editor's for what is typed and not sent yet) cannot drift apart.
// Web false: only the server reads that one (a list, a bool, a text, a secret).
type readableCase struct {
	Name      string    `json:"name"`
	Key       string    `json:"key"`
	Type      string    `json:"type"`
	Raw       string    `json:"raw"`
	Sensitive bool      `json:"sensitive"`
	Web       *bool     `json:"web"`
	Readable  *Readable `json:"readable"`
}

// The table of the readable forms: a value in its unit, the special values of Kafka as codes, no language.
func TestConfigReadable(t *testing.T) {
	raw, err := os.ReadFile("testdata/readable_cases.json")
	if err != nil {
		t.Fatal(err)
	}
	var cases []readableCase
	if err := json.Unmarshal(raw, &cases); err != nil || len(cases) < 40 {
		t.Fatalf("the cases: %d %v", len(cases), err)
	}
	for _, c := range cases {
		got := readableValue(c.Key, c.Type, c.Raw, c.Sensitive)
		if !sameReadable(got, c.Readable) {
			t.Errorf("%s=%q (%s) %s: got %s, want %s", c.Key, c.Raw, c.Type, c.Name, readableText(got), readableText(c.Readable))
		}
	}
}

func sameReadable(a, b *Readable) bool {
	if a == nil || b == nil {
		return a == b
	}
	if a.Kind != b.Kind || a.Code != b.Code || len(a.Items) != len(b.Items) || (a.Value == nil) != (b.Value == nil) {
		return false
	}
	for i := range a.Items {
		if a.Items[i] != b.Items[i] {
			return false
		}
	}
	return a.Value == nil || *a.Value == *b.Value
}

func readableText(r *Readable) string {
	if r == nil {
		return "nil"
	}
	v := "-"
	if r.Value != nil {
		v = fmt.Sprint(*r.Value)
	}
	return r.Kind + "/" + v + "/" + r.Code
}

// The route brings the readable form of each entry and of each link of its chain.
func TestTopicConfigRouteGivesTheReadableForms(t *testing.T) {
	r := newRig(t)
	r.run(1)
	var cfg struct {
		Items []struct {
			Key      string    `json:"key"`
			Readable *Readable `json:"readable"`
			Synonyms []struct {
				Name     string    `json:"name"`
				Readable *Readable `json:"readable"`
			} `json:"synonyms"`
		} `json:"items"`
	}
	if status := r.get("/api/v1/clusters/demo/topics/audit-log/config", &cfg); status != 200 {
		t.Fatal(status)
	}
	for _, it := range cfg.Items {
		if it.Key != "retention.ms" {
			continue
		}
		if it.Readable == nil || it.Readable.Kind != "duration" || it.Readable.Value == nil || *it.Readable.Value != 604800000 {
			t.Errorf("retention.ms: %s", readableText(it.Readable))
		}
		if len(it.Synonyms) != 2 || it.Synonyms[0].Name != "log.retention.hours" || it.Synonyms[0].Readable == nil || *it.Synonyms[0].Readable.Value != 604800000 {
			t.Errorf("the hours of the file in milliseconds: %+v", it.Synonyms)
		}
		return
	}
	t.Error("no retention.ms")
}
