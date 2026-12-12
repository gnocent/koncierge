package clusters

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"runtime"
	"runtime/debug"
	"strings"
	"testing"
	"time"

	"koncierge/internal/source"
)

// bigRecords are n records of the partition 2 of orders, each with a value of size bytes of text.
func bigRecords(n, size int) []source.Record {
	value := []byte(`{"pad":"` + strings.Repeat("x", size-10) + `"}`)
	recs := make([]source.Record, n)
	for i := range recs {
		recs[i] = source.Record{Partition: 2, Offset: int64(i), Timestamp: 1000 + int64(i), Key: []byte("k"), Value: value}
	}
	return recs
}

const ordersMessages = "/api/v1/clusters/demo/topics/orders/messages?partition=2"

// The page of a reading is 100 messages when nothing is asked, and up to 1,000.
func TestMessagesPageSizes(t *testing.T) {
	r := newRig(t)
	r.run(2)
	r.c.src = &batchSource{Source: r.c.src, recs: bigRecords(1200, 100), waitAt: -1}
	var p pageOut
	if status := r.get(ordersMessages, &p); status != 200 || len(p.Items) != 100 || p.Stopped != "limit" {
		t.Errorf("by default: %d, %d messages, %s", status, len(p.Items), p.Stopped)
	}
	for _, n := range []int{500, 1000} {
		var p pageOut
		if status := r.get(fmt.Sprintf("%s&limit=%d", ordersMessages, n), &p); status != 200 || len(p.Items) != n || p.Stopped != "limit" {
			t.Errorf("limit %d: %d, %d messages, %s", n, status, len(p.Items), p.Stopped)
		}
	}
	if status := r.get(ordersMessages+"&limit=1001", nil); status != 400 {
		t.Errorf("limit 1001: %d, want 400", status)
	}
}

// A page weighs 8 MiB at most, counted on what Kafka gave: 1 MiB messages stop it after seven
// of them, and the reading says it was the bytes. The message that would cross is not decoded,
// and the next page begins with it.
func TestMessagesCeilingInBytes(t *testing.T) {
	r := newRig(t)
	r.run(2)
	r.c.src = &batchSource{Source: r.c.src, recs: bigRecords(20, 1<<20), waitAt: -1}
	var p pageOut
	if status := r.get(ordersMessages+"&limit=1000", &p); status != 200 {
		t.Fatalf("%d", status)
	}
	if len(p.Items) != 7 || p.Stopped != "bytes" || p.Next != 7 || p.Scanned != 7 {
		t.Errorf("%d messages, stopped %s, next %d, scanned %d: want 7, bytes, 7, 7", len(p.Items), p.Stopped, p.Next, p.Scanned)
	}
	var more pageOut
	if status := r.get(fmt.Sprintf("%s&limit=1000&offset=%d", ordersMessages, p.Next), &more); status != 200 || len(more.Items) != 7 || more.Items[0].Offset != 7 {
		t.Errorf("next page: %d, %d messages", status, len(more.Items))
	}
}

// A message that is alone above the ceiling is given: a page that gave nothing would never go on.
func TestMessagesCeilingGivesAFirstMessageThatIsAboveIt(t *testing.T) {
	r := newRig(t)
	r.run(2)
	r.c.src = &batchSource{Source: r.c.src, recs: bigRecords(3, 9<<20), waitAt: -1}
	var p pageOut
	if status := r.get(ordersMessages, &p); status != 200 || len(p.Items) != 1 || p.Stopped != "bytes" || p.Next != 1 {
		t.Errorf("%d: %d messages, stopped %s, next %d", status, len(p.Items), p.Stopped, p.Next)
	}
}

// The ceiling counts the messages kept, not those that a filter leaves out: a search goes
// through big messages that do not match and stops on the bytes of those it keeps.
func TestMessagesCeilingCountsWhatIsKept(t *testing.T) {
	r := newRig(t)
	r.run(2)
	recs := bigRecords(30, 1<<20)
	for i := range recs {
		if i%10 != 0 { // three messages of ten hold the word, the others are left out
			recs[i].Value = bytes.Replace(recs[i].Value, []byte(`"x`), []byte(`"y`), 1)
		} else {
			recs[i].Value = bytes.Replace(recs[i].Value, []byte(`"x`), []byte(`"needle`), 1)
		}
	}
	r.c.src = &batchSource{Source: r.c.src, recs: recs, waitAt: -1}
	var p pageOut
	if status := r.get(ordersMessages+"&value=needle", &p); status != 200 || len(p.Items) != 3 || p.Stopped != "end" || p.Scanned != 30 {
		t.Errorf("%d: %d messages, stopped %s, scanned %d", status, len(p.Items), p.Stopped, p.Scanned)
	}
}

// The export chains pages up to its own bounds (10,000 messages, 50 MiB of answer): the
// ceiling of a reading is not its.
func TestExportIsNotCutByTheCeilingOfAReading(t *testing.T) {
	r := newRig(t)
	r.run(2)
	r.c.src = &batchSource{Source: r.c.src, recs: bigRecords(12, 1<<20), waitAt: -1}
	var p pageOut
	if status := r.get(ordersMessages[:strings.Index(ordersMessages, "?")]+"/export?partition=2", &p); status != 200 || len(p.Items) != 12 || p.Stopped != "end" {
		t.Errorf("%d: %d messages, stopped %s", status, len(p.Items), p.Stopped)
	}
}

// heapDuring runs f and gives the most that the heap held above what it held before, sampled every
// millisecond with the collector eager (GOGC 10) so that the garbage of a pass does not count much,
// and the bytes that f allocated in all.
func heapDuring(f func()) (peak, total uint64) {
	defer debug.SetGCPercent(debug.SetGCPercent(10))
	runtime.GC()
	var base runtime.MemStats
	runtime.ReadMemStats(&base)
	done, stop := make(chan struct{}), make(chan struct{})
	go func() {
		defer close(done)
		var m runtime.MemStats
		for {
			runtime.ReadMemStats(&m)
			peak = max(peak, m.HeapAlloc)
			select {
			case <-stop:
				return
			case <-time.After(time.Millisecond):
			}
		}
	}()
	f()
	close(stop)
	<-done
	var end runtime.MemStats
	runtime.ReadMemStats(&end)
	return max(peak, base.HeapAlloc) - base.HeapAlloc, end.TotalAlloc - base.TotalAlloc
}

// The measure behind the ceiling of 8 MiB: a page of 1,000 messages of 1 MiB, read and written as
// the answer of /messages, with the ceiling and without it. Run with KONCIERGE_LOAD=1:
//
//	KONCIERGE_LOAD=1 go test ./internal/clusters/ -run TestMessagesCeilingMemory -v -count=1
func TestMessagesCeilingMemory(t *testing.T) {
	if os.Getenv("KONCIERGE_LOAD") == "" {
		t.Skip("a measure: KONCIERGE_LOAD=1 runs it")
	}
	r := newRig(t)
	r.run(2)
	// One value of 1 MiB shared by the 1,000 records: what the test holds is not what it measures.
	r.c.src = &batchSource{Source: r.c.src, recs: bigRecords(1000, 1<<20), waitAt: -1}
	h := &handlers{}
	measure := func(ceiling int) (items int, answer int, peak, total uint64) {
		peak, total = heapDuring(func() {
			res, err := h.readPage(context.Background(), r.c, pageSpec{topic: "orders", partition: 2, limit: maxMessages, raw: true, readCeiling: ceiling})
			if err != nil {
				t.Fatal(err)
			}
			b, err := json.Marshal(messagePage{Items: res.items, Next: res.next, Scanned: res.scanned, Stopped: res.stopped})
			if err != nil {
				t.Fatal(err)
			}
			items, answer = len(res.items), len(b)
		})
		return
	}
	n, answer, peak, total := measure(maxReadBytes)
	t.Logf("1,000 messages of 1 MiB, with the ceiling of 8 MiB: %d messages, answer of %d KiB, heap peak %.1f MiB, %.1f MiB allocated", n, answer>>10, float64(peak)/(1<<20), float64(total)/(1<<20))
	nFree, answerFree, peakFree, totalFree := measure(0)
	t.Logf("1,000 messages of 1 MiB, with no ceiling: %d messages, answer of %d KiB, heap peak %.1f MiB, %.1f MiB allocated", nFree, answerFree>>10, float64(peakFree)/(1<<20), float64(totalFree)/(1<<20))
	if n != 7 || nFree != 1000 {
		t.Errorf("%d messages with the ceiling, %d without: want 7 and 1000", n, nFree)
	}
	if peak*4 > peakFree {
		t.Errorf("the ceiling holds the heap at %d bytes, %d without it", peak, peakFree)
	}
}
