package cli

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestReportShowsPublicationDestinationsFromConfig(t *testing.T) {
	h := newHarness(t)
	addPublicationDestinations(t, h, `
[[publication_destinations]]
id = "rival"
label = "Rival"
hosts = ["rival.example"]
`)
	h.importQuestions()
	if code, _, stderr := h.run("run", "--provider", "openai", "--model", "gpt-test", "--repeat", "1", "--yes"); code != ExitOK {
		t.Fatalf("run = %d: %s", code, stderr)
	}

	code, markdown, stderr := h.run("report", "--period", "all", "--stdout")
	if code != ExitOK {
		t.Fatalf("report = %d: %s", code, stderr)
	}
	for _, want := range []string{
		"### Publication destinations: citation rate per question",
		"| Rival | rival.example | 2 | 100.0% (n=2/2) |",
		"| rival.example | 2 |",
		"not evidence that publishing on a destination causes citations",
	} {
		if !strings.Contains(markdown, want) {
			t.Errorf("report is missing %q:\n%s", want, markdown)
		}
	}

	code, stdout, stderr := h.run("report", "--period", "all", "--json")
	if code != ExitOK {
		t.Fatalf("report --json = %d: %s", code, stderr)
	}
	var document struct {
		PublicationDestinations []struct {
			ID string `json:"id"`
		} `json:"publication_destinations"`
		Groups []struct {
			Destinations []struct {
				ID   string `json:"id"`
				Rate struct {
					N int `json:"n"`
					D int `json:"d"`
				} `json:"rate"`
				CitationCount int `json:"citation_count"`
			} `json:"publication_destinations"`
		} `json:"groups"`
	}
	if err := json.Unmarshal([]byte(stdout), &document); err != nil {
		t.Fatalf("report JSON: %v\n%s", err, stdout)
	}
	if len(document.PublicationDestinations) != 1 || document.PublicationDestinations[0].ID != "rival" {
		t.Errorf("top-level publication_destinations = %+v, want the configured rival", document.PublicationDestinations)
	}
	if len(document.Groups) != 1 || len(document.Groups[0].Destinations) != 1 {
		t.Fatalf("report JSON destinations = %+v", document.Groups)
	}
	destination := document.Groups[0].Destinations[0]
	if destination.ID != "rival" || destination.Rate.N != 2 || destination.Rate.D != 2 {
		t.Errorf("destination JSON = %+v, want rival with n=2/2", destination)
	}
	if destination.CitationCount != 2 {
		t.Errorf("citation_count = %d, want 2", destination.CitationCount)
	}

	exportPath := filepath.Join(h.dir, "evidence.jsonl")
	if code, _, stderr := h.run("export", "--format", "jsonl", "--out", exportPath); code != ExitOK {
		t.Fatalf("export = %d: %s", code, stderr)
	}
	exported, err := os.ReadFile(exportPath)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{`"raw_url":"https://rival.example/page"`, `"hostname":"rival.example"`} {
		if !strings.Contains(string(exported), want) {
			t.Errorf("export lost the raw citation evidence %q:\n%s", want, exported)
		}
	}
}

func TestReportRefusesOverlappingPublicationDestinations(t *testing.T) {
	h := newHarness(t)
	addPublicationDestinations(t, h, `
[[publication_destinations]]
id = "note"
hosts = ["note.com"]

[[publication_destinations]]
id = "blog"
hosts = ["blog.note.com"]
`)
	code, _, stderr := h.run("report", "--period", "all", "--stdout")
	if code != ExitConfig {
		t.Fatalf("report = %d, want %d: %s", code, ExitConfig, stderr)
	}
	for _, want := range []string{"overlap", "note", "blog"} {
		if !strings.Contains(stderr, want) {
			t.Errorf("error is missing %q: %s", want, stderr)
		}
	}
}

func TestCompareAndTrendsRefuseInvalidPublicationDestinations(t *testing.T) {
	for _, args := range [][]string{
		{"compare", "--period", "all"},
		{"trends", "--period", "all"},
	} {
		h := newHarness(t)
		addPublicationDestinations(t, h, `
[[publication_destinations]]
id = "note"
hosts = ["note.com"]

[[publication_destinations]]
id = "blog"
hosts = ["blog.note.com"]
`)
		code, _, stderr := h.run(args...)
		if code != ExitConfig || !strings.Contains(stderr, "overlap") {
			t.Errorf("%v = %d: %s, want exit 2 with the overlap reason", args, code, stderr)
		}
	}
}

// addPublicationDestinations inserts the TOML block before [report], where the
// top-level array-of-tables belongs: after a table header, TOML would read it as
// a nested key of that table.
func addPublicationDestinations(t *testing.T, h *harness, block string) {
	t.Helper()
	text := readFileString(t, h.configPath)
	const marker = "\n[report]\n"
	if !strings.Contains(text, marker) {
		t.Fatalf("config has no [report] section:\n%s", text)
	}
	text = strings.Replace(text, marker, block+marker, 1)
	if err := os.WriteFile(h.configPath, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
}
