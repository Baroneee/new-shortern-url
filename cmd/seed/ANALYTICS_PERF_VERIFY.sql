-- Run after all clients stop and transactions finish, on the fixture database.
-- One row per link/day; every *_difference must be zero.
WITH raw AS (
    SELECT short_link_id, (clicked_at AT TIME ZONE 'UTC')::date AS day,
           COUNT(*) AS total, COUNT(*) FILTER (WHERE is_human) AS human,
           COUNT(*) FILTER (WHERE NOT is_human) AS bot,
           COUNT(*) FILTER (WHERE is_unique) AS marked_unique,
           COUNT(DISTINCT visitor_hash) AS distinct_visitors
    FROM link_click_events
    WHERE short_link_id IN (SELECT id FROM short_links WHERE user_id = '90000000-0000-4000-8000-000000000000')
    GROUP BY 1, 2
), visitors AS (
    SELECT short_link_id, seen_date AS day, COUNT(*) AS total
    FROM link_unique_visitors
    WHERE short_link_id IN (SELECT id FROM short_links WHERE user_id = '90000000-0000-4000-8000-000000000000')
    GROUP BY 1, 2
), metrics AS (
    SELECT short_link_id, date AS day, total_clicks, human_clicks, bot_clicks, unique_clicks
    FROM link_daily_metrics
    WHERE short_link_id IN (SELECT id FROM short_links WHERE user_id = '90000000-0000-4000-8000-000000000000')
)
SELECT COALESCE(r.short_link_id, v.short_link_id, m.short_link_id) AS link_id,
       COALESCE(r.day, v.day, m.day) AS utc_day,
       COALESCE(r.total, 0) AS raw_events,
       COALESCE(m.total_clicks, 0) - COALESCE(r.total, 0) AS total_difference,
       COALESCE(m.human_clicks, 0) - COALESCE(r.human, 0) AS human_difference,
       COALESCE(m.bot_clicks, 0) - COALESCE(r.bot, 0) AS bot_difference,
       COALESCE(v.total, 0) - COALESCE(r.distinct_visitors, 0) AS visitor_difference,
       COALESCE(r.marked_unique, 0) - COALESCE(r.distinct_visitors, 0) AS marked_unique_difference,
       COALESCE(m.unique_clicks, 0) - COALESCE(r.distinct_visitors, 0) AS metric_unique_difference
FROM raw r
FULL JOIN visitors v ON v.short_link_id = r.short_link_id AND v.day = r.day
FULL JOIN metrics m ON m.short_link_id = COALESCE(r.short_link_id, v.short_link_id)
                   AND m.day = COALESCE(r.day, v.day)
ORDER BY 1, 2;

-- Save this total before and after each run; compare its delta with committed
-- pgbench transactions, not offered, skipped, failed or retried requests.
SELECT COUNT(*) AS fixture_raw_events
FROM link_click_events
WHERE short_link_id IN (SELECT id FROM short_links WHERE user_id = '90000000-0000-4000-8000-000000000000');
