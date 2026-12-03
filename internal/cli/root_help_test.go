package cli

import (
	"bytes"
	"strings"
	"testing"
	"time"
)

// The root help is the only entry point an installed binary has to the usage
// skill (.agents/ is not in the release archive), so both routes are pinned here:
// the source checkout path and the stable GitHub URL. The test fixes the wording
// as well, so help cannot drift away from the README's name for the skill.
func TestRootHelpPointsAtTheUsageSkill(t *testing.T) {
	var out, errOut bytes.Buffer
	app := &App{
		Out: &out,
		Err: &errOut,
		In:  strings.NewReader(""),
		Now: func() time.Time { return time.Date(2026, 12, 3, 0, 0, 0, 0, time.UTC) },
	}
	root := app.Root()
	root.SetOut(&out)
	root.SetErr(&errOut)
	root.SetArgs([]string{"--help"})
	if err := root.Execute(); err != nil {
		t.Fatalf("aicm --help: %v", err)
	}
	help := out.String()

	if !strings.Contains(help, usageSkillHelp) {
		t.Fatalf("root help does not carry the skill block:\n%s", help)
	}
	for _, want := range []string{
		"aicm-usage skill",
		usageSkillPath,
		usageSkillURL,
	} {
		if !strings.Contains(help, want) {
			t.Errorf("root help does not mention %q:\n%s", want, help)
		}
	}

	// One local path and one URL: the installed binary cannot use the path, and a
	// duplicated skill body would make the help long again.
	if got := strings.Count(help, "SKILL.md"); got != 2 {
		t.Errorf("root help mentions SKILL.md %d times, want 2 (source path and URL)", got)
	}
}
