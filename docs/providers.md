# Providers: the agent CLIs Watchyard knows

Watchyard started as a Claude Code tool. A **provider** is one agent CLI it can report on and
hand work to: `claude` (Claude Code), `grok` (xAI Grok Build, see [grok.md](grok.md)), `agy`
(Google Antigravity CLI) and `codex` (OpenAI Codex CLI, see [Codex](#codex)). Each one sits behind the same small interface (`internal/provider`):
install detection, accounts, plan usage, models, browser links and per-job usage. Watchyard
reports measured facts per provider; it never routes work to a non-Claude provider on its own.

## Commands

| Command | What it does |
|---|---|
| `wy providers` | each provider: installed or not (and its version), its accounts, plan usage, models and links |
| `wy providers --json` | the same as a JSON array, one report per provider, in the order claude, grok, agy, codex |
| `wy providers web-reading --provider grok --account <key> --stdin` | store the grok.com rate limits the desktop app read in a Grok tab (see "Where the numbers come from") |
| `wy account list --providers --json` | `{"folders": [...], "providers": [...]}`: the folder array of `account list --json` plus the provider reports |
| `wy account list` | as before; the lines after the Claude folders now come from every installed provider other than Claude (grok as before, agy added) |

`wy account list --json` without `--providers` is unchanged: a bare array of folders.
Everything is local; no hub is needed (with one, see Hub).

## JSON

`wy providers --json` (one element shown, trimmed):

```json
[
  {
    "id": "agy",
    "enabled": true,
    "installed": true,
    "install": {"bin": "/home/me/.local/bin/agy", "version": "agy 1.4.2"},
    "accounts": [
      {
        "provider": "agy", "key": "default", "label": "agy", "email": "me@example.test",
        "signed_in": true,
        "open_url": "https://antigravity.google.com",
        "reading": {
          "known": true, "source": "cli-usage", "at": "2026-11-28T12:00:00Z",
          "windows": [
            {"key": "agy.gemini.weekly", "group": "Gemini Models", "span": "weekly", "used_pct": 0.027, "resets_at": "..."},
            {"key": "agy.gemini.5h", "group": "Gemini Models", "span": "5h", "used_pct": 0.108, "resets_at": "2026-11-28T23:00:00Z"}
          ],
          "credits": 0
        }
      }
    ],
    "models": [{"id": "gemini-4-hydrogen-high", "name": "...", "quota_group": "Gemini Models", "default": true}]
  }
]
```

A disabled provider is only `{"id": "agy", "enabled": false, "installed": false, "accounts": [],
"models": []}`. Failures that do not stop the report (a model list that would not load) are
in `"errors"`. Window keys are `<provider>.<group>.<span>`: Claude `five_hour` / `seven_day`
(the status-line names), Grok `grok.local.5h` / `grok.local.7d` (estimates, see below), agy
`agy.gemini.5h`, `agy.gemini.weekly`, `agy.3p.5h`, `agy.3p.weekly`.

## Where the numbers come from

- **claude**: no network and no extra calls. Accounts are the config folders setup already
  detects; usage is the newest status-line reading in this machine's outbox (the one `wy
  account next` uses), matched by seat, else by folder; the account id is the `oauthAccount`
  key of the folder's `.claude.json`. No reading in 7 days says so in `note`.
- **grok**: plan usage from `grok usage --json` when Grok's background service answers (kept
  as `raw`); otherwise the windows are estimates added up from the sessions Watchyard ran
  (`source: local-sessions`, `estimate: true`). Signed-in state comes from the
  `auth_method` in `~/.grok/models_cache.json`. The text of `wy account list` is unchanged
  unless grok.com limits were read (next item).
- **grok.com limits** (`grok.web.*`): the desktop app reads grok.com's own rate limits inside
  a Grok tab and hands them over with `wy providers web-reading --provider grok --account
  <key> --stdin` (`<key>` is a configured grok account or `default`; no other provider). They
  are grok.com's limits, not Grok Build's plan quota. Stdin is JSON of at most 16 KiB:
  `{"at": RFC 3339, "windows": [{"key": "grok.web.<name>" (`^grok\.web\.[a-z0-9._-]{1,60}$`),
  "label": text (80), "span": "2h", "used_pct": number or null (clamped to 0-100),
  "resets_at": RFC 3339 or null, "remaining": integer or null, "total": integer or null}],
  "note": text (200)}`, at most 16 windows; nothing else is kept. It is written atomically,
  mode 0600, to `<state>/providers/web-grok-<key>.json` (an `at` more than 5 minutes ahead of
  the clock becomes now). For 30 minutes after `at` the windows lead the account's reading
  (before the local estimates), with `label` ("grok.com limits · Grok 4 (2h)") and optional
  `remaining`/`total`; when one has a `used_pct` the reading is `known` with source `web`
  (source stays `cli-usage` when grok printed its plan usage). `wy providers` and `wy account
  list` then show "grok.com limits · Grok 4 (2h): 12% used, resets in 1h20m" instead of the
  unavailable line. An older reading is ignored and, when the reading has no note, adds
  "grok.com limits last read <age> ago"; a missing or corrupt file is ignored. A hub that
  predates the `label`, `remaining` and `total` window fields drops them and stores the rest.
- **codex**: see [Codex](#codex).
- **agy**: `agy -p /usage`, `/model` and `/credits` with `--output-format json`, `agy models` and
  `agy remote-control status`. Each call has a 30-second timeout and its answer is reused for
  5 minutes (`usage_poll`), kept in `<state>/providers/` (mode 0600). The email comes from
  agy's own log (`~/.gemini/antigravity-cli/log/cli-*.log`). When `/usage` exits 2 the login
  is an API key: the account is signed in with `auth_note` "api-key, no plan quota" and no
  windows. `remaining_fraction` becomes `used_pct` = (1 - fraction) x 100. These slash
  commands read state; they do not run a model turn.

## Browser links

`open_url` on an account is the provider's web origin (`https://claude.ai`, `https://grok.com`,
`https://antigravity.google.com`, `https://chatgpt.com/codex`, or config `open_url`). An agy conversation links to
`<open_url>/r/<instance>?p=c%2F<conversation id>` when `remote_control` is on and
`agy remote-control status` names an instance; with no instance there is no session link.
`wy agy run` starts its runs with `--remote-control` while `remote_control` is true (the
default), so they can be followed in the browser; set it to false to opt out. Watchyard never
starts the standalone remote-control daemon.

## Codex

`codex` is OpenAI's Codex CLI. This adapter was written from the public source at tag
`rust-v0.180.0` of `github.com/openai/codex` (`codex-rs/exec/src/cli.rs`,
`conversation_options.rs`, `exec_events.rs`, `event_processor_with_jsonl_output.rs`;
`cli/src/login.rs`; `app-server-protocol`) and the pages "Non-interactive mode" and
"App Server" on learn.chatgpt.com. **It has not been run against the real CLI**: the tests use
a fake `codex` written from those sources (`internal/codexcli/testdata`). See the list below.

### What is read, and how

| Fact | Call | Notes |
|---|---|---|
| installed, version | `codex --version` | `codex` on PATH, else `~/.local/bin/codex`, else `providers.codex.bin` |
| signed in | `codex login status` | exit 0 is signed in. Only the login method is kept: the text can show part of an API key |
| email, plan, user id | `codex app-server`, `account/read` with `refreshToken: false` | |
| 5-hour and weekly limits | `codex app-server`, `account/rateLimits/read` | windows `codex.5h` and `codex.weekly` (another length is `codex.<length>`), with their reset times. Only the main limit is shown, not the per-model ones |
| models and their efforts | `codex app-server`, `model/list` | the default is codex's, or `providers.codex.default_model` |

`app-server` speaks JSON lines over stdin and stdout and is marked experimental by codex
itself. Watchyard starts it, sends `initialize` and the three reads, closes its stdin and waits
2 seconds for it to exit before killing it; no model turn runs. It sets
`CODEX_INTERNAL_APP_SERVER_REMOTE_CONTROL_DISABLED=1` (codex's own marker), so a remote control
you turned on in codex is not brought up by a reading. Codex may still do its own start-up work
(a token refresh, model and plugin cache updates). This starts whenever Watchyard reads codex's
usage and the cache is older than 5 minutes (`wy providers`, `wy account next`, `wy tick` with a
hub, the desktop app); `providers.codex.enabled = false` stops it. The answers are reused for 5 minutes (`providers.codex.usage_poll`), kept in
`<state>/providers/` (mode 0600). An API-key login has no plan limits ("api-key, no plan
quota"). When `app-server` will not answer, the account still shows as signed in, with the
reason in place of the limits. `auth.json` is never opened.

### Accounts

`wy codex account add <key> [--home DIR]` (default `~/.codex-<key>`) creates the folder,
records it and prints `CODEX_HOME=<dir> codex login` for you to run. The default account is
`CODEX_HOME`, else `~/.codex`. `wy codex account list` shows them.

### Running a job

`wy codex run [--account K] [--dir D] [--model M] [--effort E] [--sandbox MODE] [--yolo]
[--skip-git-repo-check] [--resume ID] [--timeout 30m] [--task-kind K] [--source lane|bench]
[--job-ref R] [--bench-task T] [--json] <prompt | ->`

runs `codex exec --sandbox MODE [resume] --json [flags] [ID] -` with the prompt on stdin.
Without `--sandbox` or `--yolo`, `--sandbox read-only` is passed, on a resumed thread too. Left
to itself codex would take `sandbox_mode` from `config.toml`, else `workspace-write` in a project
it has a trust decision for, and a resumed thread would keep the sandbox it was saved with. No
other flag is added that you did not ask for; codex requires a git repository. `--yolo` is
`--dangerously-bypass-approvals-and-sandbox`.
`--effort` needs a codex that has the flag (0.150.0 does not, 0.180.0 does).

It prints the last agent message and, on stderr, the thread id, tokens, quota and job id.
`--json` prints `{"response", "run": {"thread_id", "turns", "usage", "failed", "error"},
"job"}`. At `--timeout` codex gets SIGTERM, then is killed after 5 seconds; a run cut off that way
records no job. Exit 1 when codex exits non-zero, a turn fails or none completes; 3 without codex.

Every run that printed events is recorded as a job:

- **Tokens** come from `turn.completed`. codex counts cached input inside `input_tokens`;
  the job stores uncached input as `tokens_in` and cached as `tokens_cached`, as the other
  providers do. `reasoning_output_tokens` is `tokens_thinking`.
- **A resumed run records no tokens** (0, unknown). In the source, a new process counts a
  thread's usage from zero, so the first report of a resumed thread can include turns already
  recorded.
- **Model and effort** are what you passed, else empty: the events name neither, and codex's
  own config decides.
- **Cost** is null: codex reports none, and Watchyard has no cited prices for its models
  (`wy job facts` lists none).
- **Quota** is the change of the 5-hour window between a read before and after the run
  (`quota_est: true`); null without such a window or when it reset in between.

`wy account next` offers codex accounts like agy's: the 5-hour and weekly limits, the picker
modes and caps, and the median `quota_pct` of the last 7 days of jobs as the 5-hour
projection. `wy bench run --provider codex` passes `--yolo` and `--skip-git-repo-check`, in
its scratch copy.

### No browser link per session

A local `codex exec` thread has no page, so a codex session never has a link. The account link
is `https://chatgpt.com/codex` (config `open_url`).

### Not proven against the real CLI

- Every command and answer above: they are taken from the source, not from a run.
- The output format of `codex --version` (shown as it is printed).
- Whether `usage` on `exec resume` really includes earlier turns (not recorded either way).
- Whether `reasoning_output_tokens` is part of `output_tokens` (both are stored as reported).
- What `app-server` writes into `CODEX_HOME` while it answers, and how long it takes.
- Windows: the tests' fake CLI is a shell script.

Not built: codex sessions as peers, `status` and `adopt` of codex sessions, per-session usage
(`rollout` files are not read), and a Codex tab in the desktop app.

## Board

The web board and the phone app show provider accounts next to Claude ones. Accounts has one
tab per provider that has a seat (`#/accounts/grok`, `#/accounts/agy`, `#/accounts/codex`; Claude stays at
`#/accounts`). A provider account shows "<Provider> signed in" or "signed out", its models,
the reading note and an Open link to its `open_url` (https only; otherwise the provider's
default origin). Window bars use the provider's own labels (for example "Gemini 5h" or
"Local spend 5h"). An estimated window is never shown as a limit: an account with no real
limit window reads "limit information not available; try running it to see". A session card links "Open in <Provider>" when a session link
exists (none for Grok). The board TUI and `wy board` open claude.ai and antigravity.google.com
links only.

Fit (`#/fit` on the web, a section of Analytics on the phone) lists, per task kind, each
provider and model with n, pass rate (blank below the hub's minimum samples), median cost
and median time from `GET /v1/fit`, for 7, 30 or 90 days. It shows counts only: no ranking
and no quality words.

## Config

Every key is optional (`wy config set providers.agy.usage_poll 2m`):

```toml
[providers.agy]
enabled = true            # false: reported as disabled, never run
bin = ""                  # path to the CLI; empty finds it on PATH, then ~/.local/bin
default_model = ""        # marks the default in the model list (agy: else /model)
open_url = ""             # account link; empty is the provider's site
usage_poll = "5m"         # how long a plan reading is reused; "0" asks every time
remote_control = true     # agy: session links, and `wy agy run` passes --remote-control

[providers.agy.accounts.default]
label = "gemini"
colour = "blue"
```

`providers.codex` takes the same keys (`usage_poll` is `5m` too; `remote_control` does nothing).

Account keys are the folder for Claude (`providers.claude.accounts."~/.claude-2".label`) and
`default` for grok, agy and codex. `default` is the CLI's own home. Add more with a `home`:

```toml
[providers.grok.accounts.two]
home = "~/.grok-2"        # absolute or ~/; the account's own CLI home
```

## Accounts for grok, agy and codex

`wy grok account add <key> [--home DIR]` and `wy agy account add <key> [--home DIR]` write the
`home` into config and create the folder (mode 0700; default `~/.grok-<key>` or `~/.agy-<key>`).
They print the login command for you to run yourself, and never log in:

- grok: `GROK_HOME=<dir> grok login --device-auth`. `GROK_HOME` is how Watchyard isolates the account.
- agy: `HOME=<dir> agy`. agy ignores `ANTIGRAVITY_*` variables, so the account is a `HOME`
  override (its data lives in `<dir>/.gemini/antigravity-cli`). Anything else that agy starts
  also sees that `HOME`, so git config and ssh keys are looked up there; put them in the
  folder or use the default account for such work.

To name a login you already have, point an account at the CLI's own folder (`~/.grok`, or
`GROK_HOME` if set, for grok; the real home, `~`, for agy):
`wy grok account add grok-1 --home ~/.grok` and `wy agy account add agy-1 --home ~`. That
creates nothing and needs no sign-in: the account IS the existing login, it replaces the
synthetic `default` in lists and counts, `--account default` (or no `--account`) still means
it, and a second account on that folder is refused. Records written before the rename carry
account `default` (or none): sessions and `wy grok list` still match them, but `wy fit` and
the hub group by the stored key, so earlier runs show under `default` and new ones under
`grok-1`. Nothing is migrated. Later accounts: `grok-2`, `agy-2`, and so on.

`wy grok account list` and `wy agy account list` show each account, its home and its label.
`wy grok run --account <key>`, `wy agy run --account <key>` (also `status`, `usage` and `adopt`
for grok) run, read usage and discover sessions per account. The job record carries the
account. Usage is polled per account and reaches the hub as separate seats.
`wy account next --task-kind` and `wy fit` list every provider account on its own row
(`provider`, `account`, `model`), with `room` per account where usage is known.

## agy remote control

An agy account's `open_url` is its remote-control page (`<origin>/r/<instance>`) when
`remote_control` is on and agy names an instance, so the board's Open link reaches it.
`wy agy rc status [--account K]` and `wy agy rc stop [--account K]` pass through to
`agy remote-control`. There is no `rc start`: runs start RC themselves. The RC daemon is one
systemd user unit with a fixed name, so accounts that use a `HOME` override may share it;
this has not been tested. The board and hub have no session stop action, so `wy agy rc stop`
is the control.

## Jobs

A job is one piece of work given to one provider and model. `wy job` keeps one record per
job in `<state>/jobs/outcomes.jsonl` (append-only JSON lines, mode 0600, the last torn line
skipped): an `{"kind":"outcome","outcome":{...}}` line when it is recorded or updated, and a
`{"kind":"verdict","record_id":...,"verdict":{"by","verdict","at"}}` line per verdict.

```sh
wy job record --provider claude --model claude-opus-4-7 --task-kind db --job-ref PR-12 \
  --tokens-in 1200 --tokens-out 300 --cost-usd 0.42 --duration 95s   # prints the id
wy job verdict <id> pass --by test             # or --by self / --by reviewer:<handle>
wy job verdict <id> --override fail            # the owner: pass or fail, beats the rest
wy job list [--json]
wy job measure [--window 30d] [--min-samples 5] [--json]
wy job facts [--json]                          # the capability facts, with config overrides
```

A record holds `schema`, `record_id`, `machine`, `provider`, `account`, `model`, `effort`,
`task_kind`, `source` (`lane` or `bench`), `job_ref`, `bench_task`, `tokens_in`,
`tokens_out`, `tokens_cached`, `tokens_thinking`, `cost_usd` and `quota_pct` (null when
unknown), `quota_est`, `duration_ms`, `started_at`, `updated_at`, `verdicts` and the
effective `verdict`. Ids are ULIDs, or `$WY_JOB_ID`.

**Task kinds** are config, not code: `tasks.kinds` (default camera, db, search, admin,
bounded-fix, refactor, review). An unknown kind is refused with the list of configured ones.

**Verdicts.** `self` is recorded but never counts. A job passes when the tests (`test`) and
every reviewer (`reviewer:<handle>`) say pass; any fail makes it fail; only one of the two, or
a `partial`, makes it partial; none is `unknown`. An owner `--override` replaces all of it.

**Provider runs.** `wy agy run` always records its job: tokens from agy's run JSON, the
duration agy reports, and `quota_pct` as the change of the model's quota group 5-hour bucket
between `/usage` before and after the run (`quota_est: true`; other work on the account in
the meantime counts too, and a reset in between leaves it null). agy prices are unknown, so
`cost_usd` stays null. `wy grok run` records only with `--task-kind` or `$WY_JOB_ID` set
(otherwise its output is unchanged): tokens and cost from `grok usage <session>`.
With `$WY_JOB_ID`, a run adds its usage to that id's record of the same provider, creates the
record under that id when there is none, and, when the id is another provider's job (a Claude
job handing work on), records a new job whose `job_ref` is that id. A Claude session started
with `$WY_JOB_ID` whose record exists (`wy job record --id "$WY_JOB_ID" --provider claude`)
gets its `duration_ms` brought up to date on each Stop hook; its tokens are not filled in.
A failure to record warns and never fails the run.

**Measure.** `wy job measure` groups the jobs started in the window by provider, model and
task kind: `jobs`, judged `n`, `pass`, `fail`, `partial`, `lane_n`, `bench_n`, and
`pass_rate`, `median_cost_usd`, `median_quota_pct` and `median_duration_s`, which stay null
below `tasks.min_samples` judged jobs (default 5) or with no values.

## Capability

`internal/provider/capability` holds the facts about each model that are known, not measured:
efforts, context sizes, prices (USD per million tokens; agy prices unknown), quota group and
plan notes, each with its source. Quality is never a fact: it is only measured. Config can
override a price or turn a model off:

```toml
[tasks]
kinds = ["camera", "db", "search", "admin", "bounded-fix", "refactor", "review"]
min_samples = 5
window = "30d"            # or a Go duration ("720h")
defaults = { db = "grok/grok-4.7" }   # optional pins, kind -> provider/model

[capability."agy/gemini-4-hydrogen-high"]
price_input = 1.25
price_output = 10
price_cache_read = 0.31
price_note = "owner estimate"
source = "https://..."
disabled = false
```

## Hub

With `hub.url` set, `wy tick` sends the hub (at most once per 5 minutes) a `provider_usage`
record for each signed-in Grok, agy and codex account and a `job_outcome` record for each job outcome
the hub has not seen in its newest form (record.md 4.14, 4.15). Claude's usage keeps flowing
as before.

On the hub each non-Claude account is a seat of its own: account `<provider>:<stable id>` (a
hash of the provider user id or email; the email is not sent), org `<provider>`. The API adds,
without changing any existing field:

- `Seat` (`GET /v1/accounts`, overview): `provider` (`claude`, `grok`, `agy`, `codex`), `open_url`
  (https only, else null), `models` (the provider's model list, `[]` for Claude) and
  `reading_note` (why a reading has no numbers, else null). A non-Claude seat's `windows` are
  its newest reading.
- `Window`: `label` (a grok.com window's own text, else the span or key), `remaining` and
  `total` (grok.com counts, absent otherwise), `group` (agy quota group, null for Claude) and `estimate` (numbers Watchyard summed
  itself, such as Grok's own runs). A non-Claude window's `source` is the reading's source.
- `GET /v1/usage`: each seat has `provider`; `?provider=grok` keeps one provider's seats.
- `GET /v1/fit`: the `wy job measure` shape over every machine's outcomes; `?task_kind=`,
  `?provider=`, `?window=` (`30d` by default, at most `366d`) and `?min_samples=` (5 by
  default; `pass_rate` is null below it).
- The `fit` stream event (`{"at": ...}`) when a job outcome is stored or its verdict changes.

A hub before this release stores both kinds untyped and shows nothing new; a hub that knows
grok and agy but not codex shows codex seats and stores codex jobs untyped (update the hub
first).

## Picker settings for grok, agy and codex

A grok, agy or codex account takes the same picker mode as a Claude one: the owner's mode on the board
(hub `seat.pick_mode`, `pick_off`, `drain_until`; set with `PATCH /v1/accounts/{seat}`, which
already accepts any provider's seat) or `next.accounts.<label>.mode` on this machine, by the
account's label (`agy`, `codex`, ...) or email, not its key `default` (the machine
wins, then the hub). Nothing new is stored on the hub, so there is **no schema migration**. Caps
stay in local config (`next.accounts.<key>.cap_5h`, `cap_7d`, `reserve_pct`), as for Claude.

| Mode | Effect on `wy account next --provider grok\|agy\|codex` (and the "Also available" entries) |
|---|---|
| normal (none) | offered and picked while it has room; most room first |
| protected | picked only when named (`--account K`) or when no other account of that provider can take the job. Its 5h and weekly windows get the protected caps (60 and 70) |
| drain | an active drain (until its time) is preferred over every other account while it has room |
| off | never offered, never picked, refused even when named; no run command or models are printed |
| aggressive | like normal |

Caps apply only to windows that exist and are measured. **agy** has a 5h and a weekly window
per quota group (Gemini; Claude and GPT), and each is capped on its own: an account is not
usable when every group is at or over its cap. **codex** has a 5h and a weekly window in one
group. **grok** has no plan window (usage is not
reported), so there is nothing to cap: a `cap_5h` set on a grok account is ignored and the
entry says so ("a cap is set but grok has no plan window to cap"). `hours`, `days` and
`exclude` do not apply to provider accounts.

`wy account next --provider grok|agy|codex --exec` picks the account by these rules (`--account K`
names one) and passes it to `wy <provider> run --account K`. `wy agy run` itself is not gated:
run directly, it does what it is told. With no signed-in account seen, `--exec` launches as
before.

### Jobs and the 5-hour cap (agy)

Neither the mover nor the calibration code knows grok, agy or codex: they read Claude's measured
5-hour burn and per-account factors. For an agy account the only burn signal is each finished
job's `quota_pct` (the points the 5h bucket moved around the job: an estimate, other work moves
it too), with its model's quota group. The offer uses it as a projection: the median `quota_pct`
of the account's agy jobs of the last 7 days, per group, is what one more job is expected to
use. A capped account (protected, or an explicit `cap_5h`) is **not offered** when
`used + median job > cap` in every group, and `wy account next --explain` shows "cap Gemini Models 5h: 60% (55%
used, 65% after one more job) (over)" (the plain output shows only the mode in the header and
"not usable now: <reason>"). The weekly window has no projection, only the cap.
A `--resume` job runs on the same account (the session lives in its folder) and is a job like
any other for this purpose; nothing is moved mid-job.

Not built: a rate-based projection for running jobs (burn per hour of a live `wy agy run`,
checked against the cap and the reset, as the Claude mover does), and moving an agy job
between accounts. agy sessions are bound to an account's own HOME, so a move is a new job, not
a switch; that and the missing calibration make a mover unsound until agy burn per hour is
measured.

## Routing facts, fit and bench

These read the job records described under Jobs. They give facts only; quality stays unknown.

- `wy account next --task-kind K` adds an `advice` block: per provider and model, the judged
  jobs of that kind, the pass rate (blank under `tasks.min_samples`), median cost and minutes,
  sorted by provider. The Claude pick is the same with or without it. `--provider P` is valid
  alone it prints that provider's entry; with `--exec` (which needs `--task-kind`) and `grok`, `agy` or `codex` it runs that
  `wy <provider> run` with the task kind, and only when `next.may_launch = true` (default false). A
  non-Claude provider is never picked automatically, but every `wy account next` output ends
  with an "Also available for simpler work" section (JSON: `alternatives`) listing each
  signed-in grok, agy and codex account with limits, models and run commands.
- `wy fit [--task-kind] [--provider] [--window] [--hub] [--json]` shows one row per provider,
  model and task kind from `<state>/jobs/outcomes.jsonl`, or from the hub's `GET /v1/fit` with
  `--hub`.
- `wy bench run` loads a suite (`suite.toml`, task folders with `task.toml`, `prompt.md`,
  `check.sh` and an optional `repo/`; see `examples/bench`). It copies each task repo into
  `<state>/tmp`, runs the named providers (grok, agy and codex only; Claude jobs are recorded with
  `wy job record`), runs the check with `BENCH_TASK_DIR` set and records a `source=bench` job
  with a `test` verdict. A plan over the suite's `spend_cap_usd` exits 2 and runs nothing;
  reaching the cap mid-run skips the rest. `--dry-run` prints the plan. The default suite is
  empty.
- Verdicts: a bench job is judged by its check alone; a lane job needs a test pass and a
  reviewer pass (`jobs.EffectiveVerdictOf`). An owner override still wins.
- `hook.providers_line` (default true; set false to silence) adds one short line at session
  start naming the providers that are enabled and installed (nothing when that is Claude alone) and pointing at `wy fit` and the providers skill.
- Peers records carry `provider` and `model` for hosted (non-Claude) sessions.
- `scripts/grok-lane` is a shim over `wy grok run`, and the plugin has a `providers` skill.

## Safety

Watchyard never reads `oauth_creds.json`, `auth.json` (grok's or codex's), `.credentials.json` or any other token
file, never prints the `identity` field of Grok's models cache, never runs a prompt to read
usage and never starts the agy remote-control daemon on its own (`wy agy run` passes
`--remote-control` to the run it starts, unless `remote_control = false`). Tests use fake
binaries and fixtures only.

## Not built yet

- Automatic routing by provider: `wy account next` picks Claude folders only and launches
  grok or agy only when named with `--provider`.
- Per-job usage queries for claude and agy (`JobUsage` returns "unsupported"; `wy agy run`
  records agy usage itself, and a Claude job's tokens are not filled in).
- The picker still skips non-Claude seats.
