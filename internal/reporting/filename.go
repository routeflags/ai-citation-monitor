// Package reporting renders the Markdown report and decides its file name.
//
// The file name carries every group condition (period, provider, model, stage and
// the question set hashes), so two runs of the same period with different
// conditions can never overwrite each other (the bug fixed during extraction).
package reporting

import (
	"strings"

	"github.com/routeflags/ai-citation-monitor/internal/analysis"
)

// FileName builds the report file name from the conditions actually present.
func FileName(period analysis.Period, conditions analysis.Conditions) string {
	parts := []string{"report", sanitize(period.Label)}
	parts = append(parts, sanitize(joinOrAll(conditions.Providers, "all-providers")))
	parts = append(parts, sanitize(joinOrAll(conditions.Models, "all-models")))
	parts = append(parts, sanitize(joinOrAll(conditions.Stages, "all-stages")))
	if questionSet := questionSetPart(conditions); questionSet != "" {
		parts = append(parts, questionSet)
	}
	return strings.Join(parts, "-") + ".md"
}

// questionSetPart names every question set the report aggregated. A report that
// mixes sets must not carry one hash: the name would claim a measurement the
// contents are not (issue #22, D32). Several values are listed with the same "+"
// the providers, models and stages use, in the order buildConditions sorted them.
// "unrecorded" stands for the runs that named no set, which D24 already counts as
// a value of its own.
func questionSetPart(conditions analysis.Conditions) string {
	values := make([]string, 0, len(conditions.QuestionSetSHA256s)+1)
	for _, sha := range conditions.QuestionSetSHA256s {
		values = append(values, shortSHA(sha))
	}
	if conditions.QuestionSetUnrecorded {
		values = append(values, unrecordedSetMarker)
	}
	if len(values) == 0 {
		return ""
	}
	return "qs-" + sanitize(strings.Join(values, "+"))
}

// unrecordedSetMarker is the file-name value of a run that recorded no question set.
const unrecordedSetMarker = "unrecorded"

// shortSHA is the twelve-character prefix a report name and the conditions table
// print. It is also the value --question-set-sha256 accepts as a prefix (D32).
func shortSHA(sha string) string {
	if len(sha) > 12 {
		return sha[:12]
	}
	return sha
}

func joinOrAll(values []string, fallback string) string {
	if len(values) == 0 {
		return fallback
	}
	cleaned := make([]string, 0, len(values))
	for _, value := range values {
		if trimmed := strings.TrimSpace(value); trimmed != "" {
			cleaned = append(cleaned, trimmed)
		}
	}
	if len(cleaned) == 0 {
		return fallback
	}
	return strings.Join(cleaned, "+")
}

// sanitize keeps file names portable: no path separators, no colons.
func sanitize(value string) string {
	replacer := strings.NewReplacer(
		"/", "-", "\\", "-", ":", "_", " ", "_", "..", ".",
	)
	value = replacer.Replace(value)
	if value == "" {
		return "unknown"
	}
	return value
}
