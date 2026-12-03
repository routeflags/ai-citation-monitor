package cli

import (
	"fmt"
	"os"

	"github.com/routeflags/ai-citation-monitor/internal/dotenv"
)

// initDotenvResult is the safe summary of the credential half of init.
type initDotenvResult struct {
	Path             string
	Keys             int
	Written          bool
	SkippedReason    string
	GitignoreChanged bool
}

// describe is the one-line human summary. It never contains a value.
func (r initDotenvResult) describe() string {
	if r.Written {
		line := fmt.Sprintf("%d key(s) written to %s", r.Keys, r.Path)
		if r.GitignoreChanged {
			line += "; .env added to .gitignore"
		}
		return line
	}
	line := "not written"
	if r.SkippedReason != "" {
		line += " (" + r.SkippedReason + ")"
	}
	if r.GitignoreChanged {
		line += "; .env added to .gitignore"
	}
	return line
}

// writeInitDotenv writes the keys collected by the hidden prompts. It refuses a
// tracked or symbolic-link .env inside dotenv.Write, before the configuration is
// saved, and reports only a summary.
func (a *App) writeInitDotenv(keys map[string]string, opts initOptions) (initDotenvResult, error) {
	result := initDotenvResult{Path: dotenv.FileName, Keys: len(keys)}
	if a.dotEnvDisabled() {
		result.SkippedReason = "dotenv disabled (--no-dotenv / AICM_NO_DOTENV)"
		return result, nil
	}
	if len(keys) == 0 {
		result.SkippedReason = "no keys entered"
		return result, nil
	}
	written, err := dotenv.Write(dotenv.FileName, keys, dotenv.WriteOptions{
		Append:  opts.dotenvAppend,
		Replace: opts.dotenvReplace,
	})
	if err != nil {
		return result, failf(ExitConfig, "dotenv_write_failed", "%v", err)
	}
	result.Written = written.Written
	result.SkippedReason = written.SkippedReason
	result.GitignoreChanged = written.GitignoreChanged
	if written.Existed && !written.Written {
		if permissions := written.Mode.Perm(); permissions&0o077 != 0 {
			fmt.Fprintf(a.Err, "warning: %s is accessible by other users (%04o); aicm does not change its mode\n",
				written.Path, permissions)
		}
	}
	if written.Written {
		if info, statErr := os.Stat(written.Path); statErr == nil {
			if permissions := info.Mode().Perm(); permissions&0o077 != 0 {
				fmt.Fprintf(a.Err, "warning: %s is accessible by other users (%04o); run chmod 600 %s\n",
					written.Path, permissions, written.Path)
			}
		}
	}
	return result, nil
}
