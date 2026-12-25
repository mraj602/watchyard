package api_test

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

const sumTokenRow = `INSERT INTO token_row (key, session_id, seat_id, ts, project, model, input, output, cache_5m, cache_1h, cache_read, record_id)
	VALUES (?, ?, ?, ?, ?, ?, ?, 0, 0, 0, 0, 'r')`

// On anaSeed: the hub clock is Thu 2026-10-15 17:30 in Kolkata, so the week is 10-09 to now
// and the one before 10-02 to 10-08 17:45.
func TestAnalyticsSummaryNewHubAndNoData(t *testing.T) {
	h, tok := anaHub(t, "Asia/Kolkata", false)
	code, m := h.report("/v1/analytics/summary", tok)
	if code != 200 || m["compare"] != "none" || m["data_since"] != nil || m["period"] != "week" || m["from"] != "2026-10-09" || m["to"] != "2026-10-15" {
		t.Fatalf("%d %v", code, m)
	}
	for _, k := range []string{"accounts", "projects", "models", "limits", "busiest_hours", "changes"} {
		if len(list(t, m, k)) != 0 { // [], never null
			t.Errorf("%s: %v", k, m[k])
		}
	}
	if hits := m["hits"].(map[string]any); hits["count"].(float64) != 0 || len(list(t, hits, "latest")) != 0 {
		t.Errorf("hits: %v", hits)
	}

	// A new hub: data, but none from before this week, so nothing is called a change.
	h, tok = anaHub(t, "Asia/Kolkata", true)
	_, m = h.report("/v1/analytics/summary", tok)
	if m["compare"] != "none" || len(list(t, m, "changes")) != 0 || !near(m["totals"].(map[string]any)["api_usd"].(float64), 3.0+1.2+5.625) {
		t.Fatalf("new hub: %v", m)
	}
}

func TestAnalyticsSummaryCompare(t *testing.T) {
	h, tok := anaHub(t, "Asia/Kolkata", true)
	// A first reply inside the previous week: partial.
	h.exec(sumTokenRow, "p1", "s9", "seat_a", ms("2026-10-08T11:30:00Z"), "/p/alpha", "claude-sonnet-5", 2_000_000) // Thu 17:00: counted, $4
	h.exec(sumTokenRow, "p2", "s9", "seat_a", ms("2026-10-08T12:30:00Z"), "/p/alpha", "claude-sonnet-5", 9_000_000) // Thu 18:00: later than now was
	h.rollup()
	_, m := h.report("/v1/analytics/summary", tok)
	if m["compare"] != "partial" || len(list(t, m, "changes")) != 0 || !near(m["totals"].(map[string]any)["prev_api_usd"].(float64), 4) {
		t.Fatalf("partial: %v", m)
	}
	if prev := m["previous"].(map[string]any); prev["from"] != "2026-10-02" || prev["to"] != "2026-10-08" || prev["through"] != "2026-10-08T12:15:00.000Z" {
		t.Fatalf("previous: %v", prev)
	}

	h.exec(sumTokenRow, "p0", "s0", "seat_a", ms("2026-09-01T06:00:00Z"), "/p/alpha", "claude-sonnet-5", 1)
	h.rollup()
	_, m = h.report("/v1/analytics/summary", tok)
	if m["compare"] != "full" || m["through"] != "2026-10-15T12:15:00.000Z" {
		t.Fatalf("full: %v", m)
	}
	projects := list(t, m, "projects")
	if len(projects) != 3 || projects[0]["name"] != "beta" || projects[1]["name"] != "alpha" || !near(projects[1]["api_usd"].(float64), 4.2) ||
		!near(projects[1]["prev_api_usd"].(float64), 4) || projects[1]["prev_tokens"].(float64) != 2_000_000 {
		t.Errorf("projects: %v", projects)
	}
	accounts := list(t, m, "accounts")
	if len(accounts) != 3 || accounts[0]["name"] != "b@x.io" || accounts[1]["name"] != "work" || accounts[2]["name"] != "Unattributed" {
		t.Errorf("accounts: %v", accounts)
	}
	// The three biggest moves in cost: beta, b@x.io and Opus are each up $5.625.
	changes := list(t, m, "changes")
	if len(changes) != 3 || changes[0]["text"] != "Account b@x.io: up $5.62, from $0.00 to $5.62 (new)" ||
		changes[1]["kind"] != "project" || changes[2]["kind"] != "model" {
		t.Errorf("changes: %v", changes)
	}
	// Busiest hours: one reply each, so in clock order.
	hours := list(t, m, "busiest_hours")
	if len(hours) != 3 || hours[0]["hour"].(float64) != 1 || hours[1]["hour"].(float64) != 5 || hours[2]["hour"].(float64) != 11 {
		t.Errorf("hours: %v", hours)
	}
	if hits := m["hits"].(map[string]any); hits["count"].(float64) != 2 || hits["previous_count"].(float64) != 0 || list(t, hits, "latest")[0]["type"] != "five_hour" {
		t.Errorf("hits: %v", hits)
	}

	_, m = h.report("/v1/analytics/summary?period=month", tok)
	if m["period"] != "month" || m["from"] != "2026-09-16" || m["previous"].(map[string]any)["from"] != "2026-08-17" || m["compare"] != "partial" {
		t.Errorf("month: %v", m)
	}
	if code, m := h.report("/v1/analytics/summary?period=year", tok); code != 400 {
		t.Errorf("period=year: %d %v", code, m)
	}
}

// One account, many projects: the account is not listed as a change, subagent folders are one
// row, two folders of one name keep their paths, and the list is capped.
func TestAnalyticsSummaryOneAccount(t *testing.T) {
	h, tok := anaHub(t, "UTC", false)
	h.exec(`INSERT INTO account (uuid, email, first_seen, last_seen) VALUES ('acc_a', 'a@x.io', 1, 1)`)
	h.exec(`INSERT INTO org (uuid, first_seen, last_seen) VALUES ('org', 1, 1)`)
	h.exec(`INSERT INTO seat (id, account_uuid, org_uuid, label, created_at) VALUES ('seat_a', 'acc_a', 'org', 'work', 1)`)
	add := func(key, project, when string, input int) {
		h.exec(sumTokenRow, key, "s", "seat_a", ms(when), project, "claude-sonnet-5", input)
	}
	add("old", "/a/app", "2026-09-01T06:00:00Z", 1)
	add("a", "/a/app", "2026-10-14T06:00:00Z", 1_000_000)
	add("b", "/b/app", "2026-10-14T06:00:00Z", 500_000)
	add("g1", "/w/agent-0a1b2c3d", "2026-10-14T06:00:00Z", 2000)
	add("g2", `C:\w\agent-ffeeddcc`, "2026-10-14T06:00:00Z", 2000)
	for i := range 12 {
		add(fmt.Sprint("p", i), fmt.Sprintf("/p/x%02d", i), "2026-10-13T06:00:00Z", 1000-i)
	}
	h.rollup()
	_, m := h.report("/v1/analytics/summary", tok)
	projects := list(t, m, "projects")
	if len(projects) != 11 || projects[0]["name"] != "/a/app" || projects[1]["name"] != "/b/app" || projects[10]["id"] != "+other" ||
		projects[10]["name"] != "5 other projects" {
		t.Fatalf("projects: %v", projects)
	}
	var sum float64
	for _, p := range projects {
		sum += p["tokens"].(float64)
	}
	if sum != m["totals"].(map[string]any)["tokens"].(float64) {
		t.Errorf("rows add up to %v: %v", sum, m["totals"])
	}
	raw, _ := json.Marshal(projects)
	if !strings.Contains(string(raw), "Subagent folders") || strings.Contains(string(raw), "agent-") {
		t.Errorf("subagents: %s", raw)
	}
	changes := list(t, m, "changes")
	for _, c := range changes {
		if c["kind"] != "project" { // one account and one model repeat the total
			t.Errorf("change: %v", c)
		}
	}
	if len(changes) != 2 {
		t.Errorf("changes of a cent or more: %v", changes)
	}
}

func TestAnalyticsSummaryLimits(t *testing.T) {
	h, tok := anaHub(t, "Asia/Kolkata", true)
	win := func(key, resets, read string, used any) {
		h.exec(`INSERT INTO usage_window (seat_id, window_key, resets_at, final_pct, peak_pct, samples, updated_at) VALUES ('seat_a', ?, ?, ?, ?, 1, ?)`,
			key, ms(resets), used, used, ms(read))
	}
	win("seven_day", "2026-10-02T06:00:00Z", "2026-10-02T05:59:00Z", 50) // before the week
	win("seven_day", "2026-10-10T06:00:00Z", "2026-10-10T05:30:00Z", 78)
	win("seven_day", "2026-10-17T06:00:00Z", "2026-10-15T11:00:00Z", 42)       // open
	win("weekly_fable", "2026-10-10T06:00:00Z", "2026-10-08T06:00:00Z", 12)    // read two days before the reset
	win("seven_day_opus", "2026-10-11T06:00:00Z", "2026-10-11T06:00:00Z", nil) // no percentage
	_, m := h.report("/v1/analytics/summary", tok)
	limits := list(t, m, "limits") // the 5-hour windows of anaSeed are not weekly limits
	if len(limits) != 3 || limits[0]["key"] != "seven_day" || limits[1]["key"] != "seven_day_opus" || limits[2]["key"] != "weekly_fable" {
		t.Fatalf("limits: %v", limits)
	}
	cur := limits[0]["current"].(map[string]any)
	resets := list(t, limits[0], "resets")
	if cur["used_pct"].(float64) != 42 || len(resets) != 1 || resets[0]["used_pct"].(float64) != 78 || resets[0]["unused_pct"].(float64) != 22 || resets[0]["stale"] != false {
		t.Errorf("seven_day: %v", limits[0])
	}
	if r := list(t, limits[1], "resets"); r[0]["unused_pct"] != nil {
		t.Errorf("no percentage: %v", r)
	}
	if r := list(t, limits[2], "resets"); limits[2]["current"] != nil || r[0]["stale"] != true || r[0]["unused_pct"].(float64) != 88 {
		t.Errorf("stale: %v", limits[2])
	}
}

// Late in the evening the period before ends on the midnight this one starts on: its last day
// is still the day before.
func TestAnalyticsSummaryLateEvening(t *testing.T) {
	old := anaNow
	t.Cleanup(func() { anaNow = old })
	anaNow = time.Date(2026, 10, 15, 23, 50, 0, 0, time.UTC)
	h, tok := anaHub(t, "UTC", false)
	_, m := h.report("/v1/analytics/summary", tok)
	if prev := m["previous"].(map[string]any); m["from"] != "2026-10-09" || prev["from"] != "2026-10-02" || prev["to"] != "2026-10-08" ||
		prev["through"] != "2026-10-09T00:00:00.000Z" {
		t.Fatalf("from %v, previous: %v", m["from"], prev)
	}
}

// Where daylight saving starts at midnight the first day has no 00:00: the week still starts
// on that day, not at 23:00 of the one before.
func TestAnalyticsSummaryMidnightSkipped(t *testing.T) {
	old := anaNow
	t.Cleanup(func() { anaNow = old })
	for _, c := range []struct{ now, from, prevFrom, prevTo string }{
		{"2026-09-12T15:00:00Z", "2026-09-06", "2026-08-30", "2026-09-05"}, // this week starts on the day of the change
		{"2026-09-19T15:00:00Z", "2026-09-13", "2026-09-06", "2026-09-12"}, // the week before does
	} {
		anaNow = time.UnixMilli(ms(c.now))
		h, tok := anaHub(t, "America/Santiago", false)
		// 23:30 on the evening before the change: in neither week, or in the one before.
		h.exec(sumTokenRow, "k", "s", nil, ms("2026-09-06T03:30:00Z"), "/p", "claude-sonnet-5", 100)
		h.rollup()
		_, m := h.report("/v1/analytics/summary", tok)
		prev, total := m["previous"].(map[string]any), m["totals"].(map[string]any)
		if m["from"] != c.from || prev["from"] != c.prevFrom || prev["to"] != c.prevTo {
			t.Errorf("%s: from %v, previous %v", c.now, m["from"], prev)
		}
		if total["tokens"].(float64) != 0 || total["prev_tokens"].(float64) != 0 {
			t.Errorf("%s: the evening before counts: %v", c.now, total)
		}
	}
}

// Every analytics report has its reply schema among the route's `oneOf` in api.yaml.
func TestAnalyticsReplySchemasListed(t *testing.T) {
	b, err := os.ReadFile(filepath.Join(repo, "docs/spec/api.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	_, route, ok := strings.Cut(string(b), "\n  /v1/analytics/{report}:\n")
	route, _, ok2 := strings.Cut(route, `"400":`)
	_, names, ok3 := strings.Cut(route, "schema: {type: string, enum: [")
	names, _, ok4 := strings.Cut(names, "]")
	if !ok || !ok2 || !ok3 || !ok4 {
		t.Fatal("api.yaml: the analytics route is not where this test looks")
	}
	for _, r := range strings.Split(names, ", ") {
		if ref := "/Analytics" + strings.ToUpper(r[:1]) + r[1:] + `"}`; !strings.Contains(route, ref) {
			t.Errorf("report %q: no %s in the reply's oneOf", r, ref)
		}
	}
}
