package main

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// Every flag the commands read, and every command main dispatches, must be known
// to parseArgs, or the strict parser rejects it before the command runs.
func TestEveryReadFlagAndCommandIsRegistered(t *testing.T) {
	files, _ := filepath.Glob("*.go")
	reFlag := regexp.MustCompile(`\b(hasFlag|arg|intArg|numberArg)\("([a-z][a-z-]*)"`)
	reCase := regexp.MustCompile(`(?m)^\tcase ((?:"[a-z-]+"(?:, )?)+):`)
	reName := regexp.MustCompile(`"([a-z][a-z-]*)"`)
	for _, f := range files {
		if strings.HasSuffix(f, "_test.go") {
			continue
		}
		raw, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		src := string(raw)
		for _, m := range reFlag.FindAllStringSubmatch(src, -1) {
			flag := "--" + m[2]
			if !boolFlags[flag] && !valueFlags[flag] {
				t.Errorf("%s reads %s, which parseArgs rejects as unknown", f, flag)
			}
		}
		if f != "main.go" {
			continue
		}
		for _, m := range reCase.FindAllStringSubmatch(src, -1) {
			for _, n := range reName.FindAllStringSubmatch(m[1], -1) {
				if !knownCommand(n[1]) {
					t.Errorf("main dispatches %q, which parseArgs rejects as unknown", n[1])
				}
			}
		}
	}
}
