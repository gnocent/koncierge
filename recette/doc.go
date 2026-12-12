//go:build bench

// Package recette holds the acceptance tests of the product, run against the
// Docker bench (banc-consoles/compose.yaml, started and seeded) with
// `make recette`. TestC<n> covers criterion n; TestStep<n> covers the
// verification of step n of the plan. The bench is found through
// KC_BOOTSTRAP (default localhost:29092) and KC_LDAP (default
// 127.0.0.1:1389).
package recette
