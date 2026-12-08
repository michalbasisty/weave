package main

import "testing"

// Learnings are committed, so the cache is ignored and the learnings are not. A
// plain `.weave/` line ignores the directory itself, which no later rule undoes.
func TestGitignoreWeaveKeepsLearnings(t *testing.T) {
	cases := []struct{ in, want string }{
		{".weave/\nnode_modules/\n", ".weave/*\n!.weave/learnings/\nnode_modules/\n"},
		{"dist\n/.weave\n", "dist\n.weave/*\n!.weave/learnings/\n"},
		{".weave/*\n", ".weave/*\n!.weave/learnings/\n"},
		{"dist\n", "dist\n.weave/*\n!.weave/learnings/\n"},
		{".weave/*\n!.weave/learnings/\n", ".weave/*\n!.weave/learnings/\n"},
	}
	for _, c := range cases {
		got, _ := gitignoreWeave(c.in)
		if got != c.want {
			t.Errorf("%q → %q, want %q", c.in, got, c.want)
		}
	}
	if _, change := gitignoreWeave(".weave/*\n!.weave/learnings/\n"); change != "" {
		t.Errorf("an up-to-date file changed: %s", change)
	}
}

// `weave demo` and `weave live` are commands, and `--live` is a flag: the README
// opens with `weave demo --live`.
func TestDemoAndLiveParse(t *testing.T) {
	for _, argv := range [][]string{{"demo", "--live"}, {"live", "--no-open"}, {"learn", "add", "x", "--about", "a", "--forbid-call", "GET /a", "--warn"}} {
		c, _, err := parseArgs(argv)
		if err != nil || !knownCommand(c) {
			t.Errorf("%v: %q %v", argv, c, err)
		}
	}
}
