package cli

import (
	"strings"
	"testing"
)

// TestRunQuestionIDSelectsOnlyThoseQuestions pins the way an operator asks for
// a subset: the ids come from the flag, not from the question_key prefix, and
// --limit applies to the selected set.
func TestRunQuestionIDSelectsOnlyThoseQuestions(t *testing.T) {
	h := newHarness(t)
	h.importQuestions()

	code, stdout, stderr := h.run("run", "--provider", "openai", "--repeat", "1",
		"--question-id", "Q02", "--dry-run")
	if code != ExitOK {
		t.Fatalf("dry-run = %d: %s", code, stderr)
	}
	for _, want := range []string{"questions: 1", "calls:     1 planned"} {
		if !strings.Contains(stdout, want) {
			t.Errorf("dry-run stdout does not contain %q:\n%s", want, stdout)
		}
	}
	if h.openaiHits.Load() != 0 {
		t.Fatalf("dry-run sent %d requests", h.openaiHits.Load())
	}

	code, stdout, stderr = h.run("run", "--provider", "openai", "--repeat", "1",
		"--question-id", "Q02", "--limit", "1", "--yes")
	if code != ExitOK {
		t.Fatalf("run = %d: %s\n%s", code, stderr, stdout)
	}
	if h.openaiHits.Load() != 1 {
		t.Fatalf("requests = %d, want 1", h.openaiHits.Load())
	}
	rows := h.query("SELECT COUNT(*) FROM runs r JOIN questions q ON q.id = r.question_id WHERE q.question_key = 'Q02'")
	defer rows.close()
	if got := rows.int64(); got != 1 {
		t.Fatalf("recorded Q02 runs = %d, want 1", got)
	}
	total := h.query("SELECT COUNT(*) FROM runs")
	defer total.close()
	if got := total.int64(); got != 1 {
		t.Fatalf("recorded runs = %d, want 1 (Q01 must not be planned)", got)
	}
}

// TestRunQuestionIDAcceptsCommaAndRepeatedIds checks the two ways the flag can
// be supplied, and that a repeated id does not plan the question twice.
func TestRunQuestionIDAcceptsCommaAndRepeatedIds(t *testing.T) {
	h := newHarness(t)
	h.importQuestions()

	for _, args := range [][]string{
		{"--question-id", "Q01,Q02"},
		{"--question-id", "Q01", "--question-id", "Q01,Q02"},
	} {
		full := append([]string{"run", "--provider", "openai", "--repeat", "1", "--dry-run"}, args...)
		code, stdout, stderr := h.run(full...)
		if code != ExitOK {
			t.Fatalf("%v = %d: %s", args, code, stderr)
		}
		if !strings.Contains(stdout, "questions: 2") {
			t.Errorf("%v did not select both questions:\n%s", args, stdout)
		}
		if !strings.Contains(stdout, "calls:     2 planned") {
			t.Errorf("%v planned the wrong number of calls:\n%s", args, stdout)
		}
	}
}

// TestRunQuestionIDRejectsUnknownOrInactiveIds fails before any call is sent:
// measuring nothing must not look like measuring zero.
func TestRunQuestionIDRejectsUnknownOrInactiveIds(t *testing.T) {
	h := newHarness(t)
	h.importQuestions()

	for _, id := range []string{"Q99", "Q02,Q99"} {
		code, stdout, stderr := h.run("run", "--provider", "openai", "--repeat", "1",
			"--question-id", id, "--dry-run")
		if code != ExitConfig {
			t.Fatalf("--question-id %s = %d, want %d: %s\n%s", id, code, ExitConfig, stderr, stdout)
		}
		if !strings.Contains(stderr, "Q99") {
			t.Errorf("the error must name the unknown id:\n%s", stderr)
		}
		if h.openaiHits.Load() != 0 {
			t.Fatalf("an invalid selection sent %d requests", h.openaiHits.Load())
		}
	}

	code, _, stderr := h.run("run", "--provider", "openai", "--repeat", "1",
		"--question-id", "", "--dry-run")
	if code != ExitConfig {
		t.Fatalf("empty --question-id = %d, want %d: %s", code, ExitConfig, stderr)
	}
}
