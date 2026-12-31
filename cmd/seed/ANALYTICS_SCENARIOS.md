# Customer Analytics Test Scenarios

> Phần 1–14 là Level 1: kiểm thử chức năng. Kế hoạch tải Level 2–5,
> các script PostgreSQL và biểu mẫu kết quả nằm ở phần sau mục 14.

## 1. Many visitors redirect one code concurrently

**Muc dich:** verify public route, exact redirect va transaction ghi event khong bi mat du lieu.

**Setup:** chay section `1. Setup` trong SQL, lay code `scene-main`.

**Thuc hien:** lenh sau gui 20 request **tuan tu**, khong phai concurrent:

```powershell
1..20 | ForEach-Object {
  Invoke-WebRequest -Uri "http://localhost:8081/r/scene-main" -Method Get -MaximumRedirection 0 -SkipHttpErrorCheck
}
```

De kiem thu concurrent qua HTTP can dung load generator co worker dong thoi;
cac script pgbench o phan sau chi do tang PostgreSQL, khong thay the HTTP test.

**Ky vong:** 20 redirect 302; link event duoc ghi; tong metric bang 20 neu tat ca goroutine hoan tat.

**Result:**

| Item                               | Ket qua |
| ---------------------------------- | ------- |
| So request                         |         |
| So 302                             |         |
| Thoi gian p95 request              |         |
| So row link_click_events moi       |         |
| So row link_daily_metrics thay doi |         |
| So row link_unique_visitors moi    |         |
| Loi/timeout/goroutine/race         |         |

## 2. One visitor spam one code

**Muc dich:** verify raw event van ghi moi redirect, nhung daily unique chi tang mot lan cho visitor/day.

**Thuc hien:** gui 100 request lien tiep voi cung IP peer va cung User-Agent.

```powershell
1..100 | ForEach-Object {
  Invoke-WebRequest -Uri "http://localhost:8081/r/scene-main" -Method Get -MaximumRedirection 0 -SkipHttpErrorCheck | Out-Null
}
```

**Ky vong:** 100 row raw neu capture giong nhau va transaction thanh cong; visitor/day khong vuot mot row; daily unique tang nhieu nhat mot lan.

**Result:**

| Item                        | Ket qua |
| --------------------------- | ------- |
| Request spam                |         |
| Raw event tang              |         |
| Daily total tang            |         |
| Daily unique tang           |         |
| Unique visitors giam sau do |         |
| Van de concurrency          |         |

## 3. Repeated visitor across different UTC days

**Muc dich:** test policy dedup theo ngay va range-wide distinct.

**Setup:** SQL tao hai/ba ngay, cung visitor hash va visited trong moi ngay.

**Ky vong:** visitor xuat hien mot lan moi ngay trong `LinkUniqueVisitor`; tong daily unique la tong cac ngay; overview range-wide count khong cong cung visitor nhieu lan.

**Result:**

| Range   | Total raw | Daily unique sum | DISTINCT visitor range | Ghi chu |
| ------- | --------: | ---------------: | ---------------------: | ------- |
| 1 ngay  |           |                  |                        |         |
| 7 ngay  |           |                  |                        |         |
| 30 ngay |           |                  |                        |         |

## 4. Human versus bot traffic

**Muc dich:** verify humanOnly, bot category va count tru bot.

**Setup:** SQL tao event human/bot; hoac dung browser and bot User-Agent de redirect.

**Checks:**

- Browser User-Agent mac dinh: `isHuman=true`, `botCategory=''`.
- Googlebot/Bingbot: `isHuman=false`, category search-indexer.
- Slackbot/facebookexternalhit: preview.
- Pingdom: monitor.

**Result:**

| Query            | HumanOnly | Total | Human | Bot | Unique |
| ---------------- | --------- | ----: | ----: | --: | -----: |
| Overview default | true      |       |       |     |        |
| Overview all     | false     |       |       |     |        |

## 5. Traffic burst and time-series

**Muc dich:** verify hour/day/week bucket va bucket rong khong duoc sinh.

**Setup:** SQL tao peak luc 12:00 UTC, mot ngay cao hon cac ngay khac, va mot khoang trong khong co event.

**Result:**

| Interval | Peak bucket | Peak clicks | Earliest bucket | Latest bucket | Empty bucket behavior |
| -------- | ----------- | ----------: | --------------- | ------------- | --------------------- |
| hour     |             |             |                 |               |                       |
| day      |             |             |                 |               |                       |
| week     |             |             |                 |               |                       |

## 6. Missing link and expired link

**Muc dich:** dam bao redirect khong ghi event cho link khong hop le.

**Thuc hien:**

- `GET /r/not-found-code`
- `GET /v1/links/redirect/not-found-code`
- Setup expired code qua SQL hoac API create expiry 0? Sau do redirect.

**Ky vong:** ca hai route tra 404 cho missing/expired; khong tao raw event, daily metric, visitor moi.

**Result:**

| Code/link state | Status | Raw delta | Metric delta | Visitor delta |
| --------------- | -----: | --------: | -----------: | ------------- |
| Missing         |        |           |              |               |
| Expired         |        |           |              |               |
| Valid           |        |           |              |               |

## 7. Channel attribution

**Muc dich:** verify social/email/search/website/direct va han che missing referer.

**Thuc hien:** goi API voi Referer tu curl/PowerShell:

```powershell
Invoke-WebRequest "http://localhost:8081/r/scene-main" -Headers @{ Referer = "https://www.google.com/search?q=test" } -MaximumRedirection 0 -SkipHttpErrorCheck
```

Repeat voi Facebook, Gmail, example.org va khong Referer.

**Ky vong:** channel mapping; missing referrer la `direct`; QR/dark social khong duoc suy ra tu direct.

**Result:**

| Referer            | Channel |
| ------------------ | ------- |
| Google             |         |
| Facebook/Instagram |         |
| Gmail/Outlook      |         |
| Website thuong     |         |
| Khong co Referer   |         |

## 8. UTM parsing

**Muc dich:** verify UTM lay tu `OriginalURL`, khong lay tu redirect URL request.

**Setup:** `scene-main` original URL chua `utm_source=google&utm_medium=cpc&utm_campaign=launch&utm_term=shortlink&utm_content=cta`.

**Ky vong:** cac field duoc luu dung; phan group hien tai la source/medium/campaign. term/content khong xuat hien trong dimension key.

**Result:**

| Source | Medium | Campaign | Term | Content | Endpoint UTM name |
| ------ | ------ | -------- | ---- | ------- | ----------------- |
|        |        |          |      |         |                   |

## 9. Device and in-app browser

**Muc dich:** verify parser heuristic va cac gia tri unknown.

**Thuc hien:** gui cac User-Agent sau:

- iPhone Safari
- Android Chrome
- Windows Chrome
- Instagram in-app UA
- UA rong/unknown

**Ky vong:** OS/device/browser nam trong gia tri schema, version hien chua rong, unknown khong lam redirect loi.

**Result:**

| UA/Case        | Device | OS  | Browser | In-app |
| -------------- | ------ | --- | ------- | ------ |
| iPhone Safari  |        |     |         |        |
| Android Chrome |        |     |         |        |
| Windows Chrome |        |     |         |        |
| Instagram      |        |     |         |        |
| Unknown        |        |     |         |        |

## 10. Geo data partial

**Muc dich:** verify behavior hien tai truoc khi GeoIP hoan chinh.

**Ky vong:** capture khong gan country/region/city hien tai. Geo endpoint tra mostly `Unknown`; proxy `X-Forwarded-For` khong duoc tin truoc policy.

**Result:**

| Request        | Country | Region | City | Geo endpoint |
| -------------- | ------- | ------ | ---- | ------------ |
| Direct         |         |        |      |              |
| Through proxy  |         |        |      |              |
| SQL seeded geo |         |        |      |              |

## 11. Owner and admin authorization

**Muc dich:** verify analytics ownership va admin scope.

**Result:**

| Identity  | Own link | Other link | Admin all links | Status |
| --------- | -------- | ---------- | --------------- | ------ |
| Owner     |          |            |                 |        |
| Non-owner |          |            |                 |        |
| Admin     |          |            |                 |        |
| No token  |          |            |                 |        |

## 12. Custom tag gap

**Muc dich:** document rang seed/schema co tag nhung runtime API chua co tag CRUD.

**Result:**

| Action            | HTTP status | Data |
| ----------------- | ----------: | ---- |
| GET tags          |             |      |
| POST/PUT tag      |             |      |
| DELETE tag        |             |      |
| UTM/tag dimension |             |      |

## 13. Best-effort capture and database failure

**Muc dich:** check redirect van thanh cong neu analytics insert/DB meeting failure.

**An toan:** khong gia lap tren database production. Chi dung local/staging va co backup.

**Result:**

| Failure                             | Redirect status | Raw data loss | Log/error | Recovery |
| ----------------------------------- | --------------: | ------------: | --------- | -------- |
| Stop PostgreSQL sau khi link lookup |                 |               |           |          |
| Slow PostgreSQL insert              |                 |               |           |          |
| Process restart sau redirect        |                 |               |           |          |

## 14. SQL/EXPLAIN index review

Chay cac section EXPLAIN trong SQL cho:

- `COUNT(*)` theo link/range/human.
- `COUNT(DISTINCT visitor_hash)` theo link/range/human.
- `date_trunc` time-series.
- Channel/UTM/Geo/Device dimension.
- Unique visitor composite insert/lookups.
- Daily metric lookup.

Dien ket qua:

| Query                     | Before index | Index/plan used | After index | Rows | Buffers read | Duration |
| ------------------------- | ------------ | --------------- | ----------- | ---: | -----------: | -------: |
| Overview link/range/human |              |                 |             |      |              |          |
| Range unique              |              |                 |             |      |              |          |
| Timeseries hour/day/week  |              |                 |             |      |              |          |
| Channel                   |              |                 |             |      |              |          |
| UTM                       |              |                 |             |      |              |          |
| Geo                       |              |                 |             |      |              |          |
| Device                    |              |                 |             |      |              |          |
| Visitor insert/dedup      |              |                 |             |      |              |          |
| Daily metric upsert       |              |                 |             |      |              |          |

Quy tac ket luan index:

- Chi them index neu EXPLAIN co sequential scan tai scale khong chap nhan duoc va write cost duoc chap nhan.
- Composite index khong nen them neu index thanh phan da cover query.
- Ghi so row du lieu va scale 100K/1M/10M event de tranh suy luan tu du lieu nho.
- `ANALYZE` sau khi thay doi du lieu hoac index.

---

# Level 2–5: Kế hoạch benchmark analytics

## 15. Phạm vi, mục tiêu và giới hạn

Mục tiêu là tìm sức chịu tải, điểm bão hòa, khả năng phục hồi và tính nhất quán
của ba bảng analytics dưới tải ghi/đọc. Năm bài A–E bên dưới chạy được ở các
level phù hợp. Không suy diễn năng lực HTTP từ kết quả PostgreSQL.

| Level | Mục tiêu | Profile đề xuất |
| --- | --- | --- |
| 2 – Load | Tải dự kiến, xác định baseline và SLO | 100, 250, 500 client; mỗi nấc 5–10 phút sau warm-up |
| 3 – Stress | Tăng vượt tải, tìm giới hạn và cách hệ thống lỗi | 500, 1.000, 1.500, 2.000 client; 5 phút/nấc, dừng khi chạm ngưỡng an toàn |
| 4 – Spike | Tăng tốc độ đến 10x/20x đột ngột, đo hồi phục | baseline 100 TPS, spike 1.000 rồi 2.000 TPS, recovery 100 TPS |
| 5 – Soak | Phát hiện suy giảm, tăng tài nguyên, rò rỉ và mất dữ liệu theo thời gian | 2 giờ trước; nếu ổn, chạy riêng 12 giờ ở tải duy trì đã chọn từ Level 2 |

`pgbench -c` là số **database client**, không đảm bảo đúng từng ấy câu SQL
đang thực thi đồng thời; kết nối chờ lock hoặc lịch phát vẫn được tính là
client. Đây không phải số HTTP request đồng thời. `-R` là tốc độ giao dịch
được **đề nghị** trên toàn bộ pgbench, không đảm bảo tốc độ thực đạt được.
Với 2.000 client, cần đủ `max_connections`, tài nguyên OS, connection pooler
nếu có và headroom cho quản trị; ghi lại cấu hình. Không tự tăng giới hạn trên
môi trường dùng chung. Dùng nhiều máy phát nếu bản thân máy phát bão hòa.

### Các file và tính đại diện

| File | Vai trò |
| --- | --- |
| [ANALYTICS_SCENARIOS.sql](./ANALYTICS_SCENARIOS.sql) | Dữ liệu và kiểm tra Level 1, không dùng để phát tải |
| [ANALYTICS_PERF_SETUP.sql](./ANALYTICS_PERF_SETUP.sql) | Tạo user và 100 link fixture riêng, không xóa dữ liệu |
| [ANALYTICS_PERF_WRITE.sql](./ANALYTICS_PERF_WRITE.sql) | Mỗi giao dịch mô phỏng insert visitor `DO NOTHING`, insert event và upsert metric |
| [ANALYTICS_PERF_READ.sql](./ANALYTICS_PERF_READ.sql) | Mỗi giao dịch đọc overview, time-series giờ và channel |
| [ANALYTICS_PERF_VERIFY.sql](./ANALYTICS_PERF_VERIFY.sql) | Đối soát raw/unique/metric theo link và ngày UTC |
| [ANALYTICS_PERF_MONITOR.sql](./ANALYTICS_PERF_MONITOR.sql) | Snapshot session, lock và các bộ đếm database |
| [ANALYTICS_PERF_EXPLAIN.sql](./ANALYTICS_PERF_EXPLAIN.sql) | `ANALYZE` và plan thực thi cho ba truy vấn trên link nóng |

Workload ghi dùng CTE và một UPDATE visitor trong transaction, không phải đúng chuỗi round-trip
GORM: không đo lookup link, parsing, network HTTP, auth, pool của API, hoặc
goroutine best-effort. Tất cả event benchmark là human/direct, timestamp hiện
tại, visitor phân phối ngẫu nhiên; không mô phỏng bot, geo hay lịch sử nhiều
ngày. `visitor_pool=1` mô phỏng cùng visitor; giá trị lớn mô phỏng nhiều
visitor nhưng vẫn có thể trùng. `link_count=1` chọn `perf-001`; `100` phân
phối ngẫu nhiên trên 100 link. Metric vẫn bị tranh chấp trong từng link/ngày.
`link_unique_visitors.last_seen_at` được cập nhật khi trùng; benchmark còn
UPDATE cả visitor vừa insert nên write cost khác với `RecordRedirect` hiện tại.

HTTP redirect hiện ghi analytics bất đồng bộ/best-effort: HTTP 302 không chứng
minh ghi thành công. Nếu cần SLO end-to-end, chạy thêm HTTP load generator riêng,
đo 302/error/timeout và sau đó chờ ghi xong, đối chiếu delta database; không
coi các lệnh SQL bên dưới là kiểm thử HTTP.

## 16. An toàn và điều kiện trước khi chạy

1. Chỉ chạy trên **database test cô lập, có thể bỏ toàn bộ**, đã chạy migration
   của đúng phiên bản ứng dụng; tuyệt đối không dùng production hoặc database
   dùng chung. Xác nhận host, database và môi trường bằng `SELECT current_database(), inet_server_addr(), version();`.
   Fixture cố định `90000000-0000-4000-8000-000000000000`, username
   `analytics_perf_fixture`, link ID kết thúc `000000000001`–`000000000100`,
   code `perf-001`–`perf-100`. Nếu trùng, setup lỗi và rollback; không chạy lại
   để reset, không sửa/xóa fixture người khác.
2. Dùng `psql` và `pgbench` cùng major version PostgreSQL nếu có thể. Các lệnh
   dưới đây là PowerShell chạy tại repository root, với hai công cụ trên PATH.
   Cấu hình `PGHOST`, `PGPORT`, `PGUSER`, `PGDATABASE` bằng môi trường test;
   cấp credential qua cơ chế an toàn của PostgreSQL, không ghi vào file/log.
   Kiểm tra connection limit, disk, WAL, quota và quyền monitoring trước.
3. Ghi baseline hệ thống: cấu hình CPU/RAM/storage, PostgreSQL version và
   `max_connections`, pool, index, dữ liệu nền, autovacuum, độ trễ mạng,
   vị trí máy phát, cache và các workload khác. Đồng bộ đồng hồ. Không chạy
   nhiều bài trên cùng fixture trừ bài D có chủ ý.
4. Thiết lập ngưỡng dừng và người theo dõi trước khi chạy: ví dụ disk/WAL gần
   đầy, DB không còn kết nối quản trị, error tăng, hoặc hệ thống ảnh hưởng bên
   ngoài. Dừng generator bằng Ctrl+C và chờ transaction hiện hữu kết thúc.
   Kiểm tra trạng thái bằng kết nối quản trị. Không chạy 12 giờ không giám sát.
5. Chạy setup **một lần**. Giữa các lần chạy dùng database test mới nếu cần
   dữ liệu sạch; nếu tiếp tục trên database cũ phải ghi rõ số lượng trước/sau.
   Sau khi lưu kết quả, người vận hành xử lý vòng đời database test theo quy
   trình môi trường; script không tự xóa dữ liệu.

```powershell
psql -X -v ON_ERROR_STOP=1 -c "SELECT current_database(), inet_server_addr(), version();"
psql -X -v ON_ERROR_STOP=1 -f .\cmd\seed\ANALYTICS_PERF_SETUP.sql
psql -X -v ON_ERROR_STOP=1 -f .\cmd\seed\ANALYTICS_PERF_VERIFY.sql
```

`psql` và `pgbench` lấy database từ `PGDATABASE`; dừng ngay nếu lệnh setup
thất bại. Ví dụ dưới đây dùng các file log khác tên cho từng run; chọn thư mục
có đủ dung lượng và không trùng tên. Ghi cả stdout, stderr, exit code và phiên
bản pgbench. `-l` ghi từng giao dịch và có overhead/dung lượng đáng kể, đặc
biệt khi soak; đo thêm run không `-l` nếu cần so sánh overhead.

## 17. Cách đo và tiêu chí chấp nhận

- Mỗi run: chụp tổng raw trước; warm-up tách riêng; đo trong khoảng thời gian
  cố định; sau đó dừng writer, chờ tất cả transaction kết thúc, chạy verify.
  Ghi UTC bắt đầu/kết thúc, số client, thời lượng thực, TPS đề nghị và TPS
  hoàn tất, giao dịch thành công/thất bại/skipped, lỗi và exit code.
- `pgbench` báo latency trung bình; dùng log `-l` để tính p50/p95/p99 từ
  latency từng giao dịch thành công, đơn vị microsecond trong log, đổi sang
  ms. Không lấy trung bình p95 của các nấc. Với `-R`, latency bao gồm thời gian
  chờ lịch phát; dùng `-L` để nhận biết skipped nếu quá hạn. Ghi rõ cách tính.
- Đối soát: delta `fixture_raw_events` phải bằng tổng transaction ghi thực sự
  commit trong khoảng đo, kể cả warm-up nếu nằm giữa hai snapshot. Mỗi dòng
  verify phải có mọi `*_difference = 0`: raw = metric total, human/bot khớp,
  unique đánh dấu = visitor-day = distinct visitor/day = metric unique. Không
  cộng distinct theo ngày để suy ra distinct của cả khoảng.
- Với reader chạy đồng thời writer, từng statement thấy snapshot khác nhau:
  không so sánh các kết quả đọc tức thời như một snapshot nguyên tử. Chỉ
  đối soát sau khi dừng writer. Ghi lỗi/deadlock, lock wait, CPU, RAM,
  connections, IOPS, disk/WAL, checkpoint, replication lag nếu có, mỗi 1 phút
  (soak: ít nhất mỗi 5 phút). Thu thập bằng monitoring môi trường. Có thể chạy
  `psql -X -v ON_ERROR_STOP=1 -f .\cmd\seed\ANALYTICS_PERF_MONITOR.sql` từ
  kết nối quản trị dự phòng. Bộ đếm trong `pg_stat_database` là tích lũy cho
  toàn database, cần lấy delta giữa snapshot và lưu `stats_reset`; query age
  không phải thời gian chờ lock. Một số chi tiết session cần quyền monitoring.
- **Chưa có SLO sản phẩm trong repo.** Trước run điền ngưỡng riêng cho throughput,
  p95/p99, error/skipped, lock wait, thời gian phục hồi, disk và tăng tài nguyên.
  Không đánh dấu PASS khi thiếu ngưỡng hoặc thiếu số liệu. Tính nhất quán yêu
  cầu sai lệch bằng 0; mọi failure, skip hay kết nối không thành công phải
  được báo cáo riêng, không loại bỏ để làm đẹp kết quả.

Ví dụ tính percentile từ log của **một** run (pgbench log mặc định có client,
transaction, latency ở ba cột đầu; latency là số microsecond). Các dòng
`skipped`/`failed` không có latency số: vẫn phải ghi số của chúng từ output,
không coi là thành công. Không dùng `--aggregate-interval` khi tính cách này.

```powershell
$samples = @(Get-Content .\results\a-load.* | ForEach-Object {
  $fields = $_ -split '\s+'
  $us = 0.0
  if ($fields.Count -ge 3 -and [double]::TryParse($fields[2], [ref]$us)) {
    $us / 1000.0
  }
} | Sort-Object)
if ($samples.Count -eq 0) { throw "Khong co latency sample hop le" }
foreach ($p in 0.50, 0.95, 0.99) {
  $index = [math]::Ceiling($p * $samples.Count) - 1
  "{0:P0}: {1:N3} ms" -f $p, $samples[$index]
}
```

Tạo thư mục `results` thủ công trước khi chạy; không đưa log có thông tin nhạy
cảm vào git. Nếu log quá lớn để nạp vào RAM, dùng công cụ xử lý thống kê theo
luồng phù hợp và ghi phương pháp tính.

## 18. Test A – Concurrent Click Ingestion

**Mục tiêu:** đo throughput ghi và latency khi nhiều client ghi đồng thời,
kiểm tra không mất event/unique/metric đã commit. Dùng 100 link, visitor pool
lớn để phân tán contention; `-c` là số client. Chạy 100 → 250 → 500 cho Level
2, rồi 500 → 1.000 → 1.500 → 2.000 cho Level 3 nếu an toàn.

```powershell
pgbench -n -c 100 -j 1 -T 300 -P 10 -l --log-prefix=.\results\a-load -D link_count=100 -D visitor_pool=10000000 -f .\cmd\seed\ANALYTICS_PERF_WRITE.sql
psql -X -v ON_ERROR_STOP=1 -f .\cmd\seed\ANALYTICS_PERF_VERIFY.sql
```

Đổi `-c`, `-T` và prefix cho từng nấc, snapshot trước/sau; không chạy hai nấc
cùng lúc. Soak: dùng `-T 7200` rồi một run riêng `-T 43200` ở số client đã
được duyệt, theo dõi và lưu các mốc trong toàn bộ run.

| Run/level | Clients; thời gian | TPS đạt/đề nghị | p50/p95/p99 ms | Commit/fail/skip | Raw delta | Chênh lệch verify | CPU/RAM/WAL; lock | PASS/FAIL/chưa đủ dữ liệu |
| --- | --- | --- | --- | --- | --- | --- | --- | --- |
| A | | | | | | | | |

## 19. Test B – Hot Link / Hot Row Contention

**Mục tiêu:** cô lập tranh chấp trên một dòng `link_daily_metrics` cùng
link/ngày và, riêng biến thể cùng visitor, trên khóa unique visitor. So sánh
cùng client, duration và môi trường với A. Đo throughput, p95/p99, lock wait,
deadlock và độ đúng; không giả định DB sẽ chịu được mức client cao.

```powershell
# Một hot link, nhiều visitor
pgbench -n -c 100 -j 1 -T 300 -P 10 -l --log-prefix=.\results\b-hot -D link_count=1 -D visitor_pool=10000000 -f .\cmd\seed\ANALYTICS_PERF_WRITE.sql
# Một hot link, cùng visitor/ngày
pgbench -n -c 100 -j 1 -T 300 -P 10 -l --log-prefix=.\results\b-same-visitor -D link_count=1 -D visitor_pool=1 -f .\cmd\seed\ANALYTICS_PERF_WRITE.sql
psql -X -v ON_ERROR_STOP=1 -f .\cmd\seed\ANALYTICS_PERF_VERIFY.sql
```

Lặp nấc 100–500/500–2.000 và soak như A nếu đạt điều kiện an toàn. Visitor
`1` chỉ tăng daily unique một lần **nếu trước run chưa tồn tại**; dùng delta
hoặc database sạch, kể cả khi chạy qua ranh giới ngày UTC.

| Run/level | Link/visitor pool; clients | TPS; p95/p99 | Lock wait/deadlock | Commit/fail | Raw/unique delta | Verify | So sánh A; kết luận |
| --- | --- | --- | --- | --- | --- | --- | --- |
| B | | | | | | | |

## 20. Test C – Burst / Spike Traffic

**Mục tiêu:** đo khả năng hấp thụ spike 10x/20x về **offered TPS**, độ trễ,
skip, backlog và thời gian quay về ngưỡng baseline. Các pha sau chạy tuần tự:
baseline 5 phút, spike 10x 1 phút, recovery 5 phút, sau đó lặp với 20x. Đây
là các process riêng, có khoảng hở khởi động/kết nối; ghi timestamp và khoảng
hở thực tế, không tuyên bố là chuyển pha liên tục. Nếu cần spike không gián
đoạn, dùng scheduler/load generator bên ngoài.

```powershell
pgbench -n -c 100 -j 1 -T 300 -R 100 -L 1000 -P 10 -l --log-prefix=.\results\c-base -D link_count=1 -D visitor_pool=10000000 -f .\cmd\seed\ANALYTICS_PERF_WRITE.sql
pgbench -n -c 100 -j 1 -T 60 -R 1000 -L 1000 -P 10 -l --log-prefix=.\results\c-spike10 -D link_count=1 -D visitor_pool=10000000 -f .\cmd\seed\ANALYTICS_PERF_WRITE.sql
pgbench -n -c 100 -j 1 -T 300 -R 100 -L 1000 -P 10 -l --log-prefix=.\results\c-recovery10 -D link_count=1 -D visitor_pool=10000000 -f .\cmd\seed\ANALYTICS_PERF_WRITE.sql
```

Lặp với prefix mới và `-R 2000` cho 20x. `-L 1000` bỏ giao dịch quá hạn
1.000 ms; đây là ví dụ, cần phê duyệt ngưỡng. Nếu client không phát được
offered rate, báo generator saturation; không tuyên bố DB đã nhận đủ 10x/20x.
Recovery là thời gian từ khi pha recovery bắt đầu đến khi TPS, error và p95
trở lại ngưỡng đã định và duy trì trong thời gian đã định.

| Pha/UTC | Offered TPS | TPS đạt; commit/fail/skip | p95/p99 | Độ trễ lịch/backlog | Recovery; ngưỡng | Verify/kết luận |
| --- | --- | --- | --- | --- | --- | --- |
| Baseline | | | | | | |
| Spike 10x | | | | | | |
| Recovery 10x | | | | | | |
| Spike 20x | | | | | | |
| Recovery 20x | | | | | | |

## 21. Test D – Analytics Query Under Heavy Write

**Mục tiêu:** đo độ suy giảm đọc và ghi khi chạy đồng thời; so sánh reader
đơn lẻ, writer đơn lẻ và mixed trên cùng kích thước dữ liệu/cache. Reader
thực hiện ba câu SQL/transaction; p95/p99 transaction không phải latency
độc lập của từng câu. `-r` báo trung bình từng statement.

Đầu tiên chạy reader và writer riêng với duration, client và dữ liệu được ghi
lại. Sau đó dùng **hai terminal**, chạy writer trước, xác nhận `-P` báo tiến
độ rồi khởi động reader; cả hai dùng `link_count=1` để đọc link đang ghi:

```powershell
# Terminal 1: writer
pgbench -n -c 100 -j 1 -T 360 -P 10 -l --log-prefix=.\results\d-writer -D link_count=1 -D visitor_pool=10000000 -f .\cmd\seed\ANALYTICS_PERF_WRITE.sql
# Terminal 2: reader, khởi động khi writer đã hoạt động
pgbench -n -c 10 -j 1 -T 300 -P 10 -r -l --log-prefix=.\results\d-reader -D link_count=1 -f .\cmd\seed\ANALYTICS_PERF_READ.sql
```

Ghi khoảng overlap thực tế; nếu writer dừng trước reader thì run không hợp lệ.
Sau cả hai dừng, chạy verify. Lặp writer/reader theo ngân sách connection cho
Level 2/3 và soak 2–12 giờ nếu an toàn; tổng client là tổng hai process.
Lưu output `-r`, percentiles riêng từng process và DB resource/lock.

| Run | Writer/reader clients; overlap | Writer TPS/p95 | Reader txn TPS/p95/p99 | Mean từng statement | Errors/lock/resources | Verify; chênh so baseline |
| --- | --- | --- | --- | --- | --- | --- |
| Reader riêng | | | | | | |
| Writer riêng | | | | | | |
| Đồng thời | | | | | | |

## 22. Test E – Aggregation at Scale

**Mục tiêu:** đo overview distinct, time-series và channel ở 100K/1M/10M
event, chi phí đọc, plan, buffer và ảnh hưởng writer. Để kiểm tra kích thước
thực của link nóng, dùng một link; tổng transaction thành công mới là tổng
event được thêm. Chạy trên database sạch, đủ dung lượng, theo từng bậc:

```powershell
# 10 client x 10.000 giao dịch = tối đa 100.000 event nếu tất cả thành công.
pgbench -n -c 10 -j 1 -t 10000 -P 30 -D link_count=1 -D visitor_pool=10000000 -f .\cmd\seed\ANALYTICS_PERF_WRITE.sql
psql -X -v ON_ERROR_STOP=1 -f .\cmd\seed\ANALYTICS_PERF_VERIFY.sql
psql -X -v ON_ERROR_STOP=1 -f .\cmd\seed\ANALYTICS_PERF_EXPLAIN.sql
pgbench -n -c 10 -j 1 -T 300 -P 10 -r -l --log-prefix=.\results\e-100k -D link_count=1 -f .\cmd\seed\ANALYTICS_PERF_READ.sql
```

Từ 100K lên 1M chạy thêm `-t 90000` với 10 client; từ 1M lên 10M chạy
thêm `-t 900000`. Kiểm tra số event thực và lỗi sau từng bậc, không giả định
thành công; tuyệt đối không bắt đầu 10M trước khi kiểm tra disk/WAL/quota.
Chạy EXPLAIN và reader cho mỗi bậc, đổi log prefix. Phép đo là dữ liệu trong
một ngày với một channel, không đại diện cho 30 ngày/cardinality thực. Ghi
size, cache và buffer; tùy chọn chạy lại kèm writer như D. `EXPLAIN ANALYZE`
thực thi query và có overhead, không thay thế latency benchmark.

| Target/actual rows | Visitor cardinality; range | Clients; duration | Reader TPS/p95/p99 | Statement mean | Plan, buffers, temp spill | CPU/RAM/IO | Verify/kết luận |
| --- | --- | --- | --- | --- | --- | --- | --- |
| 100K | | | | | | | |
| 1M | | | | | | | |
| 10M | | | | | | | |

## 23. Nhật ký run và kết luận

| Trường | Giá trị |
| --- | --- |
| Run ID; người thực hiện; ngày giờ UTC | |
| Commit/version ứng dụng; PostgreSQL/pgbench version | |
| Môi trường test, phần cứng, network, `max_connections`, pool/index | |
| Tải nền, số rows ban đầu/cuối, warm-up, cache, database UTC | |
| Ngưỡng SLO và ngưỡng dừng đã duyệt | |
| Lệnh, client, offered rate, thời lượng thực, phiên bản script | |
| Đường dẫn stdout/stderr, raw log, monitoring, EXPLAIN | |
| p50/p95/p99, TPS, commit/fail/skip, exit code | |
| Verify trước/sau; raw delta và sai lệch | |
| Đỉnh CPU/RAM/IO/WAL, lock/deadlock, thời gian phục hồi | |
| Kết luận PASS/FAIL/chưa đủ dữ liệu; giới hạn và hành động tiếp theo | |
