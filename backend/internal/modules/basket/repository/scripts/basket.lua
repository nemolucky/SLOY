local op, revision_field = ARGV[1], ARGV[2]
local max_fields, min_quantity, max_quantity, ttl = tonumber(ARGV[3]), tonumber(ARGV[4]), tonumber(ARGV[5]), tonumber(ARGV[6])
local expected, candidate, product, input = ARGV[7], ARGV[8], ARGV[9], ARGV[10]

local function valid_uuid(value)
    return value and #value == 36
        and value:match('^[0-9a-f]+%-[0-9a-f]+%-[0-9a-f]+%-[0-9a-f]+%-[0-9a-f]+$')
        and value:sub(9, 9) == '-' and value:sub(14, 14) == '-'
        and value:sub(19, 19) == '-' and value:sub(24, 24) == '-'
        and value ~= '00000000-0000-0000-0000-000000000000'
end

local function valid_quantity(value)
    if not value:match('^[1-9][0-9]*$') or #value > #ARGV[5] then return false end
    local number = tonumber(value)
    return number >= min_quantity and number <= max_quantity
end

local has_product = op == 'add' or op == 'set' or op == 'remove'
if #KEYS ~= 1 or KEYS[1] == '' or #ARGV ~= 10 or revision_field ~= '_revision'
    or not max_fields or max_fields < 2 or max_fields > 1000 or max_fields % 1 ~= 0
    or not min_quantity or not max_quantity or min_quantity < 1 or min_quantity > max_quantity
    or max_quantity > 1000 or min_quantity % 1 ~= 0 or max_quantity % 1 ~= 0
    or not ttl or ttl < 1 or ttl > 4294967295 or ttl % 1 ~= 0
    or (not has_product and op ~= 'get' and op ~= 'clear' and op ~= 'cleanup')
    or (expected ~= '' and not valid_uuid(expected))
    or (op == 'cleanup' and expected == '')
    or (has_product and (not valid_uuid(product) or not valid_uuid(candidate) or candidate == expected))
    or ((op == 'add' or op == 'set') and not valid_quantity(input)) then
    return { 'invalid' }
end

local key = KEYS[1]
local kind = redis.call('TYPE', key).ok
local fields, current, position = {}, '', nil
if kind ~= 'none' then
    if kind ~= 'hash' then return { 'corrupt' } end
    local count = redis.call('HLEN', key)
    if count < 2 or count > max_fields or redis.call('PTTL', key) < 0 then
        return { 'corrupt' }
    end
    fields = redis.call('HGETALL', key)
    for i = 1, #fields, 2 do
        local name, value = fields[i], fields[i + 1]
        if name == revision_field then
            if not valid_uuid(value) then return { 'corrupt' } end
            current = value
        else
            if not valid_uuid(name) or not valid_quantity(value) then return { 'corrupt' } end
            if name == product then position = i end
        end
    end
    if current == '' then return { 'corrupt' } end
end

if op == 'get' then return { 'ok', fields } end
if op == 'cleanup' and current == '' then return { 'empty' } end
if expected ~= current then return { 'conflict' } end

if op == 'clear' or op == 'cleanup' then
    if current == '' then return { 'ok', fields } end
    redis.call('DEL', key)
    return { 'changed', {} }
end
if op == 'set' and not position then return { 'missing' } end
if op == 'remove' then
    if not position then return { 'ok', fields } end
    if #fields == 4 then
        redis.call('DEL', key)
        return { 'changed', {} }
    end
    if not redis.acl_check_cmd('HDEL', key, product)
        or not redis.acl_check_cmd('HSET', key, revision_field, candidate)
        or not redis.acl_check_cmd('PEXPIRE', key, ttl) then return { 'denied' } end
    redis.call('HDEL', key, product)
    redis.call('HSET', key, revision_field, candidate)
else
    local quantity = tonumber(input)
    if op == 'add' then
        if position then
            quantity = quantity + tonumber(fields[position + 1])
            if quantity > max_quantity then return { 'quantity_limit' } end
        elseif #fields / 2 >= max_fields then
            return { 'product_limit' }
        end
    elseif quantity == tonumber(fields[position + 1]) then
        return { 'ok', fields }
    end
    if not redis.acl_check_cmd('PEXPIRE', key, ttl)
        or not redis.acl_check_cmd('HGETALL', key) then return { 'denied' } end
    redis.call('HSET', key, product, tostring(quantity), revision_field, candidate)
end
redis.call('PEXPIRE', key, ttl)
return { 'changed', redis.call('HGETALL', key) }
