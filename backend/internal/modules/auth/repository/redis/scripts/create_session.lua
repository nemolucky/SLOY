if redis.call('EXISTS', KEYS[1]) ~= 0 then return 'exists' end
local now = now_ms()
if tonumber(ARGV[7]) <= now then return 'expired' end
check_index(KEYS[2])

redis.call('HSET', KEYS[1], 'account_id', ARGV[1], 'refresh_token_hash', ARGV[2],
    'csrf_token', ARGV[3], 'created_at', ARGV[4], 'last_refreshed_at', ARGV[5],
    'expires_at', ARGV[7], 'auth_version', ARGV[8])
redis.call('PEXPIREAT', KEYS[1], ARGV[7])
redis.call('ZADD', KEYS[2], ARGV[7], ARGV[6])
trim_index(KEYS[2], now)
return 'ok'
