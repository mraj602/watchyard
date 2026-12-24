# Configuration reference

Every setting of `wy` lives in one file per machine, `config.toml`, in the config folder
(`wy paths` shows it). Nothing has to be set: a machine with no file uses the defaults below.

```sh
wy config                                    # every key this version knows
wy config get account.smart_switch           # one value
wy config set account.smart_switch on        # change it (booleans take on/off or true/false)
```

A dotted key is a TOML table and field: `account.smart_switch` is `smart_switch` under
`[account]`. The full behaviour is in the [specs](../spec/README.md).

## Hub and sending

| Key | Default | What it does |
| --- | --- | --- |
| `hub.url` | `""` | The hub's address; `wy connect` sets it |
| `hub.insecure_lan` | `false` | Allow plain `http://` to a host that is not loopback or Tailscale |
| `hub.reach` | `"direct"` | How records reach the hub: `direct`, `forward` or `pull` ([install](install.md#4-more-machines)) |
| `hub.dial` | `""` | Forward mode: the local `host:port` or `unix:<path>` to connect to instead |
| `machines.hub_admin` | `""` | How `wy machine` runs hub commands: `local` or a command prefix |
| `outbox.fsync` | `true` | Sync each record to disk; `false` only for very slow disks |
| `outbox.max_mb` | `50` | Size cap for records waiting to be sent |
| `outbox.keep_days` | `7` | Days sent records are kept on the machine |
| `update.base_url` | `""` | Where `wy update` downloads from; empty is GitHub releases |
| `update.verify_attestation` | `true` | Check the build attestation when `gh` is installed |

## Privacy and recording

| Key | Default | What it does |
| --- | --- | --- |
| `privacy.last_message` | `true` | Send the tail of Claude's last message to your hub ([security](security.md#what-leaves-each-machine)) |
| `hooks.tool_events` | `false` | Accepted, but this version does not use it |
| `hook.providers_line` | `true` | One line at session start naming your other providers |
| `statusline.show` | `true` | Print Watchyard's line in the Claude Code status line |
| `statusline.wrap` | `""` | Accepted, but this version does not use it (`wy setup` passes your old status line with `--wrap`) |

## Accounts and sharing

`wy setup` and `wy account` write these; you rarely set them by hand.

| Key | Default | What it does |
| --- | --- | --- |
| `share.primary` | `""` | The folder the others link to (`~/.claude` when empty) |
| `share.mcp` | `""` | MCP server sync: `true`, `false` or `external` (your own script does it) |
| `share.mcp_exclude` | `[]` | Folders left out of MCP sync |
| `slots.extra` | `[]` | More config folders to look at, besides `~/.claude` and `~/.claude-*` |
| `slots.labels.<slot>` | | A folder's label |
| `slots.colours.<slot>` | | A folder's colour, `#rrggbb` |
| `slots.modes.<slot>` | | The mode proposed to the hub for a folder's account |

## Picking an account (`wy account next`)

| Key | Default | What it does |
| --- | --- | --- |
| `next.strategy` | `"lanes"` | `lanes`, `smart`, `expiring`, `most-room`, `spread`, `fill` or `sticky` |
| `next.model` | `""` | The default `--model` |
| `next.may_launch` | `false` | Let `--provider grok` or `agy` with `--exec` start the job |
| `next.session_5h` | `15` | Not `lanes`: points of the 5-hour window one new session uses |
| `next.session_7d` | `2` | Not `lanes`: points of the week one new session uses |
| `next.session_min` | `120` | Not `lanes`: minutes a session runs |
| `next.stale_min` | `30` | Not `lanes`: a reading older than this is stale |
| `next.reserve_min` | `12` | Not `lanes`: minutes a recent pick counts as a running session |
| `next.sticky_margin` | `10` | `sticky`: points under a cap at which it moves on |
| `next.accounts.<account>.<field>` | | Per account, below |

`<account>` is the account's email (the same on every machine), its seat id, folder or label.

| Field | What it does |
| --- | --- |
| `mode` | `protected`, `aggressive` or `off` (also `conservative`, `normal` for the other strategies) |
| `cap_5h`, `cap_7d`, `cap_model` | Percent caps (above 0, at most 100) over the mode's |
| `reserve_pct` | Percent of the week to keep free |
| `priority` | Order for `fill` |
| `weight` | Share for the other strategies |
| `exclude` | `true`: never pick it on this machine |
| `hours`, `days` | When it may be picked, for example `09:00-18:00`, `mon-fri` |
| `drain_until` | Set by `wy account drain` |
| `drain_ignore_5h` | While draining, ignore its 5-hour window |
| `pin_reserve_5h`, `pin_reserve_7d` | This account's reserve per pinned session |

## Smart Account Switch

Off by default. See [moving running sessions](accounts.md#moving-running-sessions-smart-account-switch);
the numbers are explained in [setup.md 8.6](../spec/setup.md#86-smart-account-switch-wy-move).

| Key | Default | What it does |
| --- | --- | --- |
| `account.smart_switch` | `false` | Move sessions by itself |
| `account.smart_switch_scope` | `"all"` | Which sessions: `all`, `tag:<tag>` or `sessions:<id>,...` |
| `account.move_orgs` | `"any"` | Another organisation: `any`, `same-first` or `same` |
| `account.move_allow_account_switch` | `"same-org"` | For moved `claude -p` sessions: `off`, `same-org` or `any` |
| `account.move_launch` | `""` | Command a moved session starts with (`{dir}`, `{n}`, `{label}`) |
| `account.move_notify` | `true` | Push each automatic move to your phone |
| `account.move_digest` | `true` | Push a daily digest |
| `account.move_cap_5h` | `95` | 5-hour level an aggressive account may not be projected over |
| `account.move_cap_7d` | `98` | The same for the week |
| `account.move_cap_5h_protected` | `80` | 5-hour cap of a protected account |
| `account.move_cap_7d_protected` | `80` | Weekly cap of a protected account |
| `account.move_hysteresis` | `5` | Move until the account is this far under its caps |
| `account.move_burn_min` | `10` | Minutes over which burn is measured |
| `account.move_week_span_h` | `5` | Hours ahead the weekly level is projected |
| `account.move_spike_passes` | `2` | Passes in a row a trigger must hold |
| `account.move_spike_near_min` | `30` | A hit this near needs no second pass |
| `account.move_spike_far_hold_min` | `10` | A farther hit must hold this long; `0` turns it off |
| `account.move_young_min` | `15` | A session this young does not count yet |
| `account.move_min_burn` | `1` | Points per hour below which a session is not moved |
| `account.move_cooldown_min` | `20` | Minutes before the same session moves again |
| `account.move_no_return_min` | `60` | Minutes before it may go back where it came from |
| `account.move_account_moves` | `5` | Moves into one account per window |
| `account.move_account_burn` | `40` | Points per hour moved into one account per window |
| `account.move_account_window_min` | `15` | That window, in minutes |
| `account.move_stale_min` | `10` | A reading older than this is not used; `0` turns it off |
| `account.move_reset_skip_min` | `10` | No 5-hour move when the hit is this close to the reset |
| `account.move_stopped_wait_min` | `20` | A session stopped by a limit moves if the reset is this far off |
| `account.move_owner_grace_min` | `0` | Leave a session you typed into for this long; `0` is off |
| `account.move_step_wait_min` | `3` | Minutes to wait for a running tool step to end |
| `account.move_pass_wait_s` | `90` | Seconds one pass waits for such steps |
| `account.move_expiring_h` | `3` | Hours before a protected account's weekly reset when its cap rises; `0` never |
| `account.move_dest_horizon_min` | `0` | Retired, ignored |
| `account.move_drain_dest_margin` | `2` | Points under its caps a move into a draining account leaves |
| `account.move_pull_min_burn` | `3` | A draining account pulls sessions burning at least this |
| `account.move_pull_margin` | `10` | Points under its caps a pull leaves |
| `account.move_pull_quiet_min` | `15` | No pull this soon after a move off the account |
| `account.drain_slack` | `2` | An aggressive account drains when its reset is near enough, by this factor |
| `account.drain_slack_protected` | `1.5` | The same for a protected account |
| `account.drain_aim_7d` | `96` | Weekly level a draining account aims for |
| `account.drain_cap_max_7d` | `99` | Highest the weekly cap is raised for a draining account |
| `account.pin_reserve_5h` | `10` | Points of the 5-hour window kept per pinned session |
| `account.pin_reserve_7d` | `5` | Points of the week kept per pinned session |

## Peers

| Key | Default | What it does |
| --- | --- | --- |
| `peers.enabled` | `false` | Set by `wy peers enable` ([peers](peers.md)) |
| `peers.delivery` | `"honest"` | Accepted, but this version does not use it |
| `peers.hub_may_widen` | `true` | Accept a wider peers matrix signed by the hub for an owner sign-in |

## Terminal

| Key | Default | What it does |
| --- | --- | --- |
| `terminal.source` | `"auto"` | Where `wy board` reads from: `auto`, `hub` or `local` |
| `terminal.ascii` | `false` | Plain characters only in `wy board` |
| `terminal.band` | `true` | Pane: show a band when another session needs you |
| `terminal.pane_auto_open` | `true` | Pane: open by itself in wide sessions |
| `terminal.titles` | `false` | Set by `wy term titles on` or `off`; `wy config set` refuses it |

## Direct push

`wy direct-push` sets these ([alerts](alerts.md#direct-push-from-a-machine)).

| Key | Default | What it does |
| --- | --- | --- |
| `push.direct.enabled` | `false` | Send ntfy pushes from this machine when the hub is unreachable |
| `push.direct.server` | `"https://ntfy.sh"` | The ntfy server |
| `push.direct.private` | `true` | Leave names out of the text |
| `push.direct.after_s` | `120` | Seconds without the hub before this machine pushes |

## Providers, jobs and other

See [providers](../providers.md#config).

| Key | Default | What it does |
| --- | --- | --- |
| `providers.<id>.<field>` | | `enabled`, `bin`, `default_model`, `open_url`, `usage_poll`, `remote_control` |
| `providers.<id>.accounts.<account>.<label\|colour>` | | Name and colour of a provider account (`home` is set by `wy grok\|agy account add`) |
| `tasks.kinds` | camera, db, search, admin, bounded-fix, refactor, review | Kinds of job you record |
| `tasks.min_samples` | `5` | Judged jobs needed before a pass rate is shown |
| `tasks.window` | `"30d"` | How far back job measures look |
| `tasks.defaults.<kind>` | | Your preferred `provider/model` for a kind |
| `capability.<provider>/<model>.<field>` | | Override a model's price or turn it off |
| `version` | `1` | The file's format; read only |
