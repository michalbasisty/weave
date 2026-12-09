package weave

import (
	"encoding/json"
	"errors"
	"fmt"
	"os/exec"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
)

// Seeding: a first set of learnings from what the repository already says. Git
// history holds reverts (an option tried and ruled out) and commit messages that
// state a rule ("never call…", "do not…"); merged pull requests hold review
// comments that say the same. Every seed is written as a draft, pinned to the
// files it came from that still exist, and stays out of context and the gate
// until a person accepts it.

// SeedOptions says where to look. Commits and PRs of 0 skip that source.
type SeedOptions struct {
	Commits int
	PRs     int
	Repo    string // owner/name; "" reads it from the origin remote
	Max     int    // drafts to write, at most
	Now     time.Time
	// Git and Gh run the two commands; nil runs the real ones in root.
	Git func(args ...string) (string, error)
	Gh  func(args ...string) ([]byte, error)
}

// SeedResult is what a seed run wrote and what it could not read.
type SeedResult struct {
	Added    []*Learning
	Found    int      // candidates before the cap and the duplicate check
	Problems []string // a source that could not be read, said plainly
}

// seed is one candidate learning.
type seed struct {
	title, kind, why, source, date string
	files                          []string
	weight                         int // how many places said it
}

var (
	// A commit message describes what changed; only a sentence that forbids
	// something or says why it was done the odd way is a learning.
	// "never" counts where it opens a clause or follows a subject or modal
	// ("…, never on another port", "we never cache"), not in a past-tense report
	// ("the log never called it").
	reDirective = regexp.MustCompile(`(?i)(?:^|[;:,—–]\s*|\b(?:we|you|should|must|will|can)\s+)never\b|\b(don'?t|do not|must not|mustn'?t|should not|shouldn'?t|avoid|workaround|on purpose|intentionally|deliberately|ruled out|we tried|has to go through|must go through|must always|always use)\b`)
	// Reviewers phrase the same thing as advice.
	reReviewToo = regexp.MustCompile(`(?i)\b(please use|use .+ instead|instead of|prefer|make sure|careful|this breaks|will break|not safe|race condition|always)\b`)
	reTrailer   = regexp.MustCompile(`(?i)^(co-authored-by|signed-off-by|claude-session|reviewed-by|change-id|this reverts commit|https?://)\S*`)
	reRevert    = regexp.MustCompile(`^Revert "(.+)"$`)
	reNoise     = regexp.MustCompile(`(?i)^(nit|typo|lgtm|nice|thanks|\+1)\b`)
	reCodeFence = regexp.MustCompile("(?s)```.*?```")
	reGithubURL = regexp.MustCompile(`github\.com[:/]([^/\s]+)/([^/\s]+?)(?:\.git)?/?$`)
	skipFiles   = regexp.MustCompile(`(?i)(^|/)(package-lock\.json|yarn\.lock|pnpm-lock\.yaml|go\.sum|bun\.lockb|CHANGELOG[^/]*|[^/]*\.md|[^/]*\.snap)$`)
)

// SeedLearnings finds candidate learnings and writes the best of them as drafts.
func SeedLearnings(root string, g *Graph, o SeedOptions) (SeedResult, error) {
	var res SeedResult
	if o.Max <= 0 {
		o.Max = 15
	}
	if o.Now.IsZero() {
		o.Now = time.Now()
	}
	if o.Git == nil {
		o.Git = func(args ...string) (string, error) {
			cmd := exec.Command("git", args...)
			cmd.Dir = root
			out, err := cmd.Output()
			return string(out), err
		}
	}
	if o.Gh == nil {
		o.Gh = func(args ...string) ([]byte, error) {
			cmd := exec.Command("gh", args...)
			cmd.Dir = root
			out, err := cmd.Output()
			var ee *exec.ExitError
			if errors.As(err, &ee) && len(ee.Stderr) > 0 {
				return out, fmt.Errorf("%s", strings.TrimSpace(strings.SplitN(string(ee.Stderr), "\n", 2)[0]))
			}
			return out, err
		}
	}
	live := map[string]bool{}
	for _, n := range g.Nodes {
		if n.Kind == KindFile {
			live[n.Name] = true
		}
	}

	var seeds []seed
	if o.Commits > 0 {
		s, err := seedsFromGit(o, live)
		if err != nil {
			res.Problems = append(res.Problems, "git history: "+err.Error())
		}
		seeds = append(seeds, s...)
	}
	if o.PRs > 0 {
		s, err := seedsFromPRs(o, live)
		if err != nil {
			res.Problems = append(res.Problems, "pull requests: "+err.Error())
		}
		seeds = append(seeds, s...)
	}
	res.Found = len(seeds)

	existing, err := ReadLearnings(root)
	if err != nil {
		return res, err
	}
	seen := map[string]bool{}
	for _, l := range existing {
		seen[normTitle(l.Title)] = true
	}
	// Said in more than one place first, then the newest.
	sort.SliceStable(seeds, func(i, j int) bool {
		if seeds[i].weight != seeds[j].weight {
			return seeds[i].weight > seeds[j].weight
		}
		return seeds[i].date > seeds[j].date
	})
	for _, s := range seeds {
		if len(res.Added) >= o.Max {
			break
		}
		k := normTitle(s.title)
		if seen[k] {
			continue
		}
		seen[k] = true
		l, err := AddLearning(root, NewLearning{
			Title: s.title, Kind: s.kind, Why: s.why, Source: s.source, Date: s.date,
			About: s.files, Draft: true,
		}, o.Now)
		if err != nil {
			return res, err
		}
		res.Added = append(res.Added, l)
	}
	return res, nil
}

func normTitle(t string) string {
	return strings.Join(strings.Fields(strings.ToLower(reSlugJunk.ReplaceAllString(strings.ToLower(t), " "))), " ")
}

// liveFiles is the files a seed can be pinned to: still in the map, not a lock
// file, changelog or snapshot, at most four. A commit that touched more than
// twenty-five files is a sweep, and nothing it says is about one place.
func liveFiles(files []string, live map[string]bool) []string {
	if len(files) > 25 {
		return nil
	}
	var out []string
	for _, f := range files {
		if live[f] && !skipFiles.MatchString(f) {
			out = append(out, f)
			if len(out) == 4 {
				break
			}
		}
	}
	return out
}

func clipText(s string, n int) string {
	s = strings.Join(strings.Fields(s), " ")
	if r := []rune(s); len(r) > n {
		return strings.TrimSpace(string(r[:n-1])) + "…"
	}
	return s
}

// ---------------------------------------------------------------- git

func seedsFromGit(o SeedOptions, live map[string]bool) ([]seed, error) {
	out, err := o.Git("log", "-n", strconv.Itoa(o.Commits), "--no-merges", "--date=short", "--name-only",
		"--format=%x1e%h%x1f%ad%x1f%s%x1f%b%x1f")
	if err != nil {
		return nil, fmt.Errorf("could not read the log (%v)", err)
	}
	var seeds []seed
	for _, rec := range strings.Split(out, "\x1e") {
		f := strings.Split(rec, "\x1f")
		if len(f) < 5 {
			continue
		}
		hash, date, subject, body := f[0], f[1], strings.TrimSpace(f[2]), f[3]
		var files []string
		for _, p := range strings.Split(f[4], "\n") {
			if p = strings.TrimSpace(p); p != "" {
				files = append(files, p)
			}
		}
		about := liveFiles(files, live)
		if len(about) == 0 {
			continue
		}
		source := "commit " + hash + " (" + date + ")"
		if m := reRevert.FindStringSubmatch(subject); m != nil {
			why := strings.TrimSpace(strings.Join(bodyLines(body), " "))
			if why == "" {
				why = "Reverted in " + hash + " on " + date + "; the commit gives no reason. Add one if you know it."
			}
			seeds = append(seeds, seed{title: "Tried and reverted: " + clipText(m[1], 100), kind: LearnRuledOut,
				why: why, source: source, date: date, files: about, weight: 1})
			continue
		}
		for _, line := range append([]string{subject}, bodyLines(body)...) {
			if !reDirective.MatchString(line) || len(strings.Fields(line)) < 4 {
				continue
			}
			seeds = append(seeds, seed{title: clipText(line, 120), kind: LearnDecision,
				why: "From the commit \"" + clipText(subject, 100) + "\".", source: source, date: date, files: about})
			break // one learning per commit: the first line that states a rule
		}
	}
	return seeds, nil
}

// bodyLines is a commit body as sentences. Bodies are wrapped at 72 columns, so
// the lines of a paragraph or a bullet are joined before they are split into
// sentences; trailers and URLs are dropped.
func bodyLines(body string) []string {
	var paras []string
	cur := ""
	flush := func() {
		if strings.TrimSpace(cur) != "" {
			paras = append(paras, strings.TrimSpace(cur))
		}
		cur = ""
	}
	for _, line := range strings.Split(body, "\n") {
		t := strings.TrimSpace(line)
		if t == "" || reTrailer.MatchString(t) {
			flush()
			continue
		}
		if strings.HasPrefix(t, "- ") || strings.HasPrefix(t, "* ") || strings.HasPrefix(t, "• ") {
			flush()
			t = strings.TrimSpace(t[2:])
		}
		cur += " " + t
	}
	flush()
	var out []string
	for _, p := range paras {
		out = append(out, sentences(p)...)
	}
	return out
}

// ---------------------------------------------------------------- pull requests

type ghPull struct {
	Number   int     `json:"number"`
	MergedAt *string `json:"merged_at"`
}

type ghComment struct {
	Body    string `json:"body"`
	Path    string `json:"path"`
	HTMLURL string `json:"html_url"`
	Created string `json:"created_at"`
	User    struct {
		Login string `json:"login"`
		Type  string `json:"type"`
	} `json:"user"`
}

// RepoFromRemote reads owner/name from a GitHub remote URL.
func RepoFromRemote(url string) string {
	m := reGithubURL.FindStringSubmatch(strings.TrimSpace(url))
	if m == nil {
		return ""
	}
	return m[1] + "/" + m[2]
}

func seedsFromPRs(o SeedOptions, live map[string]bool) ([]seed, error) {
	repo := o.Repo
	if repo == "" {
		url, _ := o.Git("remote", "get-url", "origin")
		repo = RepoFromRemote(url)
		if repo == "" {
			return nil, errors.New("origin is not a GitHub repository; pass --repo owner/name")
		}
	}
	raw, err := o.Gh("api", "repos/"+repo+"/pulls?state=closed&sort=updated&direction=desc&per_page=100")
	if err != nil {
		if errors.Is(err, exec.ErrNotFound) {
			return nil, errors.New("this needs the GitHub CLI (gh), signed in: https://cli.github.com")
		}
		return nil, fmt.Errorf("gh api could not list pull requests (%v)", err)
	}
	var pulls []ghPull
	if err := json.Unmarshal(raw, &pulls); err != nil {
		return nil, fmt.Errorf("unexpected answer from gh api (%v)", err)
	}
	type said struct {
		seed
		prs map[int]bool
	}
	byText := map[string]*said{}
	var order []string
	n := 0
	for _, p := range pulls {
		if p.MergedAt == nil {
			continue
		}
		if n++; n > o.PRs {
			break
		}
		raw, err := o.Gh("api", "repos/"+repo+"/pulls/"+strconv.Itoa(p.Number)+"/comments?per_page=100")
		if err != nil {
			continue
		}
		var comments []ghComment
		if json.Unmarshal(raw, &comments) != nil {
			continue
		}
		for _, c := range comments {
			title, why, ok := reviewLearning(c)
			if !ok {
				continue
			}
			about := liveFiles([]string{c.Path}, live)
			if len(about) == 0 {
				continue
			}
			k := normTitle(title)
			s, had := byText[k]
			if !had {
				date := c.Created
				if len(date) >= 10 {
					date = date[:10]
				}
				s = &said{seed: seed{title: title, kind: LearnDecision, why: why, date: date, files: about,
					source: "PR #" + strconv.Itoa(p.Number) + " review by " + c.User.Login}, prs: map[int]bool{}}
				byText[k] = s
				order = append(order, k)
			} else {
				for _, f := range about {
					if !containsFold(s.files, f) && len(s.files) < 4 {
						s.files = append(s.files, f)
					}
				}
			}
			s.prs[p.Number] = true
		}
	}
	var seeds []seed
	for _, k := range order {
		s := byText[k]
		s.weight = len(s.prs)
		if s.weight > 1 {
			s.source += fmt.Sprintf(", raised on %d PRs", s.weight)
		}
		seeds = append(seeds, s.seed)
	}
	return seeds, nil
}

// reviewLearning reads a review comment as a learning: its first sentence that
// states a rule is the title, the rest of the comment is the reason. Bots,
// nits and suggestions without a sentence are not learnings.
func reviewLearning(c ghComment) (title, why string, ok bool) {
	if strings.EqualFold(c.User.Type, "Bot") || strings.HasSuffix(c.User.Login, "[bot]") {
		return "", "", false
	}
	text := strings.TrimSpace(reCodeFence.ReplaceAllString(c.Body, ""))
	if text == "" || reNoise.MatchString(text) || len(text) > 1500 {
		return "", "", false
	}
	for _, sentence := range sentences(text) {
		if len(strings.Fields(sentence)) < 4 {
			continue
		}
		if reDirective.MatchString(sentence) || reReviewToo.MatchString(sentence) {
			why := clipText(text, 600)
			if c.HTMLURL != "" {
				why += "\n\n" + c.HTMLURL
			}
			return clipText(sentence, 120), why, true
		}
	}
	return "", "", false
}

func sentences(text string) []string {
	var out []string
	for _, para := range strings.Split(text, "\n") {
		para = strings.TrimSpace(strings.TrimLeft(strings.TrimSpace(para), ">-*• "))
		start := 0
		for i := 0; i < len(para); i++ {
			if (para[i] == '.' || para[i] == '!' || para[i] == '?') && (i+1 == len(para) || para[i+1] == ' ') {
				out = append(out, strings.TrimSpace(para[start:i+1]))
				start = i + 1
			}
		}
		if rest := strings.TrimSpace(para[start:]); rest != "" {
			out = append(out, rest)
		}
	}
	return out
}
