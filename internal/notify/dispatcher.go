package notify

import (
	"context"
	"sync"
	"time"

	"grove/internal/id"
)

// Level represents severity of a notification.
type Level string

const (
	LevelInfo     Level = "INFO"
	LevelWarn     Level = "WARN"
	LevelCritical Level = "CRITICAL"
)

// Notification holds a structured system event notification.
type Notification struct {
	ID        string    `json:"id"`
	Type      string    `json:"type"`      // "ORDER", "INVENTORY", "FINANCE", "HRM", "SYSTEM"
	Subject   string    `json:"subject"`   // e.g. "grove.events.order.created"
	Message   string    `json:"message"`   // e.g. "Order ord_123 registered"
	Level     Level     `json:"level"`     // "INFO", "WARN", "CRITICAL"
	Timestamp time.Time `json:"timestamp"`
	Read      bool      `json:"read"`
}

// Dispatcher coordinates publishing and in-memory buffering of notifications.
type Dispatcher interface {
	Publish(ctx context.Context, notif Notification) error
	ListRecent(limit int) []Notification
	Subscribe(ch chan<- Notification) func()
}

// MemoryDispatcher is a high-performance in-memory ring-buffered notification dispatcher (Rule 23, 29).
type MemoryDispatcher struct {
	mu          sync.RWMutex
	capacity    int
	buffer      []Notification
	subscribers map[chan<- Notification]struct{}
}

// NewMemoryDispatcher creates a bounded in-memory notification dispatcher.
func NewMemoryDispatcher(capacity int) *MemoryDispatcher {
	if capacity <= 0 {
		capacity = 100
	}
	return &MemoryDispatcher{
		capacity:    capacity,
		buffer:      make([]Notification, 0, capacity),
		subscribers: make(map[chan<- Notification]struct{}),
	}
}

// Publish stores the notification into the bounded ring buffer and broadcasts to subscribers.
func (d *MemoryDispatcher) Publish(_ context.Context, n Notification) error {
	if n.ID == "" {
		n.ID = "notif_" + id.New()
	}
	if n.Timestamp.IsZero() {
		n.Timestamp = time.Now()
	}
	if n.Level == "" {
		n.Level = LevelInfo
	}

	d.mu.Lock()
	if len(d.buffer) >= d.capacity {
		// Evict oldest item (bounded ring buffer)
		d.buffer = d.buffer[1:]
	}
	d.buffer = append(d.buffer, n)

	// Copy subscriber channels to release lock before fan-out
	subs := make([]chan<- Notification, 0, len(d.subscribers))
	for ch := range d.subscribers {
		subs = append(subs, ch)
	}
	d.mu.Unlock()

	// Non-blocking fan-out to subscribers (Rule 29)
	for _, ch := range subs {
		select {
		case ch <- n:
		default:
			// Consumer busy or slow; drop to preserve zero-hang pipeline
		}
	}

	return nil
}

// ListRecent retrieves up to `limit` most recent notifications in reverse chronological order.
func (d *MemoryDispatcher) ListRecent(limit int) []Notification {
	d.mu.RLock()
	defer d.mu.RUnlock()

	n := len(d.buffer)
	if n == 0 {
		return nil
	}
	if limit <= 0 || limit > n {
		limit = n
	}

	res := make([]Notification, limit)
	for i := 0; i < limit; i++ {
		res[i] = d.buffer[n-1-i]
	}
	return res
}

// Subscribe registers a notification receiver channel. Returns an unsubscribe teardown function.
func (d *MemoryDispatcher) Subscribe(ch chan<- Notification) func() {
	d.mu.Lock()
	d.subscribers[ch] = struct{}{}
	d.mu.Unlock()

	return func() {
		d.mu.Lock()
		delete(d.subscribers, ch)
		d.mu.Unlock()
	}
}
