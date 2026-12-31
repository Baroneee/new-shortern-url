# Customer Analytics Wiki: Short-Link API

## 1. Purpose and capabilities

Customer Analytics records metadata about successful short-link redirects and
provides protected APIs for exploring the recorded traffic. It helps a link owner
or an administrator understand:

| Capability    | Current behavior                                                                             | Important limitation                                                                  |
| ------------- | -------------------------------------------------------------------------------------------- | ------------------------------------------------------------------------------------- |
| Click capture | Records a raw event, daily visitor and daily metric in one transaction.                      | Best-effort asynchronous capture; a 302 does not guarantee a recorded event.          |
| Overview      | Total, human, bot, distinct visitor hashes and first-click timing.                           | Unique is an estimate, scoped to the link and selected filter.                        |
| Time-series   | UTC hour, day or week counts, including empty buckets.                                       | The read queries raw events, not the daily metric table.                              |
| Attribution   | Channel and UTM breakdowns based on metadata stored at capture.                              | UA/referrer/UTM rules are heuristic; no QR-specific detection.                        |
| Geography     | Country breakdown endpoint; absent country is `Unknown`.                                     | GeoIP enrichment is not implemented; `geoAvailable` is `false`.                       |
| Device        | Device, OS and browser breakdown; raw events also contain selected versions and in-app flag. | User-Agent parsing is heuristic and incomplete.                                       |
| Event list    | Filtered, paginated raw-event details.                                                       | Sensitive fields are hidden from JSON, but remaining metadata can still be sensitive. |
| Tags          | Link tag CRUD and click counts grouped by current tag.                                       | Tag history is not captured; one click can count in several groups.                   |

Out of scope in the current implementation: conversion/revenue tracking,
cross-device identity resolution, durable ingestion queues, automatic analytics
retention jobs, GeoIP enrichment, and pre-aggregated dashboard reads.

### 1.1 Architecture and responsibilities

| Layer                                                                                                                                       | Responsibility                                                      | Why                                                                                     |
| ------------------------------------------------------------------------------------------------------------------------------------------- | ------------------------------------------------------------------- | --------------------------------------------------------------------------------------- |
| [`cmd/api`](../cmd/api/main.go)                                                                                                             | Migrate models, wire dependencies and configure proxy trust.        | Keeps construction in one composition root.                                             |
| [`server`](../internal/server/server.go)                                                                                                    | Public redirect, protected analytics/tag routes, JWT middleware.    | Separates routing and authentication from query logic.                                  |
| [`link handler`](../internal/app/handler/link_handler.go)                                                                                   | Resolve redirect, classify metadata and launch best-effort capture. | Captures request context at redirect without waiting for analytics DB writes.           |
| [`analytics handler`](../internal/app/handler/analytics_handler.go)                                                                         | Parse and validate analytics filters, pagination and HTTP errors.   | Keeps HTTP rules at the boundary.                                                       |
| [`analytics service`](../internal/app/service/analytics_service.go)                                                                         | Dispatch queries and normalize/fill time buckets.                   | Centralizes the time-series rules independently of HTTP.                                |
| [`analytics repository`](../internal/app/repository/analytics_repository.go) and [details](../internal/app/repository/analytics_details.go) | Transactional capture, authorization scope and database queries.    | Keeps persistence and database concurrency rules together.                              |
| [`model`](../internal/app/model/model.go)                                                                                                   | GORM entities for links, events, visitors, metrics and tags.        | One shared schema representation; these are not persistence-independent domain objects. |

## 2. Overall flow

```mermaid
flowchart LR
    Visitor[Visitor] --> Redirect[Public redirect handler]
    Redirect --> Lookup[Look up link and check expiry]
    Lookup -->|valid| Decision{Recorder configured?}
    Decision -->|yes| Capture[Build event from request metadata]
    Decision -->|no| Response[Return 302 to destination]
    Capture --> Response
    Capture -->|slot available| Worker[Background capture with timeout]
    Worker --> DB[(PostgreSQL)]
    Dashboard[Owner or admin] --> Auth[JWT and identity]
    Auth --> API[Protected analytics APIs]
    API --> DB
    DB --> API
    API --> Dashboard
```

1. `GET /r/:code` and `GET /v1/links/redirect/:code` are public. The handler
   waits for link lookup and expiry checking, then, if a recorder is
   configured, builds event metadata synchronously. Missing or expired links
   return 404 without a click event.
2. With a recorder configured and a free capture slot, the handler starts a
   goroutine for the analytics transaction and sends `302` without waiting for
   it. Each handler instance has 256 slots and each capture has a 10-second
   timeout. If slots are full or the write fails, the code logs the drop/error;
   it has no retry or durable queue. Process termination can lose in-flight work.
3. Protected reads validate the token and current role, validate filters, then
   scope data to the owner or admin. The breakdown by tags scopes all links to
   the owner for a user, or to all links for an admin.
4. Analytics queries currently read raw `link_click_events`, even though the
   ingestion transaction also maintains `link_daily_metrics`.

The goroutine removes the analytics database write from the redirect's critical
path; it does **not** remove link lookup or metadata processing from it.
See [`Redirect`](../internal/app/handler/link_handler.go#L426) and
[`RecordRedirect`](../internal/app/repository/analytics_repository.go#L172).

## 3. Database model and indexes

### 3.1 Entities and design rationale

```mermaid
erDiagram
    users ||--o{ short_links : owns
    short_links ||--o{ link_click_events : has
    short_links ||--o{ link_unique_visitors : has
    short_links ||--o{ link_daily_metrics : has
    short_links ||--o{ link_tags : has

    short_links {
        uuid id PK
        uuid user_id
        varchar code UK
        text original_url
        timestamptz created_at
        timestamptz expires_at
    }
    link_click_events {
        uuid id PK
        uuid short_link_id
        timestamptz clicked_at
        char visitor_hash
        boolean is_unique
        boolean is_human
        varchar bot_category
        text referrer
        varchar referrer_host
        varchar channel
        varchar utm_source
        varchar utm_medium
        varchar utm_campaign
        varchar utm_term
        varchar utm_content
        char country_code
        varchar region
        varchar city
        varchar device_type
        varchar operating_system
        varchar operating_system_version
        varchar browser
        varchar browser_version
        boolean is_in_app_browser
        timestamptz created_at
    }
    link_unique_visitors {
        uuid short_link_id PK
        char visitor_hash PK
        date seen_date PK
        timestamptz first_seen_at
        timestamptz last_seen_at
    }
    link_daily_metrics {
        uuid short_link_id PK
        date date PK
        bigint total_clicks
        bigint human_clicks
        bigint bot_clicks
        bigint unique_clicks
        timestamptz first_clicked_at
        timestamptz updated_at
    }
    link_tags {
        uuid id PK
        uuid short_link_id
        varchar key
        varchar value
        timestamptz created_at
    }
```

The diagram shows **logical relationships**, not a claim that foreign-key
constraints or cascade deletion exist for the analytics tables. The current
analytics models contain link ID fields but no GORM association that declares
those foreign keys. Inspect the actual database schema before relying on
constraints, indexes or deletion behavior; `AutoMigrate` and existing database
history can differ. `short_links` is abbreviated to fields relevant here.

| Entity                                                    | Purpose and rationale                                                                                                                                                                                                                                  |
| --------------------------------------------------------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------ |
| [`ShortLink`](../internal/app/model/model.go#L33)         | Stable link ID joins analytics to an owner, code, destination, creation time and expiry. Code can change without rewriting analytics rows.                                                                                                             |
| [`LinkClickEvent`](../internal/app/model/model.go#L50)    | One row per successfully recorded redirect: timestamp, visitor estimate and contextual dimensions allow filtered analytics and event drill-down. Raw IP and User-Agent are not stored as fields; hash and sanitized referrer are not returned in JSON. |
| [`LinkUniqueVisitor`](../internal/app/model/model.go#L89) | Composite key `(short_link_id, visitor_hash, seen_date)` lets concurrent inserts deduplicate per link and UTC day. First/last timestamps are updated with min/max.                                                                                     |
| [`LinkDailyMetric`](../internal/app/model/model.go#L78)   | One row per link and UTC date holds total/human/bot/daily-unique counts and earliest click. It is maintained on write, but is not currently used by dashboard read endpoints.                                                                          |
| [`LinkTag`](../internal/app/model/model.go#L97)           | Associates a current key/value with a link for link search and analytics grouping. Unique `(short_link_id, key, value)` prevents duplicate pairs on one link.                                                                                          |

At capture, `visitor_hash` is HMAC-SHA256 of IP, User-Agent and link ID using
`VISITOR_HASH_SECRET`; configure a stable secret rather than relying on the
development fallback. It estimates a visitor, not a person: shared IP/UA can
merge people, while changes to IP, UA or secret can split them. Gin's
`ClientIP()` honors forwarded headers only from configured trusted proxies;
the default trusts none. Referrer query, fragment and userinfo are removed
before storage, but the remaining path may still contain sensitive information.

### 3.2 Indexes defined by the current model

The following columns are derived from the exact GORM tags in
[`model.go`](../internal/app/model/model.go#L33), not inferred from index
names. Primary keys and unique indexes normally have backing indexes in
PostgreSQL. An index _may_ assist a query; actual use depends on data and the
planner. Confirm the deployed schema with DBeaver or `pg_indexes` and measure
with `EXPLAIN (ANALYZE, BUFFERS)`.

| Table                  | Model-defined key/index                                                                           | Purpose / trade-off                                                                                                                    |
| ---------------------- | ------------------------------------------------------------------------------------------------- | -------------------------------------------------------------------------------------------------------------------------------------- |
| `short_links`          | PK `id`; unique `code`; indexes `user_id`, `expires_at`                                           | Exact code lookup for redirect and analytics authorization; owner scoping. Expiry index is not used by the current code lookup filter. |
| `link_click_events`    | PK `id`; `idx_click_link_time (short_link_id, clicked_at)`                                        | Link-scoped time range is the common raw-event filter.                                                                                 |
| `link_click_events`    | `idx_click_link_human_time (is_human, clicked_at)`                                                | May help human/time filtering. **Despite its name, this model does not add `short_link_id` to this index.**                            |
| `link_click_events`    | `idx_click_link_visitor (visitor_hash)`                                                           | May help hash-based operations; it is **not** `(short_link_id, visitor_hash)` in the current model.                                    |
| `link_click_events`    | `idx_click_link_channel (channel)`; `idx_click_link_country (country_code)`                       | Single-dimension indexes, not link/time composites despite their names. Grouping and filtering may still require scanning/sorting.     |
| `link_click_events`    | `idx_click_link_device (device_type, operating_system, browser)`                                  | Device dimension index; it does not include link ID or click time.                                                                     |
| `link_unique_visitors` | PK `(short_link_id, visitor_hash, seen_date)`; `idx_unique_visitor_link_seen` on the same columns | PK enforces daily deduplication; the additional index duplicates its column sequence and adds write/storage overhead.                  |
| `link_daily_metrics`   | PK `(short_link_id, date)`                                                                        | Enforces one daily row and supports the upsert conflict target. A hot link/day can contend on this row.                                |
| `link_tags`            | PK `id`; index `short_link_id`; unique `idx_link_tag (short_link_id, key, value)`                 | Link-local listing and duplicate prevention; the standalone link index overlaps the unique index's leading column.                     |

There is no model-defined UTM composite index. The names above are **not**
evidence that a composite includes a link ID or timestamp. Additional indexes
could help particular workloads but would increase write cost; measure before
proposing or applying them. Existing databases can retain indexes from earlier
schema versions, so the model is not a complete deployed-schema inventory.

## 4. Shared API rules

| Route                                          | Purpose                                 | Authorization                      |
| ---------------------------------------------- | --------------------------------------- | ---------------------------------- |
| `GET /r/:code`, `GET /v1/links/redirect/:code` | Redirect and trigger capture            | Public                             |
| `GET /v1/links/:code/analytics/overview`       | Counts and first click                  | Owner or admin                     |
| `GET /v1/links/:code/analytics/timeseries`     | Hour/day/week counts                    | Owner or admin                     |
| `GET /v1/links/:code/analytics/channels`       | Channel counts                          | Owner or admin                     |
| `GET /v1/links/:code/analytics/utm`            | UTM counts                              | Owner or admin                     |
| `GET /v1/links/:code/analytics/geo`            | Country counts and availability         | Owner or admin                     |
| `GET /v1/links/:code/analytics/devices`        | Device/OS/browser counts                | Owner or admin                     |
| `GET /v1/links/:code/analytics/events`         | Paginated events                        | Owner or admin                     |
| `GET /v1/analytics/tags`                       | Current-tag counts across visible links | Owner-scoped user or admin         |
| `GET/POST /v1/links/:code/tags`                | List/create tags                        | Owner or admin reads; owner writes |
| `PUT/DELETE /v1/links/:code/tags/:tagId`       | Replace/delete tag                      | Owner writes                       |

Analytics and tag routes are registered only when an analytics handler is
provided. Protected requests use JWT middleware; link-specific reads return
404 both for an unknown link and for a non-owner non-admin. Tag writes are
owner-only, including for admins. See [routes](../internal/server/server.go#L58)
and [authorization](../internal/app/repository/analytics_details.go#L12).

Common analytics filters ([parser](../internal/app/handler/analytics_handler.go#L43)):

| Parameter          | Meaning                                                                                                                                    |
| ------------------ | ------------------------------------------------------------------------------------------------------------------------------------------ |
| `from`, `to`       | RFC3339 timestamps; inclusive in DB. Missing `from` defaults to now minus 30 days, missing `to` to now, independently; `from > to` is 400. |
| `humanOnly`        | Defaults to `true`; accepts exactly `true` or `false`. With `true`, all counts describe the classified-human subset.                       |
| `interval`         | Time-series only: `hour`, `day`, `week`; default `day`. Invalid interval or more than 10,000 buckets gives 400.                            |
| `utmDimension`     | Empty or `source`, `medium`, `campaign`, `term`, `content`. The shared parser validates it even on other analytics routes.                 |
| `page`, `pageSize` | Event list only; default 1 and 20, maximum page size 100. Invalid values or offset overflow give 400.                                      |

Malformed filters return 400, unauthenticated requests 401, missing/inaccessible
links 404, and unexpected DB errors 500. A missing details dependency gives 503
for events and tag operations. Aggregate reads execute multiple queries without
a shared transaction snapshot, so concurrent writes can affect consistency
between counts or between count and page.

## 5. Functionality flows

### 5.1 Capture, classification and daily aggregation

```mermaid
sequenceDiagram
    actor V as Visitor
    participant H as Link handler
    participant L as Link repository
    participant W as Capture goroutine
    participant D as PostgreSQL
    V->>H: GET /r/{code}
    H->>L: Look up code
    L-->>H: Link or error
    alt Missing or expired
        H-->>V: 404; no event
    else Valid
        alt Recorder configured
            H->>H: Build timestamp, visitor hash and dimensions
          alt Slot available
            H->>W: Start with 10-second timeout
            W->>D: BEGIN
            W->>D: Insert daily visitor or update first/last
            W->>D: Insert event with daily is_unique
            W->>D: Upsert daily metric
            D-->>W: COMMIT or ROLLBACK
          else Slots full
            H->>H: Log drop
          end
        else Recorder not configured
            H->>H: Skip capture
        end
        H-->>V: 302 Location; do not wait for write
    end
```

[`captureClickEventWithIP`](../internal/app/handler/link_handler.go#L81) records
the timestamp, derives a hash, sanitizes referrer, parses UTM from the
**destination URL**, and derives human/bot, channel, device, OS, browser and
in-app flags. `RecordRedirect` inserts the visitor with `ON CONFLICT DO NOTHING`;
the winning insert sets `is_unique`. Existing visitor timestamps use
`LEAST`/`GREATEST`; the event and daily metric are written in the same
transaction. Under concurrency `is_unique` marks the event whose insert wins,
not necessarily the earliest timestamp. `updated_at` on a conflicting daily
metric is set to the event timestamp, which can move backwards if writes finish
out of order.

The bot classifier matches known UA fragments, then generic bot/crawler/spider;
unknown UAs are treated as human. This is a heuristic, not fraud detection.
With `humanOnly=true`, classified bots are excluded from query results but
remain in raw storage.

### 5.2 Overview and first-click timing

```mermaid
sequenceDiagram
    participant C as Owner / admin
    participant H as Analytics handler
    participant R as Analytics repository
    participant D as PostgreSQL
    C->>H: GET overview with filters
    H->>H: Validate time range and humanOnly
    H->>R: Overview(query, identity)
    R->>D: Resolve link and verify owner/admin
    R->>D: Count total, human, distinct hashes; find first in range
    R->>D: Find first all-time with same humanOnly
    R-->>H: Counts and first-click fields
    H-->>C: Overview JSON
```

[`Overview`](../internal/app/repository/analytics_repository.go#L48) sets
`botClicks = totalClicks - humanClicks`; with default human-only filtering,
bot count is zero for that filtered population. `uniqueClicks` is distinct
visitor hashes in the selected range. `firstClickedAt` and
`firstClickInRange` are the same in-range value; `timeToFirstSeconds` is
measured from link creation to that in-range event. `firstClickEver` and
`timeToFirstEverSeconds` ignore the date range but retain `humanOnly`; fields
are omitted if no applicable first click or a nonnegative duration is absent.

Daily unique counts cannot be summed to get range distinct: the same hash on
two dates is counted in both daily rows but only once in the range.

### 5.3 Time-series

```mermaid
sequenceDiagram
    participant C as Owner / admin
    participant S as Analytics service
    participant R as Analytics repository
    participant D as PostgreSQL
    C->>S: Validated query, interval
    S->>S: Normalize UTC bucket bounds; enforce limit
    S->>R: TimeSeries(query)
    R->>D: Group raw events by UTC bucket
    D-->>R: Total, human, bot, distinct hashes
    R-->>S: Existing buckets
    S->>S: Fill missing buckets with zeros
    S-->>C: data ordered by bucket
```

[`TimeSeries`](../internal/app/service/analytics_service.go#L82) defaults to
day; weeks start Monday in UTC. The first and last bucket can be partial.
Distinct hashes are computed within each bucket, not summed to obtain the
range total. More than 10,000 buckets is rejected.

### 5.4 Channel and UTM attribution

```mermaid
sequenceDiagram
    participant V as Visitor
    participant H as Redirect handler
    participant D as PostgreSQL
    participant C as Owner / admin
    V->>H: Redirect with Referer and User-Agent
    H->>H: Parse destination UTM and referrer host
    H->>H: Prefer recognized UTM medium; else classify host
    H->>D: Store channel and UTM fields in event
    C->>D: Protected channel or UTM query via API
    D-->>C: Counts by name
```

[`classifyAttribution`](../internal/app/handler/link_handler.go#L312) maps
recognized paid/email/social/organic UTM medium first; otherwise
[`classifyChannel`](../internal/app/handler/link_handler.go#L286) classifies
referrer host as direct/social/email/search/website. `direct` does not prove a
visitor typed the URL. Historic stored channels are not automatically
reclassified when rules change.

[`UTM`](../internal/app/repository/analytics_repository.go#L133) defaults to a
combined source/medium/campaign name. Specifying `utmDimension` groups by one
of five whitelisted fields, using `Unknown` for an empty value. Channel and UTM
responses contain counts, not unique visitors.

### 5.5 Geography

```mermaid
sequenceDiagram
    participant H as Redirect handler
    participant D as PostgreSQL
    participant C as Owner / admin
    H->>D: Store event with empty country, region and city
    C->>D: Protected geo query via API
    D-->>C: Country counts and geoAvailable false
```

There is currently no GeoIP lookup. The
[`Geo`](../internal/app/handler/analytics_handler.go#L202) endpoint groups
stored `country_code`, substituting `Unknown` for empty values, and returns
`geoAvailable: false`. Seeded or pre-existing rows may contain countries;
the endpoint does not expose a region/city breakdown.

### 5.6 Device, OS and browser

```mermaid
sequenceDiagram
    participant H as Redirect handler
    participant D as PostgreSQL
    participant C as Owner / admin
    H->>H: Parse User-Agent and in-app signatures
    H->>D: Store device, OS, browser and selected versions
    C->>D: Protected devices query via API
    D-->>C: Counts grouped by device / OS / browser
```

[`parseUserAgent`](../internal/app/handler/link_handler.go#L179) uses ordered
substring rules and a limited set of version patterns; unknown values are
possible. The devices endpoint groups by device type, OS and browser only;
versions and in-app flag remain available on individual events.

### 5.7 Event list

```mermaid
sequenceDiagram
    participant C as Owner / admin
    participant H as Analytics handler
    participant R as Details repository
    participant D as PostgreSQL
    C->>H: GET events with filters and pagination
    H->>H: Validate filters, page and pageSize
    H->>R: ListEvents(query, page, pageSize)
    R->>D: Check access; count and fetch matching events
    D-->>R: Page ordered by clicked_at DESC, id DESC
    R-->>H: data and pagination
    H-->>C: JSON with hash/referrer excluded
```

[`ListEvents`](../internal/app/repository/analytics_details.go#L26) queries raw
events with the same inclusive range and human filter as overview. The model
hides `visitorHash` and `referrer` from JSON, but other metadata is exposed.
Page counts and data are separate queries and can change under concurrent writes.

### 5.8 Tags and tag breakdown

```mermaid
sequenceDiagram
    participant C as Owner / admin
    participant H as Analytics handler
    participant R as Details repository
    participant D as PostgreSQL
    C->>H: List / create / replace / delete link tag
    H->>R: Validate fields or tag UUID
    R->>D: Check link and owner/admin rights
    R->>D: Read or modify current tag
    C->>H: GET /v1/analytics/tags with filters
    H->>R: TagBreakdown(query, identity)
    R->>D: Join visible links and current tags; left join filtered events
    D-->>C: Counts grouped by tag key/value
```

[`saveTag`](../internal/app/handler/analytics_handler.go#L348) trims nonempty
key/value; duplicate pair on the same link returns 409. Tag ID is a UUID.
[`TagBreakdown`](../internal/app/repository/analytics_details.go#L46) includes
zero-click current tags through a left join. A tag change affects the
interpretation of historical clicks because there is no tag-at-click snapshot.
One link with multiple tags contributes each of its clicks to each tag group.

## 6. Operational notes and verification

- Set `TRUSTED_PROXIES` only to proxies actually trusted to supply forwarding
  headers; otherwise IP-based visitor estimates can be wrong or spoofed.
- Set a stable `VISITOR_HASH_SECRET` securely. Hashes are pseudonymous, not
  anonymous; configure access, retention and deletion policies appropriate to
  the deployment. No automated analytics retention/deletion workflow is
  implemented here.
- Capture is best-effort and in-memory; monitor log drops/errors. A successful
  redirect or a database-only benchmark is not an end-to-end ingestion guarantee.
- PostgreSQL integration tests require a **disposable** database named
  `analytics_integration_*` via `ANALYTICS_TEST_DATABASE_URL`. See
  [integration tests](../internal/app/repository/analytics_integration_test.go),
  [handler tests](../internal/app/handler/analytics_handler_test.go),
  [service tests](../internal/app/service/analytics_service_test.go), and
  [performance scenarios](../cmd/seed/ANALYTICS_SCENARIOS.md). Run
  `go test ./...` for the regular suite; integration tests skip without the DSN.
