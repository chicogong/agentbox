package watcher

import (
	"sync"
	"time"
)

// Debouncer 防抖处理器：将指定事件延迟并在窗口期内合并触发
type Debouncer struct {
	duration time.Duration
	timer    *time.Timer
	mu       sync.Mutex
	callback func()
}

// NewDebouncer 创建指定防抖时间窗口的防抖器
func NewDebouncer(d time.Duration, callback func()) *Debouncer {
	return &Debouncer{
		duration: d,
		callback: callback,
	}
}

// Trigger 触发事件，若在时间窗口内重复触发则重置计时
func (d *Debouncer) Trigger() {
	d.mu.Lock()
	defer d.mu.Unlock()

	if d.timer != nil {
		d.timer.Stop()
	}

	d.timer = time.AfterFunc(d.duration, func() {
		d.callback()
	})
}
