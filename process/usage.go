package process

import "time"

// Usage is what one process uses as ReadUsage found it. State is gopsutil's
// word for what it is doing, such as "running", "sleep" or "stop".
type Usage struct {
	CPUTime  time.Duration
	RSSBytes uint64
	VMSBytes uint64
	State    string
}
