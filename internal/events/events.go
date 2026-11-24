// Package events is the peer's invalidation-signal bus
// (Phase 5 WP 5.0.1, ADR 0013). The peer publishes small
// signals — topics named "stacks", "audit", "backup",
// "update", "notify", "peerstats" — and the UI receives
// them over GET /events (Server-Sent Events), then
// refetches the affected resource. Events are signals,
// never payloads: they carry only {topic, rev, ts}, so a
// lost event degrades to one stale render, never to a
// wrong one.
//
// Revs are per-topic monotonic counters held in memory
// only: the bus keeps no durable state (state is files —
// revs are presentation state) and keeps no replay
// buffer. A reconnect is therefore always a full resync
// on the client side; the server may skip a subscriber
// whose buffer overflows instead of blocking.
package events

import (
	"encoding/json"
	"fmt"
	"sync"
	"time"
)

// Topic is one invalidation channel (closed set).
type Topic string

const (
	TopicStacks     Topic = "stacks"
	TopicAudit      Topic = "audit"
	TopicBackup     Topic = "backup"
	TopicUpdate     Topic = "update"
	TopicNotify     Topic = "notify"
	TopicPeerStats  Topic = "peerstats"
	TopicMigrations Topic = "migrations"
)

// Envelope is the SSE data payload for one event. Rev is
// the per-topic monotonic counter (starts at 1); Ts is
// the wall-clock publish time (RFC 3339, informational —
// never used for freshness decisions).
type Envelope struct {
	Topic string `json:"topic"`
	Rev   uint64 `json:"rev"`
	Ts    string `json:"ts"`
}

// Publisher is the interface handlers publish through.
// A nil publisher is a no-op (handlers must accept it).
type Publisher interface {
	Publish(topic Topic)
}

// Bus is the fan-out hub. The zero value is invalid:
// build with New. Publish is non-blocking — a subscriber
// that falls behind by more than bufSize events is
// dropped (its channel is closed; the SSE handler returns
// and the client reconnects into a full resync).
type Bus struct {
	mu       sync.Mutex
	subs     map[chan Envelope]struct{}
	revs     map[Topic]uint64
	bufSize  int
	disabled bool
	// debounce collapses a burst of publishes on the same
	// topic into one event delivered window after the last
	// call in the burst (ADR 0013: stacks sync bursts).
	debounce map[Topic]*time.Timer
}

// New builds a Bus with the default buffer size.
func New() *Bus { return NewWith(16, false) }

// NewWith tunes the bus for tests (buffer size, disabled).
func NewWith(bufSize int, disabled bool) *Bus {
	if bufSize <= 0 {
		bufSize = 16
	}
	return &Bus{
		subs:     map[chan Envelope]struct{}{},
		revs:     map[Topic]uint64{},
		bufSize:  bufSize,
		disabled: disabled,
		debounce: map[Topic]*time.Timer{},
	}
}

// Publish records one event on topic and fans it out to
// every subscriber without blocking. The stacks topic is
// debounced (250ms): mesh sync applies many file writes
// per round and each would otherwise emit its own event.
// The migrations topic is debounced (350ms): a 3 GiB
// transfer publishes progress ticks every ~1 MiB —
// without debouncing that is thousands of full-list
// refetches per consumer (ADR 0028).
func (b *Bus) Publish(topic Topic) {
	if b == nil || b.disabled {
		return
	}
	if topic == TopicStacks {
		b.publishDebounced(topic, 250*time.Millisecond)
		return
	}
	if topic == TopicMigrations {
		b.publishDebounced(topic, 350*time.Millisecond)
		return
	}
	e := b.next(topic)
	b.fanout(e)
}

func (b *Bus) publishDebounced(topic Topic, window time.Duration) {
	b.mu.Lock()
	if t, ok := b.debounce[topic]; ok {
		t.Reset(window)
		b.mu.Unlock()
		return
	}
	b.debounce[topic] = time.AfterFunc(window, func() {
		b.mu.Lock()
		delete(b.debounce, topic)
		b.mu.Unlock()
		b.fanout(b.next(topic))
	})
	b.mu.Unlock()
}

func (b *Bus) fanout(e Envelope) {
	b.mu.Lock()
	defer b.mu.Unlock()
	for ch := range b.subs {
		select {
		case ch <- e:
		default:
			// Slow subscriber: drop it rather than
			// block the publisher (ADR 0013: correctness
			// never depends on delivery).
			delete(b.subs, ch)
			close(ch)
		}
	}
}

func (b *Bus) next(topic Topic) Envelope {
	b.mu.Lock()
	b.revs[topic]++
	rev := b.revs[topic]
	b.mu.Unlock()
	return Envelope{
		Topic: string(topic),
		Rev:   rev,
		Ts:    time.Now().UTC().Format(time.RFC3339),
	}
}

// Subscribe returns a channel for future envelopes plus
// an unsubscribe function. The channel is closed on
// unsubscribe or on drop (slow consumer).
func (b *Bus) Subscribe() (<-chan Envelope, func()) {
	ch := make(chan Envelope, b.bufSize)
	b.mu.Lock()
	if b.disabled {
		b.mu.Unlock()
		close(ch)
		return ch, func() {}
	}
	b.subs[ch] = struct{}{}
	b.mu.Unlock()
	var once sync.Once
	unsub := func() {
		once.Do(func() {
			b.mu.Lock()
			defer b.mu.Unlock()
			if _, ok := b.subs[ch]; ok {
				delete(b.subs, ch)
				close(ch)
			}
		})
	}
	return ch, unsub
}

// Rev returns the current counter for a topic (1-based
// once anything has been published).
func (b *Bus) Rev(topic Topic) uint64 {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.revs[topic]
}

// Marshal renders one envelope as its SSE data chunk.
func Marshal(e Envelope) ([]byte, error) {
	payload, err := json.Marshal(e)
	if err != nil {
		return nil, err
	}
	// SSE framing: "data: <json>\n\n"; the id line rides
	// on its own so EventSource exposes lastEventId.
	return []byte(fmt.Sprintf("id: %d\ndata: %s\n\n", e.Rev, payload)), nil
}
