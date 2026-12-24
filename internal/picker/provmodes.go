package picker

import (
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/mraj602/watchyard/internal/config"
)

// providerCaps are the caps (percent of a window) that apply to a grok or agy account: the
// explicit next.accounts.<key>.cap_5h and cap_7d (less reserve_pct), else, for a protected
// account, the protected preset. Other modes have no cap here: a provider account is offered
// until its windows run out. 0 means no cap.
func providerCaps(p Policy) (cap5, cap7 float64) {
	pre := Presets[config.NextModeProtected]
	switch {
	case p.SetCap5h > 0:
		cap5 = max(1, p.SetCap5h-p.Reserve)
	case p.Protected():
		cap5 = max(1, pre.Cap5h-p.Reserve)
	}
	switch {
	case p.SetCap7d > 0:
		cap7 = max(1, p.SetCap7d-p.Reserve)
	case p.Protected():
		cap7 = max(1, pre.Cap7d-p.Reserve)
	}
	return cap5, cap7
}

// ProviderPick is the account chosen for a grok or agy job and why.
type ProviderPick struct {
	Account string // the label
	Key     string // what the provider's --account takes
	Why     string
}

// PickProviderAccount chooses which account of one provider takes a job (docs/providers.md,
// Picker settings). named is the account the caller asked for ("": choose). An off account is
// never chosen, named or not; a named account is otherwise taken as asked (protected too).
// Without a name: accounts that are usable and not off, the draining ones first, then the
// unprotected, then (only when no unprotected one is usable) the protected, each by most room.
func PickProviderAccount(alts []Alternative, provider, named string, now time.Time) (ProviderPick, error) {
	var mine []Alternative
	for _, a := range alts {
		if a.Provider == provider {
			mine = append(mine, a)
		}
	}
	if named != "" {
		for _, a := range mine {
			if a.Account != named && a.Key != named {
				continue
			}
			switch {
			case a.off:
				return ProviderPick{}, fmt.Errorf("%s/%s is off (next.accounts mode off): the owner keeps it out", provider, named)
			case !a.Usable:
				return ProviderPick{}, fmt.Errorf("%s/%s is not usable now: %s", provider, named, a.NotUsable)
			}
			return ProviderPick{Account: a.Account, Key: a.Key, Why: "named"}, nil
		}
		return ProviderPick{}, fmt.Errorf("no signed-in %s account %q", provider, named)
	}
	var cands []Alternative
	var why []string
	for _, a := range mine {
		switch {
		case a.off:
			why = append(why, a.Account+": off")
		case !a.Usable:
			why = append(why, a.Account+": "+a.NotUsable)
		default:
			cands = append(cands, a)
		}
	}
	if len(cands) == 0 {
		msg := "no " + provider + " account can take a job now"
		if len(why) > 0 {
			msg += " (" + strings.Join(why, "; ") + ")"
		}
		return ProviderPick{}, fmt.Errorf("%s", msg)
	}
	draining := func(a Alternative) bool { return a.DrainUntil != nil && a.DrainUntil.After(now) }
	tier := func(a Alternative) int {
		switch {
		case draining(a):
			return 0
		case !a.protected:
			return 1
		}
		return 2
	}
	sort.SliceStable(cands, func(i, j int) bool {
		if ti, tj := tier(cands[i]), tier(cands[j]); ti != tj {
			return ti < tj
		}
		return cands[i].room > cands[j].room
	})
	p := cands[0]
	reason := map[int]string{0: "draining", 1: "most room", 2: "protected, and no other " + provider + " account fits"}[tier(p)]
	if len(cands) == 1 && tier(p) == 1 {
		reason = "the only usable account"
	}
	return ProviderPick{Account: p.Account, Key: p.Key, Why: reason}, nil
}
