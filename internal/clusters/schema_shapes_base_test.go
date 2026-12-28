package clusters

import (
	"context"
	"testing"

	"koncierge/internal/registry"
)

func countOne(texts []string, shapes []schemaShape, i int) schemaShape {
	countShape(context.Background(), "s", shapes, i, func(_ string, v int) (registry.Schema, error) {
		return registry.Schema{Version: v, Schema: texts[v-1]}, nil
	})
	return shapes[i]
}

func TestAPartialVerdictIsNotJudged(t *testing.T) {
	texts := []string{
		`{"type":"record","name":"R","fields":[{"name":"a","type":"common.Money"}]}`,
		`{"type":"record","name":"R","fields":[{"name":"a","type":"common.Money"},{"name":"b","type":"string"}]}`,
	}
	sh := countOne(texts, []schemaShape{{Version: 1}, {Version: 2}}, 1)
	if sh.Backward != nil || sh.Forward != nil || brokenOf("FULL", sh) != "" {
		t.Errorf("%+v", sh)
	}
	out, err := (&Cluster{}).diffTexts(context.Background(), registry.Schema{Schema: texts[0]}, registry.Schema{Schema: texts[1]})
	if err != nil || out.Judged || out.Order != "" || out.Unjudged != unjudgedReference {
		t.Errorf("%v %+v", err, out)
	}
}

// A live version is judged against the live one before it: the registry ignores a deleted version.
func TestALiveVersionIsComparedWithALiveOne(t *testing.T) {
	one := `{"type":"record","name":"R","fields":[{"name":"a","type":"string"}]}`
	bad := `{"type":"record","name":"R","fields":[{"name":"a","type":"long"}]}`
	sh := countOne([]string{one, bad, one}, []schemaShape{{Version: 1}, {Version: 2, Deleted: true}, {Version: 3}}, 2)
	if sh.Backward == nil || !*sh.Backward || sh.Changed != 0 || sh.Against != 1 {
		t.Errorf("%+v", sh)
	}
}
