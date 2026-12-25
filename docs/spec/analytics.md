# Analytics

Status: spec v1. The analytics reports live on the hub. Implemented in `internal/hub/api/analytics.go` and
`internal/hub/store/analytics.go`; shown by the web board (`webui/static/views/analytics.js`,
`#/more/analytics`) and the phone app (More, Analytics). The shapes are in
[api.yaml](api.yaml) (`GET /v1/analytics/{report}`, scope `read`).

## 1. What it measures

Token reports come from `token_row`, the API responses found in transcripts (record.md). They
are exact counts for Claude Code only (no chat or cowork). `api_usd` prices the counters at API
list prices (`internal/scan/pricing.go`, longest model prefix first; cache writes cost 1.25x
(5 minute) and 2x (1 hour) the input rate). It is a common yardstick, not a bill: subscriptions
are not charged in dollars. A model with no known price counts 0 and its replies are in
`unpriced_replies`.

Limit reports (`limits`, `hits`) come from `usage_window` and `limit_hit`, the official numbers
claude.ai and Claude Code gave, only while something was collecting them.

## 2. Query

`GET /v1/analytics/{report}?from=&to=&days=&seat=`

| Param | Meaning |
| --- | --- |
| `from`, `to` | Days, `YYYY-MM-DD`, both inclusive, in the hub's time zone. `to` defaults to today, `from` to the day that makes the range `days` long. At most 366 days. |
| `days` | Length of the range when `from` is not given (1-366, default 30): `?days=7` is the last 7 days ending today in the hub's zone, so a client need not know the zone. |
| `seat` | One seat id, or `unattributed` for rows with no seat (their session's seat was not known). Default: every seat. |

Errors, as everywhere (`{"error": message, "code": ...}`): `404 not_found` for a report not in the
list below or a `seat` that does not exist; `400 bad_request` for a `from` or `to` that is not a
date, `days` not 1-366, `from` after `to`, or a range over 366 days. Nothing else is rejected: unknown query
parameters are ignored.

One report runs at a time. The others wait for their turn without holding a database connection, so
auth, ingest and the board's own reads and settings changes never queue behind a report. The wait
has its own limit: a report still waiting after 120 s answers `503 unavailable`. Once it holds the
slot, its queries are cancelled after 45 s. daily and heatmap share one token scan, and
models, projects and sessions share the other; a shared scan is reused for 60 s.

Every reply starts with `report`, `from`, `to`, `tz` and `seat` (the filter, null for all), so a
client can show the range the hub chose.

## 3. Days and time zone

A day is a day of the hub's time zone: the `hub.tz` setting, else the hub machine's own zone,
else UTC (the zone the alert rules use, push.md 2), or the zone the client names with `?tz=` (an IANA name; the board
passes the viewer's, so "When you work" is in local hours). `tz` in the reply says which. Token rows are summed in 15-minute
buckets and the buckets assigned to days and hours, so zones such as Asia/Kolkata (UTC+5:30) and
daylight saving changes come out right. `rollup_daily` is not used: it fixes the zone when it is
built.

**Rollup.** A long range over `token_row` takes minutes on a small hub, so the hub also keeps
`token_rollup`: the same sums per 15-minute bucket, session, seat, model and project, with the
first and last reply time. Every write of a token row updates it in the same transaction. The
rows already stored when a hub upgrades are summed after it starts, in small resumable batches
that leave ingest its turn; until they all are, the reports read `token_row`. Both give the
same figures. `wy hub prune` removes token rows and keeps their sums, so the reports still
show pruned days.

**Pruning and retention.** `wy hub prune` deletes raw rows in small transactions, so ingest goes
on beside it; `token_row` is cut at a 15-minute boundary, and a reply whose row was pruned is not
counted again when it is sent again. The hub deletes nothing by itself unless `wy hub retention
<age>` (30d or more) is set; it then prunes to that age once a day. `off` turns it off. Copies the
hub made before a migration (`hub.db.pre-v*.bak`) are listed by `wy hub prune` and never removed.

## 4. Reports

| Report | Reply | Notes |
| --- | --- | --- |
| `daily` | `totals`, `days`, `seats` | `days` has every day of the range, zero-filled. `seats` is the total per seat, dearest first. |
| `models` | `models` | Per model id with a display label (`Opus 4.6`), dearest first. |
| `projects` | `projects` | Per project path, sessions and last activity, the 50 dearest. |
| `heatmap` | `api_usd`, `replies` | 7 weekdays (0 = Sunday) by 24 hours of the hub's time zone. |
| `sessions` | `sessions` | Per session: seat, project, models, first and last reply, the 50 dearest. |
| `limits` | `windows` | `usage_window` rows that reset inside the range: peak, final, unused percent. |
| `hits` | `hits` | "You've hit your limit" replies, one per seat, type and reset time; `wait_s` is the time to the reset. |
| `summary` | see section 7 | This week or month against the one before. |

Every counter row is `input`, `output`, `cache_5m`, `cache_1h`, `cache_read`, `replies`,
`api_usd`, `unpriced_replies`. Lists are never null. Ties in cost sort by name or id so the
order is stable. The board's and the phone's account pickers list accounts in the owner's
order (`seat.order`, pwa.md 3.0), not by cost.

**History.** A `daily` day that is before the first `token_row` of the hub (any seat) and has
Claude Code's own totals from `history_day` (the history import) has `source: "history"`: only
`total_tokens` and `replies` (its message count) are set, the cost is 0, as the file has no
split by counter and no usage in dollars. Every other day has `source: "transcripts"`.

## 5. Not here

Pace and "which account next" are the overview's `pace` and the
Accounts screen, not a report here. Per-day limit consumption, credits, surface splits and hook activity. They
are not in these reports.

## 6. The `wy analytics` command

```
wy analytics [daily|models|projects|heatmap|sessions|limits|hits] [--days N] [--from D] [--to D] [--seat S] [--json]
```

Read only; the default report is `daily`. `--days`, `--from`, `--to` and `--seat` are the query
of section 2. Text mode prints the range line (`from`, `to`, `tz`, seat), then plain aligned
tables of the hub's numbers (nothing is recomputed, cost included): `daily` a totals line, one
row per day and one per seat; `heatmap` a 7 by 24 block of shade characters. Times (`LAST`,
`RESETS`, `WHEN`) print as `YYYY-MM-DD HH:MM <zone>` in the range line's `tz`, not raw UTC. `--json` prints
the hub's reply, indented.

It needs the `read` scope. This machine's own token (`wy connect`, kind `machine`) has `write`
only (tokens.md 3) and is never sent to this endpoint; the command uses the board token that
`wy board connect` saves (terminal.md T3), and says so when there is none. Exit codes: 0; 1 any
other failure (a 400 or 404 shows the hub's message); 2 usage; 3 the hub refused the token (401,
403); 4 no `hub.url` or no board token; 5 hub unreachable.

## 7. The summary report, `wy report` and "This week"

`GET /v1/analytics/summary?period=week|month` (default `week`; anything else is `400`) puts this
week or month next to the one before, from the data the other reports already use. Nothing new
is collected or stored, and nothing leaves the hub. `seat` and `tz` work as in section 2;
`from`, `to` and `days` do not choose its range.

**Periods.** `week` is the 7 days ending today and `month` the 30 days ending today (not a
calendar week or month), in the zone of section 3. Today is not over, so the current period runs
to now (rounded up to the next quarter hour, `through`) and the period before it, `previous`,
runs to the same time of day 7 or 30 days earlier. Both are the same length, give or take a
change to daylight saving time.

**What is exact and what is an estimate.**

- `tokens` (all five counters added) and `replies` are exact counts of what Claude Code wrote to
  transcripts on machines that report to this hub. Chat, cowork and machines without `wy` are not
  in them, and neither are imported history days (section 4).
- `api_usd` is an estimate: the API list price of the same tokens, not a bill. Replies of models
  with no known price are counted in `unpriced_replies` and cost 0.
- Limit percentages are the numbers claude.ai and Claude Code reported. "Used at reset" is the
  last reading seen before the reset. When that reading is more than 1 h older than the reset
  (`stale`), more may have been used and less left unused.

**How far back the comparison reaches.** `data_since` is the hub's first reply. `compare` is
`full` when it is at or before the start of the previous period, `partial` when it falls inside
it, `none` when there is nothing before the current period (a new hub, or no data at all).
Changes and percentages are given only when `full`. A machine or account added to an older hub
part way still reads as growth.

**Contents.**

| Field | What |
| --- | --- |
| `totals`, `accounts`, `projects`, `models` | Rows of `id`, `name`, `tokens`, `replies`, `api_usd`, `unpriced_replies` and `prev_tokens`, `prev_replies`, `prev_api_usd`, dearest first. A row that only the previous period has is listed, with zeros now. `projects` and `models` list 10 and add the rest up in one more row (`id` `"+other"`). Projects show their last path part, the full path where two share one; subagent folders (`agent-<hex>`) are one row. |
| `limits` | One entry per seat and 7-day window key: `current` (the window still open: `used_pct`, `resets_at`, `read_at`; null when none is known) and `resets`, the windows that reset inside the current period (`used_pct`, `unused_pct`, `read_at`, `stale`). 5-hour windows are not listed. |
| `hits` | `count` and `previous_count` of limit hits (counted as the `hits` report does), and `latest`, the newest 10 of the current period. |
| `busiest_hours` | Up to 3 hours of the day (0-23), summed over the period's days, most replies first. |
| `changes` | Up to 3, only when `compare` is `full`: the accounts, projects and models whose estimated cost moved most against the previous period, each with a sentence (`text`). A kind with only one entry says nothing the total does not, so it is left out; when that leaves nothing, the total's change is given. Changes under 1 cent are none. |

**`wy report [--week|--month] [--json|--md]`** (default `--week`) prints this report in plain
words and aligned tables; `--md` prints the same as Markdown; `--json` prints the hub's reply.
It needs the same token as `wy analytics` and has the same exit codes (section 6). A hub too old
to serve the report answers 404, which is shown.

**"This week"** is a card at the top of the board's Analytics screen with the same numbers:
`period=week`, every account, days in the hub's zone (not the viewer's, so it agrees with
`wy report`). It does not follow the range chips or the account picker. A hub that does not
know the report shows no card.
