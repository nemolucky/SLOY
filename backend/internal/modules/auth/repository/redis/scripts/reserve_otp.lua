local cooldown_window, email_max, email_window = tonumber(ARGV[1]), tonumber(ARGV[2]), tonumber(ARGV[3])
local global_max, global_window = tonumber(ARGV[4]), tonumber(ARGV[5])
local ip_max, ip_window = tonumber(ARGV[6]), tonumber(ARGV[7])
if not valid_positive(cooldown_window) or not valid_positive(email_max) or not valid_positive(email_window)
    or not valid_positive(global_max) or not valid_positive(global_window)
    or (KEYS[4] and (not valid_positive(ip_max) or not valid_positive(ip_window))) then
    return redis.error_reply('invalid OTP issuance limits')
end

local cooldown = redis.call('PTTL', KEYS[1])
if cooldown == -1 then return redis.error_reply('OTP cooldown has no expiry') end
local wait = cooldown >= 0 and math.max(1, cooldown) or 0
wait = math.max(wait, budget_wait(KEYS[2], email_max), budget_wait(KEYS[3], global_max))
if KEYS[4] then wait = math.max(wait, budget_wait(KEYS[4], ip_max)) end
if wait > 0 then return wait end

reserve(KEYS[2], email_window)
reserve(KEYS[3], global_window)
if KEYS[4] then reserve(KEYS[4], ip_window) end
redis.call('SET', KEYS[1], '1', 'PX', cooldown_window)
return 0
