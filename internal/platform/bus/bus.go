// Package bus is a small in-memory publish/subscribe bus.
//
// Producers publish a topic when something changed; subscribers (for example
// the SSE handler) decide what to reload. Delivery is best effort: a slow
// subscriber drops events instead of blocking producers, which is acceptable
// because the display reloads everything when it reconnects.
package bus

import "sync"

// Topic names what changed.
type Topic string

// Topics published by the domain modules.
const (
	TopicAgenda  Topic = "agenda"
	TopicWeather Topic = "weather"
	TopicLists   Topic = "lists" // list templates or ticks changed
)

// Bus fans out topics to subscribers.
type Bus struct {
	mu     sync.Mutex
	nextID int
	subs   map[int]chan Topic
}

// New returns an empty bus.
func New() *Bus {
	return &Bus{subs: make(map[int]chan Topic)}
}

// Publish sends the topic to every subscriber without blocking.
func (b *Bus) Publish(t Topic) {
	b.mu.Lock()
	defer b.mu.Unlock()
	for _, ch := range b.subs {
		select {
		case ch <- t:
		default: // subscriber is slow; it will catch up on reconnect
		}
	}
}

// Subscribe returns a channel of topics and a function that ends the
// subscription and closes the channel.
func (b *Bus) Subscribe() (<-chan Topic, func()) {
	b.mu.Lock()
	defer b.mu.Unlock()
	id := b.nextID
	b.nextID++
	ch := make(chan Topic, 16)
	b.subs[id] = ch
	var once sync.Once
	return ch, func() {
		once.Do(func() {
			b.mu.Lock()
			defer b.mu.Unlock()
			delete(b.subs, id)
			close(ch)
		})
	}
}
