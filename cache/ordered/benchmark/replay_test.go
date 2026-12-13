package benchmark

import (
	"context"
	"fmt"
	"slices"
	"strconv"
	"testing"

	"github.com/flanksource/clicky/cache/ordered"
)

type transcript []ordered.Record[string]

func (t transcript) Read(_ context.Context, req ordered.ReadRequest) (ordered.Page[string], error) {
	if req.Before != nil || req.After != nil {
		return ordered.Page[string]{}, fmt.Errorf("benchmark source accepts only tail reads")
	}
	return ordered.Page[string]{Generation: "benchmark", Rows: slices.Clone(t[len(t)-req.Limit:])}, nil
}

func BenchmarkOrderedReplay(b *testing.B) {
	for _, count := range []int{100, 1000, 10000, 100000} {
		b.Run(fmt.Sprintf("rows=%d", count), func(b *testing.B) {
			source := make(transcript, count)
			for i := range source {
				seq := int64(i + 1)
				id := strconv.FormatInt(seq, 10)
				source[i] = ordered.Record[string]{Cursor: ordered.Cursor{ID: id, Order: seq}, Revision: "1", Value: id}
			}
			materializer, err := ordered.New(source, ordered.Options[string]{})
			if err != nil {
				b.Fatal(err)
			}
			b.ReportAllocs()
			for b.Loop() {
				page, err := materializer.Replay(b.Context(), "benchmark")
				if err != nil || len(page.Rows) != ordered.DefaultLookback {
					b.Fatalf("replay read %d rows with error %v", len(page.Rows), err)
				}
			}
		})
	}
}
