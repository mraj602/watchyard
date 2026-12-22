-- Version 27: a covering index for the analytics scans of token_row (analytics.md).
-- TokenBuckets and TokenSessions filter on ts and read seat, model, session, project and
-- the counters. The ts index still fetched every row; on a cold cache a 30-day scan of
-- the production log took about a minute. This index answers both scans without the table.

CREATE INDEX token_row_analytics ON token_row(ts, seat_id, model, session_id, project, input, output, cache_5m, cache_1h, cache_read);
