package cli

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/spf13/cobra"

	"github.com/routeflags/ai-citation-monitor/internal/config"
	"github.com/routeflags/ai-citation-monitor/internal/domain"
	"github.com/routeflags/ai-citation-monitor/internal/providers"
	"github.com/routeflags/ai-citation-monitor/internal/providers/anthropic"
	"github.com/routeflags/ai-citation-monitor/internal/providers/grok"
	"github.com/routeflags/ai-citation-monitor/internal/providers/perplexity"
	"github.com/routeflags/ai-citation-monitor/internal/question"
	"github.com/routeflags/ai-citation-monitor/internal/runner"
	"github.com/routeflags/ai-citation-monitor/internal/storage/sqlite"
)

type initOptions struct {
	nonInteractive bool
	siteID         string
	siteName       string
	ownDomain      string
	market         string
	language       string
	reportLanguage string
	brandTerms     []string
	competitors    []string
	dbPath         string
	reportDir      string
	out            string
	force          bool
	skipDB         bool

	// The question-set half of init. A generated set is written locally and
	// imported; an existing set is imported; --no-questions skips both. Nothing
	// is ever generated from a sample: only the questions the operator typed are
	// written.
	questionsFile  string
	questionsOut   string
	noQuestions    bool
	forceQuestions bool
	dotenvAppend   bool
	dotenvReplace  bool
	setVersion     string
	// setVersionExplicit is true when the operator passed --set-version. Without
	// it, replacing a changed set bumps the existing version instead of reusing it.
	setVersionExplicit bool
}

func (a *App) initCommand() *cobra.Command {
	opts := initOptions{}
	cmd := &cobra.Command{
		Use:   "init",
		Short: "Create aicm.toml, the project row and the first question set",
		Long: `Create the configuration file, the project row and, interactively, the
first question set.

Prompts show examples as "(e.g. ...)" and defaults as "[...]". An example is
never saved unless you type it: pressing Enter keeps the default. Questions are
entered locally and written to questions.yml; no provider API is called and no
question text is generated.

--non-interactive never invents sample questions. Pass --questions-file to
import an existing YAML question set, or --no-questions to skip the question
set explicitly. Without either, init writes the configuration and the project
row, skips questions, and says so. Existing config and question files are kept
unless --force / --force-questions says otherwise. Replacing a changed set bumps
an existing X.Y.Z set_version (or use --set-version explicitly).

In a terminal, init also asks for each provider's API key with hidden input
(Enter skips). Values are written to .env with 0600, never to aicm.toml. An
existing .env is changed only with --dotenv-append or --dotenv-replace, a
tracked or symbolic-link .env is refused, and .env is added to .gitignore.

Credentials are never written to the configuration: it stores the NAME of the
environment variable that carries the key (for example OPENAI_API_KEY).`,
		RunE: func(cmd *cobra.Command, args []string) error {
			return a.runInit(cmd, opts)
		},
	}
	flags := cmd.Flags()
	flags.BoolVar(&opts.nonInteractive, "non-interactive", false, "do not prompt; require the flags")
	flags.StringVar(&opts.siteID, "site-id", "", "site identifier (for example example-shop)")
	flags.StringVar(&opts.siteName, "site-name", "", "human readable site name")
	flags.StringVar(&opts.ownDomain, "own-domain", "", "your domain, host only (for example example.shop)")
	flags.StringVar(&opts.market, "market", config.DefaultMarket, "target market (for example ja-JP)")
	flags.StringVar(&opts.language, "language", config.DefaultLanguage, "answer language")
	flags.StringVar(&opts.reportLanguage, "report-language", "", "language of the generated report (default: the site language)")
	flags.StringSliceVar(&opts.brandTerms, "brand-terms", nil, "brand terms used for the mention rate")
	flags.StringSliceVar(&opts.competitors, "competitors", nil, "competitor domains to measure against")
	flags.StringVar(&opts.dbPath, "db-path", config.DefaultDBPath, "database path")
	flags.StringVar(&opts.reportDir, "report-dir", config.DefaultReportDir, "directory for generated reports")
	flags.StringVar(&opts.out, "out", "", "configuration file to write (default: the --config path)")
	flags.BoolVar(&opts.force, "force", false, "overwrite an existing configuration file")
	flags.BoolVar(&opts.skipDB, "skip-db", false, "write the configuration but do not create the database")
	flags.StringVar(&opts.questionsFile, "questions-file", "", "import this YAML question set during init instead of entering questions")
	flags.StringVar(&opts.questionsOut, "questions-out", "", "where init writes interactively entered questions (default: questions.yml beside the config)")
	flags.BoolVar(&opts.noQuestions, "no-questions", false, "do not create or import a question set")
	flags.BoolVar(&opts.forceQuestions, "force-questions", false, "overwrite an existing file at the generated questions path")
	flags.BoolVar(&opts.dotenvAppend, "dotenv-append", false, "update/append the entered API keys in an existing .env")
	flags.BoolVar(&opts.dotenvReplace, "dotenv-replace", false, "replace an existing .env with only the entered API keys")
	flags.StringVar(&opts.setVersion, "set-version", "1.0.0", "set_version for the generated set (default 1.0.0; a changed replacement bumps the existing X.Y.Z)")
	return cmd
}

func (a *App) runInit(cmd *cobra.Command, opts initOptions) error {
	interactive := !opts.nonInteractive && isTerminal(a.In)
	return a.runInitMode(cmd, opts, interactive)
}

// runInitMode is runInit with the prompt decision injected, so tests can drive
// the interactive flow without a pseudo-terminal. The command calls it with
// "stdin is a terminal and --non-interactive is absent".
func (a *App) runInitMode(cmd *cobra.Command, opts initOptions, interactive bool) error {
	if cmd.Flags().Changed("set-version") {
		opts.setVersionExplicit = true
	}
	ctx := cmd.Context()
	if ctx == nil {
		// A command built directly (not through Execute) has no context. init is
		// still a normal program action, so run it on the background context.
		ctx = context.Background()
	}
	path := a.initConfigPath(opts)

	if err := validateInitOptions(opts, interactive); err != nil {
		return err
	}
	if a.dotEnvDisabled() && (opts.dotenvAppend || opts.dotenvReplace) {
		return failf(ExitConfig, "usage", "--dotenv-append/--dotenv-replace cannot be combined with --no-dotenv / AICM_NO_DOTENV")
	}
	if _, err := os.Stat(path); err == nil && !opts.force {
		return failf(ExitConfig, "config_exists",
			"%s already exists; pass --force to overwrite it", path)
	}

	cfg := &config.Config{}
	if existing, _, err := config.Load(path); err == nil {
		cfg = existing
	}
	// Apply the defaults before prompting: the value in [brackets] is exactly what
	// pressing Enter keeps. The examples shown as (e.g. ...) are never defaults.
	cfg.ApplyDefaults()

	entered, keys, err := a.collectInitAnswers(cfg, opts, interactive)
	if err != nil {
		return err
	}
	applyInitFlags(cmd, cfg, opts)
	cfg.ApplyDefaults()

	if problems := cfg.Problems(); len(problems) > 0 {
		for _, problem := range problems {
			fmt.Fprintf(a.Err, "- %s\n", problem)
		}
		return failf(ExitConfig, "config_incomplete",
			"the configuration is incomplete: %s", strings.Join(problems, "; "))
	}

	// Validate (and, for a generated set, refuse to overwrite) before writing the
	// configuration, so a question-file problem does not leave a half-finished init.
	plan, err := a.prepareInitQuestions(opts, cfg, path, interactive, entered)
	if err != nil {
		return err
	}
	dotenvResult, err := a.writeInitDotenv(keys, opts)
	if err != nil {
		return err
	}

	if err := config.Save(path, cfg); err != nil {
		return failf(ExitConfig, "config_write_failed", "cannot write %s: %v", path, err)
	}

	createdDB, projectID, err := createProjectRow(ctx, cfg, opts.skipDB)
	if err != nil {
		return err
	}
	questions, err := a.commitInitQuestions(ctx, cfg, plan, opts, projectID, createdDB != "")
	if err != nil {
		return err
	}

	return a.finishInit(cfg, path, createdDB, questions, dotenvResult)
}

// collectInitAnswers runs the interactive prompts when there is a terminal.
func (a *App) collectInitAnswers(cfg *config.Config, opts initOptions, interactive bool) ([]question.Question, map[string]string, error) {
	if !interactive {
		return nil, nil, nil
	}
	answers, err := a.prompt(cfg, opts.noQuestions || opts.questionsFile != "")
	if err != nil {
		return nil, nil, err
	}
	return answers.Questions, answers.Keys, nil
}

// finishInit renders the JSON or human result.
func (a *App) finishInit(cfg *config.Config, path, createdDB string, questions initQuestionsResult, dotenvResult initDotenvResult) error {
	if a.JSON {
		return a.PrintJSON(map[string]any{
			"config":              path,
			"db":                  createdDB,
			"site_id":             cfg.SiteID,
			"own_domain":          cfg.OwnDomain,
			"questions_file":      questions.Path,
			"questions_inserted":  questions.Inserted,
			"questions_updated":   questions.Updated,
			"question_set_status": questions.SetStatus,
			"questions_sha256":    questions.SHA256,
			"set_version":         questions.SetVersion,
			"brand_terms_status":  questions.BrandTermsStatus,
			"questions_skipped":   questions.SkippedReason,
			"dotenv_file":         dotenvResult.Path,
			"dotenv_keys":         dotenvResult.Keys,
			"dotenv_written":      dotenvResult.Written,
			"dotenv_skipped":      dotenvResult.SkippedReason,
			"gitignore_updated":   dotenvResult.GitignoreChanged,
		})
	}
	a.printInitNextSteps(cfg, path, createdDB, questions, dotenvResult)
	return nil
}

// validateInitOptions rejects flag combinations that would make init ambiguous.
// A skipped question set is a choice, never a fallback that writes a sample.
func validateInitOptions(opts initOptions, interactive bool) error {
	if err := validateQuestionChoice(opts); err != nil {
		return err
	}
	if err := validateQuestionMode(opts, interactive); err != nil {
		return err
	}
	if err := validateDotenvOptions(opts, interactive); err != nil {
		return err
	}
	if opts.questionsFile == "" {
		return nil
	}
	if err := validateQuestionFileExtension("--questions-file", opts.questionsFile); err != nil {
		return err
	}
	if _, err := os.Stat(opts.questionsFile); err != nil {
		return failf(ExitConfig, "question_set_unreadable", "cannot read %s: %v", opts.questionsFile, err)
	}
	return nil
}

// validateQuestionChoice rejects conflicting ways of choosing the question set.
func validateQuestionChoice(opts initOptions) error {
	if opts.noQuestions && opts.questionsFile != "" {
		return failf(ExitConfig, "usage", "--no-questions and --questions-file cannot be used together")
	}
	if opts.questionsFile != "" && opts.questionsOut != "" {
		return failf(ExitConfig, "usage", "--questions-out is for the generated set; it cannot be combined with --questions-file")
	}
	if opts.questionsFile != "" && opts.forceQuestions {
		return failf(ExitConfig, "usage", "--force-questions is for the generated set; it cannot be combined with --questions-file")
	}
	if opts.questionsFile != "" && opts.skipDB {
		return failf(ExitConfig, "usage", "--skip-db cannot import --questions-file; import it later with `aicm questions import`")
	}
	return nil
}

// validateDotenvOptions keeps the two ways of changing an existing .env apart,
// and refuses them when no keys can be entered.
func validateDotenvOptions(opts initOptions, interactive bool) error {
	if opts.dotenvAppend && opts.dotenvReplace {
		return failf(ExitConfig, "usage", "--dotenv-append and --dotenv-replace cannot be used together")
	}
	if (opts.dotenvAppend || opts.dotenvReplace) && !interactive {
		return failf(ExitConfig, "usage", "--dotenv-append/--dotenv-replace need interactive key entry")
	}
	return nil
}

// validateQuestionMode rejects options that cannot act in the selected mode.
func validateQuestionMode(opts initOptions, interactive bool) error {
	if opts.noQuestions && opts.questionsOut != "" {
		return failf(ExitConfig, "usage", "--questions-out needs questions; it cannot be combined with --no-questions")
	}
	if opts.noQuestions && opts.forceQuestions {
		return failf(ExitConfig, "usage", "--force-questions needs questions; it cannot be combined with --no-questions")
	}
	if opts.forceQuestions && !interactive {
		return failf(ExitConfig, "usage", "--force-questions needs interactive questions; use --questions-file without it")
	}
	if opts.setVersionExplicit && (opts.noQuestions || opts.questionsFile != "" || !interactive) {
		return failf(ExitConfig, "usage", "--set-version is for the interactively generated set")
	}
	if opts.questionsOut != "" && !interactive {
		return failf(ExitConfig, "usage", "--questions-out needs interactive questions; use --questions-file or --no-questions without a terminal")
	}
	return nil
}

// validateQuestionFileExtension keeps the generated set YAML: a .csv target would
// be written as YAML and then dispatched to the CSV parser by `questions import`.
func validateQuestionFileExtension(flag, path string) error {
	switch strings.ToLower(filepath.Ext(path)) {
	case ".yml", ".yaml":
		return nil
	default:
		return failf(ExitConfig, "usage", "%s: %s needs a .yml or .yaml file", path, flag)
	}
}

// initConfigPath resolves the file `init` writes: --out wins, then the --config
// path, then the default name in the working directory.
func (a *App) initConfigPath(opts initOptions) string {
	if opts.out != "" {
		return opts.out
	}
	if a.ConfigPath != "" {
		return a.ConfigPath
	}
	return "aicm.toml"
}

// applyInitFlags overrides the loaded configuration with what the operator passed.
// A flag that was not passed must not replace what the existing file already says,
// so the defaults shown in --help stay out of the written file.
func applyInitFlags(cmd *cobra.Command, cfg *config.Config, opts initOptions) {
	if opts.siteID != "" {
		cfg.SiteID = opts.siteID
	}
	if opts.siteName != "" {
		cfg.SiteName = opts.siteName
	}
	if opts.ownDomain != "" {
		cfg.OwnDomain = opts.ownDomain
	}
	changed := cmd.Flags().Changed
	if changed("market") {
		cfg.Market = opts.market
	}
	if changed("language") {
		cfg.Language = opts.language
	}
	if changed("report-language") {
		cfg.Report.Language = opts.reportLanguage
	}
	if len(opts.brandTerms) > 0 {
		cfg.BrandTerms = opts.brandTerms
	}
	if len(opts.competitors) > 0 {
		cfg.Competitors = opts.competitors
	}
	if changed("db-path") {
		cfg.DB = opts.dbPath
	}
	if changed("report-dir") {
		cfg.ReportDir = opts.reportDir
	}
}

// createProjectRow writes the project row and returns the database path and the
// project id. With --skip-db it writes nothing and returns "" and 0.
func createProjectRow(ctx context.Context, cfg *config.Config, skipDB bool) (string, int64, error) {
	if skipDB {
		return "", 0, nil
	}
	db, err := sqlite.Open(cfg.DB)
	if err != nil {
		return "", 0, failf(ExitConfig, "db_unavailable", "cannot open database %s: %v", cfg.DB, err)
	}
	defer db.Close()
	projectID, err := db.EnsureProject(ctx, sqlite.Project{
		SiteID: cfg.SiteID, Name: cfg.SiteName, OwnDomain: cfg.OwnDomain,
		Subdomains: cfg.HasSubdomains(), Market: cfg.Market, Language: cfg.Language,
	})
	if err != nil {
		return "", 0, failf(ExitConfig, "db_unavailable", "cannot create the project row: %v", err)
	}
	return db.Path(), projectID, nil
}

func (a *App) printInitNextSteps(cfg *config.Config, path, createdDB string, questions initQuestionsResult, dotenvResult initDotenvResult) {
	fmt.Fprintf(a.Out, "config: %s\n", path)
	if createdDB != "" {
		fmt.Fprintf(a.Out, "db:     %s\n", createdDB)
	}
	fmt.Fprintf(a.Out, "questions: %s\n", questions.describe())
	fmt.Fprintf(a.Out, "dotenv:    %s\n", dotenvResult.describe())

	steps := make([]string, 0, 4)
	switch {
	case createdDB == "":
		// --skip-db: the next command must create the database before anything can
		// be imported or measured. Name the generated file when there is one.
		initCmd := "aicm init --force --non-interactive"
		if questions.Path != "" {
			initCmd += " --questions-file " + questions.Path
		}
		steps = append(steps, initCmd+"   (create the database)")
		if questions.Path == "" {
			steps = append(steps, "aicm questions import --file questions.yml   (or questions.csv)")
		}
	case questions.Imported():
		steps = append(steps, "aicm questions list")
	default:
		steps = append(steps, "aicm questions import --file "+nonEmpty(questions.Path, "questions.yml")+"   (or questions.csv)")
	}
	steps = append(steps,
		fmt.Sprintf("export %s=...   (or put it in .env; never put the value in the config)", cfg.Providers.OpenAI.APIKeyEnv),
		"aicm run --provider openai --model YOUR_SUPPORTED_MODEL --repeat 1 --dry-run",
		"aicm report --period 30d",
	)
	fmt.Fprintf(a.Out, "\nnext steps:\n")
	for index, step := range steps {
		fmt.Fprintf(a.Out, "  %d. %s\n", index+1, step)
	}
}

// isTerminal reports whether stream is a terminal. Asking about stdin (may we
// prompt?) and about stdout (may we add colour?) is the same question: is this
// file a character device. Anything else — a pipe, a file, a test buffer — is
// not a terminal and gets no prompt and no escapes.
func isTerminal(stream any) bool {
	file, ok := stream.(*os.File)
	if !ok {
		return false
	}
	info, err := file.Stat()
	if err != nil {
		return false
	}
	return info.Mode()&os.ModeCharDevice != 0
}

func (a *App) versionCommand() *cobra.Command {
	return &cobra.Command{
		Use:   "version",
		Short: "Print the tool version and the API surfaces this build speaks",
		RunE: func(cmd *cobra.Command, args []string) error {
			info := map[string]any{
				"tool":         "aicm",
				"version":      runner.Version(),
				"tool_version": runner.ToolVersion(),
				"normalizer":   domain.NormalizerVersion,
				"providers":    config.ProviderNames(),
				"endpoints":    endpointVersions(),
				"measurement":  "official_api",
				// Some adapters have never been called against the real service. The
				// lists below say which ones, so "this build speaks the API" is never
				// read as "this build has observed the API".
				"live_api_tested":   false, // no test calls a provider
				"live_observations": providers.LiveObservation,
				"live_not_observed": unobservedProviders(),
			}
			if a.JSON {
				return a.PrintJSON(info)
			}
			fmt.Fprintf(a.Out, "aicm %s (tool_version %s)\n", runner.Version(), runner.ToolVersion())
			fmt.Fprintf(a.Out, "providers: %s\n", describeEndpoints())
			fmt.Fprintf(a.Out, "live API: %s\n", liveAPIStatus())
			fmt.Fprintf(a.Out, "tests:    never call a provider; CI uses fixtures and httptest only\n")
			return nil
		},
	}
}

// endpointVersions is the surface each adapter speaks, in the provider order.
func endpointVersions() map[string]string {
	return map[string]string{
		"openai":     "responses/v1+web_search",
		"gemini":     "generateContent/v1beta+google_search",
		"anthropic":  anthropic.EndpointVersion,
		"perplexity": perplexity.EndpointVersion,
		"grok":       grok.EndpointVersion,
	}
}

// describeEndpoints renders the providers inline, so a one-line human output does
// not need a hand-written sentence per provider.
func describeEndpoints() string {
	names := config.ProviderNames()
	endpoints := endpointVersions()
	parts := make([]string, 0, len(names))
	for _, name := range names {
		parts = append(parts, fmt.Sprintf("%s (%s)", name, endpoints[name]))
	}
	return strings.Join(parts, ", ")
}

// unobservedProviders lists the providers this build supports but has never called
// against the real service (no entry in providers.LiveObservation).
func unobservedProviders() []string {
	missing := make([]string, 0, len(config.ProviderNames()))
	for _, name := range config.ProviderNames() {
		if providers.LiveObservation[name] == "" {
			missing = append(missing, name)
		}
	}
	return missing
}

// liveAPIStatus says which providers were observed once and which were not. One
// observed model is not a supported-model list, and an adapter that has never been
// called must not read as observed.
func liveAPIStatus() string {
	observed := summarizeLiveObservations()
	missing := unobservedProviders()
	if len(missing) == 0 {
		return fmt.Sprintf("observed once per provider (%s)", observed)
	}
	if observed == "no live call from this build" {
		return fmt.Sprintf("no live call from this build; implemented but not observed: %s",
			strings.Join(missing, ", "))
	}
	return fmt.Sprintf("observed once: %s — implemented but NOT observed: %s",
		observed, strings.Join(missing, ", "))
}

// summarizeLiveObservations renders a stable one-line summary, so the command does
// not need a hand-written sentence per provider.
func summarizeLiveObservations() string {
	names := config.ProviderNames()
	parts := make([]string, 0, len(names))
	for _, name := range names {
		if note := providers.LiveObservation[name]; note != "" {
			parts = append(parts, name+": "+note)
		}
	}
	if len(parts) == 0 {
		return "no live call from this build"
	}
	return strings.Join(parts, "; ")
}
