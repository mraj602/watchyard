-- Version 28: token_row summed per 15-minute bucket, session, seat, model and project, so a
-- long analytics range does not scan every row (analytics.md 3). The hub keeps it in step
-- with token_row and fills it for older rows in small batches after it starts.

CREATE TABLE token_rollup (
  bucket        INTEGER NOT NULL,                    -- ts of the 15-minute bucket's start
  session_id    TEXT    NOT NULL,
  seat_id       TEXT    NOT NULL DEFAULT '',         -- '' = Unattributed
  model         TEXT    NOT NULL DEFAULT '',
  project       TEXT    NOT NULL DEFAULT '',
  input         INTEGER NOT NULL,
  output        INTEGER NOT NULL,
  cache_5m      INTEGER NOT NULL,
  cache_1h      INTEGER NOT NULL,
  cache_read    INTEGER NOT NULL,
  replies       INTEGER NOT NULL,
  first_ts      INTEGER NOT NULL,
  last_ts       INTEGER NOT NULL,
  PRIMARY KEY (bucket, session_id, seat_id, model, project)
) STRICT, WITHOUT ROWID;
CREATE INDEX token_rollup_session ON token_rollup(session_id);

-- How far the rows that were there before this version are summed: a token_row at or before
-- (upto_ts, upto_key) is in token_rollup, and every row is once done = 1.
CREATE TABLE token_rollup_state (
  id            INTEGER NOT NULL PRIMARY KEY CHECK (id = 1),
  upto_ts       INTEGER NOT NULL,
  upto_key      TEXT    NOT NULL,
  done          INTEGER NOT NULL CHECK (done IN (0, 1)),
  pruned_to     INTEGER NOT NULL DEFAULT 0       -- token rows before this may be pruned (0 = never)
) STRICT;
INSERT INTO token_rollup_state (id, upto_ts, upto_key, done)
  SELECT 1, -9223372036854775807, '', NOT EXISTS (SELECT 1 FROM token_row);
