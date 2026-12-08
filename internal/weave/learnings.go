package weave

import (
	"bytes"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"

	"go.yaml.in/yaml/v3"
)

// Learnings are what a team decided about a part of the app: a rule, a decision,
// a warning, an option that was tried and ruled out. Each one is a short Markdown
// file in .weave/learnings/, committed with the code, and pinned to the parts of
// the map it is about (an endpoint, a screen, a table, a module, a path).
//
// They differ from memory notes (.weave/memory.jsonl) in three ways: they are
// shared through git, they surface only when a change touches what they are
// about, and a learning can carry a rule that `weave check` enforces.
//
//	---
//	title: Orders go through the BFF, never /v1/orders
//	kind: rule
//	about: [endpoint GET /v1/orders, apps/web/src/api/**]
//	forbid-call: GET /v1/orders     # a new call to it fails the gate
//	from: apps/web/**               # ...from these files only (optional)
//	source: "PR #123, review by ana"   # quoted: a bare # starts a comment
//	date: 2026-12-08
//	---
//	The legacy route skips the auth middleware. Use GET /api/orders.

// LearningsDir is where learnings live, relative to the repository root.
const LearningsDir = ".weave/learnings"

// Learning kinds. A learning with a rule and no kind is a rule; one with neither
// is a note.
const (
	LearnRule     = "rule"
	LearnDecision = "decision"
	LearnWarning  = "warning"
	LearnRuledOut = "ruled-out"
	LearnNote     = "note"
)

var learnKinds = map[string]string{
	"rule": LearnRule, "decision": LearnDecision, "warning": LearnWarning, "gotcha": LearnWarning,
	"ruled-out": LearnRuledOut, "tried": LearnRuledOut, "rejected": LearnRuledOut, "note": LearnNote,
}

// Learning is one file of .weave/learnings.
type Learning struct {
	Path   string        `json:"path"` // .weave/learnings/<name>.md
	Name   string        `json:"name"`
	Title  string        `json:"title"`
	Kind   string        `json:"kind"`
	About  []string      `json:"about"`
	Why    string        `json:"why,omitempty"`
	Source string        `json:"source,omitempty"`
	Date   string        `json:"date,omitempty"`
	Draft  bool          `json:"draft,omitempty"`
	Rule   *LearningRule `json:"rule,omitempty"`
	// Problem is why the file could not be fully read: a learning with a broken
	// rule is listed and reported, never silently skipped.
	Problem string `json:"problem,omitempty"`

	targets []target
}

// LearningRule is what the gate enforces for a learning. Only what a change adds
// is judged: a call or line that was already there is the team's known debt.
type LearningRule struct {
	ForbidCall string   `json:"forbidCall,omitempty"` // an endpoint pattern: `GET /v1/orders`, `* /internal/**`
	From       []string `json:"from,omitempty"`       // path globs the calls are judged in; empty is everywhere
	ForbidText string   `json:"forbidText,omitempty"` // a regular expression no added line may match
	In         []string `json:"in,omitempty"`         // path globs the text is judged in; empty is everywhere
	Severity   string   `json:"severity"`             // "error" fails the gate, "warning" only says so

	re *regexp.Regexp
}

// Regexp is the compiled ForbidText, nil when there is none.
func (r *LearningRule) Regexp() *regexp.Regexp { return r.re }

// FromMatches reports whether a call from file is judged by this rule.
func (r *LearningRule) FromMatches(file string) bool { return anyGlob(r.From, file) }

// InMatches reports whether an added line in file is judged by this rule.
func (r *LearningRule) InMatches(file string) bool { return anyGlob(r.In, file) }

// ---------------------------------------------------------------- parsing

type strList []string

func (s *strList) UnmarshalYAML(n *yaml.Node) error {
	switch n.Kind {
	case yaml.ScalarNode:
		if v := strings.TrimSpace(n.Value); v != "" {
			*s = strList{v}
		}
		return nil
	case yaml.SequenceNode:
		var out strList
		for _, c := range n.Content {
			if c.Kind != yaml.ScalarNode {
				return fmt.Errorf("line %d: expected text", c.Line)
			}
			if v := strings.TrimSpace(c.Value); v != "" {
				out = append(out, v)
			}
		}
		*s = out
		return nil
	}
	return fmt.Errorf("line %d: expected text or a list", n.Line)
}

type learningFront struct {
	Title      string  `yaml:"title"`
	Kind       string  `yaml:"kind"`
	About      strList `yaml:"about"`
	ForbidCall string  `yaml:"forbid-call"`
	From       strList `yaml:"from"`
	ForbidText string  `yaml:"forbid-text"`
	In         strList `yaml:"in"`
	Severity   string  `yaml:"severity"`
	Source     string  `yaml:"source"`
	Date       string  `yaml:"date"`
	Status     string  `yaml:"status"`
}

// ParseLearning reads one learning file. name is the file name without .md. A
// file without front matter is a note titled by its first heading; it is
// listed, but it is about nothing until it says what it is about.
func ParseLearning(name string, raw []byte) *Learning {
	l := &Learning{Path: LearningsDir + "/" + name + ".md", Name: name}
	text := strings.ReplaceAll(string(bytes.TrimPrefix(raw, []byte("\xef\xbb\xbf"))), "\r\n", "\n")
	var front learningFront
	body := text
	if strings.HasPrefix(text, "---\n") {
		end := strings.Index(text[4:], "\n---")
		if end < 0 {
			l.Problem = "front matter is not closed with ---"
			body = ""
		} else {
			if err := yaml.Unmarshal([]byte(text[4:4+end]), &front); err != nil {
				l.Problem = "front matter: " + strings.TrimPrefix(err.Error(), "yaml: ")
				if strings.Contains(err.Error(), "mapping values") {
					l.Problem += " (put a value that contains \": \" in quotes)"
				}
			}
			body = text[4+end+4:]
			if i := strings.IndexByte(body, '\n'); i >= 0 {
				body = body[i+1:]
			} else {
				body = ""
			}
		}
	}
	body = strings.TrimSpace(body)
	l.Title = strings.TrimSpace(front.Title)
	if l.Title == "" {
		// The first heading, or the first line, names a learning written by hand.
		for _, line := range strings.Split(body, "\n") {
			if t := strings.TrimSpace(strings.TrimLeft(line, "# ")); t != "" {
				l.Title = t
				body = strings.TrimSpace(strings.TrimPrefix(body, line))
				break
			}
		}
	}
	if l.Title == "" {
		l.Title = strings.ReplaceAll(name, "-", " ")
	}
	l.Why = body
	l.Source = strings.TrimSpace(front.Source)
	l.Date = strings.TrimSpace(front.Date)
	l.Draft = strings.EqualFold(strings.TrimSpace(front.Status), "draft")
	l.About = append([]string{}, front.About...)

	if front.ForbidCall != "" || front.ForbidText != "" {
		r := &LearningRule{
			ForbidCall: strings.TrimSpace(front.ForbidCall),
			From:       append([]string{}, front.From...),
			ForbidText: front.ForbidText,
			In:         append([]string{}, front.In...),
			Severity:   "error",
		}
		switch strings.ToLower(strings.TrimSpace(front.Severity)) {
		case "", "fail", "error":
		case "warn", "warning":
			r.Severity = "warning"
		default:
			l.Problem = joinProblem(l.Problem, "severity is fail or warn, not "+front.Severity)
		}
		if r.ForbidText != "" {
			re, err := regexp.Compile(r.ForbidText)
			if err != nil {
				l.Problem = joinProblem(l.Problem, "forbid-text is not a valid regular expression: "+err.Error())
			} else {
				r.re = re
			}
		}
		if r.ForbidCall != "" {
			if _, ok := splitEndpoint(r.ForbidCall); !ok {
				l.Problem = joinProblem(l.Problem, "forbid-call is METHOD /path, like GET /v1/orders")
			}
		}
		l.Rule = r
	}

	kind := strings.ToLower(strings.TrimSpace(front.Kind))
	switch {
	case kind == "" && l.Rule != nil:
		l.Kind = LearnRule
	case kind == "":
		l.Kind = LearnNote
	case learnKinds[kind] != "":
		l.Kind = learnKinds[kind]
	default:
		l.Kind = LearnNote
		l.Problem = joinProblem(l.Problem, "kind is rule, decision, warning, ruled-out or note, not "+front.Kind)
	}

	for _, a := range l.About {
		l.targets = append(l.targets, parseTarget(a))
	}
	if l.Rule != nil && l.Rule.ForbidCall != "" {
		// What a rule forbids is what it is about: it surfaces wherever the route does.
		l.targets = append(l.targets, target{kind: KindEndpoint, pat: l.Rule.ForbidCall})
	}
	return l
}

func joinProblem(a, b string) string {
	if a == "" {
		return b
	}
	return a + "; " + b
}

// ReadLearnings is every learning in the repository, drafts included, sorted by
// name. A missing directory is no learnings. Each file is read through a root
// pinned at the repository, so a link cannot pull a file in from outside it.
func ReadLearnings(root string) ([]*Learning, error) {
	r, err := openRoot(root)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return []*Learning{}, nil
		}
		return nil, err
	}
	defer r.Close()
	dir, err := r.OpenRoot(LearningsDir)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return []*Learning{}, nil
		}
		return nil, err
	}
	defer dir.Close()
	f, err := dir.Open(".")
	if err != nil {
		return nil, err
	}
	entries, err := f.ReadDir(-1)
	_ = f.Close()
	if err != nil {
		return nil, err
	}
	out := []*Learning{}
	for _, e := range entries {
		n := e.Name()
		if e.IsDir() || !strings.HasSuffix(n, ".md") || strings.HasPrefix(n, ".") || strings.EqualFold(n, "README.md") {
			continue
		}
		raw, err := readFileAt(dir, n, 64<<10)
		if err != nil {
			out = append(out, &Learning{Path: LearningsDir + "/" + n, Name: strings.TrimSuffix(n, ".md"),
				Title: strings.TrimSuffix(n, ".md"), Kind: LearnNote, Problem: "unreadable or larger than 64 KB"})
			continue
		}
		out = append(out, ParseLearning(strings.TrimSuffix(n, ".md"), raw))
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out, nil
}

// ---------------------------------------------------------------- targets

// target is one `about` entry: a kind of node and a pattern for its name.
type target struct {
	kind string // endpoint, page, table, module, file, or "" for a bare name
	pat  string
}

var (
	reMethodLead = regexp.MustCompile(`(?i)^(GET|POST|PUT|PATCH|DELETE|HEAD|OPTIONS|ANY|ALL|QUERY|MUTATION|SUBSCRIPTION|\*)\s+\S`)
	targetKinds  = map[string]string{
		"endpoint": KindEndpoint, "route": KindEndpoint, "api": KindEndpoint,
		"page": KindPage, "screen": KindPage,
		"table": KindTable, "model": KindTable,
		"module": KindModule,
		"file":   KindFile, "path": KindFile, "dir": KindFile,
	}
)

func parseTarget(s string) target {
	s = strings.TrimSpace(s)
	if i := strings.IndexAny(s, " :"); i > 0 {
		if k, ok := targetKinds[strings.ToLower(s[:i])]; ok {
			return target{kind: k, pat: strings.TrimSpace(s[i+1:])}
		}
	}
	switch {
	case reMethodLead.MatchString(s):
		return target{kind: KindEndpoint, pat: s}
	case strings.ContainsAny(s, "/.*"):
		return target{kind: KindFile, pat: s}
	}
	return target{pat: s}
}

// LearnScope is what a change reaches, in the terms a learning is about.
type LearnScope struct {
	Files, Endpoints, Pages, Tables, Modules []string
}

// ScopeOf turns facts into a scope. Narrow is what the files themselves declare
// or call (the context pack); wide adds everything their modules reach (impact
// and the gate), so a learning about a route surfaces for any edit that moves it.
func ScopeOf(f *Facts, wide bool) LearnScope {
	s := LearnScope{Files: f.Files, Tables: f.Tables, Modules: f.Modules}
	eps := f.FileEndpoints
	if wide {
		eps = append(append([]*GNode{}, f.Endpoints...), f.ViaEndpoints...)
	}
	for _, e := range eps {
		s.Endpoints = append(s.Endpoints, e.Name)
	}
	for _, p := range f.Pages {
		if wide || p.Conf != ConfInferred {
			s.Pages = append(s.Pages, p.Name)
		}
	}
	return s
}

// Matches reports whether the learning is about anything in s.
func (l *Learning) Matches(s LearnScope) bool {
	for _, t := range l.targets {
		if t.matches(s) {
			return true
		}
	}
	return false
}

func (t target) matches(s LearnScope) bool {
	switch t.kind {
	case KindEndpoint:
		for _, e := range s.Endpoints {
			if EndpointMatch(t.pat, e) {
				return true
			}
		}
	case KindPage:
		for _, p := range s.Pages {
			if p == t.pat || (strings.ContainsAny(t.pat, "*?") && Glob(strings.TrimPrefix(t.pat, "/"), strings.TrimPrefix(p, "/"))) {
				return true
			}
		}
	case KindTable:
		return containsFold(s.Tables, t.pat)
	case KindModule:
		return containsFold(s.Modules, t.pat)
	case KindFile:
		for _, f := range s.Files {
			if Glob(t.pat, f) {
				return true
			}
		}
	default:
		return containsFold(s.Tables, t.pat) || containsFold(s.Modules, t.pat)
	}
	return false
}

func containsFold(list []string, s string) bool {
	for _, x := range list {
		if strings.EqualFold(x, s) {
			return true
		}
	}
	return false
}

// LearningsFor is the active learnings about anything in s: rules that fail the
// gate first, then warnings, decisions and the rest, newest first within each,
// at most n (n <= 0 is all). Drafts and learnings that could not be read are
// left out: an unreviewed seed must not steer an agent.
func LearningsFor(all []*Learning, s LearnScope, n int) []*Learning {
	var hits []*Learning
	for _, l := range all {
		if !l.Draft && l.Problem == "" && l.Matches(s) {
			hits = append(hits, l)
		}
	}
	sort.SliceStable(hits, func(i, j int) bool {
		a, b := learnRank(hits[i]), learnRank(hits[j])
		if a != b {
			return a < b
		}
		return hits[i].Date > hits[j].Date
	})
	if n > 0 && len(hits) > n {
		hits = hits[:n]
	}
	return hits
}

func learnRank(l *Learning) int {
	switch {
	case l.Rule != nil && l.Rule.Severity == "error":
		return 0
	case l.Kind == LearnRule || l.Kind == LearnWarning:
		return 1
	case l.Kind == LearnRuledOut:
		return 2
	case l.Kind == LearnDecision:
		return 3
	}
	return 4
}

// learningsAt reads the learnings for a graph's root, ignoring an unreadable
// directory: the context pack and impact must never fail on it.
func learningsAt(root string) []*Learning {
	all, err := ReadLearnings(root)
	if err != nil {
		return nil
	}
	return all
}

// LearnLine is a learning in one line: its title, what kind it is, and where
// the full text is.
func LearnLine(l *Learning, width int) string {
	title := l.Title
	if width > 0 && len([]rune(title)) > width {
		title = string([]rune(title)[:width]) + "…"
	}
	tag := l.Kind
	if l.Rule != nil {
		tag = "rule, " + map[string]string{"error": "enforced", "warning": "warned"}[l.Rule.Severity]
	}
	return title + " [" + tag + "] " + l.Path
}

// ---------------------------------------------------------------- patterns

var reParamSeg = regexp.MustCompile(`^(?::.+|\{.+\}|\[.+\]|\$.+|<.+>|\$\{.+\})$`)

// splitEndpoint reads `METHOD /path` or `/path`; the method is "" for any.
func splitEndpoint(p string) ([2]string, bool) {
	fields := strings.Fields(p)
	switch len(fields) {
	case 1:
		if strings.HasPrefix(fields[0], "/") || strings.HasPrefix(fields[0], "*") {
			return [2]string{"", fields[0]}, true
		}
	case 2:
		m := strings.ToUpper(fields[0])
		if m == "*" || m == "ANY" || m == "ALL" {
			m = ""
		}
		return [2]string{m, fields[1]}, true
	}
	return [2]string{}, false
}

func normSegs(path string) []string {
	var out []string
	for _, s := range strings.Split(strings.Trim(path, "/"), "/") {
		if s == "" {
			continue
		}
		if reParamSeg.MatchString(s) {
			s = ":"
		}
		out = append(out, s)
	}
	return out
}

// EndpointMatch reports whether an endpoint or call name (`GET /api/orders/:id`)
// matches a pattern. The method may be `*` or left out. In the path, `*` is one
// segment, `**` any number, and a parameter in any router's spelling (`:id`,
// `{id}`, `[id]`, `$id`) matches a parameter. The pattern may name the path's
// tail, since the mount prefix is not always where the reader expects it.
func EndpointMatch(pattern, name string) bool {
	p, ok := splitEndpoint(pattern)
	if !ok {
		return false
	}
	n, ok := splitEndpoint(name)
	if !ok {
		return false
	}
	if p[0] != "" && p[0] != n[0] {
		return false
	}
	ps, ns := normSegs(p[1]), normSegs(n[1])
	if segMatch(ps, ns) {
		return true
	}
	// A route's full path depends on where its router is mounted, and a call is
	// written relative to the client's base URL, so the pattern may also name the
	// tail: `/orders/:id` matches `/api/v1/orders/:id`. The tail must hold a
	// literal segment, or `/:id` would match every route.
	literal := false
	for _, s := range ps {
		if s != "*" && s != "**" && s != ":" {
			literal = true
		}
	}
	if !literal || (len(ps) > 0 && ps[0] == "**") {
		return false
	}
	for i := 1; i < len(ns); i++ {
		if segMatch(ps, ns[i:]) {
			return true
		}
	}
	return false
}

func segMatch(p, n []string) bool {
	if len(p) == 0 {
		return len(n) == 0
	}
	if p[0] == "**" {
		for i := 0; i <= len(n); i++ {
			if segMatch(p[1:], n[i:]) {
				return true
			}
		}
		return false
	}
	if len(n) == 0 {
		return false
	}
	if p[0] == "*" || p[0] == n[0] {
		return segMatch(p[1:], n[1:])
	}
	return false
}

var globCache sync.Map // pattern -> *regexp.Regexp

// Glob matches a repo-relative path. `**` crosses directories, `*` and `?` do
// not. A pattern with no wildcard is a file or a directory: `apps/web` matches
// everything under it.
func Glob(pattern, file string) bool {
	pattern = strings.TrimPrefix(strings.ReplaceAll(strings.TrimSpace(pattern), `\`, "/"), "./")
	file = strings.TrimPrefix(strings.ReplaceAll(file, `\`, "/"), "./")
	if pattern == "" {
		return false
	}
	if !strings.ContainsAny(pattern, "*?") {
		pattern = strings.TrimSuffix(pattern, "/")
		return file == pattern || strings.HasPrefix(file, pattern+"/")
	}
	re, ok := globCache.Load(pattern)
	if !ok {
		re, _ = globCache.LoadOrStore(pattern, regexp.MustCompile("^"+globRegexp(pattern)+"$"))
	}
	return re.(*regexp.Regexp).MatchString(file)
}

func globRegexp(p string) string {
	var b strings.Builder
	for i := 0; i < len(p); i++ {
		c := p[i]
		switch {
		case c == '*' && i+1 < len(p) && p[i+1] == '*':
			i++
			if i+1 < len(p) && p[i+1] == '/' {
				i++
				b.WriteString("(?:.*/)?")
			} else {
				b.WriteString(".*")
			}
		case c == '*':
			b.WriteString("[^/]*")
		case c == '?':
			b.WriteString("[^/]")
		default:
			b.WriteString(regexp.QuoteMeta(string(c)))
		}
	}
	return b.String()
}

func anyGlob(globs []string, file string) bool {
	if len(globs) == 0 {
		return true
	}
	for _, g := range globs {
		if Glob(g, file) {
			return true
		}
	}
	return false
}

// ---------------------------------------------------------------- writing

// NewLearning is what `weave learn add`, the seeders and the MCP tool write.
type NewLearning struct {
	Title, Kind, Why, Source, Date string
	About                          []string
	ForbidCall                     string
	From                           []string
	ForbidText                     string
	In                             []string
	Warn, Draft                    bool
}

type learningOut struct {
	Title      string   `yaml:"title"`
	Kind       string   `yaml:"kind,omitempty"`
	About      []string `yaml:"about,omitempty,flow"`
	ForbidCall string   `yaml:"forbid-call,omitempty"`
	From       []string `yaml:"from,omitempty,flow"`
	ForbidText string   `yaml:"forbid-text,omitempty"`
	In         []string `yaml:"in,omitempty,flow"`
	Severity   string   `yaml:"severity,omitempty"`
	Source     string   `yaml:"source,omitempty"`
	Date       string   `yaml:"date,omitempty"`
	Status     string   `yaml:"status,omitempty"`
}

// RenderLearning is the file text for n.
func RenderLearning(n NewLearning) ([]byte, error) {
	out := learningOut{
		Title: strings.TrimSpace(n.Title), Kind: n.Kind, About: n.About,
		ForbidCall: n.ForbidCall, From: n.From, ForbidText: n.ForbidText, In: n.In,
		Source: n.Source, Date: n.Date,
	}
	if n.Warn && (n.ForbidCall != "" || n.ForbidText != "") {
		out.Severity = "warn"
	}
	if n.Draft {
		out.Status = "draft"
	}
	y, err := yaml.Marshal(out)
	if err != nil {
		return nil, err
	}
	body := strings.TrimSpace(n.Why)
	text := "---\n" + string(y) + "---\n"
	if body != "" {
		text += "\n" + body + "\n"
	}
	return []byte(text), nil
}

// Validate checks n the way the gate will read it, so a bad pattern is refused
// when it is written instead of discovered on a pull request.
func (n NewLearning) Validate() error {
	if strings.TrimSpace(n.Title) == "" {
		return errors.New("a learning needs a title")
	}
	if len(n.About) == 0 && n.ForbidCall == "" {
		return errors.New("say what it is about: --about \"GET /api/orders\", --about src/billing/**, --about \"table Invoice\"")
	}
	if n.Kind != "" && learnKinds[strings.ToLower(n.Kind)] == "" {
		return errors.New("kind is rule, decision, warning, ruled-out or note")
	}
	if n.ForbidCall != "" {
		if _, ok := splitEndpoint(n.ForbidCall); !ok {
			return errors.New("forbid-call is METHOD /path, like GET /v1/orders")
		}
	}
	if n.ForbidText != "" {
		if _, err := regexp.Compile(n.ForbidText); err != nil {
			return fmt.Errorf("forbid-text: %v", err)
		}
	}
	return nil
}

var reSlugJunk = regexp.MustCompile(`[^a-z0-9]+`)

// LearnSlug is a file name for a title: lower case, dashes, at most 48 bytes.
func LearnSlug(title string) string {
	s := strings.Trim(reSlugJunk.ReplaceAllString(strings.ToLower(title), "-"), "-")
	if len(s) > 48 {
		s = strings.TrimRight(s[:48], "-")
		if i := strings.LastIndexByte(s, '-'); i > 24 {
			s = s[:i]
		}
	}
	if s == "" {
		s = "learning"
	}
	return s
}

// AddLearning writes a new learning file and returns it. The name comes from the
// title; a taken name gets -2, -3 and so on, and an existing file is never
// overwritten.
func AddLearning(root string, n NewLearning, now time.Time) (*Learning, error) {
	if err := n.Validate(); err != nil {
		return nil, err
	}
	if n.Date == "" {
		n.Date = now.Format("2006-01-02")
	}
	if n.Kind != "" {
		n.Kind = learnKinds[strings.ToLower(n.Kind)]
	}
	text, err := RenderLearning(n)
	if err != nil {
		return nil, err
	}
	r, err := writableRoot(root)
	if err != nil {
		return nil, err
	}
	defer r.Close()
	if err := r.MkdirAll(LearningsDir, 0o755); err != nil {
		return nil, weaveDirErr(root, LearningsDir, err)
	}
	base := LearnSlug(n.Title)
	for i := 1; i < 100; i++ {
		name := base
		if i > 1 {
			name = fmt.Sprintf("%s-%d", base, i)
		}
		f, err := r.OpenFile(LearningsDir+"/"+name+".md", os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
		if errors.Is(err, fs.ErrExist) {
			continue
		}
		if err != nil {
			return nil, err
		}
		_, werr := f.Write(text)
		cerr := f.Close()
		if werr != nil {
			return nil, werr
		}
		if cerr != nil {
			return nil, cerr
		}
		return ParseLearning(name, text), nil
	}
	return nil, fmt.Errorf("too many learnings named %s", base)
}

var reLearnName = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]*$`)

func learnName(name string) (string, error) {
	name = strings.TrimSuffix(strings.TrimPrefix(strings.ReplaceAll(name, `\`, "/"), LearningsDir+"/"), ".md")
	if !reLearnName.MatchString(name) || strings.Contains(name, "..") {
		return "", fmt.Errorf("no learning named %q", name)
	}
	return name, nil
}

func openLearningsDir(root string) (*os.Root, *os.Root, error) {
	r, err := openRoot(root)
	if err != nil {
		return nil, nil, err
	}
	dir, err := r.OpenRoot(LearningsDir)
	if err != nil {
		r.Close()
		return nil, nil, err
	}
	return r, dir, nil
}

// AcceptLearning turns a draft into an active learning by dropping its
// `status: draft` line. It returns false when the learning was not a draft.
func AcceptLearning(root, name string) (bool, error) {
	name, err := learnName(name)
	if err != nil {
		return false, err
	}
	r, dir, err := openLearningsDir(root)
	if err != nil {
		return false, err
	}
	defer r.Close()
	defer dir.Close()
	raw, err := readFileAt(dir, name+".md", 64<<10)
	if err != nil {
		return false, fmt.Errorf("no learning named %q", name)
	}
	text := strings.ReplaceAll(string(raw), "\r\n", "\n")
	if !strings.HasPrefix(text, "---\n") {
		return false, nil
	}
	end := strings.Index(text[4:], "\n---")
	if end < 0 {
		return false, nil
	}
	lines := strings.Split(text[4:4+end], "\n")
	kept := lines[:0]
	found := false
	for _, line := range lines {
		k, v, ok := strings.Cut(line, ":")
		if ok && strings.TrimSpace(k) == "status" && strings.EqualFold(strings.Trim(strings.TrimSpace(v), `"'`), "draft") {
			found = true
			continue
		}
		kept = append(kept, line)
	}
	if !found {
		return false, nil
	}
	out := "---\n" + strings.Join(kept, "\n") + text[4+end:]
	return true, replaceFileAt(dir, name+".md", out)
}

// RemoveLearning deletes one learning file.
func RemoveLearning(root, name string) error {
	name, err := learnName(name)
	if err != nil {
		return err
	}
	r, dir, err := openLearningsDir(root)
	if err != nil {
		return fmt.Errorf("no learning named %q", name)
	}
	defer r.Close()
	defer dir.Close()
	if fi, err := dir.Lstat(name + ".md"); err != nil || !fi.Mode().IsRegular() {
		return fmt.Errorf("no learning named %q", name)
	}
	return dir.Remove(name + ".md")
}
