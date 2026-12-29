package perplexity

import (
	"encoding/json"
	"strings"
)

// SearchQueries extracts the searches Perplexity ran from the stored raw
// response: output[].type == "search_results" queries[]. Malformed or unrelated
// bodies return nil.
func SearchQueries(raw []byte) []string {
	var payload struct {
		Output []struct {
			Type    string   `json:"type"`
			Queries []string `json:"queries"`
		} `json:"output"`
	}
	if err := json.Unmarshal(raw, &payload); err != nil {
		return nil
	}
	queries := []string{}
	for _, item := range payload.Output {
		if item.Type != "search_results" {
			continue
		}
		for _, query := range item.Queries {
			if strings.TrimSpace(query) != "" {
				queries = append(queries, query)
			}
		}
	}
	if len(queries) == 0 {
		return nil
	}
	return queries
}
