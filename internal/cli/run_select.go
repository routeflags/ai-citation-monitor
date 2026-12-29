package cli

import (
	"sort"
	"strings"

	"github.com/routeflags/ai-citation-monitor/internal/storage/sqlite"
)

// selectRunQuestions narrows the active questions a run would plan to the
// requested question ids. The order stays the stored question_key order, so
// --limit still takes the first N of the selected set. An id that is not an
// active question is an error: silently planning nothing would look like a
// measurement of zero.
func selectRunQuestions(active []sqlite.Question, requested []string, flagUsed bool) ([]sqlite.Question, error) {
	if !flagUsed {
		return active, nil
	}
	ids, err := normaliseQuestionIDs(requested)
	if err != nil {
		return nil, err
	}
	wanted := make(map[string]bool, len(ids))
	for _, id := range ids {
		wanted[id] = true
	}
	selected := make([]sqlite.Question, 0, len(ids))
	for _, question := range active {
		if wanted[question.Key] {
			selected = append(selected, question)
			delete(wanted, question.Key)
		}
	}
	if len(wanted) > 0 {
		unknown := make([]string, 0, len(wanted))
		for id := range wanted {
			unknown = append(unknown, id)
		}
		sort.Strings(unknown)
		return nil, failf(ExitConfig, "usage",
			"unknown or inactive question id(s): %s", strings.Join(unknown, ", "))
	}
	return selected, nil
}

// normaliseQuestionIDs trims, drops empty entries and removes duplicates while
// keeping the operator's order.
func normaliseQuestionIDs(values []string) ([]string, error) {
	ids := make([]string, 0, len(values))
	seen := map[string]bool{}
	for _, value := range values {
		id := strings.TrimSpace(value)
		if id == "" || seen[id] {
			continue
		}
		seen[id] = true
		ids = append(ids, id)
	}
	if len(ids) == 0 {
		return nil, failf(ExitConfig, "usage", "--question-id needs at least one question id")
	}
	return ids, nil
}
