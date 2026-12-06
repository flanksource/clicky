package sse

import (
	"io"
	"strings"
)

// Event is one server-sent event a client received: its name ("" for the
// default "message"), its id, and its data lines joined with "\n".
type Event struct {
	Name string
	ID   string
	Data string
}

// Read parses an event stream, calling emit for each event as soon as its
// terminating blank line arrives, with the same WHATWG dispatch rules the hub
// relays streams by. It returns nil at the end of the stream, or the first read
// or emit error.
func Read(r io.Reader, emit func(Event) error) error {
	return readStream(r, func(ev streamEvent) error {
		return emit(Event{Name: ev.name, ID: ev.id, Data: strings.Join(ev.data, "\n")})
	}, func() error { return nil })
}
