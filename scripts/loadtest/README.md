# 🚀 GOshop Performance & Load Testing Suite (Grafana k6)

Bộ kịch bản kiểm thử hiệu năng và sức tải hệ thống chạy trên **Grafana k6 (Docker)**, không cần cài đặt thêm runtime trên máy.

---

## 📋 Các kịch bản có sẵn

| Lệnh              | Kịch bản        | Mục đích                                                               | Số lượng Virtual Users (VUs) / Rate          |
| :---------------- | :-------------- | :--------------------------------------------------------------------- | :------------------------------------------- |
| `make loadtest`   | **Load Test**   | Kiểm tra hoạt động bình thường, đo P95 Latency & RPS với tải ổn định.  | Ramping arrival rate lên mức tiêu chuẩn      |
| `make stresstest` | **Stress Test** | Tìm điểm gãy (Breaking point), tải cực đại của DB & Go API.            | Ramping arrival rate lên tới 600 req/s       |
| `make spiketest`  | **Spike Test**  | Giả lập mở bán Flash Sale (lượng truy cập tăng vọt đột ngột trong 5s). | Đột biến từ baseline lên 1000 req/s trong 5s |

---

## ⚡ Hướng dẫn chạy nhanh

1. **Khởi động server Production** (để test Nginx Load Balancer & Multi-Instance Go):
   ```bash
   make prod
   ```

---

## Flash Sale 500-VU Race-Condition Proof

Proves zero oversell under 500 concurrent distinct buyers competing for 10 flash-sale slots (`201 == 10`, `409 == 490`, `5xx == 0`, `429 == 0`), plus idempotent Redis/Postgres release on order cancellation.

1. **Start dev stack with load-test rate limits** (env-only override, never a bypass header):
   ```powershell
   docker compose -f docker-compose.dev.yml -f docker-compose.loadtest.yml up -d api order catalog identity inventory
   ```
2. **Seed 500 users + active flash sale (`quota = 10`, `per_user_limit = 1`)**:
   ```powershell
   .\scripts\loadtest\seed_flash_users.ps1
   ```
   Exports git-ignored tokens to `scripts/loadtest/.tokens.json`.
3. **Run the 500-VU start-barrier race**:
   ```powershell
   k6 run scripts/loadtest/flash_sale_race.js
   ```
4. **Verify Redis stock, Postgres `order_items` / `sold_count`, and idempotent cancellation**:
   ```powershell
   .\scripts\loadtest\verify_flash_race.ps1
   ```

---

## Regular Inventory 500-VU / 50-Stock Zero-Overselling Proof

Proves zero oversell on regular (non-flash-sale) products under 500 concurrent distinct buyers competing for 50 units via PostgreSQL atomic `UPDATE ... WHERE quantity >= $2` + Order Saga (`201 == 50`, `409 == 450`, `5xx == 0`, `429 == 0`), plus idempotent Kafka stock restoration on order cancellation.

1. **Ensure API gateway has load-test rate limits**:
   ```powershell
   docker compose -f docker-compose.dev.yml -f docker-compose.loadtest.yml --env-file ./backend/.env up -d --no-deps api
   ```
2. **Seed 500 users + pick a regular product and set exact `stock = 50`**:
   ```powershell
   .\scripts\loadtest\setup_inventory_race.ps1
   ```
   Exports git-ignored tokens & target metadata to `scripts/loadtest/.inv-tokens.json`.
3. **Run the 500-VU start-barrier contention race**:
   ```powershell
   k6 run scripts/loadtest/inventory_race.js
   ```
4. **Verify PostgreSQL `inventory_stocks.quantity == 0`, active `orders == 50`, `stock_movements == -50`, and idempotent cancel restock**:
   ```powershell
   .\scripts\loadtest\verify_inventory_race.ps1
   ```


