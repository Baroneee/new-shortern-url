# Project Wiki: Shorten URL API

## 1. Mục tiêu và kiến trúc

API cung cấp tài khoản, xác thực JWT, hồ sơ người dùng, quản lý short-link, tìm kiếm theo role và redirect. PostgreSQL là nguồn dữ liệu chính. Redis hiện không được dùng.

```mermaid
flowchart LR
    Client[Web / Mobile] --> Server[internal/server<br/>Gin routes + JWT middleware]
    Server --> Handler[internal/app/handler<br/>HTTP binding + response]
    Handler --> Service[internal/app/service<br/>use cases + business rules]
    Service --> Repository[internal/app/repository<br/>GORM adapters implement service ports]
    Repository --> PostgreSQL[(PostgreSQL)]
    Main[cmd/api<br/>composition root] -. wires .-> Server
    Main -. wires .-> Handler
    Main -. wires .-> Service
    Main -. wires .-> Repository
    Server --> Auth[internal/auth<br/>RSA JWT]
    Service --> Auth
```

| Package                   | Trách nhiệm                                                                                 | Lý do thiết kế                                                   |
| ------------------------- | ------------------------------------------------------------------------------------------- | ---------------------------------------------------------------- |
| `cmd/api`                 | Đọc env, mở DB, migrate, lắp repository/service/handler, chạy HTTP server.                  | Tập trung khởi tạo dependency tại composition root.              |
| `internal/server`         | Route, health, Swagger, JWT middleware; truyền identity vào Gin context.                    | HTTP transport và request lifecycle không nằm trong service.     |
| `internal/app/handler`    | Bind/validate request, lấy identity, gọi service, map kết quả thành HTTP.                   | Tách giao thức HTTP khỏi business rules.                         |
| `internal/app/service`    | Các use case và quy tắc ứng dụng: credentials, role-aware search, pagination, expiry.       | Không cần biết GORM hay Gin để thực hiện use case.               |
| `internal/app/repository` | GORM adapters implement các port do service định nghĩa; map lỗi DB sang application errors. | Đóng gói SQL/ORM, hỗ trợ thay implementation hoặc mock khi test. |
| `internal/auth`           | Load RSA key, ký và xác minh JWT RS256.                                                     | Cô lập thao tác mật mã.                                          |
| `model`                   | Struct User, ShortLink, RevokedToken dùng chung cho GORM và response.                       | Một bộ entity cho toàn ứng dụng.                                 |

`cmd/api` lắp repository implementation vào các port do service định nghĩa, rồi nối handler → server. Handler không phụ thuộc repository package. Đây là phân lớp thực dụng cho service API nhỏ. Domain struct hiện vẫn mang GORM tags và hook `BeforeCreate`, do đó đây chưa phải Domain Model thuần tách khỏi persistence framework.

## 2. Framework và thư viện

| Công nghệ                     | Đang dùng để làm gì                                                                                                         |
| ----------------------------- | --------------------------------------------------------------------------------------------------------------------------- |
| Go                            | Ngôn ngữ và runtime của API/seed command. `context.Context` được truyền xuống repository để hỗ trợ hủy request và deadline. |
| Gin                           | Khai báo routes và middleware; bind/validate JSON/query; đặt dữ liệu request vào context; trả JSON và HTTP redirect.        |
| GORM                          | Map struct với PostgreSQL, chạy CRUD/query, AutoMigrate schema khi API khởi động và gắn context vào database operation.     |
| PostgreSQL                    | Lưu user, short link, role và revoked JTI; hỗ trợ `ILIKE`, unique constraints và transactions.                              |
| Swaggo + gin-swagger          | Sinh OpenAPI từ annotation Go và phục vụ Swagger UI tại `/swagger/index.html`. `make swagger` regenerate spec.              |
| `golang.org/x/crypto/bcrypt`  | Hash password khi register và so sánh password khi login.                                                                   |
| RSA trong Go standard library | Tự ký/xác minh JWT với RS256; private key ký, public key verify.                                                            |

Swagger là tài liệu/thử API, không phải lớp xử lý request. GORM `AutoMigrate` tiện cho local/dev; production nên quản lý schema bằng migration/release step có kiểm soát thay vì để nhiều API replicas cùng migrate lúc startup.

## 3. Database và indexes

### 3.1 Entity và lý do thiết kế

```mermaid
erDiagram
    users ||--o{ short_links : owns

    users {
        uuid id PK
        timestamptz created_at
        timestamptz updated_at
        varchar display_name
        varchar username UK
        varchar email UK
        text password "BCrypt hash only"
        varchar role "user/admin"
    }

    short_links {
        uuid id PK
        uuid user_id FK
        varchar code UK
        text original_url
        varchar label
        boolean is_custom
        timestamptz created_at
        timestamptz expires_at
    }

    revoked_tokens {
        uuid jti PK
        timestamptz expires_at
    }
```

- **`users`** là identity và owner của link. `username`/`email` unique tránh hai account trùng; chỉ BCrypt hash được lưu, không lưu password thô. Role lưu trong DB và middleware đọc lại mỗi protected request.
- **`short_links`** tách thành bảng riêng để mỗi link có owner, code duy nhất, URL đích, label, thời gian tạo và expiry. `user_id` hỗ trợ scope dữ liệu cho user.
- **`revoked_tokens`** lưu JTI của JWT đã logout. JWT không được tra trạng thái session trong token tự thân, nên bảng này cho phép revoke token trước `exp`.
- UUID làm ID bền vững qua hệ thống và không để lộ sequence tăng dần. Hook GORM tự gán UUID nếu caller không cung cấp.

API gọi `AutoMigrate` cho ba model ở startup. Bảng/cột được tạo theo GORM conventions: `users`, `short_links`, `revoked_tokens`.

### 3.2 Index đang có

Các index dưới đây suy ra từ primary key và GORM tags trong `model/model.go`; PostgreSQL tạo index cho primary key/unique constraint.

| Bảng             | Index hiện có           | Query được hỗ trợ / lý do                                                                                |
| ---------------- | ----------------------- | -------------------------------------------------------------------------------------------------------- |
| `users`          | `id` primary key        | Tìm user theo ID trong middleware và `/self/info`.                                                       |
| `users`          | unique index `username` | Login lookup và ngăn username trùng.                                                                     |
| `users`          | unique index `email`    | Ngăn email trùng; profile update kiểm tra uniqueness.                                                    |
| `short_links`    | `id` primary key        | Định danh bản ghi.                                                                                       |
| `short_links`    | index `user_id`         | Scope/search link theo owner.                                                                            |
| `short_links`    | unique index `code`     | Không cho code trùng; hỗ trợ lookup exact code khi redirect.                                             |
| `short_links`    | index `expires_at`      | Có thể hỗ trợ truy vấn theo expiry trong tương lai; query hiện tại không lọc link theo expiry trong SQL. |
| `revoked_tokens` | `jti` primary key       | Kiểm tra revoked JTI; cũng ngăn lưu cùng JTI nhiều lần.                                                  |
| `revoked_tokens` | index `expires_at`      | Dọn revoked record đã hết hạn khi logout.                                                                |

Hiện **chưa có index riêng** cho `short_links.label`, `short_links.original_url`, `short_links.created_at` hoặc `users.role`.

## 4. Authentication và JWT

### 4.1 Luồng register, login, request authentication và logout

```mermaid
sequenceDiagram
    actor U as User
    participant C as Client
    participant A as API
    participant D as PostgreSQL
    participant K as RSA keys

    Note over C,A: Register chỉ tạo tài khoản, không cấp JWT
    U->>C: Nhập display name, username, password, email
    C->>A: POST /v1/users/register
    A->>A: Bind/validate request
    A->>A: BCrypt hash password
    A->>D: INSERT user với role user
    D-->>A: User được tạo hoặc unique violation
    A-->>C: 200 Registered / 400 / 409 / 500

    Note over C,A: Login là endpoint xác thực credentials và cấp JWT
    U->>C: Nhập username/password
    C->>A: POST /v1/users/login
    A->>D: Tìm user theo username
    D-->>A: User và BCrypt hash
    A->>A: CompareHashAndPassword
    A->>K: Ký claims (userID, jti, exp) bằng private key RS256
    K-->>A: JWT
    A-->>C: 200 + JWT trong data

    loop Mỗi request tới protected endpoint
        C->>A: Request + Authorization: Bearer JWT
        A->>A: requireAuth -> authenticate
        A->>K: Validate chữ ký RS256 và expiry bằng public key
        K-->>A: Claims hợp lệ (userID, jti, exp)
        A->>D: Kiểm tra jti trong revoked_tokens
        D-->>A: Chưa bị revoke
        A->>D: Đọc user hiện tại theo userID để lấy role
        D-->>A: User và role
        A->>A: Đặt userID/role/claims vào Gin context
        A->>A: Handler -> service -> repository
        A-->>C: Response của endpoint
    end

    Note over C,A: Logout là protected endpoint, chỉ revoke token hiện tại
    C->>A: POST /v1/users/logout + Bearer JWT
    A->>A: Middleware xác thực như mọi protected request
    A->>D: Dọn revoked token hết hạn
    A->>D: Lưu jti và exp hiện tại vào revoked_tokens
    A-->>C: 200 Logged out
```

**!** JWT không chỉ được kiểm tra khi login. Login chỉ cấp token; middleware xác minh lại token ở **mỗi request protected**. Logout chỉ là endpoint ghi JTI vào danh sách revoke. Request tiếp theo với JTI đó bị từ chối, dù `exp` còn hiệu lực.

JWT hiện tự triển khai ở `internal/auth/jwt.go`, dùng RS256. Claim thực tế là `userID`, `jti`, `exp`; code chưa dùng claim chuẩn `sub`. Payload JWT chỉ base64url-encoded, không mã hóa; không đưa password hoặc bí mật vào claims. `exp` là Unix timestamp, token lifetime 24 giờ.

### 4.2 JWT và session: vì sao chọn, trade-off, phương án thay thế

| Cách làm                            | Ưu điểm                                                                                                                                            | Chi phí / nhược điểm                                                                                                                |
| ----------------------------------- | -------------------------------------------------------------------------------------------------------------------------------------------------- | ----------------------------------------------------------------------------------------------------------------------------------- |
| JWT bearer token, lựa chọn hiện tại | API không phải tạo server-side session object cho từng login; chữ ký cho biết token do key tin cậy cấp; thuận tiện cho nhiều API instances/mobile. | Token khó revoke tự thân trước expiry; giữ token an toàn ở client là trách nhiệm của client; rotation/key management cần quy trình. |
| Server-side session với opaque ID   | Revoke/đổi quyền đơn giản bằng xóa/cập nhật session; client chỉ giữ chuỗi ngẫu nhiên không mang claims.                                            | Mỗi request cần session store; cần store dùng chung giữa replicas (PostgreSQL/Redis); quản lý cookie, CSRF và session expiration.   |
| JWT + refresh token rotation        | Access token ngắn hạn; refresh cho phiên dài mà không đăng nhập lại; có thể phát hiện refresh token reuse nếu lưu trạng thái.                      | Tăng endpoint, storage, rotation, concurrency và xử lý logout/reuse. Chưa có trong code.                                            |
| Opaque access token                 | Giữ lợi ích token header đơn giản nhưng mọi request tra server-side token state.                                                                   | Trên thực tế quay lại session lookup; cần storage và revoke policy.                                                                 |

Lý do JWT hợp với API hiện tại: cùng một Bearer flow dùng được cho web/mobile và nhiều replica có thể verify chữ ký mà không cần sticky session. Nhưng triển khai này **không hoàn toàn stateless**: mỗi protected request vẫn query `revoked_tokens` và user/role từ PostgreSQL. Đổi lại, logout có hiệu lực ngay và thay đổi role trong DB áp dụng ở request kế tiếp.

### 4.3 Follow-up: `token_version` để logout mọi nơi

**Câu hỏi follow-up:** Có muốn hỗ trợ “đăng xuất mọi nơi” hoặc thu hồi toàn bộ JWT của user khi đổi mật khẩu không?

Một hướng là thêm `token_version` vào user:

1. Khi cấp JWT, copy version hiện tại của user vào claim.
2. Middleware đọc user/version hiện tại từ DB (middleware đã đọc user để lấy role), rồi so với claim.
3. Nếu không khớp, từ chối JWT.
4. Khi đổi password hoặc cần revoke mọi phiên, tăng `token_version`; tất cả JWT cũ lập tức không còn hợp lệ ở request kế tiếp.

Cần bổ sung version trong model/schema, claim/sign/validate (`internal/auth/jwt.go`), user read trong middleware (`internal/server/server.go`) và password-change use case. Hiện API **chưa có đổi mật khẩu**, version chưa tồn tại và chưa có code nào được thay đổi cho follow-up này. Cân nhắc cùng lúc với JTI revocation: version revoke mọi session của một user; JTI revoke từng token riêng.

## 5. Functionality flows

### 5.1 Register + login + per-request auth + logout

Flow tổng hợp nằm ở [mục 4.1](#41-luồng-register-login-request-authentication-và-logout). Register chỉ tạo account; login verify BCrypt và cấp JWT; mọi protected request chạy lại middleware; logout ghi JTI hiện tại vào DB.

### 5.2 Profile hiện tại

`GET /v1/self/info` lấy ID từ middleware, không nhận ID target từ client. `PUT /v1/self/info` chỉ update display name/email; role không được sửa qua endpoint này.

```mermaid
sequenceDiagram
    participant C as Web/Mobile
    participant M as JWT middleware
    participant H as User handler
    participant S as User service
    participant R as User repository
    participant D as PostgreSQL

    C->>M: GET hoặc PUT /v1/self/info + Bearer JWT
    M->>M: Validate token, revoke status, load user role
    M->>H: userID trong context
    H->>S: GetSelf(userID) hoặc UpdateSelf(userID, fields)
    S->>R: GetByID hoặc Update
    R->>D: SELECT/UPDATE theo id từ identity
    D-->>H: User hoặc kết quả update
    H-->>C: 200 data/message hoặc 400/404/409/500
```

GET trả user hiện tại; password bị ẩn khỏi JSON. PUT yêu cầu ít nhất một field; email trùng trả `409`; user không tồn tại `404`; validation lỗi `400`.

### 5.3 Search/filter/pagination short-links theo user/admin

```mermaid
sequenceDiagram
    participant C as Web/Mobile
    participant M as JWT middleware
    participant H as Link handler
    participant S as Link service
    participant R as Short-link repository
    participant D as PostgreSQL

    C->>M: GET /v1/links?page=...&pageSize=...&code=...&label=...&url=... + Bearer
    M->>M: Validate JWT và kiểm tra revoked_tokens
    M->>D: Load user hiện tại và role
    D-->>M: userID + role
    M->>H: Đặt userID/role vào context
    H->>H: Bind query; default page=1, pageSize=20; validate bounds
    H->>S: Search(filters, page, userID, role)
    S->>S: Trim filter; chuẩn hóa pagination
    S->>R: Search(input)
    alt role là user
        R->>D: WHERE user_id = userID
    else role là admin
        R->>D: Không thêm user_id scope
    end
    R->>D: AND các filter code/label/original_url bằng ILIKE
    R->>D: COUNT toàn bộ kết quả đã scope/filter
    R->>D: ORDER BY created_at DESC, id DESC, LIMIT, OFFSET
    D-->>R: Kết quả trang + total
    R-->>S: Rows + total
    S->>S: Tính totalPages
    S-->>H: Data + pagination
    H-->>C: 200 JSON; lỗi input 400, DB 500, auth 401
```

Query có ba filter độc lập: `code`, `label`, `url`. Search là substring, case-insensitive (`ILIKE '%term%'`), không phải full-text search và không tìm toàn bộ cột. Các filter kết hợp bằng AND. Query rỗng trả trang mặc định. User chỉ nhận link mình sở hữu; admin nhận link mọi user. Search hiện có thể trả link đã hết hạn.

Pagination hiện là offset-based: `offset = (page - 1) * pageSize`; size mặc định 20, tối đa 100. Count được tính sau role scope/filter, trước limit/offset. Sorting là `created_at DESC, id DESC`, để trang ổn định khi timestamp trùng; index composite vẫn cần đo query plan trước khi áp dụng.

### 5.4 Redirect

```mermaid
sequenceDiagram
    participant C as Web/Mobile
    participant M as JWT middleware
    participant H as Link handler
    participant S as Link service
    participant R as Short-link repository
    participant D as PostgreSQL

    C->>M: GET /v1/links/redirect/{code} + Bearer JWT
    M->>M: Validate mỗi request protected
    M->>H: Request authenticated
    H->>S: Redirect(code)
    S->>R: GetByCode(code)
    R->>D: SELECT theo code (unique index)
    D-->>H: ShortLink hoặc không tồn tại
    H->>H: Kiểm tra expires_at
    alt code tồn tại và chưa hết hạn
        H-->>C: 302 Location: original_url (Cache-Control: no-store)
    else code không tồn tại hoặc hết hạn
        H-->>C: 404
    end
```

Endpoint redirect hiện **cũng bắt JWT** và trả `302` kèm `Cache-Control: no-store`. Do đó đây chưa phải link public dễ chia sẻ: browser navigation bằng anchor không tự thêm Authorization header. Mobile có thể thêm header; web cần một luồng request/proxy phù hợp. Header no-store ngăn client/proxy giữ redirect vượt quá expiry.

## 6. API nhanh

| Method | Path                        | JWT   | Mục đích                                      |
| ------ | --------------------------- | ----- | --------------------------------------------- |
| `GET`  | `/health`                   | Không | Health check                                  |
| `POST` | `/v1/users/register`        | Không | Tạo tài khoản; chưa cấp JWT                   |
| `POST` | `/v1/users/login`           | Không | Verify credentials, cấp JWT                   |
| `POST` | `/v1/users/logout`          | Có    | Revoke JTI của token hiện tại                 |
| `GET`  | `/v1/self/info`             | Có    | Đọc profile của identity hiện tại             |
| `PUT`  | `/v1/self/info`             | Có    | Cập nhật display name/email                   |
| `GET`  | `/v1/links`                 | Có    | Search/filter/pagination theo role            |
| `POST` | `/v1/links/shorten`         | Có    | Tạo short-link; flow không mô tả tại đây      |
| `PUT`  | `/v1/links/{code}`          | Có    | Cập nhật short-link; flow không mô tả tại đây |
| `GET`  | `/v1/links/redirect/{code}` | Có    | Redirect link còn hạn                         |

Base URL local `http://localhost:8081`; Swagger `http://localhost:8081/swagger/index.html`. Header protected: `Authorization: Bearer <JWT>`.

### Web và mobile notes

- Cùng JSON API và Bearer header dùng được cho web/mobile.
- Web browser không thể gắn Authorization header khi navigation bằng `<a>`; redirect đang protected. Server hiện chưa bật CORS middleware.
- Web production nên cân nhắc memory-only token hoặc BFF/HttpOnly Secure SameSite cookie design; cookie cần CSRF protection.
- Mobile nên lưu token trong Keychain/Keystore.
- JWT lifetime 24 giờ; không có refresh token. Khi gặp `401`, client cần yêu cầu login lại.

## 7. Local setup

Yêu cầu: Go theo `go.mod`, Docker Compose, OpenSSL.

```powershell
make generate-rsa-key
docker compose up -d --build
```

- API: `http://localhost:8081`
- PostgreSQL từ host/DBeaver: `127.0.0.1:5434`, database `bookmark`, user/password `admin`/`admin`.
- Trong Docker network, API kết nối PostgreSQL qua `postgres:5432`.
- Local command mặc định dùng `postgres://admin:admin@127.0.0.1:5434/bookmark?sslmode=disable`.
- Không commit `private.pem`; `docker compose down` giữ volume, `docker compose down -v` xóa volume.

Kiểm tra:

```powershell
go test ./...
go vet ./...
```
