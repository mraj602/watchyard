package doctor

import (
	"strings"
	"testing"

	"github.com/mraj602/watchyard/internal/config"
)

func TestCheckTrust(t *testing.T) {
	cfg := config.Defaults()
	asked := false
	o := Options{Home: "/h", Untrusted: func() []UntrustedFolder {
		asked = true
		var out []UntrustedFolder
		for _, d := range []string{"/h/projects/a", "/h/projects/b", "/h/projects/b", "/h/x", "/h/y", "/srv/one", "/opt/two", "/var/three"} {
			out = append(out, UntrustedFolder{Folder: d, Account: "claude-2"})
		}
		return out
	}}
	var rep Report
	if checkTrust(&rep, o, cfg); asked || len(rep.Checks) != 0 {
		t.Fatalf("switch off: %+v", rep.Checks)
	}
	cfg.Account.SmartSwitch = true
	checkTrust(&rep, o, cfg)
	if len(rep.Checks) != 1 || rep.Warn != 1 {
		t.Fatalf("%+v", rep.Checks)
	}
	c := rep.Checks[0]
	// Two folders under ~/projects are one line; the home folder is never the one to trust.
	for _, want := range []string{"claude-2 does not trust", "~/projects (covers 2)", "and 2 more"} {
		if !strings.Contains(c.Detail, want) {
			t.Errorf("no %q in %q", want, c.Detail)
		}
	}
	if strings.Contains(c.Detail, "~ (covers") || strings.Contains(c.Detail, "~/projects/a") || !strings.Contains(c.Fix, "open claude once in each of these folders on claude-2") {
		t.Errorf("%q / %q", c.Detail, c.Fix)
	}
}
