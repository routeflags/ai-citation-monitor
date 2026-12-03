package cli

import (
	"bytes"
	"encoding/binary"
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/routeflags/ai-citation-monitor/internal/config"
	"github.com/routeflags/ai-citation-monitor/internal/dotenv"
	"github.com/routeflags/ai-citation-monitor/internal/question"
)

// initFixture drives init against a fresh directory. Interactive runs are
// invoked through runInitMode(..., true), so the test does not need a
// pseudo-terminal and the production decision (stdin is a terminal) stays in
// runInit.
type initFixture struct {
	t             *testing.T
	dir           string
	configPath    string
	dbPath        string
	questionsPath string
	app           *App
	input         string
	out           bytes.Buffer
	errOut        bytes.Buffer
}

func newInitFixture(t *testing.T) *initFixture {
	t.Helper()
	dir := t.TempDir()
	f := &initFixture{
		t:             t,
		dir:           dir,
		configPath:    filepath.Join(dir, "aicm.toml"),
		dbPath:        filepath.Join(dir, "measurements", "aicm.db"),
		questionsPath: filepath.Join(dir, "questions.yml"),
	}
	f.app = &App{
		ConfigPath: f.configPath,
		Out:        &f.out,
		Err:        &f.errOut,
		In:         strings.NewReader(""),
		Now:        func() time.Time { return time.Date(2026, 12, 3, 3, 0, 0, 0, time.UTC) },
	}
	return f
}

func (f *initFixture) runInteractive(opts initOptions) error {
	f.t.Helper()
	f.out.Reset()
	f.errOut.Reset()
	f.app.Out = &f.out
	f.app.Err = &f.errOut
	f.app.In = strings.NewReader(f.input)
	return f.app.runInitMode(f.app.initCommand(), opts, true)
}

func (f *initFixture) runCLI(args ...string) (int, string, string) {
	f.t.Helper()
	var out, errOut bytes.Buffer
	f.app.Out = &out
	f.app.Err = &errOut
	f.app.In = strings.NewReader("")
	code := f.app.Run(append([]string{"--config", f.configPath}, args...))
	return code, out.String(), errOut.String()
}

func (f *initFixture) count(query string) int64 {
	f.t.Helper()
	db, err := openForTest(f.dbPath)
	if err != nil {
		f.t.Fatalf("open db: %v", err)
	}
	handle := &sqlHandle{t: f.t, db: db, query: query}
	defer handle.close()
	return handle.int64()
}

// The Wiki is the fictional example. It must be printed as an example, not as
// a default, and pressing Enter at every prompt must never save it.
func TestInitPromptShowsExamplesSeparatelyFromDefaults(t *testing.T) {
	var out, errOut bytes.Buffer
	app := &App{
		Out: &out,
		Err: &errOut,
		In: strings.NewReader(strings.Join([]string{
			"my-wiki", "my.example.org", "My Wiki", "", "", "", "", "",
		}, "\n") + "\n"),
	}
	cfg := &config.Config{}
	cfg.ApplyDefaults()

	answers, err := app.prompt(cfg, false)
	if err != nil {
		t.Fatalf("prompt: %v", err)
	}
	if len(answers.Questions) != 0 {
		t.Fatalf("entered questions = %d, want 0 (the question text was left blank)", len(answers.Questions))
	}
	if cfg.SiteID != "my-wiki" || cfg.OwnDomain != "my.example.org" || cfg.SiteName != "My Wiki" {
		t.Fatalf("entered site fields = %q / %q / %q", cfg.SiteID, cfg.OwnDomain, cfg.SiteName)
	}
	if len(cfg.BrandTerms) != 0 || len(cfg.Competitors) != 0 {
		t.Errorf("the brand/competitor examples were saved on Enter: brand=%v competitors=%v",
			cfg.BrandTerms, cfg.Competitors)
	}
	if cfg.Market != config.DefaultMarket || cfg.DB != config.DefaultDBPath {
		t.Errorf("defaults after Enter = market %q, db %q; want %q / %q",
			cfg.Market, cfg.DB, config.DefaultMarket, config.DefaultDBPath)
	}
	if cfg.SiteID == exampleSiteID || cfg.OwnDomain == exampleOwnDomain {
		t.Errorf("the fictional example was saved as a real value")
	}

	prompts := errOut.String()
	for _, want := range []string{
		"site_id (e.g. example-wiki)",
		"own_domain (e.g. wiki.example.org)",
		"site name (e.g. Example Wiki)",
		"market [ja-JP]",
		"brand terms (e.g. Example Wiki,Example)",
		"competitor domains (e.g. reference.example)",
		"database path [measurements/aicm.db]",
		"Initial question set (optional)",
		"question 1 text (e.g. What is the main topic covered by Example Wiki?)",
	} {
		if !strings.Contains(prompts, want) {
			t.Errorf("prompt output does not contain %q:\n%s", want, prompts)
		}
	}
	if strings.Contains(prompts, "site_id [example-wiki]") {
		t.Error("the example is shown as a default; it must only be shown as (e.g. ...)")
	}
}

func TestInitPromptReasksAnUnknownCategory(t *testing.T) {
	var out, errOut bytes.Buffer
	app := &App{
		Out: &out,
		Err: &errOut,
		In: strings.NewReader(strings.Join([]string{
			"wiki", "wiki.example.org", "Wiki", "", "", "", "",
			"What is Example Wiki?", "bogus", "definition", "",
		}, "\n") + "\n"),
	}
	cfg := &config.Config{}
	cfg.ApplyDefaults()
	answers, err := app.prompt(cfg, false)
	if err != nil {
		t.Fatalf("prompt: %v", err)
	}
	if len(answers.Questions) != 1 || answers.Questions[0].Category != "definition" {
		t.Fatalf("questions = %+v, want one definition question after the re-ask", answers.Questions)
	}
	if !strings.Contains(errOut.String(), "question 1 category [definition]") {
		t.Errorf("the category prompt does not present its default:\n%s", errOut.String())
	}
	if !strings.Contains(errOut.String(), "category must be one of:") {
		t.Errorf("no re-ask message:\n%s", errOut.String())
	}
}

func TestInitInteractiveCreatesAndImportsTheQuestionSet(t *testing.T) {
	f := newInitFixture(t)
	f.input = strings.Join([]string{
		"example-wiki", "wiki.example.org", "Example Wiki", "ja-JP",
		"Example Wiki,Example", "reference.example", f.dbPath,
		"What is the main topic covered by Example Wiki?", "definition",
		"What kinds of articles does Example Wiki cover?", "list",
		"",
	}, "\n") + "\n"
	if err := f.runInteractive(initOptions{}); err != nil {
		t.Fatalf("interactive init: %v\nstderr:\n%s", err, f.errOut.String())
	}
	cfg := assertInitConfig(t, f)
	assertGeneratedQuestionSet(t, f, cfg)
	assertStoredQuestionSet(t, f)
	assertInitOutputAndCLI(t, f)
}

// assertInitConfig checks the configuration init wrote from the entered values.
func assertInitConfig(t *testing.T, f *initFixture) *config.Config {
	t.Helper()
	cfg, _, err := config.Load(f.configPath)
	if err != nil {
		t.Fatalf("load config: %v", err)
	}
	for _, check := range []struct{ name, got, want string }{
		{"site_id", cfg.SiteID, "example-wiki"},
		{"own_domain", cfg.OwnDomain, "wiki.example.org"},
		{"site_name", cfg.SiteName, "Example Wiki"},
		{"market", cfg.Market, "ja-JP"},
		{"language", cfg.Language, "ja"},
		{"question_set", cfg.QuestionSet, ""},
	} {
		if check.got != check.want {
			t.Errorf("config %s = %q, want %q", check.name, check.got, check.want)
		}
	}
	return cfg
}

// assertGeneratedQuestionSet checks the YAML file on disk: it carries the
// confirmed project fields and passes the strict stage-nesting validation.
func assertGeneratedQuestionSet(t *testing.T, f *initFixture, cfg *config.Config) {
	t.Helper()
	set, err := question.LoadYAML(f.questionsPath)
	if err != nil {
		t.Fatalf("load generated questions: %v", err)
	}
	if problems, warnings := set.Validate(true); len(problems) > 0 {
		t.Errorf("generated set is invalid: %v (warnings: %v)", problems, warnings)
	}
	if set.SiteID != cfg.SiteID || set.OwnDomain != cfg.OwnDomain || set.Market != cfg.Market || set.Language != cfg.Language {
		t.Errorf("generated set header disagrees with the config: %+v", set)
	}
	if set.SetVersion != "1.0.0" {
		t.Errorf("set_version = %q, want 1.0.0", set.SetVersion)
	}
	if len(set.Questions) != 2 {
		t.Fatalf("generated questions = %d, want 2", len(set.Questions))
	}
	if set.Questions[0].Key != "Q01" || set.Questions[0].Category != "definition" || set.Questions[0].Language != "ja" {
		t.Errorf("question 1 = %+v", set.Questions[0])
	}
	for _, stage := range []string{"smoke", "initial"} {
		if got := strings.Join(set.Stages[stage].QuestionIDs, ","); got != "Q01,Q02" {
			t.Errorf("stage %s ids = %q, want Q01,Q02", stage, got)
		}
	}
	if set.BrandTermsStatus != question.BrandTermsStatusProposed {
		t.Errorf("brand_terms_status = %q, want proposed", set.BrandTermsStatus)
	}
	data, err := os.ReadFile(f.questionsPath)
	if err != nil {
		t.Fatalf("read generated questions: %v", err)
	}
	if strings.Contains(string(data), `version: ""`) {
		t.Error("generated YAML carries an empty per-question version")
	}
}

// assertStoredQuestionSet checks the rows init imported: questions, versions,
// the set provenance and no runs (init never calls a provider).
func assertStoredQuestionSet(t *testing.T, f *initFixture) {
	t.Helper()
	for _, check := range []struct {
		name  string
		query string
		want  int64
	}{
		{"questions", "SELECT COUNT(*) FROM questions", 2},
		{"question versions", "SELECT COUNT(*) FROM question_versions", 2},
		{"question sets", "SELECT COUNT(*) FROM question_sets", 1},
		{"proposed question sets", "SELECT COUNT(*) FROM question_sets WHERE brand_terms_status = 'proposed'", 1},
		{"runs", "SELECT COUNT(*) FROM runs", 0},
	} {
		if got := f.count(check.query); got != check.want {
			t.Errorf("stored %s = %d, want %d", check.name, got, check.want)
		}
	}
}

// assertInitOutputAndCLI checks the reported outcome and the two commands the
// acceptance criteria name: questions list and run --dry-run.
func assertInitOutputAndCLI(t *testing.T, f *initFixture) {
	t.Helper()
	if !strings.Contains(f.out.String(), "questions: "+f.questionsPath) {
		t.Errorf("stdout does not name the generated file:\n%s", f.out.String())
	}
	if !strings.Contains(f.out.String(), "inserted=2") {
		t.Errorf("stdout does not report the import:\n%s", f.out.String())
	}

	code, stdout, stderr := f.runCLI("questions", "list")
	if code != ExitOK {
		t.Fatalf("questions list = %d: %s", code, stderr)
	}
	if !strings.Contains(stdout, "Q01") || !strings.Contains(stdout, "Q02") {
		t.Errorf("questions list does not show the imported rows:\n%s", stdout)
	}

	code, stdout, stderr = f.runCLI("run", "--provider", "openai", "--model", "gpt-test", "--dry-run")
	if code != ExitOK {
		t.Fatalf("run --dry-run = %d: %s", code, stderr)
	}
	if !strings.Contains(stdout, "questions: 2") {
		t.Errorf("dry-run does not plan both questions:\n%s", stdout)
	}
}

func TestInitWritesTheGeneratedSetToQuestionsOut(t *testing.T) {
	f := newInitFixture(t)
	custom := filepath.Join(f.dir, "nested", "custom.yml")
	f.input = strings.Join([]string{
		"example-wiki", "wiki.example.org", "Example Wiki", "ja-JP",
		"Example Wiki,Example", "reference.example", f.dbPath,
		"What is the main topic covered by Example Wiki?", "definition", "",
	}, "\n") + "\n"
	if err := f.runInteractive(initOptions{questionsOut: custom}); err != nil {
		t.Fatalf("init --questions-out: %v\n%s", err, f.errOut.String())
	}
	if _, err := os.Stat(custom); err != nil {
		t.Fatalf("--questions-out file was not written: %v", err)
	}
	if _, err := os.Stat(f.questionsPath); !os.IsNotExist(err) {
		t.Errorf("the default questions.yml was written as well: %v", err)
	}
	cfg, _, err := config.Load(f.configPath)
	if err != nil {
		t.Fatalf("load config: %v", err)
	}
	if cfg.QuestionSet != "" {
		t.Errorf("config question_set = %q, want empty (unused and informational)", cfg.QuestionSet)
	}
}

func TestInitSkipDBWritesTheQuestionFileWithoutImporting(t *testing.T) {
	f := newInitFixture(t)
	f.input = strings.Join([]string{
		"example-wiki", "wiki.example.org", "Example Wiki", "", "", "", f.dbPath,
		"What is the main topic covered by Example Wiki?", "definition", "",
	}, "\n") + "\n"
	if err := f.runInteractive(initOptions{skipDB: true}); err != nil {
		t.Fatalf("init --skip-db: %v\n%s", err, f.errOut.String())
	}
	if _, err := os.Stat(f.dbPath); !os.IsNotExist(err) {
		t.Errorf("--skip-db created a database: %v", err)
	}
	set, err := question.LoadYAML(f.questionsPath)
	if err != nil {
		t.Fatalf("questions.yml was not written: %v", err)
	}
	if len(set.Questions) != 1 {
		t.Errorf("generated questions = %d, want 1", len(set.Questions))
	}
	if !strings.Contains(f.out.String(), "written but not imported (--skip-db)") {
		t.Errorf("stdout does not say the file was not imported:\n%s", f.out.String())
	}
	if !strings.Contains(f.out.String(), "aicm init --force --non-interactive --questions-file "+f.questionsPath) {
		t.Errorf("stdout does not give a working recovery for --skip-db:\n%s", f.out.String())
	}
	// The printed recovery must actually create the database and import the set.
	if code, stdout, stderr := f.runCLI("init", "--force", "--non-interactive",
		"--questions-file", f.questionsPath); code != ExitOK {
		t.Fatalf("the printed recovery failed = %d: %s", code, stderr)
	} else if !strings.Contains(stdout, "inserted=1") {
		t.Errorf("the recovery did not import the set:\n%s", stdout)
	}
	if got := f.count("SELECT COUNT(*) FROM questions"); got != 1 {
		t.Errorf("questions after the recovery = %d, want 1", got)
	}
}

func TestInitNonInteractiveSkipsQuestionsWithoutInventingThem(t *testing.T) {
	f := newInitFixture(t)
	code, stdout, stderr := f.runCLI("init", "--non-interactive",
		"--site-id", "example-wiki", "--own-domain", "wiki.example.org", "--db-path", f.dbPath)
	if code != ExitOK {
		t.Fatalf("init = %d: %s", code, stderr)
	}
	if _, err := os.Stat(f.questionsPath); !os.IsNotExist(err) {
		t.Errorf("questions.yml exists after a non-interactive init without question data: %v", err)
	}
	if got := f.count("SELECT COUNT(*) FROM questions"); got != 0 {
		t.Errorf("questions = %d, want 0", got)
	}
	if got := f.count("SELECT COUNT(*) FROM question_sets"); got != 0 {
		t.Errorf("question_sets = %d, want 0", got)
	}
	if !strings.Contains(stdout, "questions: not created (no question data supplied; pass --questions-file or --no-questions)") {
		t.Errorf("stdout does not state the explicit skip:\n%s", stdout)
	}
}

func TestInitNonInteractiveImportsTheQuestionFileItIsGiven(t *testing.T) {
	f := newInitFixture(t)
	path := filepath.Join(f.dir, "incoming.yml")
	if err := os.WriteFile(path, []byte(questionSetWithStatus("proposed")), 0o644); err != nil {
		t.Fatalf("write incoming set: %v", err)
	}
	code, stdout, stderr := f.runCLI("init", "--non-interactive",
		"--site-id", "demo", "--own-domain", "example.shop", "--db-path", f.dbPath,
		"--questions-file", path)
	if code != ExitOK {
		t.Fatalf("init = %d: %s", code, stderr)
	}
	if got := f.count("SELECT COUNT(*) FROM questions"); got != 2 {
		t.Errorf("questions = %d, want 2", got)
	}
	if got := f.count("SELECT COUNT(*) FROM question_sets"); got != 1 {
		t.Errorf("question_sets = %d, want 1", got)
	}
	if !strings.Contains(stdout, "inserted=2") {
		t.Errorf("stdout does not report the import:\n%s", stdout)
	}
}

func TestInitRefusesToOverwriteAnExistingQuestionFile(t *testing.T) {
	f := newInitFixture(t)
	first := strings.Join([]string{
		"example-wiki", "wiki.example.org", "Example Wiki", "ja-JP",
		"Example Wiki,Example", "reference.example", f.dbPath,
		"What is the main topic covered by Example Wiki?", "definition", "",
	}, "\n") + "\n"
	f.input = first
	if err := f.runInteractive(initOptions{}); err != nil {
		t.Fatalf("first init: %v\n%s", err, f.errOut.String())
	}
	before, err := os.ReadFile(f.questionsPath)
	if err != nil {
		t.Fatalf("read questions: %v", err)
	}
	configBefore, err := os.ReadFile(f.configPath)
	if err != nil {
		t.Fatalf("read config: %v", err)
	}

	f.input = strings.Join([]string{
		"", "", "", "", "", "", "",
		"A different first question?", "definition",
		"What kinds of articles does Example Wiki cover?", "list", "",
	}, "\n") + "\n"
	err = f.runInteractive(initOptions{force: true})
	if err == nil {
		t.Fatal("the second init overwrote questions.yml without --force-questions")
	}
	if exit := asExit(err); exit.Code != ExitConfig || exit.Reason != "question_file_exists" {
		t.Fatalf("error = %d / %s (%v), want 2 / question_file_exists", exit.Code, exit.Reason, err)
	}
	after, err := os.ReadFile(f.questionsPath)
	if err != nil {
		t.Fatalf("read questions after refusal: %v", err)
	}
	if string(before) != string(after) {
		t.Error("questions.yml changed even though the overwrite was refused")
	}
	configAfter, err := os.ReadFile(f.configPath)
	if err != nil {
		t.Fatalf("read config after refusal: %v", err)
	}
	if string(configBefore) != string(configAfter) {
		t.Error("the configuration changed even though the overwrite was refused")
	}

	if err := f.runInteractive(initOptions{force: true, forceQuestions: true}); err != nil {
		t.Fatalf("init with --force-questions: %v\n%s", err, f.errOut.String())
	}
	set, err := question.LoadYAML(f.questionsPath)
	if err != nil {
		t.Fatalf("load overwritten questions: %v", err)
	}
	if len(set.Questions) != 2 || set.Questions[0].Text != "A different first question?" {
		t.Errorf("overwritten set = %+v", set.Questions)
	}
	if set.SetVersion != "1.0.1" {
		t.Errorf("set_version after a changed replacement = %q, want 1.0.1", set.SetVersion)
	}
	if !strings.Contains(f.errOut.String(), "set_version 1.0.0 -> 1.0.1") {
		t.Errorf("stdout does not explain the version bump:\n%s", f.errOut.String())
	}
}

func TestQuestionFileExtensionIsYAMLOnly(t *testing.T) {
	for _, path := range []string{"questions.yml", "questions.YAML"} {
		if err := validateQuestionFileExtension("--questions-out", path); err != nil {
			t.Errorf("%s was rejected: %v", path, err)
		}
	}
	for _, path := range []string{"questions.csv", "questions.toml", "questions"} {
		err := validateQuestionFileExtension("--questions-out", path)
		if err == nil {
			t.Errorf("%s was accepted", path)
			continue
		}
		if exit := asExit(err); exit.Code != ExitConfig || exit.Reason != "usage" {
			t.Errorf("%s: error = %d / %s, want 2 / usage", path, exit.Code, exit.Reason)
		}
	}
}

func TestInitRejectsQuestionPathCollisions(t *testing.T) {
	cases := []struct {
		name       string
		opts       func(*initFixture) initOptions
		configPath func(*initFixture) string
	}{
		{
			name: "config",
			opts: func(f *initFixture) initOptions {
				return initOptions{questionsOut: f.configPath, forceQuestions: true}
			},
			configPath: func(f *initFixture) string { return f.configPath },
		},
		{
			name: "database",
			opts: func(f *initFixture) initOptions {
				return initOptions{questionsOut: f.dbPath, forceQuestions: true}
			},
			configPath: func(f *initFixture) string { return f.configPath },
		},
		{
			// --config questions.yml makes the default generated path the config path.
			name: "config named questions.yml",
			opts: func(f *initFixture) initOptions {
				return initOptions{out: f.questionsPath, forceQuestions: true}
			},
			configPath: func(f *initFixture) string { return f.questionsPath },
		},
	}
	for _, one := range cases {
		t.Run(one.name, func(t *testing.T) {
			f := newInitFixture(t)
			f.input = strings.Join([]string{
				"example-wiki", "wiki.example.org", "Example Wiki", "ja-JP",
				"Example Wiki,Example", "reference.example", f.dbPath,
				"What is the main topic covered by Example Wiki?", "definition", "",
			}, "\n") + "\n"
			err := f.runInteractive(one.opts(f))
			if err == nil {
				t.Fatal("a question path collision was accepted")
			}
			if exit := asExit(err); exit.Code != ExitConfig || exit.Reason != "question_file_conflict" {
				t.Fatalf("error = %d / %s (%v), want 2 / question_file_conflict", exit.Code, exit.Reason, err)
			}
			if _, err := os.Stat(one.configPath(f)); !os.IsNotExist(err) {
				t.Errorf("the configuration was written despite the collision: %v", err)
			}
		})
	}
}

func TestInitBumpsSetVersionAndWarnsWhenQuestionsAreRemoved(t *testing.T) {
	f := newInitFixture(t)
	f.input = strings.Join([]string{
		"example-wiki", "wiki.example.org", "Example Wiki", "ja-JP",
		"Example Wiki,Example", "reference.example", f.dbPath,
		"What is the main topic covered by Example Wiki?", "definition",
		"What kinds of articles does Example Wiki cover?", "list", "",
	}, "\n") + "\n"
	if err := f.runInteractive(initOptions{}); err != nil {
		t.Fatalf("first init: %v\n%s", err, f.errOut.String())
	}

	// Replacing two questions with one new question changes the set identity and
	// leaves Q02 active in the database.
	f.input = strings.Join([]string{
		"", "", "", "", "", "", "",
		"A different first question?", "definition", "",
	}, "\n") + "\n"
	if err := f.runInteractive(initOptions{force: true, forceQuestions: true}); err != nil {
		t.Fatalf("second init: %v\n%s", err, f.errOut.String())
	}
	set, err := question.LoadYAML(f.questionsPath)
	if err != nil {
		t.Fatalf("load replaced set: %v", err)
	}
	if len(set.Questions) != 1 {
		t.Errorf("replaced set questions = %d, want 1", len(set.Questions))
	}
	if set.SetVersion != "1.0.1" {
		t.Errorf("replaced set_version = %q, want 1.0.1", set.SetVersion)
	}
	for _, want := range []string{"set_version 1.0.0 -> 1.0.1", "Q02", "stay active"} {
		if !strings.Contains(f.errOut.String(), want) {
			t.Errorf("stderr does not contain %q:\n%s", want, f.errOut.String())
		}
	}
	if got := f.count("SELECT COUNT(*) FROM questions"); got != 2 {
		t.Errorf("stored questions = %d, want 2 (init upserts and does not delete Q02)", got)
	}
}

func TestInitJSONReportsQuestionSetProvenance(t *testing.T) {
	f := newInitFixture(t)
	f.app.JSON = true
	f.input = strings.Join([]string{
		"example-wiki", "wiki.example.org", "Example Wiki", "ja-JP",
		"Example Wiki,Example", "reference.example", f.dbPath,
		"What is the main topic covered by Example Wiki?", "definition", "",
	}, "\n") + "\n"
	if err := f.runInteractive(initOptions{}); err != nil {
		t.Fatalf("interactive init: %v\n%s", err, f.errOut.String())
	}
	var payload map[string]any
	if err := json.Unmarshal(f.out.Bytes(), &payload); err != nil {
		t.Fatalf("decode JSON: %v\n%s", err, f.out.String())
	}
	if got := payload["questions_inserted"]; got != float64(1) {
		t.Errorf("questions_inserted = %v, want 1", got)
	}
	if got := payload["set_version"]; got != "1.0.0" {
		t.Errorf("set_version = %v, want 1.0.0", got)
	}
	if got, ok := payload["questions_sha256"].(string); !ok || len(got) != 64 {
		t.Errorf("questions_sha256 = %v, want a 64 character hash", payload["questions_sha256"])
	}
	if got := payload["brand_terms_status"]; got != "proposed" {
		t.Errorf("brand_terms_status = %v, want proposed", got)
	}
	if got := payload["question_set_status"]; got != "inserted" {
		t.Errorf("question_set_status = %v, want inserted", got)
	}
	if got := payload["questions_file"]; got != f.questionsPath {
		t.Errorf("questions_file = %v, want %q", got, f.questionsPath)
	}
}

func TestInitQuestionsFileWarnsOnProjectIdentityMismatch(t *testing.T) {
	f := newInitFixture(t)
	set := `set_version: "1.0.0"
site_id: other-project
own_domain: other.example
market: en-US
language: en
brand_terms:
  - Other
questions:
  - { id: Q01, text: "What is Other?", category: definition }
stages:
  smoke:
    runs_per_question: 1
    question_ids: [Q01]
`
	path := filepath.Join(f.dir, "other.yml")
	if err := os.WriteFile(path, []byte(set), 0o644); err != nil {
		t.Fatalf("write set: %v", err)
	}
	code, _, stderr := f.runCLI("init", "--non-interactive",
		"--site-id", "demo", "--own-domain", "example.shop", "--db-path", f.dbPath,
		"--questions-file", path)
	if code != ExitOK {
		t.Fatalf("init = %d: %s", code, stderr)
	}
	for _, want := range []string{"site_id differs", "own_domain differs", "market differs", "language differs"} {
		if !strings.Contains(stderr, want) {
			t.Errorf("stderr does not warn about %q:\n%s", want, stderr)
		}
	}
}

func TestInitWritesProviderKeysToDotEnv(t *testing.T) {
	f := newInitFixture(t)
	t.Chdir(f.dir)
	unsetEnvForTest(t, "OPENAI_API_KEY")
	secret := "sk-test-dotenv-openai-secret"
	f.input = strings.Join([]string{
		"example-wiki", "wiki.example.org", "Example Wiki", "ja-JP",
		"Example Wiki,Example", "reference.example", f.dbPath,
		"", secret, "", "", "", "",
	}, "\n") + "\n"
	if err := f.runInteractive(initOptions{}); err != nil {
		t.Fatalf("interactive init: %v\n%s", err, f.errOut.String())
	}
	path := filepath.Join(f.dir, ".env")
	info, err := os.Stat(path)
	if err != nil {
		t.Fatalf(".env was not written: %v", err)
	}
	if runtime.GOOS != "windows" {
		if got := info.Mode().Perm(); got != 0o600 {
			t.Errorf(".env mode = %04o, want 0600", got)
		}
	}
	resolver, err := dotenv.Load(path)
	if err != nil {
		t.Fatalf("load .env: %v", err)
	}
	if got := resolver.Values["OPENAI_API_KEY"]; got != secret {
		t.Errorf("OPENAI_API_KEY = %q, want the entered value", got)
	}
	configData, _ := os.ReadFile(f.configPath)
	if strings.Contains(string(configData), secret) {
		t.Error("aicm.toml contains the API key value")
	}
	if strings.Contains(f.out.String(), secret) || strings.Contains(f.errOut.String(), secret) {
		t.Error("init output contains the API key value")
	}
	if !strings.Contains(f.out.String(), "1 key(s) written to .env") {
		t.Errorf("stdout does not summarise the write:\n%s", f.out.String())
	}
	gitignore, err := os.ReadFile(filepath.Join(f.dir, ".gitignore"))
	if err != nil || !strings.Contains(string(gitignore), ".env") {
		t.Errorf(".gitignore = %q, err = %v", gitignore, err)
	}
}

func TestInitProtectsAnExistingDotEnv(t *testing.T) {
	f := newInitFixture(t)
	t.Chdir(f.dir)
	path := filepath.Join(f.dir, ".env")
	original := "KEEP=1\nOPENAI_API_KEY=old\n"
	if err := os.WriteFile(path, []byte(original), 0o600); err != nil {
		t.Fatal(err)
	}
	f.input = strings.Join([]string{
		"example-wiki", "wiki.example.org", "Example Wiki", "ja-JP",
		"Example Wiki,Example", "reference.example", f.dbPath,
		"", "sk-test-new-secret", "", "", "", "",
	}, "\n") + "\n"
	if err := f.runInteractive(initOptions{}); err != nil {
		t.Fatalf("init: %v\n%s", err, f.errOut.String())
	}
	data, _ := os.ReadFile(path)
	if string(data) != original {
		t.Errorf("existing .env changed without opt-in: %q", data)
	}
	if !strings.Contains(f.out.String(), "not written (file exists") {
		t.Errorf("stdout does not explain the skip:\n%s", f.out.String())
	}
}

func TestInitAppendsAndReplacesDotEnvWhenAsked(t *testing.T) {
	f := newInitFixture(t)
	t.Chdir(f.dir)
	path := filepath.Join(f.dir, ".env")
	if err := os.WriteFile(path, []byte("KEEP=1\nOPENAI_API_KEY=old\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	appendInput := strings.Join([]string{
		"example-wiki", "wiki.example.org", "Example Wiki", "ja-JP",
		"Example Wiki,Example", "reference.example", f.dbPath,
		"", "sk-test-appended-secret", "", "", "", "",
	}, "\n") + "\n"
	f.input = appendInput
	if err := f.runInteractive(initOptions{force: true, dotenvAppend: true}); err != nil {
		t.Fatalf("append init: %v\n%s", err, f.errOut.String())
	}
	data, _ := os.ReadFile(path)
	text := string(data)
	if !strings.Contains(text, "KEEP=1") || !strings.Contains(text, "OPENAI_API_KEY=sk-test-appended-secret") {
		t.Errorf("append result = %q", text)
	}
	if strings.Contains(text, "OPENAI_API_KEY=old") {
		t.Errorf("append kept the old key: %q", text)
	}

	f.input = appendInput
	if err := f.runInteractive(initOptions{force: true, dotenvReplace: true}); err != nil {
		t.Fatalf("replace init: %v\n%s", err, f.errOut.String())
	}
	data, _ = os.ReadFile(path)
	if strings.Contains(string(data), "KEEP=1") || !strings.Contains(string(data), "OPENAI_API_KEY=sk-test-appended-secret") {
		t.Errorf("replace result = %q", data)
	}
}

func TestInitRefusesATrackedDotEnv(t *testing.T) {
	f := newInitFixture(t)
	t.Chdir(f.dir)
	if err := os.MkdirAll(filepath.Join(f.dir, ".git"), 0o755); err != nil {
		t.Fatal(err)
	}
	writeFakeGitIndex(t, filepath.Join(f.dir, ".git", "index"), ".env")
	f.input = strings.Join([]string{
		"example-wiki", "wiki.example.org", "Example Wiki", "ja-JP",
		"Example Wiki,Example", "reference.example", f.dbPath,
		"", "sk-test-tracked-secret", "", "", "", "",
	}, "\n") + "\n"
	err := f.runInteractive(initOptions{})
	if err == nil {
		t.Fatal("a tracked .env was accepted")
	}
	if exit := asExit(err); exit.Code != ExitConfig || exit.Reason != "dotenv_write_failed" {
		t.Fatalf("error = %d / %s (%v), want 2 / dotenv_write_failed", exit.Code, exit.Reason, err)
	}
	if !strings.Contains(err.Error(), "tracked") {
		t.Errorf("error does not explain the tracked refusal: %v", err)
	}
	if _, statErr := os.Stat(filepath.Join(f.dir, ".env")); !os.IsNotExist(statErr) {
		t.Errorf("the tracked .env was written: %v", statErr)
	}
	if _, statErr := os.Stat(f.configPath); !os.IsNotExist(statErr) {
		t.Errorf("the configuration was written despite the refusal: %v", statErr)
	}
}

func TestInitRefusesASymlinkDotEnv(t *testing.T) {
	f := newInitFixture(t)
	t.Chdir(f.dir)
	target := filepath.Join(f.dir, "target.env")
	if err := os.WriteFile(target, []byte("KEEP=1\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(target, filepath.Join(f.dir, ".env")); err != nil {
		// Windows without developer mode cannot create a symlink; the refusal
		// itself is still covered on the platforms that can.
		t.Skipf("cannot create a symlink here: %v", err)
	}
	f.input = strings.Join([]string{
		"example-wiki", "wiki.example.org", "Example Wiki", "ja-JP",
		"Example Wiki,Example", "reference.example", f.dbPath,
		"", "sk-test-symlink-secret", "", "", "", "",
	}, "\n") + "\n"
	err := f.runInteractive(initOptions{})
	if err == nil || !strings.Contains(err.Error(), "symbolic link") {
		t.Fatalf("error = %v, want symbolic link refusal", err)
	}
	data, _ := os.ReadFile(target)
	if string(data) != "KEEP=1\n" {
		t.Errorf("symlink target changed: %q", data)
	}
}

func TestInitDotEnvOptionCombinationsAreRejected(t *testing.T) {
	for _, c := range []struct {
		name        string
		opts        initOptions
		interactive bool
		noDotEnv    bool
		want        string
	}{
		{
			name:        "append and replace",
			opts:        initOptions{dotenvAppend: true, dotenvReplace: true},
			interactive: true, want: "cannot be used together",
		},
		{
			name: "append without interactive entry",
			opts: initOptions{dotenvAppend: true}, want: "need interactive key entry",
		},
		{
			name: "replace without interactive entry",
			opts: initOptions{dotenvReplace: true}, want: "need interactive key entry",
		},
		{
			name: "append with dotenv disabled",
			opts: initOptions{dotenvAppend: true}, interactive: true, noDotEnv: true,
			want: "cannot be combined with --no-dotenv",
		},
	} {
		f := newInitFixture(t)
		f.app.NoDotEnv = c.noDotEnv
		err := f.app.runInitMode(f.app.initCommand(), c.opts, c.interactive)
		if err == nil {
			t.Errorf("%s: init succeeded, want a usage error", c.name)
			continue
		}
		exit := asExit(err)
		if exit.Code != ExitConfig || exit.Reason != "usage" {
			t.Errorf("%s: error = %d / %s, want 2 / usage", c.name, exit.Code, exit.Reason)
		}
		if !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: error = %v, want %q", c.name, err, c.want)
		}
	}
}

func TestInitDotEnvDisabledSkipsKeyPrompts(t *testing.T) {
	for _, c := range []struct {
		name  string
		env   string
		noDot bool
	}{
		{name: "flag", noDot: true},
		{name: "environment", env: "1"},
	} {
		f := newInitFixture(t)
		t.Chdir(f.dir)
		f.app.NoDotEnv = c.noDot
		if c.env != "" {
			t.Setenv("AICM_NO_DOTENV", c.env)
		}
		f.input = strings.Join([]string{
			"example-wiki", "wiki.example.org", "Example Wiki", "ja-JP",
			"Example Wiki,Example", "reference.example", f.dbPath, "",
		}, "\n") + "\n"
		if err := f.runInteractive(initOptions{}); err != nil {
			t.Fatalf("%s: init: %v\n%s", c.name, err, f.errOut.String())
		}
		if !strings.Contains(f.errOut.String(), "provider keys were not asked") {
			t.Errorf("%s: key prompt skip was not reported:\n%s", c.name, f.errOut.String())
		}
		if _, err := os.Stat(filepath.Join(f.dir, ".env")); !os.IsNotExist(err) {
			t.Errorf("%s: dotenv-disabled init wrote .env: %v", c.name, err)
		}
	}
}

func TestInitNonInteractiveDoesNotCreateDotEnv(t *testing.T) {
	f := newInitFixture(t)
	t.Chdir(f.dir)
	code, stdout, stderr := f.runCLI("init", "--non-interactive",
		"--site-id", "example-wiki", "--own-domain", "wiki.example.org", "--db-path", f.dbPath,
		"--no-questions")
	if code != ExitOK {
		t.Fatalf("init = %d: %s", code, stderr)
	}
	if _, err := os.Stat(filepath.Join(f.dir, ".env")); !os.IsNotExist(err) {
		t.Errorf("non-interactive init wrote .env: %v", err)
	}
	if strings.Contains(stdout, "Provider API keys") {
		t.Errorf("non-interactive init asked for keys:\n%s", stdout)
	}
}

func writeFakeGitIndex(t *testing.T, path, name string) {
	t.Helper()
	entryLength := (62 + len(name) + 8) &^ 7
	entry := make([]byte, entryLength)
	binary.BigEndian.PutUint16(entry[60:62], uint16(len(name)))
	copy(entry[62:], name)
	data := make([]byte, 12, 12+entryLength)
	copy(data[0:4], "DIRC")
	binary.BigEndian.PutUint32(data[4:8], 2)
	binary.BigEndian.PutUint32(data[8:12], 1)
	data = append(data, entry...)
	if err := os.WriteFile(path, data, 0o644); err != nil {
		t.Fatal(err)
	}
}

func unsetEnvForTest(t *testing.T, key string) {
	t.Helper()
	old, ok := os.LookupEnv(key)
	if err := os.Unsetenv(key); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if ok {
			_ = os.Setenv(key, old)
			return
		}
		_ = os.Unsetenv(key)
	})
}

func TestInitQuestionOptionCombinationsAreRejected(t *testing.T) {
	cases := []struct {
		name        string
		opts        initOptions
		interactive bool
	}{
		{"skip and file", initOptions{noQuestions: true, questionsFile: "q.yml"}, false},
		{"out and file", initOptions{questionsFile: "q.yml", questionsOut: "other.yml"}, false},
		{"file and force-questions", initOptions{questionsFile: "q.yml", forceQuestions: true}, false},
		{"file and skip-db", initOptions{questionsFile: "q.yml", skipDB: true}, false},
		{"non-interactive out", initOptions{nonInteractive: true, questionsOut: "other.yml"}, false},
		{"non-interactive force-questions", initOptions{nonInteractive: true, forceQuestions: true}, false},
		{"no-questions out", initOptions{noQuestions: true, questionsOut: "other.yml"}, false},
		{"no-questions force-questions", initOptions{noQuestions: true, forceQuestions: true}, false},
		{"set-version with file", initOptions{questionsFile: "q.yml", setVersionExplicit: true}, false},
		{"file extension", initOptions{questionsFile: "questions.csv"}, false},
	}
	for _, one := range cases {
		t.Run(one.name, func(t *testing.T) {
			f := newInitFixture(t)
			err := f.app.runInitMode(f.app.initCommand(), one.opts, one.interactive)
			if err == nil {
				t.Fatal("the combination was accepted")
			}
			if exit := asExit(err); exit.Code != ExitConfig || exit.Reason != "usage" {
				t.Fatalf("error = %d / %s (%v), want 2 / usage", exit.Code, exit.Reason, err)
			}
		})
	}
}
