// Package activity summarizes the launcher's retained events without exposing log
// output, process arguments, URLs or credentials to the navigation UI.
package activity

import "time"

// Window groups the last hour into 48 intervals of 75 seconds, oldest first.
// The 30-minute view uses the last 24 and the hour view pairs adjacent counts.
type Window struct {
	end     time.Time
	Buckets [48]int        `json:"buckets"`
	Running map[string]int `json:"running"` // site ID to port, zero while the port is unknown
}

func NewWindow(now time.Time) Window {
	return Window{end: now, Running: make(map[string]int)}
}

func (w *Window) Record(at time.Time) {
	age := w.end.Sub(at)
	if age >= 0 && age < time.Hour {
		w.Buckets[len(w.Buckets)-1-int(age/(time.Hour/48))]++
	}
}
