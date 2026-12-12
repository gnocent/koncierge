package clusters

import (
	"testing"
)

// A bound of a reading can be a duration back from now (`-PT15M`, MSG-22, step 16 of the lot R0): the reading, the reading of every
// partition and the estimate take it; a bad form, a cursor with it and the routes that read other dates refuse it.
func TestMessagesRelativeBounds(t *testing.T) {
	r := newRig(t)
	r.run(2)
	const base = "/api/v1/clusters/demo/topics/orders/messages"
	const all = "/api/v1/clusters/demo/topics/hot-events/messages"
	for path, want := range map[string]int{
		base + "?partition=2&from=-PT15M":                    200,
		base + "?partition=2&from=-P1DT2H&until=-PT1M":       200,
		base + "?partition=2&from=-PT1M&until=-PT1H":         400, // until before from
		base + "?partition=2&from=-P1W":                      400,
		base + "?partition=2&from=-PT":                       400,
		base + "?partition=2&from=-15":                       400,
		all + "?from=-PT15M":                                 200,
		all + "?from=-PT1H&until=-PT5M":                      200,
		all + "?from=-PT15M&cursor=abc":                      400,
		all + "?cursor=abc&until=-PT5M":                      400,
		base + "/estimate?mode=date&partition=2&from=-PT15M": 200,
		base + "/estimate?mode=date&partition=2&from=-P1W":   400,
		"/api/v1/clusters/demo/flow?level=topics&vs=-PT5M":   400,
	} {
		if got := r.get(path, nil); got != want {
			t.Errorf("GET %s: %d, want %d", path, got, want)
		}
	}
}
