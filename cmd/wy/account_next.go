package main

// `wy account next` (docs/spec/setup.md 8.5): recommends the account to start the next
// Claude Code session on (or K of them with --n). It reads, ranks and records a lease per
// pick in the ledger (internal/leases), mirrored to the hub through the outbox; it never
// switches a running session and never changes a login. --exec starts the command the
// caller names, with CLAUDE_CONFIG_DIR set for the pick: an explicit action of the caller.

import (
	"cmp"
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"flag"
	"fmt"
	"io"
	"math"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/mraj602/watchyard/internal/board"
	"github.com/mraj602/watchyard/internal/client"
	"github.com/mraj602/watchyard/internal/config"
	"github.com/mraj602/watchyard/internal/detach"
	"github.com/mraj602/watchyard/internal/identity"
	"github.com/mraj602/watchyard/internal/jobs"
	"github.com/mraj602/watchyard/internal/leases"
	"github.com/mraj602/watchyard/internal/outbox"
	"github.com/mraj602/watchyard/internal/paths"
	peerspkg "github.com/mraj602/watchyard/internal/peers"
	"github.com/mraj602/watchyard/internal/picker"
	"github.com/mraj602/watchyard/internal/record"
	"github.com/mraj602/watchyard/internal/version"
)

// Exit codes of setup.md 8.5: 4 when fewer sessions than asked for were placed, 3 when a
// --session-id is already leased or given twice.
const (
	exitNoAccount        = 4
	exitDuplicateSession = 3
)

// nextMaxN bounds --n.
const nextMaxN = 50

// nextFlushEvery debounces the background flush that sends the lease records (the hook's).
const nextFlushEvery = 2 * time.Second

var uuidRe = regexp.MustCompile(`^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$`)

// nextHubTimeout bounds all hub reads of one run; moveHubTimeout those of a switch pass, which
// runs in the background: during the hub's hourly backup GET /v1/usage took over 5 s and the
// passes fell back to this machine's own readings (live 2026-11-25 20:06, every account stale).
const (
	nextHubTimeout = 5 * time.Second
	moveHubTimeout = 20 * time.Second
)

// nextEnv is what `wy account next` reads; tests build it on temporary folders.
type nextEnv struct {
	home   string
	dirs   paths.Dirs
	getenv func(string) string
	now    func() time.Time
	stdout io.Writer
	stderr io.Writer
	// transport for the hub; nil means the one hub.dial asks for.
	transport http.RoundTripper
	// exec starts the command of --exec; nil means execWithEnv.
	exec func(path string, argv, env []string) error
	// lookPath finds the command of --exec; nil means exec.LookPath.
	lookPath func(string) (string, error)
	environ  func() []string
	// authRun runs `claude auth status --json`; nil means identity.ExecRunner.
	authRun identity.Runner
	// spawn starts `wy <args>` in the background; nil means a detached copy of this binary
	// (none with WY_NO_SPAWN=1).
	spawn func(args []string) error
	// hubTimeout bounds the hub reads of one run; 0 means nextHubTimeout.
	hubTimeout time.Duration
	// parent is the session this command runs inside (its id), recorded on the leases so
	// Watchyard can tell it when one of its lanes moves (setup.md 8.6, Who is told); nil means
	// the nearest Claude Code ancestor (peers' Whoami), "" outside a session.
	parent func() string
	// newSID makes a session id for --exec when none is given; nil means a random UUID.
	newSID func() string
	// runBg runs a `claude --bg` of --exec to its end and returns what it printed; nil means
	// a child process whose output also goes to stdout and stderr.
	runBg func(path string, argv, env []string) (string, error)
}

// callerSession is the id of the Claude Code session this process runs inside ("" when none).
func callerSession() string {
	pe, err := peersEnv()
	if err != nil {
		return ""
	}
	c, rf := pe.Whoami()
	if rf != nil {
		return ""
	}
	return c.Entry.SessionID
}

// randomUUID is a version 4 UUID.
func randomUUID() string {
	var b [16]byte
	_, _ = rand.Read(b[:])
	b[6] = b[6]&0x0f | 0x40
	b[8] = b[8]&0x3f | 0x80
	h := hex.EncodeToString(b[:])
	return h[:8] + "-" + h[8:12] + "-" + h[12:16] + "-" + h[16:20] + "-" + h[20:]
}

// nextAuthFresh: a cached `claude auth status` younger than this is reused, so a burst of
// agents launching at once asks claude once per folder.
const nextAuthFresh = time.Minute

func nextUsage(w io.Writer) {
	fmt.Fprint(w, `usage: wy account next [--strategy lanes|smart|expiring|most-room|spread|fill|sticky] [--model <m>]
                       [--n <K>] [--session-id <uuid>]... [--urgent] [--expect short|medium|long|<duration>]
                       [--expect-minutes <N>] [--expect-tokens <N>] [--parent <session id>]
                       [--env | --json | --explain] [--no-reserve] [--no-hub]
                       [--task-kind <k>] [--provider claude|grok|agy] [--account <label>] [--exclude <label,label>]...
       wy account next [flags] --exec [-- <command> [args...]]     (default command: claude)
--n, --session-id, --urgent and the --expect flags are for the lanes strategy (the default).
--expect says how big each new session will be (short: under 25 min, medium: up to 2 h, long:
over 2 h); a long session is kept off accounts whose week or 5-hour window resets first.
--parent names the session that starts these (default: the session this runs inside, if any);
it is told when one of them is moved to another account (from a new tmux window, pass
--parent "$CLAUDE_CODE_SESSION_ID").
--account places on that account (its label or folder) or on none: when it cannot take the
session, its reason is printed and the exit is 4. --exclude leaves accounts out of the pick
(repeatable, or comma-separated), for example so a reviewer does not run on the author's.
With --provider grok|agy, --account names one of that provider's accounts.
--task-kind adds the measured facts per provider and model for that kind of task (jobs
recorded here; quality stays unknown). --provider limits them to one provider; with --exec and
grok or agy it runs the command after -- as a wy <provider> run job, only when
next.may_launch is true. A non-Claude provider is launched only by naming it with --provider;
it is never picked for you. Claude picking is the same with or without these flags.
Exit 0: every session asked for was placed. Exit 4: fewer were placed (none for one);
launch only the printed picks. Exit 3: a --session-id is already leased or given twice.
`)
}

func runAccountNext(args []string, stdout, stderr io.Writer) error {
	pe := paths.FromOS()
	d, err := paths.Resolve(pe)
	if err != nil {
		return err
	}
	home := pe.Home
	if home == "" {
		return errors.New("cannot find the home folder")
	}
	if r, err := filepath.EvalSymlinks(home); err == nil {
		home = r
	}
	return accountNext(nextEnv{home: home, dirs: d, getenv: os.Getenv, now: time.Now, stdout: stdout, stderr: stderr}, args)
}

func accountNext(e nextEnv, args []string) error {
	var cmdArgs []string
	for i, a := range args {
		if a == "--" {
			args, cmdArgs = args[:i], args[i+1:]
			break
		}
	}
	fs := flag.NewFlagSet("account next", flag.ContinueOnError)
	fs.SetOutput(e.stderr)
	fs.Usage = func() { nextUsage(e.stderr) }
	strategy := fs.String("strategy", "", "lanes, smart, expiring, most-room, spread, fill or sticky (default next.strategy)")
	model := fs.String("model", "", "the model the session will use, e.g. opus (recorded on the lease)")
	envOut := fs.Bool("env", false, "print only CLAUDE_CONFIG_DIR=<folder> (for env $(...) claude)")
	asJSON := fs.Bool("json", false, "every account ranked, as JSON")
	explain := fs.Bool("explain", false, "every account ranked, as a table")
	noReserve := fs.Bool("no-reserve", false, "a dry query: record no lease")
	noHub := fs.Bool("no-hub", false, "use only this machine's data")
	doExec := fs.Bool("exec", false, "start the command after -- (default claude) with the pick's CLAUDE_CONFIG_DIR")
	n := fs.Int("n", 0, "picks for this many sessions, 1 to 50 (default: the number of --session-id, else 1)")
	urgent := fs.Bool("urgent", false, "lanes: may pass an aggressive account's burst cap when nothing else is free")
	expect := fs.String("expect", "", "lanes: the session's expected size, short, medium or long, or its wall time, e.g. 3h")
	expectMin := fs.Float64("expect-minutes", 0, "lanes: the session's expected wall time in minutes")
	expectTok := fs.Float64("expect-tokens", 0, "lanes: the session's expected tokens (input + output + cache)")
	parentFlag := fs.String("parent", "", "the session that starts these (its id): told when one of them is moved to another account (default: the session this runs inside)")
	taskKind := fs.String("task-kind", "", "add measured facts per provider/model for this task kind (tasks.kinds)")
	account := fs.String("account", "", "place on this account (label or folder) or none; with --provider grok|agy --exec: run on this account")
	var excluded []string
	fs.Func("exclude", "leave these accounts (labels or folders, comma-separated) out of the pick; repeatable", func(v string) error {
		for _, x := range strings.Split(v, ",") {
			if x = strings.TrimSpace(x); x != "" {
				excluded = append(excluded, x)
			}
		}
		return nil
	})
	provFlag := fs.String("provider", "", "with --task-kind: limit the facts to claude, grok or agy; with --exec, launch a grok or agy job (next.may_launch)")
	var sids []string
	fs.Func("session-id", "the session id (a UUID) each session will get, repeatable, in pick order", func(v string) error {
		sids = append(sids, v)
		return nil
	})
	if err := fs.Parse(args); err != nil {
		return usageErr(err)
	}
	if fs.NArg() > 0 {
		nextUsage(e.stderr)
		return errUsage
	}
	bad := func(msg string) error {
		fmt.Fprintln(e.stderr, "wy account next: "+msg)
		return errUsage
	}
	outs := 0
	for _, b := range []bool{*envOut, *asJSON, *explain, *doExec} {
		if b {
			outs++
		}
	}
	if outs > 1 {
		return bad("--env, --json, --explain and --exec do not mix")
	}
	if len(cmdArgs) > 0 && !*doExec {
		return bad("a command after -- needs --exec")
	}
	if *strategy != "" && !config.ValidNextStrategy(*strategy) {
		return bad(fmt.Sprintf("unknown strategy %q (want %s)", *strategy, strings.Join(config.NextStrategies, ", ")))
	}
	k := *n
	if k == 0 {
		k = max(1, len(sids))
	}
	if k < 1 || k > nextMaxN {
		return bad(fmt.Sprintf("--n must be 1 to %d", nextMaxN))
	}
	if len(sids) > 0 && len(sids) != k {
		return bad(fmt.Sprintf("--n %d needs exactly %d --session-id values, got %d", k, k, len(sids)))
	}
	for _, sid := range sids {
		if !uuidRe.MatchString(sid) {
			return bad(fmt.Sprintf("--session-id %q is not a UUID", sid))
		}
	}
	if *parentFlag != "" && !uuidRe.MatchString(*parentFlag) {
		return bad(fmt.Sprintf("--parent %q is not a session id (a UUID)", *parentFlag))
	}
	x, xerr := parseExpect(*expect, *expectMin, *expectTok)
	if xerr != nil {
		return bad(xerr.Error())
	}
	if k > 1 && (*envOut || *doExec) {
		return bad("--env and --exec start one session: use them without --n or with --n 1")
	}

	cfg := config.Defaults()
	var warns []string
	if cf, err := config.Load(e.dirs.Config.Path); err == nil {
		c, terr := cf.Typed()
		cfg = c
		if terr != nil {
			warns = append(warns, terr.Error())
		}
	} else {
		warns = append(warns, err.Error())
	}
	if err := checkNextAdviceFlags(cfg, *taskKind, *provFlag); err != nil {
		return bad(err.Error())
	}
	if (*provFlag == "grok" || *provFlag == "agy") && len(excluded) > 0 {
		return bad("--exclude is for Claude accounts")
	}
	if *doExec && (*provFlag == "grok" || *provFlag == "agy") {
		if !cfg.Next.MayLaunch {
			return bad("launching a " + *provFlag + " job needs next.may_launch (wy config set next.may_launch true)")
		}
		if len(cmdArgs) == 0 {
			return bad("--provider " + *provFlag + " --exec needs the prompt after --")
		}
		if *taskKind == "" {
			return bad("--provider " + *provFlag + " --exec needs --task-kind (the job is recorded)")
		}
		settings := picker.SettingsFrom(cfg.Next)
		settings.Proposed = cfg.Slots.Modes
		run := []string{"--task-kind", *taskKind}
		// No signed-in account seen (not reported here): launch as before and let the
		// launcher's own default account apply. Otherwise the picker mode decides.
		if alts := nextAlternatives(cfg, e.dirs, settings, *taskKind, *provFlag, e.now()); len(alts) > 0 || *account != "" {
			pick, err := picker.PickProviderAccount(alts, *provFlag, *account, e.now())
			if err != nil {
				return bad(err.Error())
			}
			fmt.Fprintf(e.stderr, "wy: using %s account %s (%s)\n", *provFlag, pick.Account, pick.Why)
			run = []string{"--account", cmp.Or(pick.Key, pick.Account), "--task-kind", *taskKind}
		}
		if *model != "" {
			run = append(run, "--model", *model)
		}
		return nextLaunchers[*provFlag](append(run, cmdArgs...), e.stdout, e.stderr)
	}
	settings := picker.SettingsFrom(cfg.Next)
	settings.Proposed = cfg.Slots.Modes
	if *provFlag == "grok" || *provFlag == "agy" {
		err := nextProviderOffer(e, cfg, settings, *provFlag, *taskKind, *account, *asJSON, *explain)
		if errors.Is(err, errNoProviderAccount) {
			return bad(err.Error())
		}
		return err
	}
	strat := *strategy
	if strat == "" {
		strat = settings.Strategy
	}
	lanes := strat == config.NextStrategyLanes
	if !lanes && (k > 1 || len(sids) > 0 || *urgent || x != (picker.LaneExpect{})) {
		return bad("--n above 1, --session-id, --urgent and --expect are for the lanes strategy (strategy is " + strat + ")")
	}
	// --exec of a new claude session without --session-id: give it one, so its lease names
	// it from the start (the mover and the parent's notice need it).
	if lanes && *doExec && !*noReserve && len(sids) == 0 {
		if probe := withSessionID(cmdArgs, "x"); len(probe) != len(cmdArgs) && !isBg(cmdArgs) {
			mk := e.newSID
			if mk == nil {
				mk = randomUUID
			}
			sids = []string{mk()}
		}
	}
	now := e.now()

	slots, err := nextSlots(e, cfg)
	if err != nil {
		return err
	}
	m, err := identity.LoadOrCreateMachine(e.dirs.State.Path, identity.MachineOptions{})
	if err != nil {
		return err
	}
	src := picker.Sources{Machine: m.ID}
	data, hubErr := "local", ""
	if !*noHub {
		hd, herr := nextHub(e, cfg, slots, m.ID, now)
		switch {
		case herr != nil:
			hubErr = herr.Error()
		case hd != nil:
			src.Hub, data = hd, "hub"
		}
	}
	ob, lerr := picker.ReadOutbox(filepath.Join(e.dirs.State.Path, "outbox"), now.Add(-7*24*time.Hour), lanes)
	if lerr != nil {
		warns = append(warns, "outbox: "+lerr.Error())
	}
	src.Local = ob.Samples
	in := picker.Input{Now: now, Strategy: strat, Model: *model, Settings: settings, Candidates: picker.Candidates(slots, src),
		Params: laneParams(cfg), Outbox: ob, N: k, SIDs: sids, Urgent: *urgent, Expect: x.Dur, HubDown: hubErr != ""}
	if x != (picker.LaneExpect{}) {
		in.Expects = []picker.LaneExpect{x}
	}
	claudeAccount := *account
	if *provFlag == "grok" || *provFlag == "agy" {
		claudeAccount = ""
	}
	if err := nameAccounts(&in, claudeAccount, excluded); err != nil {
		fmt.Fprintln(e.stderr, "wy account next: "+err.Error()+"; nothing was recorded")
		return exitWith(exitNoAccount, nil)
	}
	if lanes {
		// setup.md 8.6, Pinned sessions; 8.5, The switch's projection.
		in.PinReserves, in.Mover = nextSwitch(e, cfg, slots, in.Candidates, ob.Tokens, now)
	}
	// The seats' hub modes: kept after each hub read, used when the hub could not be read (a
	// setting: no age limit; setup.md 8.5, Kind).
	modesPath := filepath.Join(e.dirs.State.Path, "next", "modes.json")
	switch {
	case src.Hub != nil && !*noReserve:
		if err := picker.SaveHubModes(modesPath, picker.LoadHubModes(modesPath), in.Candidates); err != nil {
			warns = append(warns, "hub modes copy: "+err.Error())
		}
	case src.Hub == nil && cfg.Hub.URL != "":
		picker.UseHubModes(in.Candidates, picker.LoadHubModes(modesPath))
	}

	if lanes {
		// The hub's calibration factors: kept for when the hub cannot be read (setup.md 8.5).
		calPath := filepath.Join(e.dirs.State.Path, "next", "calibration.json")
		in.Calibration = picker.LoadCalibration(calPath)
		if src.Hub != nil && !*noReserve {
			if err := picker.SaveCalibration(calPath, in.Calibration, in.Candidates, now); err != nil {
				warns = append(warns, "calibration copy: "+err.Error())
			}
		}
		// Other machines' leases: kept after a /v1/usage read, used when the hub could not be
		// read (setup.md 8.5, Leases and the ledger).
		hlPath := filepath.Join(e.dirs.State.Path, "next", "hub_leases.json")
		switch {
		case src.Hub != nil && src.Hub.Leases != nil && !*noReserve:
			if err := picker.SaveHubLeases(hlPath, in.Candidates, now); err != nil {
				warns = append(warns, "hub leases copy: "+err.Error())
			}
		case src.Hub == nil && !*noHub:
			picker.UseHubLeases(in.Candidates, picker.LoadHubLeases(hlPath, now))
		}
	}
	ledger := leases.Ledger{Dir: filepath.Join(e.dirs.State.Path, "next")}
	var res picker.Result
	var lines []leases.Line
	skipped := 0
	if *noReserve {
		ls, sk, err := ledger.Read(now)
		if err != nil {
			warns = append(warns, "lease ledger: "+err.Error())
		}
		in.Leases, skipped = ls, sk
		res, err = picker.Decide(in)
		if err != nil {
			return nextDuplicate(e, err)
		}
	} else {
		unlock, err := ledger.Lock()
		if err != nil {
			return err
		}
		ls, sk, err := ledger.Read(now)
		if err != nil {
			unlock()
			return fmt.Errorf("read the lease ledger: %w", err)
		}
		in.Leases, skipped = ls, sk
		res, err = picker.Decide(in)
		if err != nil {
			unlock()
			return nextDuplicate(e, err)
		}
		lines = leaseLines(res, *model, now)
		if len(lines) > 0 {
			pf := e.parent
			if pf == nil {
				pf = callerSession
			}
			p := *parentFlag
			if p == "" {
				p = pf()
			}
			if p != "" {
				for i := range lines {
					if lines[i].SessionID != p { // a --bg lane gets its id after the launch (nextBg)
						lines[i].Parent = p
					}
				}
			}
		}
		err = ledger.Append(lines...)
		if err == nil {
			err = ledger.Prune(now)
		}
		unlock()
		if err != nil {
			return fmt.Errorf("record the lease: %w", err)
		}
		// The run's verdicts for the board (setup.md 8.5, Verdicts to the hub), flushed with
		// the leases.
		verdict, vw := mirrorVerdicts(e, cfg, m.ID, res, now)
		if vw != "" {
			warns = append(warns, vw)
		}
		if w := mirrorLeases(e, cfg, m.ID, res, lines, verdict); w != "" {
			warns = append(warns, w)
		}
	}
	if skipped > 0 {
		warns = append(warns, fmt.Sprintf("lease ledger: %d unreadable lines skipped", skipped))
	}
	res.Warnings = append(warns, res.Warnings...)

	var advice *picker.Advice
	if *taskKind != "" {
		recs, rerr := jobs.Open(e.dirs.State.Path).List()
		if rerr != nil {
			res.Warnings = append(res.Warnings, "jobs: "+rerr.Error())
		}
		facts := adviceProviderFacts(context.Background(), cfg, e.dirs, *provFlag)
		if facts.Accounts == nil {
			facts.Accounts = map[string][]string{}
		}
		if facts.Room == nil {
			facts.Room = map[string]float64{}
		}
		claudeAdvice(&facts, res.Ranked)
		var aerr error
		if advice, aerr = buildAdvice(cfg, recs, *taskKind, *provFlag, facts.Accounts, facts.Room, now); aerr != nil {
			return aerr
		}
	}

	var alts []picker.Alternative
	if *asJSON || *explain || (!*envOut && !*doExec) {
		alts = nextAlternatives(cfg, e.dirs, settings, *taskKind, "", e.now())
	}
	claudeNone := len(res.Picks) == 0 || res.Waiting > 0
	switch {
	case *asJSON:
		doc := picker.NewDoc(res, data, hubErr, len(lines) > 0, skipped)
		doc.Advice = advice
		doc.Alternatives = alts
		if doc.Alternatives == nil {
			doc.Alternatives = []picker.Alternative{}
		}
		if err := picker.WriteJSON(e.stdout, doc); err != nil {
			return err
		}
	case *explain:
		if err := picker.Explain(e.stdout, res, data, hubErr); err != nil {
			return err
		}
	case len(res.Picks) == 0:
		// below: the none line goes to stderr; the alternatives and advice to stdout
		if !*envOut && !*doExec {
			picker.WriteAlternatives(e.stdout, alts, now, res.NextFree, true, false)
			picker.WriteAdvice(e.stdout, advice)
		}
	case *envOut:
		fmt.Fprintln(e.stdout, picker.EnvArgs(res.Picks[0].Ranked))
	case *doExec:
		p := res.Picks[0]
		if p.Urgent {
			fmt.Fprintln(e.stderr, "wy account next: urgent: "+p.Label+" passed its burst cap")
		}
		if isBg(cmdArgs) && len(lines) > 0 {
			return nextBg(e, p, cmdArgs, lines[0].ID)
		}
		return nextExec(e, p, withSessionID(cmdArgs, p.SessionID))
	default:
		for _, p := range res.Picks {
			line := picker.Line(p.Ranked)
			if data == "local" && hubErr != "" {
				line += "  [hub not read: " + hubErr + "]"
			}
			fmt.Fprintln(e.stdout, line)
		}
		picker.WriteAlternatives(e.stdout, alts, now, res.NextFree, claudeNone, false)
		picker.WriteAdvice(e.stdout, advice)
	}
	if *explain {
		picker.WriteAlternatives(e.stdout, alts, now, res.NextFree, claudeNone, true)
		picker.WriteAdvice(e.stdout, advice)
	}
	for _, p := range res.Picks {
		if p.Urgent && !*doExec {
			fmt.Fprintln(e.stderr, "wy account next: urgent: "+p.Label+" passed its burst cap")
		}
	}
	if len(res.Picks) == 0 || res.Waiting > 0 {
		if !*asJSON && !*explain {
			if in.Only != "" {
				fmt.Fprintln(e.stderr, "wy account next: "+namedReason(res, in, claudeAccount))
			}
			fmt.Fprintln(e.stderr, picker.NoneLine(res))
		}
		return exitWith(exitNoAccount, nil)
	}
	return nil
}

// nameAccounts sets --account and --exclude on in, each by a label or folder of this machine.
// An unknown name is an error: leaving out nothing would place a reviewer on the account it
// was to avoid.
func nameAccounts(in *picker.Input, account string, excluded []string) error {
	find := func(q string) []picker.Candidate {
		var out []picker.Candidate
		for _, c := range in.Candidates {
			if strings.EqualFold(c.Label, q) || c.Folder == q || c.Dir == q || strings.TrimPrefix(filepath.Base(c.Dir), ".") == q || c.Key() == q {
				out = append(out, c)
			}
		}
		return out
	}
	unknown := func(flag, q string) error {
		return fmt.Errorf("%s %s: no such account on this machine (give a label from --explain)", flag, q)
	}
	for _, q := range excluded {
		cs := find(q)
		if len(cs) == 0 {
			return unknown("--exclude", q)
		}
		if in.Exclude == nil {
			in.Exclude = map[string]bool{}
		}
		for _, c := range cs {
			in.Exclude[c.Key()] = true
		}
	}
	if account == "" {
		return nil
	}
	cs := find(account)
	if len(cs) == 0 {
		return unknown("--account", account)
	}
	pick := cs[0]
	for _, c := range cs {
		if c.LoggedIn {
			pick = c
			break
		}
	}
	if in.Exclude[pick.Key()] {
		return fmt.Errorf("--account %s is also left out by --exclude", account)
	}
	in.Only, in.OnlyDir = pick.Key(), pick.Dir
	return nil
}

// namedReason is why the account of --account takes no session now.
func namedReason(res picker.Result, in picker.Input, account string) string {
	for _, r := range res.Ranked {
		if r.Dir == in.OnlyDir {
			why := r.Excluded
			if why == "" {
				why = "no room for more sessions now"
			}
			if r.Mode == config.NextModeOff {
				why += " (a claude you start there yourself still runs)"
			}
			return account + " cannot take it: " + why
		}
	}
	return account + " cannot take it"
}

// parseExpect reads --expect (a class or a wall time), --expect-minutes and --expect-tokens.
func parseExpect(v string, minutes, tokens float64) (picker.LaneExpect, error) {
	var x picker.LaneExpect
	switch strings.ToLower(strings.TrimSpace(v)) {
	case "":
	case picker.ExpectShort, picker.ExpectMedium, picker.ExpectLong:
		x.Class = strings.ToLower(strings.TrimSpace(v))
	default:
		d, err := time.ParseDuration(v)
		if err != nil || d <= 0 {
			return x, fmt.Errorf("--expect %q: use short, medium, long or a wall time such as 90m", v)
		}
		x.Dur = d
	}
	switch {
	case minutes < 0 || math.IsNaN(minutes) || math.IsInf(minutes, 0):
		return x, errors.New("--expect-minutes must be a positive number")
	case minutes > 0 && x.Dur > 0:
		return x, errors.New("give the wall time once: --expect <duration> or --expect-minutes")
	case minutes > 0:
		x.Dur = time.Duration(minutes * float64(time.Minute))
	}
	if tokens < 0 || math.IsNaN(tokens) || math.IsInf(tokens, 0) {
		return x, errors.New("--expect-tokens must be a positive number")
	}
	x.Tokens = tokens
	return x, nil
}

// nextDuplicate reports a --session-id that is already leased or given twice (exit 3).
func nextDuplicate(e nextEnv, err error) error {
	if !errors.Is(err, picker.ErrDuplicateSession) {
		return err
	}
	fmt.Fprintln(e.stderr, "wy account next: "+err.Error()+"; nothing was recorded (make new session ids and ask again)")
	return exitWith(exitDuplicateSession, nil)
}

// leaseLines are the ledger lines of the picks: one lease each, sharing a batch id.
func leaseLines(res picker.Result, model string, now time.Time) []leases.Line {
	if len(res.Picks) == 0 {
		return nil
	}
	batch := record.NewID(now)
	var out []leases.Line
	for _, p := range res.Picks {
		c5, cf := p.C5, p.CF
		out = append(out, leases.Line{V: 1, Op: leases.OpLease, ID: record.NewID(now), At: now.UTC(), Key: p.Key(),
			Account: p.Account(), Org: p.Org(), Folder: p.Folder, Label: p.Label, Kind: p.LaneKind,
			SessionID: p.SessionID, C5: &c5, CF: &cf, Model: model, Strategy: res.Strategy, Urgent: p.Urgent, Batch: batch})
		if p.Drain {
			fb := p.FinishBy.UTC()
			out[len(out)-1].Drain, out[len(out)-1].FinishBy = true, &fb
		}
		if p.SwitchDur > 0 {
			end := now.Add(p.SwitchDur).UTC()
			l := &out[len(out)-1]
			l.Expect, l.ExpectMin, l.ExpectEnd = p.SwitchClass, math.Round(p.SwitchDur.Minutes()*10)/10, &end
		}
	}
	return out
}

// mirrorLeases appends an account_lease record per lease to the outbox and starts a
// background flush (also when only more, another record, was appended); it never waits for
// the hub. It returns a warning, or "".
func mirrorLeases(e nextEnv, cfg config.Config, machine string, res picker.Result, lines []leases.Line, more bool) string {
	if len(lines) == 0 && !more {
		return ""
	}
	ob := outbox.New(filepath.Join(e.dirs.State.Path, "outbox"))
	ob.NoFsync = !cfg.Outbox.Fsync
	wrote := false
	var problems []string
	for _, l := range lines {
		if l.Account == "" || l.Org == "" {
			continue // a folder whose login is unknown: the hub could not place it
		}
		r, err := record.NewAccountLease(record.Meta{Machine: machine, Client: "wy/" + version.Version, Now: l.At,
			Seat: &record.Seat{Account: l.Account, Org: l.Org, Src: "claude_json"}},
			record.AccountLeasePayload{LeaseID: l.ID, SessionID: l.SessionID, Kind: l.Kind, C5: *l.C5, CF: *l.CF,
				Strategy: l.Strategy, Urgent: l.Urgent, Model: l.Model, Folder: l.Folder, Batch: l.Batch,
				Drain: l.Drain, FinishBy: l.FinishBy})
		if err == nil {
			_, err = ob.Append(r)
		}
		if err != nil {
			problems = append(problems, err.Error())
			continue
		}
		wrote = true
	}
	if (wrote || more) && cfg.Hub.URL != "" && detach.Debounce(filepath.Join(ob.Dir, "flush.stamp"), nextFlushEvery, time.Now()) {
		spawn := e.spawn
		if spawn == nil {
			spawn = func(args []string) error {
				if e.getenv("WY_NO_SPAWN") == "1" {
					return nil
				}
				exe, err := os.Executable()
				if err != nil {
					return err
				}
				return detach.Start(exe, args, nil)
			}
		}
		if err := spawn([]string{"flush", "--quiet"}); err != nil {
			problems = append(problems, "background flush: "+err.Error())
		}
	}
	if len(problems) > 0 {
		return "lease not sent to the hub: " + strings.Join(problems, "; ")
	}
	return ""
}

// withSessionID adds --session-id to a claude command that names no session of its own, so
// the session starts with the leased id and the hook marks the lease launched.
func withSessionID(argv []string, sid string) []string {
	if sid == "" {
		return argv
	}
	if len(argv) == 0 {
		argv = []string{"claude"}
	}
	if !strings.EqualFold(strings.TrimSuffix(filepath.Base(argv[0]), ".exe"), "claude") {
		return argv
	}
	for _, a := range argv[1:] {
		switch {
		case a == "--session-id", strings.HasPrefix(a, "--session-id="), a == "--resume", strings.HasPrefix(a, "--resume="),
			a == "-r", a == "--continue", a == "-c":
			return argv
		}
	}
	out := append([]string{}, argv[0], "--session-id", sid)
	return append(out, argv[1:]...)
}

// nextSlots lists this machine's folders and their logins, decided by identity.Login.LoggedIn
// (the rule `wy doctor` uses): the state file's oauthAccount, overruled by
// `claude auth status`, which is asked again (in parallel, AuthTimeout each) when its cached
// answer is older than nextAuthFresh and claude is on PATH, as `wy account list` does.
func nextSlots(e nextEnv, cfg config.Config) ([]picker.Slot, error) {
	loc := identity.Locator{Home: e.home, FS: identity.OSFS{}}
	// Every folder in its own view: CLAUDE_CONFIG_DIR of the calling session is ignored,
	// so ~/.claude is always its default view.
	noCCD := func(k string) string {
		if k == "CLAUDE_CONFIG_DIR" {
			return ""
		}
		return e.getenv(k)
	}
	found, err := loc.Discover(cfg.Slots.Extra, noCCD)
	if err != nil {
		return nil, err
	}
	st := &identity.Store{StateDir: e.dirs.State.Path, FS: identity.OSFS{}, Now: e.now}
	look, environ := e.lookPath, e.environ
	if look == nil {
		look = exec.LookPath
	}
	if environ == nil {
		environ = os.Environ
	}
	if _, err := look("claude"); err == nil {
		var wg sync.WaitGroup
		for _, s := range found {
			if l, err := st.Login(s); err == nil && !l.AuthStatusAt.IsZero() && e.now().Sub(l.AuthStatusAt) < nextAuthFresh {
				continue
			}
			wg.Add(1)
			go func(s identity.Slot) {
				defer wg.Done()
				// A failure keeps the cached answer: the state file decides alone.
				_, _ = st.RefreshAuthStatus(context.Background(), s, environ(), e.authRun)
			}(s)
		}
		wg.Wait()
	}
	var out []picker.Slot
	for _, s := range found {
		label := cfg.Slots.Labels[s.Name]
		if label == "" {
			label = strings.TrimLeft(filepath.Base(s.Dir), ".")
		}
		ps := picker.Slot{Folder: s.Name, Dir: s.Dir, Default: s.Default, Label: label}
		if l, err := st.Login(s); err == nil && l.LoggedIn() {
			ps.LoggedIn, ps.Account, ps.Org, ps.Email = true, l.Seat.Account, l.Seat.Org, l.Seat.Email
		}
		out = append(out, ps)
	}
	return out, nil
}

// nextHub reads the hub (setup.md 8.5): GET /v1/usage with this machine's token, or, when
// there is no machine token or the hub is too old for /v1/usage, /v1/accounts with the board
// token. (nil, nil): no hub is set up.
func nextHub(e nextEnv, cfg config.Config, slots []picker.Slot, machine string, now time.Time) (*picker.HubData, error) {
	if cfg.Hub.URL == "" {
		return nil, nil
	}
	if _, _, err := client.CheckURL(cfg.Hub.URL, cfg.Hub.InsecureLAN); err != nil {
		return nil, err
	}
	machineTok, mErr := client.ReadToken(e.dirs.State.Path)
	boardTok, bErr := board.LoadToken(e.dirs.State.Path, cfg.Hub.URL)
	if mErr != nil && bErr != nil {
		return nil, errors.New("no hub token on this machine; run wy connect")
	}
	tr := e.transport
	if tr == nil {
		t, err := client.DialTransport(cfg.Hub.Dial)
		if err != nil {
			return nil, fmt.Errorf("hub.dial: %w", err)
		}
		tr = t
	}
	limit := e.hubTimeout
	if limit <= 0 {
		limit = nextHubTimeout
	}
	ctx, cancel := context.WithTimeout(context.Background(), limit)
	defer cancel()
	hc := picker.HubClient{URL: cfg.Hub.URL, HTTP: &http.Client{Transport: tr, Timeout: limit}}
	timeout := func(err error) error {
		if ctx.Err() != nil {
			return errors.New("the hub did not answer in time")
		}
		return err
	}
	var usageErr error
	if mErr == nil {
		hc.Token = machineTok
		d, err := hc.FetchUsage(ctx, now)
		if err == nil {
			return &d, nil
		}
		if bErr != nil || !errors.Is(err, picker.ErrNoUsageEndpoint) {
			return nil, timeout(err)
		}
		usageErr = err
	}
	hc.Token = boardTok.Token
	d, err := hc.Fetch(ctx, now, picker.WantSeat(slots, machine))
	if err != nil {
		if usageErr != nil {
			return nil, usageErr
		}
		return nil, timeout(err)
	}
	return &d, nil
}

// nextExec starts the command (default claude) with CLAUDE_CONFIG_DIR set to the pick, or
// unset for the default view of ~/.claude. A drain pick also gets WY_FINISH_BY and
// WY_ACCOUNT_RESET (RFC 3339 UTC; owner Q4) and its instruction line on stderr.
func nextExec(e nextEnv, p picker.Pick, argv []string) error {
	if len(argv) == 0 {
		argv = []string{"claude"}
	}
	look := e.lookPath
	if look == nil {
		look = exec.LookPath
	}
	path, err := look(argv[0])
	if err != nil {
		return fmt.Errorf("cannot find %s: %w", argv[0], err)
	}
	run := e.exec
	if run == nil {
		run = execWithEnv
	}
	return run(path, argv, execEnv(e, p))
}

// execEnv is the environment of the command of --exec, after the pick's lines on stderr.
func execEnv(e nextEnv, p picker.Pick) []string {
	pick := p.Ranked
	environ := e.environ
	if environ == nil {
		environ = os.Environ
	}
	var env []string
	// Not the variables of a session this runs inside (its id, inbox token, ...): the lane is
	// a session of its own.
	for _, kv := range peerspkg.WithoutSessionEnv(environ(), true) {
		if !strings.HasPrefix(kv, "WY_FINISH_BY=") && !strings.HasPrefix(kv, "WY_ACCOUNT_RESET=") {
			env = append(env, kv)
		}
	}
	if !pick.Default {
		env = append(env, "CLAUDE_CONFIG_DIR="+pick.Dir)
	}
	if p.Drain {
		env = append(env, "WY_FINISH_BY="+p.FinishBy.UTC().Format(time.RFC3339), "WY_ACCOUNT_RESET="+p.Reset.UTC().Format(time.RFC3339))
	}
	fmt.Fprintln(e.stderr, "wy account next: "+picker.Line(pick))
	if h := p.Hint(); h != "" {
		fmt.Fprintln(e.stderr, "wy account next: "+h)
	}
	return env
}
