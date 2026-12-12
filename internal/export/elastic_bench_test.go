package export

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

// BenchmarkElasticLargeFrame sends the frame of a large cluster to a node that
// takes everything: 100,000 partitions of three replicas, and 100,000 positions
// of groups, 400,000 documents which are made, encoded and compressed one request
// at a time.
func BenchmarkElasticLargeFrame(b *testing.B) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		io.Copy(io.Discard, r.Body)
		if r.Method == http.MethodGet {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		io.WriteString(w, `{"errors":false}`)
	}))
	defer srv.Close()
	f := Frame{Cluster: "big", KafkaID: "kid", At: at0, Period: time.Minute}
	for i := 0; i < 100_000; i++ {
		topic := fmt.Sprintf("topic-%03d", i/100)
		f.Partitions = append(f.Partitions, Partition{Topic: topic, ID: int32(i % 100), Leader: int32(i % 12), Replicas: []int32{int32(i % 12), int32((i + 1) % 12), int32((i + 2) % 12)},
			ISR: []int32{int32(i % 12), int32((i + 1) % 12)}, Bytes: 3000, ReplicaBytes: []int64{1000, 1000, 1000}, Newest: int64(i) * 10, Oldest: 0, Rate: 1.5})
		f.Positions = append(f.Positions, Position{Group: fmt.Sprintf("group-%02d", i%50), Topic: topic, Partition: int32(i % 100), Committed: int64(i) * 9, Lag: int64(i)})
	}
	e := esSink(b, esConfig(srv.URL))
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if err := e.SendMetrics(context.Background(), []Frame{f}); err != nil {
			b.Fatal(err)
		}
	}
	b.ReportMetric(float64(e.Stats().Sent)/float64(b.N), "docs/op")
}
