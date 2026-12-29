package reporting

import (
	"fmt"
	"strings"

	"github.com/routeflags/ai-citation-monitor/internal/analysis"
	"github.com/routeflags/ai-citation-monitor/internal/config"
	"github.com/routeflags/ai-citation-monitor/internal/i18n"
)

// SampleStatementEN and SampleStatementJA are invariant 9: the report says what
// kind of number this is. The statement is emitted at the top of every report and
// cannot be turned off.
const (
	SampleStatementEN = "> **These numbers are measurements of a sample.** An AI service does not expose its whole answer log, so every citation rate and mention rate here is the observation of \"this question set, this model, this many runs\". They do not represent the consumer ChatGPT / Gemini UI or every user's answer.\n"
	SampleStatementJA = "> **これは標本についての測定です。** AI サービスの全回答ログは取得できないため、ここに出る引用率・言及率は「この質問セットを・このモデルで・この回数実行した」範囲の観測です。ChatGPT / Gemini の一般向け画面や全ユーザーの結果を代表しません。\n"
)

// Options carry the report-time rules and labels.
type Options struct {
	Config      *config.Config
	Language    i18n.Lang
	Compare     *analysis.Result
	Trends      []analysis.TrendSeries
	Interval    string
	GeneratedAt string
}

// Build renders the report for one period.
func Build(result *analysis.Result, opts Options) string {
	lang := opts.Language
	if lang == "" {
		lang = i18n.EN
	}
	text := labelsFor(lang)
	var b strings.Builder
	period := result.Period

	fmt.Fprintf(&b, "# "+text.title+"\n\n", period.Label)
	if lang == i18n.JA {
		b.WriteString(SampleStatementJA)
	} else {
		b.WriteString(SampleStatementEN)
	}
	b.WriteString("\n")
	fmt.Fprintf(&b, text.generated+"\n\n", opts.GeneratedAt, zeroAsDash(period.StartUTC), zeroAsDash(period.EndUTC))

	writeConditions(&b, text, result, opts)
	writeObserved(&b, text, result)
	writeDerived(&b, text, lang, result, opts.Config)
	if opts.Compare != nil {
		writeCompare(&b, text, lang, result, opts)
	}
	if len(opts.Trends) > 0 {
		writeTrends(&b, text, lang, opts.Trends, opts.Interval)
	}
	writeLimits(&b, text)
	return b.String()
}

func writeConditions(b *strings.Builder, text labels, result *analysis.Result, opts Options) {
	conditions := result.Conditions
	b.WriteString("## " + text.conditionsH + "\n\n")
	b.WriteString(text.conditionsNote + "\n\n")
	rows := [][]string{
		{text.provider, join(text, conditions.Providers)},
		{text.model, join(text, conditions.Models)},
		{text.stage, join(text, conditions.Stages)},
		{text.endpoint, join(text, conditions.EndpointVersions)},
		{text.search, boolText(conditions.SearchEnabled)},
		{text.method, join(text, conditions.MeasurementMethods)},
		{text.qsVersion, join(text, conditions.QuestionSetVersions)},
		{text.qsSha, shortHashes(text, conditions.QuestionSetSHA256s)},
		{text.normVersion, join(text, conditions.ToolVersions)},
		{text.observedRange, zeroAsDash(conditions.ObservedFirst) + " - " + zeroAsDash(conditions.ObservedLast)},
	}
	// The status is a recorded condition, so it sits in this table and not in the
	// configuration block below. A period without runs has no status to show: the
	// report must not invent one.
	if len(conditions.BrandTermsStatuses) > 0 {
		rows = append(rows, []string{text.brandTermsStatus, brandTermsStatusText(text, conditions.BrandTermsStatuses)})
	}
	writeTable(b, []string{text.item, text.value}, rows)
	b.WriteString("\n")
	if len(conditions.BrandTermsStatuses) > 0 {
		b.WriteString(text.brandTermsStatusNote + "\n\n")
	}

	// A group is provider x model x stage, so a period can put records of different
	// measurement conditions in one group. The rate is still printed, but the group
	// must not look like one measurement (D24). A question-set mix also says how to
	// read one set on its own (D32).
	for _, group := range result.Groups {
		if len(group.MixedConditions) == 0 {
			continue
		}
		line := fmt.Sprintf(text.mixedConditions, group.Label(), strings.Join(group.MixedConditions, "; "))
		if mixesQuestionSet(group.MixedConditions) {
			line += text.mixedQuestionSetHint
		}
		fmt.Fprintf(b, "> %s\n\n", line)
	}

	if opts.Config == nil {
		return
	}
	b.WriteString("**" + text.configH + "**\n\n")
	writeTable(b, []string{text.item, text.value}, [][]string{
		{text.site, opts.Config.SiteID},
		{text.ownDomain, opts.Config.OwnDomain + boolSuffix(text, opts.Config.HasSubdomains())},
		{text.competitors, join(text, opts.Config.Competitors)},
		{text.publicationDestinations, destinationConfigText(text, opts.Config.PublicationDestinations)},
		{text.brandTerms, join(text, opts.Config.BrandTerms)},
		{text.market, opts.Config.Market},
	})
	b.WriteString("\n")
	if len(opts.Config.BrandTerms) == 0 {
		b.WriteString(text.brandTermsMissing + "\n\n")
	}
}

// mixesQuestionSet reports whether a mixed-conditions list names a question set
// field, which is when the report can point at the flag that narrows to one set.
// The list is the "<field>: <values>" lines analysis builds.
func mixesQuestionSet(mixed []string) bool {
	for _, line := range mixed {
		if strings.HasPrefix(line, "question_set_") {
			return true
		}
	}
	return false
}

func writeObserved(b *strings.Builder, text labels, result *analysis.Result) {
	b.WriteString("## " + text.observedH + "\n\n")
	b.WriteString(text.observedNote + "\n\n")
	writeTable(b, []string{text.item, text.count}, [][]string{
		{text.run, fmt.Sprintf("%d", result.Totals.RunsTotal)},
		{text.success, fmt.Sprintf("%d", result.Totals.RunsSuccess)},
		{text.failure, fmt.Sprintf("%d", result.Totals.RunsError)},
		{text.cancelled, fmt.Sprintf("%d", result.Totals.RunsCancelled)},
		{text.unknownRuns, fmt.Sprintf("%d", result.Totals.RunsUnknown)},
	})
	b.WriteString("\n")

	rows := make([][]string, 0, len(result.Groups))
	for _, group := range result.Groups {
		rows = append(rows, []string{
			group.Provider, group.Model, zeroAsDash(group.Stage),
			fmt.Sprintf("%d", group.RunsTotal),
			fmt.Sprintf("%d", group.RunsSuccess),
			fmt.Sprintf("%d", group.RunsError),
			fmt.Sprintf("%d", group.RunsCancelled),
			fmt.Sprintf("%d", group.RunsUnknown),
		})
	}
	if len(rows) > 0 {
		writeTable(b, []string{text.provider, text.model, text.stage, text.run, text.success, text.failure, text.cancelled, text.unknown}, rows)
	} else {
		b.WriteString(text.noRuns + "\n")
	}
	b.WriteString("\n")
}

// writeDerived renders the derived sections from one result. Each section is its
// own function: they share only the table and "not measured" helpers, and a
// reader looking for one section should not have to walk past the others.
func writeDerived(b *strings.Builder, text labels, lang i18n.Lang, result *analysis.Result, cfg *config.Config) {
	b.WriteString("## " + text.derivedH + "\n\n")
	b.WriteString(text.derivedNote + "\n\n")
	writeGeoRates(b, text, lang, result)
	writeQuestionRates(b, text, lang, result)
	writeCoverageRates(b, text, lang, result)
	writeCompetitorRates(b, text, lang, result)
	writeDomainShares(b, text, lang, result)
	writePublicationDestinations(b, text, lang, result, cfg)
}

func writeGeoRates(b *strings.Builder, text labels, lang i18n.Lang, result *analysis.Result) {
	b.WriteString("### " + text.geoH + "\n\n")
	if len(result.Groups) == 0 {
		writeUnmeasured(b, lang)
		return
	}
	rows := make([][]string, 0, len(result.Groups))
	for _, group := range result.Groups {
		rows = append(rows, []string{
			group.Provider, group.Model, zeroAsDash(group.Stage),
			group.CitedOwn.Display(lang), group.BrandMentioned.Display(lang),
		})
	}
	writeTable(b, []string{text.provider, text.model, text.stage, text.citedRate, text.brandRate}, rows)
	b.WriteString("\n" + text.brandNote + "\n\n")
	// A mention rate rests on the chosen terms, so an unconfirmed term list is
	// stated next to the rate rather than only in the conditions table.
	if result.Conditions.HasBrandTermsProposed() {
		b.WriteString(text.brandTermsProposedCaution + "\n\n")
	}
}

func writeQuestionRates(b *strings.Builder, text labels, lang i18n.Lang, result *analysis.Result) {
	b.WriteString("### " + text.aeoQH + "\n\n")
	if len(result.Groups) == 0 {
		writeUnmeasured(b, lang)
		return
	}
	for _, group := range result.Groups {
		writeGroupHeading(b, group, "")
		if len(group.PerQuestion) == 0 {
			writeUnmeasured(b, lang)
			continue
		}
		rows := make([][]string, 0, len(group.PerQuestion))
		for _, row := range group.PerQuestion {
			rows = append(rows, []string{row.QuestionKey, zeroAsDash(row.Category), row.QuestionText, row.Rate.Display(lang)})
		}
		writeTable(b, []string{text.question, text.category, text.questionText, text.acquireRate}, rows)
		b.WriteString("\n")
	}
}

func writeCoverageRates(b *strings.Builder, text labels, lang i18n.Lang, result *analysis.Result) {
	b.WriteString("### " + text.coverageH + "\n\n")
	if len(result.Groups) == 0 {
		writeUnmeasured(b, lang)
		return
	}
	for _, group := range result.Groups {
		writeGroupHeading(b, group, "")
		coverage := group.Coverage
		writeTable(b, []string{text.item, text.value}, [][]string{
			{text.coverageRate, coverage.Rate.Display(lang)},
			{text.denominator, text.denominatorValue},
			{text.coveredQs, joinOrNone(text, coverage.CoveredQuestions)},
			{text.unmeasuredQs, joinOrNone(text, coverage.UnmeasuredQuestions)},
			{text.unknownOnlyQs, joinOrNone(text, coverage.UnknownOnlyQuestions)},
		})
		b.WriteString("\n")
	}
}

func writeCompetitorRates(b *strings.Builder, text labels, lang i18n.Lang, result *analysis.Result) {
	b.WriteString("### " + text.competitorH + "\n\n")
	b.WriteString(text.competitorNote + "\n\n")
	if len(result.Groups) == 0 {
		writeUnmeasured(b, lang)
		return
	}
	for _, group := range result.Groups {
		writeGroupHeading(b, group, "")
		if len(group.CompetitorRate) == 0 {
			writeNoCitation(b, text)
			continue
		}
		rows := make([][]string, 0, len(group.CompetitorRate))
		for _, row := range group.CompetitorRate {
			registered := text.notRegistered
			if row.Registered {
				registered = text.registered
			}
			rows = append(rows, []string{row.Domain, classification(text, row.Classification), registered, row.Rate.Display(lang)})
		}
		writeTable(b, []string{text.domain, text.classification, text.registeredCol, text.runRate}, rows)
		b.WriteString("\n")
	}
}

func writeDomainShares(b *strings.Builder, text labels, lang i18n.Lang, result *analysis.Result) {
	b.WriteString("### " + text.shareH + "\n\n")
	b.WriteString(text.shareNote + "\n\n")
	if len(result.Groups) == 0 {
		writeUnmeasured(b, lang)
		return
	}
	for _, group := range result.Groups {
		writeGroupHeading(b, group, fmt.Sprintf(" (%d citations)", group.CitationTotal))
		if len(group.DomainShare) == 0 {
			writeNoCitation(b, text)
			continue
		}
		rows := make([][]string, 0, len(group.DomainShare))
		for _, row := range group.DomainShare {
			rows = append(rows, []string{row.Domain, classification(text, row.Classification), fmt.Sprintf("%d", row.Count), row.Share.Display(lang)})
		}
		writeTable(b, []string{text.domain, text.classification, text.citationCount, text.share}, rows)
		b.WriteString("\n")
	}
}

// writePublicationDestinations renders the configured venues. The section is
// omitted when no destination is configured, so users who do not use the
// feature see the same report as before.
func writePublicationDestinations(b *strings.Builder, text labels, lang i18n.Lang, result *analysis.Result, cfg *config.Config) {
	configured := cfg != nil && len(cfg.PublicationDestinations) > 0
	if !configured && !hasPublicationDestinations(result) {
		return
	}
	b.WriteString("### " + text.publicationH + "\n\n")
	b.WriteString(text.publicationNote + "\n\n")
	if len(result.Groups) == 0 {
		writeUnmeasured(b, lang)
		return
	}
	for _, group := range result.Groups {
		writeGroupHeading(b, group, "")
		if len(group.PublicationDestinations) == 0 {
			b.WriteString(text.noDestinations + "\n\n")
			continue
		}
		rows := make([][]string, 0, len(group.PublicationDestinations))
		for _, row := range group.PublicationDestinations {
			rows = append(rows, []string{
				row.Label, join(text, row.Hosts), fmt.Sprintf("%d", row.CitedRuns),
				row.Rate.Display(lang), fmt.Sprintf("%d", row.CitationCount),
				row.Share.Display(lang),
			})
		}
		writeTable(b, []string{
			text.destination, text.destinationHosts, text.citedAnswers,
			text.acquireRate, text.citationCount, text.citationShare,
		}, rows)
		fmt.Fprintf(b, "\n"+text.publicationUnknownNote+"\n\n", group.RunsUnknown)

		questionRows := make([][]string, 0)
		for _, destination := range group.PublicationDestinations {
			for _, question := range destination.Questions {
				questionRows = append(questionRows, []string{
					destination.Label, question.QuestionKey, zeroAsDash(question.Category),
					question.QuestionText, fmt.Sprintf("%d", question.CitedRuns),
					question.Rate.Display(lang), fmt.Sprintf("%d", question.CitationCount),
					fmt.Sprintf("%d", question.UnknownRuns),
				})
			}
		}
		if len(questionRows) > 0 {
			b.WriteString("**" + text.destinationQuestionsH + "**\n\n")
			writeTable(b, []string{
				text.destination, text.question, text.category, text.questionText,
				text.citedAnswers, text.acquireRate, text.citationCount, text.unknown,
			}, questionRows)
			b.WriteString("\n")
		}

		hostRows := make([][]string, 0)
		for _, destination := range group.PublicationDestinations {
			for _, host := range destination.ObservedHosts {
				hostRows = append(hostRows, []string{
					destination.Label, host.Host, fmt.Sprintf("%d", host.Citations),
				})
			}
		}
		if len(hostRows) > 0 {
			b.WriteString("**" + text.observedHostsH + "**\n\n")
			writeTable(b, []string{text.destination, text.observedHost, text.citationCount}, hostRows)
			b.WriteString("\n")
		}
	}
}

func hasPublicationDestinations(result *analysis.Result) bool {
	for _, group := range result.Groups {
		if len(group.PublicationDestinations) > 0 {
			return true
		}
	}
	return false
}

// destinationConfigText is the conditions-table view of the contract.
func destinationConfigText(text labels, destinations []config.PublicationDestination) string {
	if len(destinations) == 0 {
		return text.none
	}
	parts := make([]string, 0, len(destinations))
	for _, destination := range destinations {
		label := destination.Label
		if label == "" {
			label = destination.ID
		}
		parts = append(parts, fmt.Sprintf("%s (%s)", label, strings.Join(destination.Hosts, ", ")))
	}
	return strings.Join(parts, "; ")
}

func writeCompare(b *strings.Builder, text labels, lang i18n.Lang, result *analysis.Result, opts Options) {
	other := opts.Compare
	b.WriteString("## " + text.compareH + "\n\n")
	fmt.Fprintf(b, text.compareNote+"\n\n", other.Period.Label, result.Period.Label)
	rows := make([][]string, 0, len(result.Groups))
	for _, row := range analysis.Compare(other, result) {
		rows = append(rows, []string{
			row.Provider, row.Model, zeroAsDash(row.Stage),
			row.CitedA.Display(lang), row.CitedB.Display(lang), row.CitedDeltaText,
			row.BrandA.Display(lang), row.BrandB.Display(lang), row.BrandDeltaText,
			row.NoteFor(lang),
		})
	}
	if len(rows) == 0 {
		b.WriteString("`" + text.noComparable + "`\n\n")
		return
	}
	writeTable(b, []string{
		text.provider, text.model, text.stage,
		text.citedBefore, text.citedAfter, text.delta,
		text.brandBefore, text.brandAfter, text.delta, text.note,
	}, rows)
	b.WriteString("\n")
}

func writeTrends(b *strings.Builder, text labels, lang i18n.Lang, series []analysis.TrendSeries, interval string) {
	fmt.Fprintf(b, "## "+text.trendsH+" (%s)\n\n", interval)
	b.WriteString(text.trendsNote + "\n\n")
	for _, one := range series {
		fmt.Fprintf(b, "### %s / %s / %s\n\n", one.Provider, one.Model, zeroAsDash(one.Stage))
		rows := make([][]string, 0, len(one.Points))
		for _, point := range one.Points {
			rows = append(rows, []string{
				point.Bucket,
				fmt.Sprintf("%d", point.RunsTotal),
				fmt.Sprintf("%d", point.RunsValid),
				fmt.Sprintf("%d", point.RunsError),
				fmt.Sprintf("%d", point.RunsUnknown),
				point.CitedOwn.Display(lang),
				point.CitedDeltaText,
				point.BrandMentioned.Display(lang),
				point.NoteFor(lang),
			})
		}
		writeTable(b, []string{text.bucket, text.run, text.success, text.failure, text.unknown, text.citedRate, text.delta, text.brandRate, text.note}, rows)
		b.WriteString("\n")
	}
}

func writeLimits(b *strings.Builder, text labels) {
	b.WriteString("## " + text.limitsH + "\n\n")
	for _, line := range text.limits {
		b.WriteString("- " + line + "\n")
	}
}

func writeTable(b *strings.Builder, header []string, rows [][]string) {
	b.WriteString("| " + strings.Join(header, " | ") + " |\n")
	b.WriteString("|" + strings.Repeat("---|", len(header)) + "\n")
	for _, row := range rows {
		b.WriteString("| " + strings.Join(row, " | ") + " |\n")
	}
}

// writeGroupHeading is the heading of one group inside a per-group section, so the
// three parts of the key keep the same order everywhere. suffix carries what only
// one section adds (the citation total).
func writeGroupHeading(b *strings.Builder, group analysis.Group, suffix string) {
	fmt.Fprintf(b, "#### %s / %s / %s%s\n\n", group.Provider, group.Model, zeroAsDash(group.Stage), suffix)
}

// writeUnmeasured is the one wording for a section or a group with no measurement:
// the rate is not zero, it does not exist.
func writeUnmeasured(b *strings.Builder, lang i18n.Lang) {
	b.WriteString("`" + lang.Unmeasured() + "`\n\n")
}

// writeNoCitation is the wording for a group that ran but cited no domain.
func writeNoCitation(b *strings.Builder, text labels) {
	b.WriteString("`" + text.noCitation + "`\n\n")
}

func join(text labels, values []string) string {
	cleaned := make([]string, 0, len(values))
	for _, value := range values {
		if strings.TrimSpace(value) != "" {
			cleaned = append(cleaned, value)
		}
	}
	if len(cleaned) == 0 {
		return text.notMeasured
	}
	return strings.Join(cleaned, ", ")
}

func joinOrNone(text labels, values []string) string {
	if len(values) == 0 {
		return text.none
	}
	return strings.Join(values, ", ")
}

// brandTermsStatusText renders the recorded statuses in the order analysis put them
// in (proposed first), so a mixed period reads as "proposed, confirmed".
func brandTermsStatusText(text labels, statuses []string) string {
	parts := make([]string, 0, len(statuses))
	for _, status := range statuses {
		parts = append(parts, brandTermsStatusLabel(text, status))
	}
	if len(parts) == 0 {
		return text.notMeasured
	}
	return strings.Join(parts, ", ")
}

func brandTermsStatusLabel(text labels, status string) string {
	switch status {
	case analysis.BrandTermsStatusProposed:
		return text.brandTermsStatusProposed
	case analysis.BrandTermsStatusConfirmed:
		return text.brandTermsStatusConfirmed
	default:
		return text.brandTermsStatusNotDeclared
	}
}

func zeroAsDash(value string) string {
	if strings.TrimSpace(value) == "" {
		return "—"
	}
	return value
}

func shortHashes(text labels, values []string) string {
	if len(values) == 0 {
		return text.notMeasured
	}
	short := make([]string, 0, len(values))
	for _, value := range values {
		if len(value) > 12 {
			value = value[:12] + "..."
		}
		short = append(short, value)
	}
	return strings.Join(short, ", ")
}

func boolText(value bool) string {
	if value {
		return "true"
	}
	return "false"
}

func boolSuffix(text labels, subdomains bool) string {
	if subdomains {
		return text.subdomainsIncluded
	}
	return text.exactOnly
}

func classification(text labels, value string) string {
	switch value {
	case "own":
		return text.classOwn
	case "competitor":
		return text.classCompetitor
	case "unknown", "other (malformed url)":
		return text.classUnknown
	default:
		return text.classOther
	}
}
