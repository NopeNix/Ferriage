#!/usr/bin/env python3
"""Read-only mesh flap probe (WP-7 C1, spec 3.8/5.0).

Polls GET /peer/mesh?depth=0 and GET /peer/mesh at a stated
interval, prints a timestamped per-peer series
(reachable/error_kind/probe_ms/last_seen) and transition
counts, optionally writes JSONL.

Stdlib only. Never mutates; GET only.

Usage:
  mesh-flap-probe.py [--base URL] [--depth0 N] [--full N]
                     [--interval SECONDS] [--full-interval SECONDS]
                     [--out FILE.jsonl] [--timeout SECONDS]

Defaults match spec 5.0.2: 30 depth=0 polls + 10 full polls,
spanning >=5 minutes (interval 10s depth0 interleaved with
full every ~30s => ~310s+ span; caller can state otherwise).
"""
import argparse
import json
import sys
import time
import urllib.error
import urllib.request
from collections import defaultdict


def fetch(url, timeout):
    req = urllib.request.Request(url, method="GET")
    with urllib.request.urlopen(req, timeout=timeout) as r:
        return json.loads(r.read().decode("utf-8", "replace"))


def short_id(p):
    for k in ("peer_id", "url"):
        v = p.get(k) or ""
        if v:
            # url may be bare id or http://... — take tail token
            if "/" in v:
                v = v.rstrip("/").rsplit("/", 1)[-1]
            return v[:12]
    return "<no-id>"


def poll(base, depth, timeout, out_fh, series, prev):
    """One poll. Returns (n, reachable_count) or (0,0) on error."""
    url = base.rstrip("/") + "/peer/mesh" + ("?depth=0" if depth == 0 else "")
    ts = time.strftime("%Y-%m-%dT%H:%M:%SZ", time.gmtime())
    t0 = time.time()
    try:
        d = fetch(url, timeout)
    except Exception as e:  # noqa: BLE001 - probe must record, not die
        line = {"ts": ts, "depth": depth, "url": url, "fetch_error": str(e)}
        print(json.dumps(line), flush=True)
        if out_fh:
            out_fh.write(json.dumps(line) + "\n"); out_fh.flush()
        return 0, 0
    wall_ms = int((time.time() - t0) * 1000)
    peers = d.get("peers") or []
    reach = 0
    for p in peers:
        key = (depth, p.get("peer_id") or p.get("url") or short_id(p))
        sid = short_id(p)
        rec = {
            "ts": ts, "depth": depth, "peer": sid,
            "url": p.get("url", ""), "peer_id": p.get("peer_id", ""),
            "name": p.get("name", ""),
            "reachable": bool(p.get("reachable")),
            "error_kind": p.get("error_kind", "") or "",
            "error": (p.get("error") or "")[:160],
            "probe_ms": p.get("probe_ms"),
            "last_seen": p.get("last_seen", ""),
            "wall_ms": wall_ms,
        }
        if rec["reachable"]:
            reach += 1
        series[key].append(rec)
        # transition counting per (depth,url/peer_id) identity
        ident = p.get("url") or p.get("peer_id") or sid
        k2 = (depth, ident)
        if k2 in prev and prev[k2] != rec["reachable"]:
            rec["transition"] = f"{'T' if prev[k2] else 'F'}->{ 'T' if rec['reachable'] else 'F'}"
        prev[k2] = rec["reachable"]
        print(f"{ts} depth={depth} peer={sid} reachable={rec['reachable']} "
              f"error_kind={rec['error_kind']!r} probe_ms={rec['probe_ms']} "
              f"last_seen={rec['last_seen']} error={rec['error']!r}", flush=True)
        if out_fh:
            out_fh.write(json.dumps(rec) + "\n"); out_fh.flush()
    print(f"{ts} depth={depth} summary n={len(peers)} reachable={reach}/{len(peers)} wall_ms={wall_ms}", flush=True)
    return len(peers), reach


def summarize(series, prev_depth_spans):
    print("=== SUMMARY ===")
    total_trans = 0
    for (depth, ident), recs in sorted(series.items()):
        trans = 0
        rt = 0
        for a, b in zip(recs, recs[1:]):
            if a["reachable"] != b["reachable"]:
                trans += 1
        total_trans += trans
        probes = [r["probe_ms"] for r in recs if isinstance(r["probe_ms"], (int, float))]
        kinds = sorted({r["error_kind"] for r in recs if r["error_kind"]})
        reach_n = sum(1 for r in recs if r["reachable"])
        print(f"depth={depth} peer={ident[:40]} polls={len(recs)} reachable={reach_n} "
              f"transitions={trans} probe_ms_min={min(probes) if probes else '-'} "
              f"probe_ms_max={max(probes) if probes else '-'} error_kinds={kinds}")
    print(f"TOTAL_TRANSITIONS={total_trans}")
    return total_trans


def main():
    ap = argparse.ArgumentParser(description="Read-only mesh flap probe (WP-7 C1)")
    ap.add_argument("--base", default="http://127.0.0.1:18080")
    ap.add_argument("--depth0", type=int, default=30, help="depth=0 polls (default 30)")
    ap.add_argument("--full", type=int, default=10, help="full polls (default 10)")
    ap.add_argument("--interval", type=float, default=10.0, help="seconds between depth0 polls (default 10)")
    ap.add_argument("--full-every", type=int, default=3, help="take a full poll every N depth0 polls (default 3)")
    ap.add_argument("--out", default="", help="optional JSONL output path")
    ap.add_argument("--timeout", type=float, default=30.0)
    args = ap.parse_args()

    out_fh = open(args.out, "w", encoding="utf-8") if args.out else None
    series = defaultdict(list)
    prev = {}
    start = time.time()
    print(f"START base={args.base} depth0={args.depth0} full={args.full} interval={args.interval}s ts={time.strftime('%Y-%m-%dT%H:%M:%SZ', time.gmtime())}", flush=True)
    full_done = 0
    try:
        for i in range(args.depth0):
            poll(args.base, 0, args.timeout, out_fh, series, prev)
            if args.full and full_done < args.full and args.full_every > 0 and (i % args.full_every == args.full_every - 1):
                poll(args.base, 1, args.timeout, out_fh, series, prev)
                full_done += 1
            if i + 1 < args.depth0:
                time.sleep(args.interval)
        while full_done < args.full:
            poll(args.base, 1, args.timeout, out_fh, series, prev)
            full_done += 1
            if full_done < args.full:
                time.sleep(args.interval)
    finally:
        if out_fh:
            out_fh.close()
    span = time.time() - start
    print(f"SPAN_SECONDS={span:.1f} ({span/60:.1f} min)")
    summarize(series, None)
    return 0


if __name__ == "__main__":
    sys.exit(main())
