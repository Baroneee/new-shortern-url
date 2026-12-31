-- Read-only snapshots for the current database. Some activity details require
-- pg_read_all_stats or equivalent privileges. Compare cumulative counters
-- between snapshots; query_age is not the duration of a lock wait.
SELECT now() AS observed_at, state, wait_event_type, wait_event, COUNT(*) AS sessions,
       MAX(clock_timestamp() - query_start) AS max_query_age
FROM pg_stat_activity
WHERE datname = current_database() AND pid <> pg_backend_pid()
GROUP BY state, wait_event_type, wait_event
ORDER BY sessions DESC;

SELECT now() AS observed_at, COUNT(*) AS blocked_sessions
FROM pg_stat_activity
WHERE datname = current_database() AND cardinality(pg_blocking_pids(pid)) > 0;

SELECT now() AS observed_at, datname, numbackends, xact_commit, xact_rollback,
       deadlocks, temp_files, temp_bytes, blks_read, blks_hit,
       pg_database_size(datname) AS database_bytes, stats_reset
FROM pg_stat_database
WHERE datname = current_database();
