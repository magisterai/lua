//go:build !unix

package library

import "time"

// processorTime stands in for the time the process has spent running with the time that has
// passed since the library was made, on a system this package does not ask for the former.
func processorTime(started time.Time) float64 { return time.Since(started).Seconds() }
