package api_test

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/mraj602/watchyard/internal/jobs"
	"github.com/mraj602/watchyard/internal/provider"
	"github.com/mraj602/watchyard/internal/record"
)

func providerUsage(t *testing.T, machine string, at time.Time, p record.ProviderUsagePayload, id string) []byte {
	t.Helper()
	r, err := record.NewProviderUsage(record.Meta{Machine: machine, Client: "wy/0.0.0-test", Now: at},
		record.ProviderSeat(p.Provider, id), p)
	if err != nil {
		t.Fatal(err)
	}
	b, err := r.Encode()
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func jobOutcome(t *testing.T, machine string, at time.Time, o jobs.Outcome) []byte {
	t.Helper()
	raw, _ := json.Marshal(o)
	r, err := record.NewJobOutcome(record.Meta{Machine: machine, Client: "wy/0.0.0-test", Now: at}, raw)
	if err != nil {
		t.Fatal(err)
	}
	b, err := r.Encode()
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func TestProviderSeatsInAccountsAndUsage(t *testing.T) {
	h := startHub(t, "")
	machine := h.token("machine")
	phone := h.token("phone")
	now := time.Now().UTC().Truncate(time.Millisecond)
	pct, reset := 40.0, now.Add(3*time.Hour)
	agy := record.ProviderUsagePayload{Provider: "agy", Account: "default", Label: "agy home", OpenURL: "https://example.test/usage",
		Models: []provider.Model{{ID: "gemini-3-pro", Name: "Gemini 3 Pro", QuotaGroup: "gemini"}},
		Reading: &provider.Reading{Known: true, Source: "agy-cli", At: now,
			Windows: []provider.Window{{Key: "agy.gemini.5h", Group: "gemini", Span: "5h", UsedPct: &pct, ResetsAt: &reset}}}}
	grok := record.ProviderUsagePayload{Provider: "grok", Account: "default",
		Reading: &provider.Reading{Known: false, At: now, Note: "usage is not reported by this plan",
			Windows: []provider.Window{{Key: "grok.local.7d", Span: "7d", Estimate: true}}}}
	if rep := h.ingest(machine, providerUsage(t, h.machine, now, agy, "u00000000000000a1"),
		providerUsage(t, h.machine, now, grok, "u00000000000000b2")); len(rep.Rejected) != 0 {
		t.Fatalf("rejected: %+v", rep)
	}

	var acc struct {
		Accounts []struct {
			Account     string            `json:"account"`
			Org         string            `json:"org"`
			Provider    string            `json:"provider"`
			OpenURL     *string           `json:"open_url"`
			Models      []json.RawMessage `json:"models"`
			ReadingNote *string           `json:"reading_note"`
			Windows     []struct {
				Key      string     `json:"key"`
				Label    *string    `json:"label"`
				UsedPct  *float64   `json:"used_pct"`
				Unused   *float64   `json:"unused_pct"`
				Source   string     `json:"source"`
				State    string     `json:"state"`
				Group    *string    `json:"group"`
				Estimate bool       `json:"estimate"`
				ResetsAt *time.Time `json:"resets_at"`
			} `json:"windows"`
		} `json:"accounts"`
	}
	h.get("/v1/accounts?include_hidden=true&provider=all", phone, &acc)
	seen := map[string]bool{}
	for _, a := range acc.Accounts {
		seen[a.Provider] = true
		switch a.Provider {
		case "agy":
			if a.Account != "agy:u00000000000000a1" || a.Org != "agy" || a.OpenURL == nil || *a.OpenURL != agy.OpenURL ||
				len(a.Models) != 1 || a.ReadingNote != nil || len(a.Windows) != 1 {
				t.Fatalf("agy seat: %+v", a)
			}
			w := a.Windows[0]
			if w.Key != "agy.gemini.5h" || w.Group == nil || *w.Group != "gemini" || w.Estimate || w.Source != "agy-cli" ||
				w.State != "current" || w.UsedPct == nil || *w.UsedPct != 40 || w.Unused == nil || *w.Unused != 60 ||
				w.Label == nil || *w.Label != "5h" || w.ResetsAt == nil || !w.ResetsAt.Equal(reset) {
				t.Fatalf("agy window: %+v", w)
			}
		case "grok":
			if a.OpenURL != nil || len(a.Models) != 0 || a.ReadingNote == nil || *a.ReadingNote != grok.Reading.Note ||
				len(a.Windows) != 1 || !a.Windows[0].Estimate || a.Windows[0].Group != nil || a.Windows[0].Unused != nil ||
				a.Windows[0].Source != "cli" {
				t.Fatalf("grok seat: %+v", a)
			}
		default:
			t.Fatalf("unexpected seat %+v", a)
		}
	}
	if !seen["agy"] || !seen["grok"] {
		t.Fatalf("seats: %+v", acc.Accounts)
	}

	type usage struct {
		Seats []struct {
			Account  string `json:"account"`
			Provider string `json:"provider"`
		} `json:"seats"`
	}
	var all, onlyGrok, onlyClaude usage
	h.get("/v1/usage?provider=all", machine, &all)
	var dflt usage
	h.get("/v1/usage", machine, &dflt)
	var dfltAcc struct {
		Accounts []json.RawMessage `json:"accounts"`
	}
	h.get("/v1/accounts?include_hidden=true", phone, &dfltAcc)
	if len(dflt.Seats) != 0 || len(dfltAcc.Accounts) != 0 {
		t.Fatalf("legacy endpoints must default to claude: usage %+v accounts %d", dflt, len(dfltAcc.Accounts))
	}
	h.get("/v1/usage?provider=grok", machine, &onlyGrok)
	h.get("/v1/usage?provider=claude", machine, &onlyClaude)
	if len(all.Seats) != 2 || len(onlyClaude.Seats) != 0 || len(onlyGrok.Seats) != 1 ||
		onlyGrok.Seats[0].Provider != "grok" || onlyGrok.Seats[0].Account != "grok:u00000000000000b2" {
		t.Fatalf("usage filter: all %+v grok %+v claude %+v", all, onlyGrok, onlyClaude)
	}
}

func TestFitAggregatesJobOutcomes(t *testing.T) {
	h := startHub(t, "")
	machine := h.token("machine")
	phone := h.token("phone")
	now := time.Now().UTC().Truncate(time.Millisecond)

	ch, cancel := openStream(t, h, "?types=fit", phone, "")
	defer cancel()
	next(t, ch, "hello", 2*time.Second)

	var recs [][]byte
	cost := 0.02
	for i := 0; i < 3; i++ {
		v := jobs.Pass
		if i == 2 {
			v = jobs.Fail
		}
		start := now.Add(-time.Duration(i+1) * time.Hour)
		recs = append(recs, jobOutcome(t, h.machine, now, jobs.Outcome{Schema: jobs.Schema, RecordID: fmt.Sprintf("job_fit%05d", i),
			Machine: h.machine, Provider: "grok", Account: "default", Model: "grok-4.7", TaskKind: "edit", Source: jobs.SourceLane,
			CostUSD: &cost, DurationMS: 60000, StartedAt: start, UpdatedAt: start.Add(time.Minute),
			Verdicts: []jobs.VerdictEntry{{By: jobs.ByOwner, Verdict: v, At: start.Add(time.Minute)}}, Verdict: v}))
	}
	old := now.Add(-40 * 24 * time.Hour)
	recs = append(recs, jobOutcome(t, h.machine, now, jobs.Outcome{Schema: jobs.Schema, RecordID: "job_fitold01", Machine: h.machine,
		Provider: "agy", Account: "default", Model: "gemini-3-pro", TaskKind: "review", Source: jobs.SourceBench, BenchTask: "b1",
		StartedAt: old, UpdatedAt: old, Verdicts: []jobs.VerdictEntry{}, Verdict: jobs.Unknown}))
	if rep := h.ingest(machine, recs...); len(rep.Rejected) != 0 {
		t.Fatalf("rejected: %+v", rep)
	}
	if e := next(t, ch, "fit", 3*time.Second); !strings.Contains(e.data, `"at"`) {
		t.Fatalf("fit event: %+v", e)
	}

	type group struct {
		Provider string   `json:"provider"`
		Model    string   `json:"model"`
		TaskKind string   `json:"task_kind"`
		N        int      `json:"n"`
		Pass     int      `json:"pass"`
		Fail     int      `json:"fail"`
		PassRate *float64 `json:"pass_rate"`
		LaneN    int      `json:"lane_n"`
	}
	var doc struct {
		Window     string  `json:"window"`
		MinSamples int     `json:"min_samples"`
		Groups     []group `json:"groups"`
	}
	h.get("/v1/fit", phone, &doc)
	if doc.Window != "30d" || doc.MinSamples != jobs.DefaultMinSamples || len(doc.Groups) != 1 {
		t.Fatalf("fit: %+v", doc)
	}
	if g := doc.Groups[0]; g.Provider != "grok" || g.Model != "grok-4.7" || g.TaskKind != "edit" || g.N != 3 || g.Pass != 2 ||
		g.Fail != 1 || g.LaneN != 3 || g.PassRate != nil {
		t.Fatalf("fit group under min_samples: %+v", g)
	}
	doc.Groups = nil
	h.get("/v1/fit?min_samples=1&task_kind=edit&provider=grok", machine, &doc)
	if len(doc.Groups) != 1 || doc.Groups[0].PassRate == nil {
		t.Fatalf("fit with min_samples=1: %+v", doc)
	}
	doc.Groups = nil
	h.get("/v1/fit?window=60d&provider=agy", phone, &doc)
	if len(doc.Groups) != 1 || doc.Groups[0].Provider != "agy" || doc.Window != "60d" {
		t.Fatalf("fit 60d agy: %+v", doc)
	}
	doc.Groups = nil
	h.get("/v1/fit?task_kind=nope", phone, &doc)
	if len(doc.Groups) != 0 {
		t.Fatalf("fit task_kind filter: %+v", doc)
	}
	for _, q := range []string{"window=999d", "window=abc", "min_samples=0", "min_samples=x"} {
		if code, body := h.do("GET", "/v1/fit?"+q, phone, nil); code != http.StatusBadRequest {
			t.Errorf("%s: %d %s", q, code, body)
		}
	}
}

// A grok or agy seat takes the same picker settings as a Claude seat: PATCH mode and drain,
// then the machine's /v1/usage reads them back (docs/providers.md, Picker settings).
func TestProviderSeatModePatch(t *testing.T) {
	h := startHub(t, "")
	machine := h.token("machine")
	owner := ownerToken(t, h)
	now := time.Now().UTC().Truncate(time.Millisecond)
	pct := 10.0
	agy := record.ProviderUsagePayload{Provider: "agy", Account: "default",
		Reading: &provider.Reading{Known: true, Source: "agy-cli", At: now,
			Windows: []provider.Window{{Key: "agy.gemini.5h", Group: "gemini", Span: "5h", UsedPct: &pct}}}}
	if rep := h.ingest(machine, providerUsage(t, h.machine, now, agy, "u00000000000000a1")); len(rep.Rejected) != 0 {
		t.Fatalf("rejected: %+v", rep)
	}
	var acc struct {
		Accounts []struct {
			ID string `json:"id"`
		} `json:"accounts"`
	}
	h.get("/v1/accounts?provider=agy", owner, &acc)
	if len(acc.Accounts) != 1 {
		t.Fatalf("seats: %+v", acc)
	}
	path := "/v1/accounts/" + acc.Accounts[0].ID
	modeNow := func() string {
		var u struct {
			Seats []struct {
				Mode *string `json:"mode"`
			} `json:"seats"`
		}
		h.get("/v1/usage?provider=agy", machine, &u)
		if len(u.Seats) != 1 || u.Seats[0].Mode == nil {
			return ""
		}
		return *u.Seats[0].Mode
	}
	for _, mode := range []string{"protected", "off", "aggressive"} {
		if code, b := h.do("PATCH", path, owner, []byte(`{"mode":"`+mode+`"}`)); code != 200 {
			t.Fatalf("PATCH %s: %d %s", mode, code, b)
		}
		if got := modeNow(); got != mode {
			t.Errorf("after PATCH %s the usage read says %q", mode, got)
		}
	}
}
