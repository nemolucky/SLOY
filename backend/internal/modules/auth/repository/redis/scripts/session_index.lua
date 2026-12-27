local function now_ms()
    local clock = redis.call('TIME')
    return tonumber(clock[1]) * 1000 + math.floor(tonumber(clock[2]) / 1000)
end

local function check_index(key)
    local newest = redis.call('ZREVRANGE', key, 0, 0, 'WITHSCORES')
    -- A bad index must fail before any session writes.
    if newest[2] and not string.match(newest[2], '^%d+$') then
        error('invalid session index deadline')
    end
end

local function update_index_ttl(key)
    local newest = redis.call('ZREVRANGE', key, 0, 0, 'WITHSCORES')
    if newest[2] then
        redis.call('PEXPIREAT', key, newest[2])
    else
        redis.call('DEL', key)
    end
end

local function equal_secret(first, second)
    local mismatch = bit.bxor(#first, #second)
    for i = 1, #first do
        mismatch = bit.bor(mismatch, bit.bxor(string.byte(first, i), string.byte(second, i) or 0))
    end
    return mismatch == 0
end

-- Compare decimal strings to preserve BIGINT precision.
local function version_le(first, second)
    return #first < #second or (#first == #second and first <= second)
end
