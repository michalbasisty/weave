package verify

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/michalbasisty/weave/internal/weave"
)

// learnRepo is a tiny app with a learning that forbids pages from calling the
// order route directly and warns on axios in pages, committed as the base.
func learnRepo(t *testing.T) (string, func(args ...string)) {
	t.Helper()
	root, git := gitRepo(t)
	writeRepoFile(t, root, "server/orders.ts", "router.get('/api/orders/:id', h)\nrouter.get('/api/orders', h)\n")
	writeRepoFile(t, root, "web/api/orders.ts", "export const one = (id) => axios.get(`/api/orders/${id}`)\n")
	writeRepoFile(t, root, "web/pages/Old.tsx", "// known debt\nexport const x = (id) => axios.get(`/api/orders/${id}`)\n")
	writeRepoFile(t, root, "web/pages/Cart.tsx", "export default function Cart() { return null }\n")
	writeRepoFile(t, root, ".gitignore", ".weave/*\n!.weave/learnings/\n")
	writeRepoFile(t, root, ".weave/learnings/one-order.md", `---
title: Pages get one order through web/api/orders.ts
forbid-call: GET /api/orders/:id
from: web/pages/**
---
The raw route skips the auth header.
`)
	writeRepoFile(t, root, ".weave/learnings/no-axios.md", `---
title: Pages use the http wrapper, not axios
forbid-text: "axios\\."
in: web/pages/**
severity: warn
---
`)
	writeRepoFile(t, root, ".weave/learnings/orders-kept.md", `---
title: Orders are never deleted
kind: ruled-out
about: GET /api/orders
---
`)
	git("init", "-q")
	git("add", "-A")
	git("commit", "-qm", "base")
	return root, git
}

func checkNow(t *testing.T, root string) Result {
	t.Helper()
	g, err := weave.Reindex(root)
	if err != nil {
		t.Fatal(err)
	}
	return Run(g, root, "", false, nil)
}

// A new call to a forbidden route fails with the learning, the caller's line
// and the file to read; a call that was already there is known debt.
func TestLearningRuleFailsANewCallOnly(t *testing.T) {
	root, _ := learnRepo(t)
	writeRepoFile(t, root, "web/pages/Cart.tsx", "export default function Cart() { return null }\nexport const o = (id) => axios.get(`/api/orders/${id}`)\n")
	writeRepoFile(t, root, "web/pages/Old.tsx", "// known debt, still here\nexport const x = (id) => axios.get(`/api/orders/${id}`)\n")
	res := checkNow(t, root)
	var hits []string
	for _, e := range res.Errors {
		if strings.Contains(e, "Pages get one order") {
			hits = append(hits, e)
		}
	}
	if len(hits) != 1 || !strings.Contains(hits[0], "/api/orders/:id at web/pages/Cart.tsx:2") ||
		!strings.Contains(hits[0], ".weave/learnings/one-order.md") {
		t.Fatalf("errors = %v", res.Errors)
	}
	if strings.Contains(strings.Join(res.Errors, "\n"), "Old.tsx") {
		t.Fatalf("a call that was already there failed the gate: %v", res.Errors)
	}
	if res.Code() != 1 {
		t.Fatalf("code = %d", res.Code())
	}
	var f *Finding
	for i := range res.Findings {
		if res.Findings[i].Rule == RuleLearningBroken && res.Findings[i].Severity == SeverityError {
			f = &res.Findings[i]
		}
	}
	if f == nil || f.File != "web/pages/Cart.tsx" || f.Line != 2 || f.Learning != ".weave/learnings/one-order.md" || !strings.HasSuffix(f.Endpoint, "/api/orders/:id") {
		t.Fatalf("finding = %+v", f)
	}
}

// forbid-text judges added lines only, and a warn rule warns instead of failing.
func TestLearningTextRuleWarnsOnAddedLines(t *testing.T) {
	root, _ := learnRepo(t)
	writeRepoFile(t, root, "web/pages/Old.tsx", "// known debt, edited\nexport const x = (id) => axios.get(`/api/orders/${id}`)\n")
	res := checkNow(t, root)
	if strings.Contains(strings.Join(res.Warnings, "\n"), "http wrapper") {
		t.Fatalf("an unchanged line was judged: %v", res.Warnings)
	}
	writeRepoFile(t, root, "web/pages/Cart.tsx", "export default function Cart() { return null }\nconst a = axios.create()\n")
	res = checkNow(t, root)
	found := false
	for _, w := range res.Warnings {
		if strings.Contains(w, "Pages use the http wrapper") && strings.Contains(w, "web/pages/Cart.tsx:2") {
			found = true
		}
	}
	if !found {
		t.Fatalf("warnings = %v", res.Warnings)
	}
	for _, e := range res.Errors {
		if strings.Contains(e, "http wrapper") {
			t.Fatalf("a warn rule failed the gate: %v", res.Errors)
		}
	}
}

// An untracked file is all new: every line of it is judged.
func TestLearningTextRuleReadsUntrackedFiles(t *testing.T) {
	root, _ := learnRepo(t)
	writeRepoFile(t, root, "web/pages/New.tsx", "export const a = 1\nexport const b = axios.get('/x')\n")
	res := checkNow(t, root)
	if !strings.Contains(strings.Join(res.Warnings, "\n"), "web/pages/New.tsx:2") {
		t.Fatalf("warnings = %v", res.Warnings)
	}
}

// Against a ref, the rule reads the committed range.
func TestLearningRuleAgainstARef(t *testing.T) {
	root, git := learnRepo(t)
	git("checkout", "-qb", "feature")
	writeRepoFile(t, root, "web/pages/Cart.tsx", "export const o = (id) => axios.get(`/api/orders/${id}`)\n")
	git("commit", "-qam", "raw call")
	g, err := weave.Reindex(root)
	if err != nil {
		t.Fatal(err)
	}
	res := Run(g, root, "master", false, nil)
	if res.Code() == 2 {
		res = Run(g, root, "main", false, nil)
	}
	if !strings.Contains(strings.Join(res.Errors, "\n"), "/api/orders/:id at web/pages/Cart.tsx:1") {
		t.Fatalf("errors = %v operational = %v", res.Errors, res.Operational)
	}
	if !strings.Contains(strings.Join(res.Warnings, "\n"), "web/pages/Cart.tsx:1") {
		t.Fatalf("warnings = %v", res.Warnings)
	}
}

// A learning without a rule is listed when the change reaches what it is about,
// in the text, the comment and the JSON.
func TestLearningsTheChangeReachesAreListed(t *testing.T) {
	root, _ := learnRepo(t)
	writeRepoFile(t, root, "server/orders.ts", "router.get('/api/orders/:id', h)\nrouter.get('/api/orders', h2)\n")
	res := checkNow(t, root)
	if !strings.Contains(res.Text(), "  learn Orders are never deleted (.weave/learnings/orders-kept.md)") {
		t.Fatalf("text:\n%s", res.Text())
	}
	if !strings.Contains(res.Markdown(), "**Team learnings this change touches**") {
		t.Fatalf("markdown:\n%s", res.Markdown())
	}
	raw, err := res.JSON()
	if err != nil {
		t.Fatal(err)
	}
	var doc struct {
		Learnings []LearningNote `json:"learnings"`
	}
	if err := json.Unmarshal(raw, &doc); err != nil {
		t.Fatal(err)
	}
	kinds := map[string]bool{}
	for _, l := range doc.Learnings {
		kinds[l.Kind] = true
	}
	if !kinds["ruled-out"] {
		t.Fatalf("json learnings = %+v", doc.Learnings)
	}
}

// A learning whose rule cannot be read is reported, never silently dropped.
func TestBrokenLearningIsAWarning(t *testing.T) {
	root, _ := learnRepo(t)
	writeRepoFile(t, root, ".weave/learnings/bad.md", "---\ntitle: bad\nforbid-text: \"(\"\n---\n")
	writeRepoFile(t, root, "web/pages/Cart.tsx", "export default function Cart() { return 1 }\n")
	res := checkNow(t, root)
	if !strings.Contains(strings.Join(res.Warnings, "\n"), "learning .weave/learnings/bad.md cannot be read: forbid-text") {
		t.Fatalf("warnings = %v", res.Warnings)
	}
}

// A draft (an unreviewed seed) is never enforced.
func TestDraftLearningIsNotEnforced(t *testing.T) {
	root, _ := learnRepo(t)
	writeRepoFile(t, root, ".weave/learnings/one-order.md", `---
title: Pages get one order through web/api/orders.ts
forbid-call: GET /api/orders/:id
status: draft
---
`)
	writeRepoFile(t, root, "web/pages/Cart.tsx", "export const o = (id) => axios.get(`/api/orders/${id}`)\n")
	res := checkNow(t, root)
	if strings.Contains(strings.Join(res.Errors, "\n"), "Pages get one order") {
		t.Fatalf("a draft failed the gate: %v", res.Errors)
	}
}
