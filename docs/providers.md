# Providers: the agent CLIs Watchyard knows

Watchyard started as a Claude Code tool. A **provider** is one agent CLI it can report on and
hand work to: `claude` (Claude Code), `grok` (xAI Grok Build, see [grok.md](grok.md)) and `agy`
(Google Antigravity CLI). Each one sits behind the same small interface (`internal/provider`):
install detection, accounts, plan usage, models, browser links and per-job usage. This first
slice only reports; nothing routes work by provider yet.

## Commands

| Command | What it does |
|---|---|
| `wy providers` | each provider: installed or not (and its version), its accounts, plan usage, models and links |
| `wy providers --json` | the same as a JSON array, one report per provider, in the order claude, grok, agy |
| `wy account list --providers --json` | `{"folders": [...], "providers": [...]}`: the folder array of `account list --json` plus the provider reports |
| `wy account list` | as before; the lines after the Claude folders now come from every installed provider other than Claude (grok as before, agy added) |

`wy account list --json` without `--providers` is unchanged: a bare array of folders.
Everything is local; no hub is needed.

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
  `auth_method` in `~/.grok/models_cache.json`. The text of `wy account list` is unchanged.
- **agy**: `agy -p /usage`, `/model` and `/credits` with `--output-format json`, `agy models` and
  `agy remote-control status`. Each call has a 30-second timeout and its answer is reused for
  5 minutes (`usage_poll`), kept in `<state>/providers/` (mode 0600). The email comes from
  agy's own log (`~/.gemini/antigravity-cli/log/cli-*.log`). When `/usage` exits 2 the login
  is an API key: the account is signed in with `auth_note` "api-key, no plan quota" and no
  windows. `remaining_fraction` becomes `used_pct` = (1 - fraction) x 100. These slash
  commands read state; they do not run a model turn.

## Browser links

`open_url` on an account is the provider's web origin (`https://claude.ai`, `https://grok.com`,
`https://antigravity.google.com`, or config `open_url`). An agy conversation links to
`<open_url>/r/<instance>?p=c%2F<conversation id>` when `remote_control` is on and
`agy remote-control status` names an instance. Watchyard never starts the remote-control
daemon; with no instance there is no session link.

## Config

Every key is optional (`wy config set providers.agy.usage_poll 2m`):

```toml
[providers.agy]
enabled = true            # false: reported as disabled, never run
bin = ""                  # path to the CLI; empty finds it on PATH, then ~/.local/bin
default_model = ""        # marks the default in the model list (agy: else /model)
open_url = ""             # account link; empty is the provider's site
usage_poll = "5m"         # how long a plan reading is reused; "0" asks every time
remote_control = true     # agy: build session links from remote-control status

[providers.agy.accounts.default]
label = "gemini"
colour = "blue"
```

Account keys are the folder for Claude (`providers.claude.accounts."~/.claude-2".label`) and
`default` for grok and agy.

## Safety

Watchyard never reads `oauth_creds.json`, `auth.json`, `.credentials.json` or any other token
file, never prints the `identity` field of Grok's models cache, never runs a prompt to read
usage and never starts a daemon. Tests use fake binaries and fixtures only.

## Not built yet

- Routing work by provider (`wy account next` still picks Claude folders only).
- Per-job usage for claude and agy (`JobUsage` returns "unsupported"; `agycli.ParseRun`
  already reads agy's run output for when Watchyard records it).
- Provider accounts on the hub and the board.
