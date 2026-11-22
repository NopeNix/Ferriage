package events

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func recv(t *testing.T, ch <-chan Envelope, d time.Duration) Envelope {
	t.Helper()
	select {
	case e, ok := <-ch:
		if !ok {
			t.Fatal("channel closed")
		}
		return e
	case <-time.After(d):
		t.Fatal("timed out waiting for event")
		return Envelope{}
	}
}

func TestPublishToSubscriber(t *testing.T) {
	b := New()
	ch, unsub := b.Subscribe()
	defer unsub()
	b.Publish(TopicAudit)
	e := recv(t, ch, 100*time.Millisecond)
	if e.Topic != "audit" || e.Rev != 1 || e.Ts == "" {
		t.Fatalf("envelope = %+v, want topic=audit rev=1 ts set", e)
	}
	if b.Rev(TopicAudit) != 1 {
		t.Fatalf("Rev(audit) = %d, want 1", b.Rev(TopicAudit))
	}
}

func TestRevsArePerTopic(t *testing.T) {
	b := New()
	b.Publish(TopicAudit)
	b.Publish(TopicBackup)
	b.Publish(TopicAudit)
	if b.Rev(TopicAudit) != 2 || b.Rev(TopicBackup) != 1 {
		t.Fatalf("revs audit=%d backup=%d, want 2/1", b.Rev(TopicAudit), b.Rev(TopicBackup))
	}
}

func TestSlowSubscriberDroppedNotBlocking(t *testing.T) {
	b := NewWith(1, false)
	ch, _ := b.Subscribe()
	// One event fills the buffer; the second must drop.
	b.Publish(TopicAudit)
	done := make(chan struct{})
	go func() {
		defer close(done)
		for i := 0; i < 10; i++ {
			b.Publish(TopicAudit)
		}
	}()
	select {
	case <-done:
	case <-time.After(200 * time.Millisecond):
		t.Fatal("Publish blocked on slow subscriber")
	}
	// The channel must be closed (dropped after overflow).
	// Drain the one buffered item first; closure must follow.
	select {
	case <-ch:
	case <-time.After(100 * time.Millisecond):
		t.Fatal("expected buffered event before drop")
	}
	select {
	case _, ok := <-ch:
		if ok {
			t.Fatal("expected dropped channel to be closed")
		}
	case <-time.After(100 * time.Millisecond):
		t.Fatal("dropped channel was not closed")
	}
	// Verify the subscriber was removed from the fan-out set.
	b.mu.Lock()
	remaining := len(b.subs)
	b.mu.Unlock()
	if remaining != 0 {
		t.Fatal("slow subscriber still in fan-out set")
	}
}

func TestDebounceStacks(t *testing.T) {
	b := New()
	ch, unsub := b.Subscribe()
	defer unsub()
	for i := 0; i < 5; i++ {
		b.Publish(TopicStacks)
		time.Sleep(50 * time.Millisecond)
	}
	// Only one event should arrive after the last publish.
	select {
	case e := <-ch:
		if e.Topic != "stacks" {
			t.Fatalf("topic = %q, want stacks", e.Topic)
		}
	case <-time.After(600 * time.Millisecond):
		t.Fatal("no debounced stacks event")
	}
	select {
	case <-ch:
		t.Fatal("expected burst to coalesce into one event")
	case <-time.After(150 * time.Millisecond):
	}
	if b.Rev(TopicStacks) != 1 {
		t.Fatalf("Rev(stacks) = %d, want 1 after coalesced burst", b.Rev(TopicStacks))
	}
}

func TestUnsubscribe(t *testing.T) {
	b := New()
	ch, unsub := b.Subscribe()
	unsub()
	select {
	case _, ok := <-ch:
		if ok {
			t.Fatal("unsubscribe should close the channel")
		}
	case <-time.After(50 * time.Millisecond):
		t.Fatal("unsubscribe did not close channel")
	}
	unsub() // idempotent
}

func TestDisabledBus(t *testing.T) {
	b := NewWith(16, true)
	ch, _ := b.Subscribe()
	select {
	case _, ok := <-ch:
		if ok {
			t.Fatal("disabled bus subscribe should close immediately")
		}
	default:
	}
	b.Publish(TopicAudit)
	if b.Rev(TopicAudit) != 0 {
		t.Fatalf("disabled bus Rev = %d, want 0", b.Rev(TopicAudit))
	}
}

func TestHandlerSSE(t *testing.T) {
	b := New()
	mux := http.NewServeMux()
	mux.Handle("/events", b.Handler())
	srv := httptest.NewServer(mux)
	defer srv.Close()

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	req, _ := http.NewRequestWithContext(ctx, "GET", srv.URL+"/events", nil)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("GET /events: %v", err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.Header.Get("Content-Type") != "text/event-stream" {
		t.Fatalf("Content-Type = %q", resp.Header.Get("Content-Type"))
	}
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d", resp.StatusCode)
	}
	b.Publish(TopicAudit)
	buf := make([]byte, 4096)
	n, err := resp.Body.Read(buf)
	if err != nil {
		t.Fatalf("read: %v", err)
	}
	body := string(buf[:n])
	if !strings.Contains(body, "data: ") || !strings.Contains(body, `"topic":"audit"`) {
		t.Fatalf("body = %q, want an audit data line", body)
	}
	// Envelope must be valid JSON with topic+rev+ts.
	var e Envelope
	line := strings.Split(strings.Split(body, "data: ")[1], "\n")[0]
	if err := json.Unmarshal([]byte(line), &e); err != nil {
		t.Fatalf("envelope JSON: %v (%q)", err, line)
	}
	if e.Topic != "audit" || e.Rev != 1 || e.Ts == "" {
		t.Fatalf("envelope = %+v", e)
	}
}

func TestHandlerAcceptsLastEventID(t *testing.T) {
	b := New()
	mux := http.NewServeMux()
	mux.Handle("/events", b.Handler())
	srv := httptest.NewServer(mux)
	defer srv.Close()

	// A malformed Last-Event-ID and a well-formed one must
	// both connect cleanly (reconnect = fresh resync).
	for _, id := range []string{"garbage", "7"} {
		ctx, cancel := context.WithTimeout(context.Background(), 500*time.Millisecond)
		req, _ := http.NewRequestWithContext(ctx, "GET", srv.URL+"/events", nil)
		req.Header.Set("Last-Event-ID", id)
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			cancel()
			t.Fatalf("GET /events id=%q: %v", id, err)
		}
		if resp.StatusCode != http.StatusOK {
			_ = resp.Body.Close()
			cancel()
			t.Fatalf("id=%q status = %d", id, resp.StatusCode)
		}
		cancel()
		_ = resp.Body.Close()
	}
}

func TestMarshalShape(t *testing.T) {
	chunk, err := Marshal(Envelope{Topic: "stacks", Rev: 3, Ts: "2026-11-22T15:00:00Z"})
	if err != nil {
		t.Fatal(err)
	}
	s := string(chunk)
	if !strings.HasPrefix(s, "id: 3\n") || !strings.HasSuffix(s, "\n\n") {
		t.Fatalf("chunk = %q", s)
	}
	var e Envelope
	line := strings.Split(strings.Split(s, "data: ")[1], "\n")[0]
	if err := json.Unmarshal([]byte(line), &e); err != nil {
		t.Fatal(err)
	}
	if e.Topic != "stacks" || e.Rev != 3 {
		t.Fatalf("e = %+v", e)
	}
}
