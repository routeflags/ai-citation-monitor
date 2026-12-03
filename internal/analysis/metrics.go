// Package analysis holds the only definition of every rate in this tool.
//
// Rules that the rest of the code must not re-derive:
//   - the denominator of a citation rate is the set of runs that succeeded AND
//     produced citation metadata (observability = observed)
//   - a brand-mention rate divides by successful runs (the answer text exists)
//   - n = 0 is "—（未測定）", never 0.0%
//   - groups are provider x model x stage: there is no cross-group total
//   - a group whose records do not share one measurement identity lists the fields
//     that differ (mixed_conditions): the rate is still computed, never silently
//     presented as one measurement
//   - failure and unknown are counted and reported, never divided into a rate
package analysis

import (
	"fmt"
	"sort"
	"strings"

	"github.com/routeflags/ai-citation-monitor/internal/domain"
	"github.com/routeflags/ai-citation-monitor/internal/i18n"
	"github.com/routeflags/ai-citation-monitor/internal/storage/sqlite"
)

// UnmeasuredMark is the language neutral marker stored in Rate.Text when there is
// no denominator. Presentation layers replace it with i18n.Lang.Unmeasured().

// Rate is a ratio that always carries its numerator and denominator.
type Rate struct {
	N     int      `json:"n"`
	D     int      `json:"d"`
	Value *float64 `json:"value"`
	Text  string   `json:"text"`
}

// UnmeasuredMark is stored in Rate.Text when the denominator is zero.
const UnmeasuredMark = "\u2014"

// NewRate builds a rate. d = 0 returns the unmeasured form with value null.
//
// Text comes from the integers, not from Value: rounding the float64 would make the
// printed percentage depend on whether the exact ratio happens to be representable
// (23/80 rounds down as a float64 and up as a ratio), so the same n and d could print
// different tenths on different machines. proofs/Rate.lean states this rule and proves
// the bounds around it; proofs/rate-vectors.csv pins the boundary cases.
func NewRate(n, d int) Rate {
	if d <= 0 {
		return Rate{N: n, D: 0, Value: nil, Text: UnmeasuredMark}
	}
	value := float64(n) / float64(d)
	return Rate{N: n, D: d, Value: &value, Text: formatTenths(Tenths(n, d))}
}

// Tenths is the percentage of n / d in tenths of a percent: "20.0%" is 200.
//
// The value is rounded to the nearest tenth, and an exact halfway value goes to the even
// tenth. n is a numerator — a count of runs or citations, so it is not negative — and d
// is positive; NewRate is the only caller and it establishes both.
func Tenths(n, d int) int {
	// The product is computed in int64 so the result does not depend on the width of
	// int: `1000*n` overflows a 32-bit int above 2.1 million (the first failure is
	// n = 2,147,484) and the report would print a negative percentage. The release
	// matrix is amd64/arm64, so this is hygiene rather than a shipped defect; on a
	// 64-bit build the product is exact for every count below MaxInt64/1000
	// (~9.2e15), and a count comes from the length of a slice. The rounding rule is
	// unchanged; proofs/Rate.lean states it over Nat, so the Go side has to stay
	// inside the width it can hold.
	n64, d64 := int64(n), int64(d)
	q, r := 1000*n64/d64, 1000*n64%d64
	switch {
	case 2*r < d64:
		return int(q)
	case 2*r > d64:
		return int(q + 1)
	case q%2 == 0:
		return int(q)
	default:
		return int(q + 1)
	}
}

// formatTenths renders tenths of a percent as the report prints it: "20.0%".
func formatTenths(tenths int) string {
	return fmt.Sprintf("%d.%d%%", tenths/10, tenths%10)
}

// Measured reports whether the rate has a denominator.
func (r Rate) Measured() bool { return r.Value != nil }

// Display renders "40.0% (n=2/5)", or "— (not measured) (n=0/0)".
func (r Rate) Display(lang i18n.Lang) string {
	if !r.Measured() {
		return fmt.Sprintf(lang.RateFormat(), lang.Unmeasured(), 0, 0)
	}
	return fmt.Sprintf(lang.RateFormat(), r.Text, r.N, r.D)
}

// Delta is the difference b - a in percentage points, or nil when either side is
// unmeasured (comparing against nothing is not a change).
//
// It is the same number DeltaText prints, so a JSON consumer and a reader of the table
// see one value: `DeltaTenths` divided by ten, the tenths of a point in the table.
func Delta(a, b Rate) *float64 {
	tenths, ok := DeltaTenths(a, b)
	if !ok {
		return nil
	}
	delta := float64(tenths) / 10
	return &delta
}

// DeltaTenths is the difference b - a in tenths of a percentage point: "+61.3pt" is 613.
//
// It is exactly `Tenths(b) - Tenths(a)`, the two numbers the table prints, so a reader who
// subtracts the rows gets the same answer as the delta column. Rounding the exact
// difference instead would disagree with the printed rates in either direction.
// ok is false when either side is unmeasured.
func DeltaTenths(a, b Rate) (int, bool) {
	if a.Value == nil || b.Value == nil {
		return 0, false
	}
	return Tenths(b.N, b.D) - Tenths(a.N, a.D), true
}

// DeltaText renders a delta in percentage points: "+61.3pt", or the unmeasured mark.
func DeltaText(a, b Rate, lang i18n.Lang) string {
	tenths, ok := DeltaTenths(a, b)
	if !ok {
		return lang.Unmeasured()
	}
	sign := "+"
	if tenths < 0 {
		sign = "-"
		tenths = -tenths
	}
	return fmt.Sprintf("%s%d.%dpt", sign, tenths/10, tenths%10)
}

// QuestionRate is one question inside a group.
type QuestionRate struct {
	QuestionKey  string `json:"question_key"`
	QuestionText string `json:"question_text"`
	Category     string `json:"category"`
	Rate         Rate   `json:"rate"`
}

// Coverage is the AEO question coverage of a group.
type Coverage struct {
	Rate                 Rate     `json:"rate"`
	CoveredQuestions     []string `json:"covered_questions"`
	UnmeasuredQuestions  []string `json:"unmeasured_questions"`
	UnknownOnlyQuestions []string `json:"unknown_only_questions"`
	Denominator          string   `json:"denominator"`
}

// DomainShare is one row of the citation share table.
type DomainShare struct {
	Domain         string `json:"domain"`
	Classification string `json:"classification"`
	Count          int    `json:"count"`
	Share          Rate   `json:"share"`
}

// PublicationDestination is one configured place a user might publish. Hosts
// are matched on a label boundary and never rewritten: they are aggregation
// rules, while the citation row keeps its raw URL and recorded host.
type PublicationDestination struct {
	ID    string   `json:"id"`
	Label string   `json:"label"`
	Hosts []string `json:"hosts"`
}

// DestinationHost is the evidence view of one raw host that matched a
// destination. The host is the citation row's host, exactly as stored.
type DestinationHost struct {
	Host      string `json:"host"`
	Citations int    `json:"citations"`
}

// DestinationQuestion is one question inside one destination and one group. Its
// rate divides judgeable runs of that question; the citation count is separate
// and can be larger (one answer can cite the destination twice). UnknownRuns is
// repeated across destinations because it belongs to the question, not to a
// destination.
type DestinationQuestion struct {
	QuestionKey   string `json:"question_key"`
	QuestionText  string `json:"question_text"`
	Category      string `json:"category"`
	CitedRuns     int    `json:"cited_runs"`
	Rate          Rate   `json:"rate"`
	CitationCount int    `json:"citation_count"`
	UnknownRuns   int    `json:"unknown_runs"`
}

// PublicationDestinationRate is one destination inside one provider x model x
// stage group. The answer rate and the citation share have different
// denominators on purpose: answers can cite several destinations, so the rates
// are not a partition; citations can repeat a destination, so the share counts
// citations, not answers.
type PublicationDestinationRate struct {
	ID            string                `json:"id"`
	Label         string                `json:"label"`
	Hosts         []string              `json:"hosts"`
	CitedRuns     int                   `json:"cited_runs"`
	Rate          Rate                  `json:"rate"`
	CitationCount int                   `json:"citation_count"`
	Share         Rate                  `json:"share"`
	Questions     []DestinationQuestion `json:"questions"`
	ObservedHosts []DestinationHost     `json:"observed_hosts"`
}

// DomainRate is the competitor citation rate of one domain.
type DomainRate struct {
	Domain         string `json:"domain"`
	Classification string `json:"classification"`
	Registered     bool   `json:"registered"`
	Runs           int    `json:"runs"`
	Rate           Rate   `json:"rate"`
}

// Group is one provider x model x stage measurement. Rates never cross groups.
type Group struct {
	Provider      string `json:"provider"`
	Model         string `json:"model"`
	Stage         string `json:"stage"`
	RunsTotal     int    `json:"runs_total"`
	RunsSuccess   int    `json:"runs_success"`
	RunsError     int    `json:"runs_error"`
	RunsCancelled int    `json:"runs_cancelled"`
	RunsUnknown   int    `json:"runs_unknown"`

	CitedOwn       Rate           `json:"cited_own"`
	BrandMentioned Rate           `json:"brand_mentioned"`
	PerQuestion    []QuestionRate `json:"per_question"`
	Coverage       Coverage       `json:"coverage"`
	DomainShare    []DomainShare  `json:"domain_share"`
	CompetitorRate []DomainRate   `json:"competitor_rate"`
	// PublicationDestinations is the configured-venue view. It is separate
	// from competitor_rate: a destination is not a competitor, and a venue can
	// also be a competitor without the two numbers being exclusive.
	PublicationDestinations []PublicationDestinationRate `json:"publication_destinations"`
	CitationTotal           int                          `json:"citation_total"`
	UnknownMentions         int                          `json:"unknown_mentions"`

	// MixedConditions names the measurement conditions that are not the same inside
	// this group, e.g. "tool_version: 0.1.0+norm3, 0.2.0+norm4". Empty means the
	// group is one measurement. The rates are still computed — a group is provider
	// x model x stage by design — so this list is what keeps a mix from being
	// silent: the report prints it and a consumer can refuse to read the rate.
	MixedConditions []string `json:"mixed_conditions"`
}

// MeasurementIdentity is what has to be equal before two rates can be read as the
// same measurement: the API surface, the code (and matching rules) that produced
// the record, and the question set it was measured with.
//
// Compare refuses a delta when two sides differ; Build reports a group that mixes
// them. Both use this type and the same field names, so the vocabulary cannot
// drift between the two.
type MeasurementIdentity struct {
	EndpointVersion    string `json:"api_endpoint_version"`
	ToolVersion        string `json:"tool_version"`
	QuestionSetVersion string `json:"question_set_version"`
	QuestionSetSHA256  string `json:"question_set_sha256"`
}

// IdentityOf reads the measurement identity a run recorded.
func IdentityOf(run sqlite.Run) MeasurementIdentity {
	return MeasurementIdentity{
		EndpointVersion:    run.APIEndpointVersion,
		ToolVersion:        run.ToolVersion,
		QuestionSetVersion: run.QuestionSetVersion,
		QuestionSetSHA256:  run.QuestionSetSHA256,
	}
}

// identityFields is the fixed order in which the fields are compared and
// reported, so two runs of the same data print the same line.
var identityFields = []struct {
	label string
	pick  func(MeasurementIdentity) string
}{
	{"api_endpoint_version", func(id MeasurementIdentity) string { return id.EndpointVersion }},
	{"tool_version", func(id MeasurementIdentity) string { return id.ToolVersion }},
	{"question_set_version", func(id MeasurementIdentity) string { return id.QuestionSetVersion }},
	{"question_set_sha256", func(id MeasurementIdentity) string { return id.QuestionSetSHA256 }},
}

// MixedConditions lists the identity fields whose values differ inside one group.
//
// An empty recorded value counts as a value of its own: a run made without a
// question set was not measured with the set the other runs name. It is printed as
// "—" so the line never looks like a separator.
func MixedConditions(identities []MeasurementIdentity) []string {
	mixed := make([]string, 0, len(identityFields))
	for _, field := range identityFields {
		values := map[string]bool{}
		for _, identity := range identities {
			values[field.pick(identity)] = true
		}
		if len(values) < 2 {
			continue
		}
		list := make([]string, 0, len(values))
		for value := range values {
			list = append(list, conditionValue(value))
		}
		sort.Strings(list)
		mixed = append(mixed, field.label+": "+strings.Join(list, ", "))
	}
	return mixed
}

// conditionValue renders an empty recorded condition in a mixed-condition line.
func conditionValue(value string) string {
	if strings.TrimSpace(value) == "" {
		return "—"
	}
	return value
}

// Label is the group identity used in tables and file names.
func (g Group) Label() string {
	return g.Provider + "/" + g.Model + "/" + g.Stage
}

// Options are the report-time rules: which domain is ours, who are competitors,
// and which questions exist (for the "unmeasured" count).
type Options struct {
	OwnDomain   string
	Subdomains  bool
	Competitors []string
	Roster      []string
	// Destinations are publication venues. They are aggregation rules only:
	// they never change a citation's raw URL or host.
	Destinations []PublicationDestination
}

// groupKey is the group identity as one string: provider, model and stage, joined by
// a separator that cannot appear in a name. Build and Compare both use it, so two
// groups of the same key are always the same group.
func groupKey(provider, model, stage string) string {
	return provider + "\x00" + model + "\x00" + stage
}

// Judgeable reports whether a run can be divided into a citation rate: it must
// have succeeded and the provider must have returned citation metadata.
func Judgeable(run sqlite.Run) bool {
	return run.Status == sqliteStatusSuccess && run.CitationObservability == observabilityObserved
}

const (
	sqliteStatusSuccess   = "success"
	observabilityObserved = "observed"
)

// Build groups runs and citations. It never aggregates across groups.
func Build(runs []sqlite.Run, citations []sqlite.CitationRow, opts Options) []Group {
	buckets, order := bucketRuns(runs)
	byRun := citationsByRun(citations)
	sort.Strings(order)
	groups := make([]Group, 0, len(order))
	for _, key := range order {
		groups = append(groups, buildGroup(buckets[key], byRun, opts))
	}
	return groups
}

// acc collects one group's runs and measurement identities while Build sorts the
// runs into groups.
type acc struct {
	runs       []sqlite.Run
	identities []MeasurementIdentity
}

// bucketRuns splits the runs into their provider x model x stage groups, keeping
// the order the groups were first seen.
func bucketRuns(runs []sqlite.Run) (map[string]*acc, []string) {
	buckets := map[string]*acc{}
	order := []string{}
	for _, run := range runs {
		key := groupKey(run.Provider, run.Model, run.Stage)
		if _, ok := buckets[key]; !ok {
			buckets[key] = &acc{}
			order = append(order, key)
		}
		buckets[key].runs = append(buckets[key].runs, run)
		buckets[key].identities = append(buckets[key].identities, IdentityOf(run))
	}
	return buckets, order
}

func citationsByRun(citations []sqlite.CitationRow) map[int64][]sqlite.CitationRow {
	byRun := map[int64][]sqlite.CitationRow{}
	for _, citation := range citations {
		byRun[citation.RunID] = append(byRun[citation.RunID], citation)
	}
	return byRun
}

// buildGroup computes one group's totals. Each rate divides runs inside this
// group, by the denominator its definition names.
func buildGroup(bucket *acc, byRun map[int64][]sqlite.CitationRow, opts Options) Group {
	first := bucket.runs[0]
	group := Group{Provider: first.Provider, Model: first.Model, Stage: first.Stage}
	// A group is provider x model x stage by design (invariant 2), so records of
	// different measurement conditions can land in it. The rates stay as they are;
	// this list is what stops the mix from being invisible (D24).
	group.MixedConditions = MixedConditions(bucket.identities)

	judged := make([]sqlite.Run, 0, len(bucket.runs))
	citations := make([]sqlite.CitationRow, 0, 16)
	perQuestion := map[string][]sqlite.Run{}
	unknownQuestions := map[string]bool{}
	questionMeta, questionUnknown := questionIndex(bucket.runs)
	for _, run := range bucket.runs {
		group.countRun(run)
		if run.CitationObservability != observabilityObserved {
			// unknown is status-independent: a failed call has no observed metadata
			// either, so one run can be counted here and in RunsError. Only a
			// successful unknown answer is an "unknown question" for coverage
			// (docs/metrics.md).
			group.RunsUnknown++
			if run.Status == sqliteStatusSuccess {
				// A failed run is a failure, not an "unknown answer".
				unknownQuestions[run.QuestionKey] = true
			}
			continue
		}
		if !Judgeable(run) {
			continue
		}
		judged = append(judged, run)
		citations = append(citations, byRun[run.ID]...)
		perQuestion[run.QuestionKey] = append(perQuestion[run.QuestionKey], run)
	}

	group.CitedOwn = citedOwnRate(judged)
	group.BrandMentioned = brandMentionedRate(bucket.runs)
	group.PerQuestion = questionRates(perQuestion)
	group.Coverage = buildCoverage(judged, unknownQuestions, perQuestion, opts.Roster)
	group.DomainShare, group.CompetitorRate, group.CitationTotal = buildDomains(citations, judged, opts)
	group.PublicationDestinations = buildPublicationDestinations(
		citations, judged, perQuestion, questionMeta, questionUnknown,
		opts.Destinations, group.CitationTotal)
	return group
}

// questionIndex keeps the text/category of every question that appeared in the
// group, including questions whose answers were all unknown. A destination rate
// for such a question must print n=0 (unmeasured), not disappear.
func questionIndex(runs []sqlite.Run) (map[string]sqlite.Run, map[string]int) {
	meta := map[string]sqlite.Run{}
	unknown := map[string]int{}
	for _, run := range runs {
		if _, ok := meta[run.QuestionKey]; !ok {
			meta[run.QuestionKey] = run
		}
		if run.CitationObservability != observabilityObserved {
			unknown[run.QuestionKey]++
		}
	}
	return meta, unknown
}

// countRun adds one run to the status totals. RunsUnknown is counted separately
// because it does not depend on the status.
func (g *Group) countRun(run sqlite.Run) {
	g.RunsTotal++
	switch run.Status {
	case sqliteStatusSuccess:
		g.RunsSuccess++
	case "error":
		g.RunsError++
	case "cancelled":
		g.RunsCancelled++
	}
}

// citedOwnRate is the citation rate over the runs the provider gave metadata for.
func citedOwnRate(judged []sqlite.Run) Rate {
	cited := 0
	for _, run := range judged {
		if run.CitedOwn {
			cited++
		}
	}
	return NewRate(cited, len(judged))
}

// brandMentionedRate is the mention rate over the successful runs.
func brandMentionedRate(runs []sqlite.Run) Rate {
	branded, success := 0, 0
	for _, run := range runs {
		if run.Status != sqliteStatusSuccess {
			continue
		}
		success++
		if run.BrandMentioned {
			branded++
		}
	}
	return NewRate(branded, success)
}

// questionRates is the per-question view, in question-key order. The first judged
// run carries the text and the category, which do not change between repeats.
func questionRates(perQuestion map[string][]sqlite.Run) []QuestionRate {
	keys := make([]string, 0, len(perQuestion))
	for key := range perQuestion {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	rates := make([]QuestionRate, 0, len(keys))
	for _, key := range keys {
		runs := perQuestion[key]
		meta := runs[0]
		rates = append(rates, QuestionRate{
			QuestionKey:  key,
			QuestionText: meta.QuestionText,
			Category:     meta.Category,
			Rate:         citedOwnRate(runs),
		})
	}
	return rates
}

func buildCoverage(judgedRuns []sqlite.Run, unknownOnly map[string]bool, perQuestion map[string][]sqlite.Run, roster []string) Coverage {
	covered := map[string]bool{}
	judged := map[string]bool{}
	for _, run := range judgedRuns {
		judged[run.QuestionKey] = true
		if run.CitedOwn {
			covered[run.QuestionKey] = true
		}
	}
	coveredList := make([]string, 0, len(covered))
	for key := range covered {
		coveredList = append(coveredList, key)
	}
	sort.Strings(coveredList)

	unknownList := make([]string, 0, len(unknownOnly))
	for key := range unknownOnly {
		if !judged[key] {
			unknownList = append(unknownList, key)
		}
	}
	sort.Strings(unknownList)

	unmeasured := make([]string, 0, len(roster))
	for _, key := range roster {
		if !judged[key] && !unknownOnly[key] {
			unmeasured = append(unmeasured, key)
		}
	}
	sort.Strings(unmeasured)

	denominator := "questions with at least one citation-judgeable answer"
	if len(judged) == 0 {
		return Coverage{
			Rate:                 NewRate(0, 0),
			CoveredQuestions:     coveredList,
			UnmeasuredQuestions:  unmeasured,
			UnknownOnlyQuestions: unknownList,
			Denominator:          denominator,
		}
	}
	return Coverage{
		Rate:                 NewRate(len(coveredList), len(judged)),
		CoveredQuestions:     coveredList,
		UnmeasuredQuestions:  unmeasured,
		UnknownOnlyQuestions: unknownList,
		Denominator:          denominator,
	}
}

func buildDomains(citations []sqlite.CitationRow, judgedRuns []sqlite.Run, opts Options) ([]DomainShare, []DomainRate, int) {
	shares := hostShares(citations, opts)
	perRun, aggregated := aggregationDomains(citations, opts)
	registered := registeredCompetitors(opts)
	for key := range registered {
		aggregated[key] = true
	}
	return shares, domainRates(aggregated, perRun, registered, judgedRuns, opts), len(citations)
}

// hostShares is the per-host share table: every host a citation names, most cited
// first. A citation without a hostname is its own "(no host)" row, classified as
// unknown because there is nothing to classify.
func hostShares(citations []sqlite.CitationRow, opts Options) []DomainShare {
	shareCounts := map[string]int{}
	for _, citation := range citations {
		shareCounts[hostName(citation)]++
	}
	total := len(citations)
	names := make([]string, 0, len(shareCounts))
	for name := range shareCounts {
		names = append(names, name)
	}
	sort.Slice(names, func(i, j int) bool {
		if shareCounts[names[i]] != shareCounts[names[j]] {
			return shareCounts[names[i]] > shareCounts[names[j]]
		}
		return names[i] < names[j]
	})
	shares := make([]DomainShare, 0, len(names))
	for _, name := range names {
		var classification string
		if name != "(no host)" {
			classification = domain.ClassifyDomain(name, opts.OwnDomain, opts.Subdomains, opts.Competitors)
		} else {
			classification = "unknown"
		}
		shares = append(shares, DomainShare{
			Domain:         name,
			Classification: classification,
			Count:          shareCounts[name],
			Share:          NewRate(shareCounts[name], total),
		})
	}
	return shares
}

func hostName(citation sqlite.CitationRow) string {
	if citation.Hostname != nil && *citation.Hostname != "" {
		return *citation.Hostname
	}
	return "(no host)"
}

// aggregationDomains indexes the citations by the site a domain rate counts: the
// registered site, not the individual host. The share table stays per host; this
// is what makes example.com count www.example.com and blog.example.com (D23), and
// the key a citation falls under is the same key the report shows.
func aggregationDomains(citations []sqlite.CitationRow, opts Options) (map[int64]map[string]bool, map[string]bool) {
	perRun := map[int64]map[string]bool{}
	aggregated := map[string]bool{}
	for _, citation := range citations {
		if citation.Hostname == nil || *citation.Hostname == "" {
			continue
		}
		key := domain.AggregationDomain(*citation.Hostname, opts.OwnDomain, opts.Subdomains, opts.Competitors)
		if key == "" {
			continue
		}
		if perRun[citation.RunID] == nil {
			perRun[citation.RunID] = map[string]bool{}
		}
		perRun[citation.RunID][key] = true
		aggregated[key] = true
	}
	return perRun, aggregated
}

// registeredCompetitors lists the aggregation keys the configuration names. A
// domain classified as ours is not a competitor row, even when the same name also
// appears in the competitor list (D23 §7). The classification column decides how
// the row is read, so `registered` must not contradict it.
func registeredCompetitors(opts Options) map[string]bool {
	registered := map[string]bool{}
	for _, competitor := range opts.Competitors {
		key := domain.AggregationDomain(competitor, opts.OwnDomain, opts.Subdomains, opts.Competitors)
		if key == "" {
			continue
		}
		if domain.ClassifyDomain(key, opts.OwnDomain, opts.Subdomains, nil) == "own" {
			continue
		}
		registered[key] = true
	}
	return registered
}

// domainRates is the per-site citation rate over the judged runs, most cited
// first. A run counts once per site however many citations of it the answer had.
func domainRates(aggregated map[string]bool, perRun map[int64]map[string]bool, registered map[string]bool, judgedRuns []sqlite.Run, opts Options) []DomainRate {
	rates := make([]DomainRate, 0, len(aggregated))
	for name := range aggregated {
		hits := 0
		for _, run := range judgedRuns {
			if perRun[run.ID][name] {
				hits++
			}
		}
		rates = append(rates, DomainRate{
			Domain:         name,
			Classification: domain.ClassifyDomain(name, opts.OwnDomain, opts.Subdomains, opts.Competitors),
			Registered:     registered[name],
			Runs:           hits,
			Rate:           NewRate(hits, len(judgedRuns)),
		})
	}
	sort.Slice(rates, func(i, j int) bool {
		if rates[i].Runs != rates[j].Runs {
			return rates[i].Runs > rates[j].Runs
		}
		return rates[i].Domain < rates[j].Domain
	})
	return rates
}

// buildPublicationDestinations counts each configured destination independently.
//
// The answer rate uses judgeable runs as the denominator and counts a run once
// per destination, however many citations of it the answer had. CitationCount
// counts the citations themselves, so it can be larger. The share denominator is
// every citation in the group, not the number of answers: an answer can cite
// several destinations, so the answer rates are not exclusive and are never
// printed as if they partitioned the sample.
func buildPublicationDestinations(
	citations []sqlite.CitationRow,
	judgedRuns []sqlite.Run,
	perQuestion map[string][]sqlite.Run,
	questionMeta map[string]sqlite.Run,
	questionUnknown map[string]int,
	destinations []PublicationDestination,
	totalCitations int,
) []PublicationDestinationRate {
	if len(destinations) == 0 {
		return []PublicationDestinationRate{}
	}
	perRun := make([]map[int64]bool, len(destinations))
	perRunCitations := make([]map[int64]int, len(destinations))
	citationCounts := make([]int, len(destinations))
	hostCounts := make([]map[string]int, len(destinations))
	for index := range destinations {
		perRun[index] = map[int64]bool{}
		perRunCitations[index] = map[int64]int{}
		hostCounts[index] = map[string]int{}
	}
	for _, citation := range citations {
		host := hostName(citation)
		index := matchPublicationDestination(host, destinations)
		if index < 0 {
			continue
		}
		citationCounts[index]++
		perRun[index][citation.RunID] = true
		perRunCitations[index][citation.RunID]++
		if host != "(no host)" {
			hostCounts[index][host]++
		}
	}

	questionKeys := make([]string, 0, len(questionMeta))
	for key := range questionMeta {
		questionKeys = append(questionKeys, key)
	}
	sort.Strings(questionKeys)

	rates := make([]PublicationDestinationRate, 0, len(destinations))
	for index, destination := range destinations {
		questions := make([]DestinationQuestion, 0, len(questionKeys))
		for _, key := range questionKeys {
			judged := perQuestion[key]
			cited, citationsOfQuestion := 0, 0
			for _, run := range judged {
				if perRun[index][run.ID] {
					cited++
				}
				citationsOfQuestion += perRunCitations[index][run.ID]
			}
			meta := questionMeta[key]
			questions = append(questions, DestinationQuestion{
				QuestionKey:   key,
				QuestionText:  meta.QuestionText,
				Category:      meta.Category,
				CitedRuns:     cited,
				Rate:          NewRate(cited, len(judged)),
				CitationCount: citationsOfQuestion,
				UnknownRuns:   questionUnknown[key],
			})
		}

		observedHosts := make([]DestinationHost, 0, len(hostCounts[index]))
		for host, count := range hostCounts[index] {
			observedHosts = append(observedHosts, DestinationHost{Host: host, Citations: count})
		}
		sort.Slice(observedHosts, func(i, j int) bool { return observedHosts[i].Host < observedHosts[j].Host })

		label := destination.Label
		if label == "" {
			label = destination.ID
		}
		rates = append(rates, PublicationDestinationRate{
			ID:            destination.ID,
			Label:         label,
			Hosts:         append([]string(nil), destination.Hosts...),
			CitedRuns:     len(perRun[index]),
			Rate:          NewRate(len(perRun[index]), len(judgedRuns)),
			CitationCount: citationCounts[index],
			Share:         NewRate(citationCounts[index], totalCitations),
			Questions:     questions,
			ObservedHosts: observedHosts,
		})
	}
	return rates
}

// matchPublicationDestination returns the destination with the longest
// configured host that contains host on a label boundary. Validation refuses
// overlapping destinations, but the longest-match rule keeps a hand-edited
// config deterministic. -1 means no configured destination.
func matchPublicationDestination(host string, destinations []PublicationDestination) int {
	best, bestLength := -1, -1
	for index, destination := range destinations {
		for _, configured := range destination.Hosts {
			if !domain.IsOwnDomain(host, configured, true) {
				continue
			}
			length := len(domain.CanonicalHost(configured))
			if length > bestLength {
				best, bestLength = index, length
			}
		}
	}
	return best
}
