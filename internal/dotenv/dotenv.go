// Package dotenv implements the small, deliberate subset of .env syntax aicm
// accepts. It reads one file (the current directory's .env, never a parent) and
// never prints a value: callers get line numbers and key names only.
//
// The syntax is KEY=VALUE and full-line # comments. An optional `export ` prefix
// is accepted, matching single or double quotes around a value are removed, and
// duplicate keys keep the last value. There is no variable expansion, command
// substitution or escape processing.
package dotenv

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

// FileName is the one file the tool reads and init writes.
const FileName = ".env"

// Parsed is one .env file after parsing. Values never leave this package except
// through Resolver.Lookup, and no error carries a value.
type Parsed struct {
	Values     map[string]string
	LineErrors []int
	Duplicates []string
}

// Parse reads KEY=VALUE lines. A malformed line is recorded by its 1-based line
// number and skipped; parsing never fails as a whole, so one typo does not hide
// every credential in the file.
func Parse(data []byte) Parsed {
	parsed := Parsed{Values: map[string]string{}}
	lines := strings.Split(string(data), "\n")
	for index, raw := range lines {
		lineNumber := index + 1
		line := strings.TrimSuffix(raw, "\r")
		trimmed := strings.TrimSpace(line)
		if trimmed == "" || strings.HasPrefix(trimmed, "#") {
			continue
		}
		// `export KEY=VALUE` is accepted because it is common in shell snippets.
		// The prefix is not required and is never written by init.
		if strings.HasPrefix(trimmed, "export ") || strings.HasPrefix(trimmed, "export\t") {
			trimmed = strings.TrimSpace(trimmed[len("export"):])
		}
		equals := strings.IndexByte(trimmed, '=')
		if equals < 0 {
			parsed.LineErrors = append(parsed.LineErrors, lineNumber)
			continue
		}
		key := strings.TrimSpace(trimmed[:equals])
		if !validKey(key) {
			parsed.LineErrors = append(parsed.LineErrors, lineNumber)
			continue
		}
		value := strings.TrimSpace(trimmed[equals+1:])
		value = unquote(value)
		if _, exists := parsed.Values[key]; exists {
			parsed.Duplicates = appendUnique(parsed.Duplicates, key)
		}
		parsed.Values[key] = value
	}
	return parsed
}

// validKey is the shell variable shape: a letter or underscore, then letters,
// digits and underscores. A key that cannot be exported is not a credential name.
func validKey(key string) bool {
	if key == "" {
		return false
	}
	for index, char := range key {
		allowed := char == '_' || (char >= 'A' && char <= 'Z') || (char >= 'a' && char <= 'z') ||
			(index > 0 && char >= '0' && char <= '9')
		if !allowed {
			return false
		}
	}
	return true
}

// unquote removes one matching pair of surrounding quotes. Nothing inside is
// interpreted: `"a\\nb"` is the four characters a, backslash, n, b.
func unquote(value string) string {
	if len(value) < 2 {
		return value
	}
	first, last := value[0], value[len(value)-1]
	if (first == '"' || first == '\'') && first == last {
		return value[1 : len(value)-1]
	}
	return value
}

func appendUnique(values []string, value string) []string {
	for _, existing := range values {
		if existing == value {
			return values
		}
	}
	return append(values, value)
}

// Resolver is one loaded .env file. Process environment variables always win;
// the file is consulted only for keys the process does not define.
type Resolver struct {
	Path       string
	Exists     bool
	Mode       os.FileMode
	Values     map[string]string
	LineErrors []int
	Duplicates []string
}

// Load reads path. A missing file is not an error: it is an empty resolver.
func Load(path string) (*Resolver, error) {
	resolver := &Resolver{Path: path, Values: map[string]string{}}
	info, err := os.Stat(path)
	if errors.Is(err, os.ErrNotExist) {
		return resolver, nil
	}
	if err != nil {
		return nil, err
	}
	resolver.Exists = true
	resolver.Mode = info.Mode()
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	parsed := Parse(data)
	resolver.Values = parsed.Values
	resolver.LineErrors = parsed.LineErrors
	resolver.Duplicates = parsed.Duplicates
	return resolver, nil
}

// Loaded is the number of keys the file defines. It is a summary safe to print.
func (r *Resolver) Loaded() int {
	if r == nil {
		return 0
	}
	return len(r.Values)
}

// Lookup consults the process environment first, then the file.
func (r *Resolver) Lookup(key string) (string, bool) {
	if value, ok := os.LookupEnv(key); ok {
		return value, true
	}
	if r == nil {
		return "", false
	}
	value, ok := r.Values[key]
	return value, ok
}

// DisabledByEnv reports whether AICM_NO_DOTENV asks for the file to be ignored.
// The empty string and the usual false spellings keep it enabled.
func DisabledByEnv(value string) bool {
	switch strings.ToLower(strings.TrimSpace(value)) {
	case "", "0", "false", "no", "off":
		return false
	default:
		return true
	}
}

// WriteOptions selects how init treats an existing file. Neither flag means
// "leave an existing file alone".
type WriteOptions struct {
	Append  bool
	Replace bool
}

// WriteResult is a summary safe to print: no value is ever included.
type WriteResult struct {
	Path             string
	Written          bool
	Keys             int
	SkippedReason    string
	GitignoreChanged bool
	Existed          bool
	Mode             os.FileMode
}

// Write creates or updates path with values. It refuses a symlink and a file
// tracked by Git, creates a new file with 0600, preserves the mode of an
// existing file, and never touches an existing file without Append or Replace.
func Write(path string, values map[string]string, opts WriteOptions) (WriteResult, error) {
	result := WriteResult{Path: path, Keys: len(values)}
	if len(values) == 0 {
		result.SkippedReason = "no keys entered"
		return result, nil
	}
	if err := validateValues(values); err != nil {
		return result, err
	}
	info, err := os.Lstat(path)
	exists := err == nil
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return result, err
	}
	if exists {
		result.Existed = true
		result.Mode = info.Mode()
		if info.Mode()&os.ModeSymlink != 0 {
			return result, fmt.Errorf("%s is a symbolic link; refusing to write through it", path)
		}
	}
	tracked, err := IsTracked(path)
	if err != nil {
		return result, fmt.Errorf("cannot determine whether %s is tracked by Git: %w", path, err)
	}
	if tracked {
		return result, fmt.Errorf("%s is tracked by Git; refusing to write a secret to it", path)
	}
	// Ignore the file even when an existing one is left untouched: a secret that
	// is present but not written by this run is still a secret.
	changed, err := EnsureGitignore(filepath.Join(filepath.Dir(path), ".gitignore"))
	if err != nil {
		return result, err
	}
	result.GitignoreChanged = changed
	if exists && !opts.Append && !opts.Replace {
		result.SkippedReason = "file exists; pass --dotenv-append or --dotenv-replace"
		return result, nil
	}

	content, err := render(path, values, opts, exists)
	if err != nil {
		return result, err
	}
	mode := os.FileMode(0o600)
	if exists {
		mode = info.Mode().Perm()
	}
	if err := writeAtomic(path, content, mode, exists); err != nil {
		return result, err
	}
	result.Written = true
	return result, nil
}

// writeAtomic writes a sibling temp file and renames it over the target. The
// rename replaces a symlink itself rather than following it, and the final
// Lstat closes the window where the target could be swapped between the first
// check and the write. A failure leaves the old file intact.
func writeAtomic(path string, content []byte, mode os.FileMode, existed bool) error {
	temp, err := os.CreateTemp(filepath.Dir(path), ".env-aicm-*")
	if err != nil {
		return err
	}
	tempName := temp.Name()
	defer func() { _ = os.Remove(tempName) }()
	if err := temp.Chmod(mode); err != nil {
		temp.Close()
		return err
	}
	if _, err := temp.Write(content); err != nil {
		temp.Close()
		return err
	}
	if err := temp.Sync(); err != nil {
		temp.Close()
		return err
	}
	if err := temp.Close(); err != nil {
		return err
	}
	if info, err := os.Lstat(path); err == nil {
		if info.Mode()&os.ModeSymlink != 0 {
			return fmt.Errorf("%s is a symbolic link; refusing to write through it", path)
		}
		if !existed {
			return fmt.Errorf("%s appeared while writing; refusing to replace it", path)
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return os.Rename(tempName, path)
}

func validateValues(values map[string]string) error {
	for key, value := range values {
		if !validKey(key) {
			return fmt.Errorf("invalid environment variable name %q", key)
		}
		if strings.ContainsAny(value, "\n\r\x00") {
			return fmt.Errorf("the value for %s contains a newline or NUL; refusing to write it", key)
		}
	}
	return nil
}

func render(path string, values map[string]string, opts WriteOptions, exists bool) ([]byte, error) {
	assignments := assignmentLines(values)
	if !exists {
		return []byte(header() + strings.Join(assignments, "\n") + "\n"), nil
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	if opts.Replace {
		return []byte(header() + strings.Join(assignments, "\n") + "\n"), nil
	}
	return upsert(data, values), nil
}

func header() string {
	return "# aicm credentials. This file is read from the current directory.\n" +
		"# aicm never prints these values. Never commit it.\n"
}

func assignmentLines(values map[string]string) []string {
	keys := make([]string, 0, len(values))
	for key := range values {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	lines := make([]string, 0, len(keys))
	for _, key := range keys {
		lines = append(lines, assignment(key, values[key]))
	}
	return lines
}

func assignment(key, value string) string {
	// Our parser removes one matching pair of surrounding quotes. If the value
	// itself starts and ends with the same quote, wrap it in the other quote so
	// the pair we add is the one the parser removes.
	if len(value) >= 2 && (value[0] == '\'' || value[0] == '"') && value[0] == value[len(value)-1] {
		outer := byte('"')
		if value[0] == '"' {
			outer = '\''
		}
		return key + "=" + string(outer) + value + string(outer)
	}
	// Our parser trims around the value; quote only when that would lose data.
	if strings.TrimSpace(value) != value {
		return key + `="` + value + `"`
	}
	return key + "=" + value
}

// upsert keeps every other line and replaces or appends the keys init writes.
func upsert(data []byte, values map[string]string) []byte {
	lines := strings.Split(string(data), "\n")
	if len(lines) > 0 && lines[len(lines)-1] == "" {
		lines = lines[:len(lines)-1]
	}
	handled := map[string]bool{}
	for index, raw := range lines {
		line := strings.TrimSuffix(raw, "\r")
		trimmed := strings.TrimSpace(line)
		prefix := ""
		if strings.HasPrefix(trimmed, "export ") || strings.HasPrefix(trimmed, "export\t") {
			prefix = "export "
			trimmed = strings.TrimSpace(trimmed[len("export"):])
		}
		equals := strings.IndexByte(trimmed, '=')
		if equals < 0 {
			continue
		}
		key := strings.TrimSpace(trimmed[:equals])
		if value, ok := values[key]; ok && validKey(key) {
			lines[index] = prefix + assignment(key, value)
			handled[key] = true
		}
	}
	for _, key := range sortedKeys(values) {
		if !handled[key] {
			lines = append(lines, assignment(key, values[key]))
		}
	}
	return []byte(strings.Join(lines, "\n") + "\n")
}

func sortedKeys(values map[string]string) []string {
	keys := make([]string, 0, len(values))
	for key := range values {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	return keys
}
