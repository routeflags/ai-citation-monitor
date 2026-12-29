package anthropic

import (
	"encoding/json"
	"strings"
)

// SearchQueries extracts the searches Claude ran from the stored raw response:
// content[] blocks of type "server_tool_use" whose name is "web_search", with
// input.query (or input.queries). Malformed or unrelated bodies return nil.
func SearchQueries(raw []byte) []string {
	var payload struct {
		Content []struct {
			Type  string          `json:"type"`
			Name  string          `json:"name"`
			Input json.RawMessage `json:"input"`
		} `json:"content"`
	}
	if err := json.Unmarshal(raw, &payload); err != nil {
		return nil
	}
	queries := []string{}
	for _, block := range payload.Content {
		if block.Type != "server_tool_use" || block.Name != "web_search" || len(block.Input) == 0 {
			continue
		}
		var input struct {
			Queries []string `json:"queries"`
			Query   string   `json:"query"`
		}
		if err := json.Unmarshal(block.Input, &input); err != nil {
			continue
		}
		if len(input.Queries) > 0 {
			for _, query := range input.Queries {
				if strings.TrimSpace(query) != "" {
					queries = append(queries, query)
				}
			}
		} else if strings.TrimSpace(input.Query) != "" {
			queries = append(queries, input.Query)
		}
	}
	if len(queries) == 0 {
		return nil
	}
	return queries
}
