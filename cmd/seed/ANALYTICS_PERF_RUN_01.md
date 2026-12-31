# Nhật ký chuẩn bị và smoke test analytics — Bước 1 đến 6

## 1. Phạm vi và kết quả

Tài liệu này ghi lại quy trình đã thực hiện để chuẩn bị database benchmark và
chạy smoke test đầu tiên. Các bước 1–5 là chuẩn bị môi trường; bước 6 kiểm tra
thử workload ghi đồng thời và đối soát dữ liệu.

| Thông tin | Kết quả |
| --- | --- |
| Ngày ghi nhận | 27/12/2026 |
| Database test | `analytics_perf_test` |
| Công cụ | DBeaver, PowerShell, Docker Compose, PostgreSQL, pgbench |
| Workload | Ghi analytics trực tiếp vào PostgreSQL |
| Database client | 5 |
| Thread pgbench | 1 |
| Thời gian cấu hình | 30 giây |
| Transaction đã xử lý | 93.258 |
| Transaction lỗi | 0 |
| Raw event trước chạy | 0 |
| Raw event sau chạy | 93.258 |
| Raw delta | 93.258 |
| Các cột `_difference` | 0, theo xác nhận sau khi xem kết quả DBeaver |
| Latency trung bình | Khoảng 1,585 ms/transaction |
| TPS | Khoảng 3.109 transaction/giây |
| Kết luận | **PASS smoke test và đối soát**, trong phạm vi run này |

Số transaction, client, thread, thời lượng, số lỗi và latency được đọc từ
terminal đang hiển thị. TPS được ghi gần đúng; cần lưu output gốc nếu muốn giữ
đủ chữ số. Số raw trước/sau và kết quả các cột `_difference` do người thực hiện
xác nhận. Không có bản lưu output gốc được xác định trong nhật ký này.

## 2. Bước 1 — Kiểm tra Docker, pgbench và DBeaver

### Để làm gì?

Đảm bảo PostgreSQL đang chạy, có công cụ phát tải `pgbench`, và DBeaver có thể
kết nối tới PostgreSQL test.

### Đã thực hiện

Trong PowerShell tại thư mục dự án:

```powershell
cd C:\Users\pcbao\new-shortern-url
docker compose ps
docker compose exec -T postgres pgbench --version
```

Trong DBeaver, kết nối PostgreSQL local. Theo cấu hình Compose hiện tại:

| Trường | Giá trị |
| --- | --- |
| Host | `localhost` |
| Port | `5434` |
| User | `admin` |
| Database ban đầu | `bookmark` |
| Password | Sử dụng cấu hình của môi trường; không ghi vào nhật ký |

### Kết quả và ý nghĩa

Các công đoạn chuẩn bị được người thực hiện xác nhận là tốt; pgbench sau đó đã
chạy được và ghi kết quả. Điều này cho thấy các công cụ cần thiết có thể làm
việc trong run này, **không** chứng minh PostgreSQL đã được cấu hình cho hàng
trăm hay hàng nghìn client.

## 3. Bước 2 — Tạo database test và chuẩn bị schema

### Để làm gì?

Tạo nơi chứa dữ liệu benchmark riêng, đồng thời chuẩn bị cấu trúc bảng và index
cần thiết mà không sao chép dữ liệu nghiệp vụ của database nguồn.

### Đã thực hiện

Trong DBeaver, tạo database:

```sql
CREATE DATABASE analytics_perf_test;
```

Nếu database không hiện trong Database Navigator, refresh connection hoặc bật
**Show all databases**. Cũng có thể tạo connection mới với trường Database là
`analytics_perf_test`.

Trong PowerShell, lấy container và tạo thư mục tạm:

```powershell
$PgContainer = (docker compose ps -q postgres).Trim()
$BenchDir = (docker compose exec -T postgres mktemp -d /tmp/analytics-perf-XXXXXX).Trim()
$PgContainer
$BenchDir
```

Sao chép **schema only** từ `bookmark` vào database test:

```powershell
docker compose exec -T postgres pg_dump `
  -U admin --schema-only -d bookmark -f "$BenchDir/schema.sql"

docker compose exec -T postgres psql `
  -X -v ON_ERROR_STOP=1 -U admin -d analytics_perf_test `
  -f "$BenchDir/schema.sql"
```

Trong DBeaver, kết nối tới `analytics_perf_test` và xác nhận:

```sql
SELECT current_database(), inet_server_addr(), version();
```

Có thể kiểm tra bảng cần thiết:

```sql
SELECT
    to_regclass('public.users') AS users_table,
    to_regclass('public.short_links') AS links_table,
    to_regclass('public.link_click_events') AS events_table,
    to_regclass('public.link_unique_visitors') AS visitors_table,
    to_regclass('public.link_daily_metrics') AS metrics_table;
```

### Kết quả và ý nghĩa

Database đã được tạo; DBeaver hiển thị `analytics_perf_test`. Việc setup và
workload ghi sau đó chạy được cho thấy các bảng và constraint cần cho run đã
có mặt. Schema dump **không phải bản backup dữ liệu**.

Database riêng chỉ cách ly dữ liệu, không cách ly CPU, RAM, disk, WAL hoặc
connection nếu cùng PostgreSQL server. Chỉ benchmark trên môi trường test được
phép, không dùng production hay server dùng chung đang phục vụ công việc khác.

## 4. Bước 3 — Tạo fixture benchmark

### Để làm gì?

Tạo user và 100 short link dành riêng cho benchmark, tránh trộn kết quả với
fixture chức năng khác.

### Đã thực hiện

Trong SQL Editor của DBeaver, sau khi xác nhận đang kết nối
`analytics_perf_test`, chạy toàn bộ
[ANALYTICS_PERF_SETUP.sql](./ANALYTICS_PERF_SETUP.sql).

Script tạo user fixture và các link `perf-001` đến `perf-100`. Kiểm tra:

```sql
SELECT COUNT(*) AS fixture_links
FROM short_links
WHERE user_id = '90000000-0000-4000-8000-000000000000';
```

Kết quả mong đợi là `100`. Chạy thêm
[ANALYTICS_PERF_VERIFY.sql](./ANALYTICS_PERF_VERIFY.sql) trước khi tạo tải.

### Kết quả và ý nghĩa

Setup được người thực hiện xác nhận là tốt; workload sau đó ghi thành công trên
fixture và raw ban đầu là 0. Điều đó cho phép đo delta của run đầu tiên mà
không lẫn raw event fixture có trước.

**Lưu ý:** setup dùng ID và code cố định, chỉ chạy một lần trên database mới.
Nếu báo trùng, dừng kiểm tra; không tự xóa dữ liệu để chạy lại.

## 5. Bước 4 — Chuẩn bị workload và nơi lưu kết quả

### Để làm gì?

`pgbench` chạy bên trong container nên cần có file workload trong filesystem
của container. Kết quả cần giữ lâu dài nên lưu ra ngoài container.

### Đã thực hiện

Trong PowerShell ở thư mục dự án, với `$PgContainer` và `$BenchDir` của bước 2:

```powershell
docker cp .\cmd\seed\ANALYTICS_PERF_WRITE.sql `
  "${PgContainer}:${BenchDir}/write.sql"
docker cp .\cmd\seed\ANALYTICS_PERF_READ.sql `
  "${PgContainer}:${BenchDir}/read.sql"
docker compose exec -T postgres ls -l $BenchDir
```

Chuẩn bị thư mục lưu kết quả trên Windows:

```powershell
$RunRoot = ".\results\perf-$((Get-Date).ToString('yyyyMMdd-HHmmss'))"
New-Item -ItemType Directory -Path $RunRoot
```

### Kết quả và ý nghĩa

Workload write đã được pgbench đọc và thực thi trong smoke test. `$BenchDir` là
thư mục tạm **trong container**; `$RunRoot` là thư mục **trên Windows**. Biến
PowerShell chỉ tồn tại trong phiên hiện tại; cần ghi lại giá trị thực tế để
dùng ở terminal khác hoặc tìm lại log.

| Thông tin cần lưu | Giá trị thực tế |
| --- | --- |
| `$PgContainer` | Chưa ghi lại trong nhật ký |
| `$BenchDir` | Chưa ghi lại trong nhật ký |
| `$RunRoot` | Chưa ghi lại trong nhật ký |
| Output smoke test gốc | Chưa xác định file lưu |

Có thể xem lại biến khi cửa sổ PowerShell cũ vẫn còn:

```powershell
$PgContainer
$BenchDir
$RunRoot
```

Không coi `/tmp` trong container là nơi lưu trữ lâu dài. Không tự tạo một
`$BenchDir` mới rồi giả định nó chứa log/file của run cũ.

## 6. Bước 5 — Kiểm tra giới hạn connection

### Để làm gì?

Số client pgbench là số kết nối database, nên cần chừa connection cho DBeaver,
quản trị và các ứng dụng khác. Kiểm tra trước để tránh làm cạn connection.

### Đã thực hiện

Trong DBeaver:

```sql
SHOW max_connections;

SELECT state, COUNT(*) AS connections
FROM pg_stat_activity
GROUP BY state
ORDER BY connections DESC;
```

### Kết quả và ý nghĩa

Công đoạn được xác nhận là tốt và run 5 client đã hoàn tất. Giá trị thực tế
`max_connections` và số connection lúc kiểm tra **chưa được lưu** trong nhật
ký này; cần đo lại trước các run tiếp theo.

Chạy thành công 5 client **không** chứng minh có đủ capacity cho 100, 500 hoặc
2.000 client. Không tự tăng giới hạn trên server dùng chung.

## 7. Bước 6 — Smoke test 5 client và đối soát

### Để làm gì?

Kiểm tra chuỗi hoạt động cơ bản: pgbench đọc workload, nhiều client ghi vào
fixture, raw event tăng tương ứng, và ba bảng analytics nhất quán sau khi
writer kết thúc.

### Bước 6.1 — Ghi baseline

Trong DBeaver, trước khi chạy:

```sql
SELECT COUNT(*) AS fixture_raw_events
FROM link_click_events
WHERE short_link_id IN (
    SELECT id
    FROM short_links
    WHERE user_id = '90000000-0000-4000-8000-000000000000'
);
```

Kết quả người thực hiện xác nhận: **0**.

### Bước 6.2 — Phát tải nhỏ

Trong PowerShell, với `$BenchDir` trỏ đến thư mục đã chuẩn bị:

```powershell
docker compose exec -T postgres pgbench `
  -U admin `
  -d analytics_perf_test `
  -n `
  -c 5 `
  -j 1 `
  -T 30 `
  -P 5 `
  -D link_count=100 `
  -D visitor_pool=10000000 `
  -f "$BenchDir/write.sql"
```

| Tham số | Ý nghĩa |
| --- | --- |
| `-c 5` | 5 database client |
| `-j 1` | 1 thread điều phối của pgbench |
| `-T 30` | Chạy theo thời gian cấu hình 30 giây |
| `-P 5` | Báo tiến độ mỗi 5 giây |
| `link_count=100` | Chọn ngẫu nhiên trong 100 link fixture |
| `visitor_pool=10000000` | Chọn visitor giả lập từ pool lớn; vẫn có thể trùng |

Terminal hiển thị **93.258 transaction đã xử lý**, **0 transaction lỗi**,
latency trung bình khoảng **1,585 ms** và TPS khoảng **3.109**. Đây là số liệu
của run nhỏ, không phải cam kết hiệu năng.

### Bước 6.3 — Kiểm tra sau khi writer dừng

Trong DBeaver, chạy toàn bộ
[ANALYTICS_PERF_VERIFY.sql](./ANALYTICS_PERF_VERIFY.sql).

Người thực hiện xác nhận:

| Kiểm tra | Kết quả |
| --- | ---: |
| Raw trước | 0 |
| Raw sau | 93.258 |
| Raw delta: sau − trước | 93.258 |
| Transaction pgbench đã xử lý | 93.258 |
| Mọi cột `_difference` | 0 |

Mỗi dòng verify tương ứng một link/ngày UTC. Chênh lệch bằng 0 xác nhận trên
các dòng được kiểm tra: raw total/human/bot khớp metric, số visitor-day khớp
distinct visitor, và unique đánh dấu trên raw khớp metric unique.

### Bước 6.4 — Kết luận smoke test

93.258 raw event tăng thêm bằng 93.258 transaction được xử lý; không có
transaction lỗi được pgbench báo cáo; các chênh lệch đối soát đều bằng 0.
Do đó smoke test và đối soát của **run 5 client này** đạt.

## 8. Sau sáu bước đã chứng minh được gì?

1. Môi trường test đã đủ để chạy workload PostgreSQL và đối soát fixture.
2. Với workload, dữ liệu và cấu hình của run này, 5 client đã hoàn thành
   93.258 transaction trong thời gian cấu hình 30 giây, không có lỗi được
   pgbench báo cáo.
3. Sau run, số raw event tăng đúng bằng transaction đã xử lý và các tổng
   raw/visitor/metric được đối soát theo link/ngày UTC đều khớp.

### Chưa chứng minh được

- Khả năng phục vụ 100–2.000 client, 10x/20x spike, hoặc soak 2–12 giờ.
- Hiệu năng hay tính đầy đủ của **HTTP redirect và ứng dụng**: script ghi trực
  tiếp vào PostgreSQL; không đi qua handler, network HTTP, pool hoặc goroutine.
- p95/p99, vì run smoke test minh họa không bật `-l` và không có log latency
  từng transaction được xác nhận lưu lại.
- Các SLO sản phẩm hoặc khả năng phục hồi khi lỗi, mất kết nối, restart.
- Con số TPS trên là mức ổn định trong môi trường khác hay ở scale lớn hơn.

## 9. Ghi chú để chạy lại và bước tiếp theo

- Ghi lại commit ứng dụng, PostgreSQL/pgbench version, `max_connections`,
  CPU/RAM/storage, index, dữ liệu nền, thời điểm bắt đầu/kết thúc, lệnh và
  output trước mỗi run chính thức.
- Database hiện đã có **93.258 fixture raw event sau smoke test** theo số liệu
  đã xác nhận; các run sau phải chụp lại số trước/sau và so **delta**, không
  so tổng sau với số transaction mới. Dữ liệu có thể đã đổi sau khi ghi nhật ký.
- Nếu cần baseline sạch, chuẩn bị database test mới và chạy setup một lần;
  không xóa dữ liệu khi chưa xác nhận phạm vi.
- Kiểm tra disk/WAL, tài nguyên, kết nối dự phòng và ngưỡng dừng trước khi tăng
  tải. Bắt đầu Test A theo từng nấc, không mặc định nhảy thẳng lên 100 client.
- Mỗi run chính thức cần lưu stdout/stderr, exit code và transaction log nếu
  cần percentile; log `-l` có thể rất lớn. Đối soát sau khi writer dừng.
- Kế hoạch và bảng kết quả A–E nằm trong
  [ANALYTICS_SCENARIOS.md](./ANALYTICS_SCENARIOS.md), mục 15 trở đi.
