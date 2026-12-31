# Flow chi tiết: Links và Customer Analytics

Tài liệu mô tả **code hiện tại trong working tree**, không phải thiết kế dự kiến.
Phần A nói riêng về **Links**, phần B nói riêng về **Analytics**; chúng gặp nhau
khi redirect tạo click event. Tag được giải thích trong Links vì gắn với link,
còn tag breakdown được giải thích trong Analytics.

Mỗi liên kết tên hàm, kiểu hoặc biến đưa đến dòng khai báo/sử dụng trong source.
Các bước nhỏ theo thứ tự thực thi giải thích các lệnh và nhánh liên quan; dấu
ngoặc, import và comment Swagger không được tách thành một bước nghiệp vụ riêng.
`#L...` phụ thuộc số dòng hiện tại, cần cập nhật khi source thay đổi.

## 0. Cách đọc flow và các thành phần chung

```mermaid
flowchart LR
    Browser[Client / Browser] --> Router[Gin Router]
    Router --> Auth[JWT middleware nếu route protected]
    Auth --> Handler[Handler: HTTP / validate]
    Router -->|redirect public| Handler
    Handler --> Service[Service: quy tắc ứng dụng]
    Service --> Repo[Repository: GORM]
    Repo --> DB[(PostgreSQL)]
    Handler -. ghi click bất đồng bộ .-> Repo
```

| Thành phần | Nơi khai báo | Trách nhiệm và lý do |
|---|---|---|
| Điểm khởi động | [`main`](../cmd/api/main.go#L29) | Tạo DB, migrate, lắp các lớp, cấu hình router và chạy server. |
| Router | [`Server.routes`](../internal/server/server.go#L58) | Ánh xạ method/path sang handler và gắn middleware. |
| HTTP Links | [`LinkHandler`](../internal/app/handler/link_handler.go#L23) | Bind request, chuyển lỗi domain thành status và trả JSON/redirect. |
| Nghiệp vụ Links | [`LinkService`](../internal/app/service/link_service.go#L68) | TTL, sinh code, chuẩn hóa tìm kiếm và quy tắc update. |
| Lưu Links | [`LinkRepository`](../internal/app/service/link_service.go#L75) và [`shortLinkRepository`](../internal/app/repository/repository.go#L22) | Tách service khỏi GORM và thực thi câu DB. |
| HTTP Analytics | [`AnalyticsHandler`](../internal/app/handler/analytics_handler.go#L15) | Parse filter, gọi service/repository chi tiết, serialize response. |
| Nghiệp vụ Analytics | [`AnalyticsService`](../internal/app/service/analytics_service.go#L61) | Đặc biệt xử lý interval và bổ sung time bucket trống. |
| Lưu/đọc Analytics | [`analyticsRepository`](../internal/app/repository/analytics_repository.go#L14) | Transaction ghi click, query raw event và tag. |
| Domain/schema | [`ShortLink`](../internal/app/model/model.go#L33), [`LinkClickEvent`](../internal/app/model/model.go#L50), [`LinkDailyMetric`](../internal/app/model/model.go#L78), [`LinkUniqueVisitor`](../internal/app/model/model.go#L89), [`LinkTag`](../internal/app/model/model.go#L97) | Struct vừa mô tả dữ liệu ứng dụng vừa có GORM/JSON tag. |

### 0.1 Khởi động: từ cấu hình tới HTTP server

1. [`databaseURL`](../cmd/api/main.go#L30) lấy từ environment qua
   [`env`](../cmd/api/main.go#L87); [`db` và `err`](../cmd/api/main.go#L31)
   nhận kết quả GORM mở PostgreSQL. `err != nil` làm process dừng, tránh báo
   server sẵn sàng khi không khởi tạo được DB.
2. [`db.AutoMigrate`](../cmd/api/main.go#L35) đăng ký user, short link,
   revoked token, event, daily metric, visitor và tag. Đây là tạo/cập nhật
   schema lúc startup, **không** phải seed dữ liệu; production thường cần
   quy trình migration có kiểm soát riêng.
3. [`jwt`](../cmd/api/main.go#L46) được load từ cấu hình. Các biến
   [`userRepository`, `revokedRepository`, `linkRepository`, `analyticsRepository`](../cmd/api/main.go#L51)
   dùng cùng `db`; [`userService`, `linkService`, `analyticsService`](../cmd/api/main.go#L55)
   nhận repository tương ứng. Đây là dependency injection: nghiệp vụ dựa vào
   interface thay vì tự mở DB.
4. [`ValidatePublicBaseURL`](../internal/app/handler/link_handler.go#L58) kiểm
   tra cấu hình URL public: rỗng được phép, nếu có phải là URL HTTP(S) tuyệt
   đối, có host, không userinfo/query/fragment. Không dùng Host header request
   để tự suy ra URL response. Sau đó
   [`userHandler`, `linkHandler`, `analyticsHandler`](../cmd/api/main.go#L61)
   nhận service; `analyticsRepository` được truyền cho link handler như
   [`ClickRecorder`](../internal/app/service/link_service.go#L82).
5. [`port`, `apiServer`, `proxies`](../cmd/api/main.go#L65) chọn port và cấu
   hình `TRUSTED_PROXIES` dạng danh sách IP/CIDR phân cách bằng dấu phẩy.
   [`Server.New`](../internal/server/server.go#L28) mặc định
   `SetTrustedProxies(nil)`; chỉ tin forwarded headers từ proxy được cấu hình.
   Đặt sai proxy có thể khiến IP visitor sai hoặc bị giả.
6. [`httpServer`](../cmd/api/main.go#L76) gắn router, đặt
   `ReadHeaderTimeout = 5s` rồi gọi `ListenAndServe`. Không suy ra từ đây rằng
   đã có graceful shutdown hay hàng đợi event bền vững.

### 0.2 Authentication dùng chung

[`requireAuth`](../internal/server/server.go#L99) lấy header và gọi
[`authenticate`](../internal/server/server.go#L105):

1. [`prefix`](../internal/server/server.go#L106) yêu cầu `Bearer `; thiếu
   prefix hoặc [`claims`, `err`](../internal/server/server.go#L111) không hợp lệ
   trả 401. Route redirect public không đi qua middleware này.
2. [`revoked`, `err`](../internal/server/server.go#L116) kiểm tra JTI; lỗi DB
   trả 500, token bị thu hồi trả 401. Việc này ngăn token logout vẫn được dùng.
3. [`role`, `err`](../internal/server/server.go#L125) đọc role hiện tại theo
   user ID; không tìm thấy user trả 401, lỗi khác 500.
4. [`c.Set`](../internal/server/server.go#L134) lưu user ID, role, claims vào
   Gin context rồi `c.Next()`. Handler lấy identity từ context thay vì tin ID
   do client truyền. Analytics repository vẫn kiểm tra owner/admin sau đó.

---

# PHẦN A — LINKS

## A1. Danh mục route và hợp đồng

Các route được đăng ký tại [`Server.routes`](../internal/server/server.go#L58).
Các trạng thái dưới đây nói về handler tương ứng; middleware protected còn có
thể trả 401 hoặc lỗi DB khi xác thực. Các route tag chỉ được đăng ký khi
`analyticsHandler` khác `nil`.

| Chức năng | Method/path | Auth | Handler |
|---|---|---|---|
| Tạo link | `POST /v1/links/shorten` | Có | [`Create`](../internal/app/handler/link_handler.go#L339) |
| Tìm/list | `GET /v1/links` | Có | [`Search`](../internal/app/handler/link_handler.go#L387) |
| Chuyển hướng | `GET /r/:code` và `GET /v1/links/redirect/:code` | Không | [`Redirect`](../internal/app/handler/link_handler.go#L426) |
| Đổi code/label | `PUT /v1/links/:code` | Có, owner | [`Update`](../internal/app/handler/link_handler.go#L480) |
| Xem/thêm tag | `GET/POST /v1/links/:code/tags` | Có | [`ListTags`](../internal/app/handler/analytics_handler.go#L331), [`CreateTag`](../internal/app/handler/analytics_handler.go#L392) |
| Sửa/xóa tag | `PUT/DELETE /v1/links/:code/tags/:tagId` | Có, owner | [`UpdateTag`](../internal/app/handler/analytics_handler.go#L408), [`DeleteTag`](../internal/app/handler/analytics_handler.go#L420) |

Không có API xóa/vô hiệu link, đổi URL đích hay gia hạn qua update hiện tại.
Create không trả token. Không nên coi các chức năng chưa có này là đã tồn tại.

## A2. Model và biến dùng chung của Links

### A2.1 [`ShortLink`](../internal/app/model/model.go#L33)

| Field trực tiếp trong source | Ý nghĩa và tác dụng |
|---|---|
| [`ID`](../internal/app/model/model.go#L34) | UUID primary key, ID nội bộ ổn định; được các event/tag tham chiếu. |
| [`UserID`, `User`](../internal/app/model/model.go#L35) | ID owner có index và association tới user; `User` không serialize JSON. |
| [`Code`](../internal/app/model/model.go#L37) | Mã public, unique index, tối đa 64 ký tự trong schema. |
| [`OriginalURL`](../internal/app/model/model.go#L38) | Đích redirect và nguồn UTM hiện tại. |
| [`Label`](../internal/app/model/model.go#L39) | Nhãn tùy chọn để nhận diện/tìm kiếm. |
| [`IsCustom`](../internal/app/model/model.go#L40) | Cho biết code được chủ động đặt/sửa. |
| [`CreatedAt`, `ExpiresAt`](../internal/app/model/model.go#L41) | Thời điểm tạo và hết hạn; expires có index. |

[`ShortLink.BeforeCreate`](../internal/app/model/model.go#L105) chỉ tạo UUID
khi `ID` rỗng; giữ ID đã cung cấp. Hook tương tự ở
[`LinkClickEvent.BeforeCreate`](../internal/app/model/model.go#L112) và
[`LinkTag.BeforeCreate`](../internal/app/model/model.go#L119).

### A2.2 Request, input và lỗi

- [`createLinkRequest`](../internal/app/handler/link_handler.go#L30):
  [`URL`](../internal/app/handler/link_handler.go#L31) bắt buộc và qua validator
  `url`; [`ExpireTime`](../internal/app/handler/link_handler.go#L32) là giây,
  0–604800; [`Label`](../internal/app/handler/link_handler.go#L33) tối đa
  100; [`CustomCode`](../internal/app/handler/link_handler.go#L34) tối đa 64.
  URL validator hiện không được mô tả ở đây như một chính sách chỉ HTTP(S).
- [`updateLinkRequest`](../internal/app/handler/link_handler.go#L37) có
  [`Code`](../internal/app/handler/link_handler.go#L38) và con trỏ
  [`Label`](../internal/app/handler/link_handler.go#L39). Con trỏ phân biệt
  không gửi label với gửi chuỗi rỗng để xóa nhãn.
- [`linkSearchRequest`](../internal/app/handler/link_handler.go#L42):
  [`Page`](../internal/app/handler/link_handler.go#L43) tối thiểu 1 khi khác 0;
  [`PageSize`](../internal/app/handler/link_handler.go#L44) 1–100 khi khác 0;
  [`Code`, `Label`, `URL`](../internal/app/handler/link_handler.go#L45)
  là filter; [`TagKey`, `TagValue`](../internal/app/handler/link_handler.go#L48)
  tìm tag chính xác.
- [`CreateLinkInput`](../internal/app/service/link_service.go#L31),
  [`LinkSearchInput`](../internal/app/service/link_service.go#L39),
  [`UpdateLinkInput`](../internal/app/service/link_service.go#L63) là dữ liệu
  truyền giữa handler/service. [`LinkPagination`](../internal/app/service/link_service.go#L51)
  trả page, pageSize, total, totalPages; [`LinkSearchResult`](../internal/app/service/link_service.go#L58)
  ghép data và pagination.
- [`defaultLinkTTL`, `defaultCodeLength`, `maxCodeGenerationAttempts`](../internal/app/service/link_service.go#L15)
  lần lượt là 1 giờ, 7 ký tự, tối đa 10 lần cho mã tự sinh.
  [`validCustomCode`, `codeAlphabet`](../internal/app/service/link_service.go#L21)
  quy định regex custom `[a-zA-Z0-9_-]{1,64}` và alphabet sinh mã.
  Các [`Err...`](../internal/app/service/link_service.go#L24) giúp handler
  phân biệt dữ liệu sai, trùng code và không tìm thấy.

## A3. Tạo link — `POST /v1/links/shorten`

```mermaid
sequenceDiagram
    participant C as Client
    participant H as Link handler
    participant S as Link service
    participant R as Link repository
    participant D as PostgreSQL
    C->>H: JSON + Bearer token
    H->>H: bind/validate
    H->>S: CreateLinkInput + userID
    S->>S: TTL, custom code hoặc sinh ngẫu nhiên
    S->>R: Create(shortLink)
    R->>D: INSERT
    D-->>R: row / unique error
    R-->>S: result
    S-->>H: link / error
    H-->>C: 200 + code, shortPath, shortUrl, expiry
```

### Handler: [`linkHandler.Create`](../internal/app/handler/link_handler.go#L339)

1. [`input`, `err`](../internal/app/handler/link_handler.go#L340):
   `ShouldBindJSON` bind và chạy tag validation; lỗi → 400, không gọi service.
2. [`link`, `err`](../internal/app/handler/link_handler.go#L345): tạo
   `CreateLinkInput`; `UserID` lấy từ auth context, `ExpireTime` nhân
   `time.Second`, còn `URL`, `Label`, `CustomCode` lấy từ body.
3. [`ErrInvalidCustomCode`](../internal/app/handler/link_handler.go#L349) → 400;
   [`ErrShortLinkCodeAlreadyExists`](../internal/app/handler/link_handler.go#L353)
   → 409; lỗi khác → 500. Client có thể phân biệt code không hợp lệ và code bị
   chiếm.
4. [`shortPath`, `baseURL`](../internal/app/handler/link_handler.go#L361):
   `shortPath = /r/{code}`; base lấy `PUBLIC_BASE_URL`, bỏ dấu `/` cuối.
   [`JSON 200`](../internal/app/handler/link_handler.go#L363) trả `code`,
   `label`, `shortPath`, `shortUrl = baseURL + shortPath`, `originalUrl`,
   `createdAt`, `expiresAt`. Nếu base rỗng thì `shortUrl` là đường dẫn tương đối.

Ví dụ body: `{"url":"https://example.com","expireTime":3600,"label":"demo","customCode":"demo"}`.
Đây là ví dụ input, không khẳng định code `demo` còn trống.

### Service: [`linkService.Create`](../internal/app/service/link_service.go#L94)

1. [`ttl`](../internal/app/service/link_service.go#L95) khởi tạo 1 giờ; nếu
   `input.ExpireTime > 0`, dùng duration đó. **0 hoặc bỏ trống không có nghĩa
   vô thời hạn**. Giới hạn 7 ngày nằm ở HTTP request validator, không phải
   validation độc lập trong service.
2. [`custom`](../internal/app/service/link_service.go#L99) là custom code có
   khác rỗng; kiểm tra [`validCustomCode`](../internal/app/service/link_service.go#L100),
   sai trả `ErrInvalidCustomCode`.
3. [`attempts`](../internal/app/service/link_service.go#L103) là 1 với custom
   và 10 với mã tự sinh. [`attempt`, `code`, `err`](../internal/app/service/link_service.go#L109)
   điều khiển vòng lặp và gọi `generateCode` khi không có custom code.
4. [`link`](../internal/app/service/link_service.go#L118) chứa owner, code,
   URL, label, `IsCustom` và `ExpiresAt = time.Now().Add(ttl)`.
5. [`s.links.Create`](../internal/app/service/link_service.go#L126): chỉ retry
   khi **mã tự sinh** bị unique collision. Custom collision hoặc lỗi khác được
   trả ngay; hết lượt trả `ErrCodeGenerationFailed`.

[`generateCode`](../internal/app/service/link_service.go#L188):
[`code`](../internal/app/service/link_service.go#L189) là byte slice độ dài
được yêu cầu; mỗi vòng lấy [`index`, `err`](../internal/app/service/link_service.go#L191)
từ nguồn ngẫu nhiên và ghi một ký tự trong `codeAlphabet`; lỗi được trả lên,
không âm thầm tạo mã rỗng.

### Repository: [`shortLinkRepository.Create`](../internal/app/repository/short_link_repository.go#L12)

[`err`](../internal/app/repository/short_link_repository.go#L13) nhận lỗi
`db.WithContext(ctx).Create(link)`. [`isUniqueViolation`](../internal/app/repository/repository.go#L14)
nhận biết lỗi unique GORM/PostgreSQL `23505` và chuyển thành lỗi domain code
đã tồn tại; các lỗi khác được giữ nguyên. Unique constraint ở DB xử lý cả
trường hợp hai request cùng chọn một code.

## A4. Tìm link — `GET /v1/links`

```text
auth → bind page/pageSize/filter → service defaults/trim
     → repository scope owner/admin → COUNT → ORDER/LIMIT/OFFSET → JSON
```

### Handler: [`linkHandler.Search`](../internal/app/handler/link_handler.go#L387)

1. [`input`](../internal/app/handler/link_handler.go#L388) bind query;
   validation fail → 400. `Page = 0` thành 1 và `PageSize = 0` thành 20.
2. [`maxInt`](../internal/app/handler/link_handler.go#L399) kiểm tra nhân
   `(page-1)*pageSize` không vượt `int`; quá lớn → 400.
3. [`result`, `err`](../internal/app/handler/link_handler.go#L404) nhận
   kết quả service, kèm user ID và role từ context; lỗi → 500, thành công → 200.

### Service và repository

- [`linkService.Search`](../internal/app/service/link_service.go#L137) cũng
  áp defaults 1/20, trim `Code`, `Label`, `URL`, `TagKey`, `TagValue`, giữ
  `UserID`/`Role`; [`totalPages`](../internal/app/service/link_service.go#L153)
  bằng phép chia làm tròn lên, hoặc 0 khi total 0.
- [`shortLinkRepository.Search`](../internal/app/repository/short_link_repository.go#L32):
  [`base`](../internal/app/repository/short_link_repository.go#L33) bắt đầu từ
  `short_links`; user thường thêm `user_id = ?`, admin không thêm điều kiện đó.
  [`Code`, `Label`, `URL`](../internal/app/repository/short_link_repository.go#L37)
  dùng `ILIKE %...%` không phân biệt hoa/thường; `%` và `_` trong input có
  ý nghĩa wildcard SQL, không được escape ở code hiện tại.
- [`tags`](../internal/app/repository/short_link_repository.go#L47) là subquery
  `EXISTS`: `tagKey`/`tagValue` được so chính xác; nếu cùng truyền, một row tag
  phải thỏa cả hai. `EXISTS` tránh nhân bản link khi có nhiều tag.
- [`total`, `links`](../internal/app/repository/short_link_repository.go#L57):
  `COUNT` trước phân trang; `created_at DESC, id DESC` tạo thứ tự ổn định hơn
  khi thời gian tạo trùng; `LIMIT`/`OFFSET` chọn trang. Hai query không tạo
  snapshot transaction chung nên dữ liệu concurrent có thể thay đổi giữa chúng.

## A5. Redirect — `GET /r/:code`

```mermaid
sequenceDiagram
    participant C as Người mở link
    participant H as Handler
    participant S as Service
    participant D as PostgreSQL
    C->>H: GET /r/:code
    H->>S: Redirect(code)
    S->>D: lookup code
    D-->>H: link / not found / error
    H->>H: kiểm tra expiresAt, no-store
    par nếu còn capture slot
        H-->>D: goroutine RecordRedirect(event)
    and response
        H-->>C: 302 Location: originalURL
    end
```

### Lookup và kiểm tra hạn

1. [`code`](../internal/app/handler/link_handler.go#L427) lấy từ path; rỗng
   → 400. [`link`, `err`](../internal/app/handler/link_handler.go#L432) gọi
   [`linkService.Redirect`](../internal/app/service/link_service.go#L162), hàm
   chỉ chuyển tiếp đến [`GetByCode`](../internal/app/repository/short_link_repository.go#L20).
2. Repository chạy `WHERE code = ?`, `First`; record không tồn tại đổi thành
   `ErrUrlDoesNotExist`, các lỗi DB khác trả nguyên. Handler map tương ứng
   404 hoặc 500.
3. [`link.ExpiresAt`](../internal/app/handler/link_handler.go#L441): nếu khác
   zero và `time.Now().After(expiresAt)` trả 404; không tạo event.
   [`Cache-Control: no-store`](../internal/app/handler/link_handler.go#L445)
   yêu cầu client/proxy không lưu redirect để tránh giữ redirect sau khi hết hạn.

### Tạo event và trả 302

4. [`h.clickRecorder`](../internal/app/handler/link_handler.go#L446) có thể
   `nil` nếu handler được tạo không có recorder. Nếu có, [`event`](../internal/app/handler/link_handler.go#L447)
   được tạo **đồng bộ trong request** qua `captureClickEventWithIP`, IP lấy từ
   `c.ClientIP()`. Việc phân loại/parse event vẫn mất CPU trước response.
5. [`h.captureSlots`](../internal/app/handler/link_handler.go#L449) là channel
   buffer 256 slot của từng handler instance. `select` gửi token không chờ;
   nếu đầy, nhánh `default` log drop rồi vẫn redirect. Đây là giới hạn số
   capture đang chạy, **không phải queue bền vững hay backpressure HTTP**.
6. [`baseContext`](../internal/app/handler/link_handler.go#L450) dùng
   `context.WithoutCancel` để context không bị hủy chỉ vì request kết thúc.
   [`go func`](../internal/app/handler/link_handler.go#L451) chạy thao tác DB
   độc lập với response; `defer` trả slot, [`captureContext`, `cancel`](../internal/app/handler/link_handler.go#L453)
   đặt timeout 10 giây và hủy khi xong.
7. [`RecordRedirect`](../internal/app/handler/link_handler.go#L455) ghi event;
   lỗi được log. [`c.Redirect`](../internal/app/handler/link_handler.go#L463)
   trả 302 tới URL đích mà **không đợi** transaction analytics hoàn tất.

**Vì sao goroutine?** Người mở link không cần đợi thêm insert visitor, event và
upsert daily metric trước khi nhận 302, giúp giảm phần latency phụ thuộc DB
analytics. **Đổi lại:** crash/restart, timeout, lỗi DB hoặc hết slot có thể
làm mất event; log không tự phục hồi dữ liệu. 302 không chứng minh đã ghi click.
Lookup link vẫn cần DB và phải hoàn tất trước 302. Không có retry/durable queue.

## A6. Update — `PUT /v1/links/:code`

1. [`linkHandler.Update`](../internal/app/handler/link_handler.go#L480) bind
   [`input`](../internal/app/handler/link_handler.go#L481); body không hợp lệ
   hoặc không có code và label → 400.
2. Handler truyền `currentCode`, user ID từ context và
   [`UpdateLinkInput`](../internal/app/service/link_service.go#L63) sang
   [`linkService.Update`](../internal/app/service/link_service.go#L166).
3. [`updates`](../internal/app/service/link_service.go#L167) là map:
   code khác rỗng phải qua regex, sau đó set `code` và `is_custom = true`;
   `Label != nil` thì set label kể cả chuỗi rỗng. Map cho phép GORM update giá
   trị zero.
4. [`found`, `err`](../internal/app/service/link_service.go#L178) nhận từ
   [`shortLinkRepository.Update`](../internal/app/repository/short_link_repository.go#L68):
   `WHERE code = ? AND user_id = ?`, vì vậy **kể cả admin** chỉ update link
   thuộc user ID của mình trong flow này. Unique collision → 409, không tìm
   thấy/không sở hữu → 404, invalid code → 400, lỗi khác → 500, thành công 200.
   Sau đổi code, route lookup dùng code mới; code cũ không được giữ làm alias.

## A7. Tag CRUD

Tag có thể dùng trong search và breakdown nhưng **không phải UTM**: tag được
owner gắn vào link; UTM được parse từ URL đích.

### Model và quyền

[`LinkTag`](../internal/app/model/model.go#L97) gồm
[`ID`](../internal/app/model/model.go#L98),
[`ShortLinkID`](../internal/app/model/model.go#L99),
[`Key`](../internal/app/model/model.go#L100),
[`Value`](../internal/app/model/model.go#L101),
[`CreatedAt`](../internal/app/model/model.go#L102). Unique composite
`(short_link_id,key,value)` cho phép nhiều value cùng key nhưng không trùng cả
bộ ba.

[`tagQuery`](../internal/app/handler/analytics_handler.go#L318) đóng gói code,
user ID, role. [`detailLink`](../internal/app/repository/analytics_details.go#L12)
lookup theo code; với `write=false`, owner hoặc admin được đọc; với
`write=true`, **chỉ owner** được ghi kể cả role admin. Không tồn tại/không có
quyền đều map 404.

### Từng thao tác

| Thao tác | Flow từng bước và lý do |
|---|---|
| List | [`ListTags handler`](../internal/app/handler/analytics_handler.go#L331) kiểm `hasDetails`, gọi [`ListTags repository`](../internal/app/repository/analytics_details.go#L65), `detailLink(..., false)`, `WHERE short_link_id`, sort key/value/id, trả `{"data":[...]}`. |
| Create | [`CreateTag`](../internal/app/handler/analytics_handler.go#L392) gọi [`saveTag`](../internal/app/handler/analytics_handler.go#L348) với `update=false`. [`input`](../internal/app/handler/analytics_handler.go#L352) bind [`analyticsTagRequest`](../internal/app/handler/analytics_handler.go#L343), key/value bắt buộc, giới hạn 64/255, không chỉ có khoảng trắng; trim rồi gọi [`CreateTag repository`](../internal/app/repository/analytics_details.go#L75). Duplicate → 409, thành công → 201. |
| Update | [`UpdateTag`](../internal/app/handler/analytics_handler.go#L408) dùng cùng `saveTag` với `update=true`; `tagId` phải parse UUID, gọi [`UpdateTag repository`](../internal/app/repository/analytics_details.go#L90), filter cả ID và link ID; duplicate → 409, thiếu tag → 404, thành công → 200 và row đã đọc lại. |
| Delete | [`DeleteTag handler`](../internal/app/handler/analytics_handler.go#L420) xác thực UUID, gọi [`DeleteTag repository`](../internal/app/repository/analytics_details.go#L116); xóa theo tag ID **và** link ID, không có row → 404, thành công → 204. |

[`hasDetails`](../internal/app/handler/analytics_handler.go#L245) trả 503 khi
repository chi tiết chưa được tiêm. [`analyticsError`](../internal/app/handler/analytics_handler.go#L228)
map lỗi domain sang HTTP; các lỗi khác trả 500. Lưu ý `UpdateTag` thực hiện
UPDATE rồi SELECT, không phải một snapshot giao dịch bao trùm cả hai lệnh.

---

# PHẦN B — CUSTOMER ANALYTICS

## B1. Sơ đồ tổng quát ghi và đọc

```mermaid
flowchart TD
    A[Redirect hợp lệ] --> E[Tạo event: IP, UA, referrer, UTM]
    E --> Slot{Còn capture slot?}
    Slot -->|không| Drop[Log drop; vẫn 302]
    Slot -->|có| G[Goroutine: timeout 10s]
    G --> TX[DB transaction]
    TX --> V[Visitor per link + hash + UTC day]
    V --> R[Insert raw click event]
    R --> M[Upsert daily metric]
    Q[Analytics request + auth] --> F[Validate query và quyền owner/admin]
    F --> Raw[Query raw events]
    Raw --> Resp[Overview / time-series / dimensions / events]
    Tags[Tag hiện tại] --> TB[Tag breakdown kết hợp raw events]
```

**Ba dạng số liệu không đồng nhất:**

| Dữ liệu | Key / ý nghĩa | Cách dùng thực tế |
|---|---|---|
| [`LinkClickEvent`](../internal/app/model/model.go#L50) | Mỗi transaction ghi thành công có một raw event. | Nguồn đọc overview, time-series, dimension và event list. |
| [`LinkUniqueVisitor`](../internal/app/model/model.go#L89) | Tối đa một row cho `(short_link_id, visitor_hash, seen_date)` với date UTC. | Dedup daily; không phải danh tính người thật. |
| [`LinkDailyMetric`](../internal/app/model/model.go#L78) | Một row `(short_link_id,date)` với tổng theo ngày UTC. | Được cập nhật khi ghi; các route analytics hiện **không** dùng làm read model. |

Đối soát raw/metric khớp không chứng minh không mất redirect trước khi ghi.
Unique theo từng ngày không thể cộng để ra unique theo nhiều ngày: một visitor
quay lại hai ngày tạo 2 daily unique nhưng overview range-distinct có thể là 1.

## B2. Thu thập event trước khi ghi

### B2.1 [`captureClickEventWithIP`](../internal/app/handler/link_handler.go#L81)

1. Input [`request`, `link`, `ip`](../internal/app/handler/link_handler.go#L81)
   là HTTP request, link đã resolve, địa chỉ đã chọn. Redirect dùng
   `c.ClientIP()`; wrapper [`captureClickEvent`](../internal/app/handler/link_handler.go#L77)
   dùng [`requestIP`](../internal/app/handler/link_handler.go#L119) từ
   `RemoteAddr`, không phải đường gọi redirect hiện tại.
2. [`userAgent`, `referrer`, `referrerHost`](../internal/app/handler/link_handler.go#L82)
   lấy UA, `Referer`, parse hostname và lowercase nếu parse được.
3. [`isHuman`, `botCategory`](../internal/app/handler/link_handler.go#L89)
   lấy từ bot classifier; [`deviceType`, `operatingSystem`, `osVersion`,
   `browser`, `browserVersion`](../internal/app/handler/link_handler.go#L90)
   từ UA parser; [`source`, `medium`, `campaign`, `term`, `content`](../internal/app/handler/link_handler.go#L91)
   lấy từ `link.OriginalURL`.
4. [`LinkClickEvent` literal](../internal/app/handler/link_handler.go#L93)
   gắn link ID, `ClickedAt = time.Now().UTC()`, visitor hash, classification,
   referrer đã sanitize, channel, UTM, device, in-app. `CountryCode`, `Region`,
   `City` đều là chuỗi rỗng: **chưa có GeoIP**.

### B2.2 Visitor và IP

- [`requestIP`](../internal/app/handler/link_handler.go#L119) tách host khỏi
  `RemoteAddr` nếu có host:port, nếu không trả nguyên chuỗi; không tự đọc
  forwarded headers.
- [`hashVisitor`](../internal/app/handler/link_handler.go#L126):
  [`secret`](../internal/app/handler/link_handler.go#L127) lấy từ
  `VISITOR_HASH_SECRET`, nếu rỗng dùng fallback development trong code;
  [`mac`](../internal/app/handler/link_handler.go#L131) nhận IP, UA và link ID
  nối bằng `|`, sau đó [`hexEncode`](../internal/app/handler/link_handler.go#L136)
  chuyển bytes thành hex lowercase. Secret cần ổn định và được cấu hình ở môi
  trường thật; đổi secret làm cùng client có hash khác trước.
- [`encoded`, `i`, `b`, `digits`](../internal/app/handler/link_handler.go#L137)
  trong `hexEncode` lần lượt là buffer, index, byte đầu vào và bảng ký tự hex;
  mỗi byte tạo hai ký tự. Không trả raw IP hoặc UA trong visitor hash.
- Đây là định danh **ước lượng theo link**, không phải một người thật: NAT,
  proxy, UA giống nhau gộp nhiều người; thay IP/UA có thể tách cùng người.

### B2.3 Bot, UA, referrer và channel

| Hàm/biến | Dòng xử lý và lý do / giới hạn |
|---|---|
| [`classifyBot`](../internal/app/handler/link_handler.go#L146), [`ua`, `botRules`, `rule`](../internal/app/handler/link_handler.go#L147) | Lowercase; duyệt substring có thứ tự cho preview, search-indexer, monitor, seo-indexer, scanner. Match → `false, category`; sau đó substring `bot/crawler/spider` → crawler; còn lại `true, ""`. Đây là heuristic, không chứng minh human/bot thật. |
| [`parseUserAgent`](../internal/app/handler/link_handler.go#L179) | `deviceType` ban đầu `unknown`; nhận diện tablet trước mobile; OS nhận iOS/Android/Windows/macOS/Linux; OS desktop khi device chưa rõ. Browser ưu tiên Edge, Opera, Chrome, Safari, Firefox rồi `Unknown`. |
| [`patterns`](../internal/app/handler/link_handler.go#L227), [`versionPatterns`](../internal/app/handler/link_handler.go#L237), [`userAgentVersion`](../internal/app/handler/link_handler.go#L248) | Map browser tới regex đã compile; `match[1]` là version, không match trả rỗng. Android/iOS/Windows có trích OS version; không phải parser đầy đủ. |
| [`isInAppBrowser`](../internal/app/handler/link_handler.go#L256), [`signature`](../internal/app/handler/link_handler.go#L258) | Duyệt các chuỗi Instagram/Facebook/Twitter/Line/TikTok/WebView; chỉ là heuristic. |
| [`parseUTM`](../internal/app/handler/link_handler.go#L266), [`parsed`, `err`, `query`](../internal/app/handler/link_handler.go#L267) | Parse URL đích; lỗi trả 5 chuỗi rỗng; lấy 5 key UTM từ query của URL **đích**, không phải query trên request short link. |
| [`sanitizedReferrer`](../internal/app/handler/link_handler.go#L275) | Parse rồi bỏ query, fragment, userinfo trước khi ghi `Referrer`; không đồng nghĩa đã loại toàn bộ thông tin nhạy cảm trong path. |
| [`classifyAttribution`](../internal/app/handler/link_handler.go#L312) | Ưu tiên `utm_medium`: cpc/ppc/paid/paidsearch → paid; email → email; social/social-media → social; organic → search. Còn lại gọi `classifyChannel`. |
| [`classifyChannel`](../internal/app/handler/link_handler.go#L286), [`social`, `email`, `search`, `host`](../internal/app/handler/link_handler.go#L291) | Host rỗng → direct; match đúng host/subdomain trong danh sách → social/email/search; còn lại → website. Direct không chứng minh người dùng gõ URL. UTM có thể chi phối kết quả dù host khác. |

## B3. Transaction ghi click — [`RecordRedirect`](../internal/app/repository/analytics_repository.go#L172)

```mermaid
sequenceDiagram
    participant G as Goroutine capture
    participant R as Analytics repository
    participant D as PostgreSQL
    G->>R: RecordRedirect(event)
    R->>D: BEGIN
    R->>D: INSERT visitor ON CONFLICT DO NOTHING
    alt visitor đã có
        R->>D: UPDATE first=min, last=max
    end
    R->>D: INSERT event(is_unique)
    R->>D: UPSERT daily metric
    alt mọi lệnh thành công
        D-->>R: COMMIT
    else có lỗi
        D-->>R: ROLLBACK
    end
```

1. [`seenDate`](../internal/app/repository/analytics_repository.go#L173) lấy
   năm/tháng/ngày từ `event.ClickedAt.UTC()` và tạo midnight UTC.
2. [`visitor`](../internal/app/repository/analytics_repository.go#L174) gồm
   link ID, hash, date và first/last cùng bằng thời điểm event.
3. [`tx`](../internal/app/repository/analytics_repository.go#L182) là GORM
   transaction với context. Mọi bước sau dùng cùng transaction; lỗi trả ra
   rollback, không để event và aggregate commit riêng.
4. [`result`](../internal/app/repository/analytics_repository.go#L183) insert
   visitor `ON CONFLICT DO NOTHING`. `result.Error` → rollback;
   [`event.IsUnique`](../internal/app/repository/analytics_repository.go#L187)
   là `RowsAffected == 1`. Unique chỉ có nghĩa visitor đầu tiên **trong ngày
   UTC của link** theo thứ tự insert thắng, không phải unique toàn lịch sử.
5. Nếu visitor đã có, [`Updates`](../internal/app/repository/analytics_repository.go#L191)
   dùng `LEAST(first_seen_at, clicked_at)`, `GREATEST(last_seen_at, clicked_at)`,
   giữ biên đúng ngay cả khi các event cùng ngày hoàn thành không theo thứ tự.
6. [`tx.Create(event)`](../internal/app/repository/analytics_repository.go#L199)
   ghi raw event, kể cả click lặp. Event ID rỗng được GORM hook tạo UUID.
7. [`humanDelta`, `botDelta`, `uniqueDelta`](../internal/app/repository/analytics_repository.go#L203)
   bắt đầu 0; tùy `event.IsHuman` tăng một trong human/bot; nếu
   `event.IsUnique`, unique delta = 1.
8. [`metric`](../internal/app/repository/analytics_repository.go#L215) đặt
   total 1, các delta tương ứng, first click là timestamp event.
   [`OnConflict`](../internal/app/repository/analytics_repository.go#L224)
   theo `(short_link_id,date)` cộng các counters, giữ thời điểm click sớm nhất
   bằng `LEAST`; `updated_at = event.ClickedAt`. `updated_at` không dùng
   `GREATEST`, vì vậy event hoàn tất lệch thứ tự có thể làm timestamp này lùi.
9. Khi mọi lệnh thành công, GORM commit; nếu lỗi, `RecordRedirect` trả lỗi cho
   goroutine để log. Constraint DB xử lý cạnh tranh giữa nhiều process, không
   chỉ giữa goroutine của một instance.

## B4. Các model Analytics — từng field

### B4.1 [`LinkClickEvent`](../internal/app/model/model.go#L50)

| Field được tag tới source | Ý nghĩa |
|---|---|
| [`ID`](../internal/app/model/model.go#L51) | UUID event; primary key. |
| [`ShortLinkID`](../internal/app/model/model.go#L52) | Link liên quan; tham gia composite index. |
| [`ClickedAt`](../internal/app/model/model.go#L53) | Timestamp click UTC, dùng filter và bucket. |
| [`VisitorHash`](../internal/app/model/model.go#L54) | Hash dài 64; `json:"-"` không trả trong event API. |
| [`IsUnique`](../internal/app/model/model.go#L55) | Có insert visitor mới cho link/ngày UTC không. |
| [`IsHuman`](../internal/app/model/model.go#L56), [`BotCategory`](../internal/app/model/model.go#L57) | Kết quả heuristic UA, không phải nhãn chắc chắn. |
| [`Referrer`](../internal/app/model/model.go#L58) | Referrer đã bỏ query/fragment/userinfo; `json:"-"`. |
| [`ReferrerHost`](../internal/app/model/model.go#L59), [`Channel`](../internal/app/model/model.go#L60) | Host rút gọn và channel được phân loại. |
| [`UTMSource`, `UTMMedium`, `UTMCampaign`, `UTMTerm`, `UTMContent`](../internal/app/model/model.go#L61) | Năm tham số UTM đọc từ URL đích khi click. |
| [`CountryCode`, `Region`, `City`](../internal/app/model/model.go#L66) | Các trường geo; runtime capture hiện ghi rỗng. Seed có thể có giá trị. |
| [`DeviceType`, `OperatingSystem`, `OperatingSystemVersion`](../internal/app/model/model.go#L69) | Thiết bị/OS/version suy ra từ UA. |
| [`Browser`, `BrowserVersion`, `IsInAppBrowser`](../internal/app/model/model.go#L72) | Browser/version và cờ in-app heuristic. |
| [`CreatedAt`](../internal/app/model/model.go#L75) | Thời điểm GORM tạo record; khác ý nghĩa `ClickedAt`. |

### B4.2 [`LinkUniqueVisitor`](../internal/app/model/model.go#L89)

| Field | Ý nghĩa |
|---|---|
| [`ShortLinkID`, `VisitorHash`, `SeenDate`](../internal/app/model/model.go#L90) | Composite primary key; ngày UTC. |
| [`FirstSeenAt`, `LastSeenAt`](../internal/app/model/model.go#L93) | Min/max timestamp event cùng key/ngày kể từ khi cơ chế cập nhật được áp dụng. Dữ liệu cũ không tự backfill. |

### B4.3 [`LinkDailyMetric`](../internal/app/model/model.go#L78)

| Field | Ý nghĩa |
|---|---|
| [`ShortLinkID`, `Date`](../internal/app/model/model.go#L79) | Composite key link/ngày UTC. |
| [`TotalClicks`, `HumanClicks`, `BotClicks`](../internal/app/model/model.go#L81) | Counters total/human/bot; sau transaction đúng thì total = human + bot. |
| [`UniqueClicks`](../internal/app/model/model.go#L84) | Số visitor mới trong ngày, không cộng để tính range unique. |
| [`FirstClickedAt`, `UpdatedAt`](../internal/app/model/model.go#L85) | Min clickedAt và timestamp event của lần upsert gần nhất theo thứ tự thực thi. |

## B5. Route analytics và tham số dùng chung

Tất cả route sau được gắn `requireAuth` trong [`Server.routes`](../internal/server/server.go#L73)
và chỉ được đăng ký khi `analyticsHandler` khác `nil`.
Trừ tag breakdown theo owner/admin trên toàn bộ links, các route theo code
kiểm owner hoặc admin bằng [`analyticsBase`](../internal/app/repository/analytics_repository.go#L22).

| Chức năng | Method/path | Handler |
|---|---|---|
| Tổng quan | `GET /v1/links/:code/analytics/overview` | [`Overview`](../internal/app/handler/analytics_handler.go#L124) |
| Time-series | `GET /v1/links/:code/analytics/timeseries` | [`TimeSeries`](../internal/app/handler/analytics_handler.go#L144) |
| Channel | `GET /v1/links/:code/analytics/channels` | [`Channels`](../internal/app/handler/analytics_handler.go#L163) |
| UTM | `GET /v1/links/:code/analytics/utm` | [`UTM`](../internal/app/handler/analytics_handler.go#L183) |
| Geo | `GET /v1/links/:code/analytics/geo` | [`Geo`](../internal/app/handler/analytics_handler.go#L202) |
| Device | `GET /v1/links/:code/analytics/devices` | [`Devices`](../internal/app/handler/analytics_handler.go#L221) |
| Raw event có phân trang | `GET /v1/links/:code/analytics/events` | [`Events`](../internal/app/handler/analytics_handler.go#L268) |
| Tổng hợp theo tag hiện tại | `GET /v1/analytics/tags` | [`TagBreakdown`](../internal/app/handler/analytics_handler.go#L308) |

### B5.1 Parse query: [`query`](../internal/app/handler/analytics_handler.go#L43)

1. [`from`, `to`, `err`](../internal/app/handler/analytics_handler.go#L44)
   lấy từ [`analyticsRange`](../internal/app/handler/analytics_handler.go#L73).
   [`now`, `to`, `from`](../internal/app/handler/analytics_handler.go#L74) mặc
   định là UTC hiện tại và 30 ngày trước **so với now**, kể cả khi chỉ cung cấp
   một đầu khoảng.
2. Nếu query chứa [`from`](../internal/app/handler/analytics_handler.go#L77)
   hoặc [`to`](../internal/app/handler/analytics_handler.go#L84), parse RFC3339
   và chuyển UTC; sai kể cả chuỗi rỗng → 400. `from > to` → 400. Cả hai đầu
   là inclusive khi query DB.
3. [`humanOnly`](../internal/app/handler/analytics_handler.go#L48) mặc định
   `true`. Chỉ literal `true` hoặc `false` được chấp nhận; giá trị khác → 400.
4. [`dimension`](../internal/app/handler/analytics_handler.go#L55) chấp nhận
   rỗng/source/medium/campaign/term/content; sai → 400. Hàm query dùng chung
   nên tham số sai bị reject cả khi route hiện tại không phải UTM.
5. [`AnalyticsQuery`](../internal/app/service/analytics_service.go#L16) chứa:
   [`Code`](../internal/app/service/analytics_service.go#L17),
   [`UserID`, `Role`](../internal/app/service/analytics_service.go#L18),
   [`From`, `To`](../internal/app/service/analytics_service.go#L20),
   [`Interval`](../internal/app/service/analytics_service.go#L22),
   [`HumanOnly`](../internal/app/service/analytics_service.go#L23),
   [`UTMDimension`](../internal/app/service/analytics_service.go#L24).
   Identity do middleware set; code từ path; interval validate tại service.

[`serve`](../internal/app/handler/analytics_handler.go#L97) lấy
[`query`, `err`](../internal/app/handler/analytics_handler.go#L98); query lỗi
→ 400. Gọi callback [`fn`](../internal/app/handler/analytics_handler.go#L103);
lỗi domain qua `analyticsError`, thành công serialize `result` 200. Cách dùng
callback giảm lặp validation/error mapping giữa các endpoint.

### B5.2 Query cơ sở: [`analyticsBase`](../internal/app/repository/analytics_repository.go#L22)

1. [`link`, `err`](../internal/app/repository/analytics_repository.go#L23)
   lookup code; không tìm thấy → `ErrAnalyticsLinkNotFound`, lỗi DB giữ nguyên.
2. [`query.Role`, `link.UserID`, `query.UserID`](../internal/app/repository/analytics_repository.go#L31)
   cho phép owner hoặc admin. Không đủ quyền cũng dùng lỗi not-found để không
   phân biệt link không tồn tại với link không thuộc quyền.
3. [`base`](../internal/app/repository/analytics_repository.go#L35) chọn
   `link_click_events` theo link ID. Nếu `From`/`To` không zero thêm `>=`/`<=`;
   nếu `HumanOnly` thêm `is_human = true`. `WithContext(ctx)` chuyển cancellation
   của HTTP tới DB read.
4. [`analyticsError`](../internal/app/handler/analytics_handler.go#L228):
   link/tag không tìm thấy → 404; tag trùng → 409; interval/range quá lớn →
   400; lỗi khác → 500.

## B6. Overview — tổng quan

```text
Overview handler → serve/query → analyticsService.Overview
 → analyticsBase → count + distinct + first-in-range + first-ever → JSON
```

- [`Overview handler`](../internal/app/handler/analytics_handler.go#L124)
  trả object trực tiếp, không bọc `data`. [`analyticsService.Overview`](../internal/app/service/analytics_service.go#L78)
  chuyển tiếp repository.
- [`base`, `overview`](../internal/app/repository/analytics_repository.go#L49):
  sau quyền/filter, `COUNT(*)` → `TotalClicks`; count thêm `is_human = true`
  → `HumanClicks`; [`BotClicks`](../internal/app/repository/analytics_repository.go#L60)
  = total − human; `COUNT(DISTINCT visitor_hash)` → `UniqueClicks`.
  Mặc định `humanOnly=true` nên total là human và bot bằng 0 trong tập đó.
- [`first`](../internal/app/repository/analytics_repository.go#L65) lấy event
  sớm nhất **trong filter**; gán `firstClickedAt` và `firstClickInRange`, rồi
  tính [`seconds`](../internal/app/repository/analytics_repository.go#L78)
  từ link `created_at`, chỉ gán nếu không âm.
- [`allTimeQuery`, `allTime`, `earliest`](../internal/app/repository/analytics_repository.go#L83)
  copy query, bỏ `From`/`To`, giữ `HumanOnly`, quyền và link; lấy first ever và
  thời gian từ lúc link tạo. Các query chạy riêng, không dùng một transaction
  snapshot duy nhất; ghi concurrent có thể làm các chỉ số phản ánh các thời
  điểm khác nhau.
- [`AnalyticsOverview`](../internal/app/service/analytics_service.go#L27):
  [`TotalClicks`, `HumanClicks`, `BotClicks`, `UniqueClicks`](../internal/app/service/analytics_service.go#L28)
  là counts; [`FirstClickedAt`, `TimeToFirstSeconds`](../internal/app/service/analytics_service.go#L32)
  là tên cũ theo filter; [`FirstClickInRange`](../internal/app/service/analytics_service.go#L34)
  diễn đạt rõ tên cũ; [`FirstClickEver`, `TimeToFirstEverSeconds`](../internal/app/service/analytics_service.go#L35)
  là toàn lịch sử với cùng `humanOnly`. Con trỏ `omitempty` vắng khi không có.

## B7. Time-series

### Service: chuẩn hóa và điền bucket

[`analyticsService.TimeSeries`](../internal/app/service/analytics_service.go#L82):

1. `Interval == ""` → `day`; [`validAnalyticsIntervals`](../internal/app/service/analytics_service.go#L11)
   chỉ cho hour/day/week, khác → `ErrInvalidAnalyticsInterval`.
2. [`start`, `end`, `step`](../internal/app/service/analytics_service.go#L89)
   về UTC và truncate giờ; nếu day/week, về midnight UTC và bước 24h. Nếu week,
   [`start`, `end`](../internal/app/service/analytics_service.go#L97) lùi về
   thứ Hai, bước 7 ngày.
3. [`end.Sub(start)/step`](../internal/app/service/analytics_service.go#L102)
   giới hạn tối đa 10.000 bucket; quá → `ErrAnalyticsRangeTooLarge`/400, để
   tránh response vô hạn/khổng lồ.
4. [`points`, `err`](../internal/app/service/analytics_service.go#L105) gọi
   repository; [`byBucket`, `point`](../internal/app/service/analytics_service.go#L109)
   lập map kết quả; [`filled`, `bucket`, `ok`](../internal/app/service/analytics_service.go#L113)
   duyệt từ start đến end inclusive, điền struct zero nếu DB không có row.
   Bucket đầu/cuối có thể chỉ chứa một phần khoảng query.

### Repository: gom raw

[`analyticsRepository.TimeSeries`](../internal/app/repository/analytics_repository.go#L107)
lấy `base`; [`bucketInterval`](../internal/app/repository/analytics_repository.go#L112)
chọn từ map hour/day/week, fallback day ở repository; [`selectExpression`](../internal/app/repository/analytics_repository.go#L118)
dùng `date_trunc` UTC, `COUNT(*)`, human/bot filter và
`COUNT(DISTINCT visitor_hash)`. Group/order bucket, scan vào
[`points`](../internal/app/repository/analytics_repository.go#L117).
[`AnalyticsTimePoint`](../internal/app/service/analytics_service.go#L39) gồm
`Bucket`, `TotalClicks`, `HumanClicks`, `BotClicks`, `UniqueClicks`. Unique
được tính riêng từng bucket; tổng unique các bucket không phải unique cả range.

## B8. Channel, UTM, Geo, Device

Từng handler gọi `serve` → service tương ứng → repository tương ứng → helper
[`dimension`](../internal/app/repository/analytics_repository.go#L160).
Helper lấy `base`, select [`expression`](../internal/app/repository/analytics_repository.go#L166)
thành `name`, `COUNT(*)` thành `clicks`, group name và sort clicks giảm dần.
[`AnalyticsDimension`](../internal/app/service/analytics_service.go#L47) chỉ
gồm `Name` và `Clicks`, **không** có distinct visitor theo dimension.

| Endpoint | Flow / biểu thức / lưu ý |
|---|---|
| Channel | [`Channels handler`](../internal/app/handler/analytics_handler.go#L163) → [`service`](../internal/app/service/analytics_service.go#L124) → [`repository`](../internal/app/repository/analytics_repository.go#L129): channel rỗng → `direct`. Phân loại tại thời điểm ghi; thay rule không tự sửa lịch sử. |
| UTM | [`UTM handler`](../internal/app/handler/analytics_handler.go#L183) → [`service`](../internal/app/service/analytics_service.go#L128) → [`repository`](../internal/app/repository/analytics_repository.go#L133). [`expressions`](../internal/app/repository/analytics_repository.go#L134) whitelist năm dimension; nếu không chọn, [`expression`](../internal/app/repository/analytics_repository.go#L141) nối source/medium/campaign. Nếu chọn field rỗng → `Unknown`. Không chèn chuỗi query client trực tiếp vào SQL. |
| Geo | [`Geo handler`](../internal/app/handler/analytics_handler.go#L202) → [`service`](../internal/app/service/analytics_service.go#L132) → [`repository`](../internal/app/repository/analytics_repository.go#L152): country rỗng → `Unknown`; response thêm `geoAvailable:false`. Event runtime chưa enrich GeoIP; seed có thể chứa geo. |
| Device | [`Devices handler`](../internal/app/handler/analytics_handler.go#L221) → [`service`](../internal/app/service/analytics_service.go#L136) → [`repository`](../internal/app/repository/analytics_repository.go#L156): nối device/OS/browser; thông tin phụ thuộc heuristic UA đã ghi. |

## B9. Danh sách raw event

[`Events`](../internal/app/handler/analytics_handler.go#L268):

1. Kiểm tra [`hasDetails`](../internal/app/handler/analytics_handler.go#L245);
   chưa được inject → 503.
2. [`pagination.Page`, `pagination.PageSize`](../internal/app/handler/analytics_handler.go#L273)
   bind query; defaults 1/20, size tối đa 100, check overflow offset; invalid
   → 400.
3. `serve` parse filter chung; callback gọi
   [`ListEvents`](../internal/app/repository/analytics_details.go#L26).
   Repository lấy `base` owner/admin, [`total`](../internal/app/repository/analytics_details.go#L32)
   trước pagination, [`events`](../internal/app/repository/analytics_details.go#L36)
   sort `clicked_at DESC, id DESC`, offset/limit rồi trả
   [`AnalyticsEventPage`](../internal/app/service/analytics_details.go#L13).
4. JSON event theo model; `VisitorHash` và `Referrer` bị `json:"-"`, nhưng các
   metadata khác vẫn có thể tiết lộ thông tin hành vi. Count và fetch là hai
   query riêng, có thể lệch khi có concurrent writes.

## B10. Tag breakdown

[`TagBreakdown handler`](../internal/app/handler/analytics_handler.go#L308)
kiểm tra details, dùng `serve` lấy range/human filter và gọi
[`analyticsRepository.TagBreakdown`](../internal/app/repository/analytics_details.go#L46):

1. [`join`, `args`](../internal/app/repository/analytics_details.go#L47) ghép
   raw events với links theo link ID và thời gian inclusive; thêm
   `e.is_human = true` vào `ON` nếu `HumanOnly`.
2. [`base`](../internal/app/repository/analytics_details.go#L53) join
   `short_links l` với `link_tags t`, rồi `LEFT JOIN` event: tag hiện có nhưng
   không có event trong range vẫn có thể trả count 0.
3. Role không phải admin thêm `l.user_id = query.UserID`; admin thấy mọi link.
   [`results`](../internal/app/repository/analytics_details.go#L59) group
   `(t.key,t.value)`, count `e.id`, sort count giảm rồi key/value.
   [`AnalyticsTagBreakdown`](../internal/app/service/analytics_details.go#L18)
   gồm `Key`, `Value`, `Clicks`.
4. Đây là **tag hiện tại của link**, không phải snapshot tag khi click xảy ra.
   Sửa/xóa tag có thể thay đổi breakdown lịch sử; một click thuộc nhiều tag
   được tính vào nhiều nhóm, nên tổng nhóm có thể lớn hơn tổng click.

## B11. Cấu hình, giới hạn và ví dụ sử dụng

| Cấu hình / hành vi | Hiện tại |
|---|---|
| `PUBLIC_BASE_URL` | Nếu đặt, URL HTTP(S) tuyệt đối cho response tạo link; nếu bỏ trống `shortUrl` tương đối. Kiểm tra tại [`ValidatePublicBaseURL`](../internal/app/handler/link_handler.go#L58). |
| `TRUSTED_PROXIES` | IP/CIDR cách nhau bằng dấu phẩy; mặc định không tin proxy. Xem [đoạn cấu hình proxy](../cmd/api/main.go#L67). |
| `VISITOR_HASH_SECRET` | Đặt secret ổn định và được bảo vệ; fallback chỉ phù hợp development. Xem [`hashVisitor`](../internal/app/handler/link_handler.go#L126). |
| Geo | Chưa có GeoIP; `geoAvailable:false`. |
| Độ tin cậy ghi | Best-effort, 256 capture slot/handler, timeout 10 giây, có log, không retry hay durable queue. |
| Dữ liệu cũ | Không tự tính lại channel, visitor hash hay sửa `last_seen_at` cũ. |
| Time-series | UTC; hour/day/week; có bucket trống; tối đa 10.000 bucket. |
| Link expiry | 0/bỏ trống → mặc định 1 giờ; HTTP request tối đa 7 ngày. |
| Tag | Owner ghi; owner/admin đọc; breakdown theo tag hiện tại. |

Ví dụ request analytics:

```http
GET /v1/links/demo/analytics/overview?from=2025-01-01T00:00:00Z&to=2025-01-31T23:59:59Z&humanOnly=false
Authorization: Bearer <token>
```

Ví dụ lọc UTM `term`:

```http
GET /v1/links/demo/analytics/utm?utmDimension=term
Authorization: Bearer <token>
```

Ví dụ tạo tag:

```http
POST /v1/links/demo/tags
Authorization: Bearer <token>
Content-Type: application/json

{"key":"team","value":"growth"}
```

`demo` và token là placeholder, không phải dữ liệu/credential thực.

## B12. Kiểm thử và phạm vi chứng minh

| Test | Kiểm tra |
|---|---|
| [`analytics_handler_test.go`](../internal/app/handler/analytics_handler_test.go) | Validate from/to, humanOnly, UTM dimension; UA và attribution. |
| [`link_handler_test.go`](../internal/app/handler/link_handler_test.go) | 302/no-store, proxy được tin/không tin, behavior khi recorder lỗi, validate public base. |
| [`analytics_service_test.go`](../internal/app/service/analytics_service_test.go) | Điền UTC bucket và giới hạn số bucket. |
| [`analytics_integration_test.go`](../internal/app/repository/analytics_integration_test.go) | PostgreSQL transaction concurrent, unique, first/last, overview, time-series, events, tag, quyền repository và HTTP handler với identity test. |
| [`server_test.go`](../internal/server/server_test.go) | Một số route protected từ chối request không có auth. |
| [Kịch bản benchmark](../cmd/seed/ANALYTICS_SCENARIOS.md) | Kế hoạch functional và pgbench; benchmark DB trực tiếp không thay thế HTTP end-to-end. |

Chạy unit test: `go test ./...`. Integration test PostgreSQL chỉ chạy nếu
`ANALYTICS_TEST_DATABASE_URL` trỏ đến database disposable tên bắt đầu
`analytics_integration_`; test tự migrate và ghi dữ liệu. Kiểm tra giá trị biến
và môi trường trước khi chạy, không trỏ tới production hoặc database dùng chung.
