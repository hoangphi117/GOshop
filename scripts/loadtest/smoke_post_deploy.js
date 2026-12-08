import http from "k6/http";
import { check, fail } from "k6";

// Post-deploy canary smoke check for the public GOshop API edge.
// Verifies healthz, catalog listing, Meilisearch search, and (when credentials
// are provided) authenticated login -> add-to-cart -> cart cleanup.
const BASE_URL = (__ENV.BASE_URL || "https://api.goshop.dpdns.org").replace(
  /\/$/,
  "",
);
const API_KEY = __ENV.API_KEY || "";
const SMOKE_EMAIL = __ENV.SMOKE_TEST_EMAIL || "";
const SMOKE_PASSWORD = __ENV.SMOKE_TEST_PASSWORD || "";

export const options = {
  vus: 1,
  iterations: 1,
  thresholds: {
    http_req_failed: ["rate==0"],
    checks: ["rate==1"],
    http_req_duration: ["p(95)<2500"],
  },
};

function buildHeaders(extra) {
  const headers = { Accept: "application/json" };
  if (API_KEY) {
    headers["X-API-KEY"] = API_KEY;
  }
  return Object.assign(headers, extra || {});
}

function parseJson(res) {
  try {
    return JSON.parse(res.body);
  } catch {
    return null;
  }
}

export default function () {
  // 1. Public gateway healthz
  const healthRes = http.get(`${BASE_URL}/api/v1/healthz`, {
    headers: buildHeaders(),
    tags: { step: "healthz" },
  });
  const healthBody = parseJson(healthRes);
  check(healthRes, {
    "healthz returns 200": (r) => r.status === 200,
    "healthz status healthy": () => healthBody?.status === "healthy",
  }) || fail(`healthz failed: ${healthRes.status} ${healthRes.body}`);

  // 2. Catalog listing
  const listRes = http.get(`${BASE_URL}/api/v1/products?page=1&limit=5`, {
    headers: buildHeaders(),
    tags: { step: "catalog_list" },
  });
  const listBody = parseJson(listRes);
  const products = Array.isArray(listBody?.data)
    ? listBody.data
    : Array.isArray(listBody?.data?.items)
      ? listBody.data.items
      : [];
  check(listRes, {
    "products list returns 200": (r) => r.status === 200,
    "products list non-empty": () => products.length > 0,
  }) || fail(`products list failed: ${listRes.status}`);

  // 3. Search endpoint (Meilisearch + gateway proxy)
  const searchRes = http.get(`${BASE_URL}/api/v1/products/search?q=a&limit=3`, {
    headers: buildHeaders(),
    tags: { step: "search" },
  });
  check(searchRes, {
    "search returns 200": (r) => r.status === 200,
  }) || fail(`search failed: ${searchRes.status}`);

  // 4. Optional authenticated flow: login -> add to cart -> clear cart
  if (SMOKE_EMAIL && SMOKE_PASSWORD) {
    const loginRes = http.post(
      `${BASE_URL}/api/v1/auth/login`,
      JSON.stringify({ email: SMOKE_EMAIL, password: SMOKE_PASSWORD }),
      {
        headers: buildHeaders({ "Content-Type": "application/json" }),
        tags: { step: "login" },
      },
    );
    const loginBody = parseJson(loginRes);
    const token = loginBody?.data?.access_token;
    check(loginRes, {
      "login returns 200": (r) => r.status === 200,
      "login returns access_token": () => Boolean(token),
    }) || fail(`login failed: ${loginRes.status}`);

    const inStockProduct = products.find(
      (p) => (p.stock_quantity ?? p.stock ?? 1) > 0 && p.uuid,
    );
    if (inStockProduct) {
      const authHeaders = buildHeaders({
        "Content-Type": "application/json",
        Authorization: `Bearer ${token}`,
      });
      const addRes = http.post(
        `${BASE_URL}/api/v1/cart/items`,
        JSON.stringify({ product_uuid: inStockProduct.uuid, quantity: 1 }),
        { headers: authHeaders, tags: { step: "cart_add" } },
      );
      check(addRes, {
        "cart add returns 200": (r) => r.status === 200,
      }) || fail(`cart add failed: ${addRes.status} ${addRes.body}`);

      const clearRes = http.del(`${BASE_URL}/api/v1/cart`, null, {
        headers: authHeaders,
        tags: { step: "cart_clear" },
      });
      check(clearRes, {
        "cart clear returns 200": (r) => r.status === 200,
      }) || fail(`cart clear failed: ${clearRes.status}`);
    }
  }
}
