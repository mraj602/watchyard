package picker

import (
	"cmp"
	"fmt"
	"io"
	"sort"
	"strings"
	"time"
)

// NoLimitInfo is said of an account whose provider reports no plan window (Grok today):
// Watchyard's own spend estimate is never shown in its place.
const NoLimitInfo = "limit information not available; try running it to see"

// OfferGuidance is the one line said for the whole "Also available" section.
const OfferGuidance = "Prefer these for tasks that are simple, short, well-bounded or don't need Claude. " +
	"Pick a lighter model when the task is easy. Review the result."

// maxInlineModels: a longer model list is replaced by the command that lists them.
const maxInlineModels = 12

// OfferWindow is one plan limit of a non-Claude account that has a measured figure.
type OfferWindow struct {
	Group    string     `json:"group,omitempty"`
	Span     string     `json:"span"`
	UsedPct  float64    `json:"used_pct"`
	RoomPct  float64    `json:"room_pct"`
	ResetsAt *time.Time `json:"resets_at,omitempty"`
}

// OfferModel is one model of a provider; Usable is false when its quota group has no room.
type OfferModel struct {
	ID      string `json:"id"`
	Name    string `json:"name,omitempty"`
	Group   string `json:"quota_group,omitempty"`
	Default bool   `json:"default,omitempty"`
	Usable  bool   `json:"usable"`
}

// Alternative is one signed-in non-Claude account offered for simpler work. It is never
// auto-picked; `wy account next` only lists it.
type Alternative struct {
	Provider      string        `json:"provider"`
	Account       string        `json:"account"`
	SignedIn      bool          `json:"signed_in"`
	Usable        bool          `json:"usable"`
	NotUsable     string        `json:"not_usable,omitempty"`
	Kind          string        `json:"kind"`
	Windows       []OfferWindow `json:"windows"`
	LimitNote     string        `json:"limit_note,omitempty"`
	Models        []OfferModel  `json:"models"`
	ModelsCommand string        `json:"models_command"`
	RunCommand    string        `json:"run_command"`
	RecordWith    string        `json:"record_with"`
	Guidance      string        `json:"guidance"`
	// Mode is the account's picker mode when one was chosen (protected, aggressive, off, ...);
	// DrainUntil the owner's drain; Caps the caps that apply to its windows (docs/providers.md,
	// Picker settings); CapNote says why a cap that was set does not apply.
	Mode       string     `json:"mode,omitempty"`
	DrainUntil *time.Time `json:"drain_until,omitempty"`
	Caps       []OfferCap `json:"caps,omitempty"`
	CapNote    string     `json:"cap_note,omitempty"`
	Key        string     `json:"-"` // what --account takes (Account is the label)
	rank       Ranked     // for the kind definitions of --explain
	protected  bool
	off        bool
	room       float64 // the tightest room left (100 when no window is measured)
}

// OfferCap is a cap on one measured window. Projected is the 5-hour use after one more job
// of this account's usual size (0 when no job size is known).
type OfferCap struct {
	Group     string  `json:"group,omitempty"`
	Span      string  `json:"span"`
	CapPct    float64 `json:"cap_pct"`
	UsedPct   float64 `json:"used_pct"`
	Projected float64 `json:"projected_pct,omitempty"`
	Over      bool    `json:"over"`
}

// OfferInput is one signed-in provider account as read from `wy providers`.
type OfferInput struct {
	Provider, Account, Email string
	// Key is what the provider's --account takes; Account is the label shown. "": the same.
	Key          string
	SignedIn     bool
	Windows      []OfferWindowIn
	Models       []OfferModelIn
	DefaultModel string // config providers.<id>.default_model, when set
	// HubMode and HubDrain are the account's seat settings on the hub ("" / nil: none or the
	// hub was not read); SeatID is that seat's id.
	SeatID   string
	HubMode  string
	HubDrain *time.Time
	// JobPct is the usual 5-hour quota one job of this account uses, per quota group, in
	// percentage points (the median of its recent jobs' quota_pct); empty: unknown.
	JobPct map[string]float64
}

// OfferWindowIn is a provider window: Estimate windows (Watchyard's own sums) are dropped.
type OfferWindowIn struct {
	Group, Span string
	UsedPct     *float64
	ResetsAt    *time.Time
	Estimate    bool
}

// OfferModelIn is one model as the provider lists it.
type OfferModelIn struct {
	ID, Name, Group string
	Default, Hidden bool
}

// BuildAlternatives makes one entry per signed-in account, in provider then account order.
// kind is the --task-kind given ("" for none); kinds are the configured task kinds.
func BuildAlternatives(in []OfferInput, s Settings, kind string, kinds []string) []Alternative {
	out := []Alternative{}
	for _, a := range in {
		if !a.SignedIn {
			continue
		}
		cand := Candidate{Label: a.Account, Email: a.Email, SeatID: a.SeatID, HubMode: a.HubMode}
		if a.HubDrain != nil {
			cand.HubDrainUntil = *a.HubDrain
		}
		pol, _ := s.PolicyFor(cand)
		r := Ranked{Label: a.Account, LoggedIn: true, Mode: pol.Mode, ModeFrom: pol.ModeFrom, policy: pol, Kind: laneKind(pol), cand: cand}
		alt := Alternative{Provider: a.Provider, Account: a.Account, Key: cmp.Or(a.Key, a.Account), SignedIn: true, Usable: true,
			Kind: KindText(r), Windows: []OfferWindow{}, Models: []OfferModel{}, Guidance: OfferGuidance, rank: r,
			protected: pol.Protected(), off: pol.Off(), room: 100}
		if pol.ModeFrom != ModeFromNone {
			alt.Mode = pol.Mode
		}
		if !pol.DrainUntil.IsZero() && !pol.Off() {
			d := pol.DrainUntil
			alt.DrainUntil = &d
		}
		cap5, cap7 := providerCaps(pol)
		exhausted := map[string]bool{}
		capped := false
		groups, open := map[string]bool{}, false
		for _, w := range a.Windows {
			if w.Estimate || w.UsedPct == nil {
				continue
			}
			room := max(0, 100-*w.UsedPct)
			alt.Windows = append(alt.Windows, OfferWindow{Group: w.Group, Span: w.Span, UsedPct: *w.UsedPct, RoomPct: room, ResetsAt: w.ResetsAt})
			alt.room = min(alt.room, room)
			groups[w.Group] = true
			if room <= 0 {
				exhausted[w.Group] = true
			}
			c := cap7
			switch w.Span {
			case "5h":
				c = cap5
			case "weekly", "7d":
			default:
				c = 0
			}
			if c > 0 {
				oc := OfferCap{Group: w.Group, Span: w.Span, CapPct: c, UsedPct: *w.UsedPct}
				if w.Span == "5h" {
					oc.Projected = *w.UsedPct + a.JobPct[w.Group]
				}
				oc.Over = *w.UsedPct >= c || (oc.Projected > c)
				if oc.Projected == *w.UsedPct {
					oc.Projected = 0
				}
				alt.Caps = append(alt.Caps, oc)
				if oc.Over && !exhausted[w.Group] {
					exhausted[w.Group], capped = true, true
				}
			}
		}
		for g := range groups {
			open = open || !exhausted[g]
		}
		if len(alt.Windows) == 0 {
			alt.LimitNote = NoLimitInfo
			if pol.SetCap5h > 0 || pol.SetCap7d > 0 {
				alt.CapNote = "a cap is set but " + a.Provider + " has no plan window to cap"
			}
		} else if !open {
			alt.Usable = false
			alt.NotUsable = "no room left in any limit"
			if capped {
				alt.NotUsable = "at or projected over its cap in every limit"
			}
		}
		if pol.Off() {
			alt.Usable, alt.NotUsable = false, "off: the owner keeps it out; never offered"
		}
		for _, m := range a.Models {
			if m.Hidden {
				continue
			}
			def := m.Default || (a.DefaultModel != "" && m.ID == a.DefaultModel)
			alt.Models = append(alt.Models, OfferModel{ID: m.ID, Name: m.Name, Group: m.Group, Default: def, Usable: !exhausted[m.Group]})
		}
		sortLightFirst(alt.Models)
		alt.ModelsCommand = "wy providers --json (models under \"" + a.Provider + "\")"
		k := kind
		if k == "" {
			k = "<kind>"
		}
		switch a.Provider {
		case "agy":
			alt.RunCommand = "wy agy run --account " + alt.Key + " --model <id> --task-kind " + k + " \"<prompt>\"  (add --dir <folder>; --effort low|medium|high|xhigh|max; --yolo auto-approves tools)"
		case "codex":
			alt.RunCommand = "wy codex run --account " + alt.Key + " --model <id> --task-kind " + k + " \"<prompt>\"  (add --dir <folder>; --effort <level>; read-only: --sandbox workspace-write lets it edit, --yolo removes the sandbox and approvals)"
		default:
			alt.RunCommand = "wy " + a.Provider + " run --account " + alt.Key + " --model <id> --task-kind " + k + " \"<prompt>\"  (add --dir <folder>; --effort <level>; --yolo auto-approves tools)"
		}
		alt.RecordWith = "--task-kind " + k
		if kind == "" && len(kinds) > 0 {
			alt.RecordWith += " (one of: " + strings.Join(kinds, ", ") + ")"
		}
		if alt.off {
			alt.RunCommand, alt.RecordWith, alt.Models, alt.ModelsCommand = "", "", []OfferModel{}, ""
		}
		out = append(out, alt)
	}
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].Provider != out[j].Provider {
			return out[i].Provider < out[j].Provider
		}
		return naturalLess(out[i].Account, out[j].Account)
	})
	return out
}

// sortLightFirst orders models cheapest and fastest first where the id says so: "fast",
// "flash" and low efforts before the rest; otherwise the provider's order is kept.
func sortLightFirst(ms []OfferModel) {
	rank := func(m OfferModel) int {
		id := strings.ToLower(m.ID)
		r := 40
		switch {
		case strings.Contains(id, "flash") || strings.Contains(id, "fast"):
			r = 0
		}
		for i, e := range []string{"-low", "-medium", "-high", "-xhigh"} {
			if strings.HasSuffix(id, e) {
				r += i + 1
			}
		}
		return r
	}
	// models of one quota group stay together, in the order the groups first appear
	first := map[string]int{}
	for i, m := range ms {
		if _, ok := first[m.Group]; !ok {
			first[m.Group] = i
		}
	}
	sort.SliceStable(ms, func(i, j int) bool {
		if first[ms[i].Group] != first[ms[j].Group] {
			return first[ms[i].Group] < first[ms[j].Group]
		}
		return rank(ms[i]) < rank(ms[j])
	})
}

// WriteAlternatives prints the "Also available for simpler work" section. claudeFull, when
// not nil, is the time Claude frees up (no Claude account can take the session now); it is
// the zero time when none frees up at a known time. definitions adds the kind definitions
// (--explain).
func WriteAlternatives(w io.Writer, alts []Alternative, now time.Time, claudeFull *time.Time, claudeNone, definitions bool) {
	if len(alts) == 0 {
		return
	}
	switch {
	case claudeNone && claudeFull != nil:
		fmt.Fprintf(w, "Claude is full until %s; consider handing this to one of these (never picked automatically):\n", when(*claudeFull, now))
	case claudeNone:
		fmt.Fprintln(w, "Claude is full and frees up at no known time; consider handing this to one of these (never picked automatically):")
	default:
		fmt.Fprintln(w, "Also available for simpler work (never picked automatically):")
	}
	fmt.Fprintln(w, "  "+OfferGuidance)
	for _, a := range alts {
		writeAlternative(w, a, now, definitions)
	}
	if definitions {
		var rs []Ranked
		for _, a := range alts {
			rs = append(rs, a.rank)
		}
		for _, l := range kindLines(rs) {
			fmt.Fprintln(w, "  "+l)
		}
	}
}

// writeAlternative prints one account. The mode and cap detail lines (draining, protected,
// caps) are --explain only; the header's kind text and "not usable now" are always shown.
func writeAlternative(w io.Writer, a Alternative, now time.Time, explain bool) {
	state := "signed in"
	if !a.Usable {
		state += ", not usable now: " + a.NotUsable
	}
	fmt.Fprintf(w, "  %s/%s  %s  %s\n", a.Provider, a.Account, state, a.Kind)
	if a.off {
		return
	}
	if explain && a.DrainUntil != nil && a.DrainUntil.After(now) {
		fmt.Fprintf(w, "    draining until %s: preferred while it has room\n", when(*a.DrainUntil, now))
	}
	if explain && a.protected {
		fmt.Fprintln(w, "    protected: picked only when named (--account) or when no other "+a.Provider+" account fits")
	}
	for _, c := range a.Caps {
		if !explain {
			break
		}
		name := c.Span
		if c.Group != "" {
			name = c.Group + " " + c.Span
		}
		s := fmt.Sprintf("    cap %s: %.0f%% (%.0f%% used", name, c.CapPct, c.UsedPct)
		if c.Projected > 0 {
			s += fmt.Sprintf(", %.0f%% after one more job", c.Projected)
		}
		s += ")"
		if c.Over {
			s += " (over)"
		}
		fmt.Fprintln(w, s)
	}
	if explain && a.CapNote != "" {
		fmt.Fprintf(w, "    caps: %s\n", a.CapNote)
	}
	if a.LimitNote != "" {
		fmt.Fprintf(w, "    limits: %s\n", a.LimitNote)
	}
	for _, l := range a.Windows {
		name := l.Span
		if l.Group != "" {
			name = l.Group + " " + l.Span
		}
		s := fmt.Sprintf("    limit %s: %.0f%% left", name, l.RoomPct)
		if l.ResetsAt != nil {
			s += ", resets " + when(*l.ResetsAt, now)
		}
		if l.RoomPct <= 0 {
			s += " (no room)"
		}
		fmt.Fprintln(w, s)
	}
	if len(a.Models) > maxInlineModels {
		fmt.Fprintf(w, "    models (%d): list them with %s\n", len(a.Models), a.ModelsCommand)
	} else if len(a.Models) > 0 {
		var ms []string
		for _, m := range a.Models {
			s := m.ID
			if m.Default {
				s += " (default)"
			}
			if !m.Usable {
				s += " (no room)"
			}
			ms = append(ms, s)
		}
		fmt.Fprintf(w, "    models, lightest first where known: %s\n", strings.Join(ms, ", "))
	} else {
		fmt.Fprintf(w, "    models: list them with %s\n", a.ModelsCommand)
	}
	fmt.Fprintf(w, "    run: %s\n", a.RunCommand)
	fmt.Fprintf(w, "    record the job with %s\n", a.RecordWith)
}

// WriteProviderOffer prints what `wy account next --provider grok|agy` shows: that
// provider's entries only, and that it is never picked for you.
func WriteProviderOffer(w io.Writer, provider string, alts []Alternative, now time.Time, explain bool) {
	if len(alts) == 0 {
		fmt.Fprintf(w, "No signed-in %s account on this machine (wy providers shows the accounts).\n", provider)
		return
	}
	WriteAlternatives(w, alts, now, nil, false, explain)
	fmt.Fprintf(w, "%s is never picked for you: name it. `wy account next --provider %s --exec --task-kind <kind> [--model <id>] -- <prompt>` runs the job only when next.may_launch is true.\n", provider, provider)
}
