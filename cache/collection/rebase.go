package collection

import (
	"bytes"
	"fmt"
	"strconv"

	"github.com/flanksource/clicky/cache"
)

// rebaseBatch gives a queued record write a revision of its own when L2's
// revision has reached the one the write was made at, which happens when
// another process committed that revision first. The write still replaces
// what L2 holds, but its payload, revision key and changelog event carry a
// revision no other write used, so followers re-index it. remote holds the
// guards re-read from L2 for the batch's guards, in order.
func (c *Collection[T]) rebaseBatch(batch cache.ConditionalBatch, remote []cache.Guard) (cache.ConditionalBatch, error) {
	revisionKey := batch.Guards[0].Key
	queued, err := guardRevision(batch.Guards[0])
	if err != nil {
		return batch, err
	}
	current, err := guardRevision(remote[0])
	if err != nil {
		return batch, err
	}
	if current <= queued {
		return batch, nil
	}
	revision := current + 1
	writes := make([]cache.Write, len(batch.Writes))
	for i, w := range batch.Writes {
		switch {
		case w.Key == revisionKey:
			w.Value = []byte(strconv.FormatUint(revision, 10))
		case !w.Delete:
			_, body, ok := bytes.Cut(w.Value, []byte{'\n'})
			if !ok {
				return batch, fmt.Errorf("collection %s: queued payload of %s has no revision header", c.opts.Namespace, w.Key)
			}
			w.Value = append(append(strconv.AppendUint(nil, revision, 10), '\n'), body...)
		}
		writes[i] = w
	}
	changes := *batch.Changes
	changes.Events = append([]cache.Change(nil), changes.Events...)
	for i := range changes.Events {
		changes.Events[i].Revision = strconv.FormatUint(revision, 10)
	}
	return cache.ConditionalBatch{Guards: batch.Guards, Writes: writes, Sets: batch.Sets, Changes: &changes}, nil
}

// guardRevision is the revision a revision-key guard expects; no value is 0.
func guardRevision(g cache.Guard) (uint64, error) {
	if g.Value == nil {
		return 0, nil
	}
	revision, err := strconv.ParseUint(string(g.Value), 10, 64)
	if err != nil {
		return 0, fmt.Errorf("collection: revision %q of %s is not a number: %w", g.Value, g.Key, err)
	}
	return revision, nil
}
