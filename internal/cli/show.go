package cli

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/spf13/cobra"

	"github.com/routeflags/ai-citation-monitor/internal/export"
	"github.com/routeflags/ai-citation-monitor/internal/storage/sqlite"
)

type showOptions struct {
	runID int64
}

func (a *App) showCommand() *cobra.Command {
	opts := showOptions{}
	cmd := &cobra.Command{
		Use:   "show",
		Short: "Show one recorded run with its answer, citations, usage and search queries",
		Long: `Show one recorded run.

The answer text and the search queries come from the stored response. They are
printed because asking for one run is an explicit request, but they may be
large or contain private information, so no other command includes them by
default. A hash-only run has no stored body; the output says so instead of
showing an empty answer.`,
		RunE: func(cmd *cobra.Command, args []string) error {
			return a.runShow(cmd, opts)
		},
	}
	cmd.Flags().Int64Var(&opts.runID, "run", 0, "run id to show (the run_id column of `aicm export`)")
	return cmd
}

// showDocument is the export row (always with answer text and search queries)
// plus the total tokens recorded in usage_records.
type showDocument struct {
	export.Row
	TotalTokens *int `json:"total_tokens"`
}

func (a *App) runShow(cmd *cobra.Command, opts showOptions) error {
	if opts.runID <= 0 {
		return failf(ExitConfig, "usage", "--run must be a positive run id")
	}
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
	if _, err := a.RequireProject(ctx, db); err != nil {
		return err
	}

	runs, err := db.Runs(ctx, sqlite.RunFilter{RunID: opts.runID})
	if err != nil {
		return failf(ExitConfig, "db_unavailable", "%v", err)
	}
	if len(runs) == 0 {
		return failf(ExitConfig, "run_not_found", "no run with id %d", opts.runID)
	}
	run := runs[0]
	ids := []int64{run.ID}
	responses, err := db.Responses(ctx, ids)
	if err != nil {
		return failf(ExitConfig, "db_unavailable", "%v", err)
	}
	citations, err := db.Citations(ctx, ids)
	if err != nil {
		return failf(ExitConfig, "db_unavailable", "%v", err)
	}
	queries := searchQueriesByRun(runs, responses)
	row := export.BuildRows(runs, responses, citations, export.BuildOptions{
		WithAnswer: true, WithQueries: true, Queries: queries,
	})[0]
	if a.JSON {
		return a.PrintJSON(showDocument{Row: row, TotalTokens: run.TotalTokens})
	}
	a.printShow(row, run.TotalTokens)
	return nil
}

func (a *App) printShow(row export.Row, totalTokens *int) {
	s := a.styles()
	s.planLine(a.Out, "run:", "%d", row.RunID)
	s.planLine(a.Out, "question:", "%s (%s) %s", row.QuestionKey, row.QuestionVersion, row.QuestionText)
	s.planLine(a.Out, "condition:", "%s / %s stage=%s repeat=%d session=%s",
		row.Provider, row.Model, nonEmpty(row.Stage, "(none)"), row.RepeatIndex, row.Session)
	s.planLine(a.Out, "status:", "%s observability=%s cited_own=%t brand_mentioned=%t",
		row.Status, row.CitationObservability, row.CitedOwn, row.BrandMentioned)
	s.planLine(a.Out, "recorded:", "%s -> %s", row.StartedAtUTC, nonEmpty(row.CompletedAtUTC, "—"))
	s.planLine(a.Out, "answer sha:", "%s", row.AnswerSHA256)
	if row.ErrorCode != "" || row.ErrorMessage != "" {
		s.planLine(a.Out, "error:", "%s %s", row.ErrorCode, row.ErrorMessage)
	}
	stored := row.BodyStored != nil && *row.BodyStored
	a.printShowAnswer(s, row, stored)
	a.printShowQueries(s, row, stored)
	a.printShowCitations(s, row)
	s.planLine(a.Out, "usage:", "input_tokens=%s output_tokens=%s total_tokens=%s tool_calls=%s",
		dashInt(row.InputTokens), dashInt(row.OutputTokens), dashInt(totalTokens), dashInt(row.ToolCalls))
}

func (a *App) printShowAnswer(s styles, row export.Row, stored bool) {
	if !stored {
		s.planLine(a.Out, "answer:", "(not stored: recorded hash-only)")
		return
	}
	answer := ""
	if row.AnswerText != nil {
		answer = *row.AnswerText
	}
	if strings.TrimSpace(answer) == "" {
		s.planLine(a.Out, "answer:", "(empty)")
		return
	}
	s.planLine(a.Out, "answer:", "%s", answer)
}

func (a *App) printShowQueries(s styles, row export.Row, stored bool) {
	if !stored {
		s.planLine(a.Out, "queries:", "(not stored: recorded hash-only)")
		return
	}
	if row.SearchQueries == nil || len(*row.SearchQueries) == 0 {
		s.planLine(a.Out, "queries:", "(none recorded)")
		return
	}
	s.planLine(a.Out, "queries:", "%d recorded", len(*row.SearchQueries))
	for _, query := range *row.SearchQueries {
		fmt.Fprintf(a.Out, "  - %s\n", query)
	}
}

func (a *App) printShowCitations(s styles, row export.Row) {
	s.planLine(a.Out, "citations:", "%d", len(row.Citations))
	for _, citation := range row.Citations {
		host := "(no host)"
		if citation.Hostname != nil && *citation.Hostname != "" {
			host = *citation.Hostname
		}
		fmt.Fprintf(a.Out, "  %d %s %s %s\n", citation.Position, host, citation.SourceType, citation.RawURL)
	}
}

func dashInt(value *int) string {
	if value == nil {
		return "—"
	}
	return strconv.Itoa(*value)
}
