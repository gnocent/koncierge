package replay

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"strings"
	"testing"
	"time"

	"koncierge/internal/clock"
	"koncierge/internal/kafkaclient"
	"koncierge/internal/source"
	"koncierge/internal/store"
)

// dropping is a source whose connection is lost after after messages of a read (a broker that
// refuses the handshake from then on: the read says ErrUnreachable, where it said ErrScanIdle
// before the v17).
type dropping struct {
	*log
	after int
	lost  error
}

func (d *dropping) ScanCommitted(ctx context.Context, topic string, partition int32, from int64, fn func(source.Record) bool) error {
	return d.ScanCommittedTo(ctx, topic, partition, from, int64(len(d.records)), fn)
}

func (d *dropping) ScanCommittedTo(ctx context.Context, topic string, partition int32, from, end int64, fn func(source.Record) bool) error {
	n := 0
	for o := from; o < end; o++ {
		if d.lost != nil && n == d.after {
			return d.lost
		}
		n++
		if !fn(d.records[o]) {
			return nil
		}
	}
	return nil
}

// A replay whose connection is lost in the middle of a lot neither produces twice nor loses a
// message: the lot is not produced, the position stays where it was, the step says why, and the
// messages are read again, once, when the connection is back.
func TestAReplayThatLosesItsConnectionMidLotNeitherDuplicatesNorLoses(t *testing.T) {
	ctx := context.Background()
	clk := clock.NewManual(time.Date(2026, 11, 15, 12, 0, 0, 0, time.UTC))
	st, err := store.Open(ctx, t.TempDir(), clk)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	src := &dropping{log: &log{records: messages(10)}, after: 4,
		lost: fmt.Errorf("%w: remote error: tls: expired certificate", kafkaclient.ErrUnreachable)}
	filter := func(context.Context, string, source.Record, string, string) (bool, error) { return true, nil }
	r := New("c", src, st, filter, clk, slog.New(slog.NewTextHandler(io.Discard, nil)))
	job, err := r.Start(ctx, store.ReplayJob{Actor: "someone", Source: "in", Target: "out"}, []store.ReplayItem{{Partition: 4, From: 0, Until: 10, Messages: 10}})
	if err != nil {
		t.Fatal(err)
	}
	item := func() store.ReplayItem {
		items, err := st.ReplayItems(ctx, job, 10, 0)
		if err != nil || len(items) != 1 {
			t.Fatalf("items: %v %v", items, err)
		}
		return items[0]
	}
	for range 2 {
		if worked, err := r.Step(ctx); worked || err == nil || !errors.Is(err, kafkaclient.ErrUnreachable) || !strings.Contains(err.Error(), "expired certificate") {
			t.Fatalf("the step: %v %v", worked, err)
		}
		if got := item(); got.Next != 0 || got.DoneMessages != 0 || len(src.produced) != 0 {
			t.Fatalf("something moved: %+v, %d lots", got, len(src.produced))
		}
	}
	if j, err := st.ReplayJobByID(ctx, "c", job); err != nil || !strings.Contains(j.Reason, "cannot connect to the cluster") {
		t.Fatalf("the reason: %+v %v", j, err)
	}
	src.lost = nil // the connection is back
	if worked, err := r.Step(ctx); !worked || err != nil {
		t.Fatal(worked, err)
	}
	if got := item(); got.Next != 10 || got.DoneMessages != 10 {
		t.Fatalf("after the connection is back: %+v", got)
	}
	var sent []string
	for _, lot := range src.produced {
		for _, rec := range lot {
			sent = append(sent, string(rec.Value))
		}
	}
	if len(sent) != 10 {
		t.Fatalf("produced %v", sent)
	}
	for i, o := range sent {
		if o != fmt.Sprintf("v%d", i) {
			t.Fatalf("produced %v", sent)
		}
	}
}
