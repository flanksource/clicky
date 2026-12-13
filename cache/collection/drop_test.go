package collection

import (
	"context"
	"fmt"
	"time"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	"github.com/flanksource/clicky/cache"
)

// changeKinds counts the changelog's events by kind.
func changeKinds(store cache.ChangeStore, key string) map[cache.ChangeKind]int {
	counts := map[cache.ChangeKind]int{}
	cursor := ""
	for {
		entries, err := store.ReadChanges(context.Background(), cache.ChangeRead{Key: key, After: cursor, Limit: 256})
		Expect(err).NotTo(HaveOccurred())
		if len(entries) == 0 {
			return counts
		}
		for _, e := range entries {
			counts[e.Change.Kind]++
		}
		cursor = entries[len(entries)-1].Cursor
	}
}

var _ = Describe("DropScope", func() {
	ctx := context.Background()

	It("deletes a scope's records and keys from L2 in guarded batches, keeps tombstones, and every process drops what it held", func() {
		h := newHarness()
		snapshots := func(o *Options[run]) { o.Snapshot = SnapshotPolicy{Every: 1} }
		a, b := h.open(snapshots), h.open(snapshots)
		const records = 200
		for i := range records {
			Expect(a.Put(ctx, run{ID: fmt.Sprintf("d%03d", i), Environment: "dev", Status: "passed", StartedAt: epoch.Add(time.Duration(i) * time.Second)})).To(Succeed())
		}
		Expect(a.Put(ctx, run{ID: "q1", Environment: "qa", Status: "passed", StartedAt: epoch})).To(Succeed())
		Expect(b.Query(ctx, Query[run]{Scopes: []string{"dev"}})).To(HaveField("Total", records))
		Expect(h.store.Get(ctx, b.snapshotKey("dev", ""))).NotTo(BeEmpty(), "loading the scope persisted its snapshot")
		removed := make(chan Key, records)
		b.Listen(func(ch Change[run]) {
			if ch.Kind == cache.Removed {
				removed <- ch.Key
			}
		})
		dev := Key{Scope: "dev", ID: "d000"}

		Expect(a.DropScope(ctx, "dev")).To(Succeed())

		_, err := h.store.Get(ctx, a.key("r", dev))
		Expect(err).To(MatchError(cache.ErrKeyNotFound))
		Expect(a.revisionL2(ctx, dev)).To(Equal(uint64(2)), "the revision stays as a tombstone")
		Expect(h.store.ZRevRange(ctx, a.membersKey("dev"), 0, -1)).To(BeEmpty())
		_, err = h.store.Get(ctx, a.snapshotKey("dev", ""))
		Expect(err).To(MatchError(cache.ErrKeyNotFound))
		Expect(a.Scopes(ctx)).To(Equal([]string{"qa"}))
		Expect(changeKinds(h.store, a.changesKey())[cache.Dropped]).To(Equal(4), "three batches of at most 85 records, then the scope")
		_, err = a.Get(ctx, dev)
		Expect(err).To(MatchError(ErrNotFound))
		Expect(a.Get(ctx, Key{Scope: "qa", ID: "q1"})).To(HaveField("ID", "q1"))

		Eventually(func() int { return len(removed) }).Should(Equal(records))
		Expect(b.Query(ctx, Query[run]{Scopes: []string{"dev"}})).To(HaveField("Total", 0))
		Expect(a.Put(ctx, run{ID: "d000", Environment: "dev", Status: "passed", StartedAt: epoch})).To(Succeed())
		Expect(a.revisionL2(ctx, dev)).To(Equal(uint64(3)), "a re-created record never reuses a revision")
	})

	It("stops a process that sees a drop batch from writing the scope's snapshot back", func() {
		h := newHarness()
		b := h.open(func(o *Options[run]) { o.Snapshot = SnapshotPolicy{Every: 1} })
		Expect(b.Put(ctx, run{ID: "d000", Environment: "dev", Status: "passed", StartedAt: epoch})).To(Succeed())
		Expect(b.Query(ctx, Query[run]{Scopes: []string{"dev"}})).To(HaveField("Total", 1))
		for _, key := range []string{b.snapshotKey("dev", ""), b.snapshotKey("dev", ":cursor")} {
			Expect(h.store.Del(ctx, key)).To(Succeed(), "as detachScope deletes it")
		}

		Expect(b.applyChange(ctx, idsEvent(cache.Dropped, "dev", []string{"d000"}, time.Now()))).To(Succeed())
		Expect(b.persistSnapshot(ctx, "dev")).To(Succeed())

		_, err := h.store.Get(ctx, b.snapshotKey("dev", ""))
		Expect(err).To(MatchError(cache.ErrKeyNotFound))
	})

	It("prevents a lagging process from republishing a dropped scope's snapshot", func() {
		h := newHarness()
		writer := h.open(func(o *Options[run]) {
			o.Snapshot = SnapshotPolicy{Every: 1}
			o.PollInterval = time.Hour
		})
		owner := h.open()
		put(owner, runs()[0])
		Expect(writer.Query(ctx, Query[run]{Scopes: []string{"dev"}})).To(HaveField("Total", 1))
		snap, found, err := writer.readSnapshot(ctx, "dev")
		Expect(err).NotTo(HaveOccurred())
		Expect(found).To(BeTrue())
		lease, held, err := writer.takeLease(ctx, writer.snapshotKey("dev", ":writer"))
		Expect(err).NotTo(HaveOccurred())
		Expect(held).To(BeTrue())
		Expect(owner.DropScope(ctx, "dev")).To(Succeed())

		Expect(writer.publishSnapshot(ctx, "dev", snap, lease.guard)).To(Succeed())
		lease.release()
		_, err = h.store.Get(ctx, writer.snapshotKey("dev", ""))
		Expect(err).To(MatchError(cache.ErrKeyNotFound), "the in-flight writer lost its lease")
		Expect(writer.persistSnapshot(ctx, "dev")).To(Succeed())
		_, err = h.store.Get(ctx, writer.snapshotKey("dev", ""))
		Expect(err).To(MatchError(cache.ErrKeyNotFound), "a new writer must check membership")
	})

	It("drops a prewarmed scope's ranks and L0", func() {
		h, clock := newHarness(), newFakeClock()
		rows := visits(4)
		seed(h, clock, rows...)
		c := openVisits(h, clock, prewarmed(Prewarm{Count: 4}, visitDB(clock, rows...)))
		Expect(c.Prewarm(ctx, "dev")).To(Succeed())
		Expect(held(c, "dev")).To(HaveLen(4))

		Expect(c.DropScope(ctx, "dev")).To(Succeed())

		Expect(c.warmScopeOf("dev")).To(BeNil())
		Expect(h.store.ZRevRange(ctx, c.refKey("dev"), 0, -1)).To(BeEmpty())
	})
})
