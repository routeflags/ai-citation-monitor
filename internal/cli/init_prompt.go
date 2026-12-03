package cli

import (
	"bufio"
	"fmt"
	"io"
	"strings"

	"github.com/routeflags/ai-citation-monitor/internal/config"
	"github.com/routeflags/ai-citation-monitor/internal/question"
)

// The fictional Wiki is the only thing the prompts use as an example. An example
// is printed as "(e.g. ...)" and is saved only when the operator types it; a
// value in "[...]" is the current setting and is what pressing Enter keeps.
const (
	exampleSiteID     = "example-wiki"
	exampleOwnDomain  = "wiki.example.org"
	exampleSiteName   = "Example Wiki"
	exampleBrandTerms = "Example Wiki,Example"
	exampleCompetitor = "reference.example"
	exampleQuestion   = "What is the main topic covered by Example Wiki?"
	exampleCategory   = "definition"
)

// initPrompter reads one line per question and writes the prompt to stderr, so
// stdout stays the result of the command.
type initPrompter struct {
	reader *bufio.Reader
	out    io.Writer
}

// ask prints the example and the default in that order, so they never read as
// the same thing: "(e.g. wiki.example.org) [current.example.org]".
func (p *initPrompter) ask(label, example, current string) (string, error) {
	suffix := ""
	if example != "" {
		suffix += " (e.g. " + example + ")"
	}
	if current != "" {
		suffix += " [" + current + "]"
	}
	fmt.Fprintf(p.out, "%s%s: ", label, suffix)
	line, err := p.reader.ReadString('\n')
	if err != nil && err != io.EOF {
		return "", failf(ExitConfig, "input_failed", "cannot read input: %v", err)
	}
	value := strings.TrimSpace(line)
	if value == "" {
		return current, nil
	}
	return value, nil
}

// category re-asks until the value is in the closed vocabulary. The category is
// part of the question, so an unknown one must not reach the generated file.
func (p *initPrompter) category(label string) (string, error) {
	for {
		value, err := p.ask(label, exampleCategory, exampleCategory)
		if err != nil {
			return "", err
		}
		if validCategory(value) {
			return value, nil
		}
		fmt.Fprintf(p.out, "  category must be one of: %s\n", strings.Join(question.Categories, ", "))
	}
}

// prompt collects the site fields, then (unless skipQuestions) the first
// questions. It returns only what the operator typed: an empty question list
// means no question file is written.
func (a *App) prompt(cfg *config.Config, skipQuestions bool) ([]question.Question, error) {
	p := &initPrompter{reader: bufio.NewReader(a.In), out: a.Err}
	fmt.Fprintln(p.out, "Examples marked (e.g. ...) are illustrations; a default in [...] is kept when you press Enter.")
	fmt.Fprintln(p.out, "Enter lists (brand terms, competitors) comma separated; own_domain is a bare host (no scheme or path).")

	var err error
	if cfg.SiteID, err = p.ask("site_id", exampleSiteID, cfg.SiteID); err != nil {
		return nil, err
	}
	if cfg.OwnDomain, err = p.ask("own_domain", exampleOwnDomain, cfg.OwnDomain); err != nil {
		return nil, err
	}
	if cfg.SiteName, err = p.ask("site name", exampleSiteName, cfg.SiteName); err != nil {
		return nil, err
	}
	if cfg.Market, err = p.ask("market", "", cfg.Market); err != nil {
		return nil, err
	}
	brand := strings.Join(cfg.BrandTerms, ",")
	if brand, err = p.ask("brand terms", exampleBrandTerms, brand); err != nil {
		return nil, err
	}
	cfg.BrandTerms = splitList(brand)
	competitors := strings.Join(cfg.Competitors, ",")
	if competitors, err = p.ask("competitor domains", exampleCompetitor, competitors); err != nil {
		return nil, err
	}
	cfg.Competitors = splitList(competitors)
	if cfg.DB, err = p.ask("database path", "", cfg.DB); err != nil {
		return nil, err
	}

	if skipQuestions {
		return nil, nil
	}
	fmt.Fprintln(p.out, "")
	fmt.Fprintln(p.out, "Initial question set (optional). Press Enter on the question text to finish.")
	questions := make([]question.Question, 0, 4)
	for index := 1; ; index++ {
		text, err := p.ask(fmt.Sprintf("question %d text", index), exampleQuestion, "")
		if err != nil {
			return nil, err
		}
		if text == "" {
			break
		}
		category, err := p.category(fmt.Sprintf("question %d category", index))
		if err != nil {
			return nil, err
		}
		questions = append(questions, question.Question{
			Key: fmt.Sprintf("Q%02d", index), Text: text, Category: category,
		})
	}
	if len(questions) == 0 {
		fmt.Fprintln(p.out, "no questions entered: questions.yml will not be created")
	}
	return questions, nil
}
