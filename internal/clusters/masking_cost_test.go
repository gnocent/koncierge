package clusters

import (
	"context"
	"encoding/json"
	"fmt"
	"testing"
	"time"

	"koncierge/internal/config"
	"koncierge/internal/masking"
	"koncierge/internal/source"
)

// Reading 10 000 JSON messages (about a dozen fields, three of them masked) costs
// how much more with the masking than without? It goes through what a reading does
// for each message (see, hide, show, message, then the JSON of the page), and logs
// the two times: run it with -v. It fails only when the masking is absurdly slow,
// since the workstation is not a reference for time.
func TestMaskingCostOn10kMessages(t *testing.T) {
	if testing.Short() {
		t.Skip("a measure, not a check")
	}
	recs := make([]source.Record, 10000)
	for i := range recs {
		recs[i] = source.Record{Partition: 0, Offset: int64(i), Timestamp: 1763000000000 + int64(i), Key: []byte(fmt.Sprintf("k%d", i)),
			Value: []byte(fmt.Sprintf(`{"id":%d,"type":"order.created","ts":"2026-11-13T10:%02d:%02dZ",`+
				`"customer":{"name":"Jean Dupont %d","email":"jean.dupont%d@example.com","country":"FR"},`+
				`"payment":{"card":"41111111%08d","amount":%d.50,"currency":"EUR"},`+
				`"items":[{"sku":"A-%d","qty":2},{"sku":"B-%d","qty":1}],"note":"deliver before noon, ring twice"}`,
				i, i%60, i%59, i, i, i, i%500, i, i+1))}
	}
	plan := masking.New([]config.MaskRule{
		{Name: "email", Topics: []string{"orders"}, Fields: []string{"value.customer.email"}, Method: "email", Category: "pii"},
		{Name: "card", Topics: []string{"orders"}, Fields: []string{"value.payment.card"}, Method: "last-4", Category: "pii"},
		{Name: "name", Topics: []string{"orders"}, Fields: []string{"value.customer.name"}, Method: "initials", Category: "pii"},
	}).For("orders")
	mv := &maskView{plan: plan, value: true}
	c := &Cluster{}
	ctx := context.Background()

	read := func(mv *maskView) (time.Duration, int) {
		start := time.Now()
		items := make([]messageOut, 0, len(recs))
		for _, rec := range recs {
			key := mv.onKey(c.see(ctx, rec.Key, "orders-key"))
			value := mv.onValue(c.see(ctx, rec.Value, "orders-value"))
			headers, hidden := mv.headersOf(rec)
			m := message(rec, key, value, hidden)
			if len(headers) > 0 {
				m.Headers = headers
			}
			items = append(items, m)
		}
		b, err := json.Marshal(items)
		if err != nil {
			t.Fatal(err)
		}
		return time.Since(start), len(b)
	}
	read(nil) // warm up
	read(mv)
	var without, with time.Duration
	var sizeWithout, sizeWith int
	for range 5 { // the best of five, against the noise of the machine
		d, n := read(nil)
		if without == 0 || d < without {
			without, sizeWithout = d, n
		}
		d, n = read(mv)
		if with == 0 || d < with {
			with, sizeWith = d, n
		}
	}
	t.Logf("10000 messages, without masking: %v (%d bytes of JSON)", without, sizeWithout)
	t.Logf("10000 messages, 3 fields masked: %v (%d bytes of JSON), x%.1f", with, sizeWith, float64(with)/float64(without))
	if with > 30*without+time.Second {
		t.Errorf("the masking costs too much: %v against %v", with, without)
	}
}
