package main

import (
	"bytes"
	"strings"
	"testing"
)

const anSummary = `{"report":"summary","period":"week","from":"2026-10-09","to":"2026-10-15","tz":"Asia/Kolkata","seat":null,
 "through":"2026-10-15T12:15:00Z","previous":{"from":"2026-10-02","to":"2026-10-08","through":"2026-10-08T12:15:00Z"},
 "data_since":"2026-09-01T06:00:00Z","compare":"full",
 "totals":{"id":"","name":"All","tokens":1500000,"replies":40,"api_usd":15,"unpriced_replies":2,"prev_tokens":1000000,"prev_replies":20,"prev_api_usd":10},
 "accounts":[{"id":"seat_a","name":"work","tokens":1500000,"replies":40,"api_usd":15,"unpriced_replies":2,"prev_tokens":1000000,"prev_replies":20,"prev_api_usd":10}],
 "projects":[{"id":"/p/a|b","name":"a|b","tokens":1500000,"replies":40,"api_usd":15,"unpriced_replies":2,"prev_tokens":0,"prev_replies":0,"prev_api_usd":0}],
 "models":[{"id":"mystery","name":"mystery","tokens":5,"replies":2,"api_usd":0,"unpriced_replies":2,"prev_tokens":0,"prev_replies":0,"prev_api_usd":0}],
 "limits":[{"seat":"seat_a","seat_name":"work","key":"seven_day","label":"7-day",
   "current":{"used_pct":42,"resets_at":"2026-10-17T06:00:00Z","read_at":"2026-10-15T11:00:00Z"},
   "resets":[{"resets_at":"2026-10-10T06:00:00Z","used_pct":78,"unused_pct":22,"read_at":"2026-10-10T05:30:00Z","stale":false},
             {"resets_at":"2026-10-03T06:00:00Z","used_pct":12,"unused_pct":88,"read_at":"2026-10-01T06:00:00Z","stale":true}]}],
 "hits":{"count":1,"previous_count":3,"latest":[{"ts":"2026-10-14T10:00:00Z","seat_name":"work","type":"five_hour"}]},
 "busiest_hours":[{"hour":23,"replies":30,"api_usd":9}],
 "changes":[{"kind":"total","name":"All","api_usd":15,"prev_api_usd":10,"text":"Everything: up $5.00, from $10.00 to $15.00 (+50%)"}]}`

func TestReportTextAndMarkdown(t *testing.T) {
	h := newAnHub(t, 200, anSummary)
	anSandbox(t, h.URL, true)
	code, out, errs := runRep()
	if code != 0 {
		t.Fatalf("%d %s", code, errs)
	}
	if h.last() != "/v1/analytics/summary?period=week" {
		t.Fatalf("asked %s", h.last())
	}
	for _, want := range []string{"Week: 2026-10-09 to 2026-10-15 so far (Asia/Kolkata)", "Costs are estimates",
		"1.5M tokens, 40 replies, $15.00 estimated (+50% on 1.0M tokens, +50% on $10.00)", "Everything: up $5.00", "COST CHANGE", "unpriced",
		"work, 7-day: 42% used so far", "78% used, 22% unused", "at least 12% used and at most 88% unused", "1 in this period, 3 in the one before",
		"23:00-00:00: 30 replies"} {
		if !strings.Contains(out, want) {
			t.Errorf("text lacks %q:\n%s", want, out)
		}
	}
	code, out, errs = runRep("--month", "--md")
	if code != 0 || h.last() != "/v1/analytics/summary?period=month" {
		t.Fatalf("%d %s %s", code, errs, h.last())
	}
	for _, want := range []string{"# Week:", "## By project", "| --- |", `| a\|b |`, "- 1 in this period"} {
		if !strings.Contains(out, want) {
			t.Errorf("md lacks %q:\n%s", want, out)
		}
	}
	if code, out, _ = runRep("--week", "--json"); code != 0 || !strings.Contains(out, "\n  \"compare\": \"full\"") {
		t.Errorf("json: %d %s", code, out)
	}
	for _, args := range [][]string{{"report", "--week", "--month"}, {"report", "--json", "--md"}, {"report", "extra"}} {
		if code, _, _ = runRep(args[1:]...); code != 2 {
			t.Errorf("%v: %d", args, code)
		}
	}
}

func TestReportNoDataAndOldHub(t *testing.T) {
	empty := `{"report":"summary","period":"week","from":"2026-10-09","to":"2026-10-15","tz":"UTC","previous":{},"data_since":null,"compare":"none",
	 "totals":{},"accounts":[],"projects":[],"models":[],"limits":[],"hits":{"count":0,"previous_count":0,"latest":[]},"busiest_hours":[],"changes":[]}`
	h := newAnHub(t, 200, empty)
	anSandbox(t, h.URL, true)
	code, out, errs := runRep()
	for _, want := range []string{"Nothing to compare with", "No token data in this period.", "No weekly limit readings.", "0 in this period"} {
		if code != 0 || !strings.Contains(out, want) {
			t.Errorf("%d %s lacks %q:\n%s", code, errs, want, out)
		}
	}
	old := newAnHub(t, 404, `{"error":"unknown report \"summary\"","code":"not_found"}`)
	anSandbox(t, old.URL, true)
	if code, _, errs = runRep(); code != 1 || !strings.Contains(errs, "too old") {
		t.Errorf("old hub: %d %s", code, errs)
	}
}

func runRep(args ...string) (int, string, string) {
	var out, errb bytes.Buffer
	code := dispatch(append([]string{"report"}, args...), &out, &errb)
	return code, out.String(), errb.String()
}
