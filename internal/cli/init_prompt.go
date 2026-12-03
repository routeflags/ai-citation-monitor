package cli

import (
	"bufio"
	"fmt"
	"io"
	"os"
	"strings"

	"golang.org/x/term"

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
	defaultCategory   = "definition"
)

// initPrompter reads one line per question and writes the prompt to stderr, so
// stdout stays the result of the command.
type initPrompter struct {
	reader *bufio.Reader
	in     io.Reader
	out    io.Writer
}

// initAnswers is everything the interactive prompts collected. Keys maps the
// environment variable name to a value; it is never printed.
type initAnswers struct {
	Questions []question.Question
	Keys      map[string]string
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
		value, err := p.ask(label, "", defaultCategory)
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
func (a *App) prompt(cfg *config.Config, skipQuestions bool) (initAnswers, error) {
	answers := initAnswers{Keys: map[string]string{}}
	p := &initPrompter{reader: bufio.NewReader(a.In), in: a.In, out: a.Err}
	fmt.Fprintln(p.out, "Examples marked (e.g. ...) are illustrations; a default in [...] is kept when you press Enter.")
	fmt.Fprintln(p.out, "Enter lists (brand terms, competitors) comma separated; own_domain is a bare host (no scheme or path).")
	if err := p.askSite(cfg); err != nil {
		return answers, err
	}
	if !skipQuestions {
		questions, err := p.askQuestions()
		if err != nil {
			return answers, err
		}
		answers.Questions = questions
	}
	if a.dotEnvDisabled() {
		fmt.Fprintln(p.out, "dotenv: disabled; provider keys were not asked")
		return answers, nil
	}
	keys, err := a.askProviderKeys(p, cfg)
	if err != nil {
		return answers, err
	}
	answers.Keys = keys
	return answers, nil
}

// askSite collects the project fields. The examples and defaults are kept
// separate on every line.
func (p *initPrompter) askSite(cfg *config.Config) error {
	var err error
	if cfg.SiteID, err = p.ask("site_id", exampleSiteID, cfg.SiteID); err != nil {
		return err
	}
	if cfg.OwnDomain, err = p.ask("own_domain", exampleOwnDomain, cfg.OwnDomain); err != nil {
		return err
	}
	if cfg.SiteName, err = p.ask("site name", exampleSiteName, cfg.SiteName); err != nil {
		return err
	}
	if cfg.Market, err = p.ask("market", "", cfg.Market); err != nil {
		return err
	}
	brand := strings.Join(cfg.BrandTerms, ",")
	if brand, err = p.ask("brand terms", exampleBrandTerms, brand); err != nil {
		return err
	}
	cfg.BrandTerms = splitList(brand)
	competitors := strings.Join(cfg.Competitors, ",")
	if competitors, err = p.ask("competitor domains", exampleCompetitor, competitors); err != nil {
		return err
	}
	cfg.Competitors = splitList(competitors)
	if cfg.DB, err = p.ask("database path", "", cfg.DB); err != nil {
		return err
	}
	return nil
}

// askQuestions collects the optional first questions.
func (p *initPrompter) askQuestions() ([]question.Question, error) {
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

// askProviderKeys asks one hidden value per configured provider. Enter skips.
func (a *App) askProviderKeys(p *initPrompter, cfg *config.Config) (map[string]string, error) {
	fmt.Fprintln(p.out, "")
	fmt.Fprintln(p.out, "Provider API keys (input hidden; Enter skips). Values go to .env, never aicm.toml.")
	keys := map[string]string{}
	for _, name := range config.ProviderNames() {
		providerCfg, _ := cfg.Provider(name)
		if strings.TrimSpace(providerCfg.APIKeyEnv) == "" {
			continue
		}
		value, err := p.secret(fmt.Sprintf("%s key (%s)", name, providerCfg.APIKeyEnv))
		if err != nil {
			return nil, err
		}
		if value != "" {
			keys[providerCfg.APIKeyEnv] = value
		}
	}
	return keys, nil
}

// secret reads one provider key without echoing it when stdin is a terminal.
// Tests and redirected stdin fall back to a line read, but the prompt still
// never writes the value to its output.
func (p *initPrompter) secret(label string) (string, error) {
	fmt.Fprintf(p.out, "%s: ", label)
	if file, ok := p.in.(*os.File); ok && term.IsTerminal(int(file.Fd())) && p.reader.Buffered() == 0 {
		data, err := term.ReadPassword(int(file.Fd()))
		fmt.Fprintln(p.out)
		if err != nil {
			return "", failf(ExitConfig, "input_failed", "cannot read hidden input: %v", err)
		}
		return strings.TrimSpace(string(data)), nil
	}
	line, err := p.reader.ReadString('\n')
	if err != nil && err != io.EOF {
		return "", failf(ExitConfig, "input_failed", "cannot read input: %v", err)
	}
	return strings.TrimSpace(line), nil
}
