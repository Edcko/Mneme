package cli

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"strings"
	"time"

	"github.com/Edcko/Mneme/v2/internal/graph"
	"github.com/Edcko/Mneme/v2/internal/recall"
)

// textOption is a text option that knows whether it was given. An option
// given with an empty value is a mistake to report, not an option that was
// left out: a script that passes an empty variable as --since must not get
// every memory back.
type textOption struct {
	value string
	given bool
}

func (o *textOption) String() string { return o.value }

func (o *textOption) Set(value string) error {
	o.value, o.given = value, true
	return nil
}

func (a *App) recall(ctx context.Context, args []string) int {
	var project string
	var since, until, source textOption
	var limit int
	var asJSON, noRefresh bool
	maxAge := recall.DefaultMaxAge.String()
	// Text after the first "--" is part of the question and is never read as
	// an option, so it is kept away from the flag parser.
	var tail []string
	for i, arg := range args {
		if arg == "--" {
			args, tail = args[:i], args[i+1:]
			break
		}
	}
	words, code, ok := a.parse("recall", args, 0, len(args), func(fs *flag.FlagSet) {
		fs.StringVar(&project, "project", "", "")
		fs.Var(&since, "since", "")
		fs.Var(&until, "until", "")
		fs.Var(&source, "source", "")
		fs.IntVar(&limit, "limit", recall.DefaultLimit, "")
		fs.BoolVar(&asJSON, "json", false, "")
		fs.StringVar(&maxAge, "max-age", maxAge, "")
		fs.BoolVar(&noRefresh, "no-refresh", false, "")
	})
	if !ok {
		return code
	}
	age, err := time.ParseDuration(maxAge)
	switch {
	case err != nil:
		return a.usageError("recall: invalid --max-age %q: use a duration such as 90s or 2h", maxAge)
	case age < 0:
		return a.usageError("recall: invalid --max-age %q: it must not be negative", maxAge)
	}
	req := recall.Request{
		Project: project,
		Limit:   limit,
		Refresh: !noRefresh,
		MaxAge:  age,
	}
	now := a.now()
	if since.given {
		if req.Since, err = recall.ParseMoment(since.value, now, false); err != nil {
			return a.momentError("--since", since.value, err)
		}
	}
	if until.given {
		if req.Until, err = recall.ParseMoment(until.value, now, true); err != nil {
			return a.momentError("--until", until.value, err)
		}
	}
	if !req.Since.IsZero() && !req.Until.IsZero() && req.Since.After(req.Until) {
		return a.usageError("recall: --since %q is later than --until %q", since.value, until.value)
	}
	if source.given {
		switch source.value {
		case graph.SourceEngram, graph.SourceJournal:
			req.Source = source.value
		default:
			return a.usageError("recall: invalid --source %q: use %s or %s", source.value, graph.SourceEngram, graph.SourceJournal)
		}
	}
	req.Question = strings.TrimSpace(strings.Join(append(words, tail...), " "))
	if req.Question == "" && !req.Listing() {
		return a.usageError("recall: missing question (usage: mneme %s)", syntaxOf("recall"))
	}
	if a.Recaller == nil {
		return a.fail("recall is not available in this build")
	}
	ans, err := a.Recaller.Recall(ctx, req)
	switch {
	case errors.Is(err, recall.ErrNoTerms):
		return a.usageError("recall: the question has no words to search for; ask with more specific words")
	case err != nil:
		return a.fail("%v", err)
	}
	if asJSON {
		enc := json.NewEncoder(a.Stdout)
		enc.SetEscapeHTML(false)
		if err := enc.Encode(ans); err != nil {
			return a.fail("%v", err)
		}
		return exitOK
	}
	a.printAnswer(ans)
	for _, w := range ans.Warnings {
		fmt.Fprintf(a.Stderr, "mneme: warning: %s\n", w)
	}
	return exitOK
}

// momentError reports a --since or --until that is not a moment.
func (a *App) momentError(option, text string, err error) int {
	return a.usageError("recall: invalid %s %q: %s", option, text, strings.TrimPrefix(err.Error(), "recall: "))
}

// printAnswer writes an answer as text for people.
func (a *App) printAnswer(ans recall.Answer) {
	if len(ans.Entities) == 0 && len(ans.Memories) == 0 {
		fmt.Fprintln(a.Stdout, "nothing found")
		return
	}
	if len(ans.Entities) > 0 {
		fmt.Fprintln(a.Stdout, "entities:")
		for _, e := range ans.Entities {
			line := fmt.Sprintf("  %s (%s) %s", e.Name, e.Type, mentionCount(e.Mentions))
			if len(e.Projects) > 0 {
				line += "; projects: " + strings.Join(e.Projects, ", ")
			}
			fmt.Fprintln(a.Stdout, line)
			if len(e.Associated) > 0 {
				parts := make([]string, len(e.Associated))
				for i, as := range e.Associated {
					parts[i] = fmt.Sprintf("%s (%s, %d)", as.Name, as.Type, as.Weight)
				}
				fmt.Fprintf(a.Stdout, "    associated with: %s\n", strings.Join(parts, ", "))
			}
		}
	}
	if len(ans.Memories) == 0 {
		fmt.Fprintln(a.Stdout, "\nno memories found")
		return
	}
	fmt.Fprintln(a.Stdout, "\nmemories:")
	for _, m := range ans.Memories {
		// A journal memory has no number.
		var fields []string
		if m.Source != graph.SourceJournal {
			fields = append(fields, fmt.Sprintf("#%d", m.Ref))
		}
		if m.Type != "" {
			fields = append(fields, m.Type)
		}
		if m.Project != "" {
			fields = append(fields, m.Project)
		}
		title := m.Title
		if m.Private {
			title += " (private)"
		}
		fields = append(fields, date(m.UpdatedAt), title)
		fmt.Fprintf(a.Stdout, "  %s\n", strings.Join(fields, "  "))
		if m.Excerpt != "" {
			fmt.Fprintf(a.Stdout, "    %s\n", m.Excerpt)
		}
		for _, r := range m.Replaces {
			// What a journal memory replaced is a journal memory: no number.
			if m.Source == graph.SourceJournal {
				fmt.Fprintf(a.Stdout, "    replaces %s\n", r.Title)
				continue
			}
			fmt.Fprintf(a.Stdout, "    replaces #%d %s\n", r.Ref, r.Title)
		}
		for _, l := range m.Links {
			line := fmt.Sprintf("    %s #%d %s (%.2f)", l.Kind, l.Ref, l.Title, l.Confidence)
			if l.Reason != "" {
				line += ": " + l.Reason
			}
			fmt.Fprintln(a.Stdout, line)
		}
	}
}
