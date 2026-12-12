package diag

import "testing"

func TestStreamsIssueNamesTheTopicsUnderTheKindGiven(t *testing.T) {
	if _, ok := StreamsIssue(Input{}, "streams_single_copy", nil); ok {
		t.Fatal("no topic, no problem")
	}
	is, ok := StreamsIssue(Input{}, "streams_not_purged", []StreamsTopic{{Name: "b-repartition", Since: 200, Value: 5}, {Name: "a-repartition", Since: 100}})
	if !ok || is.Kind != "streams_not_purged" || is.ID != "streams_not_purged" || is.Severity != Info || is.Total != 2 || is.Since != 100 {
		t.Fatalf("%+v", is)
	}
	if len(is.Focus.Topics) != 2 || len(is.Focus.Groups) != 0 || len(is.Items) != 2 {
		t.Fatalf("the objects are topics: %+v", is.Focus)
	}
	other, _ := StreamsIssue(Input{}, "streams_single_copy", []StreamsTopic{{Name: "x-changelog"}})
	if other.Kind != "streams_single_copy" || other.Since != 0 {
		t.Fatalf("%+v", other)
	}
}
