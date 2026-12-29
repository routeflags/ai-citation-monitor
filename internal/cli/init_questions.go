package cli

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"strconv"
	"strings"

	"gopkg.in/yaml.v3"

	"github.com/routeflags/ai-citation-monitor/internal/config"
	"github.com/routeflags/ai-citation-monitor/internal/question"
	"github.com/routeflags/ai-citation-monitor/internal/storage/sqlite"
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
	Path             string
	SetVersion       string
	SHA256           string
	BrandTermsStatus string
	Count            int
	Inserted         int
	Updated          int
	SetStatus        string
	SkippedReason    string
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
func (a *App) prepareInitQuestions(opts initOptions, cfg *config.Config, configPath string, interactive bool, entered []question.Question) (*initQuestionPlan, error) {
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
		path = filepath.Join(filepath.Dir(configPath), "questions.yml")
	}
	if err := rejectQuestionPathCollision(path, configPath, cfg.DB); err != nil {
		return nil, err
	}
	if err := validateQuestionFileExtension("--questions-out", path); err != nil {
		return nil, err
	}
	exists := false
	if _, err := os.Stat(path); err == nil {
		exists = true
	}
	if exists && !opts.forceQuestions {
		return nil, failf(ExitConfig, "question_file_exists",
			"%s already exists; pass --force-questions to overwrite it, --questions-out to write elsewhere, or --no-questions to leave it untouched", path)
	}
	set := buildInitQuestionSet(cfg, entered, initSetVersion(opts))
	if exists && opts.forceQuestions {
		if err := a.carryInitSetVersion(path, set, opts); err != nil {
			return nil, err
		}
	}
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

// rejectQuestionPathCollision refuses a generated set path that is the config or
// the database. Writing the YAML there would replace the file the command just
// wrote (or the SQLite database), and --force-questions must not grant either of
// those overwrites.
func rejectQuestionPathCollision(questionsPath, configPath, dbPath string) error {
	for _, other := range []struct {
		name string
		path string
	}{
		{"configuration", configPath},
		{"database", dbPath},
	} {
		if other.path == "" {
			continue
		}
		if sameFilePath(questionsPath, other.path) {
			return failf(ExitConfig, "question_file_conflict",
				"%s is the %s; choose another --questions-out path", questionsPath, other.name)
		}
	}
	return nil
}

// sameFilePath compares two paths as the filesystem would. Both forms are tried:
// cleaned absolute paths catch a target that does not exist yet, and os.SameFile
// catches case folding, symlinks and hard links when it does.
func sameFilePath(a, b string) bool {
	absA, errA := filepath.Abs(a)
	absB, errB := filepath.Abs(b)
	if errA == nil && errB == nil && filepath.Clean(absA) == filepath.Clean(absB) {
		return true
	}
	infoA, errA := os.Stat(a)
	infoB, errB := os.Stat(b)
	return errA == nil && errB == nil && os.SameFile(infoA, infoB)
}

// initSetVersion is the version a generated set starts from.
func initSetVersion(opts initOptions) string {
	if version := strings.TrimSpace(opts.setVersion); version != "" {
		return version
	}
	return "1.0.0"
}

// carryInitSetVersion decides the version of a forced replacement. Reusing
// 1.0.0 for a different question set would make two measurements claim one
// identity. The existing version is kept when the content is identical, a
// numeric X.Y.Z is bumped by one patch when the content changed, and an
// unparseable version needs an explicit --set-version.
func (a *App) carryInitSetVersion(path string, set *question.Set, opts initOptions) error {
	if opts.setVersionExplicit {
		return nil
	}
	existing, err := question.LoadYAML(path)
	if err != nil {
		// --force-questions may replace a file that is not a question set. There is
		// no identity to preserve, so the new set starts from its own version.
		return nil
	}
	if sameQuestionSet(existing, set) {
		set.SetVersion = existing.SetVersion
		return nil
	}
	bumped, ok := bumpPatchVersion(existing.SetVersion)
	if !ok {
		return failf(ExitConfig, "set_version_required",
			"the existing set_version %q is not X.Y.Z; pass --set-version to replace a changed set", existing.SetVersion)
	}
	fmt.Fprintf(a.Err, "note: set_version %s -> %s because the question set changed\n", existing.SetVersion, bumped)
	set.SetVersion = bumped
	return nil
}

// sameQuestionSet compares everything that identifies a set except its version,
// hash and source path. The same content keeps its version; any other change
// (header fields, questions, stages) needs a new one.
func sameQuestionSet(a, b *question.Set) bool {
	left, right := *a, *b
	left.SetVersion, right.SetVersion = "", ""
	left.SHA256, right.SHA256 = "", ""
	left.Path, right.Path = "", ""
	return reflect.DeepEqual(left, right)
}

// bumpPatchVersion increments the patch part of a numeric X.Y.Z version.
func bumpPatchVersion(version string) (string, bool) {
	parts := strings.Split(strings.TrimSpace(version), ".")
	if len(parts) != 3 {
		return "", false
	}
	numbers := make([]int, 3)
	for index, part := range parts {
		if part == "" {
			return "", false
		}
		for _, char := range part {
			if char < '0' || char > '9' {
				return "", false
			}
		}
		number, err := strconv.Atoi(part)
		if err != nil {
			return "", false
		}
		numbers[index] = number
	}
	numbers[2]++
	return fmt.Sprintf("%d.%d.%d", numbers[0], numbers[1], numbers[2]), true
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
	a.warnQuestionSetMismatch(set, cfg)
	return &initQuestionPlan{path: path, set: set, source: "imported"}, nil
}

// warnQuestionSetMismatch names the measurement fields where the imported file
// and the project disagree. The configuration decides how the measurement is
// aggregated, so these are warnings, but a silent difference would make the set
// look like it belongs to another project.
func (a *App) warnQuestionSetMismatch(set *question.Set, cfg *config.Config) {
	for _, field := range []struct {
		name     string
		fromSet  string
		fromConf string
	}{
		{"site_id", set.SiteID, cfg.SiteID},
		{"own_domain", set.OwnDomain, cfg.OwnDomain},
		{"market", set.Market, cfg.Market},
		{"language", set.Language, cfg.Language},
	} {
		if field.fromSet == "" || field.fromConf == "" || field.fromSet == field.fromConf {
			continue
		}
		fmt.Fprintf(a.Err, "warning: %s differs: question set %q, config %q (the config decides)\n",
			field.name, field.fromSet, field.fromConf)
	}
}

// buildInitQuestionSet turns the confirmed answers into the YAML contract. The
// project fields come from the configuration init just validated, so the file
// and the project row cannot disagree. smoke and initial both contain every
// question, which is the nesting `questions import --strict` requires.
func buildInitQuestionSet(cfg *config.Config, entered []question.Question, setVersion string) *question.Set {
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
		SetVersion:       setVersion,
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

	result.SHA256 = set.SHA256
	result.BrandTermsStatus = set.BrandTermsStatus

	if !hasDB || projectID == 0 {
		result.SkippedReason = "written but not imported (--skip-db)"
		return result, nil
	}

	db, err := a.OpenDB(cfg)
	if err != nil {
		return result, err
	}
	defer db.Close()
	stored, err := db.Questions(ctx, projectID)
	if err != nil {
		return result, failf(ExitConfig, "db_unavailable", "%v", err)
	}
	a.warnQuestionsLeftActive(stored, set)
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

// warnQuestionsLeftActive says when the new set is smaller than what the
// database already holds. Imports are upserts, so a question removed from the
// YAML stays active and `aicm run` would still plan it.
func (a *App) warnQuestionsLeftActive(stored []sqlite.Question, set *question.Set) {
	inSet := map[string]bool{}
	for _, item := range set.Questions {
		inSet[item.Key] = true
	}
	left := make([]string, 0, len(stored))
	for _, item := range stored {
		if !inSet[item.Key] {
			left = append(left, item.Key)
		}
	}
	if len(left) == 0 {
		return
	}
	sort.Strings(left)
	fmt.Fprintf(a.Err, "warning: %d stored question(s) are not in this set and stay active: %s (aicm run will still plan them; `aicm questions import --prune` deactivates questions absent from the imported set)\n",
		len(left), strings.Join(left, ", "))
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
