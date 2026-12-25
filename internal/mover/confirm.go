package mover

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"
)

// ConfirmWait is how long a move waits to see the resumed session go on; ConfirmMin how long
// it must have stayed up to count (a refused resume exits at once).
var (
	ConfirmWait = 45 * time.Second
	ConfirmMin  = 5 * time.Second
	// SlowStart is how long a move under `wy run` waits for a claude that is still running
	// but has not shown its session yet.
	SlowStart = 3 * time.Minute
)

// WrapperFallback: a `wy run` wrapper starts a moved session on its own account again only
// when its claude fails this soon.
const WrapperFallback = time.Minute

// Moved is what a move did.
type Moved struct {
	// Argv is the command line started on the new account.
	Argv []string
	// ResumedAs is the session id it runs under there when that is not its own.
	ResumedAs string
	Warn      string
}

// stoppedError is a failure after the session's process was stopped: it has to be started
// again somewhere.
type stoppedError struct{ error }

func (e stoppedError) Unwrap() error { return e.error }

// untoldError: the session moved, only its human was not told.
type untoldError struct{ error }

func (e untoldError) Unwrap() error { return e.error }

// started is what a launch left to watch.
type started struct {
	since time.Time
	exit  <-chan error // the command's end (print mode; nil: none to wait for)
	log   string
	off   int64    // the log's size before the launch
	size  int64    // the transcript's size on the destination before the launch
	tty   string   // a plain terminal that was told where the session went
	argv  []string // what a wy run wrapper was told to start
}

// wrapperHost is a Host that can tell what a `wy run` wrapper is running (Sys; test hosts
// may not).
type wrapperHost interface {
	// WrapperChild is the command line of the wrapper's child, when that child is alive.
	WrapperChild(wrapper int) ([]string, bool)
}

// stillStarting: the wrapper's claude is the one this move started, and it is running.
func stillStarting(h Host, l Launch, s started) bool {
	return l.Kind == KindWrapped && wrapperRuns(h, l.Wrapper, s.argv)
}

// wrapperRuns: the wrapper's child was started with argv and is running.
func wrapperRuns(h Host, wrapper int, argv []string) bool {
	wh, ok := h.(wrapperHost)
	if !ok || len(argv) == 0 {
		return false
	}
	got, alive := wh.WrapperChild(wrapper)
	return alive && slices.Equal(got, argv)
}

// refusals are the lines claude prints when it will not resume a session.
var refusals = []string{"Failed to resume session", "Workspace not trusted", "No conversation found with session ID"}

// copyRe is claude --bg saying it started a copy instead of continuing the session.
var copyRe = regexp.MustCompile(`started a copy as ([0-9a-f]{8})\b`)

// copyOf is the short id of the copy a background launch started ("" none).
func copyOf(out string) string {
	if m := copyRe.FindStringSubmatch(out); m != nil {
		return m[1]
	}
	return ""
}

var emailRe = regexp.MustCompile(`[A-Za-z0-9._%+-]+@[A-Za-z0-9.-]+`)

// refusal is the refusal line in a launch's output ("" none), without the account it names.
func refusal(out string) string {
	for _, line := range strings.Split(out, "\n") {
		line = strings.TrimPrefix(strings.TrimSpace(line), "Error: ")
		for _, r := range refusals {
			if strings.HasPrefix(line, r) {
				line, _, _ = strings.Cut(line, ", and this run would send")
				return clean(line)
			}
		}
	}
	return ""
}

// clean is a reason fit for the move log: no email addresses, at most 300 bytes.
func clean(s string) string {
	s = emailRe.ReplaceAllString(strings.TrimSpace(s), "<email>")
	if len(s) > 300 {
		s = strings.ToValidUTF8(s[len(s)-300:], "")
	}
	return s
}

// logSince is what was written to log after offset off (at most the last 64 KiB).
func logSince(log string, off int64) string {
	if log == "" {
		return ""
	}
	f, err := os.Open(log)
	if err != nil {
		return ""
	}
	defer f.Close()
	if fi, err := f.Stat(); err == nil && fi.Size()-off > 64<<10 {
		off = fi.Size() - 64<<10
	}
	if _, err := f.Seek(off, io.SeekStart); err != nil {
		return ""
	}
	b, _ := io.ReadAll(io.LimitReader(f, 64<<10))
	return string(b)
}

func fileSize(path string) int64 {
	fi, err := os.Stat(path)
	if err != nil {
		return 0
	}
	return fi.Size()
}

// TranscriptSize is the size of session sid's transcript under config folder dir (0: none).
func TranscriptSize(dir, sid string) int64 {
	if !sidRe.MatchString(sid) {
		return 0
	}
	return fileSize(newest(filepath.Join(dir, "projects", "*", sid+".jsonl")))
}

// confirm watches the session l was started as on t until it is seen going on (setup.md 8.6,
// Confirmed): nil, or why it did not.
func confirm(h Host, l Launch, t Target, s started, m *Moved) error {
	grew := func() bool { return TranscriptSize(t.Dir, l.SessionID) > s.size }
	out := func() string { return logSince(s.log, s.off) }
	switch l.Kind {
	case KindHeadless:
		exit := s.exit
		for deadline := s.since.Add(ConfirmWait); ; time.Sleep(100 * time.Millisecond) {
			g := grew()
			if why := refusal(out()); why != "" && !g {
				return errors.New(why)
			}
			select {
			case err := <-exit:
				if err != nil {
					return launchError{fmt.Sprintf("claude ended (%v)", err), clean(out())}
				}
				if g {
					return nil
				}
				// A launcher that hands the session on and exits: wait to see it.
				exit, s.exit = nil, closedExit
			default:
			}
			handed := s.exit == closedExit
			switch {
			case handed && (grew() || h.Resumed(l, t.Dir, s.since) != ""):
				return nil
			case g && !handed && time.Since(s.since) >= ConfirmMin:
				return nil
			case !time.Now().Before(deadline):
				if handed {
					return errors.New("claude ended at once without writing to the session")
				}
				return nil // still running, nothing refused
			}
		}
	case KindBackground, KindTerminal:
		if why := refusal(out()); why != "" {
			return errors.New(why)
		}
		// A copy goes on under its own id: that is the one to see.
		want, fork := l, copyOf(out())
		if fork != "" {
			want.SessionID = fork
		}
		// A loaded machine takes its time: never less than ConfirmWait since the launch.
		deadline := time.Now().Add(ResumeSeen)
		if d := s.since.Add(ConfirmWait); d.After(deadline) {
			deadline = d
		}
		id := awaitResumed(h, want, t, s.since, deadline)
		if id == "" {
			if fork != "" || !grew() {
				return launchError{"the resumed session did not appear", clean(out())}
			}
			m.Warn = "resumed session not seen on " + t.Label + "; see " + s.log
			return nil
		}
		time.Sleep(ConfirmMin)
		if h.Resumed(want, t.Dir, s.since) == "" {
			return launchError{"the resumed session ended at once", clean(out())}
		}
		if id != l.SessionID {
			m.ResumedAs = id
		}
		if fork != "" {
			m.Warn = "claude started a copy (" + fork + ") instead of continuing the session: the copy goes on"
		}
		return nil
	default: // a tmux pane or a wy run terminal
		for deadline := s.since.Add(ConfirmWait); ; time.Sleep(250 * time.Millisecond) {
			if h.Resumed(l, t.Dir, s.since) != "" {
				time.Sleep(ConfirmMin)
				id := h.Resumed(l, t.Dir, s.since)
				if id == "" {
					return errors.New("the resumed session ended at once")
				}
				if id != l.SessionID {
					m.ResumedAs = id
				}
				return nil
			}
			if !time.Now().Before(deadline) {
				// A wrapped claude that still runs has not failed: a slow start (a loaded
				// machine, a long transcript) is not a failed move.
				if stillStarting(h, l, s) {
					if time.Since(s.since) < SlowStart {
						continue
					}
					m.Warn = "resumed session not seen on " + t.Label + " yet; its claude is still running"
					return nil
				}
				if grew() {
					m.Warn = "resumed session not seen on " + t.Label
					return nil
				}
				return errors.New("the resumed session did not start")
			}
		}
	}
}

// closedExit marks a launch command that ended well before its session was seen.
var closedExit = make(<-chan error)

// Back is where a session goes back to when its move fails: its own account.
type Back struct {
	Target
	// Note is what the session is told there; Message what its human sees; AllowSwitch as
	// Launch's, for its own account.
	Note, Message string
	AllowSwitch   bool
}

// Relocate moves l to t and confirms that it goes on there. When it does not, the session is
// started again on back (its own account), so none is left dead; the error says both.
func Relocate(h Host, l Launch, t Target, back Back, template, note, log string) (Moved, error) {
	var m Moved
	var fallback *RunOrder
	bl := l
	bl.AllowSwitch, bl.Message = back.AllowSwitch, back.Message
	if bl.AllowSwitch && bl.Kind == KindHeadless {
		bl.AllowSwitch = h.KnowsSwitchFlag(bl)
	}
	if l.Kind == KindWrapped {
		// Only the wrapper can start it again in its terminal.
		fallback = &RunOrder{SessionID: l.SessionID, ConfigDir: back.Dir, Argv: Command(template, back.Target, ResumeArgs(bl, back.Note)), Message: back.Message}
	}
	argv, s, err := execute(h, l, t, template, note, log, fallback)
	m.Argv = argv
	var se stoppedError
	var untold untoldError
	if errors.As(err, &untold) {
		m.Warn, err = untold.Error(), nil
	}
	if err != nil && !errors.As(err, &se) {
		return m, err // nothing was stopped
	}
	if err == nil {
		err = confirm(h, l, t, s, &m)
	} else {
		// The refusal says why better than the exit status; the hand-start advice is for a
		// session nobody starts again.
		if why := refusal(logSince(s.log, s.off)); why != "" {
			err = errors.New(why)
		} else {
			msg, _, _ := strings.Cut(err.Error(), byHand)
			msg, _, _ = strings.Cut(msg, copyByHand)
			err = errors.New(msg)
		}
	}
	if l.Kind == KindTmux {
		defer func() { _ = h.Tmux("set-option", "-p", "-u", "-t", l.Pane, "remain-on-exit") }()
	}
	if err == nil {
		return m, nil
	}
	// What stays on this machine (ErrorForHub) goes last: the command line, the output.
	reason, out := splitPrinted(err)
	why := fmt.Sprintf("resume on %s failed: %s", t.Label, reason)
	if l.Kind == KindWrapped {
		return m, wrappedFailure(h, l, s, fallback, why, back.Label, out)
	}
	if fork := copyOf(logSince(s.log, s.off)); fork != "" && (l.Kind == KindBackground || l.Kind == KindTerminal) {
		stopCopies(h, t.Dir, fork, l.PID)
	}
	bl.SavedJob = hasSavedJob(back.Dir, bl.SessionID)
	if rerr := restore(h, bl, t, back, s, template, log); rerr != nil {
		cmd := Command(template, back.Target, ResumeArgs(bl, back.Note))
		rwhy, rout := splitPrinted(rerr)
		return m, fmt.Errorf("%s; it could not be started again on %s: %s"+byHand+"cd %s && %s)%s%s", why, back.Label, rwhy, Shell([]string{l.CWD}), Shell(cmd), out, rout)
	}
	if s.tty != "" && back.Message != "" {
		_ = h.WriteTTY(s.tty, back.Message)
	}
	return m, fmt.Errorf("%s"+startedAgain+"%s%s", why, back.Label, out)
}

// wrappedFailure is the error of a failed move under `wy run`: whether the wrapper starts the
// session on its own account (label) again, or its claude ended too late for that.
func wrappedFailure(h Host, l Launch, s started, fallback *RunOrder, why, label, out string) error {
	if time.Since(s.since) >= WrapperFallback && !wrapperRuns(h, l.Wrapper, fallback.Argv) {
		return fmt.Errorf("%s; it ended too late for its wy run wrapper to start it again"+byHand+"cd %s && %s)%s", why, Shell([]string{l.CWD}), Shell(fallback.Argv), out)
	}
	return fmt.Errorf("%s; its wy run wrapper starts it again on %s if claude ended%s", why, label, out)
}

// startedAgain is in the error of a failed move whose session runs on its own account again.
const startedAgain = "; started again on "

// splitPrinted is err's reason, and the output it carries as the end of an error ("" none).
func splitPrinted(err error) (why, out string) {
	why, out, ok := strings.Cut(err.Error(), printed)
	if ok {
		out = printed + clean(strings.TrimSuffix(out, ")")) + ")"
	}
	return clean(why), out
}

// restore starts l (stopped by a move to t that failed) on its own account again, after
// making sure nothing of it runs on t. on is the launch there.
func restore(h Host, l Launch, t Target, back Back, on started, template, log string) error {
	h.EndLaunch(log) // a slow one would start the session a second time
	if l.Kind == KindBackground || l.Kind == KindTerminal {
		stopCopies(h, t.Dir, l.SessionID, l.PID)
	} else {
		for _, pid := range h.Copies(t.Dir, l.SessionID, l.PID) {
			_ = h.Kill(pid)
		}
	}
	if l.Kind == KindTmux || l.Kind == KindHeadless {
		for i := 0; i < 40 && len(h.Copies(t.Dir, l.SessionID, l.PID)) > 0; i++ {
			time.Sleep(50 * time.Millisecond)
		}
	}
	if cs := h.Copies(t.Dir, l.SessionID, l.PID); len(cs) > 0 {
		return fmt.Errorf("it still runs there (pid %d)", cs[0])
	}
	if !on.since.IsZero() && TranscriptSize(t.Dir, l.SessionID) > on.size {
		// It got somewhere there before it ended: its own account's transcript lacks that.
		// Not copied: it goes on from what it had.
		from := l
		from.Slot = t.Dir
		_ = h.Carry(from, back.Dir)
	}
	argv := Command(template, back.Target, ResumeArgs(l, back.Note))
	s := started{since: time.Now(), log: log, off: fileSize(log), size: TranscriptSize(back.Dir, l.SessionID)}
	switch l.Kind {
	case KindTmux:
		if !l.MidTurn {
			if err := h.Note(l.SessionID, back.Note); err != nil {
				return fmt.Errorf("move note: %w", err)
			}
		}
		if err := respawn(h, l, argv); err != nil {
			return err
		}
	case KindHeadless:
		exit, err := h.Start(l.CWD, ClaudeArgv(argv), log)
		if err != nil {
			return err
		}
		s.exit = exit
	default:
		if err := h.StartWait(l.CWD, ClaudeArgv(argv), log, LaunchWait); err != nil {
			return err
		}
	}
	var m Moved
	return confirm(h, l, back.Target, s, &m)
}

// respawn starts argv in l's tmux pane, its message above it.
func respawn(h Host, l Launch, argv []string) error {
	cmd := Shell(argv)
	if l.Message != "" {
		// The human sees where it went in the same pane: for a few seconds before claude
		// takes the screen (its alternate screen), and again when it ends.
		cmd = "printf '\\n%s\\n\\n' " + Shell([]string{l.Message}) + "; sleep 4; " + cmd
	}
	return h.Tmux("respawn-pane", "-k", "-t", l.Pane, "-c", tmuxLiteral(l.CWD), "bash -ic "+Shell([]string{cmd}))
}
