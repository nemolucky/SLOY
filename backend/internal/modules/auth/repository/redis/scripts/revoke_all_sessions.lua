check_index(KEYS[1])
local cutoff = ARGV[3]
local expired = {}
-- Validate ownership before deleting anything. Compare versions as decimal strings.
for _, id in ipairs(redis.call('ZRANGE', KEYS[1], 0, -1)) do
    local key = ARGV[2] .. id
    if redis.call('EXISTS', key) == 0 then
        table.insert(expired, id)
    else
        local fields = redis.call('HMGET', key, 'account_id', 'auth_version')
        local owner, version = fields[1], fields[2]
        if not owner then return 'corrupt' end
        if owner ~= ARGV[1] then return 'account' end
        if not version or not version:match('^[1-9][0-9]*$')
            or #version < #cutoff or (#version == #cutoff and version <= cutoff) then
            table.insert(expired, id)
        end
    end
end
for _, id in ipairs(expired) do
    redis.call('DEL', ARGV[2] .. id)
    redis.call('ZREM', KEYS[1], id)
end
trim_index(KEYS[1], now_ms())
return 'ok'
