package clusters

import (
	"container/list"
	"context"
	"sync"
	"time"

	"koncierge/internal/registry"
)

// The text of a version. The screens of the registry draw from the collection, which keeps no text: this is the one thing a page
// asks the registry for when it draws (an exception decided at the lot E2). The text of a version never changes, so
// what was read is kept, bounded: the oldest read goes first. A read is bounded to five seconds.
const (
	schemaTextsMax   = 2000
	schemaTextsBytes = 32 << 20
	schemaTextWait   = 5 * time.Second
)

type textKey struct {
	subject string
	version int
}

// schemaText is a text as it was read, with whether the registry showed the version among the deleted ones then.
type schemaText struct {
	s       registry.Schema
	deleted bool
}

type textEntry struct {
	key  textKey
	text schemaText
	size int
}

// schemaTexts is the bounded memory of the texts read.
type schemaTexts struct {
	mu    sync.Mutex
	order *list.List // most recently read first
	by    map[textKey]*list.Element
	bytes int
}

func (t *schemaTexts) get(k textKey) (schemaText, bool) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if e, ok := t.by[k]; ok {
		t.order.MoveToFront(e)
		return e.Value.(*textEntry).text, true
	}
	return schemaText{}, false
}

func (t *schemaTexts) put(k textKey, v schemaText) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.order == nil {
		t.order, t.by = list.New(), map[textKey]*list.Element{}
	}
	if e, ok := t.by[k]; ok {
		t.bytes -= e.Value.(*textEntry).size
		t.order.Remove(e)
	}
	size := len(v.s.Schema) + len(k.subject) + 64
	t.by[k] = t.order.PushFront(&textEntry{key: k, text: v, size: size})
	t.bytes += size
	for t.order.Len() > schemaTextsMax || t.bytes > schemaTextsBytes {
		last := t.order.Back()
		e := last.Value.(*textEntry)
		t.order.Remove(last)
		delete(t.by, e.key)
		t.bytes -= e.size
	}
}

// forgetSubject drops the texts of a subject (a gesture deleted some of its versions for good).
func (t *schemaTexts) forgetSubject(subject string) {
	t.mu.Lock()
	defer t.mu.Unlock()
	for k, e := range t.by {
		if k.subject == subject {
			t.bytes -= e.Value.(*textEntry).size
			t.order.Remove(e)
			delete(t.by, k)
		}
	}
}

// schemaTextOf gives the text of a version of a subject (registry.Latest: the last one): from what was read, else from the registry,
// which is asked for five seconds at most. A version deleted without being removed is read all the same, and said so.
func (c *Cluster) schemaTextOf(ctx context.Context, subject string, version int) (schemaText, error) {
	if version != registry.Latest {
		if t, ok := c.schemaTx.get(textKey{subject, version}); ok {
			return t, nil
		}
	}
	ctx, cancel := context.WithTimeout(ctx, schemaTextWait)
	defer cancel()
	t := schemaText{}
	s, err := c.schemas.Version(ctx, subject, version)
	if registry.NotFound(err) {
		// A version deleted without being removed is still read, and said so.
		if d, derr := c.schemas.AnyVersion(ctx, subject, version); derr == nil {
			s, err, t.deleted = d, nil, true
		}
	}
	if err != nil {
		return t, err
	}
	t.s = s
	c.schemaTx.put(textKey{subject, s.Version}, t)
	return t, nil
}
