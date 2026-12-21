# Customer Analytics Design for Short Links

## 1. Goals and Scope

The project currently manages accounts, JWT authentication, short links, and basic redirects. This document describes the required design for engagement metrics that let owners and administrators answer:

- How many times was a link redirected, and how many visits were from unique users?
- How much traffic came from humans, crawlers, or security scanners?
- How did traffic increase or decrease by hour, day, or week?
- Which channels generated traffic: social, email, search, websites, QR, or direct/dark social?
- Which UTM campaigns and custom tags generated traffic?
- Which countries, regions, and cities generated visits?
- Which device, operating system, browser, or in-app webview was used?
- How much time passed between short-link creation and the first click?

The scope includes:

- A public redirect when a visitor opens a short link.
- Capturing redirect metadata without delaying the redirect.
- Classifying clicks as human/bot and total/unique.
- Protected analytics APIs for owners and administrators.
- Aggregation jobs or summary tables so dashboards do not repeatedly scan raw events.
- Data retention, privacy controls, and traffic-volume considerations.

Out of scope for the initial implementation:

- Conversion or revenue attribution after redirect.
- Cross-device identity resolution.
- Identity resolution through visitor accounts.
- Advertising pixels or third-party cookies.
- High-accuracy browser fingerprinting.

## 2. Current Architecture Assessment

The project currently uses a practical layered architecture:

| Package                 | Current responsibility                                                                  | Planned analytics responsibility                                         |
| ----------------------- | --------------------------------------------------------------------------------------- | ------------------------------------------------------------------------ |
| cmd/api                 | Read environment variables, migrate the database, wire dependencies, and run the server | Wire analytics repository/service/handler and migrate analytics entities |
| internal/server         | Declare routes, JWT middleware, and identity context                                    | Add a public redirect route and protected analytics routes               |
| internal/app/handler    | Bind requests, call services, and map results to HTTP                                   | Capture redirect metadata and expose dashboard endpoints                 |
| internal/app/service    | Apply application use cases                                                             | Implement capture, deduplication, bot filtering, and analytics queries   |
| internal/app/repository | GORM adapters and database error mapping                                                | Implement event insertion and overview/timeseries/dimension queries      |
| internal/auth           | RSA JWT operations                                                                      | No change; analytics routes remain JWT-protected                         |
| model                   | Shared GORM entities                                                                    | Add event, aggregate, visitor, and tag entities                          |

The redirect is currently protected under `/v1/links/redirect/{code}` and passes through JWT middleware. This is unsuitable for a public short link: browser navigation using an anchor does not add a Bearer header automatically. The short-link redirect should become a public route, while analytics-management APIs should remain protected and role-aware.

## 3. Features to Implement

## 3.1 Total Clicks and Unique Clicks

### Product questions

Marketing needs to know:

- How many redirects happened overall?
- How many distinct visitors were reached?
- How many repeated visits occurred during a day, week, or selected period?

### Required work

- Insert one event after confirming that the short link exists and is not expired.
- Store the event timestamp and its source short link.
- Generate a hashed visitor identifier and never store a raw IP.
- Generate the visitor hash from normalized IP, User-Agent, and an application secret.
- Mark an event as unique according to the selected policy: 24-hour, daily, or lifetime uniqueness.
- Use lifetime uniqueness as the default for a selected query range: count distinct visitor hashes that visited the link during that range.
- Maintain daily aggregate records for fast dashboard queries.

### Why capture at redirect time

A redirect is the precise moment that contains the code, timestamp, IP, User-Agent, referrer, and destination context. HTTP/CDN logs added later are more complex to correlate and may lose proxy metadata or accurate expiration information.

### Runtime flow

```mermaid
sequenceDiagram
    actor Visitor
    participant Route as Public Redirect Route
    participant Handler as Link Handler
    participant Service as Link Service
    participant Analytics as Analytics Service
    participant Repository as GORM Repository
    participant DB as PostgreSQL

    Visitor->>Route: GET /r/{code}
    Route->>Handler: Pass code and request headers
    Handler->>Service: Redirect(code)
    Service->>Repository: GetByCode(code)
    Repository->>DB: SELECT short link by code
    DB-->>Repository: ShortLink or record not found
    alt Link is missing
        Repository-->>Handler: Not found
        Handler-->>Visitor: 404
    else Link is expired
        Handler-->>Visitor: 404
    else Link is valid
        Handler->>Analytics: Capture metadata asynchronously
        Handler-->>Visitor: 302 Location: original_url
        Analytics->>Analytics: Normalize IP and User-Agent
        Analytics->>Analytics: Generate HMAC visitor hash
        Analytics->>Analytics: Mark uniqueness according to policy
        Analytics->>Repository: RecordClick(event)
        Repository->>DB: INSERT click event
        Analytics->>Repository: Update aggregate
        Repository->>DB: UPSERT daily metric
    end
```

## 3.2 Human versus Bot Traffic

### Product questions

Customers need preview crawlers, search indexers, uptime monitors, and security scanners excluded from real engagement metrics.

### Required work

- Create a bot classification catalog based on User-Agent.
- Detect preview crawlers such as Slackbot, WhatsApp, FacebookExternalHit, Twitterbot, and LinkedInBot.
- Detect search indexers such as Googlebot, Bingbot, and Baiduspider.
- Detect monitors and scanners such as Pingdom, uptime monitors, Semrush, Ahrefs, generic scanners, or headless browser signatures.
- Store a bot_category for audit and troubleshooting.
- Use humanOnly=true as the dashboard default.
- Keep bot events in the raw table so the system can compare raw totals and revise classification rules later.

### Classification limitations

Human versus bot detection is probabilistic. User-Agent values can be omitted or spoofed. Bot classification is not suitable as the sole basis for fraud prevention or financial decisions.

### Runtime flow

```mermaid
sequenceDiagram
    participant Capture as Redirect Capture
    participant UA as Bot and UA Parser
    participant Rules as Bot Rule Catalog
    participant Event as Link Click Event

    Capture->>UA: Parse User-Agent
    UA-->>Capture: Browser category or unknown
    Capture->>Rules: Check crawler and scanner signatures
    Rules-->>Capture: Bot category or human
    Capture->>Event: Store is_human and bot_category
```

## 3.3 Time-Series and Velocity

### Product questions

Customers need to know:

- Which hour, day, or week generated a traffic burst?
- How many clicks occurred in each bucket?
- How long after link creation did the first click arrive?
- Did traffic accelerate or decay after publication?

### Required work

- Normalize reporting periods to the selected analytics timezone.
- Support hour, day, and week intervals.
- Calculate time-to-first-click as the first human event timestamp minus ShortLink.CreatedAt.
- Calculate the peak bucket, which is the bucket containing the most human clicks.
- Calculate peak decay as the decrease from the peak bucket to later buckets or as an average over the selected range.
- Use human clicks for default velocity calculations, but allow bot-inclusive views.
- Calculate unique visitors consistently within buckets and across the full range.

### Aggregation rules

Total, human, and bot counts can be added across buckets.

Lifetime or range-wide unique values must use DISTINCT visitor_hash over the complete range. They must not be summed from daily unique counts.

Daily uniqueness can be calculated using the visitor/date composite table.

### Runtime flow

```mermaid
sequenceDiagram
    actor Owner as Owner or Administrator
    participant API as Analytics API
    participant Service as Analytics Service
    participant Aggregate as Daily or Hourly Metrics
    participant Event as Raw Event Table

    Owner->>API: GET timeseries with from, to, interval
    API->>Service: Validate range and interval
    alt Aggregate contains sufficient data
        Service->>Aggregate: SELECT bucket totals
    else Raw event detail is required
        Service->>Event: Query events in selected range
    end
    Aggregate-->>Service: Totals per bucket
    Event-->>Service: Raw events used for calculation
    Service->>Service: Calculate human, bot, unique and decay values
    Service-->>API: Time-series response
    API-->>Owner: Bucket list
```

## 3.4 Referrer and Channel Attribution

### Product questions

Where was the link shared, and which channel generated each visit?

### Required work

- Read the Referer header.
- Normalize scheme and host while removing credentials and sensitive query parameters.
- Map hosts to channel categories.
- Store a fixed channel enum.
- Store the referrer host for domain-level reporting.
- Do not store the complete referrer when it contains sensitive query data.
- Use direct/dark_social when no referrer is present.
- Do not claim definitively that a missing referrer came from QR or a messaging app; the current evidence only supports direct/dark social.

### Proposed channels

- direct
- dark_social
- social
- email
- search
- website
- qr
- messaging

### Mapping rules

- Missing Referer: direct/dark_social.
- Facebook, Instagram, X, LinkedIn, TikTok, or a similar social host: social.
- Gmail, Outlook, or mail subdomains: email.
- Google, Bing, DuckDuckGo, or a search engine: search.
- Ordinary websites: website.
- QR scans usually have no Referer, so exact QR attribution requires campaign parameters or a dedicated QR link.
- Messenger, WhatsApp, and similar applications often omit or reduce referer data, so direct/dark_social or messaging is safer than assuming a website.

### Runtime flow

```mermaid
sequenceDiagram
    participant Capture as Redirect Capture
    participant Header as HTTP Headers
    participant Parser as Referrer Parser
    participant Event as Click Event

    Capture->>Header: Read Referer
    alt Referer exists
        Header-->>Capture: Raw Referer
        Capture->>Parser: Parse scheme and host
        Parser->>Parser: Remove sensitive query data
        Parser->>Parser: Map host to channel
    else Referer is missing
        Capture->>Parser: Mark direct/dark_social
    end
    Parser-->>Event: Referrer host and channel
```

## 3.5 UTM and Custom Tags

### Product questions

Which source, medium, and campaign generated traffic, and which labels did the owner apply to the link?

### Required work

- Parse UTM values from the original destination URL.
- Store utm_source, utm_medium, utm_campaign, utm_term, and utm_content.
- Display missing UTM values as unknown/no_utm instead of arbitrary empty strings.
- Let owners attach custom key/value tags to short links.
- Keep tags separate from click events so a key/value pair is not duplicated for every click.
- Join events with short-link tags or read tag snapshots during analytics queries.
- Keep custom tags on the short link so later updates do not rewrite historical event data.

### Design rationale

UTM parameters describe campaign metadata on the destination URL. Custom tags describe owner-managed short-link metadata. They should not be merged into one unindexed JSON column.

### Runtime flow

```mermaid
sequenceDiagram
    actor Owner as Owner or Administrator
    participant Create as Link Create or Update
    participant Link as ShortLink
    participant Redirect as Redirect Capture
    participant Destination as Destination URL
    participant Event as Click Event

    Owner->>Create: Create a short link and custom tags
    Create->>Link: Store link metadata
    Create->>Link: Store key-value tags
    Redirect->>Destination: Read UTM query parameters
    Destination-->>Redirect: Source, medium, campaign, term, content
    Redirect->>Event: Store UTM fields
    Redirect->>Link: Resolve custom tags for reporting
```

## 3.6 Geographic Distribution

### Product questions

Which countries, regions, and cities generated visits without storing raw IP addresses?

### Required work

- Read the real client IP through a trusted proxy or CDN header.
- Never trust X-Forwarded-For without a proxy allowlist and forwarding policy.
- Resolve the IP using a local GeoIP database.
- Store only country_code, region, and city.
- Avoid latitude and longitude unless a documented use case requires higher geo precision.
- Never store raw IP in the click event or application analytics log.
- Renew and update the GeoIP database according to its license and retention needs.
- Store null or unknown when resolution fails rather than guessing a location.

### Runtime flow

```mermaid
sequenceDiagram
    participant Proxy as CDN or Reverse Proxy
    participant Capture as Redirect Capture
    participant IP as IP Resolver
    participant Geo as GeoIP Database
    participant Event as Click Event

    Proxy-->>Capture: Valid forwarded or real IP
    Capture->>IP: Extract the real IP according to trust policy
    IP->>Geo: Lookup IP
    alt Resolution fails
        Geo-->>IP: No data
        IP-->>Capture: Country, region, city = null
    else Resolution succeeds
        Geo-->>IP: Country, region, city
        IP-->>Capture: Geo metadata
    end
    Capture->>Event: Store coarse geo fields
```

## 3.7 Device, Operating System, and Browser

### Product questions

Are visits mainly mobile or desktop, which platforms are used, and are they inside an in-app browser?

### Required work

- Parse User-Agent using a reviewed library or module.
- Store device type: mobile, desktop, tablet, or unknown.
- Store operating system: iOS, Android, Windows, macOS, Linux, or unknown.
- Store OS major/minor version when reliable.
- Store browser and browser version.
- Detect in-app browsers using signatures from Instagram, Facebook, TikTok, LINE, WhatsApp, or other applications.
- Avoid storing the complete User-Agent if raw data is unnecessary for the privacy policy.
- Store unknown rather than inventing a value when parsing fails.

### Runtime flow

```mermaid
sequenceDiagram
    participant Capture as Redirect Capture
    participant UA as UA Parser
    participant App as In-App Browser Detector
    participant Event as Click Event

    Capture->>UA: Parse User-Agent
    UA-->>Capture: Device, OS, browser, versions
    Capture->>App: Detect in-app signature
    App-->>Capture: is_in_app_browser
    Capture->>Event: Store device metadata
```

## 4. Routes and APIs to Add or Change

## 4.1 Public Redirect Routes

The existing protected redirect route should be replaced or supplemented with a public route.

Goals:

- Allow short links to be shared as normal URLs.
- Do not require JWT authentication for opening a link.
- Do not return owner or analytics data in the redirect response.
- Check existence and expiration before redirecting.
- Capture analytics asynchronously or through a queue, so analytics does not block redirect success.

Proposed routes:

- Short public route: `/r/{code}`.
- The existing `/v1/links/redirect/{code}` route may remain public temporarily as a compatibility route.
- Avoid permanently exposing `/v1/links/redirect/{code}` as the public link format if the API wants to separate public redirects from management resources.

Gin route declaration must place fixed routes before any wildcard/catch-all route, preserving `/health`, `/swagger`, and `/v1`.

## 4.2 Protected Analytics Routes

Every analytics route must pass requireAuth and enforce link ownership or administrator scope.

Required endpoints:

- Link overview.
- Link time-series.
- Channel breakdown.
- UTM breakdown.
- Geographic breakdown.
- Device, OS, and browser breakdown.
- Paginated event list when raw detail is required.
- Custom tag management.

Shared query parameters:

- from and to for the reporting range.
- humanOnly to include or exclude bot traffic.
- interval for time-series.
- page and pageSize for event/list endpoints.

A normal owner may view only its own link. An administrator may view links from every owner according to the existing role policy.

## 4.3 Tag Management Routes

Protected routes are required to:

- List tags on a link.
- Add or update tags.
- Delete tags.

Custom tag changes must not change the destination or creation time of a short link.

## 5. Entities to Design

## 5.1 LinkClickEvent

This table stores one record for every successful redirect.

### Purpose

- Serve as the append-only raw event source.
- Rebuild aggregate metrics.
- Support detailed queries within the retention window.
- Store timestamp, visitor hash, and classification dimensions.

### Fields

| Field                  | Purpose                                                                                   |
| ---------------------- | ----------------------------------------------------------------------------------------- |
| ID                     | Uniquely identify an append-only event for audit and pagination                           |
| ShortLinkID            | Associate the event with exactly one short link                                           |
| ClickedAt              | Record redirect time for hourly/daily/weekly reports, decay, and time-to-first-click      |
| VisitorHash            | Count unique visitors without storing a raw IP                                            |
| IsUnique               | Cache uniqueness according to a stable uniqueness policy                                  |
| IsHuman                | Exclude bot traffic from default engagement metrics                                       |
| BotCategory            | Explain why an event was classified as Slack, search indexer, scanner, or preview crawler |
| Referrer               | Store sanitized referrer information when retention permits it                            |
| ReferrerHost           | Support domain breakdown without parsing the complete URL in every query                  |
| Channel                | Group traffic into social, email, search, direct/dark_social, website, messaging, or QR   |
| UTMSource              | Report campaign source                                                                    |
| UTMMedium              | Report medium such as cpc, email, or social                                               |
| UTMCampaign            | Report a campaign name                                                                    |
| UTMTerm                | Report a keyword or term when the destination contains it                                 |
| UTMContent             | Distinguish creative or content variants                                                  |
| CountryCode            | Aggregate at country level                                                                |
| Region                 | Aggregate at state/province/region level                                                  |
| City                   | Aggregate at city level                                                                   |
| DeviceType             | Group traffic into mobile, desktop, tablet, or unknown                                    |
| OperatingSystem        | Compare iOS, Android, Windows, macOS, Linux, and unknown                                  |
| OperatingSystemVersion | Store OS version when useful and reliable                                                 |
| Browser                | Compare browsers or in-app webviews                                                       |
| BrowserVersion         | Store browser version when useful and reliable                                            |
| IsInAppBrowser         | Identify Instagram, Facebook, TikTok, LINE, or similar in-app traffic                     |
| CreatedAt              | Audit when the event was stored; it does not replace ClickedAt                            |

Relationships:

- One ShortLink has many LinkClickEvents.
- Every event must belong to one short link.
- Raw IP is never stored.

### Data rules

- Insert a raw event only after a valid, unexpired redirect.
- Event insertion may be asynchronous; successful redirect must not depend on analytics database availability.
- Use a queue or retry mechanism when the analytics pipeline fails.
- Apply a retention window, for example 30-90 days, before deleting or anonymizing raw events.
- Keep aggregates longer than raw events.

## 5.2 LinkDailyMetric

A summary table containing one row per short link and reporting day.

### Purpose

- Avoid scanning millions of raw events for dashboards.
- Support fast overview calculations for 30-, 90-, or 365-day ranges.
- Provide the base for daily charts.

### Fields

| Field          | Purpose                                                              |
| -------------- | -------------------------------------------------------------------- |
| ShortLinkID    | Associate the metric with a link                                     |
| Date           | Group clicks into an analytics-day bucket                            |
| TotalClicks    | Store all redirects during the day                                   |
| HumanClicks    | Store redirects classified as human                                  |
| BotClicks      | Store redirects classified as bot                                    |
| UniqueClicks   | Store uniqueness according to the selected daily or aggregate policy |
| FirstClickedAt | Support time-to-first-click and first-activity reporting             |
| UpdatedAt      | Support reconciliation, retry, and UPSERT operations                 |

The primary identity is the pair ShortLinkID and Date, ensuring one summary row per day.

Uniqueness must follow a clear policy:

- Daily unique: the same visitor hash is counted once within a day.
- Lifetime unique: do not add the unique counts from separate days; use the visitor table or DISTINCT visitor_hash.

## 5.3 LinkUniqueVisitor

This table supports visitor deduplication.

### Purpose

- Detect repeated visits.
- Avoid DISTINCT scans over the full event table for every query.
- Support daily or lifetime uniqueness.

### Fields

| Field       | Purpose                                                    |
| ----------- | ---------------------------------------------------------- |
| ShortLinkID | Associate the visitor with a specific link                 |
| VisitorHash | Store a pseudonymous HMAC identifier instead of raw IP     |
| SeenDate    | Support daily uniqueness                                   |
| FirstSeenAt | Record the visitor's first visit                           |
| LastSeenAt  | Record the latest visit for retention or revisit reporting |

The primary identity may be ShortLinkID, VisitorHash, and SeenDate.

Two approaches are possible:

- Lifetime uniqueness: use ShortLinkID and VisitorHash.
- Daily uniqueness: include SeenDate in the primary identity.

Never store raw IP or browser-fingerprint source data here.

## 5.4 LinkTag

This table manages custom owner-defined tags.

### Purpose

- Keep metadata outside raw click events.
- Support filtering by team, customer, campaign, placement, or use case.
- Avoid adding a database column whenever a new tag key is introduced.

### Fields

| Field       | Purpose                                                            |
| ----------- | ------------------------------------------------------------------ |
| ID          | Identify a tag record                                              |
| ShortLinkID | Associate the tag with a link                                      |
| Key         | Store the tag name, such as team, campaign, customer, or placement |
| Value       | Store the tag value                                                |
| CreatedAt   | Audit tag creation                                                 |

The uniqueness constraint should cover ShortLinkID, Key, and Value so duplicate tags cannot be stored.

## 6. Indexes to Design

Indexes should improve reads while considering write cost, disk cost, and cache pressure.

### 6.1 ShortLinkID and ClickedAt

Purpose:

- Query a link's events in a date range.
- Calculate hourly, daily, and weekly buckets.
- Calculate first click and peak decay.

Reason:

- Analytics queries begin with short_link_id and then restrict clicked_at.
- The database should not scan events for every link before selecting the target.

### 6.2 ShortLinkID, IsHuman, and ClickedAt

Purpose:

- Speed the default human-only dashboard.
- Filter bot traffic without scanning every raw event.

Reason:

- Link traffic can be large, and human/bot filtering materially reduces the rows that need to be aggregated.

### 6.3 ShortLinkID and VisitorHash

Purpose:

- Find visitors previously seen for a link.
- Calculate lifetime or range uniqueness.

Reason:

- Unique reporting uses DISTINCT visitor_hash for a link and time range.
- VisitorHash provides pseudonymous deduplication without storing an IP.

### 6.4 Unique index for ShortLinkID, VisitorHash, and SeenDate

Purpose:

- Ensure one visitor is marked once within a day.
- Support efficient UPSERT operations.

Reason:

- A database constraint remains correct even when multiple workers insert the same visitor concurrently.

### 6.5 ShortLinkID, Channel, and ClickedAt

Purpose:

- Calculate channel breakdowns in a selected range.
- Compare social, email, direct, and search traffic.

Reason:

- Channel is a frequent dimension filter, and time range is another mandatory constraint.

### 6.6 ShortLinkID, CountryCode, and ClickedAt

Purpose:

- Calculate country-level geographic distribution.
- Support later region and city drill-down.

Reason:

- It prevents raw-event scans when only the country dimension is requested.

### 6.7 ShortLinkID, DeviceType, OperatingSystem, and ClickedAt

Purpose:

- Filter mobile, desktop, or tablet traffic.
- Break down operating systems and browsers.

Reason:

- Device dimensions are frequently queried while always being scoped by short link and time.

### 6.8 ShortLinkID, UTMSource, UTMMedium, and UTMCampaign

Purpose:

- Build source, medium, and campaign breakdowns.
- Compare campaign performance.

Reason:

- UTM dimensions are common query groups and should not require repeated parsing or full-table scans.

### 6.9 Primary key for ShortLinkID and Date on the aggregate table

Purpose:

- Read overview and time-series data for a link and date quickly.
- Support UPSERT operations for daily metrics.

Reason:

- This is the natural unique identity for one daily aggregate row.

### 6.10 ShortLinkID, Key, and Value on LinkTag

Purpose:

- List tags for a link.
- Generate custom-tag breakdowns.
- Prevent duplicate key/value tags.

Reason:

- Tag operations begin with a short link.
- The unique constraint protects metadata consistency.
