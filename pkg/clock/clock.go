// Package clock exposes one Raven process monotonic timeline. Callers must
// never subtract this value from a camera or RTSP wall-clock timestamp.
package clock

import "time"

var processStart = time.Now()

// Now returns a process-local monotonic reading in nanoseconds.
func Now() int64 { return int64(time.Since(processStart)) }
