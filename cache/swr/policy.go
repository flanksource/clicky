package swr

import (
	"fmt"
	"time"
)

type Band struct {
	QuietFor   time.Duration
	Multiplier int
	StaleFor   time.Duration
}

type Policy struct {
	FreshFor     time.Duration
	MaxFreshFor  time.Duration
	StaleFor     time.Duration
	MaxLocalAge  time.Duration
	MaxSharedAge time.Duration
	Bands        []Band
}

type observation struct {
	ValidatedAt time.Time `json:"validatedAt"`
	ChangedAt   time.Time `json:"changedAt"`
	FreshUntil  time.Time `json:"freshUntil"`
	ServeUntil  time.Time `json:"serveUntil"`
	Stable      int       `json:"stable"`
}

func (p Policy) observe(now time.Time, prior observation, unchanged bool) observation {
	next := observation{ValidatedAt: now, ChangedAt: now}
	if unchanged {
		next.ChangedAt, next.Stable = prior.ChangedAt, prior.Stable
		if !now.Before(prior.FreshUntil) && next.Stable < 2 {
			next.Stable++
		}
	}
	fresh, stale := p.FreshFor, p.StaleFor
	if next.Stable >= 2 {
		for _, band := range p.Bands {
			if now.Sub(next.ChangedAt) < band.QuietFor {
				break
			}
			fresh = p.MaxFreshFor
			if p.FreshFor <= p.MaxFreshFor/time.Duration(band.Multiplier) {
				fresh = p.FreshFor * time.Duration(band.Multiplier)
			}
			stale = band.StaleFor
		}
	}
	next.FreshUntil = now.Add(fresh)
	next.ServeUntil = next.FreshUntil.Add(stale)
	if cap := now.Add(p.MaxSharedAge); cap.Before(next.ServeUntil) {
		next.ServeUntil = cap
	}
	return next
}

func (p Policy) localDeadline(o observation) time.Time {
	deadline := o.ValidatedAt.Add(p.MaxLocalAge)
	if o.ServeUntil.Before(deadline) {
		return o.ServeUntil
	}
	return deadline
}

func (p Policy) validate() error {
	if p.FreshFor <= 0 || p.MaxFreshFor < p.FreshFor || p.StaleFor < 0 || p.MaxLocalAge <= 0 || p.MaxSharedAge < p.MaxFreshFor {
		return fmt.Errorf("invalid freshness or retention limits")
	}
	var previous time.Duration
	for _, band := range p.Bands {
		if band.QuietFor <= previous || band.Multiplier < 1 || band.StaleFor < 0 {
			return fmt.Errorf("adaptive bands require increasing quiet periods, a positive multiplier, and a nonnegative stale window")
		}
		previous = band.QuietFor
	}
	return nil
}
