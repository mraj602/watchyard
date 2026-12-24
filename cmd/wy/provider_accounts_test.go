package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/mraj602/watchyard/internal/config"
	"github.com/mraj602/watchyard/internal/jobs"
	"github.com/mraj602/watchyard/internal/paths"
	"github.com/mraj602/watchyard/internal/provider"
)

// accountTest points the job store and the provider-config reader at one fixture.
func accountTest(t *testing.T) paths.Dirs {
	t.Helper()
	d, _ := jobTest(t)
	old := providerDirs
	providerDirs = func() (paths.Dirs, error) { return d, nil }
	t.Cleanup(func() { providerDirs = old })
	return d
}

func TestGrokAccountAddListRun(t *testing.T) {
	d := accountTest(t)
	envLog := filepath.Join(t.TempDir(), "env")
	fakeGrok(t, `echo "GROK_HOME=$GROK_HOME" >> `+envLog+`
echo '{"text":"hi","sessionId":"s'$$'","num_turns":1,"usage":{"total_tokens":5}}'`)
	home := grokHome()
	two := filepath.Join(t.TempDir(), "grok-two")

	code, out, errs := wyRun("grok", "account", "add", "two", "--home", two)
	if code != 0 || !strings.Contains(out, "GROK_HOME="+two+" grok login --device-auth") {
		t.Fatalf("add: %d %q %q", code, out, errs)
	}
	if st, err := os.Stat(two); err != nil || st.Mode().Perm() != 0o700 {
		t.Fatalf("account folder: %v %v", st, err)
	}
	if code, _, errs = wyRun("grok", "account", "add", "two"); code != 2 || !strings.Contains(errs, "already exists") {
		t.Fatalf("duplicate: %d %q", code, errs)
	}
	if code, _, _ = wyRun("grok", "account", "add", "default"); code != 2 {
		t.Fatalf("default key: %d", code)
	}
	if code, _, _ = wyRun("grok", "account", "add", "Bad Key"); code != 2 {
		t.Fatalf("bad key: %d", code)
	}
	// The default folder is ~/.grok-<key> under the home the adapters use.
	if code, out, _ = wyRun("grok", "account", "add", "three"); code != 0 || !strings.Contains(out, filepath.Join(home, ".grok-three")) {
		t.Fatalf("default home: %d %q", code, out)
	}
	code, out, _ = wyRun("grok", "account", "list")
	if code != 0 || !strings.Contains(out, "two") || !strings.Contains(out, two) || !strings.Contains(out, "default") {
		t.Fatalf("list: %d %q", code, out)
	}

	if code, _, errs = wyRun("grok", "run", "--account", "two", "--task-kind", "search", "go"); code != 0 {
		t.Fatalf("run: %d %q", code, errs)
	}
	if code, _, _ = wyRun("grok", "run", "--task-kind", "search", "go"); code != 0 {
		t.Fatal("default run")
	}
	b, _ := os.ReadFile(envLog)
	lines := strings.Fields(string(b))
	if !strings.Contains(string(b), "GROK_HOME="+two+"\n") || lines[len(lines)-1] != "GROK_HOME=" {
		t.Fatalf("grok env per run: %q", b)
	}
	rs, _ := jobs.Open(d.State.Path).List()
	if len(rs) != 2 || rs[0].Account != "two" || rs[1].Account != "default" {
		t.Fatalf("job accounts: %+v", rs)
	}
	code, _, errs = wyRun("grok", "run", "--account", "nope", "go")
	if code != 2 || !strings.Contains(errs, "nope") || !strings.Contains(errs, "account add") {
		t.Fatalf("unknown account: %d %q", code, errs)
	}
	cfg, _, _ := loadProviderConfig()
	if cfg.Provider("grok").Accounts["two"].Home != two {
		t.Fatalf("config: %+v", cfg.Provider("grok").Accounts)
	}
}

func TestAgyAccountRunAndRC(t *testing.T) {
	d := accountTest(t)
	_, log := fakeAgyRun(t, "success")
	work := filepath.Join(t.TempDir(), "agy-work")

	code, out, errs := wyRun("agy", "account", "add", "work", "--home", work)
	if code != 0 || !strings.Contains(out, "HOME="+work+" agy") {
		t.Fatalf("add: %d %q %q", code, out, errs)
	}
	if code, _, errs = wyRun("agy", "run", "--account", "work", "--task-kind", "search", "hello"); code != 0 {
		t.Fatalf("run: %d %q", code, errs)
	}
	if l := readLog(t, log); !strings.Contains(l, "home:"+work+"\n") {
		t.Fatalf("agy ran without the account HOME:\n%s", l)
	}
	rs, _ := jobs.Open(d.State.Path).List()
	if len(rs) != 1 || rs[0].Account != "work" {
		t.Fatalf("job account: %+v", rs)
	}

	code, out, errs = wyRun("agy", "rc", "status", "--account", "work")
	if code != 0 || !strings.Contains(out, "Instance: box-1") {
		t.Fatalf("rc status: %d %q %q", code, out, errs)
	}
	if code, _, errs = wyRun("agy", "rc", "stop", "--account", "work"); code != 0 {
		t.Fatalf("rc stop: %d %q", code, errs)
	}
	l := readLog(t, log)
	if !strings.Contains(l, "rc:"+work+":remote-control status") || !strings.Contains(l, "rc:"+work+":remote-control stop") {
		t.Fatalf("rc calls:\n%s", l)
	}
	if code, _, _ = wyRun("agy", "rc", "start"); code != 2 {
		t.Fatalf("rc start must not exist: %d", code)
	}
	if code, _, _ = wyRun("agy", "rc", "stop", "--account", "ghost"); code != 2 {
		t.Fatalf("unknown account: %d", code)
	}
	if code, out, _ = wyRun("agy", "account", "list"); code != 0 || !strings.Contains(out, "work") || !strings.Contains(out, work) {
		t.Fatalf("list: %d %q", code, out)
	}
}

func TestBuildAdviceListsEachAccount(t *testing.T) {
	cfg := config.Defaults()
	now := time.Date(2026, 11, 28, 12, 0, 0, 0, time.UTC)
	rec := func(acct string) jobs.Outcome {
		at := now.Add(-time.Hour)
		return jobs.Outcome{RecordID: jobs.NewID(at), Provider: "grok", Account: acct, Model: "m1",
			TaskKind: "search", Source: jobs.SourceLane, StartedAt: at, Verdict: jobs.Pass}
	}
	recs := []jobs.Outcome{rec("default"), rec("two"), rec("")}
	room := map[string]float64{"grok/two": 40, "agy/work": 75}
	a, err := buildAdvice(cfg, recs, "search", "", map[string][]string{"grok": {"default", "two"}, "agy": {"default", "work"}}, room, now)
	if err != nil {
		t.Fatal(err)
	}
	type row struct {
		p, a string
		n    int
		room float64
		has  bool
	}
	var got []row
	for _, o := range a.Options {
		r := row{p: o.Provider, a: o.Account, n: o.N}
		if o.Room != nil {
			r.room, r.has = *o.Room, true
		}
		if o.Provider != "claude" {
			got = append(got, r)
		}
	}
	want := []row{{"agy", "default", 0, 0, false}, {"agy", "work", 0, 75, true}, {"codex", "default", 0, 0, false},
		{"grok", "default", 2, 0, false}, {"grok", "two", 1, 40, true}}
	if len(got) != len(want) {
		t.Fatalf("rows %+v", got)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("row %d = %+v, want %+v", i, got[i], want[i])
		}
	}
}

func TestReadingRoom(t *testing.T) {
	used := func(v float64) *float64 { return &v }
	r := &provider.Reading{Known: true, Windows: []provider.Window{{UsedPct: used(30)}, {UsedPct: used(80)}, {Estimate: true, UsedPct: used(99)}, {}}}
	if got, ok := readingRoom(r); !ok || got != 20 {
		t.Fatalf("room = %v %v", got, ok)
	}
	if _, ok := readingRoom(&provider.Reading{Windows: r.Windows}); ok {
		t.Fatal("an unknown reading has no room")
	}
	if _, ok := readingRoom(nil); ok {
		t.Fatal("no reading")
	}
}

func TestFitShowsAccounts(t *testing.T) {
	d, _ := jobTest(t)
	st := jobs.Open(d.State.Path)
	for _, acct := range []string{"", "two"} {
		at := time.Now().Add(-time.Hour)
		if _, err := st.Record(jobs.Outcome{RecordID: jobs.NewID(at), Provider: "grok", Account: acct, Model: "m1",
			TaskKind: "search", Source: jobs.SourceLane, StartedAt: at}); err != nil {
			t.Fatal(err)
		}
	}
	code, out, errs := wyRun("fit")
	if code != 0 || !strings.Contains(out, "ACCOUNT") || !strings.Contains(strings.Join(strings.Fields(out), " "), "grok/m1 default search") || !strings.Contains(strings.Join(strings.Fields(out), " "), "grok/m1 two search") {
		t.Fatalf("fit: %d %q %q", code, out, errs)
	}
}

func TestGrokAccountNamesExistingLogin(t *testing.T) {
	d := accountTest(t)
	t.Setenv("GROK_HOME", "")
	envLog := filepath.Join(t.TempDir(), "env")
	fakeGrok(t, `echo "GROK_HOME=$GROK_HOME" >> `+envLog+`
echo '{"text":"hi","sessionId":"s'$$'","num_turns":1,"usage":{"total_tokens":5}}'`)
	own := filepath.Join(grokHome(), ".grok")

	code, out, errs := wyRun("grok", "account", "add", "grok-1", "--home", "~/.grok")
	if code != 0 || !strings.Contains(out, "names the existing login") || strings.Contains(out, "device-auth") {
		t.Fatalf("add: %d %q %q", code, out, errs)
	}
	if _, err := os.Stat(own); err == nil {
		t.Fatal("naming the CLI's own folder must not create it")
	}
	// A second account on the CLI's own folder is refused, and so is a plain duplicate.
	if code, _, errs = wyRun("grok", "account", "add", "grok-9", "--home", own); code != 2 || !strings.Contains(errs, "grok-1") {
		t.Fatalf("second on own folder: %d %q", code, errs)
	}
	if code, out, _ = wyRun("grok", "account", "add", "grok-2"); code != 0 || !strings.Contains(out, "device-auth") {
		t.Fatalf("grok-2: %d %q", code, out)
	}
	code, out, _ = wyRun("grok", "account", "list")
	if code != 0 || !strings.Contains(out, "grok-1") || !strings.Contains(out, "grok-2") || strings.Contains(out, "default") {
		t.Fatalf("list lists the login twice or loses it: %d %q", code, out)
	}
	for _, args := range [][]string{{"--account", "grok-1"}, {"--account", "default"}, {}} {
		a := append(append([]string{"grok", "run"}, args...), "--task-kind", "search", "go")
		if code, _, errs = wyRun(a...); code != 0 {
			t.Fatalf("%v: %d %q", args, code, errs)
		}
	}
	b, _ := os.ReadFile(envLog)
	for _, l := range strings.Fields(string(b)) {
		if l != "GROK_HOME=" {
			t.Fatalf("the own-folder login must run without a GROK_HOME override: %q", b)
		}
	}
	rs, _ := jobs.Open(d.State.Path).List()
	if len(rs) != 3 {
		t.Fatalf("records: %+v", rs)
	}
	for _, r := range rs {
		if r.Account != "grok-1" {
			t.Fatalf("account = %q, want grok-1", r.Account)
		}
	}
}

func TestAgyAccountNamesExistingLogin(t *testing.T) {
	d := accountTest(t)
	_, log := fakeAgyRun(t, "success")
	code, out, errs := wyRun("agy", "account", "add", "agy-1", "--home", "~")
	if code != 0 || !strings.Contains(out, "names the existing login") || strings.Contains(out, "HOME=") {
		t.Fatalf("add: %d %q %q", code, out, errs)
	}
	if code, _, _ = wyRun("agy", "account", "add", "agy-3", "--home", grokHome()); code != 2 {
		t.Fatalf("second on the real home: %d", code)
	}
	if code, out, _ = wyRun("agy", "account", "list"); code != 0 || !strings.Contains(out, "agy-1") || strings.Contains(out, "default") {
		t.Fatalf("list: %d %q", code, out)
	}
	if code, _, errs = wyRun("agy", "run", "--account", "default", "--task-kind", "search", "hello"); code != 0 {
		t.Fatalf("run: %d %q", code, errs)
	}
	if l := readLog(t, log); !strings.Contains(l, "home:"+os.Getenv("HOME")+"\n") {
		t.Fatalf("the own-home login must keep the real HOME:\n%s", l)
	}
	if code, _, errs = wyRun("agy", "rc", "status", "--account", "agy-1"); code != 0 {
		t.Fatalf("rc status: %d %q", code, errs)
	}
	rs, _ := jobs.Open(d.State.Path).List()
	if len(rs) != 1 || rs[0].Account != "agy-1" {
		t.Fatalf("job account: %+v", rs)
	}
}

func TestAccountListShowsLabel(t *testing.T) {
	d := accountTest(t)
	if code, _, errs := wyRun("grok", "account", "add", "two", "--home", filepath.Join(t.TempDir(), "g")); code != 0 {
		t.Fatalf("add: %q", errs)
	}
	f, err := config.Load(d.Config.Path)
	if err != nil {
		t.Fatal(err)
	}
	if err := f.Set("providers.grok.accounts.two.label", []string{"work"}); err != nil {
		t.Fatal(err)
	}
	if err := f.Save(); err != nil {
		t.Fatal(err)
	}
	if _, out, _ := wyRun("grok", "account", "list"); !strings.Contains(out, "[work]") {
		t.Fatalf("label missing: %q", out)
	}
}
