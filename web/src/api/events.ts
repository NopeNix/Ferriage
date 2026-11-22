import type { EventEnvelope } from "./types";

// Singleton SSE client for the peer event bus (ADR 0013, WP 5.0.1).
// One EventSource per page, shared by every useLiveTopic consumer.
// The bus carries signals only ({topic, rev, ts}) — consumers
// refetch their resource on an event; correctness never depends
// on delivery (reconnect = full resync, see useLiveTopic).

export type Topic = EventEnvelope["topic"];
export type Listener = (event: EventEnvelope) => void;

let source: EventSource | null = null;
let refCount = 0;
const listeners = new Map<string, Set<Listener>>();
const statusListeners = new Set<(online: boolean) => void>();
// Online until the first error: a fresh page that just opened
// the stream has not "reconnected" — only an offline→online
// transition after an error counts as a reconnect resync.
let online = true;

function ensureSource() {
  if (source) return;
  source = new EventSource("/api/events");
  source.onmessage = (ev) => {
    let msg: EventEnvelope;
    try {
      msg = JSON.parse(ev.data) as EventEnvelope;
    } catch {
      return;
    }
    if (!online) {
      online = true;
      statusListeners.forEach((fn) => fn(true));
    }
    listeners.get(msg.topic)?.forEach((fn) => fn(msg));
  };
  source.onerror = () => {
    if (online) {
      online = false;
      statusListeners.forEach((fn) => fn(false));
    }
    // EventSource retries automatically; onreconnect the page
    // resyncs via useLiveTopic's per-topic rev tracking.
  };
}

function maybeClose() {
  if (refCount > 0) return;
  source?.close();
  source = null;
  online = true; // next subscriber starts as a fresh connection
}

/** Subscribe to one topic; returns an unsubscribe function. */
export function subscribeEvents(topic: Topic, fn: Listener): () => void {
  ensureSource();
  refCount += 1;
  let set = listeners.get(topic);
  if (!set) {
    set = new Set();
    listeners.set(topic, set);
  }
  set.add(fn);
  return () => {
    set.delete(fn);
    if (set.size === 0) listeners.delete(topic);
    refCount -= 1;
    maybeClose();
  };
}

/** Subscribe to stream liveness (for the header indicator). */
export function subscribeStreamStatus(fn: (online: boolean) => void): () => void {
  statusListeners.add(fn);
  fn(online);
  return () => {
    statusListeners.delete(fn);
  };
}
