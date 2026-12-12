package store

import (
	"context"
	"errors"
	"slices"
	"testing"
)

// A platform access is kept by the hash of its secret, with the groups it may
// represent and the addresses it may be used from; the secret itself is never in the
// database; a revoked access is gone.
func TestPlatformAccessesAreKeptByTheHashOfTheirSecret(t *testing.T) {
	ctx := context.Background()
	st, _ := open(t)
	a := PlatformAccess{Hash: "h1", Name: "shared-agent", Groups: []string{"cn=a,dc=x", "cn=b,dc=x"},
		AllowedIPs: []string{"10.0.0.1", "2001:db8::/32"}, CreatedBy: "root", CreatedMs: t0.UnixMilli()}
	id, err := st.CreatePlatformAccess(ctx, a)
	if err != nil || id == 0 {
		t.Fatalf("create: %d %v", id, err)
	}
	got, err := st.PlatformAccessByHash(ctx, "h1")
	if err != nil || got.ID != id || got.Name != "shared-agent" || !slices.Equal(got.Groups, a.Groups) ||
		!slices.Equal(got.AllowedIPs, a.AllowedIPs) || got.CreatedBy != "root" || got.LastUsedMs != 0 {
		t.Errorf("by hash: %+v %v", got, err)
	}
	if _, err := st.PlatformAccessByHash(ctx, "other"); !errors.Is(err, ErrNotFound) {
		t.Errorf("unknown hash: %v", err)
	}
	// A name is used once.
	if _, err := st.CreatePlatformAccess(ctx, PlatformAccess{Hash: "h2", Name: "shared-agent", Groups: []string{"cn=a,dc=x"}, AllowedIPs: []string{"10.0.0.3"}}); !errors.Is(err, ErrExists) {
		t.Errorf("same name twice: %v", err)
	}
	if _, err := st.CreatePlatformAccess(ctx, PlatformAccess{Hash: "h3", Name: "second", Groups: []string{"cn=a,dc=x"}, AllowedIPs: []string{"10.0.0.2"}}); err != nil {
		t.Fatal(err)
	}
	list, err := st.PlatformAccesses(ctx)
	if err != nil || len(list) != 2 || list[0].Name != "second" || list[1].Name != "shared-agent" || list[0].Hash != "" {
		t.Errorf("list: %+v %v", list, err)
	}
	// The table has no column for a certificate: the binding is not served.
	for _, col := range []string{"cert_sha256", "cert_subject"} {
		if _, err := st.Meta.ExecContext(ctx, `SELECT `+col+` FROM platform_access`); err == nil {
			t.Errorf("platform_access still has %s", col)
		}
	}
	if err := st.TouchPlatformAccess(ctx, "h1", 42); err != nil {
		t.Fatal(err)
	}
	if got, _ := st.PlatformAccessByHash(ctx, "h1"); got.LastUsedMs != 42 {
		t.Errorf("last used: %d", got.LastUsedMs)
	}
	if err := st.DeletePlatformAccess(ctx, id); err != nil {
		t.Fatal(err)
	}
	if _, err := st.PlatformAccessByHash(ctx, "h1"); !errors.Is(err, ErrNotFound) {
		t.Errorf("revoked: %v", err)
	}
	if err := st.DeletePlatformAccess(ctx, id); !errors.Is(err, ErrNotFound) {
		t.Errorf("revoked twice: %v", err)
	}
}
