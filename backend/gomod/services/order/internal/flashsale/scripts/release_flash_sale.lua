-- Idempotently releases every flash-sale reservation held by an order.
-- KEYS[1]: fs:order_resvs:{order_uuid}
-- ARGV[1]: order_uuid
--
-- Returns: {'NOOP', 0} or {'RELEASED', count}

local order_uuid = ARGV[1]
local members = redis.call('SMEMBERS', KEYS[1])
if not members or #members == 0 then
    return {'NOOP', 0}
end

local released = 0
for _, item_key in ipairs(members) do
    local resv_key = 'fs:resv:' .. order_uuid .. ':' .. item_key
    local fields = redis.call('HMGET', resv_key, 'sale_uuid', 'user_uuid', 'qty')
    local sale_uuid = fields[1]
    local user_uuid = fields[2]
    local qty = tonumber(fields[3])

    if sale_uuid and user_uuid and qty and qty > 0 then
        local stock_key = 'fs:stock:' .. sale_uuid .. ':' .. item_key
        local user_key = 'fs:user:' .. sale_uuid .. ':' .. item_key .. ':' .. user_uuid

        if redis.call('EXISTS', stock_key) == 1 then
            redis.call('INCRBY', stock_key, qty)
        end

        if redis.call('EXISTS', user_key) == 1 then
            local rem = redis.call('DECRBY', user_key, qty)
            if rem < 0 then
                redis.call('SET', user_key, '0')
            end
        end

        released = released + 1
    end

    redis.call('DEL', resv_key)
end

redis.call('DEL', KEYS[1])
return {'RELEASED', released}
