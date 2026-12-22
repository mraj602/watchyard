# Benchmark Suite Example

This directory holds an example benchmark suite for `wy bench`.

## Layout

- `suite.toml`: Suite configuration. Defines `spend_cap_usd` and the list of enabled `tasks`.
- `<task>/`: One directory per task (for example, `example-off-by-one/`):
  - `task.toml`: Task metadata (`name`, `kind`, `prompt`, `repo`, `commit`, `timeout`, `check`, `est_cost_usd`, `example`).
  - `prompt.md`: Prompt passed to the agent.
  - `check.sh`: Verification script run in the task's working copy (`$BENCH_TASK_DIR` points to the pristine task directory).
  - `repo/`: Self-contained repository copied into a fresh git repository when `repo` in `task.toml` is empty.

## Defaults and Enabling Tasks

`suite.toml` ships with `tasks = []`, so the suite is empty by default. To enable the example task, add its directory name to `tasks` in `suite.toml`:

```toml
tasks = ["example-off-by-one"]
```

## How `wy bench run` Works

- `wy bench run` copies each enabled task into a scratch git worktree per provider/model.
- Each run is recorded as a job outcome with `source` set to `"bench"` and `verdict_by` set to `"test"`.
- Runs are never scheduled automatically; they only execute when invoked explicitly.
- The spend cap (`spend_cap_usd`, default `5.0`) stops a run if estimated spend would exceed or reaches the cap.
