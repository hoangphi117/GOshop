-- Atomically reserves flash-sale slots for one canonical item_key within an order.
-- KEYS[1]: fs:item:{item_key}
-- KEYS[2]: fs:stock:{sale_uuid}:{item_key}
-- KEYS[3]: fs:user:{sale_uuid}:{item_key}:{user_uuid}
-- KEYS[4]: fs:resv:{order_uuid}:{item_key}
-- KEYS[5]: fs:order_resvs:{order_uuid}
-- ARGV[1]: qty (positive integer)
-- ARGV[2]: user_uuid
-- ARGV[3]: expected_sale_uuid (optional; empty skips match check)
--
-- Returns: {status, price}
--   status in {'OK', 'NOT_ACTIVE', 'MISSING_KEYS', 'USER_LIMIT', 'SOLD_OUT', 'INVALID_QTY'}

local qty = tonumber(ARGV[1])
if not qty or qty <= 0 or math.floor(qty) ~= qty then
    return {'INVALID_QTY', ''}
end

-- 1. Authoritative Redis server time (unix seconds) — never trust app clocks.
local now = tonumber(redis.call('TIME')[1])

-- 2. Idempotent retry per (order_uuid, item_key).
if redis.call('EXISTS', KEYS[4]) == 1 then
    local existing_price = redis.call('HGET', KEYS[4], 'price') or ''
    return {'OK', existing_price}
end

-- 3. Load item metadata and validate campaign window.
local meta = redis.call('HMGET', KEYS[1], 'sale_uuid', 'item_key', 'price', 'limit', 'start', 'end')
local sale_uuid = meta[1]
local item_key = meta[2]
local price = meta[3]
local limit = tonumber(meta[4])
local start_ts = tonumber(meta[5])
local end_ts = tonumber(meta[6])

if not sale_uuid or not item_key or not price or not limit or not start_ts or not end_ts then
    return {'NOT_ACTIVE', ''}
end

if ARGV[3] and ARGV[3] ~= '' and sale_uuid ~= ARGV[3] then
    return {'NOT_ACTIVE', ''}
end

if now < start_ts or now >= end_ts then
    return {'NOT_ACTIVE', ''}
end

-- 4. Missing stock key during an active window -> fail closed (503).
local stock_raw = redis.call('GET', KEYS[2])
if not stock_raw then
    return {'MISSING_KEYS', ''}
end
local stock = tonumber(stock_raw)
if not stock then
    return {'MISSING_KEYS', ''}
end

-- 5. Enforce per-user purchase limit.
local cur_user = tonumber(redis.call('GET', KEYS[3]) or '0')
if cur_user + qty > limit then
    return {'USER_LIMIT', ''}
end

-- 6. Enforce remaining campaign quota.
if stock < qty then
    return {'SOLD_OUT', ''}
end

-- 7. Commit reservation atomically (no EXPIRE on active fs:* keys under volatile-lru).
redis.call('DECRBY', KEYS[2], qty)
redis.call('INCRBY', KEYS[3], qty)
redis.call('HSET', KEYS[4],
    'sale_uuid', sale_uuid,
    'item_key', item_key,
    'user_uuid', ARGV[2],
    'qty', tostring(qty),
    'price', price
)
redis.call('SADD', KEYS[5], item_key)

return {'OK', price}
