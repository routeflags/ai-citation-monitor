package cli

import (
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestDotEnvSuppliesAMissingCredential(t *testing.T) {
	h := newHarness(t)
	h.importQuestions()
	t.Chdir(h.dir)
	unsetEnvForTest(t, "OPENAI_API_KEY")
	const secret = "sk-dotenv-dry-run-secret"
	writeDotEnv(t, h.dir, "OPENAI_API_KEY="+secret+"\n", 0o600)

	code, stdout, stderr := h.run("run", "--provider", "openai", "--model", "gpt-test",
		"--repeat", "1", "--dry-run", "--verbose")
	if code != ExitOK {
		t.Fatalf("run --dry-run = %d: %s", code, stderr)
	}
	if !strings.Contains(stderr, "auth: openai OPENAI_API_KEY=set") {
		t.Errorf("auth state does not show the .env key:\n%s", stderr)
	}
	if !strings.Contains(stderr, "dotenv: 1 variables loaded from .env") {
		t.Errorf("dotenv summary = missing:\n%s", stderr)
	}
	assertNoSecret(t, secret, stdout, stderr)
}

func TestDotEnvCanBeDisabled(t *testing.T) {
	h := newHarness(t)
	h.importQuestions()
	t.Chdir(h.dir)
	unsetEnvForTest(t, "OPENAI_API_KEY")
	writeDotEnv(t, h.dir, "OPENAI_API_KEY=sk-dotenv-disabled-secret\n", 0o600)

	code, _, stderr := h.run("run", "--provider", "openai", "--model", "gpt-test",
		"--repeat", "1", "--dry-run", "--verbose", "--no-dotenv")
	if code != ExitOK {
		t.Fatalf("--no-dotenv dry-run = %d: %s", code, stderr)
	}
	if !strings.Contains(stderr, "auth: openai OPENAI_API_KEY=missing") {
		t.Errorf("--no-dotenv still used .env:\n%s", stderr)
	}
	assertNoSecret(t, "sk-dotenv-disabled-secret", stderr)

	t.Setenv("AICM_NO_DOTENV", "1")
	code, _, stderr = h.run("run", "--provider", "openai", "--model", "gpt-test",
		"--repeat", "1", "--dry-run", "--verbose")
	if code != ExitOK {
		t.Fatalf("AICM_NO_DOTENV dry-run = %d: %s", code, stderr)
	}
	if !strings.Contains(stderr, "auth: openai OPENAI_API_KEY=missing") {
		t.Errorf("AICM_NO_DOTENV still used .env:\n%s", stderr)
	}
}

func TestProcessEnvironmentWinsOverDotEnv(t *testing.T) {
	h := newHarness(t)
	h.importQuestions()
	t.Chdir(h.dir)
	writeDotEnv(t, h.dir, "OPENAI_API_KEY=sk-dotenv-file-secret\n", 0o600)
	t.Setenv("OPENAI_API_KEY", "sk-process-environment-secret")

	code, stdout, stderr := h.run("run", "--provider", "openai", "--model", "gpt-test",
		"--repeat", "1", "--yes", "--verbose")
	if code != ExitOK {
		t.Fatalf("run = %d: %s", code, stderr)
	}
	got, _ := h.openaiAuth.Load().(string)
	if got != "Bearer sk-process-environment-secret" {
		t.Errorf("Authorization = %q, want the process environment value", got)
	}
	assertNoSecret(t, "sk-process-environment-secret", stdout, stderr)
	assertNoSecret(t, "sk-dotenv-file-secret", stdout, stderr)
}

func TestDotEnvPermissionAndParseWarningsDoNotLeakValues(t *testing.T) {
	h := newHarness(t)
	h.importQuestions()
	t.Chdir(h.dir)
	unsetEnvForTest(t, "OPENAI_API_KEY")
	writeDotEnv(t, h.dir, "OPENAI_API_KEY=sk-dotenv-ok-secret\nsk-dotenv-malformed-secret\n", 0o644)
	if err := os.Chmod(filepath.Join(h.dir, ".env"), 0o644); err != nil {
		t.Fatal(err)
	}

	code, stdout, stderr := h.run("run", "--provider", "openai", "--model", "gpt-test",
		"--repeat", "1", "--dry-run")
	if code != ExitOK {
		t.Fatalf("run --dry-run = %d: %s", code, stderr)
	}
	if !strings.Contains(stderr, "line 2 is not KEY=VALUE") {
		t.Errorf("parse warning does not name the line:\n%s", stderr)
	}
	assertNoSecret(t, "sk-dotenv-malformed-secret", stdout, stderr)
	if runtime.GOOS != "windows" && !strings.Contains(stderr, "accessible by other users") {
		t.Errorf("missing permission warning:\n%s", stderr)
	}
}

func TestDotEnvSecretDoesNotReachOutputsOrDatabase(t *testing.T) {
	h := newHarness(t)
	h.importQuestions()
	t.Chdir(h.dir)
	unsetEnvForTest(t, "OPENAI_API_KEY")
	const secret = "sk-dotenv-real-run-secret"
	writeDotEnv(t, h.dir, "OPENAI_API_KEY="+secret+"\n", 0o600)

	code, stdout, stderr := h.run("run", "--provider", "openai", "--model", "gpt-test",
		"--repeat", "1", "--yes", "--verbose")
	if code != ExitOK {
		t.Fatalf("run = %d: %s", code, stderr)
	}
	assertNoSecret(t, secret, stdout, stderr)
	if auth, _ := h.openaiAuth.Load().(string); auth != "Bearer "+secret {
		t.Errorf("Authorization = %q, want the .env secret, not another value", auth)
	}
	for _, suffix := range []string{"", "-wal", "-shm"} {
		if data, err := os.ReadFile(h.dbPath + suffix); err == nil {
			assertNoSecret(t, secret, string(data))
		}
	}

	exportPath := filepath.Join(h.dir, "export.jsonl")
	if code, _, exportErr := h.run("export", "--format", "jsonl", "--out", exportPath); code != ExitOK {
		t.Fatalf("export = %d: %s", code, exportErr)
	}
	data, err := os.ReadFile(exportPath)
	if err != nil {
		t.Fatalf("read export: %v", err)
	}
	assertNoSecret(t, secret, string(data))

	code, reportOut, reportErr := h.run("report", "--period", "all", "--stdout")
	if code != ExitOK {
		t.Fatalf("report = %d: %s", code, reportErr)
	}
	assertNoSecret(t, secret, reportOut)

	raw := h.query("SELECT raw_response_json FROM responses LIMIT 1")
	assertNoSecret(t, secret, raw.text())
}

func TestDotEnvIsNotReadFromAParentDirectory(t *testing.T) {
	h := newHarness(t)
	h.importQuestions()
	parent := t.TempDir()
	writeDotEnv(t, parent, "OPENAI_API_KEY=sk-parent-directory-secret\n", 0o600)
	child := filepath.Join(parent, "project")
	if err := os.MkdirAll(child, 0o755); err != nil {
		t.Fatal(err)
	}
	t.Chdir(child)
	unsetEnvForTest(t, "OPENAI_API_KEY")

	code, stdout, stderr := h.run("run", "--provider", "openai", "--model", "gpt-test",
		"--repeat", "1", "--dry-run", "--verbose")
	if code != ExitOK {
		t.Fatalf("run --dry-run = %d: %s", code, stderr)
	}
	if !strings.Contains(stderr, "auth: openai OPENAI_API_KEY=missing") {
		t.Errorf("a parent .env was read:\n%s", stderr)
	}
	assertNoSecret(t, "sk-parent-directory-secret", stdout, stderr)
}

func TestDotEnvSecretDoesNotAppearInJSONOrFailure(t *testing.T) {
	h := newHarness(t)
	h.importQuestions()
	t.Chdir(h.dir)
	unsetEnvForTest(t, "OPENAI_API_KEY")
	const secret = "sk-dotenv-json-secret"
	writeDotEnv(t, h.dir, "OPENAI_API_KEY="+secret+"\n", 0o600)

	code, stdout, stderr := h.run("run", "--provider", "openai", "--model", "gpt-test",
		"--repeat", "1", "--dry-run", "--json")
	if code != ExitOK {
		t.Fatalf("json dry-run = %d: %s", code, stderr)
	}
	assertNoSecret(t, secret, stdout, stderr)
	if !json.Valid([]byte(stdout)) {
		t.Errorf("dry-run stdout is not JSON:\n%s", stdout)
	}

	h.openaiStatus = 401
	h.openaiBody = openAIInvalidKey
	code, stdout, stderr = h.run("run", "--provider", "openai", "--model", "gpt-test",
		"--repeat", "1", "--yes", "--json", "--verbose")
	if code != ExitAPI {
		t.Fatalf("failing run = %d, want %d: %s", code, ExitAPI, stderr)
	}
	assertNoSecret(t, secret, stdout, stderr)
}

func writeDotEnv(t *testing.T, dir, content string, mode os.FileMode) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(dir, ".env"), []byte(content), mode); err != nil {
		t.Fatal(err)
	}
}

func assertNoSecret(t *testing.T, secret string, outputs ...string) {
	t.Helper()
	for _, output := range outputs {
		if strings.Contains(output, secret) {
			t.Errorf("output contains the credential value %q", secret)
		}
	}
}
