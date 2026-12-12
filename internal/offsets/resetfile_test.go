package offsets

import (
	"encoding/json"
	"errors"
	"os"
	"slices"
	"strconv"
	"testing"
)

// The cases of testdata/reset_file.json are held by the two implementations of the same rule: this function (the assistant, the bench) and
// resetFileText of the screen (web/e2e/reset-file.spec.ts reads the same file).
func TestResetFileCases(t *testing.T) {
	raw, err := os.ReadFile("testdata/reset_file.json")
	if err != nil {
		t.Fatal(err)
	}
	var cases []struct {
		Name       string             `json:"name"`
		Topics     []string           `json:"topics"`
		Partitions map[string][]int32 `json:"partitions"`
		Moves      []struct {
			Topic     string `json:"topic"`
			Partition int32  `json:"partition"`
			New       int64  `json:"new"`
		} `json:"moves"`
		Current map[string]map[string]int64 `json:"current"`
		Want    string                      `json:"want"`
		Error   string                      `json:"error"`
		Names   []string                    `json:"names"`
	}
	if err := json.Unmarshal(raw, &cases); err != nil {
		t.Fatal(err)
	}
	for _, c := range cases {
		var moves []Change
		for _, m := range c.Moves {
			moves = append(moves, Change{Topic: m.Topic, Partition: m.Partition, New: m.New})
		}
		current := map[string]map[int32]int64{}
		for topic, byPart := range c.Current {
			current[topic] = map[int32]int64{}
			for id, offset := range byPart {
				n, _ := strconv.Atoi(id)
				current[topic][int32(n)] = offset
			}
		}
		got, err := ResetFile(c.Topics, c.Partitions, moves, current)
		var missing *MissingPositions
		switch c.Error {
		case "":
			if err != nil || got != c.Want {
				t.Errorf("%s: %q, %v, want %q", c.Name, got, err, c.Want)
			}
		case "erases":
			if !errors.Is(err, ErrFileErases) {
				t.Errorf("%s: %q, %v", c.Name, got, err)
			}
		case "empty":
			if !errors.Is(err, ErrFileEmpty) {
				t.Errorf("%s: %q, %v", c.Name, got, err)
			}
		case "missing_positions":
			if !errors.As(err, &missing) || !slices.Equal(missing.Partitions, c.Names) {
				t.Errorf("%s: %q, %v", c.Name, got, err)
			}
		default:
			t.Fatalf("%s: unknown error %q", c.Name, c.Error)
		}
	}
}
