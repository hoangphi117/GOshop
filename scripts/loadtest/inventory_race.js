import http from "k6/http";
import { check, sleep } from "k6";
import { Counter } from "k6/metrics";
import { SharedArray } from "k6/data";

// ============================================================================
// Regular Inventory 500-VU / 50-Stock Zero-Overselling Contention Proof
//
// Proves PostgreSQL atomic stock deduction (UPDATE ... WHERE quantity >= qty)
// + Order Saga under full concurrent contention with zero overselling:
//   500 concurrent buyers, 50 stock -> exactly 50 HTTP 201, 450 HTTP 409, 0 5xx.
//
// Prerequisites:
//   1. Start stack with loadtest rate limits:
//      docker compose -f docker-compose.dev.yml -f docker-compose.loadtest.yml --env-file ./backend/.env up -d api
//   2. Seed 500 distinct users + set regular product stock=50:
//      ./scripts/loadtest/setup_inventory_race.ps1
//   3. Run k6:
//      k6 run scripts/loadtest/inventory_race.js
//   4. Verify PostgreSQL stock==0, active order_items==50, and cancel restore:
//      ./scripts/loadtest/verify_inventory_race.ps1
// ============================================================================

const bundleList = new SharedArray("inv_tokens_bundle", function () {
  return [JSON.parse(open("./.inv-tokens.json"))];
});
const bundle = bundleList[0];

const VUS = parseInt(__ENV.VUS || String(bundle.users.length || 500), 10);
const EXPECTED_WINNERS = parseInt(
  __ENV.EXPECTED_WINNERS || String(bundle.quota || 50),
  10,
);
const EXPECTED_CONFLICTS = VUS - EXPECTED_WINNERS;
const BARRIER_MS = parseInt(__ENV.BARRIER_MS || "2500", 10);
const BASE_URL = (
  __ENV.BASE_URL ||
  bundle.base_url ||
  "http://localhost:8080"
).replace(/\/+$/, "");
const API_KEY = __ENV.API_KEY || bundle.api_key || "";
const RUN_ID = __ENV.RUN_ID || bundle.run_id || String(Date.now());

const invOrder201 = new Counter("inv_order_201");
const invOrder409 = new Counter("inv_order_409");
const invOrder429 = new Counter("inv_order_429");
const invOrder5xx = new Counter("inv_order_5xx");
const invOrderOther = new Counter("inv_order_other");

export const options = {
  summaryTrendStats: ["avg", "min", "med", "max", "p(90)", "p(95)", "p(99)"],
  scenarios: {
    inventory_race: {
      executor: "per-vu-iterations",
      vus: VUS,
      iterations: 1,
      maxDuration: "90s",
    },
  },
  thresholds: {
    inv_order_201: [`count==${EXPECTED_WINNERS}`],
    inv_order_409: [`count==${EXPECTED_CONFLICTS}`],
    inv_order_5xx: ["count==0"],
    inv_order_429: ["count==0"],
    inv_order_other: ["count==0"],
  },
};

export function setup() {
  if (!bundle || !Array.isArray(bundle.users) || bundle.users.length < VUS) {
    throw new Error(
      `Need at least ${VUS} seeded users in scripts/loadtest/.inv-tokens.json (run scripts/loadtest/setup_inventory_race.ps1 first)`,
    );
  }
  if (!bundle.product_uuid) {
    throw new Error("Missing product_uuid in .inv-tokens.json");
  }
  // Start barrier so all 500 VUs finish initialization and fire simultaneously.
  const startAtMs = Date.now() + BARRIER_MS;
  return { startAtMs };
}

export default function (data) {
  const user = bundle.users[__VU - 1];
  const waitMs = data.startAtMs - Date.now();
  if (waitMs > 0) {
    sleep(waitMs / 1000);
  }

  const idemKey = `inv-race-${RUN_ID}-vu${__VU}`;
  const payload = JSON.stringify({
    items: [{ product_uuid: bundle.product_uuid, quantity: 1 }],
    shipping_name: `Race Buyer ${__VU}`,
    shipping_phone: "0900000000",
    shipping_address: "123 Inventory Race Street, District 1, Ho Chi Minh City",
    shipping_fee: 30000,
    district_id: bundle.district_id || 1442,
    ward_code: bundle.ward_code || "21211",
    shipping_provider: "ghn",
    payment_method: 1,
    note: `k6-inv-race:${RUN_ID}`,
  });

  const headers = {
    "Content-Type": "application/json",
    Accept: "application/json",
    Authorization: `Bearer ${user.token}`,
    "X-Idempotency-Key": idemKey,
  };
  if (API_KEY) {
    headers["X-API-KEY"] = API_KEY;
  }

  const res = http.post(`${BASE_URL}/api/v1/orders`, payload, {
    headers,
    timeout: "30s",
    tags: { ep: "inventory_race_create_order" },
  });

  if (res.status === 201 || res.status === 200) {
    invOrder201.add(1);
  } else if (res.status === 409) {
    invOrder409.add(1);
  } else if (res.status === 429) {
    invOrder429.add(1);
  } else if (res.status >= 500 || res.status === 0) {
    invOrder5xx.add(1);
    console.error(
      `[VU ${__VU}] unexpected ${res.status}: ${String(res.body || "").slice(0, 200)}`,
    );
  } else {
    invOrderOther.add(1);
    console.error(
      `[VU ${__VU}] unexpected HTTP ${res.status}: ${String(res.body || "").slice(0, 200)}`,
    );
  }

  check(res, {
    "valid contention outcome (201 or 409)": (r) =>
      r.status === 201 || r.status === 200 || r.status === 409,
  });
}

export function handleSummary(data) {
  const getCount = (name) =>
    data.metrics[name] && data.metrics[name].values
      ? data.metrics[name].values.count || 0
      : 0;
  const c201 = getCount("inv_order_201");
  const c409 = getCount("inv_order_409");
  const c429 = getCount("inv_order_429");
  const c5xx = getCount("inv_order_5xx");
  const cOther = getCount("inv_order_other");
  const dur =
    data.metrics.http_req_duration && data.metrics.http_req_duration.values
      ? data.metrics.http_req_duration.values
      : {};
  const passed =
    c201 === EXPECTED_WINNERS &&
    c409 === EXPECTED_CONFLICTS &&
    c429 === 0 &&
    c5xx === 0 &&
    cOther === 0;

  const lines = [
    "",
    "================================================================",
    "  REGULAR INVENTORY ZERO-OVERSELLING PROOF (500 VUs / 50 STOCK) ",
    "================================================================",
    `  Run ID         : ${RUN_ID}`,
    `  Product UUID   : ${bundle.product_uuid} (${bundle.product_name || ""})`,
    `  Concurrent VUs : ${VUS}`,
    `  Initial Stock  : ${EXPECTED_WINNERS}`,
    "----------------------------------------------------------------",
    `  HTTP 201 (Won) : ${c201}  (expected ${EXPECTED_WINNERS})`,
    `  HTTP 409 (OOS) : ${c409}  (expected ${EXPECTED_CONFLICTS})`,
    `  HTTP 429       : ${c429}  (expected 0)`,
    `  HTTP 5xx/Err   : ${c5xx}  (expected 0)`,
    `  Other HTTP     : ${cOther}  (expected 0)`,
    `  Oversold       : ${Math.max(0, c201 - EXPECTED_WINNERS)}`,
    `  Latency p50    : ${(dur.med || 0).toFixed(1)} ms`,
    `  Latency p95    : ${(dur["p(95)"] || 0).toFixed(1)} ms`,
    `  Latency p99    : ${(dur["p(99)"] || 0).toFixed(1)} ms`,
    `  Verdict        : ${passed ? "PASS (0 OVERSOLD)" : "FAIL"}`,
    "================================================================",
    "",
  ];

  return {
    stdout: lines.join("\n"),
    "scripts/loadtest/.inv-race-summary.json": JSON.stringify(
      {
        run_id: RUN_ID,
        product_uuid: bundle.product_uuid,
        product_name: bundle.product_name,
        vus: VUS,
        initial_stock: EXPECTED_WINNERS,
        http_201: c201,
        http_409: c409,
        http_429: c429,
        http_5xx: c5xx,
        http_other: cOther,
        oversold: Math.max(0, c201 - EXPECTED_WINNERS),
        p50_ms: dur.med || 0,
        p95_ms: dur["p(95)"] || 0,
        p99_ms: dur["p(99)"] || 0,
        passed,
      },
      null,
      2,
    ),
  };
}
