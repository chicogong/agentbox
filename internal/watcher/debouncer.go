package watcher

import (
	"sync"
	"time"
)

// Debouncer coalesces rapid event bursts into a single callback invocation
// after the quiet window elapses.
type Debouncer struct {
	duration time.Duration
	timer    *time.Timer
	mu       sync.Mutex
	stopped  bool
	callback func()
}

// NewDebouncer creates a Debouncer with the given quiet duration and callback.
func NewDebouncer(d time.Duration, callback func()) *Debouncer {
	return &Debouncer{
		duration: d,
		callback: callback,
	}
}

// Trigger schedules (or resets) the callback after the debounce window.
func (d *Debouncer) Trigger() {
	d.mu.Lock()
	defer d.mu.Unlock()

	if d.stopped {
		return
	}
	if d.timer != nil {
		d.timer.Stop()
	}

	d.timer = time.AfterFunc(d.duration, func() {
		d.mu.Lock()
		stopped := d.stopped
		d.mu.Unlock()
		if stopped || d.callback == nil {
			return
		}
		d.callback()
	})
}

// Stop cancels any pending invocation and prevents future triggers from firing.
func (d *Debouncer) Stop() {
	d.mu.Lock()
	defer d.mu.Unlock()

	d.stopped = true
	if d.timer != nil {
		d.timer.Stop()
		d.timer = nil
	}
}
