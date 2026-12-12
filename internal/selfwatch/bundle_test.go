package selfwatch

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"io"
	"strings"
	"testing"
	"time"
)

func sampleInput() BundleInput {
	return BundleInput{
		Now: time.Date(2026, 11, 26, 14, 9, 0, 0, time.UTC), Version: "v29", GoVersion: "go1.27", OS: "linux/amd64", StartedAt: 1000, AuthMode: "ldap",
		Settings: "version 4, database", Assistant: true,
		Config:   map[string]any{"server": map[string]any{"listen": ":8080"}, "assistant": map[string]any{"api_key": "‹défini›"}},
		Clusters: []ClusterHealth{{ID: "a", Name: "A", Cells: []Cell{{Source: SrcMetadata, State: StateOK, Level: LevelOK, AgeMs: 5000}}}},
		Facts:    []ClusterFacts{{ID: "a", Name: "A", Brokers: 3, Topics: 10}},
		Errors:   []ErrorGroup{{Cluster: "a", Source: SrcConnect, Motif: "boom", Sample: "boom at https://c.example", Count: 2}},
		Base:     Resources{At: 1, Goroutines: 12, ProjectionDays: -1},
	}
}

func TestBundleHoldsTheEightFilesAndSaysWhatStaysInClear(t *testing.T) {
	b, err := BuildBundle(sampleInput())
	if err != nil {
		t.Fatal(err)
	}
	if b.Name != "koncierge-diagnostic-20261126-1409.zip" {
		t.Errorf("name %s", b.Name)
	}
	var names []string
	for _, f := range b.Files {
		names = append(names, f.Name)
		if f.Size == 0 || f.Summary == "" {
			t.Errorf("%s is empty or says nothing of itself", f.Name)
		}
	}
	if strings.Join(names, ",") != strings.Join(BundleFiles, ",") {
		t.Errorf("files %v, want %v", names, BundleFiles)
	}
	readme := string(b.Files[0].Content)
	for _, want := range []string{"Paquet de diagnostic de Koncierge", "Restent en clair", "noms des clusters", "topics", "chemins des fichiers", "Aucun message", "jamais envoyé"} {
		if !strings.Contains(readme, want) {
			t.Errorf("the README lacks %q:\n%s", want, readme)
		}
	}
	for _, f := range b.Files {
		if strings.HasSuffix(f.Name, ".json") && !json.Valid(f.Content) {
			t.Errorf("%s is not JSON", f.Name)
		}
	}
}

// What is unchecked is not in the bundle, and the README says it.
func TestBundleLeavesOutWhatIsUnchecked(t *testing.T) {
	in := sampleInput()
	in.Left = []string{"configuration.yaml", "erreurs.json"}
	b, err := BuildBundle(in)
	if err != nil {
		t.Fatal(err)
	}
	zipped, err := b.Zip(in.Now)
	if err != nil {
		t.Fatal(err)
	}
	zr, err := zip.NewReader(bytes.NewReader(zipped), int64(len(zipped)))
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	var readme string
	for _, f := range zr.File {
		got = append(got, f.Name)
		if f.Name == "LISEZ-MOI.txt" {
			r, _ := f.Open()
			bs, _ := io.ReadAll(r)
			readme = string(bs)
		}
	}
	if strings.Contains(strings.Join(got, ","), "configuration.yaml") || strings.Contains(strings.Join(got, ","), "erreurs.json") || len(got) != 6 {
		t.Errorf("zip holds %v", got)
	}
	if !strings.Contains(readme, "Éléments décochés") || !strings.Contains(readme, "configuration.yaml") {
		t.Errorf("the README does not say what was unchecked:\n%s", readme)
	}
}

// The constructor takes values already computed, never a source nor a message: its input has no field that could carry one.
func TestBundleInputCarriesNoSourceNorMessage(t *testing.T) {
	b, err := BuildBundle(sampleInput())
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range b.Files {
		for _, bad := range []string{"\"key\":", "\"value\":", "headers", "payload"} {
			if f.Name != "droits.json" && strings.Contains(string(f.Content), bad) {
				t.Errorf("%s holds %q", f.Name, bad)
			}
		}
	}
}

// The configuration of the bundle says which versions of the settings it is: the version of the start and those of the hot sections.
func TestTheConfigurationOfTheBundleSaysItsVersions(t *testing.T) {
	in := sampleInput()
	in.Settings = "version 4, from the settings of the database; hot sections put in force since the start: teams version 6 (applied)"
	b, err := BuildBundle(in)
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range b.Files {
		if f.Name == "configuration.yaml" && !strings.Contains(string(f.Content), "# réglages : version 4") || f.Name == "configuration.yaml" && !strings.Contains(string(f.Content), "teams version 6 (applied)") {
			t.Errorf("the versions are not in:\n%s", f.Content)
		}
	}
}
