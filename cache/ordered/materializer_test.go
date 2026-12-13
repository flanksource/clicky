package ordered

import (
	"context"
	"fmt"
	"slices"
	"testing"

	"github.com/flanksource/clicky/cache"
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
)

func TestOrdered(t *testing.T) {
	RegisterFailHandler(Fail)
	RunSpecs(t, "Ordered cache suite")
}

type testSource struct {
	generation  string
	rows        []Record[string]
	expireAfter bool
}

func (s *testSource) Read(_ context.Context, req ReadRequest) (Page[string], error) {
	if err := req.Validate(); err != nil {
		return Page[string]{}, err
	}
	if req.After != nil && s.expireAfter {
		return Page[string]{}, ErrPageCursorExpired
	}
	rows := s.rows
	if req.After != nil {
		i := 0
		for i < len(rows) && rows[i].Cursor.Compare(*req.After) <= 0 {
			i++
		}
		rows = rows[i:min(i+req.Limit, len(rows))]
	} else {
		i := len(rows)
		for req.Before != nil && i > 0 && rows[i-1].Cursor.Compare(*req.Before) >= 0 {
			i--
		}
		rows = rows[max(0, i-req.Limit):i]
	}
	return Page[string]{Generation: s.generation, Rows: slices.Clone(rows)}, nil
}

func sampleRow(order int64) Record[string] {
	id := fmt.Sprintf("record-%d", order)
	return Record[string]{Cursor: Cursor{Order: order, ID: id}, Value: id}
}

var _ = Describe("Ordered materialization", func() {
	const partition = "thread"
	var source *testSource
	var materializer *Materializer[string]

	BeforeEach(func() {
		source = &testSource{generation: "first", rows: []Record[string]{sampleRow(1), sampleRow(2), sampleRow(3)}}
		var err error
		materializer, err = New(source, Options[string]{Lookback: 2, MaxPartitions: 1})
		Expect(err).NotTo(HaveOccurred())
	})

	It("pages history with exclusive cursors in ascending order", func(ctx SpecContext) {
		before := source.rows[2].Cursor
		page, err := materializer.Read(ctx, ReadRequest{Partition: partition, Before: &before, Limit: 2})
		Expect(err).NotTo(HaveOccurred())
		Expect(page.Rows).To(Equal(source.rows[:2]))
		after := source.rows[0].Cursor
		page, err = materializer.Read(ctx, ReadRequest{Partition: partition, After: &after, Limit: 2})
		Expect(err).NotTo(HaveOccurred())
		Expect(page.Rows).To(Equal(source.rows[1:]))
	})

	It("publishes changed rows including explicitly revised older IDs", func(ctx SpecContext) {
		initial, err := materializer.Replay(ctx, partition)
		Expect(err).NotTo(HaveOccurred())
		Expect(initial.Rows).To(Equal(source.rows[1:]))
		Expect(initial.Changes).To(BeEmpty())
		Expect(initial.ChangeCursor).NotTo(BeEmpty())
		older := source.rows[0]
		older.Value = "older revision"
		source.rows[2].Value = "newer revision"
		replay, err := materializer.Replay(ctx, partition, older)
		Expect(err).NotTo(HaveOccurred())
		Expect(replay.Updates).To(Equal([]Record[string]{older, source.rows[2]}))
		feed, err := materializer.Changes(partition)
		Expect(err).NotTo(HaveOccurred())
		entries, err := feed.Read(ctx, initial.ChangeCursor, 10)
		Expect(err).NotTo(HaveOccurred())
		Expect(entries).To(HaveLen(2))
		Expect(entries[0].Change.Kind).To(Equal(cache.Updated))
		Expect(entries[0].Change.Key).To(Equal(older.Cursor.ID))
		Expect(entries[1].Cursor).To(Equal(replay.ChangeCursor))
		unchanged, err := materializer.Replay(ctx, partition)
		Expect(err).NotTo(HaveOccurred())
		Expect(unchanged.Changes).To(BeEmpty())
		Expect(unchanged.ChangeCursor).To(Equal(replay.ChangeCursor))
	})

	It("resets when the source generation changes, including reused IDs", func(ctx SpecContext) {
		_, err := materializer.Replay(ctx, partition)
		Expect(err).NotTo(HaveOccurred())
		source.generation = "replacement"
		replay, err := materializer.Replay(ctx, partition)
		Expect(err).NotTo(HaveOccurred())
		Expect(replay.Reset).To(BeTrue())
		Expect(replay.Rows).To(Equal(source.rows[1:]))
		Expect(replay.Changes).To(HaveLen(1))
		Expect(replay.Changes[0].Kind).To(Equal(cache.Dropped))
	})

	It("discerns source deletion from records that only move out of the active window", func(ctx SpecContext) {
		_, err := materializer.Replay(ctx, partition)
		Expect(err).NotTo(HaveOccurred())
		source.rows = append(source.rows, sampleRow(4))
		replay, err := materializer.Replay(ctx, partition)
		Expect(err).NotTo(HaveOccurred())
		Expect(replay.Changes).To(HaveLen(1))
		Expect(replay.Changes[0].Kind).To(Equal(cache.Added))
		source.rows = slices.Delete(source.rows, 2, 3)
		replay, err = materializer.Replay(ctx, partition)
		Expect(err).NotTo(HaveOccurred())
		Expect(replay.Changes).To(HaveLen(1))
		Expect(replay.Changes[0].Kind).To(Equal(cache.Removed))
		Expect(replay.Changes[0].Key).To(Equal(sampleRow(3).Cursor.ID))
	})

	It("invalidates a subscriber's cursor when the bounded partition is evicted", func(ctx SpecContext) {
		initial, err := materializer.Replay(ctx, partition)
		Expect(err).NotTo(HaveOccurred())
		feed, err := materializer.Changes(partition)
		Expect(err).NotTo(HaveOccurred())
		_, err = materializer.Replay(ctx, "another-thread")
		Expect(err).NotTo(HaveOccurred())
		_, present := materializer.Active(partition)
		Expect(present).To(BeFalse())
		_, err = feed.Read(ctx, initial.ChangeCursor, 10)
		Expect(err).To(MatchError(cache.ErrChangeCursorExpired))
	})

	It("signals a reset when new rows overrun the lookback window", func(ctx SpecContext) {
		_, err := materializer.Replay(ctx, partition)
		Expect(err).NotTo(HaveOccurred())
		source.rows = append(source.rows, sampleRow(4), sampleRow(5), sampleRow(6))
		page, err := materializer.Replay(ctx, partition)
		Expect(err).NotTo(HaveOccurred())
		Expect(page.Reset).To(BeTrue())
		Expect(page.Rows).To(Equal(source.rows[4:]))
		Expect(page.Changes).To(HaveLen(1))
		Expect(page.Changes[0].Kind).To(Equal(cache.Dropped))
	})

	It("resets from the new tail when the replay cursor was lost to retention", func(ctx SpecContext) {
		_, err := materializer.Replay(ctx, partition)
		Expect(err).NotTo(HaveOccurred())
		source.rows = []Record[string]{sampleRow(5), sampleRow(6)}
		source.expireAfter = true
		page, err := materializer.Replay(ctx, partition)
		Expect(err).NotTo(HaveOccurred())
		Expect(page.Reset).To(BeTrue())
		Expect(page.Rows).To(Equal(source.rows))
	})

	DescribeTable("updates retained cursors without republishing unchanged records", func(ctx SpecContext, revision string) {
		for i := range source.rows {
			source.rows[i].Revision = revision
		}
		initial, err := materializer.Replay(ctx, partition)
		Expect(err).NotTo(HaveOccurred())
		source.rows[2].Cursor.Order++
		source.rows[2].Cursor.Tie = "later-tie"
		replay, err := materializer.Replay(ctx, partition)
		Expect(err).NotTo(HaveOccurred())
		Expect(replay.Changes).To(BeEmpty())
		Expect(replay.Updates).To(BeEmpty())
		Expect(replay.ChangeCursor).To(Equal(initial.ChangeCursor))
		active, found := materializer.Active(partition)
		Expect(found).To(BeTrue())
		Expect(active.Rows).To(Equal(source.rows[1:]))
	}, Entry("with an explicit revision", "version-1"), Entry("with value equality", ""))
})
