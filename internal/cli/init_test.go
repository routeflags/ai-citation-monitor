package cli

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/routeflags/ai-citation-monitor/internal/config"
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

	questions, err := app.prompt(cfg, false)
	if err != nil {
		t.Fatalf("prompt: %v", err)
	}
	if len(questions) != 0 {
		t.Fatalf("entered questions = %d, want 0 (the question text was left blank)", len(questions))
	}
	if cfg.SiteID != "my-wiki" || cfg.OwnDomain != "my.example.org" || cfg.SiteName != "My Wiki" {
		t.Fatalf("entered site fields = %q / %q / %q", cfg.SiteID, cfg.OwnDomain, cfg.SiteName)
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
	questions, err := app.prompt(cfg, false)
	if err != nil {
		t.Fatalf("prompt: %v", err)
	}
	if len(questions) != 1 || questions[0].Category != "definition" {
		t.Fatalf("questions = %+v, want one definition question after the re-ask", questions)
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
		{"question_set", cfg.QuestionSet, f.questionsPath},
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
	if cfg.QuestionSet != custom {
		t.Errorf("config question_set = %q, want %q", cfg.QuestionSet, custom)
	}
}

func TestInitSkipDBWritesTheQuestionFileWithoutImporting(t *testing.T) {
	f := newInitFixture(t)
	f.input = strings.Join([]string{
		"example-wiki", "wiki.example.org", "Example Wiki", "", "", "", "",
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
}

func TestInitQuestionOptionCombinationsAreRejected(t *testing.T) {
	cases := []struct {
		name string
		opts initOptions
	}{
		{"skip and file", initOptions{noQuestions: true, questionsFile: "q.yml"}},
		{"out and file", initOptions{questionsFile: "q.yml", questionsOut: "other.yml"}},
		{"file and force-questions", initOptions{questionsFile: "q.yml", forceQuestions: true}},
		{"file and skip-db", initOptions{questionsFile: "q.yml", skipDB: true}},
		{"non-interactive out", initOptions{nonInteractive: true, questionsOut: "other.yml"}},
	}
	for _, one := range cases {
		t.Run(one.name, func(t *testing.T) {
			f := newInitFixture(t)
			err := f.app.runInitMode(f.app.initCommand(), one.opts, false)
			if err == nil {
				t.Fatal("the combination was accepted")
			}
			if exit := asExit(err); exit.Code != ExitConfig || exit.Reason != "usage" {
				t.Fatalf("error = %d / %s (%v), want 2 / usage", exit.Code, exit.Reason, err)
			}
		})
	}
}
