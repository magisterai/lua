//go:build unix

package library

import (
	"syscall"
	"time"
)

// processorTime is the time the process has spent running, in its own code and in the system's
// on its behalf, which is what C's clock counts. started is unused where that can be asked.
func processorTime(time.Time) float64 {
	var usage syscall.Rusage
	if err := syscall.Getrusage(syscall.RUSAGE_SELF, &usage); err != nil {
		return 0
	}
	return time.Duration(usage.Utime.Nano() + usage.Stime.Nano()).Seconds()
}
