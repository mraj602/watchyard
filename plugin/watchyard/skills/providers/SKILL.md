---
name: providers
description: Choose which provider (claude, grok, agy, codex) and model to hand a bounded job to, using the owner's own measurements, and record the outcome afterwards. Use when a bounded job needs a provider and model, when you hand that job to grok, agy or codex, or when you record and judge what happened.
allowed-tools: Bash(wy providers:*), Bash(wy account next:*), Bash(wy job record:*), Bash(wy job verdict:*), Bash(wy job list:*), Bash(wy job measure:*), Bash(wy fit:*)
---

Choose which provider (`claude`, `grok`, `agy`, `codex`) and model to hand a bounded job to. Use the
owner's own measurements, and record the outcome afterwards.

## Steps

1. Run `wy account next --task-kind <kind> --no-reserve --json`.
2. Read `advice.options[]`. Each option has `provider`, `model`, `account`, `measured` and
   `room`. `measured` has `n`, `pass_rate` (null when `n` is under `min_samples`),
   `median_cost_usd`, `median_minutes`, `lane_n` and `bench_n`.
3. Options are sorted by `advice.sorted_by`: the config default first, then measured pass
   rate, then unmeasured.
   There is one option per provider account (`account`), so pick the account too:
   `wy grok run --account <key>`, `wy agy run --account <key>`,
   `wy codex run --account <key>`.
4. Task kinds come from `[tasks] kinds` in config. `wy job measure --json` and
   `wy fit --json` show the matrix alone.

## Offers

`wy account next` picks a Claude account. It always adds an "Also available for simpler work"
section (JSON: `alternatives`) listing each signed-in grok, agy and codex account with its limits,
models (lightest first) and run command. They are never picked automatically. Prefer them
for tasks that are simple, short, well-bounded or don't need Claude, pick a lighter model
when the task is easy, review the result, and record the job with `--task-kind`.
`wy account next --provider grok|agy|codex` prints just that provider's entry.

For Claude, `--account <label>` places on that account or exits 4 with why, and
`--exclude <label,label>` leaves accounts out, for example when a reviewer must not run on the
builder's account.

## Launching

`wy account next` launches a Grok, agy or codex job itself only when the owner set
`next.may_launch = true` (`wy config set next.may_launch true`). It refuses to pick a provider with no measurements
for that task kind unless you name it with `--provider <id>`. Otherwise run it yourself
with `wy grok run`, `wy agy run` or `wy codex run` and pass `--task-kind`.

## Recording

Every handed-off job is recorded. `wy grok run`, `wy agy run` and `wy codex run` with `--task-kind` record
automatically. Otherwise record it yourself:

```
wy job record --provider P --model M --task-kind K --job-ref REF
```

- `wy job verdict <id> pass|fail --by test` after the tests run.
- `wy job verdict <id> pass|fail --by reviewer:<your handle>` after you review the diff.

A job counts as passed only when both the test verdict and the reviewer verdict are pass.
Only the owner uses `--override`. `self` verdicts never count.

## Rules

- Report measured numbers with their sample size. Never use words like "better" or
  "smarter". A blank pass rate means too few samples.
- Do not move work to another provider or account to get around a usage limit on work that
  needs Claude. Handing simple, short work to a listed grok, agy or codex account is the point of
  the offer; hand it over only when it is that kind of work.
- Never read credential files.
- If `wy` is not on PATH, say so and stop.
