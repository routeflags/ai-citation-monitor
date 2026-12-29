package sqlite

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
	"time"
)

// NowUTC is the single timestamp format used everywhere in the store.
func NowUTC() string { return time.Now().UTC().Format("2006-01-02T15:04:05Z") }

// ContentVersion derives a question version from the question text, so editing a
// question cannot silently reuse the previous version.
func ContentVersion(text string) string {
	sum := sha256.Sum256([]byte(strings.TrimSpace(text)))
	return "sha:" + hex.EncodeToString(sum[:])[:12]
}

// EnsureProject inserts or refreshes the project row and returns its id.
func (d *DB) EnsureProject(ctx context.Context, p Project) (int64, error) {
	now := NowUTC()
	subdomains := boolInt(p.Subdomains)
	if _, err := d.sql.ExecContext(ctx, `
		INSERT INTO projects (site_id, name, own_domain, subdomains, market, language, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT (site_id) DO UPDATE SET
			name = excluded.name,
			own_domain = excluded.own_domain,
			subdomains = excluded.subdomains,
			market = excluded.market,
			language = excluded.language,
			updated_at = excluded.updated_at`,
		p.SiteID, p.Name, p.OwnDomain, subdomains, p.Market, p.Language, now, now,
	); err != nil {
		return 0, fmt.Errorf("upsert project %q: %w", p.SiteID, err)
	}
	var id int64
	if err := d.sql.QueryRowContext(ctx, `SELECT id FROM projects WHERE site_id = ?`, p.SiteID).Scan(&id); err != nil {
		return 0, fmt.Errorf("read project %q: %w", p.SiteID, err)
	}
	return id, nil
}

// Project returns the single configured project (the tool measures one site per
// database file).
func (d *DB) Project(ctx context.Context) (*Project, error) {
	row := d.sql.QueryRowContext(ctx, `
		SELECT id, site_id, name, own_domain, subdomains, market, language
		FROM projects ORDER BY id LIMIT 1`)
	var p Project
	var subdomains int
	if err := row.Scan(&p.ID, &p.SiteID, &p.Name, &p.OwnDomain, &subdomains, &p.Market, &p.Language); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, ErrNoProject
		}
		return nil, err
	}
	p.Subdomains = subdomains == 1
	return &p, nil
}

// ErrNoProject means the database has no project yet (run `aicm init`).
var ErrNoProject = errors.New("no project in this database (run `aicm init` first)")

// UpsertQuestion stores a question and makes sure the version row exists.
// Returns the stored question with its current version.
func (d *DB) UpsertQuestion(ctx context.Context, projectID int64, q Question) (Question, error) {
	version := q.Version
	if version == "" {
		version = ContentVersion(q.Text)
	}
	now := NowUTC()
	if _, err := d.sql.ExecContext(ctx, `
		INSERT INTO questions (project_id, question_key, text, category, language, active, created_at)
		VALUES (?, ?, ?, ?, ?, 1, ?)
		ON CONFLICT (project_id, question_key) DO UPDATE SET
			text = excluded.text,
			category = excluded.category,
			language = excluded.language,
			active = 1`,
		projectID, q.Key, q.Text, q.Category, q.Language, now,
	); err != nil {
		return Question{}, fmt.Errorf("upsert question %q: %w", q.Key, err)
	}
	var id int64
	if err := d.sql.QueryRowContext(ctx,
		`SELECT id FROM questions WHERE project_id = ? AND question_key = ?`, projectID, q.Key,
	).Scan(&id); err != nil {
		return Question{}, err
	}
	if _, err := d.sql.ExecContext(ctx, `
		INSERT OR IGNORE INTO question_versions (question_id, version, text, category, content_sha256, created_at)
		VALUES (?, ?, ?, ?, ?, ?)`,
		id, version, q.Text, q.Category, ContentVersion(q.Text), now,
	); err != nil {
		return Question{}, fmt.Errorf("record question version %q: %w", version, err)
	}
	return Question{ID: id, ProjectID: projectID, Key: q.Key, Text: q.Text, Category: q.Category, Language: q.Language, Active: true, Version: version}, nil
}

// Questions lists the active questions of a project with their current version.
func (d *DB) Questions(ctx context.Context, projectID int64) ([]Question, error) {
	return d.questions(ctx, projectID, true)
}

// AllQuestions lists every stored question, active or inactive, so an operator
// can see what was deactivated without losing the row.
func (d *DB) AllQuestions(ctx context.Context, projectID int64) ([]Question, error) {
	return d.questions(ctx, projectID, false)
}

func (d *DB) questions(ctx context.Context, projectID int64, activeOnly bool) ([]Question, error) {
	sqlText := `
		SELECT q.id, q.project_id, q.question_key, q.text, q.category, q.language, q.active,
		       COALESCE((
		           SELECT qv.version FROM question_versions qv
		           WHERE qv.question_id = q.id
		           ORDER BY qv.id DESC LIMIT 1
		       ), '')
		FROM questions q
		WHERE q.project_id = ?`
	if activeOnly {
		sqlText += ` AND q.active = 1`
	}
	sqlText += ` ORDER BY q.question_key`
	rows, err := d.sql.QueryContext(ctx, sqlText, projectID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	questions := make([]Question, 0, 32)
	for rows.Next() {
		var q Question
		var active int
		if err := rows.Scan(&q.ID, &q.ProjectID, &q.Key, &q.Text, &q.Category, &q.Language, &active, &q.Version); err != nil {
			return nil, err
		}
		q.Active = active == 1
		questions = append(questions, q)
	}
	return questions, rows.Err()
}

// SetQuestionActive updates only the active flag of one stored question key. The
// row, its question_versions and every run that references it stay untouched,
// because history keeps reading them. It returns found=false for an unknown id
// and changed=false when the flag already had the requested value.
func (d *DB) SetQuestionActive(ctx context.Context, projectID int64, key string, active bool) (found, changed bool, err error) {
	var id int64
	var current int
	err = d.sql.QueryRowContext(ctx,
		`SELECT id, active FROM questions WHERE project_id = ? AND question_key = ?`,
		projectID, key).Scan(&id, &current)
	if errors.Is(err, sql.ErrNoRows) {
		return false, false, nil
	}
	if err != nil {
		return false, false, err
	}
	if (current == 1) == active {
		return true, false, nil
	}
	if _, err := d.sql.ExecContext(ctx,
		`UPDATE questions SET active = ? WHERE id = ?`, boolInt(active), id); err != nil {
		return false, false, err
	}
	return true, true, nil
}

// DeactivateQuestionsExcept clears active on the questions of a project whose
// key is not in the imported set. The rows are kept so past runs still resolve
// their question_id; only the plan stops including them. Keys must be non-empty:
// an empty set would deactivate every stored question by accident.
func (d *DB) DeactivateQuestionsExcept(ctx context.Context, projectID int64, keys []string) (int, error) {
	if len(keys) == 0 {
		return 0, fmt.Errorf("prune needs at least one question key")
	}
	args := make([]any, 0, len(keys)+1)
	args = append(args, projectID)
	for _, key := range keys {
		args = append(args, key)
	}
	result, err := d.sql.ExecContext(ctx, `
		UPDATE questions SET active = 0
		WHERE project_id = ? AND active = 1
		  AND question_key NOT IN (`+placeholders(len(keys))+`)`, args...)
	if err != nil {
		return 0, err
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return 0, err
	}
	return int(affected), nil
}

// QuestionVersion returns the stored text of one question version.
func (d *DB) QuestionVersion(ctx context.Context, questionID int64, version string) (string, error) {
	var text string
	err := d.sql.QueryRowContext(ctx,
		`SELECT text FROM question_versions WHERE question_id = ? AND version = ?`, questionID, version,
	).Scan(&text)
	return text, err
}

// RecordQuestionSet stores the provenance of an imported question set, including the
// status its brand terms were declared with ("" when the set declared none).
func (d *DB) RecordQuestionSet(ctx context.Context, projectID int64, setVersion, sha, path, brandTermsStatus string) (string, error) {
	var existing int64
	err := d.sql.QueryRowContext(ctx, `SELECT id FROM question_sets WHERE sha256 = ?`, sha).Scan(&existing)
	if err == nil {
		return "skipped", nil
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return "", err
	}
	if _, err := d.sql.ExecContext(ctx, `
			INSERT INTO question_sets (project_id, set_version, sha256, path, loaded_at, brand_terms_status)
			VALUES (?, ?, ?, ?, ?, ?)`, projectID, setVersion, sha, path, NowUTC(), brandTermsStatus); err != nil {
		return "", err
	}
	return "inserted", nil
}

// BrandTermsStatuses maps each given question-set sha256 to the brand_terms_status
// recorded with it. A sha that was never recorded is absent from the map, and a set
// that declared no status maps to "". Both mean "not declared": neither is ever
// read as "confirmed".
func (d *DB) BrandTermsStatuses(ctx context.Context, shas []string) (map[string]string, error) {
	statuses := make(map[string]string, len(shas))
	args := make([]any, 0, len(shas))
	for _, sha := range shas {
		if strings.TrimSpace(sha) == "" {
			continue
		}
		args = append(args, sha)
	}
	if len(args) == 0 {
		return statuses, nil
	}
	rows, err := d.sql.QueryContext(ctx,
		`SELECT sha256, brand_terms_status FROM question_sets WHERE sha256 IN (`+placeholders(len(args))+`)`,
		args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var sha, status string
		if err := rows.Scan(&sha, &status); err != nil {
			return nil, err
		}
		statuses[sha] = status
	}
	return statuses, rows.Err()
}

// AddCompetitor registers a competitor domain.
func (d *DB) AddCompetitor(ctx context.Context, projectID int64, domain, label string) error {
	_, err := d.sql.ExecContext(ctx, `
		INSERT INTO competitors (project_id, domain, label, source, created_at)
		VALUES (?, ?, ?, 'registered', ?)
		ON CONFLICT (project_id, domain) DO UPDATE SET label = excluded.label`,
		projectID, strings.ToLower(strings.TrimSpace(domain)), label, NowUTC())
	return err
}

// RemoveCompetitor deletes a registered competitor domain.
func (d *DB) RemoveCompetitor(ctx context.Context, projectID int64, domain string) (bool, error) {
	result, err := d.sql.ExecContext(ctx,
		`DELETE FROM competitors WHERE project_id = ? AND domain = ?`,
		projectID, strings.ToLower(strings.TrimSpace(domain)))
	if err != nil {
		return false, err
	}
	affected, err := result.RowsAffected()
	return affected > 0, err
}

// Competitors lists registered competitor domains.
func (d *DB) Competitors(ctx context.Context, projectID int64) ([]string, error) {
	rows, err := d.sql.QueryContext(ctx,
		`SELECT domain FROM competitors WHERE project_id = ? ORDER BY domain`, projectID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var domains []string
	for rows.Next() {
		var domain string
		if err := rows.Scan(&domain); err != nil {
			return nil, err
		}
		domains = append(domains, domain)
	}
	return domains, rows.Err()
}

// PlanState reports whether a call with this identity was already attempted and
// whether that attempt succeeded.
//
// A failure is recorded too (append only), and the runs table allows one row per
// measurement condition, so a failed attempt holds its condition just like a
// successful one. The plan says so instead of resending it.
func (d *DB) PlanState(ctx context.Context, planKey string) (attempted bool, succeeded bool, err error) {
	var status string
	err = d.sql.QueryRowContext(ctx, `SELECT status FROM runs WHERE plan_key = ?`, planKey).Scan(&status)
	if errors.Is(err, sql.ErrNoRows) {
		return false, false, nil
	}
	if err != nil {
		return false, false, err
	}
	return true, status == "success", nil
}

// InsertRun appends one run with its response, citations, mentions and usage in a
// single transaction. It never updates an existing run: when the plan_key is
// already present the call is skipped and inserted is false.
func (d *DB) InsertRun(ctx context.Context, w RunWrite) (runID int64, inserted bool, err error) {
	tx, err := d.sql.BeginTx(ctx, nil)
	if err != nil {
		return 0, false, err
	}
	// Always release the transaction: a skipped run returns without committing,
	// and a leaked transaction holds the single writer connection forever.
	defer func() { _ = tx.Rollback() }()

	var seen int64
	scanErr := tx.QueryRowContext(ctx, `SELECT id FROM runs WHERE plan_key = ?`, w.PlanKey).Scan(&seen)
	if scanErr == nil {
		return 0, false, nil
	}
	if !errors.Is(scanErr, sql.ErrNoRows) {
		return 0, false, scanErr
	}

	// One timestamp for the whole write: the run, its response and the child rows
	// have to agree on when they were recorded.
	now := NowUTC()
	runID, err = insertRunRow(ctx, tx, w, now)
	if err != nil {
		return 0, false, err
	}
	responseID, err := insertResponseRow(ctx, tx, runID, w, now)
	if err != nil {
		return 0, false, err
	}
	if err := insertCitationRows(ctx, tx, runID, responseID, w.Citations); err != nil {
		return 0, false, err
	}
	if err := insertMentionRows(ctx, tx, runID, responseID, w.Mentions); err != nil {
		return 0, false, err
	}
	if err := insertUsageRow(ctx, tx, runID, w, now); err != nil {
		return 0, false, err
	}

	if err := tx.Commit(); err != nil {
		return 0, false, err
	}
	return runID, true, nil
}

// insertRunRow writes the run itself and returns its id.
func insertRunRow(ctx context.Context, tx *sql.Tx, w RunWrite, now string) (int64, error) {
	result, err := tx.ExecContext(ctx, `
		INSERT INTO runs (
			project_id, question_id, question_version, repeat_index, provider, model,
			api_endpoint_version, search_enabled, measurement_method, stage,
			question_set_version, question_set_sha256, plan_key, session,
			started_at_utc, completed_at_utc, status, citation_observability,
			cited_own, citation_count, brand_mentioned, tool_version, inserted_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, 'official_api', ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		w.ProjectID, w.QuestionID, w.QuestionVersion, w.RepeatIndex, w.Provider, w.Model,
		w.APIEndpointVersion, boolInt(w.SearchEnabled), w.Stage,
		w.QuestionSetVersion, w.QuestionSetSHA256, w.PlanKey, w.Session,
		w.StartedAtUTC, w.CompletedAtUTC, w.Status, w.CitationObservability,
		boolInt(w.CitedOwn), w.CitationCount, boolInt(w.BrandMentioned), w.ToolVersion, now,
	)
	if err != nil {
		return 0, fmt.Errorf("insert run: %w", err)
	}
	return result.LastInsertId()
}

// insertResponseRow writes the answer row and returns its id.
func insertResponseRow(ctx context.Context, tx *sql.Tx, runID int64, w RunWrite, now string) (int64, error) {
	answerText, rawJSON, bodyStored := w.AnswerText, w.RawResponseJSON, 1
	if w.HashOnlyBody {
		// The body is deliberately not kept (C1 contract O20): the hash proves what
		// was measured without storing it.
		answerText, rawJSON, bodyStored = "", "", 0
	}
	result, err := tx.ExecContext(ctx, `
		INSERT INTO responses (
			run_id, answer_text, answer_sha256, raw_response_json, body_stored,
			citation_observability, error_code, error_message, input_tokens, output_tokens,
			tool_usage, created_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		runID, answerText, w.AnswerSHA256, rawJSON, bodyStored, w.CitationObservability,
		w.ErrorCode, w.ErrorMessage, w.Usage.InputTokens, w.Usage.OutputTokens,
		"", now,
	)
	if err != nil {
		return 0, fmt.Errorf("insert response: %w", err)
	}
	return result.LastInsertId()
}

// insertCitationRows writes the citations the answer carried.
func insertCitationRows(ctx context.Context, tx *sql.Tx, runID, responseID int64, citations []CitationWrite) error {
	for _, citation := range citations {
		if _, err := tx.ExecContext(ctx, `
			INSERT INTO citations (
				run_id, response_id, position, raw_url, normalized_url, dedupe_key,
				hostname, source_type, is_own, malformed)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			runID, responseID, citation.Position, citation.RawURL, citation.NormalizedURL,
			citation.DedupeKey, citation.Hostname, citation.SourceType,
			boolInt(citation.IsOwn), boolInt(citation.Malformed),
		); err != nil {
			return fmt.Errorf("insert citation %d: %w", citation.Position, err)
		}
	}
	return nil
}

// insertMentionRows writes the brand and competitor term hits of the answer.
func insertMentionRows(ctx context.Context, tx *sql.Tx, runID, responseID int64, mentions []MentionWrite) error {
	for _, mention := range mentions {
		if _, err := tx.ExecContext(ctx, `
			INSERT INTO mentions (run_id, response_id, term, kind, matched_text, occurrences, ambiguous)
			VALUES (?, ?, ?, ?, ?, ?, ?)`,
			runID, responseID, mention.Term, mention.Kind, mention.MatchedText,
			mention.Occurrences, boolInt(mention.Ambiguous),
		); err != nil {
			return fmt.Errorf("insert mention %q: %w", mention.Term, err)
		}
	}
	return nil
}

// insertUsageRow writes the usage the provider reported for the run.
func insertUsageRow(ctx context.Context, tx *sql.Tx, runID int64, w RunWrite, now string) error {
	if _, err := tx.ExecContext(ctx, `
		INSERT INTO usage_records (
			run_id, provider, model, input_tokens, output_tokens, total_tokens, tool_calls,
			created_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?)`,
		runID, w.Provider, w.Model, w.Usage.InputTokens, w.Usage.OutputTokens,
		w.Usage.TotalTokens, w.Usage.ToolCalls, now,
	); err != nil {
		return fmt.Errorf("insert usage: %w", err)
	}
	return nil
}

// boolInt stores a Go bool as the 0 or 1 a flag column holds: SQLite has no
// boolean type, so every one of them is INTEGER NOT NULL CHECK (... IN (0, 1)).
func boolInt(value bool) int {
	if value {
		return 1
	}
	return 0
}

// RunFilter narrows a run query. StartUTC is inclusive, EndUTC exclusive.
//
// QuestionSetVersion and QuestionSetSHA256 narrow to the runs of one question set.
// Both are exact values: a short hash prefix is resolved against the recorded
// hashes before the filter is built (D32), so the SQL stays an equality and no
// LIKE escaping is involved.
type RunFilter struct {
	RunID              int64
	StartUTC           string
	EndUTC             string
	Provider           string
	Model              string
	Stage              string
	QuestionSetVersion string
	QuestionSetSHA256  string
}

// Runs reads runs with their question text and usage totals.
func (d *DB) Runs(ctx context.Context, filter RunFilter) ([]Run, error) {
	sqlText := `
		SELECT r.id, r.project_id, r.question_id, q.question_key, r.question_version,
		       COALESCE(qv.text, ''), COALESCE(qv.category, ''), r.repeat_index,
		       r.provider, r.model, r.api_endpoint_version, r.search_enabled,
		       r.measurement_method, r.stage, r.question_set_version, r.question_set_sha256,
		       r.plan_key, r.session, r.started_at_utc, r.completed_at_utc, r.status,
		       r.citation_observability, r.cited_own, r.citation_count, r.brand_mentioned,
		r.tool_version, resp.input_tokens, resp.output_tokens, u.total_tokens, u.tool_calls
		FROM runs r
		JOIN questions q ON q.id = r.question_id
		LEFT JOIN question_versions qv ON qv.question_id = r.question_id AND qv.version = r.question_version
		LEFT JOIN responses resp ON resp.run_id = r.id
		LEFT JOIN usage_records u ON u.run_id = r.id
		WHERE 1 = 1`
	args := []any{}
	if filter.RunID > 0 {
		sqlText += ` AND r.id = ?`
		args = append(args, filter.RunID)
	}
	if filter.StartUTC != "" {
		sqlText += ` AND r.started_at_utc >= ?`
		args = append(args, filter.StartUTC)
	}
	if filter.EndUTC != "" {
		sqlText += ` AND r.started_at_utc < ?`
		args = append(args, filter.EndUTC)
	}
	if filter.Provider != "" {
		sqlText += ` AND r.provider = ?`
		args = append(args, filter.Provider)
	}
	if filter.Model != "" {
		sqlText += ` AND r.model = ?`
		args = append(args, filter.Model)
	}
	if filter.Stage != "" {
		sqlText += ` AND r.stage = ?`
		args = append(args, filter.Stage)
	}
	if filter.QuestionSetVersion != "" {
		sqlText += ` AND r.question_set_version = ?`
		args = append(args, filter.QuestionSetVersion)
	}
	if filter.QuestionSetSHA256 != "" {
		sqlText += ` AND r.question_set_sha256 = ?`
		args = append(args, filter.QuestionSetSHA256)
	}
	sqlText += ` ORDER BY r.started_at_utc, q.question_key, r.repeat_index`

	rows, err := d.sql.QueryContext(ctx, sqlText, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	runs := make([]Run, 0, 64)
	for rows.Next() {
		var run Run
		var searchEnabled, citedOwn, brandMentioned int
		var inputTokens, outputTokens, totalTokens, toolCalls sql.NullInt64
		if err := rows.Scan(
			&run.ID, &run.ProjectID, &run.QuestionID, &run.QuestionKey, &run.QuestionVersion,
			&run.QuestionText, &run.Category, &run.RepeatIndex,
			&run.Provider, &run.Model, &run.APIEndpointVersion, &searchEnabled,
			&run.MeasurementMethod, &run.Stage, &run.QuestionSetVersion, &run.QuestionSetSHA256,
			&run.PlanKey, &run.Session, &run.StartedAtUTC, &run.CompletedAtUTC, &run.Status,
			&run.CitationObservability, &citedOwn, &run.CitationCount, &brandMentioned,
			&run.ToolVersion, &inputTokens, &outputTokens, &totalTokens, &toolCalls,
		); err != nil {
			return nil, err
		}
		run.SearchEnabled = searchEnabled == 1
		run.CitedOwn = citedOwn == 1
		run.BrandMentioned = brandMentioned == 1
		run.InputTokens = nullInt(inputTokens)
		run.OutputTokens = nullInt(outputTokens)
		run.TotalTokens = nullInt(totalTokens)
		run.ToolCalls = nullInt(toolCalls)
		runs = append(runs, run)
	}
	return runs, rows.Err()
}

// QuestionSetSHA256s lists the distinct question-set hashes recorded on runs, in
// value order. A run that recorded no set contributes nothing (the empty value is
// not a hash). The list is what a short hash prefix is resolved against before
// RunFilter.QuestionSetSHA256 filters by the full value (D32).
func (d *DB) QuestionSetSHA256s(ctx context.Context) ([]string, error) {
	rows, err := d.sql.QueryContext(ctx,
		`SELECT DISTINCT question_set_sha256 FROM runs WHERE question_set_sha256 <> '' ORDER BY question_set_sha256`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	hashes := make([]string, 0, 8)
	for rows.Next() {
		var sha string
		if err := rows.Scan(&sha); err != nil {
			return nil, err
		}
		hashes = append(hashes, sha)
	}
	return hashes, rows.Err()
}

func nullInt(value sql.NullInt64) *int {
	if !value.Valid {
		return nil
	}
	number := int(value.Int64)
	return &number
}

// Responses reads response rows for the given runs (all runs when ids is empty).
func (d *DB) Responses(ctx context.Context, runIDs []int64) ([]ResponseRow, error) {
	sqlText := `SELECT run_id, answer_text, answer_sha256, raw_response_json, body_stored,
		citation_observability, error_code, error_message, input_tokens, output_tokens,
		tool_usage FROM responses`
	args := []any{}
	if len(runIDs) > 0 {
		sqlText += ` WHERE run_id IN (` + placeholders(len(runIDs)) + `)`
		for _, id := range runIDs {
			args = append(args, id)
		}
	}
	sqlText += ` ORDER BY run_id`
	rows, err := d.sql.QueryContext(ctx, sqlText, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var responses []ResponseRow
	for rows.Next() {
		var r ResponseRow
		var inputTokens, outputTokens sql.NullInt64
		var bodyStored int
		if err := rows.Scan(&r.RunID, &r.AnswerText, &r.AnswerSHA256, &r.RawResponseJSON,
			&bodyStored, &r.CitationObservability, &r.ErrorCode, &r.ErrorMessage,
			&inputTokens, &outputTokens, &r.ToolUsage); err != nil {
			return nil, err
		}
		r.BodyStored = bodyStored == 1
		r.InputTokens = nullInt(inputTokens)
		r.OutputTokens = nullInt(outputTokens)
		responses = append(responses, r)
	}
	return responses, rows.Err()
}

// Citations reads citation rows for the given runs.
func (d *DB) Citations(ctx context.Context, runIDs []int64) ([]CitationRow, error) {
	sqlText := `SELECT run_id, response_id, position, raw_url, normalized_url, dedupe_key,
		hostname, source_type, is_own, malformed FROM citations`
	args := []any{}
	if len(runIDs) > 0 {
		sqlText += ` WHERE run_id IN (` + placeholders(len(runIDs)) + `)`
		for _, id := range runIDs {
			args = append(args, id)
		}
	}
	sqlText += ` ORDER BY run_id, position`
	rows, err := d.sql.QueryContext(ctx, sqlText, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var citations []CitationRow
	for rows.Next() {
		var c CitationRow
		var hostname sql.NullString
		var isOwn, malformed int
		if err := rows.Scan(&c.RunID, &c.ResponseID, &c.Position, &c.RawURL, &c.NormalizedURL,
			&c.DedupeKey, &hostname, &c.SourceType, &isOwn, &malformed); err != nil {
			return nil, err
		}
		if hostname.Valid {
			value := hostname.String
			c.Hostname = &value
		}
		c.IsOwn = isOwn == 1
		c.Malformed = malformed == 1
		citations = append(citations, c)
	}
	return citations, rows.Err()
}

// Mentions reads mention rows for the given runs.
func (d *DB) Mentions(ctx context.Context, runIDs []int64) ([]MentionRow, error) {
	sqlText := `SELECT run_id, response_id, term, kind, matched_text, occurrences, ambiguous FROM mentions`
	args := []any{}
	if len(runIDs) > 0 {
		sqlText += ` WHERE run_id IN (` + placeholders(len(runIDs)) + `)`
		for _, id := range runIDs {
			args = append(args, id)
		}
	}
	sqlText += ` ORDER BY run_id, term`
	rows, err := d.sql.QueryContext(ctx, sqlText, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var mentions []MentionRow
	for rows.Next() {
		var m MentionRow
		var ambiguous int
		if err := rows.Scan(&m.RunID, &m.ResponseID, &m.Term, &m.Kind, &m.MatchedText, &m.Occurrences, &ambiguous); err != nil {
			return nil, err
		}
		m.Ambiguous = ambiguous == 1
		mentions = append(mentions, m)
	}
	return mentions, rows.Err()
}

func placeholders(n int) string {
	if n <= 0 {
		return ""
	}
	return strings.TrimSuffix(strings.Repeat("?,", n), ",")
}

// Counts returns row counts for status output.
func (d *DB) Counts(ctx context.Context) (Counts, error) {
	var counts Counts
	tables := []struct {
		name string
		dest *int
	}{
		{"projects", &counts.Projects},
		{"questions", &counts.Questions},
		{"question_versions", &counts.QuestionVersions},
		{"question_sets", &counts.QuestionSets},
		{"competitors", &counts.Competitors},
		{"runs", &counts.Runs},
		{"responses", &counts.Responses},
		{"citations", &counts.Citations},
		{"mentions", &counts.Mentions},
	}
	for _, table := range tables {
		if err := d.sql.QueryRowContext(ctx, `SELECT COUNT(*) FROM `+table.name).Scan(table.dest); err != nil {
			return counts, err
		}
	}
	if err := d.sql.QueryRowContext(ctx, `SELECT COUNT(*) FROM v_runs_valid`).Scan(&counts.RunsValid); err != nil {
		return counts, err
	}
	return counts, nil
}
