-- pgbench -D link_count=1..100 -D visitor_pool=1..10000000
-- One pgbench transaction is one simulated RecordRedirect transaction.
\set link_no random(1, :link_count)
\set visitor_no random(1, :visitor_pool)
BEGIN;
WITH input AS (
    SELECT ('90000000-0000-4000-8000-' || lpad(:link_no::text, 12, '0'))::uuid AS link_id,
           lpad(to_hex(:visitor_no::bigint), 64, '0') AS visitor_hash,
           now() AS clicked_at,
           (now() AT TIME ZONE 'UTC')::date AS seen_date
), visitor AS (
    INSERT INTO link_unique_visitors
        (short_link_id, visitor_hash, seen_date, first_seen_at, last_seen_at)
    SELECT link_id, visitor_hash, seen_date, clicked_at, clicked_at FROM input
    ON CONFLICT (short_link_id, visitor_hash, seen_date) DO NOTHING
    RETURNING 1
), event AS (
    INSERT INTO link_click_events
        (id, short_link_id, clicked_at, visitor_hash, is_unique, is_human,
         channel, is_in_app_browser, created_at)
    SELECT gen_random_uuid(), link_id, clicked_at, visitor_hash,
           EXISTS (SELECT 1 FROM visitor), true, 'direct', false, clicked_at
    FROM input
    RETURNING short_link_id, clicked_at, is_unique
)
INSERT INTO link_daily_metrics
    (short_link_id, date, total_clicks, human_clicks, bot_clicks,
     unique_clicks, first_clicked_at, updated_at)
SELECT short_link_id, (clicked_at AT TIME ZONE 'UTC')::date, 1, 1, 0,
       is_unique::int, clicked_at, clicked_at
FROM event
ON CONFLICT (short_link_id, date) DO UPDATE
SET total_clicks = link_daily_metrics.total_clicks + 1,
    human_clicks = link_daily_metrics.human_clicks + 1,
    bot_clicks = link_daily_metrics.bot_clicks,
    unique_clicks = link_daily_metrics.unique_clicks + EXCLUDED.unique_clicks,
    first_clicked_at = LEAST(link_daily_metrics.first_clicked_at, EXCLUDED.first_clicked_at),
    updated_at = EXCLUDED.updated_at;
-- Unlike the application, the benchmark also updates newly inserted visitors.
UPDATE link_unique_visitors
SET first_seen_at = LEAST(first_seen_at, now()),
    last_seen_at = GREATEST(last_seen_at, now())
WHERE short_link_id = ('90000000-0000-4000-8000-' || lpad(:link_no::text, 12, '0'))::uuid
  AND visitor_hash = lpad(to_hex(:visitor_no::bigint), 64, '0')
  AND seen_date = (now() AT TIME ZONE 'UTC')::date;
COMMIT;
