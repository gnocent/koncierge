package source

import (
	"testing"

	"github.com/twmb/franz-go/pkg/kgo"
)

// A record of the client gives its producer, the epoch of its leader, its compression and where its date comes from; a source that does
// not tell leaves Known false.
func TestRecordMetaOfAKafkaRecord(t *testing.T) {
	r := &kgo.Record{Partition: 3, Offset: 9, Key: []byte("k"), Value: []byte("v"), ProducerID: 8412, ProducerEpoch: 3, LeaderEpoch: 118,
		Attrs: kgo.NewRecordAttrs(kgo.RecordAttrsOpts{Codec: kgo.CompressionCodecType(4), TimestampType: 1})}
	got := recordOf(r).Meta
	want := RecordMeta{Known: true, ProducerID: 8412, ProducerEpoch: 3, LeaderEpoch: 118, Compression: 4, TimestampType: 1}
	if got != want {
		t.Errorf("meta %+v, want %+v", got, want)
	}
	if (Record{}).Meta.Known {
		t.Errorf("a record that no source filled says it is known")
	}
}
