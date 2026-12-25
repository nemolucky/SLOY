if redis.call('EXISTS', KEYS[1]) ~= 0 then return 0 end

local clock = redis.call('TIME')
local now = tonumber(clock[1]) * 1000 + math.floor(tonumber(clock[2]) / 1000)
local deadline = tonumber(ARGV[8])
if deadline <= now then return -1 end

deadline = math.min(deadline, now + tonumber(ARGV[9]))
redis.call('HSET', KEYS[1], 'email', ARGV[1], 'purpose', ARGV[2],
    'account_id', ARGV[3], 'session_id', ARGV[4], 'code_hash', ARGV[5],
    'attempts', ARGV[6], 'created_at', ARGV[7], 'expires_at', deadline, 'auth_version', ARGV[10], 'email_hash', ARGV[11])
redis.call('PEXPIREAT', KEYS[1], deadline)
return 1
