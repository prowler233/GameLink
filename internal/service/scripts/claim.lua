-- KEYS: pool, lease per ticket; ARGV: token, lease_ms, ticket IDs.
-- Validate the whole proposal before mutating anything.
for i = 2, #KEYS do
  if redis.call('EXISTS', KEYS[i]) == 1 or not redis.call('ZSCORE', KEYS[1], ARGV[i + 1]) then
    return 0
  end
end
for i = 2, #KEYS do
  redis.call('SET', KEYS[i], ARGV[1], 'PX', ARGV[2])
  redis.call('ZREM', KEYS[1], ARGV[i + 1])
end
return 1
