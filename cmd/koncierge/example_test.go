package main

import (
	"bytes"
	"context"
	"path/filepath"
	"strings"
	"testing"
)

// `koncierge check` passes on the example configuration as it is, without Kafka and without
// any file of secrets: its cluster is simulated.
func TestCheckPassesOnTheExample(t *testing.T) {
	example, err := filepath.Abs(filepath.Join("..", "..", "koncierge.example.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	t.Chdir(t.TempDir()) // data_dir of the example is relative to the working directory
	var out, errs bytes.Buffer
	code := run(context.Background(), []string{"check", "-config", example}, noEnv, nil, &out, &errs)
	if code != 0 || !strings.Contains(out.String(), "simulated") {
		t.Errorf("exit %d\n%s%s", code, out.String(), errs.String())
	}
}
