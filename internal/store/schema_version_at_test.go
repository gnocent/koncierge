package store

import "testing"

// The date of the latest version is that of the latest one that is live.
func TestTheDateOfTheLatestLiveVersion(t *testing.T) {
	e := newHEnv(t)
	for _, c := range []SchemaChange{
		schemaVersion("s", 1, SchemaSourceTopic, 1000, 0),
		schemaVersion("s", 2, SchemaSourceTopic, 2000, 0),
		{Subject: "s", Kind: SchemaSoftDeleted, Version: 2, Source: SchemaSourceTopic, AtMs: 3000},
	} {
		if _, err := e.h.UpsertSchemaChange(e.ctx, c); err != nil {
			t.Fatal(err)
		}
	}
	got, err := e.h.SchemaLastChanges(e.ctx, 0)
	if err != nil || got["s"].VersionMs != 1000 || got["s"].LastMs != 3000 {
		t.Errorf("%v %+v", err, got["s"])
	}
}
