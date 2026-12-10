package valkey

import (
	"context"
	"encoding/json"
	"fmt"
	"strconv"
	"time"

	"github.com/flanksource/clicky/cache"
	"github.com/valkey-io/valkey-go"
)

var applyConditional = valkey.NewLuaScriptNoSha(`
local guards = tonumber(ARGV[1])
local writes = tonumber(ARGV[2])
for i = 1, guards do
    local at = 4 + (i - 1) * 2
    local actual = redis.call('GET', KEYS[i])
    if ARGV[at] == 'missing' then
        if actual then return 0 end
    elseif actual ~= ARGV[at + 1] then
        return 0
    end
end
if #KEYS > guards + writes then
    for at = 4 + (guards + writes) * 2, #ARGV do
        redis.call('XADD', KEYS[#KEYS], 'MAXLEN', '=', ARGV[3], '*', 'change', ARGV[at])
    end
end
for i = guards + 1, guards + writes do
    local at = 4 + (i - 1) * 2
    local expiry = ARGV[at]
    if expiry == 'del' then
        redis.call('DEL', KEYS[i])
    elseif string.sub(expiry, 1, 1) == '@' then
        redis.call('SET', KEYS[i], ARGV[at + 1], 'PXAT', string.sub(expiry, 2))
    else
        redis.call('SET', KEYS[i], ARGV[at + 1], 'PX', expiry)
    end
end
return 1
`)

func (s *kvStore) Apply(ctx context.Context, batch cache.ConditionalBatch) (_ bool, err error) {
	defer s.track(ctx).done(&err)
	if err = batch.Validate(); err != nil {
		return false, err
	}
	return s.apply(ctx, batch)
}

func (s *kvStore) apply(ctx context.Context, batch cache.ConditionalBatch) (bool, error) {
	count := len(batch.Guards) + len(batch.Writes)
	keys := make([]string, 0, count+1)
	args := make([]string, 3, 3+2*count)
	args[0], args[1] = strconv.Itoa(len(batch.Guards)), strconv.Itoa(len(batch.Writes))
	for _, guard := range batch.Guards {
		keys = append(keys, guard.Key)
		match := "value"
		if guard.Value == nil {
			match = "missing"
		}
		args = append(args, match, string(guard.Value))
	}
	for _, write := range batch.Writes {
		keys = append(keys, write.Key)
		args = append(args, writeExpiry(write), string(write.Value))
	}
	if b := batch.Changes; b != nil {
		keys = append(keys, b.Key)
		args[2] = strconv.Itoa(b.Limit)
		for _, change := range b.Events {
			raw, err := json.Marshal(change)
			if err != nil {
				return false, err
			}
			args = append(args, string(raw))
		}
	}
	ctx, cancel := s.ctx(ctx)
	defer cancel()
	ok, err := applyConditional.Exec(pipelineContext{ctx}, s.client, keys, args).AsInt64()
	return ok == 1, err
}

// writeExpiry is a write's expiry argument to applyConditional: "del", a PX
// milliseconds count, or "@" and a PXAT unix-milliseconds deadline.
func writeExpiry(write cache.Write) string {
	switch {
	case write.Delete:
		return "del"
	case !write.ExpireAt.IsZero():
		return "@" + strconv.FormatInt(max(write.ExpireAt.UnixMilli(), 1), 10)
	default:
		return strconv.FormatInt(atLeastOneMilli(write.TTL), 10)
	}
}

func (s *kvStore) SetBatch(ctx context.Context, writes []cache.Write) (err error) {
	defer s.track(ctx).done(&err)
	commands := make([]valkey.Completed, 0, len(writes))
	var bytes int
	for _, write := range writes {
		if write.Delete || write.Key == "" || write.TTL <= 0 || !write.ExpireAt.IsZero() {
			return fmt.Errorf("batch SET requires keys and a positive TTL (ExpireAt is for ConditionalBatch)")
		}
		commands = append(commands, s.client.B().Set().Key(write.Key).Value(string(write.Value)).
			PxMilliseconds(atLeastOneMilli(write.TTL)).Build())
		bytes += len(write.Value)
	}
	ctx, cancel := context.WithTimeout(ctx, min(s.setTimeout(bytes), 30*time.Second))
	defer cancel()
	for _, result := range s.client.DoMulti(pipelineContext{ctx}, commands...) {
		if err := result.Error(); err != nil {
			return err
		}
	}
	return nil
}
