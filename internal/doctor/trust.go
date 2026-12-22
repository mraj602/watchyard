package doctor

import (
	"fmt"
	"path/filepath"
	"slices"
	"sort"
	"strings"

	"github.com/mraj602/watchyard/internal/config"
	"github.com/mraj602/watchyard/internal/mover"
)

// UntrustedFolder is a live session's folder that an account the switch may use does not trust.
type UntrustedFolder struct {
	Folder  string
	Account string // label
}

// maxTrustFolders is how many folders one line names.
const maxTrustFolders = 4

// checkTrust adds one line per account that cannot take some live sessions because their folder
// is not trusted there (setup.md 8.6, Trust). Folders side by side are named by the folder above
// them, which covers them all once trusted; never the home folder or /.
func checkTrust(rep *Report, o Options, cfg config.Config) {
	if !cfg.Account.SmartSwitch || o.Untrusted == nil {
		return
	}
	byAccount := map[string][]string{}
	for _, g := range o.Untrusted() {
		if d := filepath.Clean(g.Folder); !slices.Contains(byAccount[g.Account], d) {
			byAccount[g.Account] = append(byAccount[g.Account], d)
		}
	}
	accounts := make([]string, 0, len(byAccount))
	for a := range byAccount {
		accounts = append(accounts, a)
	}
	sort.Strings(accounts)
	short := func(d string) string {
		if rest, ok := strings.CutPrefix(d, o.Home); ok && o.Home != "" && (rest == "" || rest[0] == filepath.Separator) {
			return "~" + filepath.ToSlash(rest)
		}
		return d
	}
	for _, a := range accounts {
		under := map[string]int{}
		for _, d := range byAccount[a] {
			under[filepath.Dir(d)]++
		}
		var names []string
		for _, d := range byAccount[a] {
			up := filepath.Dir(d)
			name := short(d)
			if under[up] > 1 && up != filepath.Clean(o.Home) && up != filepath.Dir(up) {
				name = fmt.Sprintf("%s (covers %d)", short(up), under[up])
			}
			if !slices.Contains(names, name) {
				names = append(names, name)
			}
		}
		sort.Strings(names)
		if n := len(names) - maxTrustFolders; n > 0 {
			names = append(names[:maxTrustFolders], fmt.Sprintf("and %d more", n))
		}
		rep.add(Check{Name: "trust", Level: Warn,
			Detail: a + " does not trust folders of live sessions, so Smart Account Switch cannot move them there: " + strings.Join(names, ", "),
			Fix:    mover.TrustAdvice("each of these folders", a)})
	}
}
