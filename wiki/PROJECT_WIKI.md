# Project Wiki: Shorten URL API

## 1. Mục tiêu và kiến trúc

API cung cấp tài khoản, xác thực JWT, hồ sơ người dùng, quản lý short-link, tìm kiếm theo role và redirect. PostgreSQL là nguồn dữ liệu chính. Redis hiện không được dùng.

```mermaid
flowchart LR
    Client[Ứng dụng web / di động] --> Server[internal/server<br/>Định tuyến Gin và JWT middleware]
    Server --> Handler[internal/app/handler<br/>Tiếp nhận HTTP và trả response]
    Handler --> Service[internal/app/service<br/>Ca sử dụng và quy tắc nghiệp vụ]
    Service --> Repository[internal/app/repository<br/>GORM adapter triển khai port của service]
    Repository --> PostgreSQL[(PostgreSQL)]
    Main[cmd/api<br/>điểm lắp ghép phụ thuộc] -. lắp ghép .-> Server
    Main -. lắp ghép .-> Handler
    Main -. lắp ghép .-> Service
    Main -. lắp ghép .-> Repository
    Server --> Auth[internal/auth<br/>JWT RSA]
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
    users ||--o{ short_links : sở hữu

    users {
        uuid id PK
        timestamptz created_at
        timestamptz updated_at
        varchar display_name
        varchar username UK
        varchar email UK
        text password "chi luu BCrypt hash"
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
    actor U as Người dùng
    participant C as Ứng dụng
    participant A as API
    participant D as PostgreSQL
    participant K as Khóa RSA

    Note over C,A: Đăng ký chỉ tạo tài khoản, chưa cấp JWT
    U->>C: Nhập tên hiển thị, username, mật khẩu, email
    C->>A: POST /v1/users/register
    A->>A: Đọc và kiểm tra request
    A->>A: Băm mật khẩu bằng BCrypt
    A->>D: INSERT user với role user
    D-->>A: Tạo user hoặc lỗi trùng dữ liệu
    A-->>C: 200 thành công / 400 / 409 / 500

    Note over C,A: Đăng nhập xác thực thông tin và cấp JWT
    U->>C: Nhập username và mật khẩu
    C->>A: POST /v1/users/login
    A->>D: Tìm user theo username
    D-->>A: User và BCrypt hash
    A->>A: So sánh mật khẩu bằng CompareHashAndPassword
    A->>K: Ký claims (userID, jti, exp) bằng private key RS256
    K-->>A: JWT
    A-->>C: 200 và JWT trong data

    loop Mỗi request tới endpoint cần xác thực
        C->>A: Request kèm Authorization: Bearer JWT
        A->>A: Chạy requireAuth và authenticate
        A->>K: Xác minh chữ ký RS256 và hạn dùng bằng public key
        K-->>A: Claims hợp lệ (userID, jti, exp)
        A->>D: Kiểm tra jti trong revoked_tokens
        D-->>A: Token chưa bị thu hồi
        A->>D: Đọc user theo userID để lấy role hiện tại
        D-->>A: User và role
        A->>A: Đặt userID, role, claims vào Gin context
        A->>A: Chuyển qua handler, service, repository
        A-->>C: Response của endpoint
    end

    Note over C,A: Đăng xuất thu hồi token hiện tại
    C->>A: POST /v1/users/logout kèm Bearer JWT
    A->>A: Middleware xác thực như các request cần đăng nhập
    A->>D: Xóa revoked token đã hết hạn
    A->>D: Lưu jti và exp vào revoked_tokens
    A-->>C: 200 Đăng xuất thành công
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
    participant C as Ứng dụng
    participant M as Middleware JWT
    participant H as Handler người dùng
    participant S as Service người dùng
    participant R as Repository người dùng
    participant D as PostgreSQL

    C->>M: GET hoặc PUT /v1/self/info kèm Bearer JWT
    M->>M: Xác minh token, trạng thái thu hồi và role
    M->>H: Đưa userID vào context
    H->>S: GetSelf(userID) hoặc UpdateSelf(userID, fields)
    S->>R: GetByID hoặc Update
    R->>D: SELECT hoặc UPDATE theo id của user hiện tại
    D-->>H: User hoặc kết quả cập nhật
    H-->>C: 200 dữ liệu/thông báo hoặc 400/404/409/500
```

GET trả user hiện tại; password bị ẩn khỏi JSON. PUT yêu cầu ít nhất một field; email trùng trả `409`; user không tồn tại `404`; validation lỗi `400`.

### 5.3 Search/filter/pagination short-links theo user/admin

```mermaid
sequenceDiagram
    participant C as Ứng dụng
    participant M as Middleware xác thực
    participant H as Handler
    participant S as Service
    participant R as Repository
    participant D as PostgreSQL

    C->>M: GET /v1/links kèm Bearer JWT và bộ lọc
    M->>M: Xác minh token và kiểm tra thu hồi
    M->>D: Đọc user và role hiện tại
    D-->>M: Danh tính user và role
    M->>H: Đưa danh tính vào request context
    H->>H: Đọc và kiểm tra query parameters
    H->>S: Search với bộ lọc và danh tính
    S->>S: Chuẩn hóa bộ lọc và phân trang
    S->>R: Search(input)
    alt Role user
        R->>D: Chỉ lấy link của user này
    else Role admin
        R->>D: Tìm link của mọi user
    end
    R->>D: Áp dụng bộ lọc code, label và URL
    R->>D: Đếm tổng số dòng khớp
    R->>D: Sắp xếp và áp dụng limit, offset
    D-->>R: Trang hiện tại và tổng số dòng
    R-->>S: Các dòng dữ liệu và tổng số
    S->>S: Tính tổng số trang
    S-->>H: Kết quả và thông tin phân trang
    H-->>C: Phản hồi JSON
```

Query có ba filter độc lập: `code`, `label`, `url`. Search là substring, case-insensitive (`ILIKE '%term%'`), không phải full-text search và không tìm toàn bộ cột. Các filter kết hợp bằng AND. Query rỗng trả trang mặc định. User chỉ nhận link mình sở hữu; admin nhận link mọi user. Search hiện có thể trả link đã hết hạn.

Pagination hiện là offset-based: `offset = (page - 1) * pageSize`; size mặc định 20, tối đa 100. Count được tính sau role scope/filter, trước limit/offset. Sorting là `created_at DESC, id DESC`, để trang ổn định khi timestamp trùng; index composite vẫn cần đo query plan trước khi áp dụng.

### 5.4 Redirect

```mermaid
sequenceDiagram
    participant C as Ứng dụng
    participant M as Middleware JWT
    participant H as Handler liên kết
    participant S as Service liên kết
    participant R as Repository liên kết
    participant D as PostgreSQL

    C->>M: GET /v1/links/redirect/{code} kèm Bearer JWT
    M->>M: Xác minh token ở mỗi request cần đăng nhập
    M->>H: Chuyển request đã xác thực
    H->>S: Redirect(code)
    S->>R: GetByCode(code)
    R->>D: SELECT theo code (unique index)
    D-->>H: ShortLink hoặc không tìm thấy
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
