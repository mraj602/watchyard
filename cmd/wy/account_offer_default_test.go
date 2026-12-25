package main

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/mraj602/watchyard/internal/config"
	"github.com/mraj602/watchyard/internal/jobs"
	"github.com/mraj602/watchyard/internal/paths"
	"github.com/mraj602/watchyard/internal/provider"
	agyprov "github.com/mraj602/watchyard/internal/provider/agy"
)

// The default account is shown by its label ("agy") but its key is "default": --exec, the run
// command and the job history behind the 5-hour projection all go by the key.
func TestAccountNextDefaultAccountByKey(t *testing.T) {
	jobTest(t)
	_, log := fakeAgyRun(t, "success")
	wyRun("config", "set", "next.may_launch", "true")
	code, out, errs := wyRun("account", "next", "--no-hub", "--provider", "agy")
	if code != 0 || !strings.Contains(out, "run: wy agy run --account default ") {
		t.Fatalf("offer: %d %s %s", code, out, errs)
	}
	for _, named := range [][]string{nil, {"--account", "agy"}, {"--account", "default"}} {
		args := append([]string{"account", "next", "--no-hub", "--provider", "agy", "--exec", "--task-kind", "search"}, named...)
		if code, out, errs = wyRun(append(args, "--", "hi")...); code != 0 || out != "the answer\n" {
			t.Fatalf("exec %v: %d %q %q", named, code, out, errs)
		}
	}
	// The listing takes the same names, the key its own run line prints among them.
	for _, named := range []string{"agy", "default"} {
		if code, out, errs = wyRun("account", "next", "--no-hub", "--provider", "agy", "--account", named); code != 0 ||
			!strings.Contains(out, "run: wy agy run --account default ") {
			t.Fatalf("listing --account %s: %d %s %s", named, code, out, errs)
		}
	}
	if l := readLog(t, log); !strings.Contains(l, "arg:hi") {
		t.Fatalf("agy got %q", l)
	}

	// A recorded job of 30 points on the default account: 50% used now is projected over the
	// protected 5-hour cap of 60%.
	// account next reads the job store of the real state folder (jobTest moves only the runs').
	_, dirs, err := loadProviderConfig()
	if err != nil {
		t.Fatal(err)
	}
	pct := 30.0
	if _, err := jobs.Open(dirs.State.Path).Record(jobs.Outcome{Provider: "agy", Account: "default",
		Source: jobs.SourceLane, StartedAt: time.Now().UTC(), QuotaPct: &pct}); err != nil {
		t.Fatal(err)
	}
	prev := offerReports
	t.Cleanup(func() { offerReports = prev })
	used := 50.0
	offerReports = func(context.Context, config.Config, paths.Dirs, string) []provider.Report {
		return []provider.Report{{ID: provider.Agy, Enabled: true, Installed: true,
			Accounts: []provider.AccountReport{{Account: provider.Account{Provider: provider.Agy, Key: "default", Label: "agy", SignedIn: true},
				Reading: &provider.Reading{Known: true, Windows: []provider.Window{{Key: "agy.gemini.5h", Group: agyprov.QuotaGroup(""), Span: "5h", UsedPct: &used}}}}}}}
	}
	wyRun("config", "set", "next.accounts.agy.mode", "protected")
	_, out, errs = wyRun("account", "next", "--no-hub", "--provider", "agy")
	if !strings.Contains(out, "not usable now: at or projected over its cap") {
		t.Fatalf("projection: %s %s", out, errs)
	}
}
