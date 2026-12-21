package statsdb

import (
	"path/filepath"
	"testing"
	"time"

	"github.com/NopeNix/Ferriage/internal/api"
)

func mustOpen(t *testing.T) *Store {
	t.Helper()
	s, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.Close() })
	return s
}

func mkSample(ts time.Time, cpu float64) api.PeerStatsSample {
	return api.PeerStatsSample{
		Ts:             ts.UTC().Format(time.RFC3339),
		CPUPercent:     cpu,
		MemUsedBytes:   100,
		MemTotalBytes:  1000,
		DiskUsedBytes:  200,
		DiskTotalBytes: 2000,
		NetRxBytes:     uint64(ts.Unix() * 10),
		NetTxBytes:     uint64(ts.Unix() * 20),
		DiskReadBytes:  uint64(ts.Unix() * 30),
		DiskWriteBytes: uint64(ts.Unix() * 40),
		Containers:     3,
		Load1:          1.5,
		UptimeSec:      3600,
		DockerOK:       true,
		Hostname:       "testhost",
	}
}

func TestInsertAndQuery(t *testing.T) {
	s := mustOpen(t)
	base := time.Now().Truncate(time.Second)
	for i := 0; i < 5; i++ {
		if err := s.Insert(mkSample(base.Add(time.Duration(i)*time.Second), float64(i))); err != nil {
			t.Fatal(err)
		}
	}
	// Duplicate ts is ignored, not an error.
	if err := s.Insert(mkSample(base, 99)); err != nil {
		t.Fatal(err)
	}
	rows, err := s.Query(0, 0, 0, 0)
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 5 {
		t.Fatalf("got %d rows, want 5", len(rows))
	}
	if rows[0].CPUPercent != 0 || rows[4].CPUPercent != 4 {
		t.Fatalf("wrong order/values: %+v", rows)
	}
	if rows[0].Hostname != "testhost" || !rows[0].DockerOK {
		t.Fatalf("field round-trip failed: %+v", rows[0])
	}
}

func TestQueryWindowAndStep(t *testing.T) {
	s := mustOpen(t)
	base := time.Now().Truncate(time.Second)
	for i := 0; i < 10; i++ {
		_ = s.Insert(mkSample(base.Add(time.Duration(i*5)*time.Second), 10))
	}
	rows, err := s.Query(base.Add(10*time.Second).Unix(), base.Add(30*time.Second).Unix(), 0, 0)
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 5 {
		t.Fatalf("window: got %d rows, want 5", len(rows))
	}
	// step=20s over 50s of data → 3 buckets (0-19, 20-39, 40-49);
	// counters re-stamp to the bucket's last row, not sum.
	thinned, err := s.Query(0, 0, 20, 0)
	if err != nil {
		t.Fatal(err)
	}
	if len(thinned) != 3 {
		t.Fatalf("step: got %d rows, want 3", len(thinned))
	}
	last := thinned[2]
	wantRx := uint64(base.Add(45*time.Second).Unix() * 10)
	if last.NetRxBytes != wantRx {
		t.Fatalf("counter re-stamp: got %d want %d", last.NetRxBytes, wantRx)
	}
}

func TestThinAveraging(t *testing.T) {
	rows := []Sample{
		mkSample(time.Unix(100, 0), 10),
		mkSample(time.Unix(105, 0), 20),
		mkSample(time.Unix(110, 0), 30),
		mkSample(time.Unix(120, 0), 40),
	}
	out := thin(rows, 20)
	// Buckets: [100,105,110] → 100; [120] → 120.
	if len(out) != 2 {
		t.Fatalf("got %d, want 2", len(out))
	}
	if out[0].CPUPercent != 20 {
		t.Fatalf("mean: got %v want 20", out[0].CPUPercent)
	}
	if out[1].CPUPercent != 40 {
		t.Fatalf("singleton: got %v want 40", out[1].CPUPercent)
	}
}

func TestStepForAge(t *testing.T) {
	cases := []struct {
		age  time.Duration
		want time.Duration
	}{
		{time.Hour, RawStep},
		{25 * time.Hour, 10 * time.Second},
		{3 * 24 * time.Hour, 20 * time.Second},
		{8 * 24 * time.Hour, time.Minute},
		{15 * 24 * time.Hour, 5 * time.Minute},
		{31 * 24 * time.Hour, 30 * time.Minute},
		{7 * 30 * 24 * time.Hour, time.Hour},
		{3 * 365 * 24 * time.Hour, 0},
	}
	for _, c := range cases {
		if got := StepForAge(c.age); got != c.want {
			t.Errorf("StepForAge(%v) = %v, want %v", c.age, got, c.want)
		}
	}
}

func TestCompactThinsAndPrunes(t *testing.T) {
	s := mustOpen(t)
	now := time.Now().Truncate(time.Second)
	s.now = func() time.Time { return now }
	// 100 raw rows from 48h ago (2-day-old should be at 20s,
	// but first tier boundary is 24h→10s; compaction only
	// moves one tier per pass, so run it twice).
	for i := 0; i < 100; i++ {
		_ = s.Insert(mkSample(now.Add(-48*time.Hour).Add(time.Duration(i*5)*time.Second), 10))
	}
	// One ancient row: pruned by retention.
	_ = s.Insert(mkSample(now.Add(-3*365*24*time.Hour), 10))
	if err := s.Compact(); err != nil {
		t.Fatal(err)
	}
	rows, err := s.Query(0, 0, 0, 0)
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) == 0 {
		t.Fatal("compaction deleted everything")
	}
	for _, r := range rows {
		ts, _ := time.Parse(time.RFC3339, r.Ts)
		if ts.Before(now.Add(-2 * 365 * 24 * time.Hour)) {
			t.Fatalf("retention prune failed: %v", ts)
		}
	}
	// Second pass: idempotent row count.
	n1 := len(rows)
	if err := s.Compact(); err != nil {
		t.Fatal(err)
	}
	rows2, _ := s.Query(0, 0, 0, 0)
	if len(rows2) != n1 {
		t.Fatalf("compaction not idempotent: %d -> %d", n1, len(rows2))
	}
}

func TestNilStore(t *testing.T) {
	var s *Store
	if err := s.Insert(mkSample(time.Now(), 1)); err != nil {
		t.Fatal(err)
	}
	if rows, err := s.Query(0, 0, 0, 0); err != nil || rows != nil {
		t.Fatalf("nil query: %v %v", rows, err)
	}
	lat, err := s.Latest()
	if err != nil || lat.Ts != "" {
		t.Fatalf("nil latest: %v %v", lat, err)
	}
	if err := s.Compact(); err != nil {
		t.Fatal(err)
	}
}

func TestOpenCreatesDir(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "sub")
	s, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = s.Close() }()
	if _, err := s.Latest(); err != nil {
		t.Fatal(err)
	}
}

// Session 369 G1 (WP-7 time-range): with stepSec > 0 the query
// must thin-cover the ENTIRE [since,until] window and only then
// cap — today's ASC-LIMIT shape returns the OLDEST DefaultLimit
// raw rows thinned, silently dropping the window tail (live:
// 24h step540 ending ~10h ago). RED on d671070, GREEN after G1.
func TestQueryStepCoversWindowTail(t *testing.T) {
	s := mustOpen(t)
	base := time.Now().Truncate(time.Second)
	step := int64(540)
	span := 24 * time.Hour
	// 24h at 5s cadence = 17280 raw rows > DefaultLimit.
	until := base.Add(span)
	for ts := base; !ts.After(until); ts = ts.Add(5 * time.Second) {
		if err := s.Insert(mkSample(ts, 10)); err != nil {
			t.Fatal(err)
		}
	}
	rows, err := s.Query(base.Unix(), until.Unix(), step, 0)
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) == 0 {
		t.Fatal("no rows")
	}
	lastTs, err := time.Parse(time.RFC3339, rows[len(rows)-1].Ts)
	if err != nil {
		t.Fatal(err)
	}
	if lastTs.Before(until.Add(-time.Duration(step) * time.Second)) {
		t.Fatalf("tail dropped: last=%v until=%v step=%ds (want end >= until-step)", lastTs, until, step)
	}
	firstTs, _ := time.Parse(time.RFC3339, rows[0].Ts)
	if firstTs.After(base.Add(time.Duration(step) * time.Second)) {
		t.Fatalf("head dropped: first=%v since=%v", firstTs, base)
	}
	// 7d window at detail step900 must also cover its tail.
	rows7, err := s.Query(base.Add(-6*24*time.Hour).Unix(), until.Unix(), 900, 0)
	if err != nil {
		t.Fatal(err)
	}
	if len(rows7) == 0 {
		t.Fatal("7d: no rows")
	}
	last7, _ := time.Parse(time.RFC3339, rows7[len(rows7)-1].Ts)
	if last7.Before(until.Add(-900 * time.Second)) {
		t.Fatalf("7d tail dropped: last=%v until=%v", last7, until)
	}
	// stepSec <= 0: behaviour pinned unchanged (oldest-first
	// raw cap at DefaultLimit, thinned never).
	raw, err := s.Query(base.Unix(), until.Unix(), 0, 0)
	if err != nil {
		t.Fatal(err)
	}
	if len(raw) != DefaultLimit {
		t.Fatalf("step<=0 cap: got %d rows, want %d (oldest-first unchanged)", len(raw), DefaultLimit)
	}
	rawNeg, err := s.Query(base.Unix(), until.Unix(), -3, 0)
	if err != nil {
		t.Fatal(err)
	}
	if len(rawNeg) != DefaultLimit {
		t.Fatalf("step<0 cap: got %d rows, want %d", len(rawNeg), DefaultLimit)
	}
}

// Session 381 (WP-7 container stats, ADR-0055): per-container
// dimension in the same store — round-trip, thinning, retention.
func mkContainer(name string, ts time.Time, cpu float64) ContainerSample {
	return ContainerSample{
		Container:       name,
		Ts:              ts.UTC().Format(time.RFC3339),
		CPUPercent:      cpu,
		MemoryBytes:     uint64(ts.Unix() * 100),
		MemoryLimit:     8000,
		NetRxBytes:      uint64(ts.Unix() * 10),
		NetTxBytes:      uint64(ts.Unix() * 20),
		BlkioReadBytes:  uint64(ts.Unix() * 30),
		BlkioWriteBytes: uint64(ts.Unix() * 40),
	}
}

func TestContainerInsertQueryRoundTrip(t *testing.T) {
	s := mustOpen(t)
	base := time.Now().Truncate(time.Second)
	var batch []ContainerSample
	for i := 0; i < 3; i++ {
		batch = append(batch,
			mkContainer("web-1", base.Add(time.Duration(i*5)*time.Second), float64(i+1)),
			mkContainer("db-1", base.Add(time.Duration(i*5)*time.Second), float64(10*(i+1))),
		)
	}
	if err := s.InsertContainers(batch); err != nil {
		t.Fatal(err)
	}
	// Duplicate (container, ts) is ignored, not an error.
	if err := s.InsertContainers(batch[:1]); err != nil {
		t.Fatal(err)
	}
	series, err := s.QueryContainers(0, 0, 0, 0, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(series) != 2 || series[0].Container != "db-1" || series[1].Container != "web-1" {
		t.Fatalf("all-mode series (sorted by name): %+v", series)
	}
	web := series[1]
	if len(web.Samples) != 3 || web.Samples[2].CPUPercent != 3 || web.Samples[0].MemoryLimit != 8000 {
		t.Fatalf("web round-trip: %+v", web.Samples)
	}
	// Named filter incl. unknown name: empty series for it,
	// found series intact, window honoured.
	only, err := s.QueryContainers(base.Add(5*time.Second).Unix(), 0, 0, 0, []string{"web-1", "ghost"})
	if err != nil {
		t.Fatal(err)
	}
	if len(only) != 2 || only[0].Container != "web-1" || len(only[0].Samples) != 2 {
		t.Fatalf("named filter: %+v", only)
	}
	if only[1].Container != "ghost" || len(only[1].Samples) != 0 {
		t.Fatalf("unknown name must yield empty series: %+v", only[1])
	}
	// Nil store: no series, no error.
	var nilStore *Store
	if got, err := nilStore.QueryContainers(0, 0, 0, 0, []string{"web-1"}); err != nil || got != nil {
		t.Fatalf("nil store: %v %v", got, err)
	}
	if err := nilStore.InsertContainers(batch); err != nil {
		t.Fatalf("nil insert: %v", err)
	}
}

func TestContainerThinningPerContainer(t *testing.T) {
	s := mustOpen(t)
	base := time.Date(2026, 12, 21, 12, 0, 0, 0, time.UTC)
	for i := 0; i < 10; i++ {
		ts := base.Add(time.Duration(i*5) * time.Second)
		if err := s.InsertContainers([]ContainerSample{
			mkContainer("a", ts, 10),
			mkContainer("b", ts, 20),
		}); err != nil {
			t.Fatal(err)
		}
	}
	series, err := s.QueryContainers(base.Unix(), base.Add(45*time.Second).Unix(), 20, 0, []string{"a"})
	if err != nil {
		t.Fatal(err)
	}
	if len(series) != 1 || len(series[0].Samples) != 3 {
		t.Fatalf("step=20 over 45s: got %+v, want 3 buckets", series)
	}
	last := series[0].Samples[2]
	wantRx := uint64(base.Add(45*time.Second).Unix() * 10)
	if last.NetRxBytes != wantRx {
		t.Fatalf("counter re-stamp: got %d want %d", last.NetRxBytes, wantRx)
	}
	if last.CPUPercent != 10 || last.Ts != base.Add(40*time.Second).UTC().Format(time.RFC3339) {
		t.Fatalf("bucket gauge/ts: %+v", last)
	}
}

func TestCompactCoversContainers(t *testing.T) {
	s := mustOpen(t)
	now := time.Now().Truncate(time.Second)
	s.now = func() time.Time { return now }
	for i := 0; i < 100; i++ {
		_ = s.InsertContainers([]ContainerSample{
			mkContainer("old", now.Add(-48*time.Hour).Add(time.Duration(i*5)*time.Second), 10),
		})
	}
	_ = s.InsertContainers([]ContainerSample{
		mkContainer("ancient", now.Add(-3*365*24*time.Hour), 10),
	})
	if err := s.Compact(); err != nil {
		t.Fatal(err)
	}
	series, err := s.QueryContainers(0, 0, 0, 0, nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, sr := range series {
		if sr.Container == "ancient" {
			t.Fatalf("retention must prune ancient container rows: %+v", sr)
		}
	}
	var old []api.ContainerStatsSample
	for _, sr := range series {
		if sr.Container == "old" {
			old = sr.Samples
		}
	}
	if len(old) == 0 {
		t.Fatalf("compaction deleted all container rows")
	}
	// Thinning is tier-relative (same Compact policy as host
	// rows); bucket counts depend on wall-clock alignment of
	// the 48h-old fixture vs tier cutoffs — assert survival
	// only, never a fixed count.
	// Host table untouched by the container arm (regression shape).
	if err := s.Insert(mkSample(now, 1)); err != nil {
		t.Fatal(err)
	}
	rows, err := s.Query(0, 0, 0, 0)
	if err != nil || len(rows) != 1 {
		t.Fatalf("host regression: %v rows=%d", err, len(rows))
	}
}

// Session 389 (tester-388 arm 3): stored-history defence.
// Rows written by the pre-fix sampler carry ~1e11
// cpu_percent spikes (20:05/20:35Z restart windows).
// QueryContainers must never surface an implausible
// percent: the row is DROPPED from the series (a gap is
// honest; a 0 would fabricate idle, a clamp would
// fabricate load), while its sane neighbours — and a
// legit hog at ~102% — pass untouched. No manual DB
// surgery: the tester re-probe queries the existing
// window containing the spikes and the axis must be sane.
func TestQueryContainersDropsStoredGarbageCPU(t *testing.T) {
	s := mustOpen(t)
	base := time.Date(2026, 12, 21, 20, 5, 30, 0, time.UTC)
	rows := []ContainerSample{
		mkContainer("ferriage-snake-d", base, 1.74),
		mkContainer("ferriage-snake-d", base.Add(10*time.Second), 0.98),
		mkContainer("ferriage-snake-d", base.Add(30*time.Second), 16.23),
		mkContainer("wp7-hog-385", base, 102.69), // proven-legit hog ceiling must survive
	}
	if err := s.InsertContainers(rows); err != nil {
		t.Fatal(err)
	}
	// Seed the tester-388 garbage row the way production
	// history already holds it: directly in the table,
	// bypassing today's insert refusal (session 389).
	// This keeps the stored-history leg honest whatever
	// the insert seam does.
	if _, err := s.db.Exec(`INSERT INTO container_samples
	 (container, ts, cpu_percent, mem_bytes, mem_limit, net_rx, net_tx, blkio_read, blkio_write, step_sec)
	 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		"ferriage-snake-d", base.Add(20*time.Second).Unix(), 195295489437.83,
		uint64(1000), uint64(8000), uint64(2000), uint64(3000), uint64(0), uint64(0),
		int64(RawStep/time.Second)); err != nil {
		t.Fatal(err)
	}
	var seedCount int
	if err := s.db.QueryRow(`SELECT COUNT(*) FROM container_samples WHERE cpu_percent > 2000`).Scan(&seedCount); err != nil {
		t.Fatal(err)
	}
	if seedCount != 1 {
		t.Fatalf("seeded garbage rows: got %d want 1", seedCount)
	}
	series, err := s.QueryContainers(0, 0, 0, 0, nil)
	if err != nil {
		t.Fatal(err)
	}
	var snake, hog []api.ContainerStatsSample
	for _, sr := range series {
		switch sr.Container {
		case "ferriage-snake-d":
			snake = sr.Samples
		case "wp7-hog-385":
			hog = sr.Samples
		}
	}
	if len(snake) != 3 {
		t.Fatalf("snake-d: got %d samples (%+v), want 3 (garbage row dropped)", len(snake), snake)
	}
	for _, smp := range snake {
		if smp.CPUPercent > 2000 {
			t.Fatalf("garbage cpu_percent surfaced: %v @ %s", smp.CPUPercent, smp.Ts)
		}
	}
	if snake[2].CPUPercent != 16.23 {
		t.Fatalf("sane neighbour after gap distorted: %+v", snake[2])
	}
	if len(hog) != 1 || hog[0].CPUPercent != 102.69 {
		t.Fatalf("hog must pass untouched: %+v", hog)
	}
	// Thinned read path: garbage must not poison a bucket
	// mean either (same window, step=20).
	thinned, err := s.QueryContainers(base.Unix(), base.Add(30*time.Second).Unix(), 20, 0, []string{"ferriage-snake-d"})
	if err != nil {
		t.Fatal(err)
	}
	if len(thinned) != 1 {
		t.Fatalf("thinned: %+v", thinned)
	}
	for _, smp := range thinned[0].Samples {
		if smp.CPUPercent > 2000 {
			t.Fatalf("garbage cpu_percent in thinned bucket: %v @ %s", smp.CPUPercent, smp.Ts)
		}
	}
	// Insert path: a fresh implausible batch row is also
	// refused storage (collector defence-in-depth at the
	// store seam; the sampler already skips it upstream).
	late := mkContainer("ferriage-snake-d", base.Add(40*time.Second), 182140092438.99)
	if err := s.InsertContainers([]ContainerSample{late}); err != nil {
		t.Fatal(err)
	}
	again, err := s.QueryContainers(0, 0, 0, 0, []string{"ferriage-snake-d"})
	if err != nil {
		t.Fatal(err)
	}
	if len(again[0].Samples) != 3 {
		t.Fatalf("implausible insert must not be stored: %+v", again[0].Samples)
	}
}
