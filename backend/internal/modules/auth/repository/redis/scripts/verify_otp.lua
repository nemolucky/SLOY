local limit = tonumber(ARGV[2])
local global_max, global_window = tonumber(ARGV[7]), tonumber(ARGV[8])
local ip_max, ip_window = tonumber(ARGV[9]), tonumber(ARGV[10])
local email_max, email_window = tonumber(ARGV[11]), tonumber(ARGV[12])
if #ARGV[1] == 0 or not valid_positive(limit) or not valid_positive(global_max)
    or not valid_positive(global_window) or not valid_positive(email_max) or not valid_positive(email_window)
    or (KEYS[3] and (not valid_positive(ip_max) or not valid_positive(ip_window))) then
    return redis.error_reply('invalid OTP verification limits')
end
local wait = budget_wait(KEYS[2], global_max)
if KEYS[3] then wait = math.max(wait, budget_wait(KEYS[3], ip_max)) end
if wait > 0 then return {'limited', wait} end

local fields = redis.call('HMGET', KEYS[1], 'email', 'purpose', 'account_id',
    'session_id', 'code_hash', 'attempts', 'created_at', 'expires_at', 'auth_version', 'email_hash')
local purpose, email_hash = fields[2], fields[10]
local rejected
if fields[1] == false then
    rejected = 'missing'
elseif ARGV[3] == 'delete' and purpose ~= 'delete' then
    rejected = 'purpose'
elseif ARGV[3] == 'delete' and (fields[3] ~= ARGV[4] or fields[4] ~= ARGV[5] or fields[9] ~= ARGV[6]) then
    rejected = 'binding'
elseif ARGV[3] ~= 'delete' and purpose ~= 'register' and purpose ~= 'login' and purpose ~= 'restore' then
    rejected = 'purpose'
elseif purpose ~= 'register' and (not fields[9] or not fields[9]:match('^[1-9][0-9]*$')) then
    rejected = 'binding'
elseif not email_hash or #email_hash ~= 64 or not email_hash:match('^[0-9a-f]+$') then
    rejected = 'invalid'
end

local email_key, email_wait
local attempts, expires = tonumber(fields[6]), tonumber(fields[8])
if not rejected then
    if not attempts or (fields[6] ~= "0" and (not fields[6]:match("^[1-9][0-9]*$") or not valid_positive(attempts)))
        or not valid_positive(expires) or not fields[5] then
        return redis.error_reply('invalid OTP challenge record')
    end
    local clock = redis.call('TIME')
    local now = tonumber(clock[1]) * 1000 + math.floor(tonumber(clock[2]) / 1000)
    if now >= expires then
        rejected = 'expired'
    else
        email_key = 'auth:verify:email:' .. email_hash
        email_wait = budget_wait(email_key, email_max)
    end
end

-- Unknown, expired and rejected challenges still spend global/IP budget.
reserve(KEYS[2], global_window)
if KEYS[3] then reserve(KEYS[3], ip_window) end
if rejected then return {rejected} end
-- A challenge-specific 429 would reveal existence through the email counter.
if email_wait > 0 then return {'invalid'} end
reserve(email_key, email_window)
if attempts >= limit then return {'attempts'} end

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

if purpose == 'register' and not fields[9] then fields[9] = '0' end
redis.call('DEL', KEYS[1])
return {'ok', unpack(fields, 1, 9)}
