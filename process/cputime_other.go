//go:build !linux && !windows

package process

import "context"

// refineCPUTimes keeps the CPU times ps listed: darwin ps prints them to the
// hundredth of a second already.
func (s *Snapshot) refineCPUTimes(context.Context) error { return nil }
