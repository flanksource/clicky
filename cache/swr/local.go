package swr

import (
	"bytes"
	"container/list"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sync"
	"time"
)

// LocalPool shares one payload budget across local-only snapshot types.
// Groups with no ceiling can use every byte left by bounded groups.
type LocalPool struct {
	mu      sync.Mutex
	target  int64
	used    int64
	sizes   map[string]int64
	records map[localKey]*list.Element
	order   list.List
	running map[localKey]*localCall
}

type localKey struct{ group, key string }
type localCall struct {
	done chan struct{}
	data []byte
	err  error
}

var errLocalLoadAborted = errors.New("local cache load did not complete")

type localSnapshot struct {
	key  localKey
	data []byte
	observation
	retry time.Time
}

func (s *localSnapshot) weight() int64 { return int64(len(s.data) + len(s.key.key) + len(s.key.group)) }

type LocalOptions struct {
	Group   string
	Limit   int64
	Policy  Policy
	Now     func() time.Time
	OnError func(error)
	Force   bool
}

func NewLocalPool(target int64) *LocalPool {
	if target <= 0 {
		panic("local cache target must be positive")
	}
	return &LocalPool{target: target, sizes: map[string]int64{}, records: map[localKey]*list.Element{}, running: map[localKey]*localCall{}}
}

func (p *LocalPool) Bytes(group string) int64 {
	p.mu.Lock()
	defer p.mu.Unlock()
	if group == "" {
		return p.used
	}
	return p.sizes[group]
}
func (p *LocalPool) Resize(target int64) {
	if target <= 0 {
		panic("local cache target must be positive")
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	p.target = target
	for p.used > target {
		p.remove(p.order.Back())
	}
}
func (p *LocalPool) remove(e *list.Element) {
	s := p.order.Remove(e).(*localSnapshot)
	delete(p.records, s.key)
	p.used -= s.weight()
	p.sizes[s.key.group] -= s.weight()
	if p.sizes[s.key.group] == 0 {
		delete(p.sizes, s.key.group)
	}
}
func (p *LocalPool) store(s *localSnapshot, limit int64) {
	if old := p.records[s.key]; old != nil {
		p.remove(old)
	}
	if s.weight() > p.target || limit > 0 && s.weight() > limit {
		return
	}
	if limit > 0 {
		for e := p.order.Back(); e != nil && p.sizes[s.key.group]+s.weight() > limit; {
			prev := e.Prev()
			if e.Value.(*localSnapshot).key.group == s.key.group {
				p.remove(e)
			}
			e = prev
		}
	}
	for p.used+s.weight() > p.target {
		p.remove(p.order.Back())
	}
	p.records[s.key] = p.order.PushFront(s)
	p.used += s.weight()
	p.sizes[s.key.group] += s.weight()
}

// LoadLocal returns independent JSON snapshots. Only the first stale reader
// schedules revalidation. Expired readers wait for that same observation.
func LoadLocal[T any](ctx context.Context, p *LocalPool, o LocalOptions, id string, load func(context.Context) (T, error)) (T, error) {
	var result T
	if err := o.Policy.validate(); err != nil {
		return result, err
	}
	if o.Group == "" || o.Limit < 0 || o.OnError == nil || load == nil {
		return result, errors.New("invalid local cache loader options")
	}
	if o.Now == nil {
		o.Now = time.Now
	}
	raw, err := p.read(ctx, localKey{o.Group, id}, o, func(ctx context.Context) ([]byte, error) {
		value, err := load(ctx)
		if err != nil {
			return nil, err
		}
		return json.Marshal(value)
	})
	if err != nil {
		return result, err
	}
	err = json.Unmarshal(raw, &result)
	return result, err
}

type localLoader func(context.Context) ([]byte, error)

func (p *LocalPool) read(ctx context.Context, key localKey, o LocalOptions, load localLoader) ([]byte, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	p.mu.Lock()
	now := o.Now()
	var prior *localSnapshot
	if e := p.records[key]; e != nil {
		prior = e.Value.(*localSnapshot)
		p.order.MoveToFront(e)
	}
	serve := !o.Force && prior != nil && now.Before(o.Policy.localDeadline(prior.observation))
	call := p.running[key]
	if serve && (now.Before(prior.FreshUntil) || now.Before(prior.retry) || call != nil) {
		p.mu.Unlock()
		return prior.data, nil
	}
	if call != nil {
		p.mu.Unlock()
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-call.done:
			return call.data, call.err
		}
	}
	call = &localCall{done: make(chan struct{})}
	p.running[key] = call
	p.mu.Unlock()
	run := func(ctx context.Context) {
		loaded := false
		// Cleanup also runs when load panics, so later readers never join an abandoned flight.
		defer func() {
			if !loaded {
				call.err = errLocalLoadAborted
			}
			p.finish(key, call, prior, o)
		}()
		call.data, call.err = load(ctx)
		loaded = true
	}
	if serve {
		go func() {
			bg, cancel := context.WithTimeout(context.WithoutCancel(ctx), time.Minute)
			defer cancel()
			defer func() {
				if recovered := recover(); recovered != nil {
					o.OnError(fmt.Errorf("local cache refresh panicked: %v", recovered))
				} else if call.err != nil {
					o.OnError(call.err)
				}
			}()
			run(bg)
		}()
		return prior.data, nil
	}
	run(ctx)
	return call.data, call.err
}

func (p *LocalPool) finish(key localKey, call *localCall, prior *localSnapshot, o LocalOptions) {
	p.mu.Lock()
	defer p.mu.Unlock()
	defer close(call.done)
	delete(p.running, key)
	if call.err != nil {
		if prior != nil {
			prior.retry = o.Now().Add(min(o.Policy.FreshFor, time.Minute))
		}
		return
	}
	var prev observation
	if prior != nil {
		prev = prior.observation
	}
	obs := o.Policy.observe(o.Now(), prev, prior != nil && bytes.Equal(call.data, prior.data))
	p.store(&localSnapshot{key: key, data: call.data, observation: obs}, o.Limit)
}
