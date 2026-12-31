-- Dedicated disposable database only. Fails on fixture collisions; never resets data.
-- Run with psql -v ON_ERROR_STOP=1 after application migrations.
BEGIN;

INSERT INTO users (id, created_at, updated_at, display_name, username, email, password, role)
VALUES ('90000000-0000-4000-8000-000000000000', now(), now(),
        'Performance fixture', 'analytics_perf_fixture',
        'analytics-perf-fixture@example.test', 'not-used', 'user');

INSERT INTO short_links (id, created_at, expires_at, user_id, code, original_url, label, is_custom)
SELECT ('90000000-0000-4000-8000-' || lpad(n::text, 12, '0'))::uuid,
       now(), now() + interval '365 days',
       '90000000-0000-4000-8000-000000000000'::uuid,
       'perf-' || lpad(n::text, 3, '0'), 'https://example.test/perf',
       'Performance fixture', true
FROM generate_series(1, 100) AS n;

COMMIT;
