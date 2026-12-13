package valkey

import (
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"strconv"
	"time"

	"github.com/flanksource/clicky/cache"
	"github.com/valkey-io/valkey-go"
)

// applyConditional takes the guard, write and sorted-set counts, followed
// by each operation's arguments and each change log's retention and events.
// KEYS names the guards, writes, sorted sets and change logs in that order.
var applyConditional = valkey.NewLuaScriptNoSha(`
local guards = tonumber(ARGV[1])
local writes = tonumber(ARGV[2])
local zwrites = tonumber(ARGV[3])
for i = 1, guards do
    local at = 4 + (i - 1) * 2
    local actual = redis.call('GET', KEYS[i])
    if ARGV[at] == 'missing' then
        if actual then return 0 end
    elseif actual ~= ARGV[at + 1] then
        return 0
    end
end
local zat = 4 + (guards + writes) * 2
local sets = {}
for i = 1, zwrites do
    local typ = redis.call('TYPE', KEYS[guards + writes + i]).ok
    if typ ~= 'none' and typ ~= 'zset' then
        return redis.error_reply('conditional sorted-set key holds a different type')
    end
    sets[i] = zat
    zat = zat + 3 + tonumber(ARGV[zat + 1]) * 2 + tonumber(ARGV[zat + 2])
end
local origins = {}
for i = guards + writes + zwrites + 1, #KEYS do
    local typ = redis.call('TYPE', KEYS[i]).ok
    if typ ~= 'none' and typ ~= 'stream' then
        return redis.error_reply('conditional change log key holds a different type')
    end
    origins[i] = typ == 'none'
end
for i = guards + writes + zwrites + 1, #KEYS do
    local retention, count = ARGV[zat], tonumber(ARGV[zat + 1])
    local from = zat + 2
    if origins[i] then
        redis.call('XADD', KEYS[i], 'MAXLEN', '=', retention, '*', 'change', ARGV[from], 'origin', '1')
        from = from + 1
    end
    for at = from, zat + 1 + count do
        redis.call('XADD', KEYS[i], 'MAXLEN', '=', retention, '*', 'change', ARGV[at])
    end
    zat = zat + 2 + count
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
for i = 1, zwrites do
    local key, at = KEYS[guards + writes + i], sets[i]
    local added, removed = tonumber(ARGV[at + 1]), tonumber(ARGV[at + 2])
    for m = 1, removed do
        redis.call('ZREM', key, ARGV[at + 2 + added * 2 + m])
    end
    for m = 1, added do
        redis.call('ZADD', key, ARGV[at + 1 + m * 2], ARGV[at + 2 + m * 2])
    end
    if ARGV[at] ~= '0' then
        redis.call('PEXPIRE', key, ARGV[at])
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
	count := len(batch.Guards) + len(batch.Writes) + len(batch.ZWrites)
	keys := make([]string, 0, count+1+len(batch.ChangeBatches))
	args := make([]string, 3, 3+2*count)
	args[0], args[1], args[2] = strconv.Itoa(len(batch.Guards)), strconv.Itoa(len(batch.Writes)), strconv.Itoa(len(batch.ZWrites))
	for _, guard := range batch.Guards {
		keys = append(keys, guard.Key)
		match := "value"
		if guard.Value == nil {
			match = "missing"
		}
		args = append(args, match, string(guard.Value))
	}
	var bytes int
	for _, write := range batch.Writes {
		keys = append(keys, write.Key)
		args = append(args, writeExpiry(write), string(write.Value))
		bytes += len(write.Value)
	}
	for _, z := range batch.ZWrites {
		keys = append(keys, z.Key)
		args = appendZWrite(args, z)
	}
	for b := range batch.ChangeLogs() {
		keys = append(keys, b.Key)
		args = append(args, strconv.Itoa(b.Limit), strconv.Itoa(len(b.Events)))
		for _, change := range b.Events {
			raw, err := json.Marshal(change)
			if err != nil {
				return false, err
			}
			args = append(args, string(raw))
		}
	}
	// A batch of many records carries their payloads: its budget grows with
	// them, as a Set's does.
	ctx, cancel := context.WithTimeout(ctx, s.setTimeout(bytes))
	defer cancel()
	ok, err := applyConditional.Exec(pipelineContext{ctx}, s.client, keys, args).AsInt64()
	return ok == 1, err
}

// appendZWrite renders a sorted-set write as applyConditional's run: its TTL
// in milliseconds ("0" leaves the expiry alone), add and remove counts,
// score/member pairs in member order, and members to remove.
func appendZWrite(args []string, z cache.ZWrite) []string {
	ttl := "0"
	if z.TTL > 0 {
		ttl = strconv.FormatInt(atLeastOneMilli(z.TTL), 10)
	}
	args = append(args, ttl, strconv.Itoa(len(z.Members)), strconv.Itoa(len(z.Remove)))
	for _, member := range slices.Sorted(maps.Keys(z.Members)) {
		args = append(args, strconv.FormatFloat(z.Members[member], 'f', -1, 64), member)
	}
	return append(args, z.Remove...)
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
