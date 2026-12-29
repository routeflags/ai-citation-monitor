package cli

import (
	"context"
	"strings"

	"github.com/routeflags/ai-citation-monitor/internal/storage/sqlite"
)

// Question-set narrowing, shared by report, compare and trends (D32).
//
// The filters narrow where period, provider, model and stage narrow: in the query
// that reads the runs, so the denominator of every rate is the runs of the selected
// question set alone. They change nothing about grouping (a group stays provider x
// model x stage) and nothing about the records.

// questionSetSHA256MinPrefix is the shortest hash prefix --question-set-sha256
// accepts. The report file name and the conditions table print twelve characters,
// so a value copied from a report clears it; anything shorter is far more likely to
// be a typo than a hash.
const questionSetSHA256MinPrefix = 8

// questionSetFlags are the two --question-set-* values as the command read them.
type questionSetFlags struct {
	version string
	sha256  string
}

// buildRunFilter turns the command conditions into the run query filter. The
// version is matched as recorded; the hash may be a unique prefix of a recorded
// one.
func buildRunFilter(
	ctx context.Context, db *sqlite.DB, provider, model, stage string, sets questionSetFlags,
) (sqlite.RunFilter, error) {
	filter := sqlite.RunFilter{
		Provider:           provider,
		Model:              model,
		Stage:              stage,
		QuestionSetVersion: strings.TrimSpace(sets.version),
	}
	if err := resolveQuestionSetSHA256(ctx, db, &filter, sets.sha256); err != nil {
		return sqlite.RunFilter{}, err
	}
	return filter, nil
}

// resolveQuestionSetSHA256 fills filter.QuestionSetSHA256 from the flag value: a
// full hash, or a prefix that identifies one recorded hash. An ambiguous prefix
// stops the command rather than measuring another question set (the same judgment
// as D29: never silently measure a different set). A prefix that matches nothing
// filters to nothing, which is the same "no runs" report any other filter gives.
func resolveQuestionSetSHA256(
	ctx context.Context, db *sqlite.DB, filter *sqlite.RunFilter, value string,
) error {
	value = strings.ToLower(strings.TrimSpace(value))
	if value == "" {
		return nil
	}
	if len(value) < questionSetSHA256MinPrefix || !isHexString(value) {
		return failf(ExitConfig, "usage",
			"--question-set-sha256 %q must be a sha256 or a prefix of at least %d hex characters",
			value, questionSetSHA256MinPrefix)
	}
	recorded, err := db.QuestionSetSHA256s(ctx)
	if err != nil {
		return failf(ExitConfig, "db_unavailable", "%v", err)
	}
	matches := make([]string, 0, 2)
	for _, sha := range recorded {
		if strings.HasPrefix(sha, value) {
			matches = append(matches, sha)
		}
	}
	switch len(matches) {
	case 0:
		filter.QuestionSetSHA256 = value
	case 1:
		filter.QuestionSetSHA256 = matches[0]
	default:
		// The candidates are printed in full: the reader has to paste one of them,
		// and a shortened pair could read identically when the hashes share the
		// prefix that was given.
		return failf(ExitConfig, "question_set_ambiguous",
			"--question-set-sha256 %s matches %d recorded question sets; pass a longer prefix or the full hash: %s",
			value, len(matches), strings.Join(matches, ", "))
	}
	return nil
}

// isHexString reports whether value is lower-case hexadecimal.
func isHexString(value string) bool {
	if value == "" {
		return false
	}
	for _, r := range value {
		if (r < '0' || r > '9') && (r < 'a' || r > 'f') {
			return false
		}
	}
	return true
}
