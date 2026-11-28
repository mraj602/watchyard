-- Version 26: other agent CLIs (docs/providers.md) and job outcomes (record.md 4.14, 4.15).
-- Additive only: nothing is dropped or rewritten.
--
-- seat.provider: which CLI the seat is a login of; every existing seat is 'claude'. A Grok
-- or agy seat is keyed account_uuid '<provider>:<stable id>', org_uuid '<provider>'.
-- seat.open_url: the provider's browser link (an https URL with a host; anything else is dropped).
-- seat.models_json: the provider's model list of the newest provider_usage record.
-- seat.reading_json, seat.reading_at: the newest provider_usage reading of a non-Claude seat,
-- kept whole (its windows have a group and may be estimates, which limit_sample and
-- usage_window cannot hold; it never feeds Claude alerts or calibration).
ALTER TABLE seat ADD COLUMN provider TEXT NOT NULL DEFAULT 'claude' CHECK (length(provider) BETWEEN 1 AND 32);
ALTER TABLE seat ADD COLUMN open_url TEXT;
ALTER TABLE seat ADD COLUMN models_json TEXT CHECK (models_json IS NULL OR json_valid(models_json));
ALTER TABLE seat ADD COLUMN reading_json TEXT CHECK (reading_json IS NULL OR json_valid(reading_json));
ALTER TABLE seat ADD COLUMN reading_at INTEGER;

-- One job handed to a provider model (record.md 4.15): the newest job_outcome record of a
-- record_id (by updated_at). verdicts_json holds the verdict entries so the hub folds the
-- same effective verdict as the machine (pass needs test pass and a reviewer pass; an owner
-- entry wins). Not a prune target.
CREATE TABLE job_outcome (
  id              INTEGER NOT NULL PRIMARY KEY,
  record_id       TEXT    NOT NULL UNIQUE,
  seat_id         TEXT,                              -- the seat of the record's envelope, if any
  machine_id      TEXT    NOT NULL,
  provider        TEXT    NOT NULL,
  account         TEXT    NOT NULL DEFAULT '',
  model           TEXT    NOT NULL DEFAULT '',
  effort          TEXT    NOT NULL DEFAULT '',
  task_kind       TEXT    NOT NULL DEFAULT '',
  source          TEXT    NOT NULL CHECK (source IN ('lane', 'bench')),
  job_ref         TEXT    NOT NULL DEFAULT '',
  bench_task      TEXT    NOT NULL DEFAULT '',
  verdict         TEXT    NOT NULL DEFAULT 'unknown' CHECK (verdict IN ('pass', 'fail', 'partial', 'unknown')),
  verdict_by      TEXT,
  verdicts_json   TEXT    NOT NULL DEFAULT '[]' CHECK (json_valid(verdicts_json)),
  tokens_in       INTEGER NOT NULL DEFAULT 0,
  tokens_out      INTEGER NOT NULL DEFAULT 0,
  tokens_cached   INTEGER NOT NULL DEFAULT 0,
  tokens_thinking INTEGER NOT NULL DEFAULT 0,
  cost_usd        REAL,
  quota_pct       REAL,
  quota_est       INTEGER NOT NULL DEFAULT 0 CHECK (quota_est IN (0, 1)),
  duration_ms     INTEGER NOT NULL DEFAULT 0,
  started_at      INTEGER NOT NULL,
  updated_at      INTEGER NOT NULL,
  received_at     INTEGER NOT NULL                   -- hub time of the newest stored version
) STRICT;
CREATE INDEX job_outcome_fit ON job_outcome(provider, model, task_kind, started_at);
