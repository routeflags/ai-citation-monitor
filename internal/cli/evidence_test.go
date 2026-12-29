package cli

import (
	"encoding/csv"
	"encoding/json"
	"strings"
	"testing"
)

const openAIAnswerText = "Example runs the glossary. Rival also has a page."

func runOpenAISmoke(t *testing.T, h *harness, extra ...string) {
	t.Helper()
	args := append([]string{"run", "--provider", "openai", "--stage", "smoke", "--repeat", "1", "--yes"}, extra...)
	code, stdout, stderr := h.run(args...)
	if code != ExitOK {
		t.Fatalf("run = %d: %s\n%s", code, stderr, stdout)
	}
}

// TestExportDefaultKeepsAnswerAndQueriesOut pins the existing export contract:
// answer text and search queries are absent unless explicitly requested (D19,
// D31).
func TestExportDefaultKeepsAnswerAndQueriesOut(t *testing.T) {
	h := newHarness(t)
	h.importQuestions()
	runOpenAISmoke(t, h)

	for _, format := range []string{"jsonl", "json"} {
		code, stdout, stderr := h.run("export", "--format", format)
		if code != ExitOK {
			t.Fatalf("export %s = %d: %s", format, code, stderr)
		}
		for _, field := range []string{`"answer_text"`, `"body_stored"`, `"search_queries"`} {
			if strings.Contains(stdout, field) {
				t.Errorf("default export %s must not contain %s:\n%s", format, field, stdout)
			}
		}
	}
	code, stdout, stderr := h.run("export", "--format", "csv")
	if code != ExitOK {
		t.Fatalf("export csv = %d: %s", code, stderr)
	}
	header := strings.Split(strings.TrimSpace(stdout), "\n")[0]
	for _, column := range []string{"answer_text", "body_stored", "search_queries"} {
		if strings.Contains(header, column) {
			t.Errorf("default csv header must not contain %s:\n%s", column, header)
		}
	}
}

// firstJSONLRow decodes the first line of a JSONL export.
func firstJSONLRow(t *testing.T, stdout string) map[string]any {
	t.Helper()
	lines := strings.Split(strings.TrimSpace(stdout), "\n")
	if len(lines) == 0 || lines[0] == "" {
		t.Fatalf("JSONL export is empty")
	}
	var row map[string]any
	if err := json.Unmarshal([]byte(lines[0]), &row); err != nil {
		t.Fatalf("JSONL line is not JSON: %v\n%s", err, lines[0])
	}
	return row
}

// TestExportWithAnswerIncludesAnswerText checks --with-answer adds only the
// answer text and body_stored, not the search queries.
func TestExportWithAnswerIncludesAnswerText(t *testing.T) {
	h := newHarness(t)
	h.importQuestions()
	runOpenAISmoke(t, h)

	code, stdout, stderr := h.run("export", "--format", "jsonl", "--with-answer")
	if code != ExitOK {
		t.Fatalf("export --with-answer = %d: %s", code, stderr)
	}
	lines := strings.Split(strings.TrimSpace(stdout), "\n")
	if len(lines) != 2 {
		t.Fatalf("jsonl lines = %d, want 2", len(lines))
	}
	for _, line := range lines {
		var row map[string]any
		if err := json.Unmarshal([]byte(line), &row); err != nil {
			t.Fatalf("jsonl line is not JSON: %v\n%s", err, line)
		}
		if row["answer_text"] != openAIAnswerText || row["body_stored"] != true {
			t.Errorf("answer evidence = %v / %v", row["answer_text"], row["body_stored"])
		}
		if _, ok := row["search_queries"]; ok {
			t.Errorf("--with-answer must not add search_queries: %s", line)
		}
	}
}

// TestExportWithQueriesIncludesSearchQueries checks the query flag alone and
// combined with the answer flag.
func TestExportWithQueriesIncludesSearchQueries(t *testing.T) {
	h := newHarness(t)
	h.importQuestions()
	runOpenAISmoke(t, h)

	code, stdout, stderr := h.run("export", "--format", "jsonl", "--with-answer", "--with-queries")
	if code != ExitOK {
		t.Fatalf("export --with-answer --with-queries = %d: %s", code, stderr)
	}
	row := firstJSONLRow(t, stdout)
	queries, ok := row["search_queries"].([]any)
	if !ok || len(queries) != 1 || queries[0] != "example glossary" {
		t.Errorf("search_queries = %v, want [example glossary]", row["search_queries"])
	}

	code, stdout, stderr = h.run("export", "--format", "jsonl", "--with-queries")
	if code != ExitOK {
		t.Fatalf("export --with-queries = %d: %s", code, stderr)
	}
	row = firstJSONLRow(t, stdout)
	if _, ok := row["answer_text"]; ok {
		t.Errorf("--with-queries must not add answer_text: %v", row)
	}
	if row["body_stored"] != true {
		t.Errorf("body_stored = %v, want true", row["body_stored"])
	}
}

// TestExportCSVWithEvidenceAppendsColumns checks the CSV column contract when
// the evidence flags are passed.
func TestExportCSVWithEvidenceAppendsColumns(t *testing.T) {
	h := newHarness(t)
	h.importQuestions()
	runOpenAISmoke(t, h)

	code, stdout, stderr := h.run("export", "--format", "csv", "--with-answer", "--with-queries")
	if code != ExitOK {
		t.Fatalf("export csv evidence = %d: %s", code, stderr)
	}
	records, err := csv.NewReader(strings.NewReader(stdout)).ReadAll()
	if err != nil {
		t.Fatalf("csv export is not CSV: %v\n%s", err, stdout)
	}
	index := map[string]int{}
	for i, column := range records[0] {
		index[column] = i
	}
	for _, column := range []string{"answer_text", "search_queries", "body_stored"} {
		if _, ok := index[column]; !ok {
			t.Fatalf("csv header is missing %s: %v", column, records[0])
		}
	}
	first := records[1]
	if first[index["answer_text"]] != openAIAnswerText {
		t.Errorf("csv answer_text = %q", first[index["answer_text"]])
	}
	if first[index["search_queries"]] != `["example glossary"]` {
		t.Errorf("csv search_queries = %q", first[index["search_queries"]])
	}
	if first[index["body_stored"]] != "true" {
		t.Errorf("csv body_stored = %q", first[index["body_stored"]])
	}
}

// showRunID returns the first recorded run id and its question key.
func showRunID(t *testing.T, h *harness) (int64, string) {
	t.Helper()
	id := h.query("SELECT MIN(id) FROM runs")
	defer id.close()
	key := h.query("SELECT q.question_key FROM runs r JOIN questions q ON q.id = r.question_id WHERE r.id = 1")
	defer key.close()
	return id.int64(), key.text()
}

// TestShowHumanOutput checks the human view of aicm show --run.
func TestShowHumanOutput(t *testing.T) {
	h := newHarness(t)
	h.importQuestions()
	runOpenAISmoke(t, h)
	_, questionKey := showRunID(t, h)

	code, stdout, stderr := h.run("show", "--run", "1")
	if code != ExitOK {
		t.Fatalf("show = %d: %s", code, stderr)
	}
	for _, want := range []string{
		"question:", questionKey, "openai", "gpt-test", "stage=smoke",
		openAIAnswerText, "example glossary",
		"https://example.shop/guide", "citations: 2",
		"input_tokens=1000", "output_tokens=500", "total_tokens=1500", "tool_calls=1",
	} {
		if !strings.Contains(stdout, want) {
			t.Errorf("show does not contain %q:\n%s", want, stdout)
		}
	}
}

// TestShowJSONOutput checks the JSON view: the export row plus total_tokens.
func TestShowJSONOutput(t *testing.T) {
	h := newHarness(t)
	h.importQuestions()
	runOpenAISmoke(t, h)
	runID, questionKey := showRunID(t, h)

	code, stdout, stderr := h.run("--json", "show", "--run", "1")
	if code != ExitOK {
		t.Fatalf("show --json = %d: %s", code, stderr)
	}
	var document map[string]any
	if err := json.Unmarshal([]byte(stdout), &document); err != nil {
		t.Fatalf("show --json is not JSON: %v\n%s", err, stdout)
	}
	if document["run_id"] != float64(runID) || document["question_key"] != questionKey {
		t.Errorf("run id / question = %v / %v", document["run_id"], document["question_key"])
	}
	if document["provider"] != "openai" || document["model"] != "gpt-test" {
		t.Errorf("provider/model = %v / %v", document["provider"], document["model"])
	}
	if document["answer_text"] != openAIAnswerText || document["body_stored"] != true {
		t.Errorf("answer evidence = %v / %v", document["answer_text"], document["body_stored"])
	}
	queries, ok := document["search_queries"].([]any)
	if !ok || len(queries) != 1 || queries[0] != "example glossary" {
		t.Errorf("search_queries = %v", document["search_queries"])
	}
	citations, ok := document["citations"].([]any)
	if !ok || len(citations) != 2 {
		t.Errorf("citations = %v", document["citations"])
	}
	for _, field := range []string{"input_tokens", "output_tokens", "total_tokens", "tool_calls"} {
		if _, ok := document[field]; !ok {
			t.Errorf("show --json is missing %s: %s", field, stdout)
		}
	}
}

// TestShowRejectsInvalidRunIDs checks the argument errors of show.
func TestShowRejectsInvalidRunIDs(t *testing.T) {
	h := newHarness(t)
	h.importQuestions()
	runOpenAISmoke(t, h)

	for _, args := range [][]string{
		{"show", "--run", "999"},
		{"show", "--run", "0"},
		{"show"},
	} {
		code, _, stderr := h.run(args...)
		if code != ExitConfig {
			t.Fatalf("%v = %d, want %d: %s", args, code, ExitConfig, stderr)
		}
	}
}

// TestShowAndExportHashOnlyRunSayTheBodyWasNotStored keeps hash-only readable:
// an empty body is a choice, not "no queries were sent".
func TestShowAndExportHashOnlyRunSayTheBodyWasNotStored(t *testing.T) {
	h := newHarness(t)
	h.importQuestions()
	runOpenAISmoke(t, h, "--store", "hash-only")

	code, stdout, stderr := h.run("export", "--format", "jsonl", "--with-answer", "--with-queries")
	if code != ExitOK {
		t.Fatalf("export = %d: %s", code, stderr)
	}
	var row map[string]any
	if err := json.Unmarshal([]byte(strings.Split(strings.TrimSpace(stdout), "\n")[0]), &row); err != nil {
		t.Fatalf("jsonl line is not JSON: %v", err)
	}
	if row["body_stored"] != false {
		t.Errorf("body_stored = %v, want false", row["body_stored"])
	}
	if row["answer_text"] != "" {
		t.Errorf("answer_text = %v, want empty", row["answer_text"])
	}
	if queries, ok := row["search_queries"].([]any); !ok || len(queries) != 0 {
		t.Errorf("search_queries = %v, want []", row["search_queries"])
	}

	code, stdout, stderr = h.run("show", "--run", "1")
	if code != ExitOK {
		t.Fatalf("show = %d: %s", code, stderr)
	}
	if !strings.Contains(stdout, "not stored: recorded hash-only") {
		t.Errorf("show must say the body was not stored:\n%s", stdout)
	}
}

// TestShowKeepsAFailedRunReadable checks a recorded failure still opens and
// names its error code.
func TestShowKeepsAFailedRunReadable(t *testing.T) {
	h := newHarness(t)
	h.importQuestions()
	h.openaiBody = openAIInvalidKey
	h.openaiStatus = 401
	if code, _, stderr := h.run("run", "--provider", "openai", "--repeat", "1", "--yes"); code != ExitAPI {
		t.Fatalf("run = %d, want %d: %s", code, ExitAPI, stderr)
	}

	code, stdout, stderr := h.run("show", "--run", "1")
	if code != ExitOK {
		t.Fatalf("show = %d: %s", code, stderr)
	}
	for _, want := range []string{"status:", "error", "invalid_api_key"} {
		if !strings.Contains(stdout, want) {
			t.Errorf("show of a failed run does not contain %q:\n%s", want, stdout)
		}
	}
}

func TestSearchQueriesDispatchUsesEachProviderParser(t *testing.T) {
	cases := []struct {
		provider string
		raw      string
		want     string
	}{
		{"openai", `{"output":[{"type":"web_search_call","action":{"queries":["q-openai"]}}]}`, "q-openai"},
		{"gemini", `{"candidates":[{"groundingMetadata":{"webSearchQueries":["q-gemini"]}}]}`, "q-gemini"},
		{"anthropic", `{"content":[{"type":"server_tool_use","name":"web_search","input":{"query":"q-anthropic"}}]}`, "q-anthropic"},
		{"perplexity", `{"output":[{"type":"search_results","queries":["q-perplexity"]}]}`, "q-perplexity"},
		{"grok", `{"output":[{"type":"web_search_call","action":{"query":"q-grok"}}]}`, "q-grok"},
	}
	for _, tc := range cases {
		got := searchQueriesFor(tc.provider, []byte(tc.raw))
		if len(got) != 1 || got[0] != tc.want {
			t.Errorf("searchQueriesFor(%s) = %v, want [%s]", tc.provider, got, tc.want)
		}
	}
	if got := searchQueriesFor("unknown", []byte(`{}`)); got != nil {
		t.Errorf("unknown provider = %v, want nil", got)
	}
}
