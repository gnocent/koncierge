package clusters

import (
	"reflect"
	"testing"

	"koncierge/internal/diag"
)

// A rate that nothing measured is absent from the whole rows as from the short ones, and sorts after every known one.
func TestTopicsLeaveOutWhatIsNotMeasured(t *testing.T) {
	type row struct {
		Name     string   `json:"name"`
		Rate     *float64 `json:"rate"`
		Read     *float64 `json:"read"`
		NoReader *bool    `json:"no_reader"`
	}
	type list struct {
		Items []row `json:"items"`
	}
	r := newRig(t)
	r.run(1)
	get := func(query string) []row {
		var l list
		if status := r.get("/api/v1/clusters/demo/topics?limit=200&"+query, &l); status != 200 {
			t.Fatalf("%s: %d", query, status)
		}
		return l.Items
	}
	for _, key := range []string{"rate", "read"} {
		for _, desc := range []string{"false", "true"} {
			unknown := 0
			for _, it := range get("sort=" + key + "&desc=" + desc) {
				v := it.Rate
				if key == "read" {
					v = it.Read
				}
				if v == nil {
					unknown++
				} else if unknown > 0 {
					t.Fatalf("sort=%s desc=%s: %s comes after %d unknown", key, desc, it.Name, unknown)
				}
			}
			t.Logf("sort=%s: %d unknown", key, unknown)
		}
	}
	whole, short := map[string]row{}, map[string]row{}
	for _, it := range get("sort=name") {
		whole[it.Name] = it
	}
	for _, it := range get("sort=name&rows=short") {
		short[it.Name] = it
	}
	for name, w := range whole {
		s := short[name]
		if (w.Rate == nil) != (s.Rate == nil) {
			t.Errorf("%s: a rate in one kind of rows only", name)
		}
		if !reflect.DeepEqual(w.NoReader, s.NoReader) {
			t.Errorf("%s: no_reader differs in the short rows", name)
		}
	}
}

// A topic known to have no reader is read at a measured 0, and sorts with the measured; unknown readers leave `read` out.
func TestTopicsNobodyReadsAreReadAtZero(t *testing.T) {
	type row struct {
		Name     string   `json:"name"`
		Read     *float64 `json:"read"`
		NoReader *bool    `json:"no_reader"`
	}
	r := newRig(t)
	r.run(1)
	for _, form := range []string{"", "&rows=short"} {
		var l struct {
			Items []row `json:"items"`
		}
		if status := r.get("/api/v1/clusters/demo/topics?limit=200&sort=read"+form, &l); status != 200 {
			t.Fatalf("%q: %d", form, status)
		}
		nobody := 0
		for _, it := range l.Items {
			if it.NoReader == nil || !*it.NoReader {
				continue
			}
			nobody++
			if it.Read == nil || *it.Read != 0 {
				t.Errorf("%q %s: nobody reads it, read = %v, want 0", form, it.Name, it.Read)
			}
		}
		if nobody == 0 {
			t.Fatalf("%q: no topic without a reader", form)
		}
		if first := l.Items[0]; first.Read == nil || *first.Read != 0 {
			t.Errorf("%q: the sort by read starts with %s (%v), not with a measured 0", form, first.Name, first.Read)
		}
	}
}

func TestReadByNobody(t *testing.T) {
	known := topicStater{noReader: map[string]bool{}, pairs: map[string][]diag.TopicPair{"assigned": {{}}}}
	for _, c := range []struct {
		what    string
		s       topicStater
		topic   string
		readers int
		want    bool
	}{
		{"known, no reader", known, "empty", 0, true},
		{"a committed position", known, "read", 1, false},
		{"a member assigned without a position", known, "assigned", 0, false},
		{"the readers are not known", topicStater{}, "empty", 0, false},
	} {
		if got := c.s.readByNobody(c.topic, c.readers); got != c.want {
			t.Errorf("%s: %v, want %v", c.what, got, c.want)
		}
	}
}
