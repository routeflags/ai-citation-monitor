package config

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

// usableConfig is a configuration with every required setting present, so a test can
// add one competitor and see only that competitor's problem.
func usableConfig() *Config {
	return &Config{
		SiteID:      "demo",
		OwnDomain:   "example.shop",
		Market:      "ja-JP",
		Language:    "ja",
		Report:      ReportSettings{Language: "en"},
		Competitors: nil,
	}
}

// A site under a hosting suffix has its own registrable domain, and an ordinary
// domain or an IDN is not a shared suffix: none of these may be rejected.
func TestProblemsAcceptsRegistrableCompetitors(t *testing.T) {
	for _, competitors := range [][]string{
		nil,
		{"example.com"},
		{"user.github.io"},
		{"blog.example.com", "例え.テスト"},
	} {
		cfg := usableConfig()
		cfg.Competitors = competitors
		if problems := cfg.Problems(); len(problems) != 0 {
			t.Errorf("competitors %v: problems = %v, want none", competitors, problems)
		}
	}
}

// A competitor row stands for a whole site (D23), so a shared suffix would count
// every customer under it as one competitor. The config refuses it the same way
// own_domain is refused, whatever the spelling of the value.
func TestProblemsRejectsAPublicSuffixCompetitor(t *testing.T) {
	for _, competitor := range []string{"co.jp", "github.io", "com", "https://CO.JP/path"} {
		cfg := usableConfig()
		cfg.Competitors = []string{competitor}
		problems := cfg.Problems()
		if len(problems) != 1 {
			t.Fatalf("competitors [%q]: problems = %v, want one", competitor, problems)
		}
		if !strings.Contains(problems[0], "public suffix") {
			t.Errorf("competitors [%q]: the message must name the problem: %s", competitor, problems[0])
		}
		if !strings.Contains(problems[0], "register a registrable domain") {
			t.Errorf("competitors [%q]: the message must say how to fix it: %s", competitor, problems[0])
		}
	}
}

// Two spellings of the same suffix are one problem, and the message names the
// canonical value that the report would actually match.
func TestPublicationDestinationsCanonicalizeAndRoundTrip(t *testing.T) {
	cfg := usableConfig()
	cfg.PublicationDestinations = []PublicationDestination{{
		ID: " note ", Hosts: []string{"https://WWW.Note.com/path", "note.com", ""},
	}}
	cfg.ApplyDefaults()
	if problems := cfg.Problems(); len(problems) != 0 {
		t.Fatalf("problems = %v, want none", problems)
	}
	destination := cfg.PublicationDestinations[0]
	if destination.ID != "note" || destination.Label != "note" {
		t.Errorf("id/label = %q / %q, want normalized note", destination.ID, destination.Label)
	}
	if want := []string{"www.note.com", "note.com"}; !reflect.DeepEqual(destination.Hosts, want) {
		t.Errorf("hosts = %v, want %v", destination.Hosts, want)
	}

	noBody := false
	cfg.StoreAnswerBody = &noBody
	path := filepath.Join(t.TempDir(), "aicm.toml")
	if err := Save(path, cfg); err != nil {
		t.Fatal(err)
	}
	loaded, _, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(loaded.PublicationDestinations, cfg.PublicationDestinations) {
		t.Errorf("round trip = %+v, want %+v", loaded.PublicationDestinations, cfg.PublicationDestinations)
	}
	if loaded.HasAnswerBody() {
		t.Error("store_answer_body was lost after the publication-destination block")
	}
}

func TestPublicationDestinationsRejectOverlapAndBadHosts(t *testing.T) {
	for _, c := range []struct {
		name         string
		destinations []PublicationDestination
		want         string
	}{
		{
			name: "overlapping hosts",
			destinations: []PublicationDestination{
				{ID: "note", Hosts: []string{"note.com"}},
				{ID: "blog", Hosts: []string{"blog.note.com"}},
			},
			want: "overlap",
		},
		{
			name:         "public suffix",
			destinations: []PublicationDestination{{ID: "hosted", Hosts: []string{"github.io"}}},
			want:         "public suffix",
		},
		{
			name: "duplicate id",
			destinations: []PublicationDestination{
				{ID: "note", Hosts: []string{"note.com"}},
				{ID: "note", Hosts: []string{"note.jp"}},
			},
			want: "duplicate publication destination id",
		},
		{
			name:         "no hosts",
			destinations: []PublicationDestination{{ID: "note"}},
			want:         "has no hosts",
		},
	} {
		cfg := usableConfig()
		cfg.PublicationDestinations = c.destinations
		cfg.ApplyDefaults()
		problems := strings.Join(cfg.Problems(), "\n")
		if !strings.Contains(problems, c.want) {
			t.Errorf("%s: problems = %v, want %q", c.name, cfg.Problems(), c.want)
		}
	}
}

func TestLoadWarnsWhenATopLevelKeyIsNestedInADestination(t *testing.T) {
	path := filepath.Join(t.TempDir(), "aicm.toml")
	data := `site_id = "demo"
own_domain = "example.shop"
market = "ja-JP"

[[publication_destinations]]
id = "note"
hosts = ["note.com"]
store_answer_body = false

[report]
language = "en"
`
	if err := os.WriteFile(path, []byte(data), 0o644); err != nil {
		t.Fatal(err)
	}
	loaded, warnings, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if len(loaded.PublicationDestinations) != 1 || loaded.PublicationDestinations[0].ID != "note" {
		t.Fatalf("destinations = %+v", loaded.PublicationDestinations)
	}
	joined := strings.Join(warnings, "\n")
	if !strings.Contains(joined, "publication_destinations.store_answer_body") ||
		!strings.Contains(joined, "ignored") {
		t.Errorf("warnings = %v, want the nested key named as ignored", warnings)
	}
}

func TestProblemsReportsEachInvalidSuffixOnce(t *testing.T) {
	cfg := usableConfig()
	cfg.Competitors = []string{"co.jp", "https://co.jp/", "github.io"}
	problems := cfg.Problems()
	if len(problems) != 2 {
		t.Fatalf("problems = %v, want one per suffix", problems)
	}
	if !strings.Contains(problems[0], `"co.jp"`) || !strings.Contains(problems[1], `"github.io"`) {
		t.Errorf("problems must be sorted and canonical: %v", problems)
	}
	if strings.Contains(strings.Join(problems, "\n"), "https://") {
		t.Errorf("the message must name the canonical domain, not the typed value: %v", problems)
	}
}
