-- Atomic Redis Token Bucket Rate Limiter
-- KEYS[1] = bucket key (e.g. rl:tb:user:<uuid> or rl:tb:ip:<ip>)
-- ARGV[1] = refill rate (tokens per second, float)
-- ARGV[2] = capacity / max burst (tokens, float)
-- ARGV[3] = current timestamp in milliseconds
-- ARGV[4] = requested tokens (usually 1)
-- ARGV[5] = key TTL in seconds
--
-- Returns: { allowed (1|0), remaining_tokens (int), retry_after_ms (int) }

local key       = KEYS[1]
local rate      = tonumber(ARGV[1])
local capacity  = tonumber(ARGV[2])
local now_ms    = tonumber(ARGV[3])
local requested = tonumber(ARGV[4])
local ttl_sec   = tonumber(ARGV[5])

if rate <= 0 then rate = 1 end
if capacity <= 0 then capacity = 1 end
if requested <= 0 then requested = 1 end
if ttl_sec <= 0 then ttl_sec = 60 end

local data = redis.call("HMGET", key, "tokens", "ts")
local tokens = tonumber(data[1])
local last_ts = tonumber(data[2])

if tokens == nil or last_ts == nil then
    tokens = capacity
    last_ts = now_ms
else
    local elapsed_ms = math.max(0, now_ms - last_ts)
    local refilled = (elapsed_ms / 1000.0) * rate
    tokens = math.min(capacity, tokens + refilled)
    last_ts = now_ms
end

local allowed = 0
local retry_after_ms = 0

if tokens >= requested then
    allowed = 1
    tokens = tokens - requested
else
    allowed = 0
    local deficit = requested - tokens
    retry_after_ms = math.ceil((deficit / rate) * 1000.0)
    if retry_after_ms < 1000 then
        retry_after_ms = 1000
    end
end

redis.call("HSET", key, "tokens", tostring(tokens), "ts", tostring(last_ts))
redis.call("EXPIRE", key, ttl_sec)

return { allowed, math.floor(tokens), retry_after_ms }
