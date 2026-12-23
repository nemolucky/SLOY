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

local function trim_index(key, now)
    redis.call('ZREMRANGEBYSCORE', key, '-inf', now)
    local newest = redis.call('ZREVRANGE', key, 0, 0, 'WITHSCORES')
    if newest[2] then
        redis.call('PEXPIREAT', key, newest[2])
    else
        redis.call('DEL', key)
    end
end
