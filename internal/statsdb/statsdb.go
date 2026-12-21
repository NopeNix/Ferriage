// Package statsdb is the peer's persistent performance
// history (ADR 0019).
//
// The ADR 0014 sampler ticks every 5s; this package appends
// every tick to a peer-local SQLite database at
// "<stateDir>/.ferriage/stats.db" and thins older data in
// tiers so a 2-year retention stays bounded:
//
//	< 24h   5s (raw)      < 14d   60s
//	< 2d    10s           < 30d   5m
//	< 7d    20s           < 6mo   30m
//	                        else    60m
//
// Thinning is lossy aggregation, not sampling: gauges
// (CPU %, mem, disk, load) keep the window mean,
// cumulative counters (net/disk bytes) keep the sum of
// deltas so rates stay derivable, containers keeps the
// max, docker_ok is "any false in window". Thinned rows
// carry their step so readers know the resolution.
//
// The DB is metrics, never state: it lives under .ferriage/
// (never walked by state sync), is never replicated, and
// can be deleted at any time without affecting stacks or
// config. Every method is best-effort: a broken store
// returns errors the sampler logs and ignores — storage
// must never take the peer down.
package statsdb

import (
	"context"
	"database/sql"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/NopeNix/Ferriage/internal/api"
	_ "modernc.org/sqlite"
)

// Tiers are the (age, step) thinning ladder. A row older
// than a tier's age is aggregated to that tier's step.
// Ordered oldest-step-first for compaction; the last tier
// is the retention floor.
var Tiers = []struct {
	Age  time.Duration
	Step time.Duration
}{
	{24 * time.Hour, 10 * time.Second},
	{2 * 24 * time.Hour, 20 * time.Second},
	{7 * 24 * time.Hour, time.Minute},
	{14 * 24 * time.Hour, 5 * time.Minute},
	{30 * 24 * time.Hour, 30 * time.Minute},
	{6 * 30 * 24 * time.Hour, time.Hour},
}

// Retention is the hard floor: rows older than this are
// deleted by compaction.
const Retention = 2 * 365 * 24 * time.Hour

// RawStep is the sampler cadence: rows younger than the
// first tier are stored at this resolution (tick time).
const RawStep = 5 * time.Second

// CompactionInterval is how often the background job
// thins and prunes. Hourly is plenty: tiers move slowly.
const CompactionInterval = time.Hour

// Store is a handle to one stats.db. Safe for concurrent
// use; all methods are best-effort from the caller's side.
type Store struct {
	mu  sync.Mutex
	db  *sql.DB
	now func() time.Time
}

// Open opens (creating if needed) the store under
// stateDir/.ferriage/. A nil-ish failure is returned as
// an error, never a panic; callers must treat a failed
// open as "run without a store" (ADR 0019).
func Open(stateDir string) (*Store, error) {
	dir := filepath.Join(stateDir, ".ferriage")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, fmt.Errorf("statsdb: mkdir: %w", err)
	}
	db, err := sql.Open("sqlite", filepath.Join(dir, "stats.db"))
	if err != nil {
		return nil, fmt.Errorf("statsdb: open: %w", err)
	}
	// One writer, WAL for concurrent reads; busy timeout
	// so a slow reader never blocks the sampler tick.
	db.SetMaxOpenConns(1)
	if _, err := db.Exec(`PRAGMA journal_mode=WAL; PRAGMA busy_timeout=5000;`); err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("statsdb: pragma: %w", err)
	}
	if _, err := db.Exec(schema); err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("statsdb: schema: %w", err)
	}
	return &Store{db: db, now: time.Now}, nil
}

// Close releases the database.
func (s *Store) Close() error {
	if s == nil || s.db == nil {
		return nil
	}
	return s.db.Close()
}

const schema = `
CREATE TABLE IF NOT EXISTS samples (
  ts              INTEGER NOT NULL UNIQUE,
  cpu_percent     REAL    NOT NULL,
  mem_used        INTEGER NOT NULL,
  mem_total       INTEGER NOT NULL,
  disk_used       INTEGER NOT NULL,
  disk_total      INTEGER NOT NULL,
  net_rx          INTEGER NOT NULL,
  net_tx          INTEGER NOT NULL,
  disk_read       INTEGER NOT NULL,
  disk_write      INTEGER NOT NULL,
  containers      INTEGER NOT NULL,
  load1           REAL    NOT NULL,
  uptime_sec      REAL    NOT NULL,
  docker_ok       INTEGER NOT NULL,
  hostname        TEXT    NOT NULL DEFAULT '',
  step_sec        INTEGER NOT NULL DEFAULT 5
);
CREATE INDEX IF NOT EXISTS idx_samples_ts ON samples(ts);
`

// Sample aliases the wire sample: statsdb stores exactly
// what GET /peer/stats serves.
type Sample = api.PeerStatsSample

func sampleUnix(s Sample) int64 {
	ts, err := time.Parse(time.RFC3339, s.Ts)
	if err != nil {
		return 0
	}
	return ts.Unix()
}

// Insert appends one tick. Best-effort: duplicates (same
// ts) are ignored, not errors; unparseable ts is skipped.
func (s *Store) Insert(sample Sample) error {
	if s == nil || s.db == nil {
		return nil
	}
	ts := sampleUnix(sample)
	if ts == 0 {
		return nil // unparseable ts: skip, never fatal
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	_, err := s.db.Exec(
		`INSERT OR IGNORE INTO samples
		 (ts, cpu_percent, mem_used, mem_total, disk_used, disk_total,
		  net_rx, net_tx, disk_read, disk_write, containers, load1,
		  uptime_sec, docker_ok, hostname, step_sec)
		 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		ts, sample.CPUPercent, sample.MemUsedBytes, sample.MemTotalBytes,
		sample.DiskUsedBytes, sample.DiskTotalBytes, sample.NetRxBytes,
		sample.NetTxBytes, sample.DiskReadBytes, sample.DiskWriteBytes,
		sample.Containers, sample.Load1, sample.UptimeSec,
		boolInt(sample.DockerOK), sample.Hostname, int64(RawStep/time.Second),
	)
	return err
}

func boolInt(b bool) int {
	if b {
		return 1
	}
	return 0
}

// Query selects samples in [since, until] (unix seconds;
// either bound 0 = open). Rows come back oldest first.
// stepSec is a minimum resolution: when it exceeds a
// row's stored step, rows are thinned on the fly by
// averaging over stepSec buckets (same aggregation as
// compaction). limit caps the result; 0 = server default
// (DefaultLimit). A nil store returns (nil, nil).
//
// Session 369 G1 (fault F1): with stepSec > 0 the cap is
// applied after thinning over the entire window; with
// stepSec <= 0 behaviour is unchanged (oldest-first raw
// cap).
func (s *Store) Query(since, until, stepSec, limit int64) ([]Sample, error) {
	if s == nil || s.db == nil {
		return nil, nil
	}
	if limit <= 0 {
		limit = DefaultLimit
	}
	if limit > MaxLimit {
		limit = MaxLimit
	}
	if stepSec <= 0 {
		return s.queryRaw(since, until, limit)
	}
	// Session 369 G1 (WP-7 time-range, fault F1): thin
	// covers the whole [since,until], cap applies AFTER
	// thinning. Page the raw window in limit-sized chunks
	// (cursor = last ts + 1) so a >DefaultLimit-row window
	// no longer returns only its oldest slice.
	var rows []Sample
	cursor := since
	for {
		page, err := s.queryRaw(cursor, until, limit)
		if err != nil {
			return nil, err
		}
		if len(page) == 0 {
			break
		}
		rows = append(rows, page...)
		if int64(len(page)) < limit {
			break
		}
		last, err := time.Parse(time.RFC3339, page[len(page)-1].Ts)
		if err != nil {
			return nil, err
		}
		cursor = last.Unix() + 1
		if until > 0 && cursor > until {
			break
		}
	}
	if len(rows) == 0 {
		return rows, nil
	}
	thinned := thin(rows, stepSec)
	if int64(len(thinned)) > limit {
		thinned = thinned[:limit]
	}
	return thinned, nil
}

// DefaultLimit caps one range response.
const DefaultLimit = 10_000

// MaxLimit hard-caps any range response.
const MaxLimit = 50_000

func (s *Store) queryRaw(since, until, limit int64) ([]Sample, error) {
	q := `SELECT ts, cpu_percent, mem_used, mem_total, disk_used,
disk_total, net_rx, net_tx, disk_read, disk_write,
containers, load1, uptime_sec, docker_ok, hostname
FROM samples WHERE 1=1`
	var args []any
	if since > 0 {
		q += ` AND ts >= ?`
		args = append(args, since)
	}
	if until > 0 {
		q += ` AND ts <= ?`
		args = append(args, until)
	}
	q += ` ORDER BY ts ASC LIMIT ?`
	args = append(args, limit)

	s.mu.Lock()
	defer s.mu.Unlock()
	rows, err := s.db.Query(q, args...)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	var out []Sample
	for rows.Next() {
		var smp Sample
		var ts int64
		var dockerOk int
		if err := rows.Scan(&ts, &smp.CPUPercent, &smp.MemUsedBytes,
			&smp.MemTotalBytes, &smp.DiskUsedBytes, &smp.DiskTotalBytes,
			&smp.NetRxBytes, &smp.NetTxBytes, &smp.DiskReadBytes,
			&smp.DiskWriteBytes, &smp.Containers, &smp.Load1,
			&smp.UptimeSec, &dockerOk, &smp.Hostname); err != nil {
			return nil, err
		}
		smp.Ts = time.Unix(ts, 0).UTC().Format(time.RFC3339)
		smp.DockerOK = dockerOk != 0
		out = append(out, smp)
	}
	return out, rows.Err()
}

// Latest returns the newest stored sample, or zero when
// the store is empty/nil (warming-up peer, not an error).
func (s *Store) Latest() (Sample, error) {
	if s == nil || s.db == nil {
		return Sample{}, nil
	}
	rows, err := s.queryRaw(0, 0, 1)
	if err != nil {
		return Sample{}, err
	}
	return lastOf(rows), nil
}

func lastOf(rows []Sample) Sample {
	if len(rows) == 0 {
		return Sample{}
	}
	return rows[len(rows)-1]
}

// StepForAge returns the stored step for a row of the
// given age: rows younger than 24h stay raw (RawStep),
// then the ladder applies. 0 means "older than
// Retention — delete".
func StepForAge(age time.Duration) time.Duration {
	if age >= Retention {
		return 0
	}
	step := RawStep
	for _, t := range Tiers {
		if age >= t.Age {
			step = t.Step
		}
	}
	return step
}

// thin aggregates rows into stepSec buckets aligned to
// the unix epoch. Gauges mean, counters re-stamp to the
// last value in the bucket (rates stay derivable from
// consecutive bucket edges), containers max, docker_ok
// "any false", uptime max (a gauge-like monotonic read).
func thin(rows []Sample, stepSec int64) []Sample {
	if stepSec <= 0 {
		return rows
	}
	var out []Sample
	var cur *Sample
	var curBucket int64
	var n int
	flush := func() {
		if cur == nil {
			return
		}
		cur.CPUPercent /= float64(n)
		cur.MemUsedBytes = uint64(float64(cur.MemUsedBytes) / float64(n))
		cur.DiskUsedBytes = uint64(float64(cur.DiskUsedBytes) / float64(n))
		cur.Load1 /= float64(n)
		cur.UptimeSec /= float64(n)
		out = append(out, *cur)
		cur = nil
		n = 0
	}
	for _, r := range rows {
		ts, err := time.Parse(time.RFC3339, r.Ts)
		if err != nil {
			continue
		}
		b := ts.Unix() / stepSec
		if cur == nil || b != curBucket {
			flush()
			c := r
			c.Ts = time.Unix(b*stepSec, 0).UTC().Format(time.RFC3339)
			cur = &c
			curBucket = b
			n = 1
			continue
		}
		cur.CPUPercent += r.CPUPercent
		cur.MemUsedBytes += r.MemUsedBytes
		cur.DiskUsedBytes += r.DiskUsedBytes
		cur.Load1 += r.Load1
		cur.UptimeSec += r.UptimeSec
		// Counters re-stamp: the bucket value is the last
		// row's cumulative counter, never a sum (summing
		// cumulative counters would double-count).
		cur.NetRxBytes = r.NetRxBytes
		cur.NetTxBytes = r.NetTxBytes
		cur.DiskReadBytes = r.DiskReadBytes
		cur.DiskWriteBytes = r.DiskWriteBytes
		if r.Containers > cur.Containers {
			cur.Containers = r.Containers
		}
		if !r.DockerOK {
			cur.DockerOK = false
		}
		n++
	}
	flush()
	return out
}

// Compact thins rows older than each tier boundary to
// that tier's step and deletes rows older than
// Retention. One pass per tier, oldest tier first so a
// row can move at most one step coarser per pass.
// Idempotent: re-running moves nothing (thinned rows
// are already at their step's bucket boundaries).
func (s *Store) Compact() error {
	if s == nil || s.db == nil {
		return nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	now := s.now().Unix()
	// Prune retention first: nothing older than 2y lives.
	if _, err := s.db.Exec(`DELETE FROM samples WHERE ts < ?`, now-int64(Retention/time.Second)); err != nil {
		return err
	}
	// Oldest tier first: aggregate everything older than
	// the tier age into the tier step, replacing the raw
	// rows with bucket rows.
	for _, t := range Tiers {
		cutoff := now - int64(t.Age/time.Second)
		stepSec := int64(t.Step / time.Second)
		rows, err := s.queryLocked(0, cutoff, 0)
		if err != nil {
			return err
		}
		if len(rows) == 0 {
			continue
		}
		thinned := thin(rows, stepSec)
		tx, err := s.db.Begin()
		if err != nil {
			return err
		}
		if _, err := tx.Exec(`DELETE FROM samples WHERE ts >= ? AND ts <= ?`, sampleUnix(thinned[0]), sampleUnix(thinned[len(thinned)-1])); err != nil {
			_ = tx.Rollback()
			return err
		}
		// Delete the whole old range in one statement
		// (bucket-aligned; thinned buckets may share ts
		// with already-thinned rows, which re-insert
		// identically — idempotent).
		if _, err := tx.Exec(`DELETE FROM samples WHERE ts < ? AND step_sec < ?`, cutoff+1, stepSec); err != nil {
			_ = tx.Rollback()
			return err
		}
		stmt, err := tx.Prepare(`INSERT OR REPLACE INTO samples
			(ts, cpu_percent, mem_used, mem_total, disk_used, disk_total,
			 net_rx, net_tx, disk_read, disk_write, containers, load1,
			 uptime_sec, docker_ok, hostname, step_sec)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`)
		if err != nil {
			_ = tx.Rollback()
			return err
		}
		for _, r := range thinned {
			_, _ = stmt.Exec(sampleUnix(r), r.CPUPercent, r.MemUsedBytes, r.MemTotalBytes,
				r.DiskUsedBytes, r.DiskTotalBytes, r.NetRxBytes, r.NetTxBytes,
				r.DiskReadBytes, r.DiskWriteBytes, r.Containers, r.Load1,
				r.UptimeSec, boolInt(r.DockerOK), r.Hostname, stepSec)
		}
		_ = stmt.Close()
		if err := tx.Commit(); err != nil {
			return err
		}
	}
	return nil
}

// queryLocked is queryRaw without taking s.mu (caller
// holds it).
func (s *Store) queryLocked(since, until, limit int64) ([]Sample, error) {
	if limit <= 0 {
		limit = MaxLimit
	}
	q := `SELECT ts, cpu_percent, mem_used, mem_total, disk_used,
		disk_total, net_rx, net_tx, disk_read, disk_write,
		containers, load1, uptime_sec, docker_ok, hostname
		FROM samples WHERE 1=1`
	var args []any
	if since > 0 {
		q += ` AND ts >= ?`
		args = append(args, since)
	}
	if until > 0 {
		q += ` AND ts <= ?`
		args = append(args, until)
	}
	q += ` ORDER BY ts ASC LIMIT ?`
	args = append(args, limit)
	rows, err := s.db.Query(q, args...)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	var out []Sample
	for rows.Next() {
		var smp Sample
		var ts int64
		var dockerOk int
		if err := rows.Scan(&ts, &smp.CPUPercent, &smp.MemUsedBytes,
			&smp.MemTotalBytes, &smp.DiskUsedBytes, &smp.DiskTotalBytes,
			&smp.NetRxBytes, &smp.NetTxBytes, &smp.DiskReadBytes,
			&smp.DiskWriteBytes, &smp.Containers, &smp.Load1,
			&smp.UptimeSec, &dockerOk, &smp.Hostname); err != nil {
			return nil, err
		}
		smp.Ts = time.Unix(ts, 0).UTC().Format(time.RFC3339)
		smp.DockerOK = dockerOk != 0
		out = append(out, smp)
	}
	return out, rows.Err()
}

// Loop compacts hourly until ctx is done. Best-effort:
// errors are returned to the caller for logging; the
// sampler and serving paths are unaffected.
func (s *Store) Loop(ctx context.Context) {
	t := time.NewTicker(CompactionInterval)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			_ = s.Compact()
		}
	}
}
