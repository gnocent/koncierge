package series

import (
	"errors"
	"math"
	"math/rand"
	"testing"
)

// raceEnabled is set by race_test.go under -race to skip the largest tests.
var raceEnabled bool

// randomVals builds n slots: counter-like steps, occasional decreases, and
// when wild, jumps anywhere in int64; missing slots at the given rate.
func randomVals(r *rand.Rand, n int, missingRate float64, wild bool) []int64 {
	vals := make([]int64, n)
	cur := r.Int63n(1 << 40)
	for i := range vals {
		if r.Float64() < missingRate {
			vals[i] = Missing
			continue
		}
		switch r.Intn(12) {
		case 0:
			cur -= r.Int63n(100_000)
		case 1:
			if wild {
				cur = r.Int63()
				if r.Intn(2) == 0 {
					cur = -cur
				}
			}
		default:
			cur += r.Int63n(5000)
		}
		if cur == Missing {
			cur++
		}
		vals[i] = cur
	}
	return vals
}

func equalBlock(t *testing.T, want, got Block) {
	t.Helper()
	if got.Start != want.Start || got.Step != want.Step || len(got.Vals) != len(want.Vals) {
		t.Fatalf("got (start %d, step %d, %d slots), want (start %d, step %d, %d slots)",
			got.Start, got.Step, len(got.Vals), want.Start, want.Step, len(want.Vals))
	}
	for i := range want.Vals {
		if got.Vals[i] != want.Vals[i] {
			t.Fatalf("slot %d: got %d, want %d", i, got.Vals[i], want.Vals[i])
		}
	}
}

func TestRoundTripRandom(t *testing.T) {
	r := rand.New(rand.NewSource(1))
	cases := []struct {
		n       int
		missing float64
		wild    bool
	}{
		{1, 0, false}, {1, 0, true}, {1, 1, false},
		{240, 0, false}, {240, 0.3, false}, {240, 0.3, true},
		{60, 0.9, false}, {5760, 0.1, true}, {10_000, 0.05, true}, {10_000, 0.5, false},
	}
	for _, c := range cases {
		for rep := 0; rep < 20; rep++ {
			start := r.Int63n(1 << 34)
			step := int32([]int{15, 60, 300}[r.Intn(3)])
			vals := randomVals(r, c.n, c.missing, c.wild)
			enc := Encode(start, step, vals)
			dec, err := Decode(enc)
			if err != nil {
				t.Fatalf("n=%d missing=%v wild=%v: %v", c.n, c.missing, c.wild, err)
			}
			equalBlock(t, Block{start, step, vals}, dec)
			if re := Encode(dec.Start, dec.Step, dec.Vals); string(re) != string(enc) {
				t.Fatalf("re-encoding differs")
			}
		}
	}
}

func TestRoundTripExtremes(t *testing.T) {
	vals := []int64{math.MaxInt64, math.MinInt64 + 1, 0, -1, math.MaxInt64, Missing, math.MinInt64 + 1, 1, Missing}
	for _, start := range []int64{0, -1, math.MinInt64, 1<<40 - 7} {
		enc := Encode(start, 15, vals)
		dec, err := Decode(enc)
		if err != nil {
			t.Fatalf("start %d: %v", start, err)
		}
		equalBlock(t, Block{start, 15, vals}, dec)
	}
}

func TestRoundTripEmpty(t *testing.T) {
	enc := Encode(3600, 15, nil)
	dec, err := Decode(enc)
	if err != nil {
		t.Fatal(err)
	}
	if dec.Start != 3600 || dec.Step != 15 || dec.Len() != 0 || dec.End() != 3600 {
		t.Fatalf("got %+v", dec)
	}
	if _, ok := dec.At(3600); ok {
		t.Fatal("At on an empty block")
	}
	enc = Encode(3600, 15, []int64{Missing, Missing})
	dec, err = Decode(enc)
	if err != nil || dec.Len() != 2 || dec.Present() != 0 {
		t.Fatalf("all missing: %+v, %v", dec, err)
	}
}

func TestEncodeSize(t *testing.T) {
	// 240 counters growing by a few hundred per slot: about 2 bytes a slot.
	vals := make([]int64, 240)
	cur := int64(1_234_567_890_123)
	r := rand.New(rand.NewSource(2))
	for i := range vals {
		cur += r.Int63n(1000)
		vals[i] = cur
	}
	enc := Encode(1_800_000_000, 15, vals)
	per := float64(len(enc)) / float64(len(vals))
	t.Logf("240 counters: %d bytes, %.2f bytes per measure", len(enc), per)
	if per > 2.5 {
		t.Fatalf("%.2f bytes per measure, want <= 2.5", per)
	}
	if len(enc) != cap(enc) {
		t.Fatalf("Encode over-allocates: len %d, cap %d", len(enc), cap(enc))
	}
}

func TestEncodePanics(t *testing.T) {
	mustPanic(t, "step 0", func() { Encode(0, 0, nil) })
	mustPanic(t, "too many slots", func() { Encode(0, 15, make([]int64, MaxSlots+1)) })
}

func TestDecodeCorrupt(t *testing.T) {
	r := rand.New(rand.NewSource(3))
	valid := Encode(1_800_000_000, 15, randomVals(r, 240, 0.2, true))
	if _, err := Decode(valid); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < len(valid); i++ {
		if _, err := Decode(valid[:i]); !errors.Is(err, ErrCorrupt) {
			t.Fatalf("truncated to %d bytes: err %v", i, err)
		}
	}
	type tc struct {
		name string
		b    []byte
		want error
	}
	hdr := func(start int64, step int32, n int) []byte {
		out := make([]byte, headerMax)
		return out[:putHeader(out, start, step, n)]
	}
	cases := []tc{
		{"nil", nil, ErrCorrupt},
		{"bad magic", append([]byte("XSB"), valid[3:]...), ErrCorrupt},
		{"version 2", append(append([]byte("KSB"), 2), valid[4:]...), ErrVersion},
		{"version 0", append(append([]byte("KSB"), 0), valid[4:]...), ErrVersion},
		{"trailing byte", append(append([]byte{}, valid...), 0), ErrCorrupt},
		{"step 0", append(hdr(0, 1, 0)[:5], 0, 0), ErrCorrupt},
		{"huge n", append(hdr(0, 15, 0)[:6], 0xff, 0xff, 0xff, 0xff, 0x7f), ErrCorrupt},
		{"n above MaxSlots", hdr(0, 15, MaxSlots+1), ErrCorrupt},
		{"n at MaxSlots without bitmap", hdr(0, 15, MaxSlots), ErrCorrupt},
		{"bitmap claims value", append(hdr(0, 15, 1), 1), ErrCorrupt},
		{"bitmap padding", append(hdr(0, 15, 1), 2), ErrCorrupt},
		{"value overflow", append(hdr(0, 15, 1), 1, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0x7f), ErrCorrupt},
		{"end overflow", append(hdr(math.MaxInt64-10, 15, 1), 1, 0), ErrCorrupt},
		{"reserved value", append(hdr(0, 15, 1), 1, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0x01), ErrCorrupt},
	}
	for _, c := range cases {
		blk, err := Decode(c.b)
		if !errors.Is(err, c.want) {
			t.Errorf("%s: got %+v, err %v; want %v", c.name, blk, err, c.want)
		}
	}
	// Random garbage must never panic.
	for i := 0; i < 2000; i++ {
		b := make([]byte, r.Intn(64))
		r.Read(b)
		if i%2 == 0 && len(b) >= 4 {
			copy(b, "KSB\x01")
		}
		Decode(b)
	}
}

func FuzzDecode(f *testing.F) {
	r := rand.New(rand.NewSource(4))
	f.Add(Encode(1_800_000_000, 15, randomVals(r, 240, 0.2, true)))
	f.Add(Encode(0, 60, nil))
	f.Add([]byte("KSB\x01"))
	f.Fuzz(func(t *testing.T, b []byte) {
		blk, err := Decode(b)
		if err != nil {
			return
		}
		if re := Encode(blk.Start, blk.Step, blk.Vals); string(re) != string(b) {
			t.Fatalf("decode/encode not idempotent")
		}
	})
}

func mustPanic(t *testing.T, name string, f func()) {
	t.Helper()
	defer func() {
		if recover() == nil {
			t.Errorf("%s: no panic", name)
		}
	}()
	f()
}

func BenchmarkEncode(b *testing.B) {
	vals := benchVals(240)
	b.ReportAllocs()
	b.SetBytes(int64(len(vals)) * 8)
	for i := 0; i < b.N; i++ {
		Encode(1_800_000_000, 15, vals)
	}
}

func BenchmarkDecode(b *testing.B) {
	enc := Encode(1_800_000_000, 15, benchVals(240))
	b.ReportAllocs()
	b.SetBytes(int64(len(enc)))
	for i := 0; i < b.N; i++ {
		if _, err := Decode(enc); err != nil {
			b.Fatal(err)
		}
	}
}

// benchVals returns n counter-like measures with a few missing slots.
func benchVals(n int) []int64 {
	r := rand.New(rand.NewSource(5))
	vals := make([]int64, n)
	cur := int64(1_234_567_890_123)
	for i := range vals {
		if r.Intn(20) == 0 {
			vals[i] = Missing
			continue
		}
		cur += r.Int63n(1000)
		vals[i] = cur
	}
	return vals
}
