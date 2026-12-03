package cli

import (
	"fmt"
	"os"

	"github.com/routeflags/ai-citation-monitor/internal/dotenv"
)

// loadDotEnv reads the current directory's .env once per command. It never
// prints a value: only the path, counts, key names and line numbers may appear.
func (a *App) loadDotEnv() {
	a.Env = nil
	if a.dotEnvDisabled() {
		return
	}
	resolver, err := dotenv.Load(dotenv.FileName)
	if err != nil {
		fmt.Fprintf(a.Err, "warning: cannot read %s: %v\n", dotenv.FileName, err)
		return
	}
	a.Env = resolver
	if !resolver.Exists {
		return
	}
	if permissions := resolver.Mode.Perm(); permissions&0o077 != 0 {
		fmt.Fprintf(a.Err, "warning: %s is accessible by other users (%04o); restrict it to 0600\n",
			resolver.Path, permissions)
	}
	for _, line := range resolver.LineErrors {
		fmt.Fprintf(a.Err, "warning: %s line %d is not KEY=VALUE; ignored\n", resolver.Path, line)
	}
	for _, key := range resolver.Duplicates {
		fmt.Fprintf(a.Err, "warning: %s defines %s more than once; the last value is used\n", resolver.Path, key)
	}
	a.Verbosef("dotenv: %d variables loaded from %s\n", resolver.Loaded(), resolver.Path)
}

// dotEnvDisabled is the one place --no-dotenv and AICM_NO_DOTENV meet, so the
// loader, init prompts and init writes cannot disagree.
func (a *App) dotEnvDisabled() bool {
	return a.NoDotEnv || dotenv.DisabledByEnv(os.Getenv("AICM_NO_DOTENV"))
}

// lookupEnv resolves one variable: the process environment first, then the
// current directory's .env. A nil resolver still answers from the process.
func (a *App) lookupEnv(key string) (string, bool) {
	return a.Env.Lookup(key)
}
