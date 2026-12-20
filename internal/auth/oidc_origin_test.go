package auth

import (
	"context"
	"net/http/httptest"
	"testing"

	"koncierge/internal/config"
)

// The groups that gave the roles are kept with the session, the first of the configuration when several give the same role, and are
// still there for a service started afterwards on the same store.
func TestOIDCSessionKeepsTheGroupsThatGaveTheRoles(t *testing.T) {
	ctx := context.Background()
	r := newOIDCRig(t, "ops-b", "ops-a", "prod-read-2", "prod-read-1")
	r.svc.cfg.OIDC.OperatorGroups = []string{"ops-a", "ops-b"}
	clusters := []config.Cluster{
		{ID: "prod", Access: &config.Access{ReaderGroups: []string{"prod-read-1", "prod-read-2"}}},
		{ID: "dr", Access: &config.Access{OperatorGroups: []string{"dr-ops"}}},
	}
	r.svc.SetClusters(clusters)
	u, rec, err := r.signIn()
	if err != nil || u.Source != SourceOIDC || u.RoleGroup != "ops-a" || u.ClusterGroups["prod"] != "prod-read-1" || len(u.ClusterGroups) != 1 {
		t.Fatalf("sign-in: %+v %v", u, err)
	}
	if u.Expires.IsZero() {
		t.Error("no end of session on sign-in")
	}
	req := withSession(rec, "GET", "/")
	got, err := r.svc.Resolve(ctx, req)
	if err != nil || got.RoleGroup != "ops-a" || got.ClusterGroups["prod"] != "prod-read-1" || !got.Expires.Equal(u.Expires) {
		t.Fatalf("resolve: %+v %v", got, err)
	}
	// A service started again on the same store reads the origin of the open session.
	again := New(r.svc.cfg, r.st, r.clk, discardLog(), false)
	again.SetClusters(clusters)
	if got, err = again.Resolve(ctx, req); err != nil || got.RoleGroup != "ops-a" || got.ClusterGroups["prod"] != "prod-read-1" || got.Source != SourceOIDC {
		t.Fatalf("after a restart: %+v %v", got, err)
	}
}

// A local session has no origin of groups.
func TestLocalSessionHasNoGroupOrigin(t *testing.T) {
	ctx := context.Background()
	svc, st, _ := newTestService(t, authConfig(ModeLocal))
	addLocal(t, st, "bob", RoleOperator, "a-long-enough-password")
	rec := httptest.NewRecorder()
	u, err := svc.Login(ctx, rec, loginFrom("10.0.0.1"), "bob", "a-long-enough-password")
	if err != nil || u.RoleGroup != "" || u.ClusterGroups != nil || u.Source != SourceLocal || u.Expires.IsZero() {
		t.Fatalf("login: %+v %v", u, err)
	}
	got, err := svc.Resolve(ctx, withSession(rec, "GET", "/"))
	if err != nil || got.RoleGroup != "" || got.ClusterGroups != nil || got.Source != SourceLocal || got.Expires.IsZero() {
		t.Fatalf("resolve: %+v %v", got, err)
	}
}

// The provider is named by its host and its path, with no scheme, query or closing slash; only in oidc mode.
func TestOIDCIssuerName(t *testing.T) {
	for issuer, want := range map[string]string{
		"https://sso.example.org/realms/production-kafka/?a=b": "sso.example.org/realms/production-kafka",
		"https://sso.example.org":                              "sso.example.org",
		"http://127.0.0.1:9000/":                               "127.0.0.1:9000",
	} {
		cfg := authConfig(ModeOIDC)
		cfg.OIDC.Issuer = issuer
		svc, _, _ := newTestService(t, cfg)
		if got := svc.OIDCIssuer(); got != want {
			t.Errorf("%s: %q, want %q", issuer, got, want)
		}
	}
	cfg := authConfig(ModeLocal)
	cfg.OIDC.Issuer = "https://sso.example.org"
	if svc, _, _ := newTestService(t, cfg); svc.OIDCIssuer() != "" {
		t.Error("an issuer named outside oidc mode")
	}
}
