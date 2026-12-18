import http from "k6/http";
import { check } from "k6";
import { Counter } from "k6/metrics";
import { SharedArray } from "k6/data";

// ============================================================================
// Multi-SKU Sustained Checkout Soak Test (Open Model + Zipfian 80/20)
//
// Proves sustained checkout throughput, zero 5xx, zero overselling across
// multiple SKUs, and clean outbox/Kafka drain under continuous write load.
//
// Prerequisites:
//   1. Start stack with loadtest overrides (includes latency-realistic GHN mock):
//      docker compose --env-file backend/.env -f docker-compose.dev.yml -f docker-compose.loadtest.yml up -d api order catalog identity inventory
//   2. Seed 200 users + 20 SKUs (1000 stock each):
//      ./scripts/loadtest/setup_soak_checkout.ps1
//   3. Run k6 soak test (default 20 orders/s for 2m + 15s warm-up):
//      k6 run scripts/loadtest/soak_checkout.js
//   4. Verify Postgres stock conservation, outbox drain, and container memory:
//      ./scripts/loadtest/verify_soak_checkout.ps1
// ============================================================================

const bundleList = new SharedArray("soak_tokens_bundle", function () {
  return [JSON.parse(open("./.soak-tokens.json"))];
});
const bundle = bundleList[0];

const WARMUP_RATE = parseInt(__ENV.WARMUP_RATE || "5", 10);
const RATE = parseInt(__ENV.RATE || "20", 10);
const WARMUP_DURATION = __ENV.WARMUP_DURATION || "15s";
const DURATION = __ENV.DURATION || "2m";
const COOLDOWN_DURATION = __ENV.COOLDOWN_DURATION || "10s";
const HOT_RATIO = parseFloat(__ENV.HOT_RATIO || "0.8");
const HOT_POOL_FRAC = parseFloat(__ENV.HOT_POOL_FRAC || "0.1");

const BASE_URL = (
  __ENV.BASE_URL ||
  bundle.base_url ||
  "http://127.0.0.1:8080"
).replace(/\/+$/, "");
const API_KEY = __ENV.API_KEY || bundle.api_key || "";
const RUN_ID = __ENV.RUN_ID || bundle.run_id || String(Date.now());

const soak201 = new Counter("soak_order_201");
const soak409 = new Counter("soak_order_409");
const soak429 = new Counter("soak_order_429");
const soak5xx = new Counter("soak_order_5xx");
const soakOther = new Counter("soak_order_other");

// Varied shipping destinations to exercise both shipping cache misses and hits.
const DESTINATIONS = [
  { district_id: 1442, ward_code: "21211" },
  { district_id: 1443, ward_code: "21212" },
  { district_id: 1444, ward_code: "21213" },
  { district_id: 1446, ward_code: "21214" },
  { district_id: 1447, ward_code: "21215" },
];

export const options = {
  summaryTrendStats: ["avg", "min", "med", "max", "p(90)", "p(95)", "p(99)"],
  scenarios: {
    checkout_soak: {
      executor: "ramping-arrival-rate",
      startRate: WARMUP_RATE,
      timeUnit: "1s",
      preAllocatedVUs: Math.max(40, RATE * 3),
      maxVUs: Math.max(150, RATE * 10),
      stages: [
        { target: WARMUP_RATE, duration: WARMUP_DURATION },
        { target: RATE, duration: "10s" },
        { target: RATE, duration: DURATION },
        { target: 0, duration: COOLDOWN_DURATION },
      ],
    },
  },
  thresholds: {
    "http_req_duration{ep:checkout}": ["p(95)<2000", "p(99)<4000"],
    soak_order_5xx: ["count==0"],
    soak_order_429: ["count==0"],
    soak_order_other: ["count==0"],
  },
};

function pickHot(arr) {
  const hotCount = Math.max(1, Math.ceil(arr.length * HOT_POOL_FRAC));
  if (Math.random() < HOT_RATIO) {
    return arr[Math.floor(Math.random() * hotCount)];
  }
  return arr[Math.floor(Math.random() * arr.length)];
}

export function setup() {
  if (!bundle || !Array.isArray(bundle.users) || bundle.users.length === 0) {
    throw new Error(
      "Missing users in scripts/loadtest/.soak-tokens.json (run setup_soak_checkout.ps1 first)",
    );
  }
  if (!Array.isArray(bundle.products) || bundle.products.length === 0) {
    throw new Error(
      "Missing products in scripts/loadtest/.soak-tokens.json (run setup_soak_checkout.ps1 first)",
    );
  }
  return {
    userCount: bundle.users.length,
    skuCount: bundle.products.length,
  };
}

export default function () {
  const userIdx = (__VU + __ITER) % bundle.users.length;
  const user = bundle.users[userIdx];
  const product = pickHot(bundle.products);
  const dest = DESTINATIONS[(__VU + __ITER) % DESTINATIONS.length];

  const idemKey = `soak-${RUN_ID}-vu${__VU}-it${__ITER}`;
  const payload = JSON.stringify({
    items: [{ product_uuid: product.uuid, quantity: 1 }],
    shipping_name: `Soak Buyer ${userIdx + 1}`,
    shipping_phone: "0900000000",
    shipping_address: "123 Soak Test Street, District 1, Ho Chi Minh City",
    shipping_fee: 30000,
    district_id: dest.district_id,
    ward_code: dest.ward_code,
    shipping_provider: "ghn",
    payment_method: 1,
    note: `k6 soak ${RUN_ID}`,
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
    timeout: "15s",
    tags: { ep: "checkout" },
  });

  if (res.status === 201 || res.status === 200) {
    soak201.add(1);
  } else if (res.status === 409) {
    soak409.add(1);
  } else if (res.status === 429) {
    soak429.add(1);
  } else if (res.status >= 500 || res.status === 0) {
    soak5xx.add(1);
  } else {
    soakOther.add(1);
  }

  check(res, {
    "checkout 201": (r) => r.status === 201 || r.status === 200,
    "no 5xx": (r) => r.status > 0 && r.status < 500,
  });
}

export function handleSummary(data) {
  const c201 = data.metrics.soak_order_201
    ? data.metrics.soak_order_201.values.count
    : 0;
  const c409 = data.metrics.soak_order_409
    ? data.metrics.soak_order_409.values.count
    : 0;
  const c429 = data.metrics.soak_order_429
    ? data.metrics.soak_order_429.values.count
    : 0;
  const c5xx = data.metrics.soak_order_5xx
    ? data.metrics.soak_order_5xx.values.count
    : 0;
  const cOther = data.metrics.soak_order_other
    ? data.metrics.soak_order_other.values.count
    : 0;

  const dur = data.metrics["http_req_duration{ep:checkout}"]
    ? data.metrics["http_req_duration{ep:checkout}"].values
    : data.metrics.http_req_duration
      ? data.metrics.http_req_duration.values
      : {};
  const rps = data.metrics.http_reqs ? data.metrics.http_reqs.values.rate : 0;
  const dropped = data.metrics.dropped_iterations
    ? data.metrics.dropped_iterations.values.count
    : 0;

  const passed = c201 > 0 && c5xx === 0 && c429 === 0 && cOther === 0;

  const summary = {
    run_id: RUN_ID,
    target_rate_rps: RATE,
    duration: DURATION,
    sku_count: bundle.products.length,
    hot_ratio: HOT_RATIO,
    http_201: c201,
    http_409: c409,
    http_429: c429,
    http_5xx: c5xx,
    http_other: cOther,
    achieved_rps: Number(rps.toFixed(2)),
    dropped_iterations: dropped,
    p50_ms: Number((dur.med || 0).toFixed(2)),
    p95_ms: Number((dur["p(95)"] || 0).toFixed(2)),
    p99_ms: Number((dur["p(99)"] || 0).toFixed(2)),
    passed,
  };

  const lines = [
    "",
    "=== Multi-SKU Checkout Soak Test Summary ===",
    `Run ID   : ${RUN_ID}`,
    `Target   : ${RATE} orders/s for ${DURATION} across ${bundle.products.length} SKUs (Zipfian ${Math.round(HOT_RATIO * 100)}/${Math.round(HOT_POOL_FRAC * 100)})`,
    `Achieved : ${summary.achieved_rps} orders/s (dropped=${dropped})`,
    `201 OK   : ${c201}`,
    `409 Conf : ${c409}`,
    `429 RL   : ${c429} (expected 0)`,
    `5xx Err  : ${c5xx} (expected 0)`,
    `Other    : ${cOther} (expected 0)`,
    `Latency  : p50=${summary.p50_ms} ms | p95=${summary.p95_ms} ms | p99=${summary.p99_ms} ms`,
    `Verdict  : ${passed ? "PASS" : "FAIL"}`,
    "",
  ];

  return {
    stdout: lines.join("\n"),
    "scripts/loadtest/.soak-summary.json": JSON.stringify(summary, null, 2),
  };
}
