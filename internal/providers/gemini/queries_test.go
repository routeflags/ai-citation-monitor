package gemini

import (
	"os"
	"reflect"
	"testing"
)

func TestSearchQueriesReadsGroundingQueries(t *testing.T) {
	raw, err := os.ReadFile("testdata/cited.json")
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"HHBD とは", "HHBD 成分 規制"}
	if got := SearchQueries(raw); !reflect.DeepEqual(got, want) {
		t.Errorf("SearchQueries(cited) = %v, want %v", got, want)
	}
	if got := SearchQueries([]byte(`{"candidates":[{"content":{}}]}`)); got != nil {
		t.Errorf("no grounding metadata = %v, want nil", got)
	}
	if got := SearchQueries([]byte(`not json`)); got != nil {
		t.Errorf("malformed = %v, want nil", got)
	}
}
