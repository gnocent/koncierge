package offsetstream

import (
	"encoding/binary"
	"slices"
	"testing"
	"time"

	"github.com/twmb/franz-go/pkg/kgo"
)

// What Kafka 4.4.0 wrote in __consumer_offsets for a classic, a consumer (KIP-848), a share and a
// streams group (testdata/groups-4.4.0.jsonl, banc-consoles/collect/record-groups4.sh) is read
// with no key counted as unknown: the records of the state of the new kinds of group are
// ignored, the commits of the groups that commit (the streams one included) are kept.
func TestWhatKafka44WroteForEveryKindOfGroupHasNoUnknownKey(t *testing.T) {
	r := readRecorded(t, "testdata/groups-4.4.0.jsonl")
	families := map[string][]int16{
		"consumer protocol": {3, 5, 6, 7, 8},
		"share":             {10, 11, 12, 13, 14, 15},
		"streams":           {17, 19, 20, 21, 22, 23},
	}
	seen := map[int16]bool{}
	for _, rec := range r.records {
		seen[int16(binary.BigEndian.Uint16(rec.Key))] = true
	}
	for name, keys := range families {
		for _, k := range keys {
			if !seen[k] {
				t.Errorf("the recording has no key %d of the %s groups: record it again", k, name)
			}
		}
	}
	st := r.play()
	s := st.status(r.last)
	if len(s.UnknownKeys) != 0 || len(s.UnknownCommitValues) != 0 || len(s.UnknownGroupValues) != 0 {
		t.Errorf("unknown versions: %+v", s)
	}
	if s.Records != uint64(len(r.records)) {
		t.Errorf("%d records read of %d", s.Records, len(r.records))
	}
	for _, g := range []string{"kc-offsets-g1", "kc-offsets-g848", "streams-wordcount"} {
		if got := commitsOf(t, st, g); len(got) == 0 {
			t.Errorf("no commit of %s", g)
		}
	}
}

// Every id of the CoordinatorRecordType of Kafka 4.4.0 that tells nothing of an offset or of a
// classic group is ignored; 9 and 18 (not in that type) and the ids beyond 23 are counted.
func TestIgnoredKeysAreTheTypesOfKafka44(t *testing.T) {
	var ignored []int16
	for v := int16(-2); v < 40; v++ {
		if ignoredKey(v) {
			ignored = append(ignored, v)
		}
	}
	want := []int16{3, 4, 5, 6, 7, 8, 10, 11, 12, 13, 14, 15, 16, 17, 19, 20, 21, 22, 23}
	if !slices.Equal(ignored, want) {
		t.Errorf("ignored: %v, want %v", ignored, want)
	}
	st, _ := newTestState()
	st.feed(time.Now(),
		&kgo.Record{Key: []byte{0, 9, 0, 1, 'g'}, Value: []byte{0, 0}},
		&kgo.Record{Key: []byte{0, 18, 0, 1, 'g'}, Value: []byte{0, 0}},
		&kgo.Record{Key: []byte{0, 24, 0, 1, 'g'}, Value: []byte{0, 0}},
		&kgo.Record{Key: []byte{0, 17, 0, 1, 'g'}, Value: []byte{0, 0}},
	)
	s := st.status(time.Now())
	if len(s.UnknownKeys) != 3 || s.UnknownKeys[9] != 1 || s.UnknownKeys[18] != 1 || s.UnknownKeys[24] != 1 || s.Records != 4 {
		t.Errorf("status: %+v", s)
	}
}
