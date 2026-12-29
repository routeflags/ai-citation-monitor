package perplexity

import (
	"os"
	"reflect"
	"testing"
)

func TestSearchQueriesReadsSearchResultsQueries(t *testing.T) {
	raw, err := os.ReadFile("testdata/cited.json")
	if err != nil {
		t.Fatal(err)
	}
	if got := SearchQueries(raw); !reflect.DeepEqual(got, []string{"Example Shop 用語集"}) {
		t.Errorf("SearchQueries(cited) = %v", got)
	}

	raw, err = os.ReadFile("testdata/search-results-only.json")
	if err != nil {
		t.Fatal(err)
	}
	if got := SearchQueries(raw); !reflect.DeepEqual(got, []string{"Example Shop"}) {
		t.Errorf("SearchQueries(search-results-only) = %v", got)
	}
	if got := SearchQueries([]byte(`{"output":[{"type":"message"}]}`)); got != nil {
		t.Errorf("message only = %v, want nil", got)
	}
	if got := SearchQueries([]byte(`not json`)); got != nil {
		t.Errorf("malformed = %v, want nil", got)
	}
}
