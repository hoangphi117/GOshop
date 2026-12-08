import http from "k6/http";
import { check, sleep } from "k6";
import { Counter } from "k6/metrics";
import { SharedArray } from "k6/data";

// ============================================================================
// Flash Sale 500-VU Concurrency Race-Condition Proof
//
// Prerequisites:
//   1. Start stack with loadtest rate limits (no bypass header in prod):
//      docker compose -f docker-compose.dev.yml -f docker-compose.loadtest.yml up -d api order catalog identity inventory
//   2. Seed 500 distinct users + active flash sale (quota=10, per_user_limit=1):
//      ./scripts/loadtest/seed_flash_users.ps1
//   3. Run k6:
//      k6 run scripts/loadtest/flash_sale_race.js
//   4. Verify Postgres, Redis, and idempotent cancellation:
//      ./scripts/loadtest/verify_flash_race.ps1
// ============================================================================

const bundleList = new SharedArray("flash_tokens_bundle", function () {
  return [JSON.parse(open("./.tokens.json"))];
});
const bundle = bundleList[0];

const VUS = parseInt(__ENV.VUS || String(bundle.users.length || 500), 10);
const EXPECTED_WINNERS = parseInt(
  __ENV.EXPECTED_WINNERS || String(bundle.quota || 10),
  10,
);
const EXPECTED_CONFLICTS = VUS - EXPECTED_WINNERS;
const BARRIER_MS = parseInt(__ENV.BARRIER_MS || "2500", 10);
const BASE_URL = (__ENV.BASE_URL || bundle.base_url || "http://localhost:8080").replace(
  /\/+$/,
  "",
);
const API_KEY = __ENV.API_KEY || bundle.api_key || "";

const flashOrder201 = new Counter("flash_order_201");
const flashOrder409 = new Counter("flash_order_409");
const flashOrder429 = new Counter("flash_order_429");
const flashOrder5xx = new Counter("flash_order_5xx");
const flashOrderOther = new Counter("flash_order_other");

export const options = {
  scenarios: {
    flash_race: {
      executor: "per-vu-iterations",
      vus: VUS,
      iterations: 1,
      maxDuration: "60s",
    },
  },
  thresholds: {
    flash_order_201: [`count==${EXPECTED_WINNERS}`],
    flash_order_409: [`count==${EXPECTED_CONFLICTS}`],
    flash_order_5xx: ["count==0"],
    flash_order_429: ["count==0"],
    flash_order_other: ["count==0"],
  },
};

export function setup() {
  if (!bundle || !Array.isArray(bundle.users) || bundle.users.length < VUS) {
    throw new Error(
      `Need at least ${VUS} seeded users in scripts/loadtest/.tokens.json (run scripts/loadtest/seed_flash_users.ps1 first)`,
    );
  }
  if (!bundle.product_uuid || !bundle.flash_sale_uuid) {
    throw new Error("Missing product_uuid or flash_sale_uuid in .tokens.json");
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

  const idemKey = `flash-race-${bundle.flash_sale_uuid}-vu${__VU}-${data.startAtMs}`;
  const payload = JSON.stringify({
    items: [{ product_uuid: bundle.product_uuid, quantity: 1 }],
    shipping_name: `Flash Buyer ${__VU}`,
    shipping_phone: "0900000000",
    shipping_address: "123 Flash Race Street, District 1, Ho Chi Minh City",
    shipping_fee: 30000,
    district_id: bundle.district_id || 1442,
    ward_code: bundle.ward_code || "21211",
    shipping_provider: "ghn",
    payment_method: 1,
    note: `k6 flash race VU ${__VU}`,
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
    timeout: "20s",
    tags: { ep: "flash_create_order" },
  });

  if (res.status === 201 || res.status === 200) {
    flashOrder201.add(1);
  } else if (res.status === 409) {
    flashOrder409.add(1);
  } else if (res.status === 429) {
    flashOrder429.add(1);
  } else if (res.status >= 500 || res.status === 0) {
    flashOrder5xx.add(1);
  } else {
    flashOrderOther.add(1);
  }

  check(res, {
    "status is 201 or 409 (no 429/5xx)": (r) =>
      r.status === 201 || r.status === 200 || r.status === 409,
  });
}

export function handleSummary(data) {
  const countOf = (name) =>
    (data.metrics[name] &&
      data.metrics[name].values &&
      data.metrics[name].values.count) ||
    0;

  const c201 = countOf("flash_order_201");
  const c409 = countOf("flash_order_409");
  const c429 = countOf("flash_order_429");
  const c5xx = countOf("flash_order_5xx");
  const cOther = countOf("flash_order_other");
  const p95 =
    (data.metrics.http_req_duration &&
      data.metrics.http_req_duration.values &&
      data.metrics.http_req_duration.values["p(95)"]) ||
    0;

  const passed =
    c201 === EXPECTED_WINNERS &&
    c409 === EXPECTED_CONFLICTS &&
    c429 === 0 &&
    c5xx === 0 &&
    cOther === 0;

  const report = [
    "",
    "=== Flash Sale Concurrency Race Proof ===",
    `Campaign : ${bundle.flash_sale_uuid}`,
    `Product  : ${bundle.product_uuid}`,
    `VUs      : ${VUS} (quota=${EXPECTED_WINNERS})`,
    `201 OK   : ${c201} (expected ${EXPECTED_WINNERS})`,
    `409 Conf : ${c409} (expected ${EXPECTED_CONFLICTS})`,
    `429 RL   : ${c429} (expected 0)`,
    `5xx Err  : ${c5xx} (expected 0)`,
    `Other    : ${cOther} (expected 0)`,
    `p95      : ${p95.toFixed(1)} ms`,
    `Verdict  : ${passed ? "PASS" : "FAIL"}`,
    "",
  ].join("\n");

  return {
    stdout: report,
    "scripts/loadtest/.race-summary.json": JSON.stringify(
      {
        flash_sale_uuid: bundle.flash_sale_uuid,
        product_uuid: bundle.product_uuid,
        vus: VUS,
        expected_winners: EXPECTED_WINNERS,
        counts: { "201": c201, "409": c409, "429": c429, "5xx": c5xx, other: cOther },
        p95_ms: p95,
        passed,
      },
      null,
      2,
    ),
  };
}
