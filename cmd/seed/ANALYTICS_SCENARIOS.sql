-- Level 1 functional scenarios. For the separate Level 2-5 pgbench
-- workloads, setup, safety instructions and result templates, see
-- ANALYTICS_SCENARIOS.md and the ANALYTICS_PERF_*.sql files.
/* ================================================================
   0. Test variables and cleanup
   ================================================================ */

-- Test identifiers
-- user:  00000000-0000-4000-8000-000000000001
-- link:  00000000-0000-4000-8000-000000000011
-- code:  scene-main

BEGIN;

DELETE FROM link_click_events
WHERE short_link_id IN (
    SELECT id FROM short_links
    WHERE id = '00000000-0000-4000-8000-000000000011' OR code = 'scene-main'
);
DELETE FROM link_daily_metrics
WHERE short_link_id IN (
    SELECT id FROM short_links
    WHERE id = '00000000-0000-4000-8000-000000000011' OR code = 'scene-main'
);
DELETE FROM link_unique_visitors
WHERE short_link_id IN (
    SELECT id FROM short_links
    WHERE id = '00000000-0000-4000-8000-000000000011' OR code = 'scene-main'
);
DELETE FROM link_tags
WHERE short_link_id IN (
    SELECT id FROM short_links
    WHERE id = '00000000-0000-4000-8000-000000000011' OR code = 'scene-main'
);
DELETE FROM short_links
WHERE id = '00000000-0000-4000-8000-000000000011' OR code = 'scene-main';
DELETE FROM users WHERE id = '00000000-0000-4000-8000-000000000001';

INSERT INTO users (
    id, created_at, updated_at, display_name, username, email, password, role
)
VALUES (
    '00000000-0000-4000-8000-000000000001',
    NOW() - INTERVAL '31 days', NOW(),
    'Analytics Scenario User', 'analytics_scene_user',
    'analytics.scene@example.test', 'not-used-in-runtime-test', 'user'
)
ON CONFLICT (id) DO NOTHING;

INSERT INTO short_links (
    id, created_at, expires_at, user_id, code, original_url, label, is_custom
)
VALUES (
    '00000000-0000-4000-8000-000000000011',
    NOW() - INTERVAL '30 days', NOW() + INTERVAL '365 days',
    '00000000-0000-4000-8000-000000000001',
    'scene-main',
    'https://example.test/launch?utm_source=google&utm_medium=cpc&utm_campaign=launch&utm_term=shortlink&utm_content=cta',
    'Analytics test link', true
)
ON CONFLICT (code) DO UPDATE
SET id = EXCLUDED.id,
    user_id = EXCLUDED.user_id,
    original_url = EXCLUDED.original_url,
    label = EXCLUDED.label,
    is_custom = EXCLUDED.is_custom,
    created_at = EXCLUDED.created_at,
    expires_at = EXCLUDED.expires_at;

INSERT INTO link_tags (id, short_link_id, key, value, created_at)
VALUES
    (gen_random_uuid(), '00000000-0000-4000-8000-000000000011', 'team', 'growth', NOW()),
    (gen_random_uuid(), '00000000-0000-4000-8000-000000000011', 'campaign', 'launch', NOW())
ON CONFLICT (short_link_id, key, value) DO NOTHING;

COMMIT;


/* ================================================================
   1. Setup synthetic runtime data
   Scenario: 7 days, hourly burst, human/bot, channels, UTM, geo,
             devices, and cross-day repeated visitors.
   ================================================================ */

BEGIN;

-- 7 days x 24 hours x 1-? synthetic events
WITH visitor AS (
    SELECT repeat('a', 64) AS visitor_hash
), source AS (
    SELECT
        '00000000-0000-4000-8000-000000000011'::uuid AS short_link_id,
        date_trunc('hour', NOW() - ((d * 24 + h) || ' hours')::interval) AS clicked_at,
        (d * 24 + h) AS sequence_no,
        d
    FROM generate_series(0, 6) AS d
    CROSS JOIN generate_series(0, 23) AS h
)
INSERT INTO link_click_events (
    id, short_link_id, clicked_at, visitor_hash, is_unique, is_human,
    bot_category, referrer, referrer_host, channel,
    utm_source, utm_medium, utm_campaign, utm_term, utm_content,
    country_code, region, city,
    device_type, operating_system, operating_system_version,
    browser, browser_version, is_in_app_browser, created_at
)
SELECT
    gen_random_uuid(),
    s.short_link_id,
    s.clicked_at,
    CASE
        WHEN i <= 3 THEN repeat(chr(97 + i), 64)
        ELSE repeat(chr(97 + (i % 12)), 64)
    END,
    FALSE,
    i <= 3 OR i % 10 <> 0,
    CASE WHEN i % 10 = 0 THEN 'search-indexer' ELSE '' END,
    CASE i % 5
        WHEN 0 THEN 'https://www.google.com/search?q=test'
        WHEN 1 THEN 'https://www.facebook.com/share'
        WHEN 2 THEN 'https://gmail.com/mail'
        WHEN 3 THEN 'https://example.org/article'
        ELSE ''
    END,
    CASE i % 5
        WHEN 0 THEN 'google.com'
        WHEN 1 THEN 'facebook.com'
        WHEN 2 THEN 'gmail.com'
        WHEN 3 THEN 'example.org'
        ELSE ''
    END,
    CASE i % 5
        WHEN 0 THEN 'search'
        WHEN 1 THEN 'social'
        WHEN 2 THEN 'email'
        WHEN 3 THEN 'website'
        ELSE 'direct'
    END,
    'google', 'cpc', 'launch', 'shortlink', 'cta',
    CASE i % 8
        WHEN 0 THEN 'US'
        WHEN 1 THEN 'VN'
        WHEN 2 THEN 'JP'
        WHEN 3 THEN 'GB'
        WHEN 4 THEN 'DE'
        ELSE ''
    END,
    CASE i % 8
        WHEN 0 THEN 'California'
        WHEN 1 THEN 'Ho Chi Minh City'
        WHEN 2 THEN 'Tokyo'
        WHEN 3 THEN 'England'
        WHEN 4 THEN 'Berlin'
        ELSE ''
    END,
    CASE i % 8
        WHEN 0 THEN 'San Francisco'
        WHEN 1 THEN 'Ho Chi Minh City'
        WHEN 2 THEN 'Tokyo'
        WHEN 3 THEN 'London'
        WHEN 4 THEN 'Berlin'
        ELSE ''
    END,
    CASE i % 4
        WHEN 0 THEN 'mobile'
        WHEN 1 THEN 'desktop'
        WHEN 2 THEN 'tablet'
        ELSE 'desktop'
    END,
    CASE i % 5
        WHEN 0 THEN 'Android'
        WHEN 1 THEN 'iOS'
        WHEN 2 THEN 'Windows'
        WHEN 3 THEN 'macOS'
        ELSE 'Linux'
    END,
    '',
    CASE i % 5
        WHEN 0 THEN 'Chrome'
        WHEN 1 THEN 'Safari'
        WHEN 2 THEN 'Edge'
        WHEN 3 THEN 'Safari'
        ELSE 'Firefox'
    END,
    '',
    i % 11 = 0,
    s.clicked_at
FROM source s
CROSS JOIN generate_series(1, CASE
    WHEN EXTRACT(HOUR FROM s.clicked_at) = 12 THEN 12
    WHEN EXTRACT(HOUR FROM s.clicked_at) = 13 THEN 8
    ELSE 2
END) i;

-- Mark only the first event for each visitor on each UTC date.
WITH ranked AS (
    SELECT id,
           ROW_NUMBER() OVER (
               PARTITION BY visitor_hash, timezone('UTC', clicked_at)::date
               ORDER BY clicked_at, id
           ) AS visitor_rank
    FROM link_click_events
    WHERE short_link_id = '00000000-0000-4000-8000-000000000011'
)
UPDATE link_click_events e
SET is_unique = TRUE
FROM ranked r
WHERE e.id = r.id
  AND r.visitor_rank = 1;

-- Daily unique visitors, first/last seen and repeat across UTC dates.
INSERT INTO link_unique_visitors (
    short_link_id, visitor_hash, seen_date, first_seen_at, last_seen_at
)
SELECT DISTINCT
    short_link_id,
    visitor_hash,
    timezone('UTC', clicked_at)::date,
    MIN(clicked_at) OVER (
        PARTITION BY short_link_id, visitor_hash, timezone('UTC', clicked_at)::date
    ),
    MAX(clicked_at) OVER (
        PARTITION BY short_link_id, visitor_hash, timezone('UTC', clicked_at)::date
    )
FROM link_click_events
WHERE short_link_id = '00000000-0000-4000-8000-000000000011'
ON CONFLICT (short_link_id, visitor_hash, seen_date) DO UPDATE
SET first_seen_at = LEAST(link_unique_visitors.first_seen_at, EXCLUDED.first_seen_at),
    last_seen_at = GREATEST(link_unique_visitors.last_seen_at, EXCLUDED.last_seen_at);

-- Daily aggregate rebuilt from raw events.
INSERT INTO link_daily_metrics (
    short_link_id, date, total_clicks, human_clicks, bot_clicks,
    unique_clicks, first_clicked_at, updated_at
)
SELECT
    short_link_id,
    timezone('UTC', clicked_at)::date,
    COUNT(*),
    COUNT(*) FILTER (WHERE is_human),
    COUNT(*) FILTER (WHERE NOT is_human),
    COUNT(DISTINCT visitor_hash),
    MIN(clicked_at),
    MAX(clicked_at)
FROM link_click_events
WHERE short_link_id = '00000000-0000-4000-8000-000000000011'
GROUP BY short_link_id, timezone('UTC', clicked_at)::date
ON CONFLICT (short_link_id, date) DO UPDATE
SET total_clicks = EXCLUDED.total_clicks,
    human_clicks = EXCLUDED.human_clicks,
    bot_clicks = EXCLUDED.bot_clicks,
    unique_clicks = EXCLUDED.unique_clicks,
    first_clicked_at = EXCLUDED.first_clicked_at,
    updated_at = EXCLUDED.updated_at;

COMMIT;


/* ================================================================
   2. Expected-state checks
   ================================================================ */

-- 2.1 Raw, visitor and aggregate totals
SELECT
    (SELECT COUNT(*) FROM link_click_events
     WHERE short_link_id = '00000000-0000-4000-8000-000000000011') AS raw_events,
    (SELECT COUNT(*) FROM link_unique_visitors
     WHERE short_link_id = '00000000-0000-4000-8000-000000000011') AS visitor_day_rows,
    (SELECT COUNT(*) FROM link_daily_metrics
     WHERE short_link_id = '00000000-0000-4000-8000-000000000011') AS daily_rows,
    (SELECT COALESCE(SUM(total_clicks), 0) FROM link_daily_metrics
     WHERE short_link_id = '00000000-0000-4000-8000-000000000011') AS aggregate_total;

-- 2.2 Overview-like query
SELECT
    COUNT(*) AS total_clicks,
    COUNT(*) FILTER (WHERE is_human) AS human_clicks,
    COUNT(*) FILTER (WHERE NOT is_human) AS bot_clicks,
    COUNT(DISTINCT visitor_hash) AS unique_clicks,
    MIN(clicked_at) AS first_clicked_at
FROM link_click_events
WHERE short_link_id = '00000000-0000-4000-8000-000000000011'
  AND clicked_at >= NOW() - INTERVAL '30 days'
  AND clicked_at <= NOW()
  AND is_human = TRUE;

-- 2.3 Human=false overview-like query
SELECT
    COUNT(*) AS total_clicks,
    COUNT(*) FILTER (WHERE is_human) AS human_clicks,
    COUNT(*) FILTER (WHERE NOT is_human) AS bot_clicks,
    COUNT(DISTINCT visitor_hash) AS unique_clicks
FROM link_click_events
WHERE short_link_id = '00000000-0000-4000-8000-000000000011'
  AND clicked_at >= NOW() - INTERVAL '30 days'
  AND clicked_at <= NOW();

-- 2.4 Cross-day repeated visitor check
SELECT
    visitor_hash,
    COUNT(DISTINCT seen_date) AS seen_days,
    COUNT(*) AS visitor_day_rows,
    MIN(first_seen_at) AS first_seen,
    MAX(last_seen_at) AS last_seen
FROM link_unique_visitors
WHERE short_link_id = '00000000-0000-4000-8000-000000000011'
GROUP BY visitor_hash
ORDER BY seen_days DESC, visitor_hash;


/* ================================================================
   3. Time-series checks
   ================================================================ */

-- 3.1 Hour
SELECT date_trunc('hour', clicked_at) AS bucket,
       COUNT(*) AS total_clicks,
       COUNT(*) FILTER (WHERE is_human) AS human_clicks,
       COUNT(*) FILTER (WHERE NOT is_human) AS bot_clicks,
       COUNT(DISTINCT visitor_hash) AS unique_clicks
FROM link_click_events
WHERE short_link_id = '00000000-0000-4000-8000-000000000011'
  AND clicked_at >= NOW() - INTERVAL '30 days'
  AND clicked_at <= NOW()
  AND is_human = TRUE
GROUP BY 1
ORDER BY 1;

-- 3.2 Day
SELECT date_trunc('day', clicked_at) AS bucket,
       COUNT(*) AS total_clicks,
       COUNT(*) FILTER (WHERE is_human) AS human_clicks,
       COUNT(*) FILTER (WHERE NOT is_human) AS bot_clicks,
       COUNT(DISTINCT visitor_hash) AS unique_clicks
FROM link_click_events
WHERE short_link_id = '00000000-0000-4000-8000-000000000011'
  AND clicked_at >= NOW() - INTERVAL '30 days'
  AND clicked_at <= NOW()
  AND is_human = TRUE
GROUP BY 1
ORDER BY 1;

-- 3.3 Week
SELECT date_trunc('week', clicked_at) AS bucket,
       COUNT(*) AS total_clicks,
       COUNT(*) FILTER (WHERE is_human) AS human_clicks,
       COUNT(*) FILTER (WHERE NOT is_human) AS bot_clicks,
       COUNT(DISTINCT visitor_hash) AS unique_clicks
FROM link_click_events
WHERE short_link_id = '00000000-0000-4000-8000-000000000011'
  AND clicked_at >= NOW() - INTERVAL '30 days'
  AND clicked_at <= NOW()
  AND is_human = TRUE
GROUP BY 1
ORDER BY 1;


/* ================================================================
   4. Dimension checks
   ================================================================ */

-- 4.1 Channel
SELECT COALESCE(NULLIF(channel, ''), 'direct') AS name, COUNT(*) AS clicks
FROM link_click_events
WHERE short_link_id = '00000000-0000-4000-8000-000000000011'
  AND clicked_at >= NOW() - INTERVAL '30 days'
  AND clicked_at <= NOW()
  AND is_human = TRUE
GROUP BY 1
ORDER BY clicks DESC;

-- 4.2 UTM source/medium/campaign
SELECT CONCAT_WS('/', NULLIF(utm_source, ''), NULLIF(utm_medium, ''), NULLIF(utm_campaign, '')) AS name,
       COUNT(*) AS clicks
FROM link_click_events
WHERE short_link_id = '00000000-0000-4000-8000-000000000011'
  AND clicked_at >= NOW() - INTERVAL '30 days'
  AND clicked_at <= NOW()
  AND is_human = TRUE
GROUP BY 1
ORDER BY clicks DESC;

-- 4.3 Geo country
SELECT COALESCE(NULLIF(country_code, ''), 'Unknown') AS name, COUNT(*) AS clicks
FROM link_click_events
WHERE short_link_id = '00000000-0000-4000-8000-000000000011'
  AND clicked_at >= NOW() - INTERVAL '30 days'
  AND clicked_at <= NOW()
  AND is_human = TRUE
GROUP BY 1
ORDER BY clicks DESC;

-- 4.4 Device/OS/browser
SELECT CONCAT_WS('/', NULLIF(device_type, ''), NULLIF(operating_system, ''), NULLIF(browser, '')) AS name,
       COUNT(*) AS clicks
FROM link_click_events
WHERE short_link_id = '00000000-0000-4000-8000-000000000011'
  AND clicked_at >= NOW() - INTERVAL '30 days'
  AND clicked_at <= NOW()
  AND is_human = TRUE
GROUP BY 1
ORDER BY clicks DESC;


/* ================================================================
   5. EXPLAIN and index diagnosis
   Run each after ANALYZE. Copy the plan into the Markdown result table.
   ================================================================ */

ANALYZE link_click_events;
ANALYZE link_unique_visitors;
ANALYZE link_daily_metrics;
ANALYZE short_links;

-- 5.1 Overview count: link + range + human
EXPLAIN (ANALYZE, BUFFERS, VERBOSE)
SELECT COUNT(*)
FROM link_click_events
WHERE short_link_id = '00000000-0000-4000-8000-000000000011'
  AND clicked_at >= NOW() - INTERVAL '30 days'
  AND clicked_at <= NOW()
  AND is_human = TRUE;

-- 5.2 Range-wide DISTINCT visitor_hash
EXPLAIN (ANALYZE, BUFFERS, VERBOSE)
SELECT COUNT(DISTINCT visitor_hash)
FROM link_click_events
WHERE short_link_id = '00000000-0000-4000-8000-000000000011'
  AND clicked_at >= NOW() - INTERVAL '30 days'
  AND clicked_at <= NOW()
  AND is_human = TRUE;

-- 5.3 Hour time-series
EXPLAIN (ANALYZE, BUFFERS, VERBOSE)
SELECT date_trunc('hour', clicked_at) AS bucket,
       COUNT(*), COUNT(DISTINCT visitor_hash)
FROM link_click_events
WHERE short_link_id = '00000000-0000-4000-8000-000000000011'
  AND clicked_at >= NOW() - INTERVAL '30 days'
  AND clicked_at <= NOW()
  AND is_human = TRUE
GROUP BY 1
ORDER BY 1;

-- 5.4 Channel dimension
EXPLAIN (ANALYZE, BUFFERS, VERBOSE)
SELECT channel, COUNT(*)
FROM link_click_events
WHERE short_link_id = '00000000-0000-4000-8000-000000000011'
  AND clicked_at >= NOW() - INTERVAL '30 days'
  AND clicked_at <= NOW()
  AND is_human = TRUE
GROUP BY channel
ORDER BY COUNT(*) DESC;

-- 5.5 UTM dimension
EXPLAIN (ANALYZE, BUFFERS, VERBOSE)
SELECT utm_source, utm_medium, utm_campaign, COUNT(*)
FROM link_click_events
WHERE short_link_id = '00000000-0000-4000-8000-000000000011'
  AND clicked_at >= NOW() - INTERVAL '30 days'
  AND clicked_at <= NOW()
  AND is_human = TRUE
GROUP BY utm_source, utm_medium, utm_campaign
ORDER BY COUNT(*) DESC;

-- 5.6 Geo dimension
EXPLAIN (ANALYZE, BUFFERS, VERBOSE)
SELECT country_code, COUNT(*)
FROM link_click_events
WHERE short_link_id = '00000000-0000-4000-8000-000000000011'
  AND clicked_at >= NOW() - INTERVAL '30 days'
  AND clicked_at <= NOW()
  AND is_human = TRUE
GROUP BY country_code
ORDER BY COUNT(*) DESC;

-- 5.7 Device dimension
EXPLAIN (ANALYZE, BUFFERS, VERBOSE)
SELECT device_type, operating_system, browser, COUNT(*)
FROM link_click_events
WHERE short_link_id = '00000000-0000-4000-8000-000000000011'
  AND clicked_at >= NOW() - INTERVAL '30 days'
  AND clicked_at <= NOW()
  AND is_human = TRUE
GROUP BY device_type, operating_system, browser
ORDER BY COUNT(*) DESC;

-- 5.8 Unique visitor lookup (per-link, visitor, UTC date)
EXPLAIN (ANALYZE, BUFFERS, VERBOSE)
SELECT 1
FROM link_unique_visitors
WHERE short_link_id = '00000000-0000-4000-8000-000000000011'
  AND visitor_hash = repeat('a', 64)
  AND seen_date = CURRENT_DATE;

-- 5.9 Daily metric lookup/upsert target
EXPLAIN (ANALYZE, BUFFERS, VERBOSE)
SELECT *
FROM link_daily_metrics
WHERE short_link_id = '00000000-0000-4000-8000-000000000011'
  AND date = CURRENT_DATE;


/* ================================================================
   6. Optional index candidates
   DO NOT run in production before reviewing write cost and actual plans.
   Create only the indexes that EXPLAIN proves necessary at target scale.
   ================================================================ */

-- Candidate A: composite human/range index
-- CREATE INDEX CONCURRENTLY IF NOT EXISTS idx_click_link_human_time_range
-- ON link_click_events (short_link_id, is_human, clicked_at);

-- Candidate B: channel/range index
-- CREATE INDEX CONCURRENTLY IF NOT EXISTS idx_click_link_channel_time
-- ON link_click_events (short_link_id, channel, clicked_at);

-- Candidate C: UTM/range index
-- CREATE INDEX CONCURRENTLY IF NOT EXISTS idx_click_link_utm_time
-- ON link_click_events (short_link_id, utm_source, utm_medium, utm_campaign, clicked_at);

-- Candidate D: geo/range index
-- CREATE INDEX CONCURRENTLY IF NOT EXISTS idx_click_link_geo_time
-- ON link_click_events (short_link_id, country_code, clicked_at);

-- Candidate E: device/range index
-- CREATE INDEX CONCURRENTLY IF NOT EXISTS idx_click_link_device_time
-- ON link_click_events (short_link_id, device_type, operating_system, browser, clicked_at);


/* ================================================================
   7. Cleanup test data
   ================================================================ */

-- Uncomment after recording final results.
-- BEGIN;
-- DELETE FROM link_click_events
-- WHERE short_link_id IN (SELECT id FROM short_links WHERE id = '00000000-0000-4000-8000-000000000011' OR code = 'scene-main');
-- DELETE FROM link_daily_metrics
-- WHERE short_link_id IN (SELECT id FROM short_links WHERE id = '00000000-0000-4000-8000-000000000011' OR code = 'scene-main');
-- DELETE FROM link_unique_visitors
-- WHERE short_link_id IN (SELECT id FROM short_links WHERE id = '00000000-0000-4000-8000-000000000011' OR code = 'scene-main');
-- DELETE FROM link_tags
-- WHERE short_link_id IN (SELECT id FROM short_links WHERE id = '00000000-0000-4000-8000-000000000011' OR code = 'scene-main');
-- DELETE FROM short_links
-- WHERE id = '00000000-0000-4000-8000-000000000011' OR code = 'scene-main';
-- DELETE FROM users WHERE id = '00000000-0000-4000-8000-000000000001';
-- COMMIT;
