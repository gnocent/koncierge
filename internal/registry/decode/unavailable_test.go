package decode_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"koncierge/internal/config"
	"koncierge/internal/registry"
	"koncierge/internal/registry/decode"
	"koncierge/internal/registry/fake"
)

// A failure that may pass, the registry not answering or the time that ran out, is told
// from one that will not, the message or the schema being to blame: a replay that filters on the
// decoded text waits for the first, and searches the bytes after the second.
func TestAFailureThatMayPassIsToldFromOneThatWillNot(t *testing.T) {
	r := fake.New()
	bad, _ := r.Add("bad-value", fake.Avro, `{"type":"record","name":"R","fields":[{"name":"x","type":"nothing"}]}`)
	dangling, _ := r.Add("dangling-value", fake.Avro, `{"type":"record","name":"D","fields":[{"name":"a","type":"gone.Type"}]}`, fake.Ref{Name: "gone.Type", Subject: "gone", Version: 1})
	good, _ := r.Add("good-value", fake.Avro, `{"type":"record","name":"G","fields":[{"name":"n","type":"int"}]}`)
	// Never read before the call whose time has run out: a schema that is kept is given to whoever asks.
	fresh, _ := r.Add("fresh-value", fake.Avro, `{"type":"record","name":"F","fields":[{"name":"n","type":"int"}]}`)
	dec, _ := served(t, r, nil)

	for name, c := range map[string]struct {
		msg  []byte
		want bool
	}{
		"unknown identifier":       {[]byte{0, 0, 0, 0x27, 0x0f, 2}, false},
		"schema that is not valid": {append(header(bad), 0), false},
		"reference not found":      {append(header(dangling), 0), false},
		"bytes that do not fit":    {append(header(good), 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff), false},
	} {
		_, err := dec.Decode(bg, c.msg, "")
		if err == nil || decode.Unavailable(err) != c.want {
			t.Errorf("%s: %v (unavailable: %v)", name, err, decode.Unavailable(err))
		}
	}

	// The registry in error, and not there at all.
	broken := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		http.Error(w, `{"error_code":50001,"message":"store not ready"}`, http.StatusInternalServerError)
	}))
	t.Cleanup(broken.Close)
	gone := httptest.NewServer(http.NotFoundHandler())
	url := gone.URL
	gone.Close()
	for name, u := range map[string]string{"in error": broken.URL, "not there": url} {
		c, _ := registry.New(config.SchemaRegistry{URLs: []string{u}}, nil)
		d := decode.New(c, nil)
		msg := append(header(good), 2)
		for range 2 { // the second answer is the failure that was kept
			if _, err := d.Decode(bg, msg, ""); err == nil || !decode.Unavailable(err) {
				t.Errorf("registry %s: %v (unavailable: %v)", name, err, decode.Unavailable(err))
			}
		}
	}

	// A caller whose time ran out before the registry answered.
	ctx, cancel := context.WithCancel(bg)
	cancel()
	if _, err := dec.Decode(ctx, append(header(fresh), 2), ""); err == nil || !decode.Unavailable(err) {
		t.Errorf("budget: %v (unavailable: %v)", err, decode.Unavailable(err))
	}
	// And what was decoded is no failure.
	if _, err := dec.Decode(bg, append(header(good), 2), ""); err != nil || decode.Unavailable(err) {
		t.Errorf("a good message: %v", err)
	}
}
