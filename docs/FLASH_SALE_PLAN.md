# Flash Sale Engine — Implementation Plan (v2.1)

> **Revision note (2026-12-08):** v1 assumed `POST /orders` runs through the Checkout Saga. It does not — it runs `checkoutService.CreateOrder` (plain local DB tx). v2 adds **Phase 0** to fix latent saga bugs and switch checkout onto the saga before any flash-sale work, and closes the 5 blockers found in review (release path, idempotent release, Redis item metadata, cross-service `sold_count`, k6 rate limiting). v2.1 refines 5 implementation invariants (`OrderNumber` fallback before tombstone, partial unique indexes for `NULL` variants, `volatile-lru` without `EXPIRE` on `fs:*`, per-item reservation keys for multi-item orders, and canonical `item_key` inside `fs:item`).

## Goal
Replace the hardcoded homepage Flash Deals countdown (`frontend/apps/storefront/src/components/home/flash-deals.tsx`) and static 4-product slice (`frontend/apps/storefront/src/app/(shop)/page.tsx`) with a production-grade **Flash Sale Engine**:
- Scheduled & active campaigns managed from the Admin Dashboard.
- **Redis Lua atomic slot reservation** in front of inventory (zero oversell, fail fast under burst).
- Reservation compensated by the **Checkout Saga** (failure/crash) and by **order cancellation/expiry** (post-order), idempotently.
- **k6 concurrency proof** (500 distinct users competing for 10 slots → exactly 10 `201`, 490 `409`, 0 oversell, 0 `5xx`).

> **VPS Budget Constraint (1 vCPU / 2 GB RAM):** No new container. Campaign CRUD lives in `catalog`; reservation/compensation lives in `order` (saga). Shared Postgres + Redis.

## Delivery
| PR | Scope | Estimate |
|---|---|---|
| **PR1** | Phase 0 — Saga hardening + switch `POST /orders` to saga | 7–9h |
| **PR2** | Phases 1–4 — Flash Sale Engine | 14–16h |
| | **Total** | **21–25h** |

PR1 ships and soaks independently before PR2 starts.

---

## Architecture Overview

```
Storefront / k6
   │
   ├── GET /api/v1/flash-sales/active  ──► Catalog (DB + Redis remaining, Cache-Control 5s)
   │
   └── POST /api/v1/orders             ──► Order: OrderSagaOrchestrator
                                              │
                                              ├─ VALIDATE           (catalog snapshot, variants, flash item lookup in Redis)
                                              ├─ RESERVE_FLASH_SALE (Lua: window + per-user + stock, writes resv:{order_uuid})
                                              ├─ RESERVE_STOCK      (inventory gRPC, ref = order_uuid)
                                              ├─ APPLY_COUPON       (coupon gRPC)
                                              └─ PERSIST_ORDER + CAS Confirm (one DB tx, outbox order.created)

   Compensation (saga failure / recovery worker) ──► release.lua(order_uuid) + restore stock + release coupon
   Post-order cancel / payment expiry            ──► outbox order.cancelled ──► order consumer: release.lua(order_uuid)
                                                                            └► inventory consumer: restore stock
   order.created / order.cancelled               ──► catalog consumer: sold_count ± qty (idempotent by order_uuid)
```

**Invariant:** every Redis reservation is keyed by `order_uuid`, and release is a no-op unless that reservation key still exists. Every release path is therefore safe to run more than once, in any order.

---

## Phase 0 — Saga Hardening & Checkout Switch (PR1, ~7–9h)

All edits in `backend/gomod/services/order` unless noted. Run GitNexus `impact` on `ExecuteCheckoutSaga`, `CompensateSaga`, `CreateOrder`, `CancelOrder`, `CancelExpiredOrder` first — checkout is the critical path.

### 0.1 Critical fixes
1. **Saga compensation never restores stock.**
   - `CompensateSaga` restores with `refType "order"`, the same type as the deduction. Inventory's idempotency check (`inventory_service.go` `RestoreStockWithRef`, lookup by `(refType, refID, product)`) finds the deduction movement and skips the restore.
   - Fix: restore with `refType "order_cancel"` (already in inventory's deduction-verification allow-list, so tombstones still work), and send `ProductUUID` in `RestoreItem` (not only `ProductID`) so nullable `product_id` rows resolve.
   - Test: inventory integration test — deduct (ref X, `order`) → restore (ref X, `order_cancel`) → stock back to original; second restore → unchanged.
2. **Compensation runs on the request context.**
   - A client disconnect cancels ctx, so restore/`ScheduleRetry` fail immediately and the saga stays `STARTED` until the worker (~2.5 min).
   - Fix: `compCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)` for `compensateAndFail` and for all steps after the first side effect.
   - Test: cancel ctx after `RESERVE_STOCK` → saga ends `FAILED`, stock restored.
3. **Shipping fee is client-controlled.**
   - The saga falls back to the client fee when the validator is missing, the address has no district/ward, or the carrier call fails. `checkoutService` never validates.
   - Fix: server-side fee is mandatory. Require `district_id` + `ward_code`; validator error → `503 Service Unavailable` ("Unable to calculate shipping fee, please try again"). Compute weight from catalog snapshot instead of the hardcoded `500`.
   - Verify `WithShippingValidator` is wired in `app.go`.

### 0.2 Medium fixes
1. **Unbounded retries.** Add `max_attempts` (default 10) to `ClaimStaleSagas`/`ScheduleSagaRetry`; beyond it set state `STUCK`, log at error level with `order_uuid` + `failure_reason`. Migration adds `STUCK` to the state check (if constrained).
2. **Unify stock references on `order_uuid`.** Saga deducts with `order_uuid`; `CancelOrder`/`CancelExpiredOrder` restore via gRPC with `OrderNumber`; the inventory `order.cancelled` consumer restores with `OrderUUID`. Remove the gRPC restore from `order_lifecycle_service.go` and let the inventory consumer own post-order restores (keeps one path, one ref).
   - Pre-condition: confirm the inventory `order.cancelled` consumer is wired and its outbox topic is delivered.
   - Back-compat: orders created by the old `checkoutService` were deducted with `OrderNumber`, and `RestoreStockWithRef` writes a `0`-qty `"order_cancelled"` tombstone (returning `nil`) when no `"order"` movement matches `refID`. Pass `legacyRefID = OrderNumber` (or check `OrderUUID` then `OrderNumber` inside `RestoreStockWithRef`) **before** writing a tombstone, and guard the initial idempotency lookup against existing `"order_cancelled"` tombstones so retries never insert duplicate tombstones.
3. **Dead roll-forward branch.** `checkpoint(SagaStepComplete)` runs after `Confirm`, so `UpdateSagaStep ... WHERE state='STARTED'` never matches and `OrderPersisted` is never stored. Remove the post-confirm checkpoint and the `snapshot.OrderPersisted` branch in `CompensateSaga` (the in-tx CAS Confirm already covers it); document why.

### 0.3 Parity with `checkoutService` (required before switching)
1. Variant resolution (price, SKU, title, image) — port `order_checkout_service.go` L156–195; persist `OrderItemVariantUuid` / `OrderItemVariantTitle`.
2. Duplicate-line key `product_uuid:variant_uuid`; fix `len(productSnapshots) != len(input.Items)` to compare against unique product UUIDs.
3. Coupon `SetNX` lock (`lock:coupon:{code}:{user_id}`, 10s).
4. Parity test suite: run the `order_checkout_service_test.go` scenarios against the orchestrator.

### 0.4 Switch
1. `app.go`: `orderService.SetCheckoutService(sagaOrchestrator)`.
2. Keep `checkoutService` code for one release behind env `CHECKOUT_ENGINE=legacy|saga` (default `saga`) for rollback; delete in PR2.

### 0.5 Gates
- `go test -race ./services/order/... ./services/inventory/...`
- Failure-injection tests (`saga_failure_injection_test.go`) extended for: stock restore actually changes stock, ctx cancellation, `STUCK` transition.
- Manual: place → cancel → stock restored once; place → let payment expire → stock restored once.
- GitNexus `detect-changes --scope all` before commit.

---

## Phase 1 — Schema & Redis Lua Layer (PR2, ~3h)

### 1.1 Postgres (`catalog` service)
- `flash_sales`: `id` SERIAL PK, `uuid` UUID UNIQUE, `title` VARCHAR, `starts_at` TIMESTAMPTZ, `ends_at` TIMESTAMPTZ, `status` (`scheduled | active | ended | cancelled`), `created_at`, `updated_at`. `CHECK (ends_at > starts_at)`.
- `flash_sale_items`: `id` SERIAL PK, `flash_sale_id` FK, `product_uuid` UUID, `variant_uuid` UUID NULL, `sale_price` NUMERIC(12,2), `quota` INT > 0, `sold_count` INT DEFAULT 0 `CHECK (sold_count >= 0)`, `per_user_limit` INT DEFAULT 1; enforced by two partial unique indexes (`(flash_sale_id, product_uuid) WHERE variant_uuid IS NULL` and `(flash_sale_id, product_uuid, variant_uuid) WHERE variant_uuid IS NOT NULL`) so `NULL` variant rows cannot duplicate.
- `flash_sale_sales` (idempotency ledger for `sold_count`): `order_uuid`, `flash_sale_item_id`, `qty`, `state` (`sold | released`), `PRIMARY KEY (order_uuid, flash_sale_item_id)`.
- **No overlap rule:** a product/variant may belong to at most one non-cancelled campaign whose window overlaps (validated in service).
- **Variant rule:** `variant_uuid NULL` = sale applies to every variant at `sale_price`; non-null = that variant only.

### 1.2 Redis keys (`volatile-lru` policy, no `EXPIRE` on active `fs:*`)
| Key | Type | Content | Lifecycle |
|---|---|---|---|
| `fs:item:{product_uuid}[:{variant_uuid}]` | HASH | `sale_uuid, item_key, price, limit, start, end` (unix s) | No `EXPIRE`; purged by catalog 1-min ticker at `end + 24h` |
| `fs:stock:{sale_uuid}:{item_key}` | STRING | remaining slots | No `EXPIRE`; purged by catalog 1-min ticker at `end + 24h` |
| `fs:user:{sale_uuid}:{item_key}:{user_uuid}` | STRING | qty held by user | No `EXPIRE`; purged by catalog 1-min ticker at `end + 24h` |
| `fs:resv:{order_uuid}:{item_key}` | HASH | `sale_uuid, item_key, user_uuid, qty` | No `EXPIRE`; deleted on release or purged at `end + 24h` |
| `fs:order_resvs:{order_uuid}` | SET | `{item_key, ...}` reserved by this order | No `EXPIRE`; deleted on release or purged at `end + 24h` |

- **Canonical `item_key`:** stored inside `fs:item` HASH — `{product_uuid}` when `variant_uuid IS NULL` (product-wide sale shares one quota/user-limit pool across all variants), `{product_uuid}:{variant_uuid}` when variant-scoped.
- **Eviction:** Redis `maxmemory-policy` is instance-wide across all logical DBs, so switch `goshop-redis` from `allkeys-lru` to `volatile-lru` and keep `fs:*` keys persistent (no `EXPIRE`). All standard cache keys carry TTLs and continue to LRU-evict normally, while `fs:*` keys are 100% immune to eviction and cleaned up explicitly by the catalog ticker after `ends_at + 24h`.
- **Missing keys during an active window → fail closed** (`503`), never fall back to DB counts (`sold_count` is eventually consistent).
- **Rebuild:** admin action "Resync Redis" recomputes `stock = quota - SUM(qty WHERE state='sold')` from `flash_sale_sales`.

### 1.3 Lua scripts (`order` service, loaded via `SCRIPT LOAD` / `EVALSHA` with `NOSCRIPT` fallback)
- `reserve_flash_sale.lua` (KEYS: item, stock, user, resv_item, order_resvs_set):
  1. `now = redis.call('TIME')` — never trust app clocks.
  2. If `resv_item` (`fs:resv:{order_uuid}:{item_key}`) exists → return `OK` (idempotent retry per item).
  3. Check `start <= now < end` → else `NOT_ACTIVE`.
  4. Check `user + qty <= limit` → else `USER_LIMIT`.
  5. Check `stock >= qty` → else `SOLD_OUT`.
  6. `DECRBY stock`, `INCRBY user`, `HSET resv_item ...`, `SADD order_resvs_set item_key`. Return `OK` + `price`.
- `release_flash_sale.lua` (KEYS: order_resvs_set; derives `fs:resv:{order_uuid}:{item_key}`, stock, user per member):
  1. `SMEMBERS order_resvs_set`; if empty → return `NOOP`.
  2. For each `item_key`: `HGETALL resv_item`; if present, `INCRBY stock qty`, `DECRBY user qty` (clamp ≥ 0), `DEL resv_item`.
  3. `DEL order_resvs_set`. Return `RELEASED`.
- Multi-item orders: one `EVAL` per flash item (distinct `resv_item` key per `item_key`); on any failure call `release_flash_sale.lua(order_uuid)` to atomically roll back every item already reserved in the same step.

### 1.4 Tests
- Miniredis/real Redis concurrency test (`go test -race`): 100 goroutines, 5 slots → exactly 5 `OK`, 95 `SOLD_OUT`.
- Idempotency: reserve twice same `order_uuid` → stock decremented once; release twice → incremented once.
- Window: `TIME` before start / after end → `NOT_ACTIVE`.

---

## Phase 2 — Backend APIs & Saga Integration (PR2, ~5h)

### 2.1 Catalog
- Public `GET /api/v1/flash-sales/active` → `{ uuid, title, starts_at, ends_at, server_time, items: [{ product_uuid, variant_uuid, product_name, slug, image_url, original_price, sale_price, quota, remaining, per_user_limit }] }`.
  - `remaining` from Redis `fs:stock`; if missing, return `quota - sold_count` **for display only**.
  - `Cache-Control: public, max-age=5, stale-while-revalidate=15`.
- Admin (role-guarded):
  - `GET /api/v1/admin/flash-sales`
  - `POST /api/v1/admin/flash-sales` — validate `quota <= available stock` (inventory gRPC), no overlap, then pre-warm Redis.
  - `PATCH /api/v1/admin/flash-sales/:uuid` — edit only while `scheduled`; `cancel` allowed anytime (purges `fs:item`, keeps `fs:resv` so pending orders still release cleanly).
  - `POST /api/v1/admin/flash-sales/:uuid/resync` — rebuild Redis from ledger.
  - `DELETE` — only `scheduled` campaigns with zero sales; otherwise `409` ("Campaign has orders; cancel it instead").
- Status transitions `scheduled → active → ended` via a lightweight ticker in the existing catalog process (1 min) — informational only; Lua enforces the window.
- Consumer `order.created` / `order.cancelled` → insert/update `flash_sale_sales` and adjust `sold_count` in the same tx (idempotent by PK). Requires `flash_sale_uuid` + `qty` on order items (see 2.2).

### 2.2 Order (saga)
1. **VALIDATE:** for each line, `HGETALL fs:item:{product}:{variant}` first (when variant present), then `HGETALL fs:item:{product}`. Read canonical `item_key` and `sale_price` from the matched Redis HASH (never from client) so product-wide sales share `{product}` across variants.
2. **New step `RESERVE_FLASH_SALE`** (before `RESERVE_STOCK`): checkpoint intent (`snapshot.FlashReservations`) → run `reserve.lua` per flash line.
   - `SOLD_OUT` → `409` "This flash sale item is sold out".
   - `USER_LIMIT` → `409` "You have reached the purchase limit for this flash sale item".
   - `NOT_ACTIVE` → `409` "This flash sale is not active".
   - Redis unavailable → `503`.
3. **Pricing:** flash lines priced at `sale_price`. **Coupon policy:** coupons apply only to non-flash lines (exclude flash subtotal from coupon base). Document in UI.
4. **Persist:** add `order_item_flash_sale_uuid UUID NULL` to `order_items` (migration); include in `order.created` / `order.cancelled` outbox items.
5. **Compensation:** `CompensateSaga` calls `release.lua(order_uuid)` before stock restore (no-op if never reserved).
6. **Post-order release:** order-service consumer on its own `order.cancelled` event (or inline after `CancelOrder` / `CancelExpiredOrder` commit, using a detached ctx) calls `release.lua(order_uuid)`. Idempotent by design; covers user cancel, admin bulk cancel, and 15-min payment expiry.
7. **COD orders:** slot stays consumed until delivered or cancelled (no expiry). Documented.

### 2.3 OpenAPI & client
- Regenerate Swagger and `@goshop/api-client`.

---

## Phase 3 — Storefront & Admin UI (PR2, ~3h)

### 3.1 Storefront
- `src/app/(shop)/page.tsx`: fetch `/api/v1/flash-sales/active` alongside homepage shelves; render nothing when no active campaign.
- `src/components/home/flash-deals.tsx`:
  - On mount compute `offset = server_time - Date.now()` once; countdown = `ends_at - (Date.now() + offset)`. Remove hardcoded `{ hours: 2, minutes: 45, seconds: 18 }`.
  - On reaching zero: show "Ended" and stop the interval; `router.refresh()` once.
  - Show `sale_price`, discount badge, progress bar ("Sold X / Y" or "Only Z left").
- Product detail & checkout: flash badge, `sale_price`, "Limit N per customer"; map `409` codes to toasts ("Sold out", "Purchase limit reached", "Flash sale has ended"); note that coupons do not apply to flash items.

### 3.2 Admin dashboard
- Sidebar route `/flash-sales`.
- Table: status, window, sold/quota progress, actions (Edit / Cancel / Resync / Delete as allowed).
- Create/Edit drawer: product (+ optional variant) picker, `sale_price`, `quota` (shows available stock), `per_user_limit`, `starts_at`, `ends_at`. Zod schema input/output types aligned with React Hook Form.

---

## Phase 4 — k6 Race-Condition Proof & Verification (PR2, ~2h)

1. **Seed script** `scripts/loadtest/seed_flash_users.(ps1|go)`: create 500 test users, export JWTs to `scripts/loadtest/.tokens.json` (git-ignored); create a campaign with `quota = 10`, `per_user_limit = 1`, inventory stock ≥ 10.
2. **Rate limiter:** the per-IP limiter (`shared/pkg/middleware/rate_limiter_middleware.go`) would return `429`. Run k6 in a dedicated test env with limits raised via env config — never a bypass header in production builds.
3. **k6 script** `scripts/loadtest/flash_sale_race.js`: 500 VUs, 1 iteration each, each VU uses its own token + unique `idempotency_key`, all fire `POST /api/v1/orders` together (`per-vu-iterations` + start barrier).
4. **Assertions:**
   - `201 == 10`, `409 == 490`, `5xx == 0`, `429 == 0`.
   - Post-run: Redis `fs:stock == 0`; `SELECT COUNT(*) FROM order_items WHERE order_item_flash_sale_uuid = $1` = 10; after consumers drain, `sold_count == 10`.
   - Cancel 3 orders → `fs:stock == 3`, `sold_count == 7`; cancel the same 3 again → unchanged.
5. **Regression gates:**
   - `go test -race ./...` for `catalog`, `order`, `inventory`.
   - `pnpm --filter storefront build`, `pnpm --filter dashboard build`.
   - GitNexus `impact` before each Go symbol edit; `detect-changes --scope all` before each commit.

---

## Open Decisions (defaults chosen; change before PR2 if needed)
| Topic | Default |
|---|---|
| Coupon on flash items | Not applicable (flash lines excluded from coupon base) |
| Variant scope | `variant_uuid NULL` = all variants |
| Redis eviction | `volatile-lru` on shared Redis + no `EXPIRE` on `fs:*` (ticker purges at `end + 24h`) |
| COD slot hold | Held until delivered/cancelled |
| Legacy checkout | Kept behind `CHECKOUT_ENGINE` for one release, removed in PR2 |
