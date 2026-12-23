local sessions = redis.call('ZRANGE', KEYS[1], 0, -1)
-- Validate owners and types before deleting anything. Missing hashes are stale members.
for _, id in ipairs(sessions) do
    local key = ARGV[2] .. id
    if redis.call('EXISTS', key) ~= 0 then
        local owner = redis.call('HGET', key, 'account_id')
        if not owner then return 'corrupt' end
        if owner ~= ARGV[1] then return 'account' end
    end
end
for _, id in ipairs(sessions) do
    redis.call('DEL', ARGV[2] .. id)
end
redis.call('DEL', KEYS[1])
return 'ok'
