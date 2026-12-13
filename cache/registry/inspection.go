package registry

import (
	"context"
	"fmt"

	"github.com/flanksource/clicky/cache"
)

// DebugSnapshot includes the host's explicit registry and process registrations.
// A dot cannot occur in registered names, so collisions remain addressable.
func (r *Registry) DebugSnapshot() *Registry {
	out := &Registry{resources: make(map[string]*resource)}
	registries := []*Registry{r}
	if r != Default {
		registries = append(registries, Default)
	}
	for _, reg := range registries {
		for _, name := range reg.Names() {
			res := *reg.get(name)
			if previous := out.resources[name]; previous != nil {
				name = "default." + name
				res.info.Name = name
			}
			if open := res.changes; open != nil {
				res.changes = func(ctx context.Context) (cache.ChangeFeed, error) {
					feed, err := open(ctx)
					feed.MeasureDelivery = true
					return feed, err
				}
			}
			out.resources[name] = &res
		}
	}
	return out
}

// InspectFunc returns aggregate metrics for scopes visible to this caller.
type InspectFunc func(context.Context) ([]ScopeStats, error)

type Inspection struct {
	Resource string       `json:"resource"`
	Scopes   []ScopeStats `json:"scopes"`
}

type ScopeStats struct {
	Scope   string           `json:"scope"`
	Tiers   [3]TierStats     `json:"tiers"`
	Source  int64            `json:"source"`
	Misses  int64            `json:"misses"`
	HitRate float64          `json:"hitRate"`
	Queries map[string]int64 `json:"queries"`
}

// HitRate is conditional on reaching this tier. MeanMs includes preceding
// misses and promotion for Gets served here. Bytes counts encoded records.
type TierStats struct {
	Disabled  bool    `json:"disabled,omitempty"`
	Tier      string  `json:"tier"`
	Entries   int     `json:"entries"`
	Bytes     int64   `json:"bytes"`
	Truncated bool    `json:"truncated"`
	Hits      int64   `json:"hits"`
	Attempts  int64   `json:"attempts"`
	HitRate   float64 `json:"hitRate"`
	MeanMs    float64 `json:"meanMs"`
}

// Inspect calls providers outside the registry lock. Resources without
// instrumentation remain visible with null scopes.
func (r *Registry) Inspect(ctx context.Context) ([]Inspection, error) {
	out := []Inspection{}
	for _, name := range r.Names() {
		item := Inspection{Resource: name}
		if inspect := r.get(name).inspect; inspect != nil {
			scopes, err := inspect(ctx)
			if err != nil {
				return nil, fmt.Errorf("inspect %s: %w", name, err)
			}
			item.Scopes = scopes
		}
		out = append(out, item)
	}
	return out, nil
}
