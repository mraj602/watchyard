---
name: providers
description: Choose which provider (claude, grok, agy) and model to hand a bounded job to, using the owner's own measurements, and record the outcome afterwards. Use when a bounded job needs a provider and model, when you hand that job to grok or agy, or when you record and judge what happened.
allowed-tools: Bash(wy providers:*), Bash(wy account next:*), Bash(wy job record:*), Bash(wy job verdict:*), Bash(wy job list:*), Bash(wy job measure:*), Bash(wy fit:*)
---

Choose which provider (`claude`, `grok`, `agy`) and model to hand a bounded job to. Use the
owner's own measurements, and record the outcome afterwards.

## Steps

1. Run `wy account next --task-kind <kind> --no-reserve --json`.
2. Read `advice.options[]`. Each option has `provider`, `model`, `account`, `measured` and
   `room`. `measured` has `n`, `pass_rate` (null when `n` is under `min_samples`),
   `median_cost_usd`, `median_minutes`, `lane_n` and `bench_n`.
3. Options are sorted by `advice.sorted_by`: the config default first, then measured pass
   rate, then unmeasured.
   There is one option per provider account (`account`), so pick the account too:
   `wy grok run --account <key>`, `wy agy run --account <key>`.
4. Task kinds come from `[tasks] kinds` in config. `wy job measure --json` and
   `wy fit --json` show the matrix alone.

## Launching

`wy account next` launches a Grok or agy job itself only when the owner set
`[providers] next_may_launch = true`. It refuses to pick a provider with no measurements
for that task kind unless you name it with `--provider <id>`. Otherwise run it yourself
with `wy grok run` or `wy agy run` and pass `--task-kind`.

## Recording

Every handed-off job is recorded. `wy grok run` and `wy agy run` with `--task-kind` record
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
- Do not move work to another provider or account to get around a usage limit. Advice
  reports what each provider measured and how much room is left. It is not a reason to
  move work off an account that is near its limit.
- Never read credential files.
- If `wy` is not on PATH, say so and stop.
