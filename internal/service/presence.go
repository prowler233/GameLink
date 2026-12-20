package service

import (
	"context"
	"strconv"
	"time"

	"github.com/redis/go-redis/v9"
)

var presenceScript = redis.NewScript(`
redis.call('ZREMRANGEBYSCORE',KEYS[1],'-inf',ARGV[1])
redis.call('ZREMRANGEBYSCORE',KEYS[2],'-inf',ARGV[1])
if ARGV[4]=='leave' then redis.call('ZREM',KEYS[1],ARGV[3])
else redis.call('ZADD',KEYS[1],ARGV[2],ARGV[3]); redis.call('EXPIRE',KEYS[1],90) end
local last=redis.call('ZREVRANGE',KEYS[1],0,0,'WITHSCORES')
if #last==0 then redis.call('ZREM',KEYS[2],ARGV[5])
else redis.call('ZADD',KEYS[2],last[2],ARGV[5]) end
return 1`)

func (s *Service) TouchPresence(ctx context.Context, uid uint64, connection string, leave bool) error {
	now := time.Now().UnixMilli()
	action := "touch"
	if leave {
		action = "leave"
	}
	id := strconv.FormatUint(uid, 10)
	return presenceScript.Run(ctx, s.Redis, []string{"gl:presence:" + id, "gl:online"}, now, now+60000, connection, action, id).Err()
}

func (s *Service) Presence(ctx context.Context, ids []uint64) (map[uint64]bool, error) {
	online := map[uint64]bool{}
	if len(ids) == 0 {
		return online, nil
	}
	members := make([]string, 0, len(ids))
	for _, id := range ids {
		members = append(members, strconv.FormatUint(id, 10))
	}
	scores, err := s.Redis.ZMScore(ctx, "gl:online", members...).Result()
	if err != nil {
		return online, err
	}
	now := float64(time.Now().UnixMilli())
	for i, score := range scores {
		online[ids[i]] = score > now
	}
	return online, nil
}
