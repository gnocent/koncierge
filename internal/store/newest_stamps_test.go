package store

import (
	"reflect"
	"testing"
)

func TestNewestStampsReplaceForgetAndSurviveARestart(t *testing.T) {
	e := newHEnv(t)
	if got, err := e.h.NewestStamps(e.ctx); err != nil || len(got) != 0 {
		t.Fatalf("empty: %v %v", got, err)
	}
	a0 := NewestStamp{Topic: "a", Partition: 0, At: 1000, Offset: 7, End: 9, ReadAt: 2000}
	a1 := NewestStamp{Topic: "a", Partition: 1, At: -1, Offset: -1, End: 0, ReadAt: 2000}
	b0 := NewestStamp{Topic: "b", Partition: 0, At: 5, Offset: 1, End: 2, ReadAt: 2000}
	if err := e.h.PutNewestStamps(e.ctx, []NewestStamp{b0, a1, a0}, nil); err != nil {
		t.Fatal(err)
	}
	a0.At, a0.End, a0.ReadAt = 3000, 12, 4000 // replaced, not duplicated
	if err := e.h.PutNewestStamps(e.ctx, []NewestStamp{a0}, []NewestKey{{"b", 0}}); err != nil {
		t.Fatal(err)
	}
	e.reopen()
	got, err := e.h.NewestStamps(e.ctx)
	if want := []NewestStamp{a0, a1}; err != nil || !reflect.DeepEqual(got, want) {
		t.Errorf("got %+v, want %+v (%v)", got, want, err)
	}
}
