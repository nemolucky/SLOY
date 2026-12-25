local fields = redis.call('HMGET', KEYS[1], 'email', 'purpose', 'account_id',
    'session_id', 'code_hash', 'attempts', 'created_at', 'expires_at', 'auth_version')
if fields[1] == false then return {'missing'} end

local purpose = fields[2]
if ARGV[3] == 'delete' then
    if purpose ~= 'delete' then return {'purpose'} end
    if fields[3] ~= ARGV[4] or fields[4] ~= ARGV[5] or fields[9] ~= ARGV[6] then return {'binding'} end
elseif purpose ~= 'register' and purpose ~= 'login' and purpose ~= 'restore' then
    return {'purpose'}
end

if purpose == 'register' and not fields[9] then fields[9] = '0' end
if purpose ~= 'register' and (not fields[9] or not fields[9]:match('^[1-9][0-9]*$')) then
    return {'binding'}
end

local clock = redis.call('TIME')
local now = tonumber(clock[1]) * 1000 + math.floor(tonumber(clock[2]) / 1000)
if now >= tonumber(fields[8]) then return {'expired'} end
local limit = tonumber(ARGV[2])
if tonumber(fields[6]) >= limit then return {'attempts'} end

local expected = fields[5]
local provided = ARGV[1]
local mismatch = bit.bxor(#expected, #provided)
for i = 1, #expected do
    mismatch = bit.bor(mismatch, bit.bxor(string.byte(expected, i), string.byte(provided, i) or 0))
end
if mismatch ~= 0 then
    if redis.call('HINCRBY', KEYS[1], 'attempts', 1) >= limit then return {'attempts'} end
    return {'invalid'}
end

redis.call('DEL', KEYS[1])
return {'ok', unpack(fields)}
