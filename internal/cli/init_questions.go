package cli

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"gopkg.in/yaml.v3"

	"github.com/routeflags/ai-citation-monitor/internal/config"
	"github.com/routeflags/ai-citation-monitor/internal/question"
)

// initQuestionPlan is what init has decided to do with the question set before
// it writes anything. A plan with a nil set is an explicit skip, never a silent
// sample: the reason is printed and returned in --json.
type initQuestionPlan struct {
	path       string
	set        *question.Set
	source     string
	skipReason string
}

// initQuestionsResult is what the command reports about the question half.
type initQuestionsResult struct {
	Path          string
	SetVersion    string
	Count         int
	Inserted      int
	Updated       int
	SetStatus     string
	SkippedReason string
}

// Imported reports whether rows were written by this invocation.
func (r initQuestionsResult) Imported() bool { return r.Path != "" && r.Inserted+r.Updated > 0 }

// describe is the one-line human summary under "questions:".
func (r initQuestionsResult) describe() string {
	if r.Path == "" {
		reason := r.SkippedReason
		if reason == "" {
			reason = "no question data supplied"
		}
		return "not created (" + reason + ")"
	}
	noun := "questions"
	if r.Count == 1 {
		noun = "question"
	}
	state := fmt.Sprintf("%d %s, set_version %s", r.Count, noun, r.SetVersion)
	if r.Imported() {
		state += fmt.Sprintf(", inserted=%d updated=%d", r.Inserted, r.Updated)
	}
	if r.SkippedReason != "" {
		state += "; " + r.SkippedReason
	}
	return r.Path + " (" + state + ")"
}

// prepareInitQuestions resolves the question half without writing it. It loads
// and validates an imported set, builds and validates the set entered
// interactively, and refuses to overwrite an existing generated file unless
// --force-questions is set. Everything that can be rejected is rejected before
// the configuration is written.
func (a *App) prepareInitQuestions(opts initOptions, cfg *config.Config, interactive bool, entered []question.Question) (*initQuestionPlan, error) {
	switch {
	case opts.noQuestions:
		return &initQuestionPlan{source: "skipped", skipReason: "--no-questions"}, nil
	case opts.questionsFile != "":
		return a.loadInitQuestionFile(opts.questionsFile, cfg)
	case !interactive:
		return &initQuestionPlan{
			source:     "skipped",
			skipReason: "no question data supplied; pass --questions-file or --no-questions",
		}, nil
	case len(entered) == 0:
		return &initQuestionPlan{source: "skipped", skipReason: "no questions entered"}, nil
	}

	path := opts.questionsOut
	if path == "" {
		path = filepath.Join(filepath.Dir(a.initConfigPath(opts)), "questions.yml")
	}
	if _, err := os.Stat(path); err == nil && !opts.forceQuestions {
		return nil, failf(ExitConfig, "question_file_exists",
			"%s already exists; pass --force-questions to overwrite it, --questions-out to write elsewhere, or --no-questions to leave it untouched", path)
	}
	set := buildInitQuestionSet(cfg, entered)
	problems, warnings := set.Validate(true)
	for _, warning := range warnings {
		fmt.Fprintf(a.Err, "warning: %s\n", warning)
	}
	if len(problems) > 0 {
		for _, problem := range problems {
			fmt.Fprintf(a.Err, "NG: %s\n", problem)
		}
		return nil, failf(ExitGeneral, "question_set_invalid",
			"the questions entered cannot form a question set (%d problems); nothing was written", len(problems))
	}
	return &initQuestionPlan{path: path, set: set, source: "generated"}, nil
}

// loadInitQuestionFile loads the set named by --questions-file. YAML is the
// contract format; a CSV list has no set_version or stages, so it stays the
// separate `aicm questions import` workflow.
func (a *App) loadInitQuestionFile(path string, cfg *config.Config) (*initQuestionPlan, error) {
	switch strings.ToLower(filepath.Ext(path)) {
	case ".yml", ".yaml":
	default:
		return nil, failf(ExitConfig, "usage",
			"%s: --questions-file needs a .yml or .yaml question set (use `aicm questions import` for CSV)", path)
	}
	set, err := question.LoadYAML(path)
	if err != nil {
		return nil, failf(ExitConfig, "question_set_unreadable", "%v", err)
	}
	problems, warnings := set.Validate(false)
	for _, warning := range warnings {
		fmt.Fprintf(a.Err, "warning: %s\n", warning)
	}
	if len(problems) > 0 {
		for _, problem := range problems {
			fmt.Fprintf(a.Err, "NG: %s\n", problem)
		}
		return nil, failf(ExitGeneral, "question_set_invalid",
			"the question set is not usable (%d problems); nothing was written", len(problems))
	}
	if set.OwnDomain != "" && cfg.OwnDomain != "" && set.OwnDomain != cfg.OwnDomain {
		fmt.Fprintf(a.Err, "warning: own_domain differs: question set %q, config %q (the config decides)\n",
			set.OwnDomain, cfg.OwnDomain)
	}
	return &initQuestionPlan{path: path, set: set, source: "imported"}, nil
}

// buildInitQuestionSet turns the confirmed answers into the YAML contract. The
// project fields come from the configuration init just validated, so the file
// and the project row cannot disagree. smoke and initial both contain every
// question, which is the nesting `questions import --strict` requires.
func buildInitQuestionSet(cfg *config.Config, entered []question.Question) *question.Set {
	subdomains := cfg.HasSubdomains()
	questions := make([]question.Question, len(entered))
	ids := make([]string, len(entered))
	for index, item := range entered {
		key := fmt.Sprintf("Q%02d", index+1)
		item.Key = key
		item.Language = cfg.Language
		item.Version = "" // derived from the text at import
		questions[index] = item
		ids[index] = key
	}
	stageIDs := func() []string { return append([]string(nil), ids...) }
	return &question.Set{
		SetVersion:       "1.0.0",
		SiteID:           cfg.SiteID,
		OwnDomain:        cfg.OwnDomain,
		Subdomains:       &subdomains,
		Market:           cfg.Market,
		Language:         cfg.Language,
		BrandTerms:       cfg.BrandTerms,
		BrandTermsStatus: question.BrandTermsStatusProposed,
		Competitors:      cfg.Competitors,
		Questions:        questions,
		Stages: map[string]question.Stage{
			"smoke":   {RunsPerQuestion: 1, QuestionIDs: stageIDs()},
			"initial": {RunsPerQuestion: 3, QuestionIDs: stageIDs()},
		},
	}
}

// commitInitQuestions writes the generated file (when there is one), imports
// the set, and records its provenance. The file is read back before import so
// the SHA recorded in the database is the SHA of the bytes on disk.
func (a *App) commitInitQuestions(ctx context.Context, cfg *config.Config, plan *initQuestionPlan, opts initOptions, projectID int64, hasDB bool) (initQuestionsResult, error) {
	result := initQuestionsResult{SkippedReason: plan.skipReason}
	if plan.set == nil {
		return result, nil
	}
	result.Path = plan.path
	result.SetVersion = plan.set.SetVersion
	result.Count = len(plan.set.Questions)

	set := plan.set
	if plan.source == "generated" {
		data, err := marshalInitQuestionSet(set)
		if err != nil {
			return result, failf(ExitConfig, "question_write_failed", "cannot encode %s: %v", plan.path, err)
		}
		if err := writeInitQuestionFile(plan.path, data, opts.forceQuestions); err != nil {
			return result, err
		}
		set, err = question.LoadYAML(plan.path)
		if err != nil {
			return result, failf(ExitConfig, "question_set_unreadable", "%v", err)
		}
	}

	if !hasDB || projectID == 0 {
		result.SkippedReason = "written but not imported (--skip-db)"
		return result, nil
	}

	db, err := a.OpenDB(cfg)
	if err != nil {
		return result, err
	}
	defer db.Close()
	inserted, updated, err := applyQuestions(ctx, db, projectID, set.Questions)
	if err != nil {
		return result, err
	}
	status, err := db.RecordQuestionSet(ctx, projectID, set.SetVersion, set.SHA256, plan.path,
		strings.TrimSpace(set.BrandTermsStatus))
	if err != nil {
		return result, failf(ExitConfig, "db_write_failed", "%v", err)
	}
	recorded, err := recordedBrandTermsStatus(ctx, db, set.SHA256)
	if err != nil {
		return result, failf(ExitConfig, "db_unavailable", "%v", err)
	}
	a.warnOnBrandTermsMismatch(recorded, set.BrandTermsStatus)

	result.Inserted = inserted
	result.Updated = updated
	result.SetStatus = status
	return result, nil
}

// marshalInitQuestionSet renders the generated set with a short header. The
// header is part of the file, so it is part of the SHA that identifies the set.
func marshalInitQuestionSet(set *question.Set) ([]byte, error) {
	body, err := yaml.Marshal(set)
	if err != nil {
		return nil, err
	}
	header := "# Question set written by `aicm init` from answers you confirmed.\n" +
		"# Raise set_version in the same edit as a question text: a different text\n" +
		"# is a different measurement. Re-import with:\n" +
		"#   aicm questions import --file <this file> --strict\n\n"
	return append([]byte(header), body...), nil
}

// writeInitQuestionFile writes the generated file. The existence check is
// repeated here because prepare ran before the configuration was written; the
// file is never replaced without --force-questions.
func writeInitQuestionFile(path string, data []byte, force bool) error {
	if _, err := os.Stat(path); err == nil && !force {
		return failf(ExitConfig, "question_file_exists",
			"%s already exists; pass --force-questions to overwrite it, --questions-out to write elsewhere, or --no-questions to leave it untouched", path)
	}
	if dir := filepath.Dir(path); dir != "" && dir != "." {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return failf(ExitConfig, "question_write_failed", "cannot create %s: %v", dir, err)
		}
	}
	if err := os.WriteFile(path, data, 0o644); err != nil {
		return failf(ExitConfig, "question_write_failed", "cannot write %s: %v", path, err)
	}
	return nil
}
