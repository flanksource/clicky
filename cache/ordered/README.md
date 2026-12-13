# Ordered sources

Implement `ordered.Source[T]` to read a partition from its authoritative store. Return up to `Limit` rows in ascending `(Order, Tie, ID)` order. `Before` selects the closest earlier rows, `After` the closest later rows, and omitting both selects the tail. Keep `ID` stable across revisions and change `Generation` when a partition is replaced.

Create a materializer with `ordered.New(source, ordered.Options[T]{})`. `Replay(ctx, partition)` refreshes the active window, which holds up to 100 rows by default. Pass independently confirmed older changes as extra records to `Replay`. `Active(partition)` reads the retained window. Use `Read` with a row cursor and the page's generation to page across history. Treat returned records and values as immutable.

Use `Changes(partition)` to resume from `Replay`'s `ChangeCursor`. The feed contains IDs and revision metadata. A `Dropped` event or an expired change cursor means the reader should obtain a fresh snapshot. Authorize the partition before reading or following it.

Run the paging, late-revision, and reconnect examples in [`materializer_test.go`](materializer_test.go) from the Clicky module directory.

```sh
gavel test ./cache/ordered --framework ginkgo
gavel bench run ./cache/ordered/benchmark --pattern BenchmarkOrderedReplay
```
