# Changelog

All notable changes to Watchyard are recorded here. The format follows
[Keep a Changelog](https://keepachangelog.com/en/1.1.0/), and versions follow
[Semantic Versioning](https://semver.org/spec/v2.0.0.html).

## [Unreleased]

### Fixed

- **A failed or interrupted hub upgrade leaves the database as it was.** Each migration was
  committed on its own, so a full disk or a kill half way left a schema that neither the old hub
  nor the newest copy could use, and every restart added another full copy.
- **A backup that is killed no longer looks like a backup.** `wy hub backup` and the copy made
  before a migration wrote straight to the final name, so a kill, a reboot or a power cut left a
  truncated, unreadable file there. They are now written as `<name>.part-*` and renamed when
  complete. A partial copy left by a killed upgrade is removed at the next one.
- **A newer `wy` no longer migrates the database under a hub that is still running.** Any
  `wy hub …` or `wy keys` command did, so the older hub wrote on into a schema it did not know
  and could not start again. They now say to restart the hub first, and no hub can start while
  one of them migrates.
- **`wy hub backup` only reads the database.** Run with a newer `wy`, it migrated `hub.db` first,
  under a hub still running the older version, and the "backup" had the new schema, which the old
  version cannot open. With no database at the path it now fails instead of writing an empty one.

## [1.4.0] - 2026-12-22

Smart Account Switch, Grok and Antigravity accounts next to Claude ones, and a faster hub.

**Updating:** update the hub first, then the machines (`wy update`), then the plugin. The hub
copies its database before it migrates (schema 21 to 28), so it needs free disk space of about the
database's size. An older `wy` can't open the new database; to go back, restore that copy.

### Added

- **`wy account next --account <label>` and `--exclude <label,label>`** (setup.md 8.5, Flags).
  `--account` now places a Claude session on that account or on none (its reason, exit 4); it
  was ignored and another account was leased. `--exclude` leaves accounts out of the pick.
- **Desktop app for Intel Macs** (#17): releases carry an x64 dmg next to the arm64 one.
- **Light, dark or system theme** (#16): Settings → Appearance on the board and in the desktop
  app, kept per device, System by default.
- **Desktop notification categories.** App settings → Notifications has the phone's kinds
  (Sessions, Limits, Account switch, Drain, Usage notices, Machines), each on by default.
- **Agents: task-kind advice, `wy fit`, `wy bench run` and a providers hook line**
  (docs/providers.md, Routing facts, fit and bench). `wy account next --task-kind <kind>` adds
  a facts-only `advice` block per provider and model; `--provider grok|agy --exec -- <prompt>`
  launches a job there only when `next.may_launch = true` (default false), and a non-Claude
  provider is never picked automatically. `wy fit` shows n, pass rate, median cost and time per
  provider, model and task kind (local or `--hub`). `wy bench run` runs a suite (format in
  `examples/bench`) on named providers in scratch repos, judges each run by its check script,
  records `source=bench` jobs and refuses plans over the suite's `spend_cap_usd`. New config
  keys `next.may_launch` (default false) and `hook.providers_line` (default true; silent on a
  machine with Claude alone). Bench jobs are judged
  by their test verdict alone; lane jobs still need a test and a reviewer pass. Peers records
  carry `provider` and `model` for hosted sessions. `scripts/grok-lane` is now a shim over
  `wy grok run`, and the plugin adds a `providers` skill.
- **Board: provider tabs, open links and Fit** (docs/providers.md, Board). The web board and
  phone app add an Accounts tab per provider (`#/accounts/<provider>`), provider sign-in state,
  models and an https-only Open link, provider window labels (estimated windows as spend with a hatched bar),
  "Open in <Provider>" on session cards, a provider badge in the nav, and a Fit view (`#/fit`;
  phone Analytics) of n, pass rate, median cost and time per provider, model and task kind
  from `GET /v1/fit`. `wy board` and the board TUI also open antigravity.google.com links.
- **Hub: provider accounts and job outcomes** (docs/providers.md, Hub; record.md 4.14, 4.15).
  Hub migration 0026 adds `seat.provider`, `open_url`, `models_json`, `reading_json` and
  `reading_at`, and a `job_outcome` table. New record kinds `provider_usage` (one per Grok or
  agy account, seat `<provider>:<stable id>`, org `<provider>`) and `job_outcome` (same
  `record_id` with a newer `updated_at` replaces it; resends are no-ops); `wy tick` sends both
  when `hub.url` is set, at most every 5 minutes. API additions: `Seat.provider`, `open_url`,
  `models`, `reading_note`; `Window.group` and `estimate`; `provider` and `?provider=` on
  `GET /v1/usage`; new `GET /v1/fit`; new `fit` stream event. Existing fields are unchanged,
  older seat records ingest as Claude, and an older hub stores the new kinds untyped.
- **Jobs: `wy job`, `wy agy run` and job recording in `wy grok run`** (docs/providers.md,
  Jobs, Capability). `wy job record|verdict|list|measure|facts` keeps one record per job in
  `<state>/jobs/outcomes.jsonl` (tokens, cost, plan quota used, duration, task kind, lane or
  bench, verdicts from `test`, `reviewer:<handle>` and an owner override; `self` never
  counts). `wy job measure` gives pass rate and median cost, quota and duration per provider,
  model and task kind, null below `tasks.min_samples`. New `wy agy run` runs agy headlessly and
  records the job (quota from the 5-hour bucket change, an estimate); it passes
  `--remote-control` while `[providers.agy] remote_control` is true (the default; false opts
  out). `wy grok run` records only with the new `--task-kind` or `$WY_JOB_ID`; otherwise its
  output is unchanged. The Stop hook brings a `$WY_JOB_ID` Claude record's duration up to date.
  New config `[tasks]` (`kinds`, `min_samples`, `window`, `defaults.<kind>`) and
  `[capability."<provider>/<model>"]` price and `disabled` overrides of the built-in
  capability facts.
- **Providers: `wy providers` and `wy account list --providers`** (docs/providers.md). Claude
  Code, Grok Build and Google's Antigravity CLI (`agy`) sit behind one provider interface
  (`internal/provider`): install, accounts, plan usage windows, models and browser links.
  `wy providers [--json]` reports each one; `wy account list --providers --json` prints
  `{"folders": [...], "providers": [...]}` (`account list --json` alone is unchanged). agy
  usage comes from `agy -p /usage|/model|/credits --output-format json`, `agy models` and
  `agy remote-control status` (30 s timeout, answers reused for 5 minutes; an API-key login
  shows "api-key, no plan quota"); the email from agy's log. The text `account list` lists
  agy after grok when it is installed. New config tables `[providers.<id>]` (`enabled`, `bin`,
  `default_model`, `open_url`, `usage_poll`, `remote_control`,
  `accounts.<key>.label|colour`). No credential file is read and no daemon is started.
- **`drain_ignore_5h` per account** (setup.md 8.5, Owner drain). With
  `next.accounts.<key>.drain_ignore_5h = true`, an owner-drained account ignores its 5-hour window
  while the drain is on: no 5-hour limit, switch projection, capacity or burst cap in the picker,
  no move off it for a 5-hour trigger, no 5-hour room or margin for a pull into it. The weekly
  checks stay; `--explain` / `--plan` say "5-hour window ignored (drain_ignore_5h)".
- **Drain entry slack keys and a per-account pin reserve** (setup.md 8.5, 8.6).
  `account.drain_slack` (default 2) and `account.drain_slack_protected` (default **1.5**, was 1:
  owner "1.5x instead of 1x") set how close to its weekly reset an account's drain starts, as
  a multiple of the hours its room needs; `--explain` shows it ("entry 1.5 × need").
  `next.accounts.<key>.pin_reserve_5h` / `pin_reserve_7d` give one account its own pin reserve
  per live pin instead of the global one (the weekly part already scales down toward the reset).
- **Drain aim keys** (setup.md 8.5, Drain aim). `account.drain_aim_7d` (default 96) and
  `account.drain_cap_max_7d` (default 99), each up to 100, set a draining account's far
  weekly aim and the ceiling of the switch's weekly cap for it; the picker's weekly aim, the
  owner-drain end check and the switch's caps all follow them, so an owner drain can fill the
  week to 100 now instead of only in the last 6 hours. The defaults keep today's behaviour.
- **Switches log on the board** (setup.md 8.6, Switch log; record.md 4.13). The board has a
  Switches page with every move of a session to another account on every machine, newest first:
  time, machine, session (a link to its page) and how it ran, account left and entered,
  automatic or by hand, reason, the projections behind it (5-hour and weekly level against the
  cap, burn), another organisation, the move's number in the session's path, and resumed or the
  error. A strip sums the chosen dates (moves, sessions moved, moved 2 or more times, failed,
  moves out of and into each account). Filters: machine, account, session, automatic or by hand,
  failed only, dates; paged, and fine on a phone. A moved session's page shows its path
  (`claude-3 → claude-2 → claude-6` with times). Machines send each move, failed ones too, as a
  new `switch_move` record; hub schema v24 (migration 0024) adds `switch_move`;
  `GET /v1/switches` serves it. A machine that does not send the record keeps working and shows
  nothing there. On its first tick after the update a machine also sends its last 14 days of moves
  (older lines show without projections), once. `wy move --list` takes `--since 7d` (default 1 day) and marks failed moves.
- **The picker uses the switch's projection** (setup.md 8.6, The picker and the switch). While
  the switch is on, `wy account next` places no new lane where the switch's projection (one
  shared function, `internal/projection`) of the account's measured burn plus the new lane would
  go over the switch's caps less the pin reserve; `--explain` says why.
- **Destination horizon** (`account.move_dest_horizon_min`, default 90). An aggressive account
  takes a moved session when the session fits under its caps − 5 for its expected remaining time
  (else 90 minutes), capped at that account's 5-hour reset, at least 60 minutes; a protected
  account still needs the full rule and only when no aggressive one fits. Simulator: protected
  minutes over 80 −4%, pinned and all stopped minutes unchanged (within 1%), 32% more moves.
- **Young sessions** (`account.move_young_min`, default 15; setup.md 8.6). A session's burn
  counts for the switch only once it is 15 minutes old: a lane's first minutes (reading the
  codebase, cache writes) burn several times its steady rate and the burn window then holds
  only those minutes, so two fresh lanes were moved 3 minutes after launch. The readings are
  still compared with the full meter. Simulator with a start-up burst: moves of young lanes
  whose account was under its caps 3.65 → 0.23 a day, stopped minutes not higher.
- **Cheaper moves.** When several sessions would each bring an account under its caps, the one
  with the most points freed per re-read (burn ÷ context × model factor) goes first, then the
  youngest.
- **Move notices and digest** (setup.md 8.6). Each automatic move is pushed to the phone
  ("<session> <from> -> <to>: <reason>"), at most once per 5 minutes per machine, with moves
  inside the window batched into one push (`account.move_notify`, default on). With a hub they go
  through the hub's alert pipeline: the machine sends a new `switch_notice` record (record.md
  4.12) and the hub makes a `session_moved` or `switch_digest` alert (push.md 3.9) for every
  enabled target (Android app, Web Push, ntfy, desktop), shown on the board and the phone, with
  its own rule (on by default) and a per-device mute ("Smart Account Switch moves and digest").
  Direct push is the fallback when the hub is unreachable or not set; a notice it sent reaches
  the hub marked `direct` and is not pushed twice. Hub schema v23 (migration 0023) adds the two
  base rules. `wy
  move --digest [--since 24h] [--json]` prints the moves, limit hits, weekly room at each reset,
  protected minutes over cap and moves that may not have been needed, and `wy tick` pushes it
  once a day at 09:00 local (`account.move_digest`, default on). Each auto pass now also leaves
  a line in `<state>/move/passes.jsonl`.
- **`wy move --selftest` and mover checks in `wy doctor`** (setup.md 8.6). The self-test runs
  `wy move --plan` in the timer's own environment (`systemd-run --user --wait --pipe --quiet
  --collect -p KillMode=process` with the unit's PATH and `WY_*` values; directly with a cleared
  environment where systemd-run is not available, and on macOS from the LaunchAgent's) and says
  whether claude and `account.move_launch` are found there. `wy doctor`, with the switch on,
  also warns when the `account.move_launch` program cannot be found or run from the timer's
  PATH, and when hand-written hooks lack the step hooks (`wy hook --step`) that "between steps"
  moves need.
- **Smart Account Switch** (`wy move`, setup.md 8.6), off by default (`wy config set
  account.smart_switch on`). Every minute it projects each account's 5-hour and weekly level at
  the reset from the last 10 minutes of burn (P5 = level + burn × hours to the 5-hour reset; P7
  the same over at most 5 hours), and when an account will pass its cap (95/98, protected 80/80)
  it moves the sessions that burn it, the biggest burner first, until the account is back under
  its cap − 5. Background, headless and agent tmux sessions move even mid-turn: stopped with
  SIGKILL, a background session with `claude stop` (background shells keep running) and resumed under the new account with a note as the
  prompt, so they carry on by themselves (in their tmux pane, in their terminal under `wy run`,
  as a background session `--resume <id> --bg`, or headless `-p --resume`). Interactive
  sessions move the same way, and the person sees a message where the session ran: printed in
  its tmux pane or `wy run` terminal above the resumed session, or, for a plain terminal, whose
  session goes on as a background agent on the new account, written to that terminal with the
  commands to see it or attach it there (and a word on turning Remote Control on again). An
  optional owner grace (`account.move_owner_grace_min`, off) leaves a session alone for a while
  after its owner typed into it. Idle sessions never move. A spike filter (two passes in a row, unless the hit is within 30 minutes
  or the account is already at its cap), a 20-minute cooldown, no return within 60 minutes and at
  most 3 moves into one account per 15 minutes stop churn. Destinations are only accounts logged
  in on this machine with room for the moved burn until their resets: draining accounts first,
  then the soonest 5-hour reset, protected accounts last. `account.move_orgs` (`any`,
  `same-first`, `same`) decides whether a session may move to another organisation (a
  cross-organisation resume drops only the other organisation's thinking blocks). Every number
  is a setting (`account.move_*`). `wy move --plan` shows each account's projection, the moves
  and the notices; `wy move <session> [<account>]` moves one by hand; `--pin-account` or the
  peers tag `no-move` opts a session out. In the simulator (9 patterns, 300 runs each) it cuts
  limit hits from 7.3 to 3.4 a day against the decision this release had before (M5) and keeps
  protected accounts lower, for about 3x the moves and context re-read; stopped lane-minutes
  394 against M5's 381 (the rest is accounts with no room for the moved burn).
- Mid-turn moves happen between steps, not inside one. New plugin hooks (`wy hook --step` on
  `PreToolUse`, `PostToolUse` and `PostToolUseFailure`) record when each tool call starts and
  ends; before it stops a session mid-turn, the move waits until no tool call runs, up to
  `account.move_step_wait_min` (3 minutes) or one minute before the projected hit, then stops it
  at once. Background shells do not count. The note says the last step finished, or names the
  step it was stopped inside (its tool and command, at most 80 characters, never when it looks
  like a secret). A background session is stopped with `claude stop` and given up to 4 minutes
  to exit instead of being killed, since its supervisor restarts a killed job. `wy tick` starts
  the pass detached, one at a time, so the wait never holds the tick up. `claude stop` is given the job's short
  id (`claude agents --json`): with the session id it matched nothing and the job ran on.
- Everyone involved learns about a move. The moved session's note carries its whole path of
  accounts once it has moved more than once. The session that started a lane through `wy
  account next --exec` (recorded as the lease's `parent`, or `--parent <id>`) gets one short
  Watchyard notice per pass with the lane's new handle, with no polling (peers.md 8.7). A caller
  that sends to an old handle gets the message delivered and is told the new handle in the
  send line. `wy peers list` keeps every handle of the last 7 days of moves as an alias.
- `account.smart_switch_scope` (`all`, `tag:<tag>` or `sessions:<ids>`) limits which sessions
  may move, for a gradual rollout; and a test-only fault injection (`WY_MOVE_TEST`), refused
  while the scope is `all`.
- `wy burn [--minutes N] [--json]`: who is burning, per account (5-hour and weekly level, burn,
  when the 5-hour window hits) and per live session (burn per minute, account, name, kind,
  state, helper agents, calls per model, folder). The mover's forecast uses the same numbers.
- `wy move --plan` says, for each session on an account that hits, why it stays.
- `account.move_launch` takes the token `{launcher-config}` for a launcher that adds its own
  config flags: the moved session's `--settings`, `--mcp-config`, `--plugin-dir`... are left out
  instead of passed twice. A leading `~/` or `$HOME/` in it is expanded.
- Pinned sessions keep a reserve (setup.md 8.6, Pinned sessions). Each live pinned session
  (`--pin-account` or the peers tag `no-move`; idle 6 hours: released) keeps
  `account.pin_reserve_5h` (10) points of its account's 5-hour window and
  `account.pin_reserve_7d` (5) of its week free: the picker's limits for new lanes and the
  switch's caps for every other session are that much lower, so the switch moves the other
  burners off first and destinations keep their own reserve. A pinned session that alone takes
  its account to 100% within 2 hours is one alert (in `wy status` and the switch's log) with the
  `wy move` command to move it by hand; it is never moved. `wy account next --explain` / `--json`
  and `wy move --plan` show the reserve.
  In the simulator (9 patterns × 300 runs, 5 pinned coordinators each) 10/5 cuts the pinned
  sessions' stopped minutes by 9% and their weekly hits by 18% against pins with no reserve.
- A background session moved mid-turn is not left running twice: after the resume the move
  watches the old account for 20 s, and every pass for 30 minutes after, and stops a copy the
  old account's supervisor restarted (found in end-to-end tests: one came back 6 s after the
  resume).

### Changed

- **Smart Account Switch needs the session's folder to be trusted on the account it moves to**
  (`claude -p` sessions excepted). Watchyard no longer carries that trust over, so an account
  where you never opened the folder is not used, and a session with no other account stays
  where it is. Open `claude` once in the folder on that account and accept. The switch sends a
  notice naming the folder and account, `wy move --plan` shows it, and `wy doctor` lists the
  folders (setup.md 8.6, Trust).
- Go modules updated: coder/websocket 1.8.16, golang.org/x/sys 0.51.0, golang.org/x/term
  0.48.0, modernc.org/sqlite 1.64.0.
- Desktop app: Electron 45.4.1, electron-builder 26.18.0, playwright-core 1.65.1, cross-spawn
  7.1.2; the build tool's `tar` is held at 8.0.5, which fixes its published advisories.
- CI: pinned actions and pyyaml 6.0.4 updated.
- Android app: Expo SDK 57 patch updates (expo 57.0.34, expo-router 57.0.32 and the matching
  modules), and newer node-forge, ws, terser and cross-spawn. React stays at 19.2.3 to match
  React Native 0.86.
- `wy status` marks background sessions that Claude Code ended for being idle
  (`ended:idle-retired`, with a line on how to respawn and pin them) and pinned ones
  (`done (pinned)`); `--json` gains `background`, `pinned` and `retired_idle_at`. It reads
  Claude Code's job files read-only and best-effort; the hub and the board do not show this yet.
- `wy peers tag add` notes when the session is an unpinned Claude Code background session:
  Claude Code ends those after about 1 to 8 idle hours and the tag goes with them, so ask the
  user to pin it (`claude agents`, Ctrl+T).
- The SessionStart context also tells a session, when this machine has more than one logged-in
  account, to let `wy account next --session-id <uuid> --exec -- claude <args>` choose the
  account of any session it starts, whether or not peers are on.
- The SessionStart paragraph is rewritten: a one-line header (`wy status`), the peers sentence
  (now with the pinning rule for tag holders) and the account-picker sentence, each under its
  own condition; nothing is printed when neither applies.
- A tag send with no holder (`no_holder`, still exit 3) and `wy peers list --tag` with none add
  that a holder may have been ended by Claude Code for idleness, and how to pin and respawn it.
  The peers skill states the same rule.

### Removed

- **Manual pinning** (owner decision: pins come from Claude Code only). `wy move --pin-account`
  and `--unpin` only say to pin in Claude Code; `<state>/move/pins.json` is left in place and
  not read (`--plan`/`--list` warn while it lists sessions); the peers tag `no-move` pins nothing
  (still a marker tag).

### Fixed

- A hub prune stopped half way could count resent usage twice.
- A refold after a prune no longer drops a session's older history.
- Command lines of moved sessions are no longer written to the system journal.
- Two accounts with an unknown organisation are no longer treated as the same organisation.
- A failed move no longer sends the command line or launch output to the hub.
- A move that is given up no longer leaves the session running on both accounts.
- `wy run`: going back after a failed move keeps the work done and does not restart a closed
  terminal.
- A slow link between hub and machine is no longer dropped after one missed reply.
- A git worktree of a trusted repository counts as trusted when choosing where to move.
- The hub takes in token counts with less work, which shows on a small, slow machine.
- **A drain no longer runs its week past the aim** (setup.md 8.5 and 8.6). The switch counts the
  lanes committed to a draining account up to its weekly reset, not only 5 hours ahead, before it
  pulls or moves a session there; an over pick stops at the drain's aim, not at the hard limit.
- **A moved session no longer lives in the timer service's cgroup** (setup.md 8.6, Own scope):
  on Linux it starts in its own systemd scope, and the timer service no longer sets `Nice=10`.
- **A pinned session keeps its pin when moved** (setup.md 8.6, Pinned sessions): Watchyard
  keeps it in its own state until the session ends or you pin it again in Claude Code, and the
  move note and `wy move --list` say so.
- **A moved background session is continued, not copied** (setup.md 8.6, Background copies):
  where the new account keeps its job, it is resumed without flags; a copy claude still
  starts is followed as the session.
- **`wy move` no longer records a move as done when the session never resumed** (setup.md 8.6,
  Confirmed). The resume is confirmed; on failure the move is logged as failed with the
  reason, the session is started again on its own account, and the switch keeps it off that
  account for an hour.
- **A moved `claude -p` session is no longer refused as "started with another account"**
  (setup.md 8.6, Account switch). New key `account.move_allow_account_switch` (`off`,
  `same-org` default, `any`) says when the resume passes `--allow-account-switch`; an account
  it does not allow is not a destination. To move `-p` sessions across organisations, set
  `any`.
- **`wy move`: a destination that does not trust the workspace is refused before the session
  is stopped** (setup.md 8.6, Trust). The switch and a move by hand no longer write the new
  account's `.claude.json` to carry trust over: trust the folder there once yourself.
- **Smart Account Switch: a finished session is not moved** (setup.md 8.6, Finished sessions),
  neither off an account over its cap nor by a drain pull.
- **Smart Account Switch: a young session with no lease is no longer moved** (setup.md 8.6,
  Young sessions). Its age now also comes from its transcript's first line.
- `wy tick` removes temporary files older than a day that a killed write left in the state folder.
- **Board analytics no longer sits on "Loading…"** when the hub is slow or fails: it says the hub
  is still working, offers Cancel, and on failure shows the reason with Retry.
- **Desktop: a confirm dialog could close as soon as it opened**, when a state update sent
  just before it arrived late.
- **Peers: no rows for Grok and Antigravity accounts.** Settings → Peers listed them in the
  account matrix although they cannot be peers.
- `GET /v1/usage`, which the launcher's account picker reads, finds recent limit samples by
  time instead of reading each account's whole history, so it answers faster on a large hub.
- A session's refold decodes only its own items of a slot's session lists, so long-lived
  sessions slow ingest less.
- `wy hub retention <age>` (off by default) has the hub prune old raw data once a day. `wy hub
  prune` now deletes in small batches so ingest goes on, keeps the analytics sums, and its
  `--dry-run` shows records by kind and size; it lists the copies made before migrations.
- Long analytics ranges load on a large hub: token rows are also summed per 15 minutes,
  session, seat, model and project (hub migration 0028), and the rows already there are summed
  in small batches after the upgrade while ingest goes on.
- A link left half-dead by a network change or a suspend is noticed: the agent pings at least
  every 60 s and reconnects when no pong comes in 30 s, and the hub drops a machine that does
  not answer its ping.
- `wy update` says the hub or agent service is not running instead of "restarted" when the
  installed unit is stopped (#20).
- `wy agent enable` restarts an agent that is already running, so a link that stopped after three
  4401 closes connects with the newly registered keys (#25).
- `wy peers status` kept showing `queued` for a message another machine had delivered (inside
  a session the final status was left out, at a terminal both lines showed): it now shows one
  line per message with its outcome.
- A `bypassPermissions` session that is working no longer shows `needs_permission`: the bare
  `PermissionRequest` event is ignored in that mode (a real prompt still sets the state through
  its notification), and in that mode a session list that says `busy`
  clears a stale `needs_permission`.
- Headless sessions started with `-n`/`--name` could show in `wy peers` under their folder's
  name until the hub got a session list: the hook now sends the name from Claude Code's
  session registry, so the hub names them from their first event.
- `wy peers send` to a session that is no longer under that address says what happened: a
  session id from before a move resumed it under a new one reaches it (on its own machine), an
  ended session is `target_gone` ("has ended"), and when the hub cannot be asked (also: the
  agent is not running) it says so instead of "no session matches". The hub answers the new
  optional `peers_list` field `find`; an older hub ignores it.
- CI: the Windows setup end-to-end job no longer needs `unzip`, which the runner's Git Bash
  does not have.
- **An Off account is named when you aim at it**: `wy run` in its folder prints one line and goes
  on; `wy account next --account` says it is off.
- **The switch no longer moves a session onto a protected account hours before its hit** while an
  aggressive account can still hold it well past that hit: it waits and moves when the hit is near.
- **The switch no longer stretches a short burst over a whole window.** When the token meter reads
  over twice the usage readings' slope, projections use the meter for 30 minutes and then the mean
  of the two.
- **Two commands that change `config.toml` at the same moment no longer lose one change** (`wy
  account mode`, `drain`, `wy config set` and the others): each loads, changes and saves it under
  one lock.
- **`wy account next`: no lane just before a 5-hour reset that it would outlive over the cap**
  (setup.md 8.5). A draining account's raised ceiling near its reset is now only for lanes
  that end before it.
- **`wy account next`: an account that was full when last read is not eligible** (setup.md 8.6,
  Stale data). With a stale reading at or over the 5-hour or weekly limit and that window not
  reset since, the account takes no lane until a new reading, and `--explain` says why.
- **`wy account next`: lanes no longer pile onto a draining account past its aim** (setup.md
  8.5, No stalling). An account held only by a soft limit (drain capacity, burst cap, protected
  gate) skipped the switch's projection, so many lanes started at once could push it far over;
  now such a pick must pass it too.
- **Switch: a destination keeps real headroom** (setup.md 8.6, Destination). Burn on its way
  to an account (a moved session still restarting, a lane just leased) counts there, and among
  aggressive accounts one that keeps 15 points under its caps goes before one that only just
  fits, so a moved session is not moved again minutes later.
- **Smart Account Switch: no move onto an account just before its 5-hour reset that its next
  window cannot hold** (setup.md 8.6, Destination near its reset). A destination resetting
  within 30 minutes was judged only to its reset, so any burn fit (live: claude-7, resetting at
  01:30, took 43 points/h of lanes at a projected 64%, was "5h projected 170%" after the reset
  and the lanes moved off again). It must now also fit the window after the reset; pulls too.
- **Smart Account Switch: a forked session keeps its move history** (setup.md 8.6). When Claude
  Code resumed a moved session under a new id (`resumed_as` in moves.jsonl), the new id had no
  history, so the cooldown, no-return, young-gate age and chain did not apply: a session moved at
  19:36 was pulled again at 19:46. The move log now treats the old and new id as one session.
- **Smart Account Switch: a background move records what its launch did** (setup.md 8.6).
  The `claude --bg --resume` launch used to run with its output discarded and its exit
  status ignored, so a failed launch left a move logged as a success, and a session Claude
  Code resumed under a new session id (live 2026-11-26: `5c0f0b81` went on as `3c4dbb08`,
  which looked like a move whose resume never ran) left no trace. The launch's output now goes
  to `move/logs/<session>.log`, its failure is the move's `error`, and `moves.jsonl` gets
  `resumed_as` (the new session id) or `warn` (no resumed session seen on the new account
  within 15 s). `wy move --digest` shows both and lists failed moves.
- **Smart Account Switch: in/out churn on a draining account** (setup.md 8.6). A move into an
  owner-drained account now leaves it `account.move_drain_dest_margin` (default 2) points under
  its caps, so a filled drain no longer re-triggers on the next pass's drift (the source side
  keeps no margin). A 5-hour move is skipped when the projected hit is within
  `account.move_reset_skip_min` (default 10) minutes of that window's reset: a stall costs at
  most that, a mid-turn move a kill and an uncached re-read. A limit reached now is unchanged.
- **Pace follows the recent burn.** The board's pace line projected the whole window's average
  rate, so a late burst was missed (weekly 89% with 35 minutes left, burning 9 points an hour,
  showed "~89% at reset" instead of ~94%). The projection and the time it fills now use the slope
  of the last hour's readings when there are at least 3 over 20 minutes, else the window's
  average, and the line says which ("at the last hour's pace", "at this week's average pace").
  `pace` gains `basis` and `rate_per_hour`.
- **The switch moved a session pinned in Claude Code** (live: 2abbe6d1 was pinned in Claude
  Code at 03:14 and moved at 03:20). Pins now come from Claude Code only: a session listed in its
  config folder's `jobs/pins.json` (short ids, prefix match; read only, mtime-cached; missing or
  unparsable is no pins, with a warning) is pinned for the switch, `--plan`, the picker's pin
  reserve, `--explain`/`--json` and the pin alerts. `wy move --plan`/`--list` list the pinned
  sessions; `wy move --list --json` is now an object (`moves`, `pins`, `warnings`). Moving such a
  session by hand needs `--force` and warns that its pin stays on the old account's list.
- **A by-hand move's note no longer gives the switch's reason.** It reads "This session was
  moved by hand by the owner from claude-6 to claude-2 at 14:05" (path and organisation note as
  before), with no projection ("would hit 100% ... P5 181%").
- **Expiring protected room went unused** (live: protected claude-5 at 85% of its week, an hour
  before its reset, 5 hours unused, took nothing: the switch's protected weekly cap 80 bounded its
  drain). Within `account.move_expiring_h` (default 3) hours of a protected account's weekly reset
  its weekly cap is the aggressive one (98) for the picker and the switch; its 5-hour cap stays
  80. `--explain` and `--plan` say "expiring room".
- **A short lane refused on an idle account** ("the switch's projection is 115%" for a 25-minute
  lane at 23 points/h). The picker projects the new lane only over its expected time (else 90
  minutes), at most to the 5-hour reset, at least an hour; the switch projects a running session
  with an expected end only until then.
- **Moves went to a protected account while an aggressive one had room** (live: claude-2 at
  13%/18% had taken 3 moves in 15 minutes, two of them 0.2-0.5 points/h). The per-account limit
  counts only moves at or over the burn floor, is 5 (`move_account_moves`), and a new
  `move_account_burn` (40 points/h of moved burn per 15 minutes) limits burn; an aggressive
  account with room takes a move over these limits before any protected account does. Moves
  log the session's burn (`rate` in moves.jsonl).
- **A pass blind for minutes behind its step waits** (live: three mid-turn moves waited in turn,
  no pass for 6 minutes while claude-4 went from P5 76 to 155). The waits run side by side, at
  most `account.move_pass_wait_s` (default 90) in a pass; a session still inside its step waits
  on in the next pass, up to `move_step_wait_min` in all. The pass lock is held only while a pass
  plans; each move holds its session's lock, so the next pass runs and leaves it alone.
- **`passes.jsonl` shows the 5-hour level's parts** (`l5_read`, `l5_read_age_s`, `l5_meter`,
  `l5_leases`): `--explain`'s 5-hour level is the switch's plus the lease charges of young lanes.
- **The switch moved every unpinned session off an account already near its cap** (live:
  claude-3 at 84.1% of its week, cap 88 with 2 pins, mostly pinned burn). Its target was cap − 5
  = 83, under the level now, so no moves could meet it. When a window's level is already at or
  over cap − 5 the moves aim for the cap itself; `--plan` says "only pinned burn left" when
  nothing a move would lower is left.
- **`wy move` never makes a second copy.** A session with two live processes (the old one and a
  resumed copy) is refused by hand and skipped by the switch; a by-hand move of a session moved
  in the last 5 minutes is refused without `--force`. Flags are read anywhere (`wy move <id>
  <account> --dry-run` is a dry run, tested in every order); a flag-like word left unread after
  `--` stops `wy move`, `wy connect`, `wy keys`, `wy peers` and `wy hub` commands before they act;
  `wy config set` refuses a `--word` it does not know as a value; `wy outbox append` and `wy
  machine list` refuse extra arguments.
- **The switch moved a session that burned nothing** (live on pre5: a mid-turn lane at 0.0
  points/h moved with a 4.6 points/h one). A running session is a candidate only when its own
  burn is at least `account.move_min_burn` (default 1 point/h); a session under
  `move_young_min` never is; the greedy stops at a pick that would not lower the projection.
- Move notes, reasons, lane notices and pin alerts name the day of a reset or hit time over
  24 hours away ("before its Thu 03:30 reset", not "before its 03:30 reset").
- **New lanes placed where the switch moves them off** (live on pre4.1: four lanes leased to
  claude-3 at 81-83% of its week, each moved off 4-20 minutes later). The lanes picker's drain,
  at-risk test and rank now aim at the switch's caps less the pin reserve (claude-3 with 2 pins
  had 6 weekly points of room to its cap 88, not 16 to 98), and the switch-projection check
  takes a new lane at the measured lane burn (the p75 of this setup's lanes' points per hour,
  per model) instead of its size class's cost over its wall time (about 4 points per hour).
- **Stale readings.** A reading more than 1 point under the one before it in the same window is
  skipped unless the next confirms the drop (a session sent claude-7's week at 12% between
  readings of 26%, and the switch judged it on 12 for 5 minutes). The switch logs the weekly
  reading and what the meter adds to it in `passes.jsonl`; `--json` shows
  `weekly_measured_pct`, the level the switch reads.
- `wy account next --explain` lists each account once.
- **Smart Account Switch: no false moves from integer readings** (setup.md 8.6, Projections).
  An account whose sessions ran on another machine was moved off on its readings alone: one
  point of rise over 10 minutes read as 6 points per hour. The burn now adds the other machines'
  sessions the hub measured; the readings are a slope over 15-30 minutes (readings 5 minutes
  apart, one 5-hour window) used only when they hold on two passes, a trigger from the readings
  alone needs 3 passes, and the spike filter counts per account and window. Simulator: 60% fewer
  false moves, 17% fewer moves, no change in stopped minutes.
- Smart Account Switch passes started by the timer were killed when `wy tick` exited (the
  systemd service's default `KillMode=control-group`): the timer's service now has
  `KillMode=process` (rewritten by `wy update`), and `wy doctor` warns about a unit without it.
- The switch could not run claude from the timer (its PATH lacks `~/.local/bin`): `claude stop`
  and the default resume command now use claude's full path when it is not on PATH
  (`~/.local/bin/claude` and the usual places, then the session's own executable); with the
  switch on, `wy doctor` warns when the timer cannot find it.
- A moved session's flags repeated with the same values (a launcher adding its config flags on
  an earlier move) are passed once.
- Peers: a session that goes on after Claude Code sent it a `SessionEnd` (same id, same process, as after `/clear`) was kept as ended, so its messages were framed as coming from a prompting session and a bypass-mode receiver held them for approval. Any later event of the session now marks it live again.
- Peers: a session moved to another account by hand, without `wy move`, keeps its old handles
  as aliases (found from the folders Claude Code keeps per session), and a message sent under
  the account it left is delivered instead of refused with account_mismatch, by the hub and
  by the receiving machine.
- Moves: an idle session on an account at its limit is no longer planned as "stopped at the
  limit". Stopped now means a limit reply ended its last turn (a `StopFailure` for
  `rate_limit`); such a session moves only when the window resets 40 minutes or more from now,
  and an idle session that finished its turn is never moved because its account is full.
- Moves, found in end-to-end tests on a machine with 7 accounts: a background session is now
  stopped through its old account's supervisor (`claude stop`), which otherwise restarted it
  there and left two copies running; it is resumed with the flags from its job record (its
  process may be a pre-started spare); folder trust and, when needed, the transcript are carried
  to the new account, so a resumed session no longer waits at "Do you trust this folder?" and
  `claude --bg` no longer refuses with "Workspace not trusted"; a session with background shells
  still running counts as idle; the owner counts as at a session only when they typed into it,
  not when it restarted; a moved session's age is not reset by the move; `wy move <session>
  <account>` refuses an account at its limit without `--force`.
- `wy account next --exec -- claude --bg ...` binds the lease to the session the supervisor
  started (claude ignores `--session-id` with `--bg`) instead of to an id no session has, and no
  longer hangs when `claude --bg` starts the supervisor.
- A session resumed under another account (`CLAUDE_CONFIG_DIR=<other> claude --resume <id>`)
  now follows it: the hub, `wy status` and the board re-attribute it to the new account from its
  first live record there (a hook event or a complete `claude agents` list) instead of keeping it
  as "done" on the first account, and its old peers handle stays an alias so messages to it are
  delivered instead of being refused with `account_mismatch`. Hub schema v22 records where it
  moved from.
- `wy grok run` and `wy grok status`: run xAI's Grok Build CLI headlessly and read its result, so
  Claude sessions and orchestrators can hand work to Grok (docs/grok.md).
- Grok sessions are peers: they appear in `wy peers list` as `<name>@grok.<machine>` and take
  `wy peers send` (injected when idle, queued when busy). `wy grok list|adopt|forget|usage`,
  and Grok plan and session usage in `wy account list`. `wy account next` ignores Grok.
- A folder logged in again with `/login` inside a running session now reports its new login on
  the next hook event, so the hub gives the new account its folder label at once instead of
  showing it unlabelled until the next session starts.

## [1.3.2] - 2026-11-24

### Changed

- `wy account next` (lanes) **drains** weekly room before it resets. An aggressive account whose
  week resets within 24 hours, or within twice the time it needs to use its room at full 5-hour
  speed, goes first and takes as many lanes as its room absorbs before the reset: the capacity
  comes from the measured lane cost (p75 and mean) and length and from the burn of the lanes
  already running, not from fixed per-lane charges, and the hourly cap does not apply. Drain picks
  carry `drain`, `finish_by` (the reset − 10 minutes) and `weekly_reset` in `--json`, a "drain: …"
  reason, and `WY_FINISH_BY` / `WY_ACCOUNT_RESET` in the `--exec` environment. A protected account
  drains only when its room would expire even at full speed, after every aggressive drain
  account. Outside drain: at-risk aggressive accounts, then the others in turn, then aggressive
  accounts with an unknown weekly level, then protected ones. On 2026-11-23 the old round
  robin sent three of six lanes to protected accounts while claude-2 had 12% of its week left
  hours before its reset; now all six go to claude-2.
- `wy account next` (lanes) skips an aggressive account whose running lanes will still burn its
  5-hour window to the limit, until the first of them is expected to end.
- `wy account next` (lanes) **never stalls**: a lane waits only when every account is at a hard
  limit (weekly 98, the 5-hour limit with the running lanes' burn, the backstop, the landing
  guard) or cannot be read. The hourly cap, the protected account's gate and a draining account's
  capacity only order the accounts; when all are reached the lane goes to an aggressive account,
  then a protected one, marked `over` (`"over": true` in `--json`). Protected accounts stay last.
- New `--expect short|medium|long|<duration>`, `--expect-minutes N` and `--expect-tokens N`
  (lanes): how big each new session will be. The class sizes come from measured sessions (short
  under 25 minutes, about 1.2 5-hour points; medium up to 2 hours, about 3.2; long, about 14).
  The estimate (never below the measured mean lane) sets drain capacity, the landing guard and
  the 5-hour check, and a long lane goes to accounts that do not reset before it would finish.
  The pick line says `expect <class>` and `--json` has `expect`. In the week simulator (300 runs,
  typical estimate errors) this cuts lanes running past a weekly reset in the long-lanes pattern
  from 4.2 to 0.9 per week (the old round robin: 1.5).
- Leases record `drain` and `finish_by` in the ledger and in `account_lease` records.

## [1.3.1] - 2026-11-23

### Fixed

- Phone: the microphone in a claude.ai tab works. The app asked for `RECORD_AUDIO` but did not
  declare `MODIFY_AUDIO_SETTINGS`, which Android's WebView also needs, so the page saw no
  microphone ("your microphone isn't available") even after the permission was granted.
- `make phone-apk-release` checks the keystore password before it builds. Before, a wrong
  password passed the check (keytool's error text was hashed as if it were the certificate)
  and the build failed only at signing, about 20 minutes later. The check now also unlocks the
  key and refuses a keystore whose certificate is not the pinned release certificate, unless
  `WY_ANDROID_ALLOW_OTHER_KEY=1` is set for a deliberate key change.

## [1.3.0] - 2026-11-23

### Added

- **Doorbell as a trusted sender** (Linux): `wy peers trust doorbell` at a terminal approves
  the Doorbell program on this machine to send to tags (`wy peers send tag:<tag> [--one]
  --stdin`) as one chosen account. The agent checks the sender itself from the socket's peer
  credentials and `/proc` (interpreter and script in the approved venv), never from the
  request. Approval needs a controlling terminal whose session has no Claude Code process
  above it, always asks y/N (no `--yes`), and accepts only an install whose `RECORD` matches. Doorbell never sends to a session by name or as a reply. Its messages carry the
  header "from doorbell (service) on <machine>", and the matrix, the limits and the audit
  (`service:doorbell`) apply. To revoke it, run `wy peers trust doorbell --off`, or use
  Settings → Peers → Trusted senders on the board or the phone. The hub has `peer_trust`
  (migration 0021) and `GET /v1/peers/trusted`, `POST /v1/peers/trusted/revoke`. The hub
  relays Doorbell's messages only to agents from 1.3.0 (`client.caps` `peer_service` in the
  link hello); an older receiver is refused with `receiver_too_old`. Doorbell has no
  permission class of its own (the owner's approval is the vetting), so each of its messages
  is framed in the receiving session's class and reaches bypass and prompting sessions alike
  without an approval dialog; the approval prompt says so. A receiving session whose mode is
  not known gets nothing, and the send exits 9 (`held`, new), never 0; a broadcast exits 0
  only when every holder took it. `wy peers audit` lists Doorbell's sends as
  `doorbell (service)` with the tag, and its `--json` carries `from_kind`, `tag` and `detail`.
- **Tags in the UI**: session rows on the board and the phone show the session's tags as chips;
  search matches tags, and `tag:<name>` matches one tag exactly (a chip sets it). Settings →
  Peers lists every tag with its holders and the trusted senders that sent to it recently.
  `Session.tags` in the read API.

## [1.2.0] - 2026-11-23

1.1.0 was never tagged; its changes ship here.

### Added

- `wy account next`: recommends the account (config folder) to start the next Claude Code
  session on, from each folder's login on this machine and the limits of its seat (hub, or
  this machine's status line), with strategies (`smart`, `expiring`, `most-room`, `spread`,
  `fill`, `sticky`), per-account modes, caps, hours and priorities under `[next]` in
  `config.toml`, a lease per pick so bursts of launches spread out, and `--env`, `--json`,
  `--explain` and `--exec` output. It only recommends.
- `wy account next` strategy `lanes`, the new default: protected and aggressive accounts
  (`next.accounts.<key>.mode protected`), the state from the newest readings plus this
  machine's token use since them, burst caps of 6 (aggressive) and 2 (protected) new sessions
  an hour, turns with expiring weekly room first, `--n` for several sessions in one call,
  `--session-id` to tie each pick to its session, and `--urgent`. Exit 3 for a session id
  already used; exit 4 also when only some of the sessions asked for were placed.
- A lease ledger for `wy account next` (`<state>/next/leases/`, append-only, one file per
  day): every pick is a lease, which `wy hook` marks launched and ended on `SessionStart` and
  `SessionEnd`, and which goes to the hub as an `account_lease` record.
- Hub: `GET /v1/usage`, readable with a machine token: each seat's limit percentages, reset
  times and recent samples, other machines' recent leases (no session ids), plus the calling
  machine's own folders, and nothing else. `wy account next` reads it, so upgrade the hub
  before the machines. Schema version 17 adds `account_lease`.
- `wy account next` (`lanes`) calibrates each account: its meter factor (5-hour points per
  million token units), its 5-hour-to-weekly ratio and its lane price adjust themselves to
  its measured use after about 3 days and 20 measurements, restart after a run of one-sided
  misses or a change of login, and a margin covers the meter's recent under-reading. The
  hub does the work every 15 minutes and returns the factors in `GET /v1/usage`; without a
  hub the account is fitted from this machine's data. `--json` and `--explain` show the
  factors. Schema version 18 adds `seat_calibration`.
- `wy account next` (`lanes`) counts each lane once, whichever machine picked or runs it:
  `GET /v1/usage` returns each lease's session use per minute for its first 5 hours (with a
  hash of the session id, never the id) and the calling machine's own recent leases, and a
  lease charges only what its session has not burned yet, while that session's tokens after
  the reading go into the meter from the same source. With the hub down, other machines'
  leases come from a copy kept at the last hub read (`<state>/next/hub_leases.json`) and stop
  charging at the first reading 10 minutes after their pick. `--json` (`lease_charges`) and
  `--explain` show each lease's state, where its burned units came from and its charge.
- Usage and the picker, per account, in the Details section of an open account on the board
  and in the phone app: the newest verdict of `wy account next` (eligible or not, why, when it
  frees up), the calibration factors (measured, blending or fallback, with `n`), 14 days of
  the 5-hour-to-weekly ratio labelled with each day's most-used model, and the 5-hour
  capacity index per model (API dollars per 1 % of the 5-hour window, normalised to last
  week). The hub keeps it up to date in its 15-minute calibration job (`GET
  /v1/accounts/{seat}/relation`), and `wy account next` sends its verdicts as an
  `account_verdicts` record (at most every 15 minutes unless they change).
- Four low-urgency usage notices, on by default: `limit_change` (a model's 5-hour capacity
  moved more than 1.2× or under 0.83× on most Claude-Code-heavy accounts), `usage_reset` (a
  server or owner reset put both windows back to about 0 %; the reset is kept out of
  calibration), `seat_change` (a folder logged in to another account or org) and
  `weekly_drop` (the 7-day window fell more than 10 points without a reset: something
  changed, check). Each expires 24 hours after it fires. Schema version 19 adds `seat_watch`,
  `seat_verdict` and their rules.
- A search box on the Sessions screen of the board (and so of the desktop app's Hub view) and
  of the Android app: it matches folders, titles, names and the last message, ignores case and
  accents, marks what it found, adds a line when the match is in a field the row does not show,
  and keeps the query while the list refreshes. It runs on the device over the list it already
  has: no new API and no message text beyond the existing last-message tail.

- `POST /v1/sessions/{id}/seen`: marks a session's current Needs-you episode seen even when it
  has no alert (a hub run with `--no-push`, or before the engine reached the episode); the
  board and the phone app use it for such rows.
- Protected or aggressive is now a per-account hub setting (`Seat.mode`, `PATCH
  /v1/accounts/{seat}` `mode`, `GET /v1/usage` `mode`; migration 0020), the same on every
  machine. The board and the phone app have an owner control on each account ("How should the
  picker use this account?") with a one-line definition under each choice; `wy setup` and `wy
  account add` ask once per account. A machine's own `next.accounts.<key>.mode` still wins on
  that machine and is shown as "set on this machine"; an account with no mode shows "Not
  chosen yet; treated as aggressive." (unchanged behaviour).

### Changed

- `wy doctor` treats a folder as logged out when `claude auth status` last said so, even if
  its `.claude.json` still holds the old `oauthAccount`.

- **Usage and the picker** on the board and the phone, rewritten in plain words: the verdict
  explains the account's place in line and each rule with its value against its limit, three
  tiles show how the 5-hour limit relates to the week, one line says what a new session is
  set aside, and the charts have titles, a y axis, "no data" gaps, model colours with full
  names and a text alternative; empty charts are replaced by one line, and the details moved
  to **How this works**.

### Fixed

- Needs-you rows whose alert was not pushed (`stale`, `rule_off`, `peers`, `remote_control`,
  `baseline`) had neither Seen nor the ⋯ menu on the board, in the desktop app and on the
  phone, so they could never be dismissed. The read API now carries their skipped alert as the
  session's `alert`, and Seen on them works; Snooze stays for alerts that can still push.

## [1.0.0] - 2026-10-24

The first public version. Everything below is new.

### Added

- `wy`, one static Go binary for Linux, macOS and Windows (Windows without peers and the owner
  key): hooks and status line recording into a local outbox, `wy status`, `wy doctor`,
  `wy update`.
- `wy setup`: detects Claude Code config folders, labels and colours accounts, makes them share
  settings, instructions, add-ons, plugins, MCP servers, history and prompts, adds launchers,
  and installs the Claude Code plugin. Shows a plan first, backs up every change, and
  `wy setup --undo` reverses a run.
- The hub (`wy hub serve`): SQLite storage of every record, session states, usage windows per
  account, analytics, a read API and a live stream, pairing and per-device tokens, backups,
  export and import. Runs as a user service, with Docker or with systemd.
- The board: a web UI served by the hub that installs on a phone as a web app, `wy board` in a
  terminal, and a pane inside Claude Code.
- Alerts for sessions that need you, failures, limit thresholds and silent machines, through
  Web Push, ntfy and the Android app, with quiet hours, private notifications, snooze and
  batching.
- More machines through direct connection, an SSH port forward, or pull over SSH.
- The desktop app (Linux, macOS, Windows): one claude.ai tab per account, opt-in usage reading
  per account, the board in a Hub view, OS notifications and a tray.
- The Android app: the board's screens, notifications over its own connection to the hub (no
  third-party push service), Open, Snooze and Seen, six home-screen widgets, and an updater.
- Keys and peers: an owner key, machine certificates, a signed link between devices and the
  hub, and end-to-end encrypted messages between your own Claude Code sessions, gated by a
  peers matrix.
- The Android app has no proprietary Google code (no Firebase, Play services or ML Kit); CI
  checks the built APK. Package name `io.github.mraj602.watchyard`.
- The desktop app pins a self-signed hub certificate on first use, warns when a hub on another
  machine is plain http, limits the frames inside account tabs to an allow-list, and shows when
  `wy` or the hub is newer. Release packages are unsigned but carry build-provenance
  attestations.
- Sessions that coordinate with each other through peers don't send "asked" alerts; permission
  prompts and real questions still do (`skip_peers`, on by default).
- Documentation: user guides, architecture, behaviour specs, contributing guide, security
  policy, release guide, a website and a demo recorded from sample data.
- Licensed under the GNU AGPL-3.0.

### Security

- Desktop: the tabs' sign-in cookies are encrypted on disk (Electron's cookie encryption fuse is
  on). A tab signed in by an earlier unpacked build may ask you to sign in again once.
- The hub's Android app mirror pins the release signing certificate and checks the APK itself,
  not only the manifest. It mirrors nothing until the maintainer sets the pin.
- Android: no app data in cloud backup or device transfer, lock-screen notifications show only a
  generic text, widget taps open the app with an explicit intent, and the phone no longer sends
  its token to the `moved_to` address in an unsigned `/health` reply (it asks you to pair again).
  `make phone-apk-release` refuses a wrong package id, cleartext traffic or a debuggable build.
- Desktop: a page can trigger only a few external opens or session links in a short time, and
  never brings the window or the browser to the front. Usage read from the page's own
  context is used only for a known account, and usage data is size- and shape-checked first.
- Desktop: sites that ask for a client certificate get none.
- The web board's "Open in app" link is now an Android intent pinned to the Watchyard package,
  so no other app can receive the pairing secret.

### Fixed during the release candidate

- The web board's sign-in page no longer loses a half-typed token or owner link when the page
  updates in the background (for example while the offline app installs).
- Desktop: signing in to claude.ai in an account tab works again. The tabs blocked the frames of
  the sign-in page's hCaptcha check, so it failed with "Couldn't verify your browser".
- Desktop: account tabs send Chrome's reduced user agent (`Chrome/<major>.0.0.0`), as Chrome
  itself does, instead of the full build number. claude.ai's Claude Code section kept asking to
  verify the device again, because the string was unusual and changed with every Electron update.

[Unreleased]: https://github.com/mraj602/watchyard/compare/v1.4.0...HEAD
[1.4.0]: https://github.com/mraj602/watchyard/compare/v1.3.2...v1.4.0
[1.3.2]: https://github.com/mraj602/watchyard/compare/v1.3.1...v1.3.2
[1.3.1]: https://github.com/mraj602/watchyard/compare/v1.3.0...v1.3.1
[1.3.0]: https://github.com/mraj602/watchyard/compare/v1.2.0...v1.3.0
[1.2.0]: https://github.com/mraj602/watchyard/compare/v1.0.0...v1.2.0
[1.0.0]: https://github.com/mraj602/watchyard/releases/tag/v1.0.0
