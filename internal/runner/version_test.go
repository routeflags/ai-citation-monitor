package runner

import (
	"strings"
	"testing"

	"github.com/routeflags/ai-citation-monitor/internal/domain"
)

// A release build injects the tag, and that version is what every record carries.
func TestVersionPrefersTheInjectedReleaseVersion(t *testing.T) {
	previous := Build
	t.Cleanup(func() { Build = previous })

	Build = "0.3.1"
	if got := Version(); got != "0.3.1" {
		t.Errorf("Version() = %q, want the injected 0.3.1", got)
	}
	want := "0.3.1+norm" + domain.NormalizerVersion
	if got := ToolVersion(); got != want {
		t.Errorf("ToolVersion() = %q, want %q", got, want)
	}
}

// Without the injection (`go install`, a plain `go build`, a test binary) the
// version comes from the Go build info, and a build with no module version is
// "dev". It must never report a stale hardcoded release number.
func TestVersionFallsBackWithoutAnInjectedVersion(t *testing.T) {
	previous := Build
	t.Cleanup(func() { Build = previous })

	Build = ""
	got := Version()
	if got == "" {
		t.Fatal("Version() is empty")
	}
	if strings.HasPrefix(got, "v") {
		t.Errorf("Version() = %q, want the tag without its v prefix", got)
	}
	if strings.HasSuffix(ToolVersion(), "+norm") {
		t.Errorf("ToolVersion() = %q, want the normaliser version appended", ToolVersion())
	}
}
