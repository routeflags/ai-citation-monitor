package dotenv

import (
	"errors"
	"os"
	"strings"
)

// EnsureGitignore adds .env to path when it is not already ignored. It returns
// whether the file changed. An absent .gitignore is created; an existing one
// keeps its other lines and mode.
func EnsureGitignore(path string) (bool, error) {
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		if err := os.WriteFile(path, []byte("# aicm credentials (never commit)\n.env\n"), 0o644); err != nil {
			return false, err
		}
		return true, nil
	}
	if err != nil {
		return false, err
	}
	for _, line := range strings.Split(string(data), "\n") {
		trimmed := strings.TrimSpace(line)
		if trimmed == ".env" || trimmed == "/.env" || trimmed == "*.env" || trimmed == ".env*" {
			return false, nil
		}
	}
	content := string(data)
	if content != "" && !strings.HasSuffix(content, "\n") {
		content += "\n"
	}
	content += ".env\n"
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		return false, err
	}
	return true, nil
}
