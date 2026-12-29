package cli

import (
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// issue #22: one stage carried two question set versions, so the report averaged
// both sets and the file name named a single hash. These fixtures import two sets
// into the same smoke stage, the way the issue's site reassigned `smoke` to the
// new set (D32).

const questionSetFilterV100 = `set_version: "1.0.0"
site_id: demo
own_domain: example.shop
market: ja-JP
brand_terms:
  - Example
questions:
  - { id: Q01, text: "THCVとTHCの違いは？", category: comparison }
  - { id: Q02, text: "THCHとは何ですか？", category: definition }
stages:
  smoke:
    runs_per_question: 1
    question_ids: [Q01, Q02]
`

const questionSetFilterV110 = `set_version: "1.1.0"
site_id: demo
own_domain: example.shop
market: ja-JP
brand_terms:
  - Example
questions:
  - { id: Q01, text: "THCVとTHCの違いは？", category: comparison }
stages:
  smoke:
    runs_per_question: 1
    question_ids: [Q01]
`

// questionSetHashes are the recorded hashes of the two fixture sets. The first set
// has two smoke runs, the second one, so a report tells them apart by its n.
type questionSetHashes struct {
	first  string
	second string
}

// hashPrefixes returns the twelve-character values the report name and the
// conditions table print.
func (h questionSetHashes) hashPrefixes() (string, string) {
	return h.first[:12], h.second[:12]
}

func importSet(t *testing.T, h *harness, content string) {
	t.Helper()
	path := writeQuestionSet(t, h, content)
	if code, _, stderr := h.run("questions", "import", "--file", path); code != ExitOK {
		t.Fatalf("questions import = %d: %s", code, stderr)
	}
}

func runOpenAI(t *testing.T, h *harness, args ...string) {
	t.Helper()
	if code, _, stderr := h.run(append([]string{"run"}, args...)...); code != ExitOK {
		t.Fatalf("run %v = %d: %s", args, code, stderr)
	}
}

func runSetSHA(t *testing.T, h *harness, version string) string {
	t.Helper()
	query := h.query("SELECT question_set_sha256 FROM runs WHERE question_set_version = '" + version + "' LIMIT 1")
	defer query.close()
	return query.text()
}

// importMixedStage records 1.0.0 (Q01, Q02) and 1.1.0 (Q01) into the same smoke
// stage: three runs in one group, three conditions of evidence. This is the issue's
// setup: one stage name reused after the question set changed.
func importMixedStage(t *testing.T, h *harness) questionSetHashes {
	t.Helper()
	importSet(t, h, questionSetFilterV100)
	runOpenAI(t, h, "--provider", "openai", "--stage", "smoke", "--repeat", "1", "--yes")
	importSet(t, h, questionSetFilterV110)
	runOpenAI(t, h, "--provider", "openai", "--stage", "smoke", "--repeat", "1", "--question-id", "Q01",
		"--session", "second", "--yes")
	return questionSetHashes{first: runSetSHA(t, h, "1.0.0"), second: runSetSHA(t, h, "1.1.0")}
}

// The same fixture spread over two days, so compare and trends have a second
// period: 1.1.0 was measured on both days, 1.0.0 only on the first.
func importMixedStageOverTwoDays(t *testing.T, h *harness) questionSetHashes {
	t.Helper()
	day1 := time.Date(2026, 11, 14, 3, 0, 0, 0, time.UTC)
	day2 := time.Date(2026, 11, 15, 3, 0, 0, 0, time.UTC)
	importSet(t, h, questionSetFilterV100)
	runOpenAIAt(t, h, day1, "run", "--provider", "openai", "--stage", "smoke", "--repeat", "1", "--yes")
	importSet(t, h, questionSetFilterV110)
	runOpenAIAt(t, h, day1, "run", "--provider", "openai", "--stage", "smoke", "--repeat", "1",
		"--question-id", "Q01", "--session", "second", "--yes")
	runOpenAIAt(t, h, day2, "run", "--provider", "openai", "--stage", "smoke", "--repeat", "1",
		"--question-id", "Q01", "--session", "third", "--yes")
	return questionSetHashes{first: runSetSHA(t, h, "1.0.0"), second: runSetSHA(t, h, "1.1.0")}
}

func runOpenAIAt(t *testing.T, h *harness, day time.Time, args ...string) {
	t.Helper()
	if code, _, stderr := h.runAt(day, args...); code != ExitOK {
		t.Fatalf("%v = %d: %s", args, code, stderr)
	}
}

type reportRate struct {
	N int `json:"n"`
	D int `json:"d"`
}

type reportGroup struct {
	Provider        string     `json:"provider"`
	Model           string     `json:"model"`
	Stage           string     `json:"stage"`
	RunsTotal       int        `json:"runs_total"`
	CitedOwn        reportRate `json:"cited_own"`
	MixedConditions []string   `json:"mixed_conditions"`
}

type reportConditions struct {
	QuestionSetVersions   []string `json:"question_set_versions"`
	QuestionSetSHA256s    []string `json:"question_set_sha256s"`
	QuestionSetUnrecorded bool     `json:"question_set_unrecorded"`
}

type reportPayload struct {
	Groups     []reportGroup    `json:"groups"`
	Conditions reportConditions `json:"conditions"`
}

func reportJSON(t *testing.T, h *harness, args ...string) reportPayload {
	t.Helper()
	code, stdout, stderr := h.run(append([]string{"report", "--json"}, args...)...)
	if code != ExitOK {
		t.Fatalf("report %v = %d: %s", args, code, stderr)
	}
	var payload reportPayload
	if err := json.Unmarshal([]byte(stdout), &payload); err != nil {
		t.Fatalf("decode report JSON: %v\n%s", err, stdout)
	}
	return payload
}

// T22-1: without a filter the two sets are one group and the mix is named (the
// behaviour the issue reported); with --question-set-version the group is the runs
// of that set alone.
func TestReportFiltersByQuestionSetVersion(t *testing.T) {
	h := newHarness(t)
	hashes := importMixedStage(t, h)

	mixed := reportJSON(t, h, "--period", "2026-11-15", "--stage", "smoke")
	if len(mixed.Groups) != 1 || mixed.Groups[0].RunsTotal != 3 {
		t.Fatalf("unfiltered groups = %+v, want one group of three runs", mixed.Groups)
	}
	if len(mixed.Groups[0].MixedConditions) == 0 {
		t.Fatalf("the mixed group must name the conditions that differ: %+v", mixed.Groups[0])
	}
	if len(mixed.Conditions.QuestionSetVersions) != 2 {
		t.Errorf("unfiltered versions = %v, want both sets", mixed.Conditions.QuestionSetVersions)
	}

	filtered := reportJSON(t, h, "--period", "2026-11-15", "--stage", "smoke",
		"--question-set-version", "1.1.0")
	if len(filtered.Groups) != 1 || filtered.Groups[0].RunsTotal != 1 {
		t.Fatalf("filtered groups = %+v, want the single 1.1.0 run", filtered.Groups)
	}
	if filtered.Groups[0].CitedOwn.D != 1 {
		t.Errorf("cited_own = %+v, want a denominator of one run", filtered.Groups[0].CitedOwn)
	}
	if len(filtered.Groups[0].MixedConditions) != 0 {
		t.Errorf("a filtered group is one measurement: %v", filtered.Groups[0].MixedConditions)
	}
	if got := filtered.Conditions.QuestionSetVersions; len(got) != 1 || got[0] != "1.1.0" {
		t.Errorf("filtered versions = %v, want only 1.1.0", got)
	}
	if got := filtered.Conditions.QuestionSetSHA256s; len(got) != 1 || got[0] != hashes.second {
		t.Errorf("filtered hashes = %v, want only the 1.1.0 set", got)
	}
}

// T22-2: the hash flag takes the full sha256 or a unique prefix, which is the
// length the report prints.
func TestReportFiltersByQuestionSetSHA256(t *testing.T) {
	h := newHarness(t)
	hashes := importMixedStage(t, h)
	_, secondPrefix := hashes.hashPrefixes()

	for _, value := range []string{hashes.second, secondPrefix, strings.ToUpper(secondPrefix)} {
		filtered := reportJSON(t, h, "--period", "2026-11-15", "--stage", "smoke",
			"--question-set-sha256", value)
		if len(filtered.Groups) != 1 || filtered.Groups[0].RunsTotal != 1 {
			t.Fatalf("--question-set-sha256 %q groups = %+v, want the single 1.1.0 run", value, filtered.Groups)
		}
	}

	// Both flags are ANDed: a version and a hash of different sets match nothing.
	contradiction := reportJSON(t, h, "--period", "2026-11-15", "--stage", "smoke",
		"--question-set-version", "1.1.0", "--question-set-sha256", hashes.first)
	if len(contradiction.Groups) != 0 {
		t.Errorf("contradicting filters returned groups %+v, want none", contradiction.Groups)
	}
}

// T22-3: a filter that matches nothing is the same "no runs" report any other
// filter gives, and its name claims no question set hash.
func TestReportFilterMatchingNothingIsAnUnmeasuredReport(t *testing.T) {
	h := newHarness(t)
	importMixedStage(t, h)

	for _, args := range [][]string{
		{"--question-set-version", "9.9.9"},
		{"--question-set-sha256", "0000000000000000"},
	} {
		payload := reportJSON(t, h, append([]string{"--period", "2026-11-15", "--stage", "smoke"}, args...)...)
		if len(payload.Groups) != 0 {
			t.Errorf("%v returned groups %+v, want none", args, payload.Groups)
		}
		if len(payload.Conditions.QuestionSetSHA256s) != 0 {
			t.Errorf("%v named hashes %v, want none", args, payload.Conditions.QuestionSetSHA256s)
		}
	}

	code, stdout, stderr := h.run("report", "--period", "2026-11-15", "--stage", "smoke",
		"--question-set-version", "9.9.9", "--out", filepath.Join(h.dir, "empty-reports"))
	if code != ExitOK {
		t.Fatalf("report = %d: %s", code, stderr)
	}
	if name := filepath.Base(writtenReportPath(t, stdout)); strings.Contains(name, "qs-") {
		t.Errorf("file name %q claims a question set nothing was measured with", name)
	}
}

// T22-4: an ambiguous prefix stops the command instead of reporting another set.
func TestReportRejectsAnAmbiguousQuestionSetHash(t *testing.T) {
	h := newHarness(t)
	importMixedStage(t, h)
	first := "aaaaaaaa00000000000000000000000000000000000000000000000000000001"
	second := "aaaaaaaa00000000000000000000000000000000000000000000000000000002"
	for version, sha := range map[string]string{"1.0.0": first, "1.1.0": second} {
		write := h.query("UPDATE runs SET question_set_sha256 = '" + sha + "' WHERE question_set_version = '" + version + "'")
		write.exec()
		write.close()
	}

	code, _, stderr := h.run("--json", "report", "--period", "2026-11-15", "--stage", "smoke",
		"--question-set-sha256", "aaaaaaaa")
	if code != ExitConfig {
		t.Fatalf("report = %d, want %d: %s", code, ExitConfig, stderr)
	}
	reason, message := errorReason(t, stderr)
	if reason != "question_set_ambiguous" {
		t.Errorf("reason = %q, want question_set_ambiguous", reason)
	}
	for _, want := range []string{first, second} {
		if !strings.Contains(message, want) {
			t.Errorf("message = %q, want the candidate %s", message, want)
		}
	}
}

// errorReason reads the JSON error document the CLI writes as the last stderr line
// under --json.
func errorReason(t *testing.T, stderr string) (reason, message string) {
	t.Helper()
	lines := strings.Split(strings.TrimSpace(stderr), "\n")
	var payload struct {
		Error struct {
			Reason  string `json:"reason"`
			Message string `json:"message"`
		} `json:"error"`
	}
	if err := json.Unmarshal([]byte(lines[len(lines)-1]), &payload); err != nil {
		t.Fatalf("the last stderr line is not the JSON error document: %v\n%s", err, stderr)
	}
	return payload.Error.Reason, payload.Error.Message
}

// T22-4 (the other direction): a value that cannot be a hash is refused, so a
// version passed to the hash flag does not become a silent empty report.
func TestReportRejectsAValueThatCannotBeAHash(t *testing.T) {
	h := newHarness(t)
	h.importQuestions()

	for _, value := range []string{"abc", "1.1.0", "zzzzzzzz"} {
		code, _, stderr := h.run("--json", "report", "--period", "2026-11-15", "--question-set-sha256", value)
		if code != ExitConfig {
			t.Fatalf("--question-set-sha256 %q = %d, want %d: %s", value, code, ExitConfig, stderr)
		}
		if reason, _ := errorReason(t, stderr); reason != "usage" {
			t.Errorf("--question-set-sha256 %q reason = %q, want usage", value, reason)
		}
	}
}

// T22-5: the file name names every question set the report aggregated, and a
// filtered report names the one set it holds.
func TestReportFileNameListsEveryQuestionSetItAggregated(t *testing.T) {
	h := newHarness(t)
	hashes := importMixedStage(t, h)
	firstPrefix, secondPrefix := hashes.hashPrefixes()

	code, stdout, stderr := h.run("report", "--period", "2026-11-15", "--stage", "smoke")
	if code != ExitOK {
		t.Fatalf("report = %d: %s", code, stderr)
	}
	name := filepath.Base(writtenReportPath(t, stdout))
	for _, want := range []string{firstPrefix, secondPrefix} {
		if !strings.Contains(name, want) {
			t.Errorf("file name %q does not name the hash %s it aggregated", name, want)
		}
	}

	code, stdout, stderr = h.run("report", "--period", "2026-11-15", "--stage", "smoke",
		"--question-set-version", "1.1.0")
	if code != ExitOK {
		t.Fatalf("filtered report = %d: %s", code, stderr)
	}
	filtered := filepath.Base(writtenReportPath(t, stdout))
	if !strings.Contains(filtered, secondPrefix) || strings.Contains(filtered, firstPrefix) {
		t.Errorf("filtered file name %q must name only the 1.1.0 hash %s", filtered, secondPrefix)
	}
}

// T22-5 (the unrecorded case): a run that named no question set is not the set the
// other runs name, so the report says so and the file name says so instead of
// folding it into the one hash.
func TestReportNamesRunsWithoutAQuestionSet(t *testing.T) {
	h := newHarness(t)
	// Questions added one at a time leave no question_sets row, so the run belongs
	// to a measurement whose set was never recorded.
	if code, _, stderr := h.run("questions", "add", "--id", "Q01", "--text", "THCVとTHCの違いは？",
		"--category", "definition"); code != ExitOK {
		t.Fatalf("questions add = %d: %s", code, stderr)
	}
	runOpenAI(t, h, "--provider", "openai", "--stage", "smoke", "--repeat", "1", "--yes")
	importSet(t, h, questionSetFilterV110)
	runOpenAI(t, h, "--provider", "openai", "--stage", "smoke", "--repeat", "1",
		"--session", "second", "--yes")

	payload := reportJSON(t, h, "--period", "2026-11-15", "--stage", "smoke")
	if !payload.Conditions.QuestionSetUnrecorded {
		t.Errorf("question_set_unrecorded = false, want true for a run without a set")
	}
	if len(payload.Groups) != 1 || payload.Groups[0].RunsTotal != 2 {
		t.Fatalf("groups = %+v, want the two smoke runs", payload.Groups)
	}
	if len(payload.Conditions.QuestionSetSHA256s) != 1 {
		t.Fatalf("question_set_sha256s = %v, want only the imported set", payload.Conditions.QuestionSetSHA256s)
	}

	code, stdout, stderr := h.run("report", "--period", "2026-11-15", "--stage", "smoke")
	if code != ExitOK {
		t.Fatalf("report = %d: %s", code, stderr)
	}
	name := filepath.Base(writtenReportPath(t, stdout))
	secondPrefix := payload.Conditions.QuestionSetSHA256s[0][:12]
	if !strings.Contains(name, "qs-"+secondPrefix+"+unrecorded") {
		t.Errorf("file name %q must name the set and the unrecorded runs", name)
	}
}

// writtenReportPath reads the "report: <path>" line report prints.
func writtenReportPath(t *testing.T, stdout string) string {
	t.Helper()
	for _, line := range strings.Split(stdout, "\n") {
		if path, ok := strings.CutPrefix(line, "report: "); ok {
			return strings.TrimSpace(path)
		}
	}
	t.Fatalf("no report path in:\n%s", stdout)
	return ""
}

// T22-6: the report's own mixed-conditions warning says how to read one set, and
// only when a question set is what differs.
func TestReportMixedConditionsHintPointsAtTheQuestionSetFlags(t *testing.T) {
	h := newHarness(t)
	importMixedStage(t, h)

	code, stdout, stderr := h.run("report", "--period", "2026-11-15", "--stage", "smoke", "--stdout")
	if code != ExitOK {
		t.Fatalf("report = %d: %s", code, stderr)
	}
	if !strings.Contains(stdout, "--question-set-sha256") || !strings.Contains(stdout, "--question-set-version") {
		t.Errorf("a question-set mix must point at the narrowing flags:\n%s", stdout)
	}

	// A tool_version change alone is not a question-set mix, so the hint stays out
	// of a report whose group differs by something else. The 1.0.0 set has two runs,
	// so one of them can carry a different normaliser version.
	if code, _, stderr := h.run("report", "--period", "2026-11-15", "--stage", "smoke",
		"--question-set-version", "1.1.0", "--stdout"); code != ExitOK {
		t.Fatalf("filtered report = %d: %s", code, stderr)
	}
	update := h.query(`UPDATE runs SET tool_version = '9.9.9+norm3' WHERE id = (SELECT MAX(id) FROM runs WHERE question_set_version = '1.0.0')`)
	update.exec()
	update.close()
	code, mixedTool, stderr := h.run("report", "--period", "2026-11-15", "--stage", "smoke",
		"--question-set-version", "1.0.0", "--stdout")
	if code != ExitOK {
		t.Fatalf("report = %d: %s", code, stderr)
	}
	if !strings.Contains(mixedTool, "tool_version:") {
		t.Fatalf("the tool_version mix must still be reported:\n%s", mixedTool)
	}
	if strings.Contains(mixedTool, "--question-set-sha256") {
		t.Errorf("a mix that is not a question set must not print the question-set hint:\n%s", mixedTool)
	}
}

// T22-7: compare narrows both periods, so a stage reassigned to a new set can
// still be compared against its own past.
func TestCompareFiltersBothPeriodsByQuestionSet(t *testing.T) {
	h := newHarness(t)
	importMixedStageOverTwoDays(t, h)

	unfiltered := compareJSON(t, h, "--period", "2026-11-15", "--baseline", "2026-11-14")
	if len(unfiltered) != 1 || unfiltered[0].Reason != "conditions_differ" {
		t.Fatalf("unfiltered rows = %+v, want one conditions_differ row", unfiltered)
	}

	filtered := compareJSON(t, h, "--period", "2026-11-15", "--baseline", "2026-11-14",
		"--question-set-version", "1.1.0")
	if len(filtered) != 1 {
		t.Fatalf("filtered rows = %+v, want one row", filtered)
	}
	if !filtered[0].Comparable || filtered[0].CitedA.D != 1 || filtered[0].CitedB.D != 1 {
		t.Errorf("filtered row = %+v, want two comparable sides of one 1.1.0 run each", filtered[0])
	}
}

type compareRow struct {
	Provider   string     `json:"provider"`
	Reason     string     `json:"reason"`
	Detail     string     `json:"detail"`
	Comparable bool       `json:"comparable"`
	CitedA     reportRate `json:"cited_a"`
	CitedB     reportRate `json:"cited_b"`
}

func compareJSON(t *testing.T, h *harness, args ...string) []compareRow {
	t.Helper()
	code, stdout, stderr := h.run(append([]string{"compare", "--json"}, args...)...)
	if code != ExitOK {
		t.Fatalf("compare %v = %d: %s", args, code, stderr)
	}
	var payload struct {
		Rows []compareRow `json:"rows"`
	}
	if err := json.Unmarshal([]byte(stdout), &payload); err != nil {
		t.Fatalf("decode compare JSON: %v\n%s", err, stdout)
	}
	return payload.Rows
}

// T22-7: trends narrows every bucket, so each bucket's identity is the one set.
func TestTrendsFiltersByQuestionSet(t *testing.T) {
	h := newHarness(t)
	hashes := importMixedStageOverTwoDays(t, h)
	_, secondPrefix := hashes.hashPrefixes()

	code, stdout, stderr := h.run("trends", "--period", "2026-11-14:2026-11-15", "--interval", "daily",
		"--question-set-sha256", secondPrefix, "--json")
	if code != ExitOK {
		t.Fatalf("trends = %d: %s", code, stderr)
	}
	var payload struct {
		Series []struct {
			Points []struct {
				Bucket          string              `json:"bucket"`
				Identities      []map[string]string `json:"identities"`
				MixedConditions []string            `json:"mixed_conditions"`
			} `json:"points"`
		} `json:"series"`
	}
	if err := json.Unmarshal([]byte(stdout), &payload); err != nil {
		t.Fatalf("decode trends JSON: %v\n%s", err, stdout)
	}
	if len(payload.Series) != 1 || len(payload.Series[0].Points) != 2 {
		t.Fatalf("series = %+v, want one group with two daily buckets", payload.Series)
	}
	for _, point := range payload.Series[0].Points {
		if len(point.Identities) != 1 || point.Identities[0]["question_set_sha256"] != hashes.second {
			t.Errorf("bucket %s identities = %+v, want only the 1.1.0 set", point.Bucket, point.Identities)
		}
		if len(point.MixedConditions) != 0 {
			t.Errorf("bucket %s mixed_conditions = %v, want none", point.Bucket, point.MixedConditions)
		}
	}

	// Without the filter the first bucket still mixes both sets.
	code, stdout, stderr = h.run("trends", "--period", "2026-11-14:2026-11-15", "--interval", "daily", "--json")
	if code != ExitOK {
		t.Fatalf("trends = %d: %s", code, stderr)
	}
	if err := json.Unmarshal([]byte(stdout), &payload); err != nil {
		t.Fatalf("decode trends JSON: %v\n%s", err, stdout)
	}
	if len(payload.Series[0].Points[0].MixedConditions) == 0 {
		t.Errorf("the unfiltered first bucket must name the mix: %+v", payload.Series[0].Points[0])
	}
}
