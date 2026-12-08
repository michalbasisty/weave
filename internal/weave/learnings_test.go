package weave

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestParseLearningReadsFrontMatter(t *testing.T) {
	l := ParseLearning("bff", []byte(`---
title: Orders go through the BFF
about: [endpoint GET /v1/orders, apps/web/**, table Order]
forbid-call: GET /v1/orders
from: apps/web/**
source: "PR #12"
date: 2026-12-08
---
The legacy route skips auth.
`))
	if l.Problem != "" || l.Title != "Orders go through the BFF" || l.Kind != LearnRule || l.Why != "The legacy route skips auth." {
		t.Fatalf("%+v", l)
	}
	if l.Date != "2026-12-08" || l.Source != "PR #12" || l.Path != ".weave/learnings/bff.md" {
		t.Fatalf("%+v", l)
	}
	if l.Rule == nil || l.Rule.ForbidCall != "GET /v1/orders" || l.Rule.Severity != "error" || !l.Rule.FromMatches("apps/web/a.ts") || l.Rule.FromMatches("server/a.ts") {
		t.Fatalf("rule %+v", l.Rule)
	}
	if len(l.targets) != 4 || l.targets[0].kind != KindEndpoint || l.targets[1].kind != KindFile || l.targets[2].kind != KindTable {
		t.Fatalf("targets %+v", l.targets)
	}
}

func TestParseLearningWithoutFrontMatterUsesTheHeading(t *testing.T) {
	l := ParseLearning("x", []byte("# Keep retries at 4\n\nMore made the queue melt.\n"))
	if l.Title != "Keep retries at 4" || l.Why != "More made the queue melt." || l.Kind != LearnNote || l.Problem != "" {
		t.Fatalf("%+v", l)
	}
}

func TestParseLearningReportsProblems(t *testing.T) {
	for name, text := range map[string]string{
		"regex":    "---\ntitle: a\nforbid-text: \"(\"\n---\n",
		"severity": "---\ntitle: a\nforbid-text: x\nseverity: loud\n---\n",
		"kind":     "---\ntitle: a\nkind: vibe\nabout: x/y\n---\n",
		"call":     "---\ntitle: a\nforbid-call: orders\n---\n",
		"open":     "---\ntitle: a\n",
		"yaml":     "---\ntitle: [a\n---\n",
	} {
		if l := ParseLearning(name, []byte(text)); l.Problem == "" {
			t.Errorf("%s: no problem reported: %+v", name, l)
		}
	}
}

func TestEndpointMatch(t *testing.T) {
	cases := []struct {
		pat, name string
		want      bool
	}{
		{"GET /v1/orders", "GET /v1/orders", true},
		{"GET /v1/orders", "POST /v1/orders", false},
		{"* /v1/orders", "POST /v1/orders", true},
		{"/v1/orders", "DELETE /v1/orders/", true},
		{"GET /orders/{id}", "GET /orders/:orderId", true},
		{"GET /orders/:id", "GET /orders/[id]", true},
		{"GET /orders/:id", "GET /orders/history", false},
		{"GET /orders/*", "GET /orders/history", true},
		{"* /internal/**", "PUT /internal/a/b/c", true},
		{"GET /orders", "GET /api/v1/orders", true}, // the mount prefix is not the reader's concern
		{"GET /orders", "GET /orders/export", false},
		{"GET /:id", "GET /api/users/:id", false}, // a tail with no literal matches nothing
		{"** /orders", "GET /api/orders", false},
		{"orders", "GET /orders", false},
	}
	for _, c := range cases {
		if got := EndpointMatch(c.pat, c.name); got != c.want {
			t.Errorf("EndpointMatch(%q, %q) = %v, want %v", c.pat, c.name, got, c.want)
		}
	}
}

func TestGlob(t *testing.T) {
	cases := []struct {
		pat, file string
		want      bool
	}{
		{"apps/web/**", "apps/web/src/a.ts", true},
		{"apps/web/**", "apps/webby/a.ts", false},
		{"apps/web", "apps/web/src/a.ts", true},
		{"apps/web", "apps/web", true},
		{"apps/web", "apps/webby/a.ts", false},
		{"**/*.test.ts", "a/b/c.test.ts", true},
		{"**/*.test.ts", "c.test.ts", true},
		{"src/*.ts", "src/a/b.ts", false},
		{"src/?.ts", "src/a.ts", true},
		{"./src/a.ts", "src/a.ts", true},
	}
	for _, c := range cases {
		if got := Glob(c.pat, c.file); got != c.want {
			t.Errorf("Glob(%q, %q) = %v, want %v", c.pat, c.file, got, c.want)
		}
	}
}

func TestLearningsForPicksWhatTheScopeReaches(t *testing.T) {
	mk := func(name, text string) *Learning { return ParseLearning(name, []byte(text)) }
	all := []*Learning{
		mk("route", "---\ntitle: route\nkind: decision\nabout: GET /api/orders\ndate: 2026-01-01\n---\n"),
		mk("rule", "---\ntitle: rule\nforbid-call: GET /api/orders\n---\n"),
		mk("table", "---\ntitle: table\nabout: table Order\n---\n"),
		mk("page", "---\ntitle: page\nabout: page /cart/*\n---\n"),
		mk("module", "---\ntitle: module\nabout: billing\n---\n"),
		mk("draft", "---\ntitle: draft\nabout: GET /api/orders\nstatus: draft\n---\n"),
		mk("broken", "---\ntitle: broken\nabout: GET /api/orders\nkind: vibe\n---\n"),
		mk("file", "---\ntitle: file\nabout: web/src/**\n---\n"),
		mk("nothing", "# nothing\n"),
	}
	names := func(ls []*Learning) string {
		var out []string
		for _, l := range ls {
			out = append(out, l.Name)
		}
		return strings.Join(out, ",")
	}
	got := names(LearningsFor(all, LearnScope{Endpoints: []string{"GET /api/orders"}, Tables: []string{"order"}, Pages: []string{"/cart/:id"}}, 0))
	if got != "rule,route,table,page" {
		t.Fatalf("got %s", got)
	}
	if got := names(LearningsFor(all, LearnScope{Modules: []string{"Billing"}, Files: []string{"web/src/a.ts"}}, 1)); got != "module" {
		t.Fatalf("got %s", got)
	}
	if got := names(LearningsFor(all, LearnScope{Files: []string{"server/a.ts"}}, 0)); got != "" {
		t.Fatalf("got %s", got)
	}
}

func TestAddAcceptRemoveLearning(t *testing.T) {
	root := t.TempDir()
	now := time.Date(2026, 12, 8, 0, 0, 0, 0, time.UTC)
	if _, err := AddLearning(root, NewLearning{Title: "no about"}, now); err == nil {
		t.Fatal("a learning about nothing was written")
	}
	if _, err := AddLearning(root, NewLearning{Title: "bad", About: []string{"x"}, ForbidText: "("}, now); err == nil {
		t.Fatal("a bad pattern was written")
	}
	n := NewLearning{Title: "Orders: go through the BFF!", About: []string{"GET /v1/orders", "apps/web/**"}, ForbidCall: "GET /v1/orders",
		From: []string{"apps/web/**"}, Why: "Auth.", Warn: true, Draft: true, Kind: "Tried"}
	a, err := AddLearning(root, n, now)
	if err != nil {
		t.Fatal(err)
	}
	b, err := AddLearning(root, n, now)
	if err != nil {
		t.Fatal(err)
	}
	if a.Name != "orders-go-through-the-bff" || b.Name != "orders-go-through-the-bff-2" {
		t.Fatalf("names %s %s", a.Name, b.Name)
	}
	all, err := ReadLearnings(root)
	if err != nil || len(all) != 2 {
		t.Fatalf("read %d %v", len(all), err)
	}
	l := all[0]
	if !l.Draft || l.Kind != LearnRuledOut || l.Rule == nil || l.Rule.Severity != "warning" || l.Date != "2026-12-08" || l.Why != "Auth." || l.Problem != "" {
		t.Fatalf("%+v %+v", l, l.Rule)
	}
	if ok, err := AcceptLearning(root, a.Name); !ok || err != nil {
		t.Fatalf("accept %v %v", ok, err)
	}
	if ok, _ := AcceptLearning(root, a.Name); ok {
		t.Fatal("accepted twice")
	}
	all, _ = ReadLearnings(root)
	if all[0].Draft || all[0].Title != "Orders: go through the BFF!" || all[0].Rule == nil {
		t.Fatalf("after accept %+v", all[0])
	}
	if err := RemoveLearning(root, b.Path); err != nil {
		t.Fatal(err)
	}
	for _, bad := range []string{"../graph", "a/b", "", ".."} {
		if err := RemoveLearning(root, bad); err == nil {
			t.Errorf("removed %q", bad)
		}
	}
	all, _ = ReadLearnings(root)
	if len(all) != 1 {
		t.Fatalf("left %d", len(all))
	}
}

func TestReadLearningsWithoutDirectory(t *testing.T) {
	all, err := ReadLearnings(t.TempDir())
	if err != nil || len(all) != 0 {
		t.Fatalf("%v %v", all, err)
	}
	all, err = ReadLearnings(filepath.Join(t.TempDir(), "missing"))
	if err != nil || len(all) != 0 {
		t.Fatalf("%v %v", all, err)
	}
}

func TestReadLearningsRefusesALinkOut(t *testing.T) {
	root := t.TempDir()
	outside := t.TempDir()
	if err := os.WriteFile(filepath.Join(outside, "secret.md"), []byte("# secret\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(root, ".weave"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(root, ".weave", "learnings")); err != nil {
		t.Skip("no symlinks here")
	}
	all, err := ReadLearnings(root)
	if err == nil && len(all) > 0 {
		t.Fatalf("read through a link out of the repo: %+v", all)
	}
}

func TestLearnSlug(t *testing.T) {
	if s := LearnSlug("Keep retries at 4 — the queue melts at 5, and we tried 8 in March and it was worse"); len(s) > 48 || strings.HasSuffix(s, "-") {
		t.Fatalf("%q", s)
	}
	if s := LearnSlug("!!!"); s != "learning" {
		t.Fatalf("%q", s)
	}
}

// The context pack names a learning about what the file declares, in one line,
// and leaves out learnings about what it does not touch.
func TestContextShowsLearningsAboutTheFile(t *testing.T) {
	root := t.TempDir()
	write := func(rel, text string) {
		p := filepath.Join(root, rel)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("server/tags.ts", "router.get('/tags', h)\n")
	write("server/users.ts", "router.get('/users', h)\n")
	write(".weave/learnings/tags.md", "---\ntitle: Tags are cached for a minute\nkind: decision\nabout: GET /tags\n---\n")
	g := BuildGraph(root)
	out := Context(g, []string{"server/tags.ts"}, 350, "")
	if !strings.Contains(out, "learned   Tags are cached for a minute [decision] .weave/learnings/tags.md") {
		t.Fatalf("context:\n%s", out)
	}
	if out := Context(g, []string{"server/users.ts"}, 350, ""); strings.Contains(out, "learned") {
		t.Fatalf("a learning about another route:\n%s", out)
	}
	if out := Impact(g, []string{"server/tags.ts"}); !strings.Contains(out, "learned   1 team learning(s)") {
		t.Fatalf("impact:\n%s", out)
	}
}

func TestSeedLearningsFromGitAndPRs(t *testing.T) {
	root := t.TempDir()
	g := &Graph{Root: root, Nodes: []*GNode{
		{ID: "file:src/a.ts", Kind: KindFile, Name: "src/a.ts"},
		{ID: "file:src/b.ts", Kind: KindFile, Name: "src/b.ts"},
	}}
	log := "\x1eabc1234\x1f2026-11-01\x1fRevert \"Cache orders\"\x1fThis reverts commit 123.\n\nStale totals on the invoice page.\x1f\nsrc/a.ts\n" +
		"\x1edef5678\x1f2026-11-02\x1fFix retries\x1fRetries back off now. Do not retry a 4xx: the\nprovider bans the key.\x1f\nsrc/b.ts\npackage-lock.json\n" +
		"\x1e0000001\x1f2026-11-03\x1fRename things\x1fthe log never called it\x1f\nsrc/a.ts\n" +
		"\x1e0000002\x1f2026-11-04\x1fDo not touch gone files\x1f\x1f\nsrc/gone.ts\n"
	git := func(args ...string) (string, error) {
		if args[0] == "log" {
			return log, nil
		}
		return "git@github.com:acme/shop.git\n", nil
	}
	gh := func(args ...string) ([]byte, error) {
		switch {
		case strings.HasPrefix(args[1], "repos/acme/shop/pulls?"):
			return []byte(`[{"number":7,"merged_at":"x"},{"number":8,"merged_at":null},{"number":9,"merged_at":"y"}]`), nil
		case strings.Contains(args[1], "/pulls/7/comments"):
			return []byte(`[{"body":"Please use the http wrapper instead of axios here. It adds auth.","path":"src/a.ts","user":{"login":"ana","type":"User"},"created_at":"2026-10-01T00:00:00Z","html_url":"https://x/1"},
				{"body":"nit: spacing","path":"src/a.ts","user":{"login":"ana","type":"User"}},
				{"body":"Never log the token.","path":"src/a.ts","user":{"login":"bot","type":"Bot"}}]`), nil
		case strings.Contains(args[1], "/pulls/9/comments"):
			return []byte(`[{"body":"please use the HTTP wrapper instead of axios here!","path":"src/b.ts","user":{"login":"ben","type":"User"},"created_at":"2026-10-02T00:00:00Z"}]`), nil
		}
		return nil, errors.New("unexpected " + strings.Join(args, " "))
	}
	res, err := SeedLearnings(root, g, SeedOptions{Commits: 50, PRs: 5, Git: git, Gh: gh, Now: time.Date(2026, 12, 8, 0, 0, 0, 0, time.UTC)})
	if err != nil || len(res.Problems) > 0 {
		t.Fatalf("%v %v", err, res.Problems)
	}
	got := map[string]*Learning{}
	for _, l := range res.Added {
		got[l.Title] = l
		if !l.Draft {
			t.Errorf("%q is not a draft", l.Title)
		}
	}
	if len(res.Added) != 3 {
		t.Fatalf("added %d: %v", len(res.Added), got)
	}
	if res.Added[0].Title != "Please use the http wrapper instead of axios here." || !strings.Contains(res.Added[0].Source, "raised on 2 PRs") ||
		strings.Join(res.Added[0].About, ",") != "src/a.ts,src/b.ts" {
		t.Fatalf("the comment raised twice is first: %+v", res.Added[0])
	}
	if l := got["Tried and reverted: Cache orders"]; l == nil || l.Kind != LearnRuledOut || l.Why != "Stale totals on the invoice page." || strings.Join(l.About, ",") != "src/a.ts" {
		t.Fatalf("revert: %+v", l)
	}
	if l := got["Do not retry a 4xx: the provider bans the key."]; l == nil || strings.Join(l.About, ",") != "src/b.ts" || !strings.HasPrefix(l.Source, "commit def5678") {
		t.Fatalf("commit rule (wrapped line joined, lock file dropped): %+v", got)
	}
	// A second run finds the same things and writes nothing new.
	again, err := SeedLearnings(root, g, SeedOptions{Commits: 50, PRs: 5, Git: git, Gh: gh})
	if err != nil || len(again.Added) != 0 {
		t.Fatalf("second run added %d (%v)", len(again.Added), err)
	}
}

func TestRepoFromRemote(t *testing.T) {
	for in, want := range map[string]string{
		"git@github.com:acme/shop.git":      "acme/shop",
		"https://github.com/acme/shop":      "acme/shop",
		"https://github.com/acme/shop.git/": "acme/shop",
		"https://gitlab.com/acme/shop":      "",
	} {
		if got := RepoFromRemote(in); got != want {
			t.Errorf("%s: %q", in, got)
		}
	}
}
