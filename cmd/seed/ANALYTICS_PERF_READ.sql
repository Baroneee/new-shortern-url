-- pgbench -D link_count=1..100. Three separate SQL statements per transaction.
\set link_no random(1, :link_count)
SELECT COUNT(*), COUNT(*) FILTER (WHERE is_human),
       COUNT(DISTINCT visitor_hash)
FROM link_click_events
WHERE short_link_id = ('90000000-0000-4000-8000-' || lpad(:link_no::text, 12, '0'))::uuid
  AND clicked_at >= now() - interval '30 days' AND clicked_at <= now()
  AND is_human = true;

SELECT date_trunc('hour', clicked_at) AS bucket, COUNT(*),
       COUNT(DISTINCT visitor_hash)
FROM link_click_events
WHERE short_link_id = ('90000000-0000-4000-8000-' || lpad(:link_no::text, 12, '0'))::uuid
  AND clicked_at >= now() - interval '30 days' AND clicked_at <= now()
  AND is_human = true
GROUP BY 1 ORDER BY 1;

SELECT COALESCE(NULLIF(channel, ''), 'direct') AS name, COUNT(*) AS clicks
FROM link_click_events
WHERE short_link_id = ('90000000-0000-4000-8000-' || lpad(:link_no::text, 12, '0'))::uuid
  AND clicked_at >= now() - interval '30 days' AND clicked_at <= now()
  AND is_human = true
GROUP BY 1 ORDER BY clicks DESC;
