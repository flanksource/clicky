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

// applyConditional takes ARGV guards, writes, change limit, sorted-set
// writes; then a (match, value) pair per guard, an (expiry, value) pair per
// write, a (ttl, count, score, member…) run per sorted-set write, and the
// change events. KEYS are the guards', the writes', the sorted sets' and,
// last, the changelog's.
var applyConditional = valkey.NewLuaScriptNoSha(`
local guards = tonumber(ARGV[1])
local writes = tonumber(ARGV[2])
local zwrites = tonumber(ARGV[4])
for i = 1, guards do
    local at = 5 + (i - 1) * 2
    local actual = redis.call('GET', KEYS[i])
    if ARGV[at] == 'missing' then
        if actual then return 0 end
    elseif actual ~= ARGV[at + 1] then
        return 0
    end
end
local zat = 5 + (guards + writes) * 2
local sets = {}
for i = 1, zwrites do
    sets[i] = zat
    zat = zat + 2 + tonumber(ARGV[zat + 1]) * 2
end
if #KEYS > guards + writes + zwrites then
    for at = zat, #ARGV do
        redis.call('XADD', KEYS[#KEYS], 'MAXLEN', '=', ARGV[3], '*', 'change', ARGV[at])
    end
end
for i = guards + 1, guards + writes do
    local at = 5 + (i - 1) * 2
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
    for m = 1, tonumber(ARGV[at + 1]) do
        redis.call('ZADD', key, ARGV[at + m * 2], ARGV[at + m * 2 + 1])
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
	keys := make([]string, 0, count+1)
	args := make([]string, 4, 4+2*count)
	args[0], args[1], args[2], args[3] = strconv.Itoa(len(batch.Guards)), strconv.Itoa(len(batch.Writes)), "0", strconv.Itoa(len(batch.ZWrites))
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
	// A batch of many records carries their payloads: its budget grows with
	// them, as a Set's does.
	ctx, cancel := context.WithTimeout(ctx, s.setTimeout(bytes))
	defer cancel()
	ok, err := applyConditional.Exec(pipelineContext{ctx}, s.client, keys, args).AsInt64()
	return ok == 1, err
}

// appendZWrite renders a sorted-set write as applyConditional's run: its TTL
// in milliseconds ("0" leaves the expiry alone), its member count, and a
// score and member per member, in member order.
func appendZWrite(args []string, z cache.ZWrite) []string {
	ttl := "0"
	if z.TTL > 0 {
		ttl = strconv.FormatInt(atLeastOneMilli(z.TTL), 10)
	}
	args = append(args, ttl, strconv.Itoa(len(z.Members)))
	for _, member := range slices.Sorted(maps.Keys(z.Members)) {
		args = append(args, strconv.FormatFloat(z.Members[member], 'f', -1, 64), member)
	}
	return args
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
