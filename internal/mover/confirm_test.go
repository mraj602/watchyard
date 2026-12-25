package mover

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// scriptHost is a destination that behaves as told: what each launch writes to the log, how
// it ends and whether the session shows up.
type scriptHost struct {
	fakeHost
	out      []string // per launch: log output
	exit     []error  // per launch: how the command ended (nil entry with ends: exit 0)
	ends     []bool   // per launch: the command ended
	launches []string
	seen     string // the id Resumed reports
}

func (h *scriptHost) launch(argv []string, log string) (<-chan error, error) {
	n := len(h.launches)
	h.launches = append(h.launches, strings.Join(argv, " "))
	if n < len(h.out) {
		f, err := os.OpenFile(log, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
		if err != nil {
			return nil, err
		}
		_, _ = f.WriteString(h.out[n])
		_ = f.Close()
	}
	ch := make(chan error, 1)
	if n < len(h.ends) && h.ends[n] {
		ch <- h.exit[n]
	}
	return ch, nil
}
func (h *scriptHost) Start(dir string, argv []string, log string) (<-chan error, error) {
	return h.launch(argv, log)
}
func (h *scriptHost) StartWait(dir string, argv []string, log string, _ time.Duration) error {
	ch, err := h.launch(argv, log)
	if err != nil {
		return err
	}
	select {
	case err := <-ch:
		return err
	default:
		return nil
	}
}
func (h *scriptHost) Resumed(Launch, string, time.Time) string {
	// The destination's first launch shows up only when told; the source's always does.
	if len(h.launches) > 1 {
		return "s1"
	}
	return h.seen
}

func TestRelocate(t *testing.T) {
	defer func(a, b, c, d time.Duration) { Settle, AfterWatch, ConfirmWait, ConfirmMin = a, b, c, d }(Settle, AfterWatch, ConfirmWait, ConfirmMin)
	Settle, AfterWatch, ConfirmWait, ConfirmMin = 0, 0, 50*time.Millisecond, 0
	defer func(a, b time.Duration) { ResumeSeen, StopWait = a, b }(ResumeSeen, StopWait)
	ResumeSeen, StopWait = 0, 0
	refused := "Failed to resume session: This session was started with another account, and this run would send its history using a.b@example.test (Org), whose...\n"
	exit1 := errors.New("exit status 1")
	for _, c := range []struct {
		name string
		kind Kind
		h    scriptHost
		want string // in the error ("" success)
	}{
		{"headless success", KindHeadless, scriptHost{}, ""},
		{"headless refusal", KindHeadless, scriptHost{out: []string{refused}, ends: []bool{true}, exit: []error{exit1}}, "another account"},
		{"headless instant exit", KindHeadless, scriptHost{ends: []bool{true}, exit: []error{nil}}, "ended at once"},
		{"headless not trusted", KindHeadless, scriptHost{out: []string{"Error: Workspace not trusted\n"}, ends: []bool{true}, exit: []error{exit1}}, "Workspace not trusted"},
		{"background success", KindBackground, scriptHost{seen: "s1"}, ""},
		{"background not trusted", KindBackground, scriptHost{out: []string{"Workspace not trusted\n"}, ends: []bool{true}, exit: []error{exit1}}, "Workspace not trusted"},
		{"background never seen", KindBackground, scriptHost{}, "did not appear"},
		{"tmux success", KindTmux, scriptHost{seen: "s1"}, ""},
	} {
		h := c.h
		if c.kind == KindTmux {
			h.seen = "s1"
		}
		src, dst := t.TempDir(), t.TempDir()
		log := filepath.Join(t.TempDir(), "log")
		l := Launch{PID: 42, SessionID: "s1", Slot: src, CWD: "/w", Pane: "%5", Kind: c.kind}
		back := Back{Target: Target{Label: "claude-1", Dir: src}, Note: "back"}
		_, err := Relocate(&h, l, Target{Label: "claude-2", Dir: dst}, back, "", "note", log)
		if c.want == "" {
			if err != nil || (c.kind != KindTmux && len(h.launches) != 1) {
				t.Errorf("%s: %v %q", c.name, err, h.launches)
			}
			continue
		}
		if err == nil || !strings.Contains(err.Error(), c.want) || !strings.Contains(err.Error(), "started again on claude-1") {
			t.Errorf("%s: error %v", c.name, err)
			continue
		}
		if strings.Contains(err.Error(), "example.test") {
			t.Errorf("%s: an address in the reason: %v", c.name, err)
		}
		if len(h.launches) != 2 || !strings.Contains(h.launches[1], "CLAUDE_CONFIG_DIR="+src) {
			t.Errorf("%s: not restarted on the source: %q", c.name, h.launches)
		}
	}
}

// A plain terminal that was told the session went away is told when it did not.
func TestRelocateTerminalToldBack(t *testing.T) {
	defer func(c, m, r time.Duration) { ConfirmWait, ConfirmMin, ResumeSeen = c, m, r }(ConfirmWait, ConfirmMin, ResumeSeen)
	ConfirmWait, ConfirmMin, ResumeSeen = 0, 0, 0
	h := &ttyHost{}
	l := Launch{PID: 42, SessionID: "s1", Slot: t.TempDir(), CWD: "/w", Kind: KindTerminal, Message: "moved"}
	back := Back{Target: Target{Label: "claude-1", Dir: l.Slot}, Note: "back", Message: "it goes on here"}
	_, err := Relocate(h, l, Target{Label: "claude-2", Dir: t.TempDir()}, back, "", "n", filepath.Join(t.TempDir(), "log"))
	if err == nil || strings.Join(h.told, "|") != "moved|it goes on here" {
		t.Fatalf("%v %q", err, h.told)
	}
}

type ttyHost struct {
	scriptHost
	told []string
}

func (h *ttyHost) WriteTTY(_, text string) error {
	h.told = append(h.told, text)
	return nil
}

// copyHost reports the copy claude --bg started, and nothing else.
type copyHost struct {
	scriptHost
	copyID string
}

func (h *copyHost) Resumed(l Launch, _ string, _ time.Time) string {
	if h.copyID != "" && strings.HasPrefix(h.copyID, l.SessionID) {
		return h.copyID
	}
	if len(h.launches) > 1 {
		return l.SessionID
	}
	return ""
}

func TestBackgroundResume(t *testing.T) {
	defer func(a, b, c, d time.Duration) { Settle, AfterWatch, ConfirmWait, ConfirmMin = a, b, c, d }(Settle, AfterWatch, ConfirmWait, ConfirmMin)
	Settle, AfterWatch, ConfirmWait, ConfirmMin = 0, 0, 0, 0
	defer func(a, b time.Duration) { ResumeSeen, StopWait = a, b }(ResumeSeen, StopWait)
	ResumeSeen, StopWait = 0, 0
	sid := "04ae92f2-e355-4423-86cc-51b5df9bdeeb"
	copyID := "480a731f-0000-4000-8000-000000000000"
	note := "note: background session 04ae92f2 keeps its own saved options, so the flags you passed started a copy as 480a731f. Without flags, the same command continues 04ae92f2 itself.\n"
	src, dst := t.TempDir(), t.TempDir()
	l := Launch{PID: 42, SessionID: sid, Slot: src, CWD: "/w", Kind: KindBackground, Name: "lane", Argv: []string{"--model", "opus"}}
	back := Back{Target: Target{Label: "claude-1", Dir: src}, Note: "back"}

	// No saved job there: the flags go with it; a copy, if claude makes one, is followed.
	h := &copyHost{scriptHost: scriptHost{out: []string{note}}, copyID: copyID}
	m, err := Relocate(h, l, Target{Label: "claude-2", Dir: dst}, back, "", "n", filepath.Join(t.TempDir(), "log"))
	if err != nil || m.ResumedAs != copyID || !strings.Contains(m.Warn, "copy") || !strings.Contains(h.launches[0], "--model opus") {
		t.Fatalf("copy: %+v %v %q", m, err, h.launches)
	}
	// The copy does not come up: back to the source.
	h = &copyHost{scriptHost: scriptHost{out: []string{note}}}
	if _, err := Relocate(h, l, Target{Label: "claude-2", Dir: dst}, back, "", "n", filepath.Join(t.TempDir(), "log")); err == nil || len(h.launches) != 2 {
		t.Fatalf("dead copy: %v %q", err, h.launches)
	}
	// The destination keeps the job: resumed without flags, which continues it.
	job := filepath.Join(dst, "jobs", sid[:8], "state.json")
	if err := os.MkdirAll(filepath.Dir(job), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(job, []byte("{}"), 0o600); err != nil {
		t.Fatal(err)
	}
	h = &copyHost{copyID: sid}
	if _, err := Relocate(h, l, Target{Label: "claude-2", Dir: dst}, back, "", "n", filepath.Join(t.TempDir(), "log")); err != nil {
		t.Fatal(err)
	}
	want := "env CLAUDE_CONFIG_DIR=" + dst + " claude --resume " + sid + " --bg n" + PromptTail
	if len(h.launches) != 1 || h.launches[0] != want {
		t.Fatalf("saved job: %q", h.launches)
	}
}

// lateHost works on the destination for a moment and then fails; its files are real.
type lateHost struct {
	scriptHost
	dst   string
	ended []string
}

func (h *lateHost) Start(dir string, argv []string, log string) (<-chan error, error) {
	if len(h.launches) == 0 {
		f, err := os.OpenFile(filepath.Join(h.dst, "projects", "-w", "s1.jsonl"), os.O_WRONLY|os.O_APPEND, 0o600)
		if err != nil {
			return nil, err
		}
		_, _ = f.WriteString("work done there\n")
		_ = f.Close()
	}
	return h.launch(argv, log)
}
func (h *lateHost) Carry(l Launch, to string) error { return CarryTranscript(l.Slot, to, l.SessionID) }
func (h *lateHost) EndLaunch(log string)            { h.ended = append(h.ended, log) }

// A session that got on with its work on the new account before it failed there goes on from
// that work, not from before the move, and a launch still running there is ended first.
func TestRelocateCarriesBack(t *testing.T) {
	defer func(a, b time.Duration) { ConfirmWait, ConfirmMin = a, b }(ConfirmWait, ConfirmMin)
	ConfirmWait, ConfirmMin = 50*time.Millisecond, time.Second
	src, dst := t.TempDir(), t.TempDir()
	write(t, filepath.Join(src, "projects", "-w", "s1.jsonl"), "before\n")
	h := &lateHost{dst: dst, scriptHost: scriptHost{ends: []bool{true}, exit: []error{errors.New("exit status 1")}}}
	l := Launch{PID: 42, SessionID: "s1", Slot: src, CWD: "/w", Kind: KindHeadless}
	_, err := Relocate(h, l, Target{Label: "claude-2", Dir: dst}, Back{Target: Target{Label: "claude-1", Dir: src}}, "", "n", filepath.Join(t.TempDir(), "log"))
	if err == nil || !strings.Contains(err.Error(), "started again on claude-1") || len(h.ended) != 1 {
		t.Fatalf("%v, ended %q", err, h.ended)
	}
	if b, _ := os.ReadFile(filepath.Join(src, "projects", "-w", "s1.jsonl")); string(b) != "before\nwork done there\n" {
		t.Fatalf("transcript on its own account: %q", b)
	}
}

// A copy that comes up on the destination after its move was given up is stopped; the session
// started again on its own account is left alone.
func TestReapAfterFailedMove(t *testing.T) {
	st, now := State{Dir: t.TempDir()}, time.Now()
	e := LogEntry{At: now, SessionID: "s1", Kind: KindTerminal, FromDir: "/h/.claude-1", ToDir: "/h/.claude-2",
		Error: "resume on claude-2 failed: the resumed session did not appear; started again on claude-1"}
	if err := st.Append(e); err != nil {
		t.Fatal(err)
	}
	h := &fakeHost{copyUntil: 1}
	if got := Reap(h, st, now); len(got) != 1 || got[0].FromDir != "/h/.claude-2" || strings.Contains(strings.Join(h.calls, "|"), ".claude-1") {
		t.Fatalf("%+v %q", got, h.calls)
	}
	e.Error = "pid 42 is no longer the session"
	st = State{Dir: t.TempDir()}
	if err := st.Append(e); err != nil {
		t.Fatal(err)
	}
	h = &fakeHost{copyUntil: 1}
	if got := Reap(h, st, now); len(got) != 0 {
		t.Fatalf("%+v", got)
	}
}

// slowWrapper is a wy run terminal whose claude shows its session late.
type slowWrapper struct {
	scriptHost
	order []string
	after int // Resumed answers after this many calls
	alive bool
	calls int
}

func (h *slowWrapper) Order(_ int, o RunOrder) error     { h.order = o.Argv; return nil }
func (h *slowWrapper) WrapperChild(int) ([]string, bool) { return h.order, h.alive }
func (h *slowWrapper) Resumed(Launch, string, time.Time) string {
	h.calls++
	if h.after > 0 && h.calls > h.after {
		return "s1"
	}
	return ""
}

// A wrapped claude slower than ConfirmWait that is still running is not a failed move.
func TestWrappedSlowStartIsNotFailed(t *testing.T) {
	defer func(a, b, c time.Duration) { ConfirmWait, ConfirmMin, SlowStart = a, b, c }(ConfirmWait, ConfirmMin, SlowStart)
	ConfirmWait, ConfirmMin, SlowStart = 0, 0, 5*time.Second
	move := func(h *slowWrapper) (Moved, error) {
		l := Launch{PID: 42, SessionID: "s1", Slot: t.TempDir(), CWD: "/w", Kind: KindWrapped, Wrapper: 7}
		return Relocate(h, l, Target{Label: "claude-2", Dir: t.TempDir()}, Back{Target: Target{Label: "claude-1", Dir: l.Slot}}, "", "n", filepath.Join(t.TempDir(), "log"))
	}
	if m, err := move(&slowWrapper{alive: true, after: 2}); err != nil || m.Warn != "" {
		t.Fatalf("slow start: %v %+v", err, m)
	}
	SlowStart = 300 * time.Millisecond
	if m, err := move(&slowWrapper{alive: true}); err != nil || !strings.Contains(m.Warn, "still running") {
		t.Fatalf("still starting: %v %+v", err, m)
	}
	// Its claude ended: failed, as before.
	if _, err := move(&slowWrapper{}); err == nil {
		t.Fatal("a claude that ended was taken as moved")
	}
}

// A wrapped claude that ends after the wrapper's minute is not started again: the error says
// so and how to do it by hand, unless the wrapper did start it on its own account.
func TestWrappedLateEndSaysSo(t *testing.T) {
	l := Launch{PID: 42, SessionID: "s1", Slot: "/a", CWD: "/w", Kind: KindWrapped, Wrapper: 7}
	back := &RunOrder{Argv: []string{"claude", "--resume", "s1"}}
	late, soon := time.Now().Add(-2*WrapperFallback), time.Now()
	msg := func(h *slowWrapper, since time.Time) string {
		return wrappedFailure(h, l, started{since: since}, back, "failed", "claude-1", "").Error()
	}
	if s := msg(&slowWrapper{}, late); !strings.Contains(s, "too late") || !strings.Contains(s, byHand) || strings.Contains(ErrorForHub(s), "--resume") {
		t.Errorf("late: %q", s)
	}
	if s := msg(&slowWrapper{}, soon); !strings.Contains(s, "wrapper starts it again on claude-1") {
		t.Errorf("soon: %q", s)
	}
	if s := msg(&slowWrapper{order: back.Argv, alive: true}, late); strings.Contains(s, "too late") {
		t.Errorf("started again: %q", s)
	}
}
