package channelcapacity

import (
	"context"
	_ "embed"
	"errors"

	"github.com/go-redis/redis/v8"
)

//go:embed rolling.lua
var rollingSource string
var rollingScript = redis.NewScript(rollingSource)

func redisKeys(subject string) []string {
	prefix := "rolling:v1:{" + subject + "}:"
	return []string{prefix + "requests", prefix + "tokens", prefix + "weights"}
}

// Pipeline snapshots in batches. Use EVALSHA after warming the script cache.
func (l *Limiter) redisSnapshots(ctx context.Context, keys []string) (map[string]Snapshot, error) {
	out := make(map[string]Snapshot, len(keys))
	if len(keys) == 0 {
		return out, nil
	}
	if err := rollingScript.Load(ctx, l.redis).Err(); err != nil {
		return nil, err
	}
	for len(keys) > 0 {
		batch := keys[:min(len(keys), 128)]
		keys = keys[len(batch):]
		cmds := make([]*redis.Cmd, len(batch))
		_, err := l.redis.Pipelined(ctx, func(p redis.Pipeliner) error {
			for i, k := range batch {
				cmds[i] = rollingScript.EvalSha(ctx, p, redisKeys(k), "snapshot", "", 0, 0, 0)
			}
			return nil
		})
		if err != nil {
			return nil, err
		}
		for i, cmd := range cmds {
			v, err := cmd.Int64Slice()
			if err != nil {
				return nil, err
			}
			if len(v) != 5 {
				return nil, errors.New("invalid Redis snapshot")
			}
			out[batch[i]] = Snapshot{RPM: v[0], TPM: v[1], Reserved: v[2], RPMNext: v[3], TPMNext: v[4]}
		}
	}
	return out, nil
}
