// Package textindex is the contract between a collection and what searches its
// records' text, and Match, the adapter held in memory.
//
// An adapter is opened once per scope. A Maintained searcher is fed the
// records the collection holds, so it covers a scope only when the collection
// holds all of it. Any other Searcher answers from somewhere complete, such
// as the source database. Every searcher returns record ids: the collection
// reads the records, which files them in its own tiers.
//
// textindextest.Specs checks an adapter against this contract.
package textindex

import (
	"context"
	"iter"
)

// Field is one searchable text of a record. A match on the Title fields alone
// ranks above one that needs the others. A Whole field, such as an id or a
// code, is one word: it is not split as a name is.
type Field struct {
	Name  string `json:"name"`
	Text  string `json:"text"`
	Title bool   `json:"title,omitempty"`
	Whole bool   `json:"whole,omitempty"`
}

// Doc is a record's searchable text.
type Doc struct {
	ID     string
	Fields []Field
}

// Query is one search of a scope.
type Query struct {
	Text Text
	// Filters are the collection query's equality filters, for a searcher that
	// is not Maintained to apply itself.
	Filters map[string][]string
	// Within, when set, limits a Maintained searcher to the ids it admits: the
	// ones Filters select.
	Within func(id string) bool
	// Limit bounds the ids returned; 0 returns every match.
	Limit int
}

// Result is the matching ids in Text.Compare order.
type Result struct {
	IDs []string
	// Total is how many records match; a searcher that does not count them
	// reports one more than it returned when More is set.
	Total int
	More  bool
}

// Searcher finds a scope's records by text. It is safe for concurrent use.
type Searcher interface {
	// Supports reports whether Search answers queries like q.
	Supports(q Query) bool
	Search(ctx context.Context, q Query) (Result, error)
}

// Maintained is a Searcher over the records it is given.
type Maintained interface {
	Searcher
	// Install replaces every doc held.
	Install(docs iter.Seq[Doc]) error
	// Put adds doc or replaces the one with its id.
	Put(doc Doc) error
	// Delete forgets id; an unknown id is not an error.
	Delete(id string) error
	// Close releases the searcher, which is not used again.
	Close() error
}

// Adapter opens the searcher of one scope.
type Adapter interface {
	Open(scope string) (Searcher, error)
}

// AdapterFunc is a function as an Adapter.
type AdapterFunc func(scope string) (Searcher, error)

func (f AdapterFunc) Open(scope string) (Searcher, error) { return f(scope) }
