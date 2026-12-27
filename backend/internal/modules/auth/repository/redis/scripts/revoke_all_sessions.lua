check_index(KEYS[1])
local cutoff = ARGV[3]
local removable = {}
-- Validate ownership before deleting anything. Compare versions as decimal strings.
for _, id in ipairs(redis.call('ZRANGE', KEYS[1], 0, tonumber(ARGV[4]) - 1)) do
    local key = ARGV[2] .. id
    if redis.call('EXISTS', key) == 0 then
        table.insert(removable, id)
    else
        local fields = redis.call('HMGET', key, 'account_id', 'auth_version')
        local owner, version = fields[1], fields[2]
        if not owner then return 'corrupt' end
        if owner ~= ARGV[1] then return 'account' end
        if not version or not version:match('^[1-9][0-9]*$')
            or version_le(version, cutoff) then
            table.insert(removable, id)
        end
    end
end
for _, id in ipairs(removable) do
    redis.call('DEL', ARGV[2] .. id)
    redis.call('ZREM', KEYS[1], id)
end
update_index_ttl(KEYS[1])
return 'ok'
