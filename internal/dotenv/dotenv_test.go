package dotenv

import (
	"encoding/binary"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// permissionBitsComparable reports whether a POSIX mode can be asserted. Windows
// maps Chmod and Stat permissions to a single read-only bit, so 0600 and 0640
// both read back as 0666 there; the write still asks for 0600 with os.OpenFile,
// but access control on that platform is an ACL question, not a mode question.
func permissionBitsComparable() bool { return runtime.GOOS != "windows" }

func TestParseAcceptsTheDocumentedSubset(t *testing.T) {
	parsed := Parse([]byte(`# comment

OPENAI_API_KEY=secret-value
export GEMINI_API_KEY="quoted value"
SINGLE='single value'
INLINE=value # not a comment
EMPTY=
HOME=$HOME
DUP=one
DUP=two
BAD LINE
=no-key
1BAD=x
`))

	want := map[string]string{
		"OPENAI_API_KEY": "secret-value",
		"GEMINI_API_KEY": "quoted value",
		"SINGLE":         "single value",
		"INLINE":         "value # not a comment",
		"EMPTY":          "",
		"HOME":           "$HOME",
		"DUP":            "two",
	}
	for key, value := range want {
		if got := parsed.Values[key]; got != value {
			t.Errorf("%s = %q, want %q", key, got, value)
		}
	}
	if len(parsed.LineErrors) != 3 || parsed.LineErrors[0] != 11 || parsed.LineErrors[1] != 12 || parsed.LineErrors[2] != 13 {
		t.Errorf("line errors = %v, want [11 12 13]", parsed.LineErrors)
	}
	if len(parsed.Duplicates) != 1 || parsed.Duplicates[0] != "DUP" {
		t.Errorf("duplicates = %v, want [DUP]", parsed.Duplicates)
	}
}

func TestParseDoesNotPutLineContentInErrors(t *testing.T) {
	// The malformed line contains a secret. Parse records only its number.
	parsed := Parse([]byte("OPENAI_API_KEY=good\nsk-secret-value-without-equals\n"))
	if len(parsed.LineErrors) != 1 || parsed.LineErrors[0] != 2 {
		t.Fatalf("line errors = %v, want [2]", parsed.LineErrors)
	}
	for _, value := range parsed.Values {
		if strings.Contains(value, "sk-secret") {
			t.Fatalf("a malformed line leaked into values: %q", value)
		}
	}
}

func TestResolverProcessEnvironmentWins(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, ".env")
	if err := os.WriteFile(path, []byte("AICM_TEST_KEY=file-value\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	resolver, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}

	t.Setenv("AICM_TEST_KEY", "process-value")
	if got, ok := resolver.Lookup("AICM_TEST_KEY"); !ok || got != "process-value" {
		t.Errorf("process value = %q, %v; want process-value, true", got, ok)
	}
	t.Setenv("AICM_TEST_KEY", "")
	if got, ok := resolver.Lookup("AICM_TEST_KEY"); !ok || got != "" {
		t.Errorf("empty process value = %q, %v; want empty, true", got, ok)
	}

	unsetEnvironment(t, "AICM_TEST_KEY")
	if got, ok := resolver.Lookup("AICM_TEST_KEY"); !ok || got != "file-value" {
		t.Errorf("file value = %q, %v; want file-value, true", got, ok)
	}
}

func TestLoadMissingFileIsEmpty(t *testing.T) {
	resolver, err := Load(filepath.Join(t.TempDir(), ".env"))
	if err != nil {
		t.Fatal(err)
	}
	if resolver.Exists || resolver.Loaded() != 0 {
		t.Errorf("missing file = exists %v, loaded %d", resolver.Exists, resolver.Loaded())
	}
}

func TestWriteCreates0600AndIgnoresDotEnv(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, ".env")
	result, err := Write(path, map[string]string{"OPENAI_API_KEY": "secret"}, WriteOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if !result.Written || result.Keys != 1 {
		t.Errorf("result = %+v", result)
	}
	if permissionBitsComparable() {
		info, err := os.Stat(path)
		if err != nil {
			t.Fatal(err)
		}
		if got := info.Mode().Perm(); got != 0o600 {
			t.Errorf("mode = %04o, want 0600", got)
		}
	}
	data, _ := os.ReadFile(path)
	if !strings.Contains(string(data), "OPENAI_API_KEY=secret") {
		t.Errorf("written file = %q", data)
	}
	gitignore, err := os.ReadFile(filepath.Join(dir, ".gitignore"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(gitignore), ".env") {
		t.Errorf(".gitignore = %q", gitignore)
	}
}

func TestWriteProtectsAnExistingFileUnlessAsked(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, ".env")
	if err := os.WriteFile(path, []byte("KEEP=1\nOPENAI_API_KEY=old\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	result, err := Write(path, map[string]string{"OPENAI_API_KEY": "new"}, WriteOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if result.Written || !strings.Contains(result.SkippedReason, "exists") {
		t.Errorf("result = %+v", result)
	}
	data, _ := os.ReadFile(path)
	if string(data) != "KEEP=1\nOPENAI_API_KEY=old\n" {
		t.Errorf("existing file changed: %q", data)
	}
}

func TestWriteAppendUpdatesKeysAndKeepsOtherLines(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, ".env")
	if err := os.WriteFile(path, []byte("KEEP=1\nOPENAI_API_KEY=old\n# comment\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	result, err := Write(path, map[string]string{
		"OPENAI_API_KEY": "new", "NEW_KEY": "added",
	}, WriteOptions{Append: true})
	if err != nil {
		t.Fatal(err)
	}
	if !result.Written {
		t.Errorf("result = %+v", result)
	}
	data, _ := os.ReadFile(path)
	text := string(data)
	for _, want := range []string{"KEEP=1", "OPENAI_API_KEY=new", "NEW_KEY=added", "# comment"} {
		if !strings.Contains(text, want) {
			t.Errorf("append result lacks %q:\n%s", want, text)
		}
	}
	if strings.Contains(text, "OPENAI_API_KEY=old") {
		t.Errorf("append kept the old value:\n%s", text)
	}
}

func TestWriteAppendKeepsAnExportPrefix(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, ".env")
	if err := os.WriteFile(path, []byte("export OPENAI_API_KEY=old\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := Write(path, map[string]string{"OPENAI_API_KEY": "new"}, WriteOptions{Append: true}); err != nil {
		t.Fatal(err)
	}
	data, _ := os.ReadFile(path)
	if !strings.Contains(string(data), "export OPENAI_API_KEY=new") {
		t.Errorf("append dropped the export prefix: %q", data)
	}
}

func TestWriteReplaceDropsOtherKeys(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, ".env")
	if err := os.WriteFile(path, []byte("KEEP=1\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := Write(path, map[string]string{"NEW_KEY": "new"}, WriteOptions{Replace: true}); err != nil {
		t.Fatal(err)
	}
	data, _ := os.ReadFile(path)
	if strings.Contains(string(data), "KEEP=1") || !strings.Contains(string(data), "NEW_KEY=new") {
		t.Errorf("replace result = %q", data)
	}
}

func TestWriteRoundTripsAQuoteWrappedValue(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, ".env")
	values := map[string]string{"DOUBLE": `"quoted"`, "SINGLE": `'quoted'`}
	if _, err := Write(path, values, WriteOptions{}); err != nil {
		t.Fatal(err)
	}
	resolver, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	for key, want := range values {
		if got := resolver.Values[key]; got != want {
			t.Errorf("%s = %q, want %q", key, got, want)
		}
	}
}

func TestWritePreservesAnExistingMode(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, ".env")
	if err := os.WriteFile(path, []byte("KEEP=1\n"), 0o640); err != nil {
		t.Fatal(err)
	}
	if _, err := Write(path, map[string]string{"OPENAI_API_KEY": "secret"}, WriteOptions{Append: true}); err != nil {
		t.Fatal(err)
	}
	if permissionBitsComparable() {
		info, err := os.Stat(path)
		if err != nil {
			t.Fatal(err)
		}
		if got := info.Mode().Perm(); got != 0o640 {
			t.Errorf("mode = %04o, want the existing 0640 (no automatic chmod)", got)
		}
	}
}

func TestWriteRefusesASymlink(t *testing.T) {
	dir := t.TempDir()
	target := filepath.Join(dir, "target.env")
	if err := os.WriteFile(target, []byte("KEEP=1\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(dir, ".env")
	if err := os.Symlink(target, link); err != nil {
		// Windows without developer mode cannot create a symlink; the refusal
		// itself is still covered on the platforms that can.
		t.Skipf("cannot create a symlink here: %v", err)
	}
	_, err := Write(link, map[string]string{"NEW_KEY": "new"}, WriteOptions{Append: true})
	if err == nil || !strings.Contains(err.Error(), "symbolic link") {
		t.Fatalf("error = %v, want symbolic link refusal", err)
	}
	data, _ := os.ReadFile(target)
	if string(data) != "KEEP=1\n" {
		t.Errorf("symlink target changed: %q", data)
	}
}

func TestWriteRefusesAGitTrackedFile(t *testing.T) {
	repo := t.TempDir()
	if err := os.Mkdir(filepath.Join(repo, ".git"), 0o755); err != nil {
		t.Fatal(err)
	}
	writeFakeIndex(t, filepath.Join(repo, ".git", "index"), ".env")
	path := filepath.Join(repo, ".env")
	tracked, err := IsTracked(path)
	if err != nil {
		t.Fatal(err)
	}
	if !tracked {
		t.Fatal("IsTracked = false, want true")
	}
	_, err = Write(path, map[string]string{"OPENAI_API_KEY": "secret"}, WriteOptions{})
	if err == nil || !strings.Contains(err.Error(), "tracked") {
		t.Fatalf("error = %v, want tracked refusal", err)
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Errorf("the tracked file was written: %v", err)
	}
}

func TestWriteRefusesAGitTrackedFileWithExtendedFlags(t *testing.T) {
	repo := t.TempDir()
	if err := os.Mkdir(filepath.Join(repo, ".git"), 0o755); err != nil {
		t.Fatal(err)
	}
	writeExtendedFakeIndex(t, filepath.Join(repo, ".git", "index"), ".env")
	path := filepath.Join(repo, ".env")
	tracked, err := IsTracked(path)
	if err != nil {
		t.Fatal(err)
	}
	if !tracked {
		t.Fatal("a v3 index entry with extended flags must still be tracked")
	}
	if _, err := Write(path, map[string]string{"OPENAI_API_KEY": "secret"}, WriteOptions{}); err == nil {
		t.Fatal("a tracked .env with extended flags was written")
	}
}

func TestEnsureGitignoreAppendsOnlyOnce(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, ".gitignore")
	if err := os.WriteFile(path, []byte("dist\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	changed, err := EnsureGitignore(path)
	if err != nil || !changed {
		t.Fatalf("changed = %v, err = %v", changed, err)
	}
	data, _ := os.ReadFile(path)
	if strings.Count(string(data), ".env") != 1 || !strings.HasSuffix(string(data), "\n") {
		t.Errorf(".gitignore = %q", data)
	}
	changed, err = EnsureGitignore(path)
	if err != nil || changed {
		t.Fatalf("second changed = %v, err = %v", changed, err)
	}
}

func unsetEnvironment(t *testing.T, key string) {
	t.Helper()
	old, ok := os.LookupEnv(key)
	if err := os.Unsetenv(key); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if ok {
			_ = os.Setenv(key, old)
			return
		}
		_ = os.Unsetenv(key)
	})
}

// writeFakeIndex writes a minimal version 2 index with one entry. It lets the
// tracked-file refusal be tested without invoking git.
func writeFakeIndex(t *testing.T, path, name string) {
	t.Helper()
	writeIndexEntry(t, path, name, 2, 0, false)
}

// writeExtendedFakeIndex is a version 3 index with the extended-flags field
// present, which is what skip-worktree / intent-to-add entries use. The path
// starts two bytes later than in the plain form.
func writeExtendedFakeIndex(t *testing.T, path, name string) {
	t.Helper()
	writeIndexEntry(t, path, name, 3, 0, true)
}

func writeIndexEntry(t *testing.T, path, name string, version uint32, extendedFlags uint16, extended bool) {
	t.Helper()
	extra := 0
	flags := uint16(len(name))
	if extended {
		extra = 2
		flags |= 0x4000
	}
	entryLength := (62 + extra + len(name) + 8) &^ 7
	entry := make([]byte, entryLength)
	binary.BigEndian.PutUint16(entry[60:62], flags)
	if extended {
		binary.BigEndian.PutUint16(entry[62:64], extendedFlags)
	}
	copy(entry[62+extra:], name)
	data := make([]byte, 12, 12+entryLength)
	copy(data[0:4], "DIRC")
	binary.BigEndian.PutUint32(data[4:8], version)
	binary.BigEndian.PutUint32(data[8:12], 1)
	data = append(data, entry...)
	if err := os.WriteFile(path, data, 0o644); err != nil {
		t.Fatal(err)
	}
}
