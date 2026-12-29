package openai

import (
	"encoding/json"
	"strings"
)

// SearchQueries extracts the search queries the model sent from the stored raw
// response: output[].type == "web_search_call", action.queries (an array) or
// action.query (the singular field the Responses API also emits). It is read
// after the fact for `aicm show` / `aicm export --with-queries`; the adapter
// still owns provider JSON shapes. Malformed or unrelated bodies return nil.
func SearchQueries(raw []byte) []string {
	var payload struct {
		Output []struct {
			Type   string          `json:"type"`
			Action json.RawMessage `json:"action"`
		} `json:"output"`
	}
	if err := json.Unmarshal(raw, &payload); err != nil {
		return nil
	}
	queries := []string{}
	for _, item := range payload.Output {
		if item.Type != "web_search_call" || len(item.Action) == 0 {
			continue
		}
		var action struct {
			Queries []string `json:"queries"`
			Query   string   `json:"query"`
		}
		if err := json.Unmarshal(item.Action, &action); err != nil {
			continue
		}
		if len(action.Queries) > 0 {
			for _, query := range action.Queries {
				if strings.TrimSpace(query) != "" {
					queries = append(queries, query)
				}
			}
		} else if strings.TrimSpace(action.Query) != "" {
			queries = append(queries, action.Query)
		}
	}
	if len(queries) == 0 {
		return nil
	}
	return queries
}
