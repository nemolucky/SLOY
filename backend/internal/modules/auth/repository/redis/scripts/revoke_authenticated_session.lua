if redis.call('EXISTS', KEYS[1]) == 0 then return 'ok' end

local fields = redis.call('HMGET', KEYS[1], 'account_id', 'refresh_token_hash', 'csrf_token', 'expires_at')
local expires = tonumber(fields[4])
if not fields[1] or not fields[2] or #fields[2] ~= 64 or not fields[2]:match('^[0-9a-f]+$')
    or not fields[3] or #fields[3] == 0 or not expires
    or expires <= 0 or expires > 9007199254740991 or expires % 1 ~= 0 then
    return 'corrupt'
end
if fields[1] ~= ARGV[1] then return 'account' end
local now = now_ms()
if expires <= now then return 'expired' end
if not equal_secret(fields[3], ARGV[4]) then return 'csrf' end
if not equal_secret(fields[2], ARGV[3]) then return 'refresh_mismatch' end
check_index(KEYS[2])

redis.call('DEL', KEYS[1])
redis.call('ZREM', KEYS[2], ARGV[2])
update_index_ttl(KEYS[2])
return 'ok'
