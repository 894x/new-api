-- All keys share a hash slot. Use server time and replicate the writes.
redis.replicate_commands()
local clock = redis.call('TIME')
local now = tonumber(clock[1])*1000 + math.floor(tonumber(clock[2])/1000)
local cutoff = now - 60000
local requests, tokens, weights = KEYS[1], KEYS[2], KEYS[3]
local op, id = ARGV[1], ARGV[2]
local rpmLimit, tpmLimit, amount = tonumber(ARGV[3]), tonumber(ARGV[4]), tonumber(ARGV[5])

-- Positive weights are pending, negative weights are completed. Update
-- totals incrementally so admission does not rescan the entire minute.
local function increment(field, value)
  redis.call('HINCRBY', weights, field, string.format('%.0f', value))
end
local function remove(member)
  local weight = tonumber(redis.call('HGET', weights, member) or '0')
  if weight > 0 then increment('reserved', -weight) end
  if weight ~= 0 then increment('total', -math.abs(weight)) end
  redis.call('HDEL', weights, member)
end
redis.call('ZREMRANGEBYSCORE', requests, '-inf', cutoff)
local expired = redis.call('ZRANGEBYSCORE', tokens, '-inf', cutoff)
for _, member in ipairs(expired) do remove(member) end
if #expired > 0 then redis.call('ZREMRANGEBYSCORE', tokens, '-inf', cutoff) end

local function delay(key, rank)
  local first = redis.call('ZRANGE', key, rank, rank, 'WITHSCORES')
  if #first == 0 then return 0 end
  return tonumber(first[2]) - cutoff
end
local rpm = redis.call('ZCARD', requests)
local total = tonumber(redis.call('HGET', weights, 'total') or '0')
if op == 'snapshot' then
  return {rpm, total, tonumber(redis.call('HGET', weights, 'reserved') or '0'),
          math.ceil(delay(requests, 0)/1000), math.ceil(delay(tokens, 0)/1000)}
end
if op == 'reserve' then
  if redis.call('ZSCORE', requests, id) or redis.call('ZSCORE', tokens, id) then
    return {0, 0, 0}
  end
  local rpmWait, tpmWait = 0, 0
  if rpmLimit > 0 and rpm >= rpmLimit then
    rpmWait = delay(requests, rpm - rpmLimit)
  end
  if tpmLimit > 0 and total > tpmLimit - amount then
    tpmWait = 60000
    -- Find when enough tokens age out, even if the first expiry is too small.
    local offset = 0
    while amount <= tpmLimit and total > tpmLimit - amount do
      local page = redis.call('ZRANGE', tokens, offset, offset+63, 'WITHSCORES')
      if #page == 0 then break end
      for i=1,#page,2 do
        total = total - math.abs(tonumber(redis.call('HGET', weights, page[i])))
        if total <= tpmLimit - amount then
          tpmWait = tonumber(page[i+1]) - cutoff
          break
        end
      end
      offset = offset + 64
    end
  end
  if rpmWait > 0 or tpmWait > 0 then return {rpmWait, tpmWait, math.max(rpmWait,tpmWait)} end
  if rpmLimit > 0 then
    redis.call('ZADD',requests,now,id)
    redis.call('PEXPIRE',requests,60000)
  end
else
  if op == 'cancel' then redis.call('ZREM',requests,id) end
  local prior = tonumber(redis.call('HGET', weights, id) or '0')
  if prior < 0 then return {0,0,0} end
  if prior > 0 then
    remove(id)
    redis.call('ZREM',tokens,id)
  end
end
if amount > 0 then
  if op == 'reserve' then increment('reserved', amount) end
  increment('total', amount)
  redis.call('HSET',weights,id,op == 'reserve' and ARGV[5] or '-'..ARGV[5])
  redis.call('ZADD',tokens,now,id)
  redis.call('PEXPIRE',tokens,60000)
  redis.call('PEXPIRE',weights,60000)
end
return {0,0,0}
