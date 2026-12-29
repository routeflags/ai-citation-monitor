package grok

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
	if got := SearchQueries(raw); !reflect.DeepEqual(got, []string{"thcv glossary"}) {
		t.Errorf("SearchQueries(cited) = %v", got)
	}

	queries := `{"output":[{"type":"web_search_call","action":{"type":"search","queries":["a","b"]}}]}`
	if got := SearchQueries([]byte(queries)); !reflect.DeepEqual(got, []string{"a", "b"}) {
		t.Errorf("action.queries = %v, want [a b]", got)
	}
	if got := SearchQueries([]byte(`{"output":[{"type":"message"}]}`)); got != nil {
		t.Errorf("no search call = %v, want nil", got)
	}
	if got := SearchQueries([]byte(`not json`)); got != nil {
		t.Errorf("malformed = %v, want nil", got)
	}
}
