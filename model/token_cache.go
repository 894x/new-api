package model

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"time"

	"github.com/QuantumNous/new-api/common"
)

var ErrTokenQuotaCacheStale = errors.New("token quota cache snapshot is stale")

func (token Token) cacheMAC() (string, error) {
	key := getTokenCacheKey(token.Key)
	token.Key = ""
	token.RemainQuota = 0
	token.UsedQuota = 0
	token.AccessedTime = 0
	if token.AllowIps != nil && *token.AllowIps == "" {
		token.AllowIps = nil
	}
	return authCacheMAC(key, struct {
		Token          Token
		AutoGroups     string
		CacheExpiresAt int64
	}{token, token.AutoGroups, token.CacheExpiresAt})
}

func getTokenCacheKey(key string) string {
	return fmt.Sprintf("token:%s", common.GenerateHMAC(key))
}

func getTokenCacheFenceKey(key string) string {
	return fmt.Sprintf("token:fence:%s", common.GenerateHMAC(key))
}

func tokenCacheMutationPending(key string) (bool, error) {
	if !common.RedisEnabled || key == "" {
		return false, nil
	}
	count, err := common.RDB.Exists(context.Background(), getTokenCacheFenceKey(key)).Result()
	return count > 0, err
}

func tokenCacheTTLSeconds() int {
	ttl := common.RedisKeyCacheSeconds()
	if ttl <= 0 {
		return 60
	}
	return ttl
}

// tokenCacheFenceSeconds must outlive a token mutation's database write plus
// any in-flight reader's DB-read-to-cache-init gap. The fence is not deleted
// after commit; it expires naturally so a reader holding a pre-mutation
// snapshot cannot publish it right after the mutation cleared the cache.
// While the fence exists readers simply serve the database without caching.
const tokenCacheFenceSeconds = 10

// invalidateTokenCacheForMutation is called before a token metadata mutation
// writes to the database: it raises the fence and drops the cached hash so no
// reader can act on (or re-publish) the pre-mutation state.
func invalidateTokenCacheForMutation(key string) error {
	if !common.RedisEnabled || key == "" {
		return nil
	}
	ctx := context.Background()
	err := common.RDB.Set(ctx, getTokenCacheFenceKey(key), 1, time.Duration(tokenCacheFenceSeconds)*time.Second).Err()
	if err != nil {
		return err
	}
	return common.RDB.Del(ctx, getTokenCacheKey(key)).Err()
}

func prepareTokenQuotaCacheMutation(key string, operation string) {
	if !common.RedisEnabled {
		return
	}
	if err := invalidateTokenCacheForMutation(key); err != nil {
		common.SysError(fmt.Sprintf("starting %s without a token quota cache fence: %v", operation, err))
	}
}

func finalizeTokenQuotaCacheMutation(key string, operation string) {
	if !common.RedisEnabled {
		return
	}
	if err := invalidateTokenCacheForMutation(key); err != nil {
		common.SysError(fmt.Sprintf("committed %s but failed to finalize token quota cache fence: %v", operation, err))
	}
}

func discardTokenQuotaCacheSnapshot(key string, quotaVersion int64) error {
	if !common.RedisEnabled {
		return nil
	}
	const script = `
if redis.call('HEXISTS', KEYS[1], 'QuotaVersion') == 1
  and tonumber(redis.call('HGET', KEYS[1], 'QuotaVersion')) == tonumber(ARGV[1]) then
  redis.call('SET', KEYS[2], '1', 'EX', ARGV[2])
  redis.call('DEL', KEYS[1])
  return 1
end
return 0`
	return common.RDB.Eval(
		context.Background(),
		script,
		[]string{getTokenCacheKey(key), getTokenCacheFenceKey(key)},
		quotaVersion,
		tokenCacheFenceSeconds,
	).Err()
}

// cacheInitToken publishes a database snapshot only when no mutation fence is
// active. A newer quota version replaces an older live hash atomically; an
// equal version repairs unverified metadata only if the observed MAC still
// matches. Keep live integer counters from concurrent same-version deltas.
// Returns 0 when fenced, 1 for a new snapshot and 2 for the same version.
func cacheInitToken(token Token) (int, error) {
	if !common.RedisEnabled {
		return 0, nil
	}
	var persisted struct {
		QuotaVersion int64
	}
	if err := DB.Model(&Token{}).
		Select("COALESCE(quota_version, 0) AS quota_version").
		Where("id = ? AND "+commonKeyCol+" = ?", token.Id, token.Key).
		Take(&persisted).Error; err != nil {
		return 0, err
	}
	if persisted.QuotaVersion != token.QuotaVersion {
		return 0, ErrTokenQuotaCacheStale
	}
	runQuotaCacheRaceHook(tokenQuotaCacheAfterVersionCheckHook())
	allowIps := ""
	if token.AllowIps != nil {
		allowIps = *token.AllowIps
	}
	cacheKey := getTokenCacheKey(token.Key)
	var existing Token
	readErr := common.RedisHGetObj(cacheKey, &existing)
	if readErr != nil {
		// Decoding stops at the first unreadable field, before CacheMAC.
		existing.CacheMAC, _ = common.RDB.HGet(context.Background(), cacheKey, "CacheMAC").Result()
	}
	existing.Key = token.Key
	existingMAC, macErr := existing.cacheMAC()
	repair := readErr != nil || macErr != nil || !validAuthCacheMAC(existingMAC, existing.CacheMAC, existing.CacheExpiresAt)
	token.CacheExpiresAt = time.Now().Add(time.Duration(tokenCacheTTLSeconds()) * time.Second).UnixMilli()
	mac, err := token.cacheMAC()
	if err != nil {
		return 0, err
	}
	const script = `
if redis.call('EXISTS', KEYS[2]) == 1 then
  return 0
end
local current = tonumber(redis.call('HGET', KEYS[1], 'QuotaVersion'))
local incoming = tonumber(ARGV[17])
if current and current > incoming then
  return 3
end
if current == incoming and (ARGV[22] ~= 'true' or (redis.call('HGET', KEYS[1], 'CacheMAC') or '') ~= ARGV[23]) then
  redis.call('EXPIRE', KEYS[1], ARGV[19])
  return 2
end
redis.call('HDEL', KEYS[1], 'DeletedAt')
redis.call('HSET', KEYS[1],
  'Id', ARGV[1], 'UserId', ARGV[2], 'Status', ARGV[3], 'Name', ARGV[4],
  'CreatedTime', ARGV[5], 'ExpiredTime', ARGV[7],
  'UnlimitedQuota', ARGV[8], 'ModelLimitsEnabled', ARGV[9], 'ModelLimits', ARGV[10],
  'AllowIps', ARGV[11], 'Group', ARGV[12], 'CrossGroupRetry', ARGV[13],
  'AutoGroups', ARGV[14], 'QuotaVersion', ARGV[17], 'AllowUserQuotaQuery', ARGV[18],
  'CacheExpiresAt', ARGV[20], 'CacheMAC', ARGV[21], 'BoundChannelId', ARGV[24])
for _, counter in ipairs({{'AccessedTime', ARGV[6]}, {'RemainQuota', ARGV[15]}, {'UsedQuota', ARGV[16]}}) do
  if current ~= incoming or not string.match(redis.call('HGET', KEYS[1], counter[1]) or '', '^-?%d+$') then
    redis.call('HSET', KEYS[1], counter[1], counter[2])
  end
end
redis.call('EXPIRE', KEYS[1], ARGV[19])
if current == incoming then
  return 2
end
return 1`

	result, err := common.RDB.Eval(context.Background(), script, []string{
		cacheKey, getTokenCacheFenceKey(token.Key),
	},
		token.Id, token.UserId, token.Status, token.Name,
		token.CreatedTime, token.AccessedTime, token.ExpiredTime,
		strconv.FormatBool(token.UnlimitedQuota), strconv.FormatBool(token.ModelLimitsEnabled),
		token.ModelLimits, allowIps, token.Group, strconv.FormatBool(token.CrossGroupRetry),
		token.AutoGroups, token.RemainQuota, token.UsedQuota, token.QuotaVersion,
		strconv.FormatBool(token.AllowUserQuotaQuery),
		tokenCacheTTLSeconds(),
		token.CacheExpiresAt, mac, strconv.FormatBool(repair), existing.CacheMAC, token.BoundChannelId,
	).Int()
	if err != nil {
		return 0, err
	}
	if result == 3 {
		return 0, ErrTokenQuotaCacheStale
	}
	if result == 0 {
		return 0, nil
	}
	var current struct {
		QuotaVersion int64
	}
	postResult := DB.Model(&Token{}).
		Select("COALESCE(quota_version, 0) AS quota_version").
		Where("id = ? AND "+commonKeyCol+" = ?", token.Id, token.Key).
		Take(&current)
	if postResult.Error != nil || current.QuotaVersion != token.QuotaVersion {
		if discardErr := discardTokenQuotaCacheSnapshot(token.Key, token.QuotaVersion); discardErr != nil {
			return 0, discardErr
		}
		if postResult.Error != nil {
			return 0, postResult.Error
		}
		return 0, ErrTokenQuotaCacheStale
	}
	return result, nil
}

// cacheGetTokenByKey 从缓存读取 token；不完整的哈希（如仅有配额字段）会被拒绝。
func cacheGetTokenByKey(key string) (*Token, error) {
	if !common.RedisEnabled {
		return nil, fmt.Errorf("redis is not enabled")
	}
	var token Token
	if err := common.RedisHGetObj(getTokenCacheKey(key), &token); err != nil {
		return nil, err
	}
	if token.Id <= 0 {
		return nil, fmt.Errorf("token cache is incomplete")
	}
	versionPresent, err := common.RDB.HExists(context.Background(), getTokenCacheKey(key), "QuotaVersion").Result()
	if err != nil {
		return nil, err
	}
	if !versionPresent {
		return nil, fmt.Errorf("token cache quota version is missing")
	}
	token.Key = key
	mac, err := token.cacheMAC()
	if err != nil || !validAuthCacheMAC(mac, token.CacheMAC, token.CacheExpiresAt) {
		return nil, fmt.Errorf("token cache integrity check failed")
	}
	// Read the binding with the authoritative version, including for legacy hashes.
	var persisted struct {
		QuotaVersion   int64
		BoundChannelId int
	}
	if err := DB.Model(&Token{}).
		Select("COALESCE(quota_version, 0) AS quota_version, bound_channel_id").
		Where("id = ? AND "+commonKeyCol+" = ?", token.Id, key).
		Take(&persisted).Error; err != nil {
		return nil, err
	}
	if persisted.QuotaVersion != token.QuotaVersion {
		if err := discardTokenQuotaCacheSnapshot(key, token.QuotaVersion); err != nil {
			return nil, errors.Join(ErrTokenQuotaCacheStale, err)
		}
		return nil, ErrTokenQuotaCacheStale
	}
	token.BoundChannelId = persisted.BoundChannelId
	return &token, nil
}
