package api

import (
	"context"
	"fmt"
	"math"
	"regexp"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/mraj602/watchyard/internal/hub/store"
	"github.com/mraj602/watchyard/internal/hub/usage"
	"github.com/mraj602/watchyard/internal/scan"
)

// The summary report (analytics.md 7): this week or month next to the one before, from the
// same rows the other reports read. `wy report` and the board's "This week" card show it.

const (
	sumListed    = 10        // projects and models listed; the rest are one row
	sumHits      = 10        // newest limit hits listed
	sumHours     = 3         // busiest hours
	sumChanges   = 3         // biggest changes
	sumStaleMS   = 3_600_000 // a last reading older than this before the reset may understate use
	sumOtherID   = "+other"
	sumAgentName = "Subagent folders"
)

// A subagent's working folder: many small rows that say nothing apart.
var agentDir = regexp.MustCompile(`(?i)(^|[/\\])agent-[0-9a-f]{6,}[/\\]?$`)

type sumRow struct {
	ID              string  `json:"id"`
	Name            string  `json:"name"`
	Tokens          int64   `json:"tokens"`
	Replies         int64   `json:"replies"`
	APIUSD          float64 `json:"api_usd"`
	UnpricedReplies int64   `json:"unpriced_replies"`
	PrevTokens      int64   `json:"prev_tokens"`
	PrevReplies     int64   `json:"prev_replies"`
	PrevAPIUSD      float64 `json:"prev_api_usd"`
}

type sumPeriod struct {
	From    string     `json:"from"`
	To      string     `json:"to"`
	Through store.Time `json:"through"`
}

type sumCurrentWindow struct {
	UsedPct  *float64   `json:"used_pct"`
	ResetsAt store.Time `json:"resets_at"`
	ReadAt   store.Time `json:"read_at"`
}

type sumReset struct {
	ResetsAt  store.Time `json:"resets_at"`
	UsedPct   *float64   `json:"used_pct"`
	UnusedPct *float64   `json:"unused_pct"`
	ReadAt    store.Time `json:"read_at"`
	Stale     bool       `json:"stale"`
}

type sumLimit struct {
	Seat     string            `json:"seat"`
	SeatName string            `json:"seat_name"`
	Key      string            `json:"key"`
	Label    string            `json:"label"`
	Current  *sumCurrentWindow `json:"current"`
	Resets   []sumReset        `json:"resets"`
}

type sumHitList struct {
	Count         int      `json:"count"`
	PreviousCount int      `json:"previous_count"`
	Latest        []anaHit `json:"latest"` // newest first
}

type sumHour struct {
	Hour    int     `json:"hour"`
	Replies int64   `json:"replies"`
	APIUSD  float64 `json:"api_usd"`
}

type sumChange struct {
	Kind       string  `json:"kind"` // account, project, model or total
	Name       string  `json:"name"`
	APIUSD     float64 `json:"api_usd"`
	PrevAPIUSD float64 `json:"prev_api_usd"`
	Text       string  `json:"text"`
}

type anaSummary struct {
	anaHead
	Period       string      `json:"period"`
	Through      store.Time  `json:"through"`
	Previous     sumPeriod   `json:"previous"`
	DataSince    store.Time  `json:"data_since"`
	Compare      string      `json:"compare"` // full, partial or none
	Totals       sumRow      `json:"totals"`
	Accounts     []sumRow    `json:"accounts"`
	Projects     []sumRow    `json:"projects"`
	Models       []sumRow    `json:"models"`
	Limits       []sumLimit  `json:"limits"`
	Hits         sumHitList  `json:"hits"`
	BusiestHours []sumHour   `json:"busiest_hours"`
	Changes      []sumChange `json:"changes"`
}

// sumGroup collects one dimension's rows over both periods.
type sumGroup map[string]*[2]anaTokens

func (g sumGroup) add(key string, prev int, model string, c store.Counts) {
	p := g[key]
	if p == nil {
		p = &[2]anaTokens{}
		g[key] = p
	}
	p[prev].add(model, c)
}

func toRow(id, name string, p *[2]anaTokens) sumRow {
	return sumRow{ID: id, Name: name, Tokens: p[0].total(), Replies: p[0].Replies, APIUSD: p[0].APIUSD,
		UnpricedReplies: p[0].UnpricedReplies, PrevTokens: p[1].total(), PrevReplies: p[1].Replies, PrevAPIUSD: p[1].APIUSD}
}

// rows is the group as rows, dearest first (now, then before, then name).
func (g sumGroup) rows(name func(id string) string) []sumRow {
	out := make([]sumRow, 0, len(g))
	for id, p := range g {
		out = append(out, toRow(id, name(id), p))
	}
	sort.Slice(out, func(i, j int) bool {
		a, b := out[i], out[j]
		switch {
		case a.APIUSD != b.APIUSD:
			return a.APIUSD > b.APIUSD
		case a.Tokens != b.Tokens:
			return a.Tokens > b.Tokens
		case a.PrevAPIUSD != b.PrevAPIUSD:
			return a.PrevAPIUSD > b.PrevAPIUSD
		case a.Name != b.Name:
			return a.Name < b.Name
		}
		return a.ID < b.ID
	})
	return out
}

// capRows keeps the first sumListed rows and adds the others up into one. A single row over
// the limit is listed as it is.
func capRows(rows []sumRow, noun string) []sumRow {
	if len(rows) <= sumListed+1 {
		return rows
	}
	rest := sumRow{ID: sumOtherID, Name: fmt.Sprintf("%d other %s", len(rows)-sumListed, noun)}
	for _, r := range rows[sumListed:] {
		rest.Tokens += r.Tokens
		rest.Replies += r.Replies
		rest.APIUSD += r.APIUSD
		rest.UnpricedReplies += r.UnpricedReplies
		rest.PrevTokens += r.PrevTokens
		rest.PrevReplies += r.PrevReplies
		rest.PrevAPIUSD += r.PrevAPIUSD
	}
	return append(rows[:sumListed:sumListed], rest)
}

// lastPart is the last part of a unix or Windows path.
func lastPart(p string) string {
	t := strings.TrimRight(p, `/\`)
	if i := strings.LastIndexAny(t, `/\`); i >= 0 {
		t = t[i+1:]
	}
	if t == "" {
		return p
	}
	return t
}

// projectNames names project keys by their last part, or the whole path where two share one.
func projectNames(g sumGroup) func(string) string {
	n := map[string]int{}
	for p := range g {
		n[lastPart(p)]++
	}
	return func(p string) string {
		switch {
		case p == "":
			return "(unknown)"
		case p == sumAgentName || n[lastPart(p)] > 1:
			return p
		}
		return lastPart(p)
	}
}

// summaryChanges picks the rows whose estimated cost moved most. A dimension with one entry
// repeats the total and is left out; with nothing else left, the total is the change.
func summaryChanges(total sumRow, dims map[string][]sumRow) []sumChange {
	const least = 0.01
	var out []sumChange
	change := func(kind string, r sumRow) {
		if math.Abs(r.APIUSD-r.PrevAPIUSD) < least {
			return
		}
		out = append(out, sumChange{Kind: kind, Name: r.Name, APIUSD: r.APIUSD, PrevAPIUSD: r.PrevAPIUSD, Text: changeText(kind, r)})
	}
	for _, kind := range []string{"account", "project", "model"} {
		if len(dims[kind]) < 2 {
			continue
		}
		for _, r := range dims[kind] {
			change(kind, r)
		}
	}
	if len(out) == 0 {
		change("total", total)
	}
	slices.SortStableFunc(out, func(a, b sumChange) int {
		x, y := math.Abs(a.APIUSD-a.PrevAPIUSD), math.Abs(b.APIUSD-b.PrevAPIUSD)
		switch {
		case x > y:
			return -1
		case x < y:
			return 1
		}
		return 0
	})
	return out[:min(len(out), sumChanges)]
}

func changeText(kind string, r sumRow) string {
	what := map[string]string{"account": "Account " + r.Name, "project": "Project " + r.Name, "model": "Model " + r.Name, "total": "Everything"}[kind]
	d := r.APIUSD - r.PrevAPIUSD
	dir := "up"
	if d < 0 {
		dir = "down"
	}
	s := fmt.Sprintf("%s: %s $%.2f, from $%.2f to $%.2f", what, dir, math.Abs(d), r.PrevAPIUSD, r.APIUSD)
	switch {
	case r.PrevTokens == 0:
		s += " (new)"
	case r.Tokens == 0:
		s += " (none now)"
	case r.PrevAPIUSD >= 0.01:
		s += fmt.Sprintf(" (%+.0f%%)", d/r.PrevAPIUSD*100)
	}
	return s
}

// periodRows reads one period's sessions into the groups.
func (s *Server) periodRows(ctx context.Context, f store.AnalyticsFilter, prev int, total *[2]anaTokens, accounts, projects, models sumGroup) error {
	rows, err := s.tokenSessions(ctx, f)
	if err != nil {
		return err
	}
	for _, t := range rows {
		project := t.Project
		if agentDir.MatchString(project) {
			project = sumAgentName
		}
		total[prev].add(t.Model, t.Counts)
		accounts.add(t.Seat, prev, t.Model, t.Counts)
		projects.add(project, prev, t.Model, t.Counts)
		models.add(t.Model, prev, t.Model, t.Counts)
	}
	return nil
}

func (s *Server) anaSummary(ctx context.Context, head anaHead, rg anaRange, period string) (any, error) {
	days := 7
	if period == "month" {
		days = 30
	}
	now := s.now().In(rg.loc)
	// Calendar days at midnight UTC, turned into instants by dayStart: a day may have no 00:00.
	today := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, time.UTC)
	firstDay := today.AddDate(0, 0, 1-days)
	prevFirst := firstDay.AddDate(0, 0, -days)
	from, prevFrom := dayStart(firstDay, rg.loc), dayStart(prevFirst, rg.loc)
	// Ends on a quarter hour, so the rollup can answer.
	end := time.UnixMilli((now.UnixMilli()/store.BucketMS + 1) * store.BucketMS).In(rg.loc)
	prevEnd := end.AddDate(0, 0, -days)

	head.From, head.To = firstDay.Format(dayFmt), today.Format(dayFmt)
	out := anaSummary{anaHead: head, Period: period, Through: store.Time(end.UnixMilli()),
		// The last day it holds: from 23:45 its end is the midnight this week starts on.
		Previous: sumPeriod{From: prevFirst.Format(dayFmt), To: prevEnd.Add(-time.Millisecond).Format(dayFmt), Through: store.Time(prevEnd.UnixMilli())},
		Compare:  "none", Limits: []sumLimit{}, Hits: sumHitList{Latest: []anaHit{}},
		BusiestHours: []sumHour{}, Changes: []sumChange{}}
	cur := store.AnalyticsFilter{FromMS: from.UnixMilli(), ToMS: end.UnixMilli(), Seat: rg.seat}
	prev := store.AnalyticsFilter{FromMS: prevFrom.UnixMilli(), ToMS: prevEnd.UnixMilli(), Seat: rg.seat}

	first, err := s.store.FirstTokenMS(ctx)
	if err != nil {
		return nil, err
	}
	out.DataSince = store.Time(first)
	switch {
	case first == 0 || first >= prev.ToMS:
	case first > prev.FromMS:
		out.Compare = "partial"
	default:
		out.Compare = "full"
	}

	names, err := s.store.SeatNames(ctx)
	if err != nil {
		return nil, err
	}
	var total [2]anaTokens
	accounts, projects, models := sumGroup{}, sumGroup{}, sumGroup{}
	if err := s.periodRows(ctx, cur, 0, &total, accounts, projects, models); err != nil {
		return nil, err
	}
	if err := s.periodRows(ctx, prev, 1, &total, accounts, projects, models); err != nil {
		return nil, err
	}
	out.Totals = toRow("", "All", &total)
	accountRows := accounts.rows(func(id string) string { return seatLabel(names, id) })
	projectRows := projects.rows(projectNames(projects))
	modelRows := models.rows(func(id string) string {
		if id == "" {
			return "(unknown)"
		}
		return scan.ModelLabel(id)
	})
	if out.Compare == "full" {
		out.Changes = append(out.Changes, summaryChanges(out.Totals,
			map[string][]sumRow{"account": accountRows, "project": projectRows, "model": modelRows})...)
	}
	out.Accounts, out.Projects, out.Models = accountRows, capRows(projectRows, "projects"), capRows(modelRows, "models")

	buckets, err := s.tokenBuckets(ctx, cur)
	if err != nil {
		return nil, err
	}
	var hours [24]sumHour
	for _, b := range buckets {
		h := &hours[time.UnixMilli(b.StartMS).In(rg.loc).Hour()]
		var c anaTokens
		c.add(b.Model, b.Counts)
		h.Replies += b.Replies
		h.APIUSD += c.APIUSD
	}
	for i := range hours {
		hours[i].Hour = i
		if hours[i].Replies > 0 {
			out.BusiestHours = append(out.BusiestHours, hours[i])
		}
	}
	slices.SortStableFunc(out.BusiestHours, func(a, b sumHour) int { return int(b.Replies - a.Replies) })
	out.BusiestHours = out.BusiestHours[:min(len(out.BusiestHours), sumHours)]

	if err := s.summaryLimits(ctx, &out, cur, now.UnixMilli(), names); err != nil {
		return nil, err
	}

	for i, f := range []store.AnalyticsFilter{cur, prev} {
		hits, err := s.limitHits(ctx, f)
		if err != nil {
			return nil, err
		}
		if i == 1 {
			out.Hits.PreviousCount = len(hits)
			break
		}
		out.Hits.Count = len(hits)
		slices.Reverse(hits)
		out.Hits.Latest = hits[:min(len(hits), sumHits)]
	}
	return out, nil
}

// summaryLimits fills out.Limits: per seat and 7-day key, the open window and the ones that
// reset in the period.
func (s *Server) summaryLimits(ctx context.Context, out *anaSummary, cur store.AnalyticsFilter, nowMS int64, names map[string]string) error {
	// A 7-day window still open resets within 7 days.
	f := cur
	f.ToMS = nowMS + (8 * 24 * time.Hour).Milliseconds()
	windows, err := s.store.UsageWindowsBetween(ctx, f)
	if err != nil {
		return err
	}
	type id struct{ seat, key string }
	by := map[id]*sumLimit{}
	openRead := map[id]int64{}
	for _, w := range windows {
		if usage.Length(w.Key) != 7*24*time.Hour {
			continue
		}
		k := id{w.Seat, w.Key}
		l := by[k]
		if l == nil {
			l = &sumLimit{Seat: w.Seat, SeatName: seatLabel(names, w.Seat), Key: w.Key, Label: usage.Label(w.Key), Resets: []sumReset{}}
			by[k] = l
		}
		if w.ResetsAt > nowMS {
			// After an early reset two windows can be ahead: the newest reading wins.
			if l.Current == nil || w.UpdatedAt > openRead[k] {
				l.Current = &sumCurrentWindow{UsedPct: w.Final, ResetsAt: store.Time(w.ResetsAt), ReadAt: store.Time(w.UpdatedAt)}
				openRead[k] = w.UpdatedAt
			}
			continue
		}
		r := sumReset{ResetsAt: store.Time(w.ResetsAt), UsedPct: w.Final, ReadAt: store.Time(w.UpdatedAt),
			Stale: w.ResetsAt-w.UpdatedAt > sumStaleMS}
		if w.Final != nil {
			unused := max(0, 100-*w.Final)
			r.UnusedPct = &unused
		}
		l.Resets = append(l.Resets, r)
	}
	for _, l := range by {
		out.Limits = append(out.Limits, *l)
	}
	sort.Slice(out.Limits, func(i, j int) bool {
		a, b := out.Limits[i], out.Limits[j]
		switch {
		case a.SeatName != b.SeatName:
			return a.SeatName < b.SeatName
		case a.Seat != b.Seat:
			return a.Seat < b.Seat
		case usage.Rank(a.Key) != usage.Rank(b.Key):
			return usage.Rank(a.Key) < usage.Rank(b.Key)
		}
		return a.Key < b.Key
	})
	return nil
}
