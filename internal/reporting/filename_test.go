package reporting

import (
	"strings"
	"testing"

	"github.com/routeflags/ai-citation-monitor/internal/analysis"
)

func conditions(provider, model, stage string) analysis.Conditions {
	return analysis.Conditions{
		Providers:          []string{provider},
		Models:             []string{model},
		Stages:             []string{stage},
		QuestionSetSHA256s: []string{"2eee65141222aabbccdd"},
	}
}

// Regression for the extraction bug: report-<period>.md overwrote itself when two
// stages of the same period were rendered. The name must carry the conditions.
func TestFileNameCarriesEveryCondition(t *testing.T) {
	period := analysis.Period{Label: "2026-11-12:2026-11-12"}
	smoke := FileName(period, conditions("openai", "gpt-6-luna", "smoke"))
	initial := FileName(period, conditions("openai", "gpt-6-luna", "initial"))

	if smoke == initial {
		t.Fatalf("two stages produced the same file name: %s", smoke)
	}
	for _, want := range []string{"2026-11-12_2026-11-12", "openai", "gpt-6-luna", "smoke", "qs-2eee65141222"} {
		if !strings.Contains(smoke, want) {
			t.Errorf("file name %q does not contain %q", smoke, want)
		}
	}
	if !strings.Contains(initial, "initial") {
		t.Errorf("file name %q does not contain the stage", initial)
	}
}

func TestFileNameHandlesUnknownConditions(t *testing.T) {
	name := FileName(analysis.Period{Label: "all"}, analysis.Conditions{})
	for _, want := range []string{"report-all", "all-providers", "all-models", "all-stages"} {
		if !strings.Contains(name, want) {
			t.Errorf("file name %q does not contain %q", name, want)
		}
	}
}

func TestFileNameIsPortable(t *testing.T) {
	name := FileName(analysis.Period{Label: "2026-11-12:2026-11-12"}, conditions("openai", "vendor/model", "smoke"))
	if strings.ContainsAny(name, "/\\:") {
		t.Fatalf("file name %q contains a path separator or colon", name)
	}
}

// issue #22: a report that aggregated two question sets named only one of them.
// The name now lists every hash it holds, so the name and the contents agree (D32).
func TestFileNameListsEveryQuestionSetHash(t *testing.T) {
	period := analysis.Period{Label: "2026-12-01:2026-12-30"}
	single := conditions("openai", "gpt-6.1-sol", "smoke")
	mixed := conditions("openai", "gpt-6.1-sol", "smoke")
	mixed.QuestionSetSHA256s = []string{"2eee65141222aabb", "bc35338185f5ccdd"}

	if want := "qs-2eee65141222"; !strings.Contains(FileName(period, single), want) {
		t.Errorf("a single set keeps the twelve-character hash: %s", FileName(period, single))
	}
	name := FileName(period, mixed)
	for _, want := range []string{"2eee65141222", "bc35338185f5"} {
		if !strings.Contains(name, want) {
			t.Errorf("file name %q does not name the aggregated hash %s", name, want)
		}
	}
	if name == FileName(period, single) {
		t.Errorf("a mixed report and a single-set report shared the name %q", name)
	}
}

// A run that recorded no question set is not the named set either, so it is named
// in the file name instead of being folded into the hash (D24 counts the empty
// value as a value of its own).
func TestFileNameNamesRunsWithoutAQuestionSet(t *testing.T) {
	period := analysis.Period{Label: "2026-12-01:2026-12-30"}
	partial := conditions("openai", "gpt-6.1-sol", "smoke")
	partial.QuestionSetUnrecorded = true
	if name := FileName(period, partial); !strings.Contains(name, "qs-2eee65141222+unrecorded") {
		t.Errorf("file name %q must name the runs without a set", name)
	}

	onlyUnrecorded := analysis.Conditions{Providers: []string{"openai"}, Models: []string{"gpt-6.1-sol"}}
	onlyUnrecorded.QuestionSetUnrecorded = true
	if name := FileName(period, onlyUnrecorded); !strings.Contains(name, "qs-unrecorded") {
		t.Errorf("file name %q must name the unrecorded condition", name)
	}
}
