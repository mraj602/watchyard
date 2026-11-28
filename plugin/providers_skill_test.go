package plugin

import (
	"io/fs"
	"strings"
	"testing"
)

// The providers skill: its front matter and the rules it must state.
func TestProvidersSkill(t *testing.T) {
	b, err := fs.ReadFile(FS(), "skills/providers/SKILL.md")
	if err != nil {
		t.Fatal(err)
	}
	s := string(b)
	flat := strings.Join(strings.Fields(s), " ")
	head, _, ok := strings.Cut(strings.TrimPrefix(s, "---\n"), "\n---\n")
	if !ok || !strings.HasPrefix(s, "---\n") {
		t.Fatal("no front matter")
	}
	if !strings.Contains(head+"\n", "name: providers\n") {
		t.Errorf("front matter lacks name: providers")
	}

	var allowedLine string
	var foundAllowed bool
	for _, line := range strings.Split(head, "\n") {
		if strings.HasPrefix(line, "allowed-tools:") {
			allowedLine = strings.TrimSpace(strings.TrimPrefix(line, "allowed-tools:"))
			foundAllowed = true
			break
		}
	}
	if !foundAllowed {
		t.Fatal("allowed-tools line missing")
	}

	entries := strings.Split(allowedLine, ",")
	if len(entries) == 0 {
		t.Fatal("no allowed tools")
	}
	for _, entry := range entries {
		entry = strings.TrimSpace(entry)
		if !strings.HasPrefix(entry, "Bash(wy ") {
			t.Errorf("allowed tool %q does not start with Bash(wy )", entry)
		}
	}

	for _, bad := range []string{"--yes", "rm", "cat", "curl", "env", "oauth_creds.json", "auth.json", ".credentials.json"} {
		if strings.Contains(allowedLine, bad) {
			t.Errorf("allowed-tools must not contain %q", bad)
		}
	}

	for _, cred := range []string{"oauth_creds.json", "auth.json", ".credentials.json"} {
		for _, line := range strings.Split(s, "\n") {
			if strings.Contains(line, cred) {
				if !strings.Contains(line, "never") && !strings.Contains(line, "Never") && !strings.Contains(line, "not") {
					t.Errorf("line mentions %s without forbidding it: %q", cred, line)
				}
			}
		}
	}

	for _, rule := range []string{
		"get around a usage limit",
		"wy job verdict",
		"both the test verdict and the reviewer verdict are pass",
		"Never read credential files",
		"If `wy` is not on PATH, say so and stop",
		"Report measured numbers with their sample size",
	} {
		if !strings.Contains(flat, rule) {
			t.Errorf("skill lacks the rule %q", rule)
		}
	}
}
