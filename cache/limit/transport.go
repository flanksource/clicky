package limit

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"
)

const refusalPeek = 4 << 10

// Observation is what one response says about its limit.
type Observation struct {
	// Counted reports whether the response carried a counter.
	Counted                bool
	Resource               string
	Limit, Remaining, Used int
	Reset                  time.Time
	// Refused is set when the upstream rejected the request for its rate.
	Refused    bool
	RetryAfter time.Duration
}

type priorityKey struct{}

// WithPriority sets the priority of the requests made under ctx. Background
// work stays Scheduled however many layers it passes through.
func WithPriority(ctx context.Context, p Priority) context.Context {
	if PriorityOf(ctx) == Scheduled {
		return ctx
	}
	return context.WithValue(ctx, priorityKey{}, p)
}

// PriorityOf is the priority set on ctx, OnDemand by default.
func PriorityOf(ctx context.Context) Priority {
	p, _ := ctx.Value(priorityKey{}).(Priority)
	return p
}

// Transport checks each request against its limit before sending it, and learns
// the limit from the response. A blocked request fails with *ErrBlocked and
// never reaches the network.
type Transport struct {
	Next http.RoundTripper
	// Limits resolves the limits a request is checked against.
	Limits func(context.Context) (*Limits, error)
	// Classify names what a request is counted against. ok is false for a
	// request no limit applies to.
	Classify func(*http.Request) (call Call, ok bool)
}

func (t *Transport) RoundTrip(req *http.Request) (*http.Response, error) {
	call, ok := t.Classify(req)
	if !ok {
		return t.Next.RoundTrip(req)
	}
	limits, err := t.Limits(req.Context())
	if err == nil {
		err = limits.Acquire(req.Context(), call)
	}
	if err != nil {
		if req.Body != nil {
			_ = req.Body.Close()
		}
		return nil, err
	}
	resp, err := t.Next.RoundTrip(req)
	if err != nil {
		limits.Release(call)
		return nil, err
	}
	seen, err := counters(resp.Header, limits.now())
	if err != nil {
		limits.onError(err) // the response itself is good
	}
	seen.Refused, err = refused(resp, seen)
	limits.Observe(req.Context(), call, seen)
	if err != nil {
		_ = resp.Body.Close()
		return nil, err
	}
	return resp, nil
}

// counters reads the X-RateLimit-* and Retry-After headers.
func counters(h http.Header, now time.Time) (Observation, error) {
	seen := Observation{Resource: h.Get("X-RateLimit-Resource"), RetryAfter: retryAfter(h.Get("Retry-After"), now)}
	if raw := h.Get("X-RateLimit-Remaining"); raw != "" {
		values := make([]int, 4)
		for i, name := range []string{"X-RateLimit-Remaining", "X-RateLimit-Limit", "X-RateLimit-Used", "X-RateLimit-Reset"} {
			value := h.Get(name)
			if value == "" {
				continue
			}
			n, err := strconv.Atoi(value)
			if err != nil {
				return seen, fmt.Errorf("limit: response header %s: %w", name, err)
			}
			values[i] = n
		}
		seen.Counted = true
		seen.Remaining, seen.Limit, seen.Used, seen.Reset = values[0], values[1], values[2], time.Unix(int64(values[3]), 0)
	}
	return seen, nil
}

// refused reports a refusal for rate. A 403 is one only when it says so: it is
// also how an API denies permission.
func refused(resp *http.Response, seen Observation) (bool, error) {
	switch {
	case resp.StatusCode == http.StatusTooManyRequests:
		return true, nil
	case resp.StatusCode != http.StatusForbidden:
		return false, nil
	case seen.RetryAfter > 0 || seen.Counted && seen.Remaining == 0:
		return true, nil
	}
	return mentionsLimit(resp)
}

// mentionsLimit looks for a secondary limit, which only the body names, and
// leaves the body readable.
func mentionsLimit(resp *http.Response) (bool, error) {
	head, err := io.ReadAll(io.LimitReader(resp.Body, refusalPeek))
	if err != nil {
		return false, fmt.Errorf("limit: read refusal: %w", err)
	}
	resp.Body = struct {
		io.Reader
		io.Closer
	}{io.MultiReader(bytes.NewReader(head), resp.Body), resp.Body}
	return strings.Contains(strings.ToLower(string(head)), "rate limit"), nil
}

func retryAfter(value string, now time.Time) time.Duration {
	if value == "" {
		return 0
	}
	if seconds, err := strconv.Atoi(value); err == nil {
		return max(0, time.Duration(seconds)*time.Second)
	}
	if at, err := http.ParseTime(value); err == nil {
		return max(0, at.Sub(now))
	}
	return 0
}
