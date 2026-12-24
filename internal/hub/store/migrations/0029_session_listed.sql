-- Version 29: what each session_list record said about each session, so a refold need not
-- read and parse a slot's whole list history (states.md 5.1). The hub fills it at ingest and
-- for older records in small batches after it starts.

CREATE TABLE session_listed (
  session_id    TEXT    NOT NULL,                    -- '' = the list in record_id was complete
  record_id     TEXT    NOT NULL REFERENCES record(id) ON DELETE CASCADE,
  status        TEXT    NOT NULL DEFAULT '',         -- the item's status
  started_at    INTEGER NOT NULL DEFAULT 0,          -- the item's startedAt, 0 = none
  PRIMARY KEY (record_id, session_id)
) STRICT, WITHOUT ROWID;

-- How far the session_list records that were there before this version are in
-- session_listed: every one at or before (upto_ts, upto_id), and all once done = 1.
CREATE TABLE session_listed_state (
  id            INTEGER NOT NULL PRIMARY KEY CHECK (id = 1),
  upto_ts       INTEGER NOT NULL,
  upto_id       TEXT    NOT NULL,
  done          INTEGER NOT NULL CHECK (done IN (0, 1))
) STRICT;
INSERT INTO session_listed_state (id, upto_ts, upto_id, done)
  SELECT 1, -9223372036854775807, '', NOT EXISTS (SELECT 1 FROM record WHERE kind = 'session_list');
