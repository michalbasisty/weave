package main

import (
	"fmt"
	"os"
	"os/exec"
	"strings"
	"time"

	"github.com/michalbasisty/weave/internal/weave"
)

const learnUsage = `usage:
  weave learn [list] [--drafts] [--json]     the team's learnings (drafts: only seeds to review)
  weave learn for <file...>                  the learnings a change to these files reaches
  weave learn add "title" --about <target>…  write one to .weave/learnings/ (commit it)
        [--why "…"] [--kind rule|decision|warning|ruled-out|note] [--source "…"]
        [--forbid-call "GET /v1/orders" [--from <glob>]]   the gate fails a new call to it
        [--forbid-text "<regex>" [--in <glob>]]            the gate fails a new line matching it
        [--warn]                                           warn instead of failing
  weave learn show <name>
  weave learn accept <name...> | --all       a reviewed draft becomes active
  weave learn rm <name>                      delete a learning
  weave learn seed [--commits N] [--prs N] [--repo owner/name] [--max N]
                                             drafts from reverts, commit messages and
                                             merged PR review comments (gh)

targets: "GET /api/orders", "endpoint /api/orders/*", "page /cart", "table Invoice",
         "module billing", src/billing/**, apps/web`

func cmdLearn() int {
	sub := "list"
	rest := pos
	if len(pos) > 0 {
		sub, rest = pos[0], pos[1:]
	}
	switch sub {
	case "list", "ls":
		return learnList()
	case "for":
		return learnFor(rest)
	case "add", "new":
		return learnAdd(rest)
	case "show", "cat":
		return learnShow(rest)
	case "accept":
		return learnAccept(rest)
	case "rm", "remove", "delete":
		return learnRemove(rest)
	case "seed":
		return learnSeed()
	case "help":
		fmt.Println(learnUsage)
		return 0
	}
	fmt.Fprintln(os.Stderr, learnUsage)
	return 2
}

func readLearnings() ([]*weave.Learning, bool) {
	all, err := weave.ReadLearnings(root)
	if err != nil {
		fmt.Fprintln(os.Stderr, "weave: "+err.Error())
		return nil, false
	}
	return all, true
}

func learnList() int {
	all, ok := readLearnings()
	if !ok {
		return 1
	}
	if hasFlag("drafts") {
		var drafts []*weave.Learning
		for _, l := range all {
			if l.Draft {
				drafts = append(drafts, l)
			}
		}
		all = drafts
	}
	if hasFlag("json") {
		if all == nil {
			all = []*weave.Learning{}
		}
		return printJSON(all)
	}
	if len(all) == 0 {
		if hasFlag("drafts") {
			fmt.Println("no drafts to review")
		} else {
			fmt.Println("no learnings yet. Write one when a decision is made:\n  weave learn add \"Orders go through the BFF\" --about \"GET /v1/orders\" --why \"…\"\nor start from history:  weave learn seed")
		}
		return 0
	}
	drafts := 0
	for _, l := range all {
		mark := " "
		switch {
		case l.Problem != "":
			mark = "!"
		case l.Draft:
			mark = "?"
			drafts++
		}
		fmt.Printf("%s %-11s %s\n", mark, l.Kind, l.Title)
		detail := l.Path
		if len(l.About) > 0 {
			detail += "  about: " + strings.Join(l.About, ", ")
		}
		fmt.Println("              " + detail)
		if l.Rule != nil {
			fmt.Println("              gate: " + ruleText(l.Rule))
		}
		if l.Problem != "" {
			fmt.Println("              cannot be read: " + l.Problem)
		}
	}
	if drafts > 0 {
		fmt.Printf("\n%d draft(s) marked ? stay out of context and the gate until accepted: weave learn accept <name>\n", drafts)
	}
	return 0
}

func ruleText(r *weave.LearningRule) string {
	var parts []string
	if r.ForbidCall != "" {
		s := "no new call to " + r.ForbidCall
		if len(r.From) > 0 {
			s += " from " + strings.Join(r.From, ", ")
		}
		parts = append(parts, s)
	}
	if r.ForbidText != "" {
		s := "no new line matching " + r.ForbidText
		if len(r.In) > 0 {
			s += " in " + strings.Join(r.In, ", ")
		}
		parts = append(parts, s)
	}
	verdict := " (fails)"
	if r.Severity == "warning" {
		verdict = " (warns)"
	}
	return strings.Join(parts, "; ") + verdict
}

func learnFor(files []string) int {
	if len(files) == 0 {
		fmt.Fprintln(os.Stderr, "usage: weave learn for <file...>")
		return 2
	}
	g, code := graphFor()
	if g == nil {
		return code
	}
	f := weave.Analyze(g, files)
	if f == nil {
		fmt.Println("no file matched: " + strings.Join(files, ", "))
		return 0
	}
	all, ok := readLearnings()
	if !ok {
		return 1
	}
	hits := weave.LearningsFor(all, weave.ScopeOf(f, true), 0)
	if hasFlag("json") {
		if hits == nil {
			hits = []*weave.Learning{}
		}
		return printJSON(hits)
	}
	if len(hits) == 0 {
		fmt.Println("no learning is about what these files reach")
		return 0
	}
	for _, l := range hits {
		fmt.Println(weave.LearnLine(l, 0))
		if l.Why != "" {
			fmt.Println("  " + strings.ReplaceAll(clipLines(l.Why, 3), "\n", "\n  "))
		}
	}
	return 0
}

func clipLines(s string, n int) string {
	lines := strings.Split(s, "\n")
	if len(lines) > n {
		lines = append(lines[:n], "…")
	}
	return strings.Join(lines, "\n")
}

func learnAdd(args []string) int {
	title := strings.TrimSpace(strings.Join(args, " "))
	if title == "" {
		title = arg("title", "")
	}
	n := weave.NewLearning{
		Title:      title,
		Kind:       arg("kind", ""),
		Why:        arg("why", ""),
		Source:     arg("source", ""),
		About:      flagValues("about"),
		ForbidCall: arg("forbid-call", ""),
		From:       flagValues("from"),
		ForbidText: arg("forbid-text", ""),
		In:         flagValues("in"),
		Warn:       hasFlag("warn"),
	}
	l, err := weave.AddLearning(root, n, time.Now())
	if err != nil {
		fmt.Fprintln(os.Stderr, "weave: "+err.Error())
		if title == "" {
			fmt.Fprintln(os.Stderr, learnUsage)
		}
		return 2
	}
	fmt.Println("learned: " + l.Title)
	fmt.Println("  " + l.Path)
	if l.Rule != nil {
		fmt.Println("  gate: " + ruleText(l.Rule))
	}
	if ignoredByGit(l.Path) {
		fmt.Println("\n  git ignores this file, so your team will not get it. In .gitignore, replace")
		fmt.Println("  the .weave/ line with these two (weave init --upgrade does it for you):")
		fmt.Println("    .weave/*\n    !.weave/learnings/")
	} else {
		fmt.Println("  commit it so the team and their agents get it")
	}
	return 0
}

// ignoredByGit is true when git would leave path out of a commit.
func ignoredByGit(path string) bool {
	cmd := exec.Command("git", "check-ignore", "-q", "--no-index", path)
	cmd.Dir = root
	return cmd.Run() == nil
}

func learnShow(args []string) int {
	if len(args) != 1 {
		fmt.Fprintln(os.Stderr, "usage: weave learn show <name>")
		return 2
	}
	all, ok := readLearnings()
	if !ok {
		return 1
	}
	for _, l := range all {
		if l.Name == strings.TrimSuffix(args[0], ".md") || l.Path == args[0] {
			if hasFlag("json") {
				return printJSON(l)
			}
			raw, err := weave.ReadRepoFile(root, l.Path, 64<<10)
			if err != nil {
				fmt.Fprintln(os.Stderr, err)
				return 1
			}
			fmt.Print(string(raw))
			return 0
		}
	}
	fmt.Fprintf(os.Stderr, "no learning named %q (weave learn list)\n", args[0])
	return 1
}

func learnAccept(args []string) int {
	if hasFlag("all") {
		all, ok := readLearnings()
		if !ok {
			return 1
		}
		args = nil
		for _, l := range all {
			if l.Draft {
				args = append(args, l.Name)
			}
		}
		if len(args) == 0 {
			fmt.Println("no drafts to accept")
			return 0
		}
	}
	if len(args) == 0 {
		fmt.Fprintln(os.Stderr, "usage: weave learn accept <name...> | --all")
		return 2
	}
	code := 0
	for _, name := range args {
		changed, err := weave.AcceptLearning(root, name)
		switch {
		case err != nil:
			fmt.Fprintln(os.Stderr, "weave: "+err.Error())
			code = 1
		case changed:
			fmt.Println("accepted " + name)
		default:
			fmt.Println(name + " was not a draft")
		}
	}
	return code
}

func learnRemove(args []string) int {
	if len(args) != 1 {
		fmt.Fprintln(os.Stderr, "usage: weave learn rm <name>")
		return 2
	}
	if err := weave.RemoveLearning(root, args[0]); err != nil {
		fmt.Fprintln(os.Stderr, "weave: "+err.Error())
		return 1
	}
	fmt.Println("removed " + args[0])
	return 0
}

func learnSeed() int {
	commits, prs := 300, 30
	if hasFlag("commits") || hasFlag("prs") {
		// Naming one source reads only the sources named.
		commits, prs = 0, 0
		if hasFlag("commits") {
			commits = intArg("commits", "300")
		}
		if hasFlag("prs") {
			prs = intArg("prs", "30")
		}
	}
	g, code := graphFor()
	if g == nil {
		return code
	}
	res, err := weave.SeedLearnings(root, g, weave.SeedOptions{
		Commits: commits, PRs: prs, Repo: arg("repo", ""), Max: intArg("max", "15"),
	})
	for _, p := range res.Problems {
		fmt.Fprintln(os.Stderr, "skipped "+p)
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "weave: "+err.Error())
		return 1
	}
	if len(res.Added) == 0 {
		fmt.Printf("no new learning found in %d commit(s) and %d merged PR(s)\n", commits, prs)
		return 0
	}
	fmt.Printf("%d draft(s) written to %s (from %d candidate(s)):\n", len(res.Added), weave.LearningsDir, res.Found)
	for _, l := range res.Added {
		fmt.Printf("  ? %-11s %s\n                %s  (%s)\n", l.Kind, l.Title, l.Name, l.Source)
	}
	fmt.Println("\nDrafts stay out of context and the gate. Edit or delete them, then:\n  weave learn accept --all")
	return 0
}
