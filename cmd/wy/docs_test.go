package main

import (
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"

	"github.com/mraj602/watchyard/internal/config"
)

// The commands the documents tell people to type must exist: command, subcommand and flags.

// docFiles are the documents users and agents follow. The specs are not among them: they also
// describe what is planned or retired.
var docFiles = []string{
	"../../README.md", "../../ARCHITECTURE.md", "../../deploy/README.md",
	"../../docs/*.md", "../../docs/guide/*.md", "../../plugin/watchyard/README.md",
	"../../plugin/watchyard/skills/*/SKILL.md",
}

// docSubcommands lists the subcommands of the commands that have them.
var docSubcommands = map[string]string{
	"account":     "list add login label share remove mode drain next",
	"agent":       "enable disable status run",
	"agy":         "run account rc",
	"bench":       "run",
	"board":       "connect disconnect",
	"config":      "get set",
	"desktop":     "info token owner-link hub",
	"direct-push": "on off test status",
	"grok":        "run status usage list forget adopt account drain",
	"hub":         "serve pair owner-link token backup refold prune retention pull export import unfreeze machine keys",
	"job":         "record verdict list measure facts",
	"keys":        "init status certify revoke passwd recover trust-owner show-owner device pin-ssh",
	"machine":     "show rename add list remove repoint probe authorize-pull",
	"outbox":      "append stat drain",
	"peers":       "list send off on trust enable disable status audit matrix allow deny same-account max-turns pause resume tag tags",
	"phone":       "pair",
	"term":        "setup titles warp off status focus",
}

var (
	codeSpan = regexp.MustCompile("`([^`]+)`")
	wyCall   = regexp.MustCompile(`(?:^\s*(?:\$ )?|[;|&(]\s*)wy +([^#;|&]*)`)
	docFlag  = regexp.MustCompile(`^\[?(--[a-z0-9][a-z0-9-]*)`)
	plain    = regexp.MustCompile(`^[a-z][a-z-]*$`)
)

// docCommands returns the arguments of every `wy` call in the code blocks and code spans.
func docCommands(t *testing.T) map[string][]string {
	out := map[string][]string{} // where -> words
	for _, pattern := range docFiles {
		paths, err := filepath.Glob(pattern)
		if err != nil || len(paths) == 0 {
			t.Fatalf("no document matches %s", pattern)
		}
		for _, path := range paths {
			b, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			fence, mermaid := false, false
			for n, line := range strings.Split(string(b), "\n") {
				if s := strings.TrimSpace(line); strings.HasPrefix(s, "```") {
					fence, mermaid = !fence, !fence && s == "```mermaid"
					continue
				}
				var code []string
				switch {
				case mermaid:
				case fence:
					code = []string{line}
				default:
					for _, m := range codeSpan.FindAllStringSubmatch(line, -1) {
						code = append(code, m[1])
					}
				}
				for i, c := range code {
					for j, m := range wyCall.FindAllStringSubmatch(c, -1) {
						where := path + ":" + strconv.Itoa(n+1) + "." + strconv.Itoa(i) + "." + strconv.Itoa(j)
						out[where] = strings.Fields(m[1])
					}
				}
			}
		}
	}
	return out
}

// sourceText is the Go source a flag or subcommand must appear in.
func sourceText(t *testing.T) string {
	var all strings.Builder
	for _, root := range []string{".", "../../internal"} {
		err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
			if err != nil || d.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
				return err
			}
			b, err := os.ReadFile(path)
			all.Write(b)
			return err
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	return all.String()
}

func TestDocumentedCommandsExist(t *testing.T) {
	cmds := commands()
	src := sourceText(t)
	calls := docCommands(t)
	if len(calls) < 200 {
		t.Fatalf("only %d calls found: the extraction is broken", len(calls))
	}
	for where, words := range calls {
		if len(words) == 0 || !plain.MatchString(words[0]) {
			continue // "wy …" in running text or a diagram
		}
		name := words[0]
		if _, ok := cmds[name]; !ok {
			// A sentence in a code block ("wy sees ...") is not a command.
			if !strings.Contains(where, "TESTING") && name != "into" && name != "on" && name != "sees" && name != "is" {
				t.Errorf("%s: no command wy %s", where, name)
			}
			continue
		}
		if subs, ok := docSubcommands[name]; ok && len(words) > 1 && plain.MatchString(words[1]) {
			if !strings.Contains(" "+subs+" ", " "+words[1]+" ") {
				t.Errorf("%s: no command wy %s %s", where, name, words[1])
			}
		}
		if name == "ssh" {
			continue // the rest are ssh's own arguments
		}
		for _, w := range words[1:] {
			if w == "--" {
				break // the rest belongs to the program wy starts
			}
			m := docFlag.FindStringSubmatch(w)
			if m == nil || m[1] == "--help" {
				continue
			}
			if !strings.Contains(src, `"`+m[1][2:]+`"`) && !strings.Contains(src, m[1]) {
				t.Errorf("%s: wy %s has no flag %s", where, name, m[1])
			}
		}
	}
}

// The subcommand table must not keep what the code no longer has.
func TestDocSubcommandTable(t *testing.T) {
	cmds, src := commands(), sourceText(t)
	for name, subs := range docSubcommands {
		if _, ok := cmds[name]; !ok {
			t.Errorf("no command wy %s", name)
		}
		for _, s := range strings.Fields(subs) {
			if !strings.Contains(src, `"`+s+`"`) {
				t.Errorf("wy %s %s: %q is not in the source", name, s, s)
			}
		}
	}
}

// Every `wy config get|set <key>` in the documents names a key the code knows.
func TestDocumentedConfigKeysExist(t *testing.T) {
	f, err := config.Load(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	for where, w := range docCommands(t) {
		if len(w) < 3 || w[0] != "config" || (w[1] != "get" && w[1] != "set") {
			continue
		}
		key := strings.Trim(w[2], `'"`)
		if strings.ContainsAny(key, "<…") {
			continue
		}
		// "1" suits no key type exactly; only "unknown key" matters here.
		if err := f.Set(key, []string{"1"}); err != nil && strings.Contains(err.Error(), "unknown key") {
			t.Errorf("%s: %v", where, err)
		}
	}
}
