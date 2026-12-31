-- Execute after loading each scale, with no concurrent writer unless measuring
-- deliberately under load. EXPLAIN ANALYZE executes the queries.
ANALYZE link_click_events;
ANALYZE link_unique_visitors;
ANALYZE link_daily_metrics;

EXPLAIN (ANALYZE, BUFFERS)
SELECT COUNT(*), COUNT(DISTINCT visitor_hash)
FROM link_click_events
WHERE short_link_id = '90000000-0000-4000-8000-000000000001'
  AND clicked_at >= now() - interval '30 days' AND clicked_at <= now()
  AND is_human = true;

EXPLAIN (ANALYZE, BUFFERS)
SELECT date_trunc('hour', clicked_at) AS bucket, COUNT(*), COUNT(DISTINCT visitor_hash)
FROM link_click_events
WHERE short_link_id = '90000000-0000-4000-8000-000000000001'
  AND clicked_at >= now() - interval '30 days' AND clicked_at <= now()
  AND is_human = true
GROUP BY 1 ORDER BY 1;

EXPLAIN (ANALYZE, BUFFERS)
SELECT COALESCE(NULLIF(channel, ''), 'direct') AS name, COUNT(*) AS clicks
FROM link_click_events
WHERE short_link_id = '90000000-0000-4000-8000-000000000001'
  AND clicked_at >= now() - interval '30 days' AND clicked_at <= now()
  AND is_human = true
GROUP BY 1 ORDER BY clicks DESC;
