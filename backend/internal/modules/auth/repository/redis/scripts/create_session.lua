if redis.call('EXISTS', KEYS[1]) ~= 0 then return 'exists' end
local now = now_ms()
if tonumber(ARGV[7]) <= now then return 'expired' end
check_index(KEYS[2])

local max_sessions, batch = tonumber(ARGV[10]), tonumber(ARGV[11])
local live_min = '(' .. string.format('%.0f', now)
local scan_limit = max_sessions + batch
if redis.call('ZCOUNT', KEYS[2], live_min, '+inf') > scan_limit then return 'capacity' end

local stale, active = {}, {}
for _, id in ipairs(redis.call('ZRANGEBYSCORE', KEYS[2], live_min, '+inf', 'LIMIT', 0, scan_limit)) do
    local fields = redis.call('HMGET', ARGV[9] .. id, 'account_id', 'auth_version', 'created_at')
    local owner, version, created = fields[1], fields[2], tonumber(fields[3])
    if owner and owner ~= ARGV[1] then return 'account' end
    if not version or not version:match('^[1-9][0-9]*$') then
        -- Missing hashes and pre-version sessions cannot authenticate.
        table.insert(stale, id)
    elseif not owner then
        return 'corrupt'
    elseif not version_le(version, ARGV[8]) then
        return 'missing'
    elseif version ~= ARGV[8] then
        table.insert(stale, id)
    else
        if not created or created <= 0 or created > 9007199254740991 or created % 1 ~= 0 then return 'corrupt' end
        table.insert(active, {id = id, created = created})
    end
end
table.sort(active, function(a, b)
    if a.created == b.created then return a.id < b.id end
    return a.created < b.created
end)

-- All checks finish before modifying the index or any session.
for _, id in ipairs(redis.call('ZRANGEBYSCORE', KEYS[2], '-inf', now, 'LIMIT', 0, batch)) do
    redis.call('ZREM', KEYS[2], id)
end
for _, id in ipairs(stale) do
    redis.call('DEL', ARGV[9] .. id)
    redis.call('ZREM', KEYS[2], id)
end
for i = 1, #active - max_sessions + 1 do
    local id = active[i].id
    redis.call('DEL', ARGV[9] .. id)
    redis.call('ZREM', KEYS[2], id)
end

redis.call('HSET', KEYS[1], 'account_id', ARGV[1], 'refresh_token_hash', ARGV[2],
    'csrf_token', ARGV[3], 'created_at', ARGV[4], 'last_refreshed_at', ARGV[5],
    'expires_at', ARGV[7], 'auth_version', ARGV[8])
redis.call('PEXPIREAT', KEYS[1], ARGV[7])
redis.call('ZADD', KEYS[2], ARGV[7], ARGV[6])
update_index_ttl(KEYS[2])
return 'ok'
