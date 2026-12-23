local emailCount = tonumber(redis.call('GET', KEYS[2]) or '0')
local ipCount = tonumber(redis.call('GET', KEYS[3]) or '0')
local cooldown = redis.call('PTTL', KEYS[1])
local emailTTL = redis.call('PTTL', KEYS[2])
local ipTTL = redis.call('PTTL', KEYS[3])
if cooldown == -1 or emailTTL == -1 or ipTTL == -1 then
    return redis.error_reply('OTP rate limit key has no expiry')
end
local wait = cooldown >= 0 and math.max(1, cooldown) or 0
if emailCount >= tonumber(ARGV[2]) then wait = math.max(wait, emailTTL, 1) end
if ipCount >= tonumber(ARGV[4]) then wait = math.max(wait, ipTTL, 1) end
if wait > 0 then return wait end

local function reserve(key, ttl)
    if redis.call('INCR', key) == 1 then redis.call('PEXPIRE', key, ttl) end
end
reserve(KEYS[2], ARGV[3])
reserve(KEYS[3], ARGV[5])
redis.call('SET', KEYS[1], '1', 'PX', ARGV[1])
return 0
