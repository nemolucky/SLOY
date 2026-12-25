local function valid_positive(n)
    return n and n > 0 and n <= 9007199254740991 and n % 1 == 0
end

local function budget_wait(key, max)
    local raw = redis.call('GET', key)
    if not raw then return 0 end
    local count = tonumber(raw)
    local ttl = redis.call('PTTL', key)
    if not raw:match('^[1-9][0-9]*$') or not valid_positive(count) or ttl < 0 then
        error('invalid OTP rate counter')
    end
    if count >= max then return math.max(1, ttl) end
    return 0
end

local function reserve(key, window)
    if redis.call('EXISTS', key) == 1 then
        redis.call('INCR', key)
    else
        redis.call('SET', key, '1', 'PX', window)
    end
end
