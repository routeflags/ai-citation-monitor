package cli

import (
	"context"
	"fmt"
	"os"
	"path/filepath"

	"github.com/spf13/cobra"

	"github.com/routeflags/ai-citation-monitor/internal/analysis"
	"github.com/routeflags/ai-citation-monitor/internal/config"
	"github.com/routeflags/ai-citation-monitor/internal/i18n"
	"github.com/routeflags/ai-citation-monitor/internal/reporting"
	"github.com/routeflags/ai-citation-monitor/internal/storage/sqlite"
)

type reportOptions struct {
	period             string
	provider           string
	model              string
	stage              string
	questionSetVersion string
	questionSetSHA256  string
	compare            string
	out                string
	stdout             bool
}

func (a *App) reportCommand() *cobra.Command {
	opts := reportOptions{}
	cmd := &cobra.Command{
		Use:   "report",
		Short: "Render a Markdown report for a period",
		Long: `Render the Markdown report.

The file name carries the period and every group condition (provider, model,
stage, question set hash), so reports of different conditions never overwrite
each other. When a report aggregates more than one question set, the name lists
every hash it contains (qs-<hash>+<hash>); a run that recorded no set contributes
"unrecorded". --question-set-version and --question-set-sha256 narrow the report
to one question set. A rate with no denominator is written as "—（未測定）", never 0.0%.`,
		RunE: func(cmd *cobra.Command, args []string) error {
			return a.runReport(cmd, opts)
		},
	}
	flags := cmd.Flags()
	flags.StringVar(&opts.period, "period", "30d", "period: 30d, 2026-11-02:2026-11-08, 2026-11-12 or all")
	flags.StringVar(&opts.provider, "provider", "", "only this provider")
	flags.StringVar(&opts.model, "model", "", "only this model")
	flags.StringVar(&opts.stage, "stage", "", "only this stage")
	flags.StringVar(&opts.questionSetVersion, "question-set-version", "", "only this recorded question set version")
	flags.StringVar(&opts.questionSetSHA256, "question-set-sha256", "",
		"only this question set sha256 (a unique prefix of 8+ hex characters works)")
	flags.StringVar(&opts.compare, "compare", "", "also compare with this period (or \"previous\")")
	flags.StringVar(&opts.out, "out", "", "directory for the report (default from the config)")
	flags.BoolVar(&opts.stdout, "stdout", false, "write the report to stdout instead of a file")
	return cmd
}

func (a *App) runReport(cmd *cobra.Command, opts reportOptions) error {
	ctx := cmd.Context()
	cfg, err := a.LoadConfig()
	if err != nil {
		return err
	}
	db, err := a.OpenDB(cfg)
	if err != nil {
		return err
	}
	defer db.Close()
	project, err := a.RequireProject(ctx, db)
	if err != nil {
		return err
	}
	analysisOpts, err := a.analysisOptions(ctx, db, cfg, project)
	if err != nil {
		return err
	}

	period, err := analysis.ParsePeriod(opts.period, a.NowUTC())
	if err != nil {
		return failf(ExitConfig, "period_invalid", "%v", err)
	}
	filter, err := buildRunFilter(ctx, db, opts.provider, opts.model, opts.stage,
		questionSetFlags{opts.questionSetVersion, opts.questionSetSHA256})
	if err != nil {
		return err
	}
	result, err := analysis.LoadPeriod(ctx, db, period, filter, analysisOpts)
	if err != nil {
		return failf(ExitConfig, "db_unavailable", "%v", err)
	}
	compareResult, err := a.comparePeriod(ctx, db, opts.compare, period, filter, analysisOpts)
	if err != nil {
		return err
	}

	markdown := reporting.Build(result, reporting.Options{
		Config:      cfg,
		Language:    i18n.Parse(cfg.Report.Language),
		Compare:     compareResult,
		GeneratedAt: a.NowUTC().Format("2006-01-02T15:04:05Z"),
	})

	fileName := reporting.FileName(period, result.Conditions)
	destinations := cfg.PublicationDestinations
	if destinations == nil {
		destinations = []config.PublicationDestination{}
	}
	if opts.stdout {
		if a.JSON {
			return a.PrintJSON(map[string]any{
				"period": period, "groups": result.Groups, "totals": result.Totals,
				"conditions": result.Conditions, "publication_destinations": destinations,
			})
		}
		fmt.Fprint(a.Out, markdown)
		return nil
	}

	path, err := writeReport(opts.out, cfg.ReportDir, fileName, markdown)
	if err != nil {
		return err
	}

	if a.JSON {
		return a.PrintJSON(map[string]any{
			"path": path, "period": period, "groups": result.Groups,
			"totals": result.Totals, "conditions": result.Conditions,
			"publication_destinations": destinations,
		})
	}
	fmt.Fprintf(a.Out, "report: %s\n", path)
	if len(result.Groups) == 0 {
		fmt.Fprintf(a.Out, "note:   no runs in this period; the report says %s\n", i18n.EN.Unmeasured())
	}
	return nil
}

// comparePeriod loads the period --compare names ("previous" or an explicit one). It
// returns nil when --compare is absent, which is what tells reporting to leave the
// comparison section out.
func (a *App) comparePeriod(
	ctx context.Context, db *sqlite.DB, compare string,
	period analysis.Period, filter sqlite.RunFilter, analysisOpts analysis.Options,
) (*analysis.Result, error) {
	if compare == "" {
		return nil, nil
	}
	var target analysis.Period
	if compare == "previous" {
		previous, ok := analysis.PreviousPeriod(period)
		if !ok {
			return nil, failf(ExitConfig, "period_invalid", "--compare previous needs a bounded period")
		}
		target = previous
	} else {
		parsed, err := analysis.ParsePeriod(compare, a.NowUTC())
		if err != nil {
			return nil, failf(ExitConfig, "period_invalid", "%v", err)
		}
		target = parsed
	}
	result, err := analysis.LoadPeriod(ctx, db, target, filter, analysisOpts)
	if err != nil {
		return nil, failf(ExitConfig, "db_unavailable", "%v", err)
	}
	return result, nil
}

// writeReport creates the report directory and writes the report into it, then
// returns the path the command prints.
func writeReport(directory, fallback, fileName, markdown string) (string, error) {
	if directory == "" {
		directory = fallback
	}
	if err := os.MkdirAll(directory, 0o755); err != nil {
		return "", failf(ExitConfig, "report_write_failed", "cannot create %s: %v", directory, err)
	}
	path := filepath.Join(directory, fileName)
	if err := os.WriteFile(path, []byte(markdown), 0o644); err != nil {
		return "", failf(ExitConfig, "report_write_failed", "cannot write %s: %v", path, err)
	}
	return path, nil
}
