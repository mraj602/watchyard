package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/url"
	"os"
	"os/signal"
	"strings"
	"text/tabwriter"
	"time"

	"github.com/mraj602/watchyard/internal/localtime"
)

// `wy report [--week|--month] [--json|--md]` puts the hub's summary report (analytics.md 7)
// into words. Read only, the same token and exit codes as `wy analytics`, and every number
// is the hub's.

func runReport(args []string, stdout, stderr io.Writer) error {
	fs := flag.NewFlagSet("report", flag.ContinueOnError)
	fs.SetOutput(stderr)
	week := fs.Bool("week", false, "the last 7 days against the 7 before (default)")
	month := fs.Bool("month", false, "the last 30 days against the 30 before")
	asJSON := fs.Bool("json", false, "print the hub's reply as JSON")
	asMD := fs.Bool("md", false, "print Markdown")
	fs.Usage = func() { fmt.Fprintln(stderr, "Usage: wy report [--week|--month] [--json|--md]") }
	pos, err := parseInterspersed(fs, args)
	if err != nil {
		return err
	}
	switch {
	case len(pos) > 0:
		fmt.Fprintf(stderr, "wy report: unexpected argument %q\n", pos[0])
		return errUsage
	case *week && *month:
		fmt.Fprintln(stderr, "wy report: --week or --month, not both")
		return errUsage
	case *asJSON && *asMD:
		fmt.Fprintln(stderr, "wy report: --json or --md, not both")
		return errUsage
	}
	q := url.Values{"period": {"week"}}
	if *month {
		q.Set("period", "month")
	}
	hub, hubURL, err := analyticsHub()
	if err != nil {
		return err
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	raw, err := hub.Analytics(ctx, "summary", q)
	if err != nil {
		return analyticsError(err, hubURL)
	}
	if *asJSON {
		var buf bytes.Buffer
		if err := json.Indent(&buf, raw, "", "  "); err != nil {
			return fmt.Errorf("the hub's reply is not JSON: %w", err)
		}
		buf.WriteByte('\n')
		_, err := stdout.Write(buf.Bytes())
		return err
	}
	var r reportSummary
	if err := json.Unmarshal(raw, &r); err != nil {
		return fmt.Errorf("the hub's summary reply did not parse: %w", err)
	}
	if r.Report != "summary" {
		return errors.New("the hub did not answer with a summary report")
	}
	return r.write(stdout, *asMD)
}

type reportRow struct {
	Name            string  `json:"name"`
	Tokens          int64   `json:"tokens"`
	Replies         int64   `json:"replies"`
	APIUSD          float64 `json:"api_usd"`
	UnpricedReplies int64   `json:"unpriced_replies"`
	PrevTokens      int64   `json:"prev_tokens"`
	PrevReplies     int64   `json:"prev_replies"`
	PrevAPIUSD      float64 `json:"prev_api_usd"`
}

type reportSummary struct {
	Report   string `json:"report"`
	From     string `json:"from"`
	To       string `json:"to"`
	TZ       string `json:"tz"`
	Period   string `json:"period"`
	Previous struct {
		From string `json:"from"`
		To   string `json:"to"`
	} `json:"previous"`
	DataSince *string     `json:"data_since"`
	Compare   string      `json:"compare"`
	Totals    reportRow   `json:"totals"`
	Accounts  []reportRow `json:"accounts"`
	Projects  []reportRow `json:"projects"`
	Models    []reportRow `json:"models"`
	Limits    []struct {
		SeatName string `json:"seat_name"`
		Label    string `json:"label"`
		Current  *struct {
			UsedPct  *float64 `json:"used_pct"`
			ResetsAt string   `json:"resets_at"`
			ReadAt   string   `json:"read_at"`
		} `json:"current"`
		Resets []struct {
			ResetsAt  string   `json:"resets_at"`
			UsedPct   *float64 `json:"used_pct"`
			UnusedPct *float64 `json:"unused_pct"`
			ReadAt    string   `json:"read_at"`
			Stale     bool     `json:"stale"`
		} `json:"resets"`
	} `json:"limits"`
	Hits struct {
		Count         int `json:"count"`
		PreviousCount int `json:"previous_count"`
		Latest        []struct {
			TS       string  `json:"ts"`
			SeatName string  `json:"seat_name"`
			Type     *string `json:"type"`
		} `json:"latest"`
	} `json:"hits"`
	BusiestHours []struct {
		Hour    int     `json:"hour"`
		Replies int64   `json:"replies"`
		APIUSD  float64 `json:"api_usd"`
	} `json:"busiest_hours"`
	Changes []struct {
		Text string `json:"text"`
	} `json:"changes"`
}

func (r reportSummary) write(w io.Writer, md bool) error {
	var b strings.Builder
	line := func(format string, a ...any) { fmt.Fprintf(&b, format+"\n", a...) }
	head := func(s string) {
		if md {
			line("\n## %s\n", s)
		} else {
			line("\n%s", s)
		}
	}
	item := func(s string) {
		if md {
			line("- %s", s)
		} else {
			line("  %s", s)
		}
	}
	loc, lerr := time.LoadLocation(r.TZ)
	if lerr != nil || r.TZ == "" {
		loc = nil // localtime.Zone
	}
	at := func(s string) string { return localtime.StringIn(s, loc) }
	full := r.Compare == "full"

	title, days := "Week", "7"
	if r.Period == "month" {
		title, days = "30 days", "30"
	}
	heading := fmt.Sprintf("%s: %s to %s so far (%s)", title, r.From, r.To, r.TZ)
	if md {
		line("# %s\n", heading)
	} else {
		line("%s", heading)
	}
	switch r.Compare {
	case "full":
		line("Compared with %s to %s, up to the same time of day.", r.Previous.From, r.Previous.To)
	case "partial":
		since := ""
		if r.DataSince != nil {
			since = " (it starts " + at(*r.DataSince) + ")"
		}
		line("The hub has only part of the %s days before%s, so no changes are given.", days, since)
	default:
		line("Nothing to compare with: the hub has no data from before this period.")
	}
	line("Tokens and replies are exact counts from Claude Code transcripts on machines that report to the hub. Costs are estimates at API list prices, not a bill.")

	head("Total")
	t := r.Totals
	if t.Replies == 0 {
		item("No token data in this period.")
	} else {
		s := fmt.Sprintf("%s tokens, %d replies, %s estimated", human(t.Tokens), t.Replies, usd(t.APIUSD))
		if full {
			s += fmt.Sprintf(" (%s on %s tokens, %s on %s)", change(float64(t.Tokens), float64(t.PrevTokens)), human(t.PrevTokens),
				change(t.APIUSD, t.PrevAPIUSD), usd(t.PrevAPIUSD))
		}
		item(s)
		if t.UnpricedReplies > 0 {
			item(fmt.Sprintf("%d replies are from models with no known price and are not in the cost.", t.UnpricedReplies))
		}
	}

	if len(r.Changes) > 0 {
		head("Biggest changes (estimated cost)")
		for _, c := range r.Changes {
			item(c.Text)
		}
	}

	table := func(what string, rows []reportRow) {
		if len(rows) == 0 {
			return
		}
		cols := []string{what, "TOKENS", "EST. COST"}
		if full {
			cols = append(cols, "TOKENS BEFORE", "COST BEFORE", "COST CHANGE")
		}
		cells := make([][]string, 0, len(rows))
		for _, x := range rows {
			cost := usd(x.APIUSD)
			if x.UnpricedReplies > 0 && x.UnpricedReplies == x.Replies {
				cost = "unpriced"
			}
			c := []string{x.Name, human(x.Tokens), cost}
			if full {
				c = append(c, human(x.PrevTokens), usd(x.PrevAPIUSD), change(x.APIUSD, x.PrevAPIUSD))
			}
			cells = append(cells, c)
		}
		b.WriteByte('\n')
		if md {
			line("## By %s\n", strings.ToLower(what))
			line("| %s |", strings.Join(cols, " | "))
			line("|%s", strings.Repeat(" --- |", len(cols)))
			for _, c := range cells {
				c[0] = strings.ReplaceAll(c[0], "|", `\|`)
				line("| %s |", strings.Join(c, " | "))
			}
			return
		}
		tw := tabwriter.NewWriter(&b, 0, 4, 2, ' ', 0)
		fmt.Fprintln(tw, strings.Join(cols, "\t"))
		for _, c := range cells {
			fmt.Fprintln(tw, strings.Join(c, "\t"))
		}
		tw.Flush()
	}
	table("ACCOUNT", r.Accounts)
	table("PROJECT", r.Projects)
	table("MODEL", r.Models)

	head("Weekly limits")
	if len(r.Limits) == 0 {
		item("No weekly limit readings.")
	}
	for _, l := range r.Limits {
		name := l.SeatName + ", " + l.Label
		if c := l.Current; c != nil && c.UsedPct != nil {
			item(fmt.Sprintf("%s: %.0f%% used so far (read %s), resets %s", name, *c.UsedPct, at(c.ReadAt), at(c.ResetsAt)))
		}
		for _, x := range l.Resets {
			switch {
			case x.UsedPct == nil || x.UnusedPct == nil:
				item(fmt.Sprintf("%s: reset %s, use not known", name, at(x.ResetsAt)))
			case x.Stale:
				item(fmt.Sprintf("%s: reset %s, at least %.0f%% used and at most %.0f%% unused (last reading %s)",
					name, at(x.ResetsAt), *x.UsedPct, *x.UnusedPct, at(x.ReadAt)))
			default:
				item(fmt.Sprintf("%s: reset %s, %.0f%% used, %.0f%% unused", name, at(x.ResetsAt), *x.UsedPct, *x.UnusedPct))
			}
		}
	}

	head("Limit hits")
	s := fmt.Sprintf("%d in this period", r.Hits.Count)
	if full {
		s += fmt.Sprintf(", %d in the one before", r.Hits.PreviousCount)
	}
	item(s)
	for _, h := range r.Hits.Latest {
		kind := "limit"
		if h.Type != nil {
			kind = strings.ReplaceAll(*h.Type, "_", " ") + " limit"
		}
		item(fmt.Sprintf("%s  %s  %s", at(h.TS), h.SeatName, kind))
	}

	if len(r.BusiestHours) > 0 {
		head("Busiest hours of the day")
		for _, h := range r.BusiestHours {
			item(fmt.Sprintf("%02d:00-%02d:00: %d replies, %s estimated", h.Hour, (h.Hour+1)%24, h.Replies, usd(h.APIUSD)))
		}
	}
	_, err := io.WriteString(w, b.String())
	return err
}

// change is the move from before to now: "+12%", "new", "none now" or "same".
func change(now, before float64) string {
	switch {
	case before == 0 && now == 0:
		return "same"
	case before == 0:
		return "new"
	case now == 0:
		return "none now"
	}
	return fmt.Sprintf("%+.0f%%", (now-before)/before*100)
}
