if redis.call('EXISTS', KEYS[1]) ~= 0 then
    local owner = redis.call('HGET', KEYS[1], 'account_id')
    if not owner then return 'corrupt' end
    if owner ~= ARGV[1] then return 'account' end
end
check_index(KEYS[2])

redis.call('DEL', KEYS[1])
redis.call('ZREM', KEYS[2], ARGV[2])
trim_index(KEYS[2], now_ms())
return 'ok'
