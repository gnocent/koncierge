package diag

import (
	"encoding/json"
	"testing"
)

// An open bound says only that the delay is beyond lo: the API does not serve the highest bound of the
// partitions that are closed as if it bounded the delay (T5.10). A closed one serves both, a hi of 0 too.
func TestAnOpenBehindIsServedWithoutItsHighBound(t *testing.T) {
	for _, c := range []struct {
		b    Behind
		want string
	}{
		{Behind{Lo: 5000, Hi: 9000, Open: true}, `{"lo":5000,"open":true,"age":9000}`},
		{Behind{Lo: 5000, Hi: 9000}, `{"lo":5000,"hi":9000,"age":9000}`},
		{Behind{}, `{"lo":0,"hi":0,"age":0}`},
		{Behind{Lo: 5000, Hi: 9000, Est: 7000}, `{"lo":5000,"hi":9000,"age":7000}`},
		{Behind{Lo: 5000, Hi: 9000, Open: true, Est: 7000}, `{"lo":5000,"open":true,"age":7000}`},
	} {
		out, err := json.Marshal(c.b)
		if err != nil || string(out) != c.want {
			t.Errorf("%+v: %s (%v), want %s", c.b, out, err, c.want)
		}
		out, err = json.Marshal(&c.b)
		if err != nil || string(out) != c.want {
			t.Errorf("&%+v: %s (%v), want %s", c.b, out, err, c.want)
		}
	}
}
