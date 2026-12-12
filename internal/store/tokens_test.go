package store

import (
	"context"
	"errors"
	"testing"
)

func TestDeleteExpiredTokens(t *testing.T) {
	ctx := context.Background()
	st, _ := open(t)
	now := t0.UnixMilli()
	for _, tk := range []Token{
		{Hash: "past", User: "alice", Name: "a", CreatedMs: now - 2000, ExpiresMs: now - 1},
		{Hash: "now", User: "alice", Name: "b", CreatedMs: now - 2000, ExpiresMs: now},
		{Hash: "future", User: "alice", Name: "c", CreatedMs: now, ExpiresMs: now + 1},
	} {
		if _, err := st.CreateToken(ctx, tk); err != nil {
			t.Fatal(err)
		}
	}
	if n, err := st.DeleteExpiredTokens(ctx, now); err != nil || n != 2 {
		t.Errorf("expired: %d %v", n, err)
	}
	for hash, want := range map[string]bool{"past": false, "now": false, "future": true} {
		if _, err := st.TokenByHash(ctx, hash); (err == nil) != want || (err != nil && !errors.Is(err, ErrNotFound)) {
			t.Errorf("%s: %v, want present=%v", hash, err, want)
		}
	}
}
