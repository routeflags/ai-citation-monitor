package gemini

import (
	"encoding/json"
	"strings"
)

// SearchQueries extracts the searches Gemini ran from the stored raw response:
// candidates[].groundingMetadata.webSearchQueries. Malformed or unrelated bodies
// return nil.
func SearchQueries(raw []byte) []string {
	var payload struct {
		Candidates []struct {
			GroundingMetadata *struct {
				WebSearchQueries []string `json:"webSearchQueries"`
			} `json:"groundingMetadata"`
		} `json:"candidates"`
	}
	if err := json.Unmarshal(raw, &payload); err != nil {
		return nil
	}
	queries := []string{}
	for _, candidate := range payload.Candidates {
		if candidate.GroundingMetadata == nil {
			continue
		}
		for _, query := range candidate.GroundingMetadata.WebSearchQueries {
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
