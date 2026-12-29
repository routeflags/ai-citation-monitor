package cli

import (
	"github.com/routeflags/ai-citation-monitor/internal/providers/anthropic"
	"github.com/routeflags/ai-citation-monitor/internal/providers/gemini"
	"github.com/routeflags/ai-citation-monitor/internal/providers/grok"
	"github.com/routeflags/ai-citation-monitor/internal/providers/openai"
	"github.com/routeflags/ai-citation-monitor/internal/providers/perplexity"
	"github.com/routeflags/ai-citation-monitor/internal/storage/sqlite"
)

// searchQueriesFor dispatches to the adapter that owns the provider's JSON
// shape. Parsing stays in internal/providers/<name>; this function only routes
// by the provider recorded on the run.
func searchQueriesFor(provider string, raw []byte) []string {
	switch provider {
	case "openai":
		return openai.SearchQueries(raw)
	case "gemini":
		return gemini.SearchQueries(raw)
	case "anthropic":
		return anthropic.SearchQueries(raw)
	case "perplexity":
		return perplexity.SearchQueries(raw)
	case "grok":
		return grok.SearchQueries(raw)
	default:
		return nil
	}
}

// searchQueriesByRun extracts the search queries for every response read from
// the database, keyed by run id.
func searchQueriesByRun(runs []sqlite.Run, responses []sqlite.ResponseRow) map[int64][]string {
	providerByRun := make(map[int64]string, len(runs))
	for _, run := range runs {
		providerByRun[run.ID] = run.Provider
	}
	queries := make(map[int64][]string, len(responses))
	for _, response := range responses {
		queries[response.RunID] = searchQueriesFor(providerByRun[response.RunID], []byte(response.RawResponseJSON))
	}
	return queries
}
