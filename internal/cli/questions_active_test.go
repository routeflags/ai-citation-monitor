package cli

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestQuestionsImportPruneDeactivatesQuestionsOutsideTheNewSet keeps the rows
// and the recorded runs: past runs still reference their question_id, only the
// plan stops including the removed question.
func TestQuestionsImportPruneDeactivatesQuestionsOutsideTheNewSet(t *testing.T) {
	h := newHarness(t)
	code, stdout, stderr := h.run("questions", "import", "--file", filepath.Join("testdata", "questions.yml"))
	if code != ExitOK {
		t.Fatalf("import = %d: %s", code, stderr)
	}
	if strings.Contains(stdout, "deactivated") {
		t.Errorf("a default import must not print the prune counter:\n%s", stdout)
	}
	if code, _, stderr := h.run("run", "--provider", "openai", "--stage", "smoke",
		"--repeat", "1", "--yes"); code != ExitOK {
		t.Fatalf("run = %d: %s", code, stderr)
	}

	onlyQ01 := filepath.Join(h.dir, "only-q01.csv")
	if err := os.WriteFile(onlyQ01, []byte("id,text,category,language\nQ01,THCVとTHCの違いは？,comparison,ja\n"), 0o644); err != nil {
		t.Fatalf("write csv: %v", err)
	}
	code, stdout, stderr = h.run("questions", "import", "--file", onlyQ01, "--prune")
	if code != ExitOK {
		t.Fatalf("prune import = %d: %s", code, stderr)
	}
	if !strings.Contains(stdout, "inserted=0 updated=1 deactivated=1") {
		t.Errorf("stdout does not report the prune:\n%s", stdout)
	}

	kept := h.query("SELECT COUNT(*) FROM questions")
	defer kept.close()
	if got := kept.int64(); got != 2 {
		t.Fatalf("question rows = %d, want 2 (prune must not delete rows)", got)
	}
	q02 := h.query("SELECT active FROM questions WHERE question_key = 'Q02'")
	defer q02.close()
	if got := q02.int64(); got != 0 {
		t.Fatalf("Q02 active = %d, want 0", got)
	}
	runs := h.query("SELECT COUNT(*) FROM runs")
	defer runs.close()
	if got := runs.int64(); got != 2 {
		t.Fatalf("runs = %d, want 2 (history stays)", got)
	}

	code, stdout, stderr = h.run("questions", "list")
	if code != ExitOK {
		t.Fatalf("questions list = %d: %s", code, stderr)
	}
	if strings.Contains(stdout, "Q02") {
		t.Errorf("questions list hides inactive questions by default:\n%s", stdout)
	}
	code, stdout, stderr = h.run("questions", "list", "--all")
	if code != ExitOK {
		t.Fatalf("questions list --all = %d: %s", code, stderr)
	}
	for _, want := range []string{"Q01", "Q02", "active", "true", "false", "inactive: 1"} {
		if !strings.Contains(stdout, want) {
			t.Errorf("questions list --all does not contain %q:\n%s", want, stdout)
		}
	}

	code, stdout, stderr = h.run("run", "--provider", "openai", "--repeat", "1", "--dry-run")
	if code != ExitOK {
		t.Fatalf("dry-run = %d: %s", code, stderr)
	}
	if !strings.Contains(stdout, "questions: 1") {
		t.Errorf("the inactive question was still planned:\n%s", stdout)
	}
	code, _, stderr = h.run("run", "--provider", "openai", "--repeat", "1",
		"--question-id", "Q02", "--dry-run")
	if code != ExitConfig {
		t.Fatalf("--question-id on an inactive question = %d, want %d: %s", code, ExitConfig, stderr)
	}

	code, stdout, stderr = h.run("verify")
	if code != ExitOK {
		t.Fatalf("verify = %d: %s\n%s", code, stderr, stdout)
	}
	if !strings.Contains(stdout, "self-consistent") {
		t.Errorf("pruning must not break the recorded evidence:\n%s", stdout)
	}
}

// TestQuestionsImportPruneRejectsStageSubset refuses a prune that only imports a
// stage: it would deactivate every question of the other stages.
func TestQuestionsImportPruneRejectsStageSubset(t *testing.T) {
	h := newHarness(t)
	h.importQuestions()
	active := h.query("SELECT COUNT(*) FROM questions WHERE active = 1")
	defer active.close()

	code, _, stderr := h.run("questions", "import", "--file", filepath.Join("testdata", "questions.yml"),
		"--prune", "--stage", "smoke")
	if code != ExitConfig {
		t.Fatalf("import --prune --stage = %d, want %d: %s", code, ExitConfig, stderr)
	}
	if !strings.Contains(stderr, "--prune cannot be combined with --stage") {
		t.Errorf("the error should explain the conflict: %s", stderr)
	}
	if got := active.int64(); got != 2 {
		t.Fatalf("active questions = %d, want 2 (nothing changed)", got)
	}
}

// TestQuestionsDeactivateAndActivate drives the single-question commands:
// idempotent, scoped by question key, and reactivated by an import that
// includes the question again.
func TestQuestionsDeactivateAndActivate(t *testing.T) {
	h := newHarness(t)
	h.importQuestions()

	code, stdout, stderr := h.run("questions", "deactivate", "Q02")
	if code != ExitOK {
		t.Fatalf("deactivate = %d: %s", code, stderr)
	}
	if !strings.Contains(stdout, "question: Q02 active=false changed=true") {
		t.Errorf("deactivate output:\n%s", stdout)
	}
	code, stdout, stderr = h.run("questions", "deactivate", "Q02")
	if code != ExitOK {
		t.Fatalf("second deactivate = %d: %s", code, stderr)
	}
	if !strings.Contains(stdout, "active=false changed=false") {
		t.Errorf("deactivate must be idempotent:\n%s", stdout)
	}

	code, stdout, stderr = h.run("run", "--provider", "openai", "--repeat", "1", "--dry-run")
	if code != ExitOK {
		t.Fatalf("dry-run = %d: %s", code, stderr)
	}
	if !strings.Contains(stdout, "questions: 1") {
		t.Errorf("a deactivated question must not be planned:\n%s", stdout)
	}

	code, stdout, stderr = h.run("--json", "questions", "deactivate", "Q01")
	if code != ExitOK {
		t.Fatalf("deactivate --json = %d: %s", code, stderr)
	}
	var document map[string]any
	if err := json.Unmarshal([]byte(stdout), &document); err != nil {
		t.Fatalf("deactivate --json is not JSON: %v\n%s", err, stdout)
	}
	if document["question_key"] != "Q01" || document["active"] != false || document["changed"] != true {
		t.Errorf("deactivate JSON = %v", document)
	}

	code, stdout, stderr = h.run("questions", "activate", "Q02")
	if code != ExitOK {
		t.Fatalf("activate = %d: %s", code, stderr)
	}
	if !strings.Contains(stdout, "question: Q02 active=true changed=true") {
		t.Errorf("activate output:\n%s", stdout)
	}

	code, _, stderr = h.run("questions", "deactivate", "Q99")
	if code != ExitConfig {
		t.Fatalf("deactivate unknown = %d, want %d: %s", code, ExitConfig, stderr)
	}
	if !strings.Contains(stderr, "Q99") {
		t.Errorf("the error must name the unknown id: %s", stderr)
	}

	// Re-importing a set that includes a deactivated question activates it
	// again: the set declares the question.
	code, _, stderr = h.run("questions", "deactivate", "Q02")
	if code != ExitOK {
		t.Fatalf("deactivate before reimport = %d: %s", code, stderr)
	}
	if code, _, stderr := h.run("questions", "import", "--file", filepath.Join("testdata", "questions.csv")); code != ExitOK {
		t.Fatalf("reimport = %d: %s", code, stderr)
	}
	q02 := h.query("SELECT active FROM questions WHERE question_key = 'Q02'")
	defer q02.close()
	if got := q02.int64(); got != 1 {
		t.Fatalf("Q02 active after reimport = %d, want 1", got)
	}
}
