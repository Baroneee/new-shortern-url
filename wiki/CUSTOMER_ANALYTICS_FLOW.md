# Customer Analytics: Flow và thiết kế chi tiết

## 1. Mục đích và cách đọc tài liệu

Tài liệu này giải thích analytics theo **code đang chạy trong repository**, từ lúc nhận redirect đến lúc ghi database và trả kết quả API. Với mỗi bước có liên kết tới hàm, route, interface hoặc model thực hiện công việc đó. Chọn liên kết trong tài liệu để mở đúng file và dòng code tương ứng.

Tài liệu phân biệt hai khái niệm:

- **Đang hoạt động**: có route và đường gọi tới database.
- **Có thiết kế/schema nhưng chưa hoàn chỉnh**: đã có model hoặc endpoint nhưng chưa có bước thu thập dữ liệu cần thiết, hoặc chưa nối với API đọc.

Các link code dùng đường dẫn tương đối từ thư mục `wiki/`, ví dụ [`(*linkHandler).Redirect`](../internal/app/handler/link_handler.go#L346). Các số dòng trỏ đến vị trí symbol trong working tree hiện tại; nếu code được sửa, có thể cần cập nhật anchor.

## 2. Tổng quan phân lớp và thành phần

Analytics không phải một package đơn lẻ. Đường ghi dữ liệu hiện chạy qua Link Handler và Analytics Repository; đường đọc chạy qua Analytics Handler, Analytics Service và Analytics Repository.

| Thành phần | Vai trò trong analytics | Điểm vào / implementation |
|---|---|---|
| Composition root | Tạo DB, migrate model, khởi tạo và nối các dependency | [`main`](../cmd/api/main.go#L26) |
| HTTP router | Đăng ký public redirect và protected analytics endpoints | [`(*Server).routes`](../internal/server/server.go#L50) |
| Link Handler | Resolve redirect, xây event metadata rồi khởi chạy ghi event | [`(*linkHandler).Redirect`](../internal/app/handler/link_handler.go#L346) |
| Link Service/Repository | Tìm short-link theo code | [`(*linkService).Redirect`](../internal/app/service/link_service.go#L159), [`GetByCode`](../internal/app/repository/short_link_repository.go#L20) |
| Click recorder | Interface ghi một redirect event; repository analytics implement interface này | [`ClickRecorder`](../internal/app/service/link_service.go#L70), [`RecordRedirect`](../internal/app/repository/analytics_repository.go#L134) |
| Analytics Handler | Đọc query parameters, gọi service và chuyển kết quả thành HTTP JSON | [`analyticsHandler`](../internal/app/handler/analytics_handler.go#L17) |
| Analytics Service | Kiểm tra interval cho time-series, chuyển tiếp các use case đọc | [`analyticsService`](../internal/app/service/analytics_service.go#L57) |
| Analytics Repository | GORM query, quyền sở hữu link, transaction ghi event và metrics | [`analyticsRepository`](../internal/app/repository/analytics_repository.go#L15) |
| Models | Schema persistence cho click events, visitors, aggregate và custom tags | [`model.go`](../internal/app/model/model.go#L50) |

Dependency được nối trong [`main`](../cmd/api/main.go#L26): cùng một `analyticsRepository` được truyền làm `ClickRecorder` cho Link Handler và làm repository cho Analytics Service. Vì vậy, ghi redirect và đọc analytics dùng chung adapter PostgreSQL/GORM, nhưng đi qua các interface và handler khác nhau.

### Tách biệt với kiến trúc đề xuất

Tài liệu thiết kế [CUSTOMER_ANALYTICS_DESIGN.md](./CUSTOMER_ANALYTICS_DESIGN.md) mô tả một số mục tiêu chưa tương ứng hoàn toàn với code. Ví dụ: ghi qua queue/retry, overview đọc aggregate, GeoIP, custom-tag breakdown. Những điểm này được đánh dấu **chưa có** ở các mục liên quan bên dưới; không nên hiểu mô tả mục tiêu là behavior hiện tại.

## 3. Khởi tạo database và dependency injection

### 3.1 Mở database và tạo schema

Trong [`main`](../cmd/api/main.go#L26):

1. `env("DATABASE_URL", ...)` đọc cấu hình database; nếu không có thì dùng URL mặc định local. Hàm [`env`](../cmd/api/main.go#L74) chỉ trả environment value hoặc fallback.
2. `gorm.Open(postgres.Open(databaseURL), ...)` tạo GORM PostgreSQL connection. Nếu lỗi, chương trình dừng bằng `log.Fatalf`; API không chạy khi database chưa kết nối được.
3. `db.AutoMigrate(...)` đăng ký các entity với GORM. Analytics entities gồm [`LinkClickEvent`](../internal/app/model/model.go#L50), [`LinkDailyMetric`](../internal/app/model/model.go#L78), [`LinkUniqueVisitor`](../internal/app/model/model.go#L89) và [`LinkTag`](../internal/app/model/model.go#L97).
4. Nếu migrate lỗi, process dừng. Migrate ở startup thuận tiện cho môi trường nhỏ/local; production nhiều replicas nên cân nhắc migration/release step có kiểm soát như [PROJECT_WIKI.md](./PROJECT_WIKI.md#L28) mô tả.

`AutoMigrate` suy ra tên bảng, cột, primary key và index từ struct/tag. Các GORM tags được giải thích trong mục [database models](#5-database-models-từng-model-và-từng-trường).

### 3.2 Nối các lớp

Sau migrate, [`main`](../cmd/api/main.go#L45) lần lượt:

1. Tạo `analyticsRepository := repository.NewAnalyticsRepository(db)` — adapter analytics giữ GORM DB.
2. Tạo `analyticsService := service.NewAnalyticsService(analyticsRepository)` — service đọc analytics nhận repository interface.
3. Tạo `linkHandler := handler.NewLinkHandler(linkService, analyticsRepository)` — repository đồng thời implement [`service.ClickRecorder`](../internal/app/service/link_service.go#L70), để redirect có thể ghi event.
4. Tạo `analyticsHandler := handler.NewAnalyticsHandler(analyticsService)` — API analytics đọc qua service.
5. Đưa các handler vào [`server.New`](../internal/server/server.go#L29), nơi đăng ký routes.

Lý do tách: Handler xử lý HTTP, Service chứa policy/use case ứng dụng, Repository chứa GORM và SQL. Tuy nhiên, phần capture/enrichment hiện đang đặt trong Link Handler thay vì Analytics Service; đây là cấu trúc hiện tại, không phải trách nhiệm thuần của HTTP transport.

## 4. Redirect: từ request đến event đã ghi

### 4.1 Route và resolve short-link

1. [`(*Server).routes`](../internal/server/server.go#L50) đăng ký `GET /r/:code` và gọi [`(*linkHandler).Redirect`](../internal/app/handler/link_handler.go#L346). Route này không gắn `requireAuth`, vì người xem link không cần đăng nhập.
2. Router cũng đăng ký `GET /v1/links/redirect/:code` gọi cùng handler nhưng không gắn auth: [`server.go`](../internal/server/server.go#L63). Đây là alias hiện có; endpoint analytics bên dưới mới dùng auth.
3. `Redirect` lấy `code := c.Param("code")`. Code rỗng trả 400.
4. `h.links.Redirect(ctx, code)` gọi [`(*linkService).Redirect`](../internal/app/service/link_service.go#L159), hàm chuyển tiếp sang [`shortLinkRepository.GetByCode`](../internal/app/repository/short_link_repository.go#L20).
5. `GetByCode` chạy `WHERE code = ?` và `First(&link)`. Code là unique trên [`ShortLink`](../internal/app/model/model.go#L31), nên lookup là theo mã định danh duy nhất. Record không tồn tại được chuyển thành `ErrUrlDoesNotExist`.
6. `Redirect` map record-not-found thành HTTP 404; lỗi database khác thành 500.
7. Handler kiểm tra `ExpiresAt`. Nếu thời điểm hiện tại đã sau expiry thì trả 404. Không tạo analytics event cho link không tồn tại hoặc hết hạn.

### 4.2 Enrich event trước khi ghi

Nếu link hợp lệ, handler đặt `Cache-Control: no-store`; sau đó, nếu `clickRecorder != nil`, gọi [`captureClickEvent`](../internal/app/handler/link_handler.go#L61) một lần để tạo `*model.LinkClickEvent`.

[`captureClickEvent`](../internal/app/handler/link_handler.go#L61) đọc và tính các nhóm thông tin sau:

1. [`requestIP`](../internal/app/handler/link_handler.go#L100) lấy IP của peer kết nối trực tiếp từ `request.RemoteAddr`. Nó không đọc `X-Real-IP` hoặc `X-Forwarded-For`. Khi API chạy sau reverse proxy, giá trị này có thể là IP của proxy.
2. `request.UserAgent()` lấy User-Agent, rồi dùng cho bot classification, device parsing, in-app detection và visitor hash.
3. `request.Header.Get("Referer")` lấy Referer. Hostname được parse, chuyển thành lowercase; URL đầy đủ được làm sạch bởi [`sanitizedReferrer`](../internal/app/handler/link_handler.go#L218).
4. [`classifyBot`](../internal/app/handler/link_handler.go#L127) tạo `IsHuman` và `BotCategory`.
5. [`parseUserAgent`](../internal/app/handler/link_handler.go#L158) tạo `DeviceType`, `OperatingSystem`, OS version, browser và browser version. Hiện version trả về rỗng.
6. [`parseUTM`](../internal/app/handler/link_handler.go#L209) đọc UTM từ URL đích đã lưu trên link; không đọc UTM từ URL redirect request.
7. [`classifyChannel`](../internal/app/handler/link_handler.go#L229) tạo nhãn channel từ referrer host.
8. [`isInAppBrowser`](../internal/app/handler/link_handler.go#L199) tạo cờ `IsInAppBrowser`.
9. `ClickedAt` được đặt bằng `time.Now().UTC()`. `ShortLinkID` lấy từ link vừa resolve. `VisitorHash` được tạo bởi [`hashVisitor`](../internal/app/handler/link_handler.go#L107).
10. `CountryCode`, `Region`, `City` hiện được gán chuỗi rỗng; chưa có GeoIP enrichment.

Event là object trong bộ nhớ tại thời điểm này, chưa phải row trong PostgreSQL. Mapping từng field tới model/schema được giải thích tại [LinkClickEvent](#51-linkclickevent-raw-event).

### 4.3 Vì sao ghi database bằng goroutine

Trong [`(*linkHandler).Redirect`](../internal/app/handler/link_handler.go#L346), sau khi tạo event:

1. `go func() { ... }()` khởi chạy thao tác ghi trên goroutine riêng.
2. `context.WithoutCancel(c.Request.Context())` tạo context giữ values của request context nhưng không bị hủy khi request hoàn thành.
3. Goroutine gọi `h.clickRecorder.RecordRedirect(captureContext, event)`.
4. Handler không chờ goroutine hoàn tất; tiếp tục `c.Redirect(http.StatusFound, link.OriginalURL)`.

**Lý do chọn cách này trong code hiện tại:** giảm độ trễ của redirect vì response không đợi insert event, unique visitor và aggregate database. Redirect thành công không phụ thuộc trực tiếp vào DB analytics đang nhanh/chậm.

**Trade-off/rủi ro:** đây không phải durable queue. Nếu process dừng trước khi goroutine ghi xong, click có thể mất. Lỗi `RecordRedirect` hiện bị bỏ qua tại call site (`_ = ...`), không retry và không log; vì vậy redirect thành công không chứng minh event đã được lưu. Goroutine cũng tạo một DB transaction riêng cho mỗi click, không giới hạn concurrency ở tầng handler. Muốn bảo đảm không mất dữ liệu cần queue/outbox/retry hoặc ghi đồng bộ với chính sách latency rõ ràng.

### 4.4 Transaction ghi event, visitor và daily metric

[`analyticsRepository.RecordRedirect`](../internal/app/repository/analytics_repository.go#L134) thực hiện:

1. Tính `seenDate` từ `event.ClickedAt.UTC()` và đặt về nửa đêm UTC. Mọi redirect trong cùng một ngày UTC sẽ cùng dùng một ngày dedup.
2. Tạo [`LinkUniqueVisitor`](../internal/app/model/model.go#L89) gồm `ShortLinkID`, `VisitorHash`, `SeenDate`, `FirstSeenAt`, `LastSeenAt`.
3. `db.WithContext(ctx).Transaction(...)` gom việc dedup, insert raw event và upsert metric trong một transaction. Lỗi ở bất kỳ thao tác nào trả lỗi và rollback các thay đổi của transaction.
4. `ON CONFLICT DO NOTHING` insert visitor. `RowsAffected == 1` nghĩa visitor-hash này chưa có row cho link/ngày đó; nếu conflict thì row đã tồn tại.
5. `event.IsUnique` nhận kết quả trên. Đây là unique **per link + visitor hash + UTC date**, không phải lifetime unique.
6. `tx.Create(event)` ghi một raw event cho mỗi redirect hợp lệ, kể cả redirect lặp lại từ cùng visitor.
7. Tính `humanDelta` hoặc `botDelta` bằng 1 tùy `event.IsHuman`; `uniqueDelta` là 1 nếu vừa insert visitor row, ngược lại 0.
8. Tạo [`LinkDailyMetric`](../internal/app/model/model.go#L78) với số tăng trong ngày này: total luôn 1; human/bot tăng theo phân loại; unique tăng nếu visitor mới trong ngày.
9. `ON CONFLICT (short_link_id, date) DO UPDATE` cộng delta vào row daily đã có. `first_clicked_at` nhận timestamp sớm hơn hiện có; `updated_at` nhận timestamp event.

Unique constraint trong database là cơ chế đồng bộ hóa quan trọng: hai request đồng thời của cùng visitor/ngày cùng thử insert một visitor row, nhưng chỉ một insert thắng; request còn lại thấy conflict. Không cần dựa vào mutex trong một process để phân biệt.

`LastSeenAt` hiện được đặt bằng thời điểm event khi khởi tạo visitor row, nhưng do conflict dùng `DoNothing`, các redirect sau cùng ngày không cập nhật `LastSeenAt`. Tên field gợi ý last-seen nhưng behavior cập nhật hiện tại chưa duy trì nó.

## 5. Database models: từng model và từng trường

Schema được khai báo trong [`internal/app/model/model.go`](../internal/app/model/model.go#L50) và đăng ký trong [`AutoMigrate`](../cmd/api/main.go#L34). Các `json` tags kiểm soát JSON nếu model được serialize; một số thông tin nhạy cảm được loại khỏi JSON, nhưng analytics API hiện trả DTO service thay vì trả raw event.

### 5.1 `LinkClickEvent`: raw event

[`LinkClickEvent`](../internal/app/model/model.go#L50) lưu một row trên mỗi redirect hợp lệ. Raw events là nguồn chi tiết để query theo thời gian/chiều; mỗi row cũng giữ metadata của đúng thời điểm redirect.

| Field | Dùng để làm gì và lý do |
|---|---|
| `ID` | UUID primary key để định danh event độc lập; `BeforeCreate` tự tạo UUID nếu rỗng tại [`model.go`](../internal/app/model/model.go#L115). |
| `ShortLinkID` | Liên kết event với short link và filter event theo link. `not null`; là cột đầu của composite index `idx_click_link_time`. |
| `ClickedAt` | Thời điểm redirect UTC, dùng filter `from/to`, sắp thứ tự và bucket hóa time-series. Là cột thứ hai của `idx_click_link_time`; cũng tham gia index `idx_click_link_human_time`. |
| `VisitorHash` | HMAC identifier để nhận biết cùng visitor mà không lưu IP raw. `char(64)` vì SHA-256 hex có 64 ký tự; `json:"-"` không serialize hash ra JSON. |
| `IsUnique` | Ghi kết quả dedup per-day được quyết định trong transaction `RecordRedirect`. Hữu ích để phân tích raw event, dù overview hiện tính unique lại bằng distinct hash. |
| `IsHuman` | Phân loại human/bot để lọc analytics; dùng index cùng `ClickedAt` theo tags hiện tại. |
| `BotCategory` | Lưu lý do/nhóm bot, ví dụ preview/search-indexer/monitor/crawler; có thể rỗng nếu được xem là human. |
| `Referrer` | Referer URL đã bỏ query, fragment và user-info; `json:"-"` tránh trả URL này ra ngoài. |
| `ReferrerHost` | Host đã tách riêng để phân tích nguồn và tránh parse URL ở mỗi query. |
| `Channel` | Nhãn channel tính lúc redirect; `not null`, nên capture luôn tạo giá trị như `direct`, `social`, `search`, `email`, `website`. |
| `UTMSource`, `UTMMedium`, `UTMCampaign`, `UTMTerm`, `UTMContent` | Các thành phần UTM lấy từ URL đích; lưu riêng để có thể query/group mà không parse lại URL. |
| `CountryCode`, `Region`, `City` | Dành cho địa lý; hiện capture để rỗng do chưa có GeoIP lookup. |
| `DeviceType`, `OperatingSystem`, `OperatingSystemVersion`, `Browser`, `BrowserVersion` | Kết quả suy luận từ User-Agent. Một số cột có index phục vụ breakdown; version hiện chưa được parse. |
| `IsInAppBrowser` | Cờ nhận diện một số in-app webview từ UA; được lưu nhưng endpoint devices chưa đưa vào group key. |
| `CreatedAt` | Thời điểm row được tạo trong DB; khác ý nghĩa với `ClickedAt`, là thời điểm sự kiện xảy ra. |

**Indexes theo tags:** GORM tạo `idx_click_link_time` từ `ShortLinkID` và `ClickedAt`; `idx_click_link_human_time` từ `IsHuman` và `ClickedAt`; `idx_click_link_channel` từ `Channel`; `idx_click_link_country` từ `CountryCode`; `idx_click_link_device` từ device type, OS, browser. `VisitorHash` mang index tên `idx_click_link_visitor` với priority 2 nhưng không có field `ShortLinkID` tham gia index đó trong struct hiện tại; cần xem schema thực tế/migration khi muốn dựa vào index này cho query theo cặp link/hash.

### 5.2 `LinkUniqueVisitor`: dedup theo ngày

[`LinkUniqueVisitor`](../internal/app/model/model.go#L89) là bảng khóa dedup dùng bởi [`RecordRedirect`](../internal/app/repository/analytics_repository.go#L134). Primary key gồm **ba cột**:

1. `ShortLinkID`: cùng visitor trên hai short link là hai unique visitor/link khác nhau. Khóa này phân vùng identity theo link.
2. `VisitorHash`: nhận diện cùng IP + UA + secret + link ID theo hash hiện tại. Trong phạm vi một link, hash ổn định giúp phát hiện lượt quay lại.
3. `SeenDate`: cho phép cùng visitor trở thành unique một lần ở mỗi ngày. Nếu bỏ cột này thì dedup sẽ thành lifetime, không còn unique daily.

Ba cột tạo identity `(short_link_id, visitor_hash, seen_date)`. Đây là constraint database bảo đảm chỉ một row cho visitor/link/ngày, kể cả khi nhiều request chạy đồng thời.

| Field | Ý nghĩa |
|---|---|
| `ShortLinkID` | Link đang được dedup; cột thứ nhất của primary key. |
| `VisitorHash` | Visitor pseudonymous; cột thứ hai của primary key và không serialize ra JSON. |
| `SeenDate` | Ngày UTC; cột thứ ba của primary key để dedup theo ngày. |
| `FirstSeenAt` | Thời điểm insert đầu tiên trong ngày, không bị thay bởi các event lặp sau đó. |
| `LastSeenAt` | Theo tên là lần gần nhất, nhưng code hiện không cập nhật khi conflict; thực tế chỉ được set lúc insert row đầu tiên. |

**Khác biệt policy:** overview API tính số hash distinct trong khoảng truy vấn; bảng này dedup per UTC day. Vì vậy không thể cộng `UniqueClicks` daily để lấy unique trong nhiều ngày mà không đếm trùng visitor giữa các ngày.

### 5.3 `LinkDailyMetric`: aggregate ngày

[`LinkDailyMetric`](../internal/app/model/model.go#L78) có composite primary key `(ShortLinkID, Date)`, để mỗi link có tối đa một row cho một ngày. [`RecordRedirect`](../internal/app/repository/analytics_repository.go#L134) upsert row này trong cùng transaction với raw event.

| Field | Ý nghĩa |
|---|---|
| `ShortLinkID` | Link mà metric thuộc về; cột đầu primary key. |
| `Date` | Bucket ngày UTC; cột thứ hai primary key. |
| `TotalClicks` | Tổng redirect được ghi nhận trong ngày. |
| `HumanClicks`, `BotClicks` | Số event theo kết quả classification. |
| `UniqueClicks` | Unique per-day theo visitor table, không phải unique lifetime. |
| `FirstClickedAt` | Timestamp sớm nhất được cập nhật bằng `LEAST` trong upsert. |
| `UpdatedAt` | Thời điểm metric được cập nhật, hữu ích cho reconcile/monitoring. |

Aggregate giảm chi phí query nếu dashboard đọc theo ngày. Tuy nhiên hiện `Overview` và `TimeSeries` vẫn query `LinkClickEvent`; daily metric đang được ghi nhưng chưa dùng làm read model cho các endpoint đang có.

### 5.4 `LinkTag`: schema custom tag, chưa có flow

[`LinkTag`](../internal/app/model/model.go#L97) dự kiến lưu nhãn tùy chỉnh theo link:

| Field | Ý nghĩa |
|---|---|
| `ID` | UUID primary key; hook `BeforeCreate` tạo ID tự động nếu cần. |
| `ShortLinkID` | Link sở hữu tag; không null. |
| `Key` | Tên tag, ví dụ `campaign` hoặc `team`. |
| `Value` | Giá trị tag. |
| `CreatedAt` | Thời điểm tạo. |

Unique index `idx_link_tag` trên `(ShortLinkID, Key, Value)` tránh cùng một cặp key/value bị gắn lặp vào một link, đồng thời cho phép cùng key có nhiều value nếu schema cho phép.

Model được AutoMigrate nhưng hiện chưa có CRUD route/handler/service/repository cho tags và chưa có analytics query join/group bảng này. Vì vậy custom-tag breakdown chưa hoạt động.

### 5.5 Lifecycle hook UUID

Các hook [`(*ShortLink).BeforeCreate`](../internal/app/model/model.go#L108), [`(*LinkClickEvent).BeforeCreate`](../internal/app/model/model.go#L115), [`(*LinkTag).BeforeCreate`](../internal/app/model/model.go#L122) gán UUID nếu field ID rỗng. Hook không ghi dữ liệu analytics hay quyết định uniqueness; nó chỉ bảo đảm entity có primary key trước insert.

## 6. Human vs. Bot Traffic

### 6.1 Ghi nhận classification

1. `GET /r/:code` gọi [`(*linkHandler).Redirect`](../internal/app/handler/link_handler.go#L346); code được resolve qua [`(*linkService).Redirect`](../internal/app/service/link_service.go#L159). Chỉ link hợp lệ, chưa hết hạn mới tới capture.
2. [`captureClickEvent`](../internal/app/handler/link_handler.go#L61) đọc `request.UserAgent()`.
3. [`classifyBot`](../internal/app/handler/link_handler.go#L127) lowercase UA, lặp qua danh sách `{fragment, category}` và dùng `strings.Contains`.
4. Signature match trả `(false, category)`. Các substring tổng quát `bot`, `crawler`, `spider` trả `(false, "crawler")`. Không match trả `(true, "")`.
5. Kết quả được gán vào `LinkClickEvent.IsHuman` và `BotCategory` tại [`captureClickEvent`](../internal/app/handler/link_handler.go#L61).
6. [`RecordRedirect`](../internal/app/repository/analytics_repository.go#L134) lưu raw event và cộng đúng một trong `HumanClicks`/`BotClicks` của daily metric.

### 6.2 Đọc overview và time-series

1. Overview route là `GET /v1/links/:code/analytics/overview`, đăng ký cùng middleware auth tại [`routes`](../internal/server/server.go#L66). Handler là [`analyticsHandler.Overview`](../internal/app/handler/analytics_handler.go#L72).
2. Time-series route là `GET /v1/links/:code/analytics/timeseries`, handler là [`analyticsHandler.TimeSeries`](../internal/app/handler/analytics_handler.go#L95).
3. Cả hai tạo query bằng [`analyticsHandler.query`](../internal/app/handler/analytics_handler.go#L28). Mặc định `HumanOnly=true`; vì vậy [`analyticsBase`](../internal/app/repository/analytics_repository.go#L22) lọc `is_human=true`.
4. [`analyticsRepository.Overview`](../internal/app/repository/analytics_repository.go#L48) đếm tổng từ tập đã lọc, rồi đếm human riêng và tính `BotClicks = TotalClicks - HumanClicks`. Với mặc định chỉ human, overview `TotalClicks` là human clicks và `BotClicks` là 0. `humanOnly=false` làm tập gốc gồm cả hai nhóm.
5. [`analyticsRepository.TimeSeries`](../internal/app/repository/analytics_repository.go#L84) dùng `COUNT(*) FILTER (WHERE is_human...)` để trả human/bot trong từng bucket. Nếu `humanOnly=true`, dữ liệu bot đã bị loại bởi `analyticsBase`, nên bot bucket cũng bằng 0.

### 6.3 Thiết kế và giới hạn

- UA có thể bị giả mạo; matching substring không phải xác minh bot đáng tin cậy.
- Classification hiện nằm trong Link Handler, không phải một bot service/rule catalog.
- Có lưu `BotCategory`, nhưng chưa có endpoint breakdown trực tiếp theo category.
- Không có test hoặc API override để hiệu chỉnh phân loại trong runtime.

## 7. Time-Series & Velocity

### 7.1 Dữ liệu đầu vào

1. Redirect hợp lệ đi qua [`(*linkHandler).Redirect`](../internal/app/handler/link_handler.go#L346).
2. [`captureClickEvent`](../internal/app/handler/link_handler.go#L61) ghi timestamp hiện tại vào `ClickedAt` theo UTC.
3. [`RecordRedirect`](../internal/app/repository/analytics_repository.go#L134) lưu timestamp trên [`LinkClickEvent`](../internal/app/model/model.go#L50) và tăng metric ngày UTC trong [`LinkDailyMetric`](../internal/app/model/model.go#L78).

### 7.2 API query

1. Router đăng ký `GET /v1/links/:code/analytics/timeseries` với JWT tại [`routes`](../internal/server/server.go#L67).
2. [`analyticsHandler.TimeSeries`](../internal/app/handler/analytics_handler.go#L95) lấy context và gọi `h.analytics.TimeSeries(ctx, h.query(c))`.
3. [`analyticsHandler.query`](../internal/app/handler/analytics_handler.go#L28) gọi [`analyticsRange`](../internal/app/handler/analytics_handler.go#L42): mặc định `from=now-30d`, `to=now` theo UTC; query string hợp lệ theo RFC3339 sẽ thay thế mặc định.
4. Nếu `from`/`to` không parse được, code hiện im lặng giữ giá trị mặc định tương ứng; không trả 400. `humanOnly` chỉ tắt khi query đúng chuỗi `"false"`.
5. [`analyticsService.TimeSeries`](../internal/app/service/analytics_service.go#L77) gán interval mặc định `"day"`, kiểm tra trong map các giá trị `"hour"`, `"day"`, `"week"`. Giá trị khác trả `ErrInvalidAnalyticsInterval`, được handler map thành 400.
6. [`analyticsRepository.TimeSeries`](../internal/app/repository/analytics_repository.go#L84) gọi [`analyticsBase`](../internal/app/repository/analytics_repository.go#L22), nên xác nhận link/role và áp dụng thời gian/human filter trước khi aggregate.
7. Repository chọn `date_trunc(interval, clicked_at)` làm bucket, rồi tính total/human/bot counts và distinct visitor hashes. Nó group theo bucket và sort tăng dần theo thời gian.
8. [`AnalyticsTimePoint`](../internal/app/service/analytics_service.go#L34) định nghĩa từng bucket trong output; handler trả `{ "data": result }`.

### 7.3 Ý nghĩa velocity và giới hạn

Time-series cung cấp số click theo khoảng thời gian để client dựng chart hoặc tự suy ra xu hướng. Backend hiện không tính clicks-per-second, tốc độ tăng, spike detection hay alert. Bucket rỗng không được sinh tự động. Dù daily aggregate được upsert, query time-series hiện chạy trên raw events.

`UniqueClicks` của mỗi bucket là số visitor hash riêng trong bucket đó; cùng visitor ở hai bucket có thể được tính một lần ở mỗi bucket.

## 8. Referrer & Channel Attribution

### 8.1 Thu thập Referer

1. Redirect hợp lệ gọi [`captureClickEvent`](../internal/app/handler/link_handler.go#L61).
2. `request.Header.Get("Referer")` đọc giá trị Referer; đây là tín hiệu do user agent/request cung cấp và có thể vắng mặt.
3. Code parse URL để lấy hostname. Nếu parse thành công và host tồn tại, gọi `strings.ToLower(parsed.Hostname())`; nếu không, `referrerHost` giữ rỗng.
4. [`sanitizedReferrer`](../internal/app/handler/link_handler.go#L218) parse lại URL. URL lỗi trả chuỗi rỗng; URL hợp lệ bị bỏ `RawQuery`, `Fragment`, `User`, rồi serialize lại.
5. Host được chuyển vào [`classifyChannel`](../internal/app/handler/link_handler.go#L229):
   - host rỗng → `direct`;
   - domain khớp danh sách social → `social`;
   - khớp email → `email`;
   - khớp search → `search`;
   - còn lại → `website`.
6. `Referrer`, `ReferrerHost`, `Channel` được gán vào [`LinkClickEvent`](../internal/app/model/model.go#L50), rồi lưu qua [`RecordRedirect`](../internal/app/repository/analytics_repository.go#L134).

### 8.2 Đọc channel

1. Route `GET /v1/links/:code/analytics/channels` dùng JWT tại [`routes`](../internal/server/server.go#L68).
2. [`analyticsHandler.Channels`](../internal/app/handler/analytics_handler.go#L116) gọi Analytics Service với `h.query(c)`.
3. [`analyticsService.Channels`](../internal/app/service/analytics_service.go#L87) chuyển tiếp query đến repository.
4. [`analyticsRepository.Channels`](../internal/app/repository/analytics_repository.go#L106) chọn `channel`; nếu field rỗng thì SQL fallback thành `direct`.
5. Query được thực thi bởi [`analyticsRepository.dimension`](../internal/app/repository/analytics_repository.go#L122): gọi `analyticsBase`, `SELECT name, COUNT(*)`, group theo name, order số clicks giảm dần.
6. Handler đóng gói danh sách [`AnalyticsDimension`](../internal/app/service/analytics_service.go#L42) trong `{ "data": [...] }`.

### 8.3 Giới hạn attribution

Referer không phải lúc nào cũng có; email/app/privacy settings có thể lược bỏ. `direct` vì thế có thể bao gồm dark social, email hoặc các nguồn khác thiếu Referer. Host ngoài danh sách mapping gộp vào `website`; chưa có nhóm messaging/QR/dark-social riêng.

## 9. UTM & Custom Tag Breakdown

### 9.1 Thu thập UTM

1. Redirect hợp lệ gọi [`captureClickEvent`](../internal/app/handler/link_handler.go#L61).
2. Capture gọi [`parseUTM`](../internal/app/handler/link_handler.go#L209) với `link.OriginalURL`, tức URL đích được lưu trên short link.
3. `parseUTM` dùng `url.Parse`; nếu URL lỗi, trả năm chuỗi rỗng. Nếu hợp lệ, lấy query values `utm_source`, `utm_medium`, `utm_campaign`, `utm_term`, `utm_content`.
4. Các giá trị được đặt vào từng field UTM của [`LinkClickEvent`](../internal/app/model/model.go#L50), sau đó transaction [`RecordRedirect`](../internal/app/repository/analytics_repository.go#L134) ghi event.

Code không merge UTM từ request redirect, không có UTM snapshot riêng ngoài URL đích, và không kiểm tra/chuẩn hóa nội dung UTM ngoài URL parsing.

### 9.2 Đọc UTM breakdown

1. Route `GET /v1/links/:code/analytics/utm` được đăng ký protected tại [`routes`](../internal/server/server.go#L69).
2. [`analyticsHandler.UTM`](../internal/app/handler/analytics_handler.go#L137) tạo query bằng `h.query(c)`.
3. [`analyticsService.UTM`](../internal/app/service/analytics_service.go#L91) chuyển query xuống repository.
4. [`analyticsRepository.UTM`](../internal/app/repository/analytics_repository.go#L110) tạo nhãn `CONCAT_WS('/', source, medium, campaign)`, bỏ giá trị rỗng theo biểu thức SQL.
5. [`dimension`](../internal/app/repository/analytics_repository.go#L122) áp dụng quyền và filter qua [`analyticsBase`](../internal/app/repository/analytics_repository.go#L22), group nhãn và đếm.
6. API trả `AnalyticsDimension` với `name` là tổ hợp UTM và `clicks` là số event.

`utm_term` và `utm_content` được lưu nhưng không xuất hiện trong group key hiện tại.

### 9.3 Custom tags

[`LinkTag`](../internal/app/model/model.go#L97) và schema migration đã tồn tại. Tuy nhiên không có route CRUD, handler, service hoặc repository method cho tag; [`AnalyticsRepository`](../internal/app/service/analytics_service.go#L46) cũng không định nghĩa truy vấn tags. Do đó custom-tag breakdown **chưa được triển khai**, dù model được đăng ký trong [`AutoMigrate`](../cmd/api/main.go#L34).

## 10. Geographic Distribution

### 10.1 Ghi nhận dữ liệu địa lý

1. Redirect hợp lệ đi vào [`(*linkHandler).Redirect`](../internal/app/handler/link_handler.go#L346).
2. [`captureClickEvent`](../internal/app/handler/link_handler.go#L61) gọi [`requestIP`](../internal/app/handler/link_handler.go#L100); helper chỉ lấy peer IP từ `RemoteAddr`, không đọc forwarded headers. Khi có proxy, giá trị có thể là IP proxy.
3. Không có GeoIP provider/database lookup trong flow hiện tại.
4. Capture gán `CountryCode`, `Region`, `City` thành chuỗi rỗng rồi lưu cùng [`LinkClickEvent`](../internal/app/model/model.go#L50) bằng [`RecordRedirect`](../internal/app/repository/analytics_repository.go#L134).

### 10.2 Đọc geo endpoint

1. Route `GET /v1/links/:code/analytics/geo` có JWT tại [`routes`](../internal/server/server.go#L70).
2. [`analyticsHandler.Geo`](../internal/app/handler/analytics_handler.go#L158) tạo query; mặc định 30 ngày và chỉ human.
3. [`analyticsService.Geo`](../internal/app/service/analytics_service.go#L95) chuyển tiếp tới repository.
4. [`analyticsRepository.Geo`](../internal/app/repository/analytics_repository.go#L114) group theo `country_code`; giá trị rỗng/null map thành `"Unknown"`.
5. [`dimension`](../internal/app/repository/analytics_repository.go#L122) gọi `analyticsBase`, đếm theo group, trả `AnalyticsDimension`.

Endpoint hiện chỉ breakdown theo country, chưa trả region/city. Do collector chưa điền country code, dữ liệu hiện tại chủ yếu thành `Unknown`; route tồn tại nhưng không đồng nghĩa geo tracking đã hoạt động.

## 11. Device, OS & Browser

### 11.1 Thu thập thông tin từ User-Agent

1. Redirect hợp lệ gọi [`captureClickEvent`](../internal/app/handler/link_handler.go#L61); capture lấy `request.UserAgent()`.
2. [`parseUserAgent`](../internal/app/handler/link_handler.go#L158) lowercase chuỗi UA.
3. Device type mặc định là `desktop`; signature `ipad`, `tablet`, `kindle` đặt `tablet`; `mobile`, `iphone`, `android` đặt `mobile`.
4. OS được dò theo thứ tự iOS, Android, Windows, macOS, Linux; không match thì `Unknown`.
5. Browser được dò theo thứ tự Edge, Opera, Chrome, Safari, Firefox; không match thì `Unknown`. Thứ tự quan trọng để Edge/Opera không bị phân loại thành Chrome trước.
6. Hàm trả cả OS version/browser version nhưng hiện không gán giá trị nào cho chúng; hai version rỗng.
7. [`isInAppBrowser`](../internal/app/handler/link_handler.go#L199) dò substring Instagram, `fb_iab`, `fban`, Twitter, Line, TikTok, `; wv)`. Match thì true, nếu không false.
8. [`captureClickEvent`](../internal/app/handler/link_handler.go#L61) gán kết quả vào các cột device, OS, browser và `IsInAppBrowser` trên [`LinkClickEvent`](../internal/app/model/model.go#L50).
9. [`RecordRedirect`](../internal/app/repository/analytics_repository.go#L134) lưu event; schema có index composite `idx_click_link_device` cho device type, operating system và browser.

### 11.2 Đọc device endpoint

1. Route `GET /v1/links/:code/analytics/devices` có JWT tại [`routes`](../internal/server/server.go#L71).
2. [`analyticsHandler.Devices`](../internal/app/handler/analytics_handler.go#L179) gọi service với query có from/to/humanOnly mặc định.
3. [`analyticsService.Devices`](../internal/app/service/analytics_service.go#L99) chuyển tiếp query.
4. [`analyticsRepository.Devices`](../internal/app/repository/analytics_repository.go#L118) ghép device type, OS, browser thành group label.
5. [`dimension`](../internal/app/repository/analytics_repository.go#L122) áp dụng `analyticsBase`, group và đếm.
6. API trả `{ "data": [ { "name": "...", "clicks": n } ] }` theo [`AnalyticsDimension`](../internal/app/service/analytics_service.go#L42).

Endpoint không group theo `IsInAppBrowser`, OS version hoặc browser version. User-Agent parser là heuristic, không phải thư viện phân tích đầy đủ; UA có thể bị giả mạo hoặc rút gọn.

## 12. Analytics API: auth, query, service và response

### 12.1 Authentication và authorization

1. Các route overview/timeseries/channels/utm/geo/devices đều đăng ký `s.requireAuth()` tại [`(*Server).routes`](../internal/server/server.go#L66).
2. [`(*Server).requireAuth`](../internal/server/server.go#L85) lấy Authorization header và gọi [`(*Server).authenticate`](../internal/server/server.go#L91).
3. `authenticate` yêu cầu Bearer JWT, validate token, kiểm tra JTI đã revoke chưa, đọc role hiện tại từ user repository. Các lỗi được trả dưới dạng 401 hoặc 500 tùy nguyên nhân.
4. Nếu hợp lệ, middleware đặt user ID, role và claims vào Gin context tại [`server.go`](../internal/server/server.go#L120), rồi `c.Next()`.
5. [`analyticsHandler.query`](../internal/app/handler/analytics_handler.go#L28) lấy user ID/role từ context.
6. [`analyticsRepository.analyticsBase`](../internal/app/repository/analytics_repository.go#L22) tìm short link theo code. Nếu role không phải admin và `link.UserID != query.UserID`, trả cùng lỗi not-found như link không tồn tại. Điều này tránh cho user biết link người khác có tồn tại hay không.

### 12.2 Query parameters và defaults

[`analyticsHandler.query`](../internal/app/handler/analytics_handler.go#L28) tạo [`AnalyticsQuery`](../internal/app/service/analytics_service.go#L15):

| Field | Nguồn | Behavior hiện tại |
|---|---|---|
| `Code` | Path `:code` | Link cần truy vấn. |
| `UserID`, `Role` | Auth context | Dùng để kiểm tra owner/admin tại repository. |
| `From`, `To` | Query `from`, `to` | Mặc định 30 ngày trước đến thời điểm hiện tại UTC; parse RFC3339 nếu hợp lệ. Parse lỗi bị bỏ qua và dùng default. |
| `Interval` | Query `interval` | Chỉ có ý nghĩa cho time-series; mặc định day tại service. |
| `HumanOnly` | Query `humanOnly` | true mặc định; chỉ chuỗi chính xác `"false"` mới tắt filter. |

[`analyticsRange`](../internal/app/handler/analytics_handler.go#L42) đặt `now := time.Now().UTC()`, `to := now`, `from := now - 30 ngày`. Nếu một giá trị RFC3339 parse được thì thay riêng đầu mút tương ứng. Không có validation hiện tại để bảo đảm `from <= to`.

### 12.3 Service và repository ports

[`AnalyticsRepository`](../internal/app/service/analytics_service.go#L46) khai báo sáu query methods: Overview, TimeSeries, Channels, UTM, Geo, Devices. [`AnalyticsService`](../internal/app/service/analytics_service.go#L55) expose các use case tương ứng cho handler.

- [`NewAnalyticsService`](../internal/app/service/analytics_service.go#L69) giữ repository interface trong `analyticsService`.
- [`analyticsService.Overview`](../internal/app/service/analytics_service.go#L73) và các dimension methods chỉ chuyển tiếp query.
- [`analyticsService.TimeSeries`](../internal/app/service/analytics_service.go#L77) có thêm validation interval, vì bucket lựa chọn là policy/query input cần giới hạn.
- Handler gọi [`analyticsError`](../internal/app/handler/analytics_handler.go#L195) để map link-not-found thành 404, interval sai thành 400, lỗi còn lại thành 500.

### 12.4 Shared query builder và kết quả

[`analyticsBase`](../internal/app/repository/analytics_repository.go#L22) là shared query builder cho raw events:

1. SELECT short link theo code.
2. Map record not found thành `ErrAnalyticsLinkNotFound`; trả lỗi database khác.
3. Enforce owner/admin access.
4. Bắt đầu GORM query trên `LinkClickEvent`, filter `short_link_id`.
5. Thêm `clicked_at >= from`, `clicked_at <= to` khi từng giá trị khác zero.
6. Nếu `HumanOnly`, thêm `is_human = true`.

Các DTO response được khai báo trong [`analytics_service.go`](../internal/app/service/analytics_service.go#L25): [`AnalyticsOverview`](../internal/app/service/analytics_service.go#L25), [`AnalyticsTimePoint`](../internal/app/service/analytics_service.go#L34), [`AnalyticsDimension`](../internal/app/service/analytics_service.go#L42). API không serialize raw `LinkClickEvent` để tránh phơi bày visitor hash hoặc raw referrer.

### 12.5 Overview repository: từng phép tính

Đường gọi overview là [`analyticsHandler.Overview`](../internal/app/handler/analytics_handler.go#L72) → [`analyticsService.Overview`](../internal/app/service/analytics_service.go#L73) → [`analyticsRepository.Overview`](../internal/app/repository/analytics_repository.go#L48). Handler trả struct trực tiếp bằng JSON; lỗi đi qua [`analyticsError`](../internal/app/handler/analytics_handler.go#L195).

Trong `analyticsRepository.Overview`, các câu lệnh thực hiện theo thứ tự:

1. `analyticsBase(ctx, query)` tạo query đã giới hạn theo short-link, owner/admin, from/to và humanOnly. Nếu không resolve/không có quyền, hàm dừng và trả lỗi.
2. `base.Count(&overview.TotalClicks)` đếm số event trong tập đã lọc. Đây là total theo bộ lọc API, không phải luôn luôn mọi traffic vì default humanOnly.
3. `base.Session(&gorm.Session{}).Where("is_human = ?", true).Count(&overview.HumanClicks)` tạo session GORM mới trên cùng điều kiện base rồi thêm điều kiện human. Dùng session riêng để điều kiện đếm human không làm biến đổi query base mà các phép tính tiếp theo còn dùng.
4. `overview.BotClicks = overview.TotalClicks - overview.HumanClicks`. Khi base đã lọc human, hai số bằng nhau và bot là 0; khi `humanOnly=false`, đây là cách tính bot từ tổng trừ human.
5. `base.Distinct("visitor_hash").Count(&overview.UniqueClicks)` đếm hash riêng trong raw event set. Kết quả phụ thuộc range/humanOnly, và không đọc `LinkUniqueVisitor`.
6. Query `Select("clicked_at").Order("clicked_at ASC").Limit(1).Scan(&first)` tìm event sớm nhất trong cùng tập đã lọc. Có event thì gán `FirstClickedAt`.
7. Khi có first click, một query khác lấy `created_at` của short link theo code. Nếu query đó thành công, repository tính chênh lệch giây giữa click đầu và thời điểm tạo link; chỉ gán `TimeToFirstSeconds` nếu kết quả không âm.
8. Lỗi ở các phép đếm hoặc truy vấn first event được trả lên trên; riêng lỗi query `created_at` hiện bị bỏ qua (không trả error), nên API có thể trả first-click timestamp mà thiếu time-to-first.

Các trường output trong [`AnalyticsOverview`](../internal/app/service/analytics_service.go#L25):

| Field | Cách tạo / ý nghĩa |
|---|---|
| `TotalClicks` | Count raw event rows sau filter. |
| `HumanClicks` | Count event có `is_human=true` sau điều kiện thời gian/link. |
| `BotClicks` | `TotalClicks - HumanClicks`; nếu humanOnly lọc bot trước thì kết quả bằng 0. |
| `UniqueClicks` | Count distinct `visitor_hash` trên raw event set; unique trong query range/filter. |
| `FirstClickedAt` | `clicked_at` sớm nhất trong tập đã lọc; bị omit khỏi JSON nếu không có event. |
| `TimeToFirstSeconds` | Số giây giữa `ShortLink.CreatedAt` và `FirstClickedAt`, nếu query link thành công và delta không âm; bị omit nếu không có giá trị. |

[`AnalyticsTimePoint`](../internal/app/service/analytics_service.go#L34) gồm `Bucket`, `TotalClicks`, `HumanClicks`, `BotClicks`, `UniqueClicks`; tất cả được aggregate trong từng interval bucket. [`AnalyticsDimension`](../internal/app/service/analytics_service.go#L42) gồm `Name` (giá trị group) và `Clicks` (số raw event trong group).

## 13. Endpoint map và định dạng kết quả

| Method / path | Route registration | Handler | Service method | Repository method |
|---|---|---|---|---|
| `GET /v1/links/:code/analytics/overview` | [`server.go`](../internal/server/server.go#L66) | [`Overview`](../internal/app/handler/analytics_handler.go#L72) | [`Overview`](../internal/app/service/analytics_service.go#L73) | [`Overview`](../internal/app/repository/analytics_repository.go#L48) |
| `GET /v1/links/:code/analytics/timeseries` | [`server.go`](../internal/server/server.go#L67) | [`TimeSeries`](../internal/app/handler/analytics_handler.go#L95) | [`TimeSeries`](../internal/app/service/analytics_service.go#L77) | [`TimeSeries`](../internal/app/repository/analytics_repository.go#L84) |
| `GET /v1/links/:code/analytics/channels` | [`server.go`](../internal/server/server.go#L68) | [`Channels`](../internal/app/handler/analytics_handler.go#L116) | [`Channels`](../internal/app/service/analytics_service.go#L87) | [`Channels`](../internal/app/repository/analytics_repository.go#L106) |
| `GET /v1/links/:code/analytics/utm` | [`server.go`](../internal/server/server.go#L69) | [`UTM`](../internal/app/handler/analytics_handler.go#L137) | [`UTM`](../internal/app/service/analytics_service.go#L91) | [`UTM`](../internal/app/repository/analytics_repository.go#L110) |
| `GET /v1/links/:code/analytics/geo` | [`server.go`](../internal/server/server.go#L70) | [`Geo`](../internal/app/handler/analytics_handler.go#L158) | [`Geo`](../internal/app/service/analytics_service.go#L95) | [`Geo`](../internal/app/repository/analytics_repository.go#L114) |
| `GET /v1/links/:code/analytics/devices` | [`server.go`](../internal/server/server.go#L71) | [`Devices`](../internal/app/handler/analytics_handler.go#L179) | [`Devices`](../internal/app/service/analytics_service.go#L99) | [`Devices`](../internal/app/repository/analytics_repository.go#L118) |

Dimension endpoints trả object `{ "data": [...] }`; mỗi item theo [`AnalyticsDimension`](../internal/app/service/analytics_service.go#L42) có `name` và `clicks`. Overview trả trực tiếp [`AnalyticsOverview`](../internal/app/service/analytics_service.go#L25). Time-series trả `data` gồm bucket và số liệu trong [`AnalyticsTimePoint`](../internal/app/service/analytics_service.go#L34).

## 14. Ý nghĩa phép đếm và khác biệt giữa các bảng

### Total

- Một raw event tương ứng một lần redirect hợp lệ mà transaction ghi thành công.
- `COUNT(*)` trên raw event là nguồn Total của Overview/time-series.
- `LinkDailyMetric.TotalClicks` tăng một đơn vị cho mỗi event trong transaction.
- `humanOnly=true` làm total trong API chỉ tính event human, không phải all traffic.

### Unique

Hiện có ba hình thức/định nghĩa liên quan nhau nhưng không giống nhau:

1. **`LinkUniqueVisitor` + `event.IsUnique`:** tối đa một unique cho mỗi `ShortLinkID + VisitorHash + SeenDate` (UTC date).
2. **`LinkDailyMetric.UniqueClicks`:** tổng unique trong từng ngày; có thể cộng các ngày để ra daily series nhưng sẽ đếm lặp visitor giữa nhiều ngày nếu muốn unique khoảng dài.
3. **Overview `UniqueClicks`:** `COUNT(DISTINCT visitor_hash)` trên raw events sau filter thời gian/human. Đây là unique trong khoảng query, không phải lifetime toàn bộ lịch sử.

Hash hiện được tạo từ IP peer, User-Agent, secret và link ID tại [`hashVisitor`](../internal/app/handler/link_handler.go#L107). Do link ID tham gia hash, một client có hash khác nhau trên các link khác nhau; điều đó phù hợp với unique-per-link và tránh dùng cùng identifier xuyên link. Thay đổi secret sẽ làm hash tương lai khác trước, ảnh hưởng khả năng deduplicate qua thời điểm rotate secret.

## 15. Giới hạn hiện tại và hệ quả vận hành

1. **Ghi event best-effort:** goroutine giúp response không đợi DB, nhưng không có durable queue, retry hoặc logging lỗi tại call site. Mất event có thể làm raw data và aggregate thấp hơn số redirect thực tế.
2. **Read path chưa dùng aggregate:** Overview, time-series và dimension APIs đều query `LinkClickEvent`; `LinkDailyMetric` được duy trì nhưng chưa giảm chi phí đọc cho các routes này.
3. **Policy humanOnly áp dụng trước aggregation:** mặc định dashboard bỏ bot. Khi humanOnly true, overview total và time-series total không phải tổng mọi request.
4. **Unique scope khác nhau:** visitor table/daily metric dùng UTC-day unique; overview dùng distinct hash trong request range.
5. **IP nguồn trực tiếp:** `requestIP` dùng `RemoteAddr`; sau reverse proxy có thể chỉ nhận IP proxy. Hiện không tin forwarded headers vì client có thể spoof nếu proxy trust boundary chưa cấu hình.
6. **Visitor hash không phải identity tuyệt đối:** cùng người có thể có IP/UA thay đổi; nhiều người có thể dùng cùng IP/UA; đây là pseudonymous heuristic, không phải cross-device/user identity.
7. **Secret fallback:** nếu `VISITOR_HASH_SECRET` không được set, code dùng development fallback. Môi trường triển khai cần đặt secret ổn định và được bảo vệ; fallback dùng chung/đã biết làm suy yếu pseudonymization.
8. **Bot và device dựa trên UA:** UA tự khai báo, có thể bị giả hoặc bị browser rút gọn; parser hiện là chuỗi heuristic.
9. **Geo chưa được enrich:** IP không được tra GeoIP; country/region/city rỗng dẫn tới `Unknown`.
10. **Custom tag chưa nối:** model có nhưng CRUD và breakdown API chưa có.
11. **Dimension endpoints chỉ trả click counts:** không có distinct visitor riêng theo channel/UTM/geo/device trong DTO dimension.
12. **Date range validation còn hạn chế:** RFC3339 parse lỗi bị bỏ qua; `from > to` không bị reject rõ ràng.
13. **GORM AutoMigrate chạy lúc start:** tiện cho local/dev; production nên quản lý migration một lần theo release để tránh nhiều replica cùng thay đổi schema.

## 16. Thiết kế đề xuất so với implementation

Các hướng trong [CUSTOMER_ANALYTICS_DESIGN.md](./CUSTOMER_ANALYTICS_DESIGN.md) có thể dùng làm backlog; bảng này chỉ ghi khác biệt đã xác nhận từ code:

| Mảng | Hiện tại | Design goal / điều cần hoàn thiện |
|---|---|---|
| Event ingestion | Goroutine gọi thẳng DB; bỏ qua lỗi | Durable queue/outbox, retry, logging và kiểm soát concurrency |
| Unique policy | Daily dedup trong visitor table; overview distinct trên raw | Chốt rõ daily/rolling 24h/lifetime và dùng cùng policy trong API |
| Aggregate reads | Daily metric được cập nhật, API query raw | Dùng aggregate phù hợp range; reconcile với raw event |
| Bot | Danh sách substring hard-code | Rule catalog có version/quality và khả năng giải thích/cập nhật |
| Referrer/channel | Basic mapping; missing → direct; unknown → website | Channel taxonomy đầy đủ và quy tắc attribution được chốt |
| UTM | Đọc UTM từ URL đích; breakdown source/medium/campaign | Quy định precedence, validation, term/content breakdown nếu cần |
| Custom tags | Model và migration | CRUD owner/admin, query dimensions và quyền sở hữu |
| Geo | Field/schema/query nhưng không có lookup | GeoIP provider, coarse location, privacy và unknown handling |
| Device | Basic UA substring parser | Parser đầy đủ hơn, version extraction và in-app breakdown |
| Retention/privacy | Model giữ raw metadata; chưa có cleanup job ở flow này | Retention, deletion/anonymization và data minimization |

## 17. Tóm tắt call graph

### Ghi redirect

```text
GET /r/:code
  -> [Server.routes] -> [linkHandler.Redirect]
  -> [linkService.Redirect] -> [shortLinkRepository.GetByCode]
  -> [expiry check]
  -> [captureClickEvent]
       -> requestIP
       -> hashVisitor
       -> classifyBot
       -> parseUserAgent
       -> isInAppBrowser
       -> parseUTM
       -> sanitizedReferrer
       -> classifyChannel
  -> goroutine [ClickRecorder.RecordRedirect]
       -> [analyticsRepository.RecordRedirect]
            -> insert LinkUniqueVisitor (ON CONFLICT DO NOTHING)
            -> set event.IsUnique
            -> insert LinkClickEvent
            -> upsert LinkDailyMetric
  -> HTTP 302 Location
```

### Đọc analytics

```text
GET /v1/links/:code/analytics/{overview|timeseries|channels|utm|geo|devices}
  -> [requireAuth] -> [authenticate] -> set userID/role in Gin context
  -> [analyticsHandler.<Feature>]
       -> [analyticsHandler.query] -> [analyticsRange]
       -> [analyticsService.<Feature>]
            -> [analyticsRepository.<Feature>]
                 -> [analyticsBase]
                      -> resolve link by code
                      -> owner/admin authorization
                      -> filter click events by link/time/humanOnly
                 -> aggregate raw events
       -> JSON response DTO
```

Các nút trong sơ đồ là điểm vào để theo dõi chi tiết: [`Redirect`](../internal/app/handler/link_handler.go#L346), [`captureClickEvent`](../internal/app/handler/link_handler.go#L61), [`RecordRedirect`](../internal/app/repository/analytics_repository.go#L134), [`analyticsHandler.query`](../internal/app/handler/analytics_handler.go#L28), [`analyticsService`](../internal/app/service/analytics_service.go#L57), [`analyticsBase`](../internal/app/repository/analytics_repository.go#L22).
