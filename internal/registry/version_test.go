package registry_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"koncierge/internal/config"
	"koncierge/internal/registry"
)

// The version is the one the registry gives; a registry that has no such route gives none,
// and that is no error.
func TestTheClientReadsTheVersionOfTheRegistry(t *testing.T) {
	c, _ := demo(t, config.SchemaRegistry{})
	if v, err := c.ServerVersion(context.Background()); err != nil || v != "7.9.1" {
		t.Errorf("version: %q %v", v, err)
	}

	old := httptest.NewServer(http.NotFoundHandler())
	defer old.Close()
	c, err := registry.New(config.SchemaRegistry{URLs: []string{old.URL}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if v, err := c.ServerVersion(context.Background()); err != nil || v != "" {
		t.Errorf("a registry without the route: %q %v", v, err)
	}

	gone := httptest.NewServer(http.NotFoundHandler())
	gone.Close()
	c, _ = registry.New(config.SchemaRegistry{URLs: []string{gone.URL}}, nil)
	if _, err := c.ServerVersion(context.Background()); !registry.Unreachable(err) {
		t.Errorf("a registry that does not answer: %v", err)
	}
}
