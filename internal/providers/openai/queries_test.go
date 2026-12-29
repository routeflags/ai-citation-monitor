package openai

import (
	"os"
	"reflect"
	"testing"
)

func TestSearchQueriesReadsWebSearchCalls(t *testing.T) {
	raw, err := os.ReadFile("testdata/cited.json")
	if err != nil {
		t.Fatal(err)
	}
	if got := SearchQueries(raw); !reflect.DeepEqual(got, []string{"THCVとTHCの違い"}) {
		t.Errorf("SearchQueries(cited) = %v", got)
	}

	cases := []struct {
		name string
		raw  string
		want []string
	}{
		{
			name: "action.queries array",
			raw:  `{"output":[{"type":"web_search_call","action":{"type":"search","queries":["a","b"]}}]}`,
			want: []string{"a", "b"},
		},
		{
			name: "no action",
			raw:  `{"output":[{"type":"web_search_call","status":"completed"}]}`,
			want: nil,
		},
		{
			name: "not a web search call",
			raw:  `{"output":[{"type":"message","action":{"query":"ignored"}}]}`,
			want: nil,
		},
		{
			name: "malformed body",
			raw:  `not json`,
			want: nil,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := SearchQueries([]byte(tc.raw)); !reflect.DeepEqual(got, tc.want) {
				t.Errorf("SearchQueries(%s) = %v, want %v", tc.name, got, tc.want)
			}
		})
	}
}
