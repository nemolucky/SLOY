local function equal_secret(first, second)
    local mismatch = bit.bxor(#first, #second)
    for i = 1, #first do
        mismatch = bit.bor(mismatch, bit.bxor(string.byte(first, i), string.byte(second, i) or 0))
    end
    return mismatch == 0
end

if redis.call('EXISTS', KEYS[1]) == 0 then return 'missing' end
local fields = redis.call('HMGET', KEYS[1], 'account_id', 'refresh_token_hash',
    'csrf_token', 'created_at', 'last_refreshed_at', 'expires_at')
if fields[1] and fields[1] ~= ARGV[1] then return 'account' end
local created, refreshed, expires = tonumber(fields[4]), tonumber(fields[5]), tonumber(fields[6])
local function timestamp(value)
    return value and value > 0 and value <= 9007199254740991 and value % 1 == 0
end
if not fields[1] or not fields[2] or #fields[2] ~= 64 or not fields[2]:match('^[0-9a-f]+$')
    or not fields[3] or #fields[3] == 0 or not timestamp(created)
    or not timestamp(refreshed) or not timestamp(expires)
    or refreshed < created or expires <= refreshed then
    return 'corrupt'
end
local redis_now = now_ms()
local now = math.max(redis_now, tonumber(ARGV[6]))
if expires <= now then return 'expired' end
if not equal_secret(fields[3], ARGV[5]) then return 'csrf' end

local matches = equal_secret(fields[2], ARGV[3])
if matches and (tonumber(ARGV[6]) < refreshed or tonumber(ARGV[7]) <= now) then
    return 'deadline'
end
check_index(KEYS[2])
if not matches then
    redis.call('DEL', KEYS[1])
    redis.call('ZREM', KEYS[2], ARGV[2])
    trim_index(KEYS[2], redis_now)
    return 'reused'
end

redis.call('HSET', KEYS[1], 'refresh_token_hash', ARGV[4], 'last_refreshed_at', ARGV[6],
    'expires_at', ARGV[7])
redis.call('PEXPIREAT', KEYS[1], ARGV[7])
redis.call('ZADD', KEYS[2], ARGV[7], ARGV[2])
trim_index(KEYS[2], redis_now)
return 'ok'
