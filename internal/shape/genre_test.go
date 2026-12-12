package shape

import "testing"

// The genres are told as the contract of the API declares them (the web reads that contract).
func TestGenreNamesAreTheOnesOfTheContract(t *testing.T) {
	for g, want := range map[Genre]string{Text: "text", Number: "number", Bool: "boolean", Null: "null", Object: "object", List: "list", Masked: "masked"} {
		if g.String() != want {
			t.Errorf("%d: %q, want %q", g, g.String(), want)
		}
	}
}
