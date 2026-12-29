package anthropic

import (
	"os"
	"reflect"
	"testing"
)

func TestSearchQueriesReadsServerToolUseInput(t *testing.T) {
	raw, err := os.ReadFile("testdata/cited.json")
	if err != nil {
		t.Fatal(err)
	}
	if got := SearchQueries(raw); !reflect.DeepEqual(got, []string{"thcv glossary"}) {
		t.Errorf("SearchQueries(cited) = %v", got)
	}
	if got := SearchQueries([]byte(`{"content":[{"type":"text","text":"hi"}]}`)); got != nil {
		t.Errorf("text only = %v, want nil", got)
	}
	if got := SearchQueries([]byte(`not json`)); got != nil {
		t.Errorf("malformed = %v, want nil", got)
	}
}
