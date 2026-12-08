package verify

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/michalbasisty/weave/internal/weave"
)

// The team's learnings, read by the gate. A learning with a rule fails (or
// warns on) what a change adds against it: a new call to a forbidden route, or
// a new line matching a forbidden pattern. What was already there is the team's
// known debt and is not judged again. Learnings without a rule, about what the
// change reaches, are listed so the reviewer and the agent see them.

// RuleLearningBroken and RuleLearningUnreadable name the two learning checks.
const (
	RuleLearningBroken     = "learning-rule"
	RuleLearningUnreadable = "learning-unreadable"
)

func init() {
	ruleDescriptions[RuleLearningBroken] = "A change goes against a rule the team wrote down in .weave/learnings"
	ruleDescriptions[RuleLearningUnreadable] = "A learning in .weave/learnings could not be read"
}

// LearningNote is a learning a change reaches, as the report lists it.
type LearningNote struct {
	Title string `json:"title"`
	Kind  string `json:"kind"`
	Path  string `json:"path"`
}

type learnResult struct {
	errors, warnings []string
	findings         []Finding
	notes            []LearningNote
}

// violation is one thing a change added against a rule.
type violation struct {
	file, what string
	line       int
	endpoint   string
}

// checkLearnings judges f against the repository's learnings. base is the graph
// the change started from; nil means every call in the changed files is new.
// textRange is the git range whose added lines forbid-text reads ("" when there
// is no git diff to read and the whole changed file counts).
func checkLearnings(g, base *weave.Graph, root, textRange string, f *weave.Facts) learnResult {
	var out learnResult
	all, err := weave.ReadLearnings(root)
	if err != nil || len(all) == 0 {
		return out
	}
	broken := map[string]bool{}
	var added map[string][]addedLine
	for _, l := range all {
		if l.Problem != "" {
			if l.Draft {
				continue
			}
			msg := "learning " + l.Path + " cannot be read: " + l.Problem
			out.warnings = append(out.warnings, msg)
			out.findings = append(out.findings, Finding{Rule: RuleLearningUnreadable, Severity: SeverityWarning, Message: msg, File: l.Path})
			continue
		}
		if l.Draft || l.Rule == nil {
			continue
		}
		var vs []violation
		if l.Rule.ForbidCall != "" {
			vs = append(vs, newCalls(g, base, root, f.Files, l.Rule)...)
		}
		if re := l.Rule.Regexp(); re != nil {
			if added == nil {
				added = addedLines(root, textRange, f.Files)
			}
			for _, file := range f.Files {
				if !l.Rule.InMatches(file) {
					continue
				}
				for _, a := range added[file] {
					if re.MatchString(a.text) {
						vs = append(vs, violation{file: file, line: a.line, what: "new line matches " + strconv.Quote(l.Rule.ForbidText)})
					}
				}
			}
		}
		if len(vs) == 0 {
			continue
		}
		broken[l.Path] = true
		severity := SeverityError
		if l.Rule.Severity == "warning" {
			severity = SeverityWarning
		}
		first := vs[0]
		summary := fmt.Sprintf("learning %q: %s at %s (%s)", l.Title, first.what, at(first.file, first.line), l.Path)
		if len(vs) > 1 {
			summary += fmt.Sprintf(" +%d more", len(vs)-1)
		}
		if severity == SeverityError {
			out.errors = append(out.errors, summary)
		} else {
			out.warnings = append(out.warnings, summary)
		}
		for _, v := range vs {
			out.findings = append(out.findings, Finding{
				Rule:     RuleLearningBroken,
				Severity: severity,
				Message:  fmt.Sprintf("%s: %s (%s)", l.Title, v.what, l.Path),
				File:     v.file,
				Line:     v.line,
				Endpoint: v.endpoint,
				Learning: l.Path,
			})
		}
	}
	for _, l := range weave.LearningsFor(all, weave.ScopeOf(f, true), 0) {
		if !broken[l.Path] {
			out.notes = append(out.notes, LearningNote{Title: l.Title, Kind: l.Kind, Path: l.Path})
		}
	}
	return out
}

func at(file string, line int) string {
	if line > 0 {
		return file + ":" + strconv.Itoa(line)
	}
	return file
}

// newCalls is every call from a changed file to a route the rule forbids that
// the base graph did not have.
func newCalls(g, base *weave.Graph, root string, files []string, r *weave.LearningRule) []violation {
	had := map[string]bool{}
	if base != nil {
		for _, e := range base.Edges {
			if e.Kind == "calls" || e.Kind == "calls_missing" {
				had[e.From+"\x00"+e.To] = true
			}
		}
	}
	ix := weave.NewIndex(g)
	var out []violation
	for _, file := range files {
		if !r.FromMatches(file) {
			continue
		}
		from := weave.FileID(file)
		edges := append(ix.From(from, "calls"), ix.From(from, "calls_missing")...)
		for _, e := range edges {
			n := ix.Node(e.To)
			if n == nil || !weave.EndpointMatch(r.ForbidCall, n.Name) || had[e.From+"\x00"+e.To] {
				continue
			}
			line := 0
			if n.Kind == weave.KindCall && n.File != nil && *n.File == file && n.Line != nil {
				line = *n.Line
			} else {
				line = lineOf(root, file, n.Name)
			}
			out = append(out, violation{file: file, line: line, what: "new call to " + n.Name, endpoint: n.Name})
		}
	}
	return out
}

// lineOf is the first line of file that spells the route's literal prefix, 0
// when none does. A matched call has no line in the graph, and a report that
// says where is worth one read of a changed file.
func lineOf(root, file, endpoint string) int {
	fields := strings.Fields(endpoint)
	if len(fields) < 2 {
		return 0
	}
	var lit []string
	for _, s := range strings.Split(fields[1], "/") {
		if s == "" {
			continue
		}
		if strings.ContainsAny(s, ":{[$<*") {
			break
		}
		lit = append(lit, s)
	}
	if len(lit) == 0 {
		return 0
	}
	raw, err := weave.ReadRepoFile(root, file, 2<<20)
	if err != nil {
		return 0
	}
	lines := strings.Split(string(raw), "\n")
	for _, needle := range []string{"/" + strings.Join(lit, "/"), lit[len(lit)-1]} {
		for i, line := range lines {
			if strings.Contains(line, needle) {
				return i + 1
			}
		}
	}
	return 0
}

type addedLine struct {
	line int
	text string
}

// addedLines is what a change added to each file: the `+` lines of the git diff
// over textRange, and every line of an untracked file. With no range, or no git,
// the whole changed file counts.
func addedLines(root, textRange string, files []string) map[string][]addedLine {
	out := map[string][]addedLine{}
	whole := func(file string) {
		raw, err := weave.ReadRepoFile(root, file, 2<<20)
		if err != nil {
			return
		}
		for i, line := range strings.Split(string(raw), "\n") {
			out[file] = append(out[file], addedLine{i + 1, line})
		}
	}
	if textRange == "" {
		for _, f := range files {
			whole(f)
		}
		return out
	}
	diff, err := gitOut(root, "-c", "core.quotepath=off", "diff", "-U0", "--no-color", "--no-ext-diff", "--relative", textRange, "--")
	if err != nil {
		for _, f := range files {
			whole(f)
		}
		return out
	}
	want := map[string]bool{}
	for _, f := range files {
		want[f] = true
	}
	file, next := "", 0
	for _, line := range strings.Split(diff, "\n") {
		switch {
		case strings.HasPrefix(line, "+++ "):
			file = strings.TrimPrefix(strings.TrimPrefix(line, "+++ "), "b/")
			if !want[file] {
				file = ""
			}
		case strings.HasPrefix(line, "@@ "):
			// @@ -a,b +c,d @@
			if i := strings.Index(line, " +"); i >= 0 {
				spec := line[i+2:]
				if j := strings.IndexAny(spec, ", "); j >= 0 {
					spec = spec[:j]
				}
				next, _ = strconv.Atoi(spec)
			}
		case strings.HasPrefix(line, "+") && file != "":
			out[file] = append(out[file], addedLine{next, line[1:]})
			next++
		}
	}
	if !strings.Contains(textRange, "...") {
		// The working tree: an untracked file is all new and has no diff.
		if raw, err := gitOut(root, "ls-files", "--others", "--exclude-standard", "-z"); err == nil {
			untracked := map[string]bool{}
			for _, p := range strings.Split(raw, "\x00") { // ls-files is relative to root already
				untracked[p] = true
			}
			for _, f := range files {
				if untracked[f] {
					whole(f)
				}
			}
		}
	}
	return out
}
