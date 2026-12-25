package main

import (
	"context"
	"fmt"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/mraj602/watchyard/internal/config"
	"github.com/mraj602/watchyard/internal/doctor"
	"github.com/mraj602/watchyard/internal/mover"
	"github.com/mraj602/watchyard/internal/record"
)

// trustAlertEvery: at most one trust notice per folder and account in this long.
const trustAlertEvery = 24 * time.Hour

// tildePath is dir with the home folder written ~.
func tildePath(home, dir string) string {
	if rest, ok := strings.CutPrefix(dir, home); ok && home != "" && (rest == "" || rest[0] == filepath.Separator) {
		return "~" + filepath.ToSlash(rest)
	}
	return dir
}

// trustAlert tells the owner when a session that needed a move was refused an account only
// because its folder is not trusted there (setup.md 8.6, Trust): one line in the pass's log and
// one notice, sent as the stale-data alert is, per folder and account per trustAlertEvery.
func (w *moveWorld) trustAlert(e moveEnv, cfg config.Config, st mover.State, r mover.Result) {
	now := e.now()
	var keys []string
	text := map[string]string{}
	for _, m := range r.Moves {
		l, ok := w.launch(m.Session)
		if !ok || m.Untrusted == "" {
			continue
		}
		key := m.Untrusted + "\n" + l.CWD
		if _, ok := text[key]; ok {
			continue
		}
		name := l.Name
		if name == "" {
			name = short(m.Session)
		}
		folder, account := tildePath(w.home, l.CWD), w.accLabel(m.Untrusted)
		then := "No account can take it, so it stays on " + w.accLabel(m.From)
		if m.To != "" {
			then = "It goes to " + w.accLabel(m.To) + " instead"
		}
		keys = append(keys, key)
		text[key] = fmt.Sprintf("Smart Account Switch could not use %s for %s: the folder %s is not trusted there. %s. To fix it, %s.",
			account, name, folder, then, mover.TrustAdvice(folder, account))
	}
	if len(keys) == 0 {
		return
	}
	o := moveOutFor(e.dirs, cfg, now)
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	for i, key := range st.TrustAlertDue(keys, now, trustAlertEvery) {
		fmt.Fprintln(e.stdout, "alert: "+text[key])
		if !o.ready() {
			continue
		}
		p := record.SwitchNoticePayload{Trigger: record.SwitchNoticeDigest, Episode: "trust:" + strconv.FormatInt(now.UnixMilli(), 10) + "." + strconv.Itoa(i),
			SinceAt: now.UTC().Format(time.RFC3339), Text: cutText(text[key])}
		if err := o.deliver(ctx, p, "Watchyard: trust a folder so sessions can move", "Smart Account Switch: a folder needs to be trusted on another account"); err != nil {
			fmt.Fprintln(e.stdout, "trust alert not sent: "+err.Error())
		}
	}
}

// failAlertAfter is the failures in a row after which the owner is told, once per session.
const failAlertAfter = 3

// failAlert tells the owner that a session's moves keep failing (setup.md 8.6, A move that
// fails): at the third failure in a row, once.
func (w *moveWorld) failAlert(e moveEnv, cfg config.Config, st mover.State, l mover.Launch) {
	now := e.now()
	n, last := failStreak(notAhead(mover.WithForks(st.LogAll(now.Add(-failMemory))), now), l.SessionID)
	if n < failAlertAfter || len(st.FailAlertDue([]string{l.SessionID}, now, 7*24*time.Hour)) == 0 {
		return
	}
	name := l.Name
	if name == "" {
		name = short(l.SessionID)
	}
	text := fmt.Sprintf("Smart Account Switch could not move %s %d times in a row. It waits longer after each try (next not before %s). See %s for the error, or move it by hand with wy move --force.",
		name, n, last.Add(failBar(n)).Local().Format("15:04"), tildePath(w.home, filepath.Join(st.Dir, "moves.jsonl")))
	fmt.Fprintln(e.stdout, "alert: "+text)
	o := moveOutFor(e.dirs, cfg, now)
	if !o.ready() {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	p := record.SwitchNoticePayload{Trigger: record.SwitchNoticeDigest, Episode: "fail:" + strconv.FormatInt(now.UnixMilli(), 10),
		SinceAt: now.UTC().Format(time.RFC3339), Text: cutText(text)}
	if err := o.deliver(ctx, p, "Watchyard: a session's move keeps failing", "Smart Account Switch: a session could not be moved"); err != nil {
		fmt.Fprintln(e.stdout, "failed-move alert not sent: "+err.Error())
	}
}

// untrustedFolders is `wy doctor`'s list: the folders of the live sessions the switch may
// move, per account it may use that does not trust them. It reads the state as a pass does,
// without the hub.
func untrustedFolders(e moveEnv) func() []doctor.UntrustedFolder {
	return func() []doctor.UntrustedFolder {
		w, err := e.world(true)
		if err != nil {
			return nil
		}
		var out []doctor.UntrustedFolder
		for _, a := range w.input.Accounts {
			if !a.LoggedIn || a.Off || a.Excluded {
				continue
			}
			for _, s := range w.input.Sessions {
				l, ok := w.launch(s.ID)
				if !ok || s.Pinned || !s.Movable || s.Barred[a.Key] != mover.Untrusted ||
					(w.input.Params.Orgs == mover.OrgsSame && mover.Org(s.Account) != a.Org()) {
					continue
				}
				out = append(out, doctor.UntrustedFolder{Folder: l.CWD, Account: w.accLabel(a.Key)})
			}
		}
		return out
	}
}
