package peerstats

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/NopeNix/Ferriage/internal/api"
	"github.com/NopeNix/Ferriage/internal/statsdb"
	"github.com/docker/docker/api/types/container"
	"github.com/docker/docker/api/types/system"
)

type fakeDocker struct {
	info system.Info
	err  error
}

func (f *fakeDocker) Info(context.Context) (system.Info, error) {
	return f.info, f.err
}

func (f *fakeDocker) ContainerList(context.Context, container.ListOptions) ([]container.Summary, error) {
	if f.err != nil {
		return nil, f.err
	}
	return nil, nil
}

func (f *fakeDocker) ContainerStatsOneShot(context.Context, string) (container.StatsResponseReader, error) {
	return container.StatsResponseReader{}, errors.New("fakeDocker: no per-container stats")
}

func writeFixture(t *testing.T, name, body string) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), name)
	if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	return p
}

// pointAtFixtures redirects the /proc reads at t's temp
// dir and restores them on cleanup.
func pointAtFixtures(t *testing.T, files map[string]string) {
	t.Helper()
	orig := Host
	t.Cleanup(func() { Host = orig })
	for field, body := range files {
		p := writeFixture(t, field, body)
		switch field {
		case "stat":
			Host.Stat = p
		case "meminfo":
			Host.MemInfo = p
		case "loadavg":
			Host.LoadAvg = p
		case "uptime":
			Host.Uptime = p
		case "netdev":
			Host.NetDev = p
		case "diskstats":
			Host.DiskStat = p
		}
	}
}

func TestCPUPercent(t *testing.T) {
	// busy delta 50 over total delta 100 = 50%
	if got := cpuPercent(cpuTimes{idle: 100, total: 200}, cpuTimes{idle: 150, total: 300}); got != 50 {
		t.Fatalf("got %v", got)
	}
	if got := cpuPercent(cpuTimes{}, cpuTimes{}); got != 0 {
		t.Fatalf("zero: got %v", got)
	}
	if got := cpuPercent(cpuTimes{idle: 50, total: 100}, cpuTimes{idle: 40, total: 90}); got != 0 {
		t.Fatalf("counter reset: got %v", got)
	}
}

func TestReadCPUAndMem(t *testing.T) {
	pointAtFixtures(t, map[string]string{
		"stat":    "cpu  100 0 50 150 50 0 0 0 0 0\ncpu0 100 0 50 150 50 0 0 0 0 0\n",
		"meminfo": "MemTotal:       16384000 kB\nMemFree:         1024000 kB\nMemAvailable:    12288000 kB\n",
	})
	c := readCPU(Host.Stat)
	if c.total != 350 || c.idle != 200 {
		t.Fatalf("cpu: %+v", c)
	}
	used, total := readMem(Host.MemInfo)
	if total != 16384000*1024 || used != (16384000-12288000)*1024 {
		t.Fatalf("mem: used=%d total=%d", used, total)
	}
}

func TestReadNetDiskIO(t *testing.T) {
	pointAtFixtures(t, map[string]string{
		"netdev":    "Inter-|   Receive                                                |  Transmit\n face |bytes    packets errs drop fifo frame compressed multicast|bytes    packets errs drop fifo colls carrier compressed\n    lo: 1000 1 0 0 0 0 0 0 1000 1 0 0 0 0 0 0\n  eth0: 2048 4 0 0 0 0 0 0 1024 2 0 0 0 0 0 0\n",
		"diskstats": "   8       0 sda 100 0 2048 0 50 0 4096 0 0 0 0 0 0 0 0 0 0\n   7       0 loop0 10 0 100 0 5 0 100 0 0 0 0 0 0 0 0 0 0 0 0\n",
	})
	rx, tx := readNet(Host.NetDev)
	if rx != 2048 || tx != 1024 {
		t.Fatalf("net (lo skipped): rx=%d tx=%d", rx, tx)
	}
	r, w := readDiskIO(Host.DiskStat)
	if r != 2048*512 || w != 4096*512 {
		t.Fatalf("disk io (loop skipped): r=%d w=%d", r, w)
	}
}

func TestSamplerTickAndSnapshot(t *testing.T) {
	pointAtFixtures(t, map[string]string{
		"stat":      "cpu  100 0 50 150 50 0 0 0 0 0\n",
		"meminfo":   "MemTotal:        8192000 kB\nMemAvailable:    4096000 kB\n",
		"loadavg":   "0.42 0.30 0.20 1/100 1234\n",
		"uptime":    "12345.67 8901.23\n",
		"netdev":    "  eth0: 100 1 0 0 0 0 0 0 200 1 0 0 0 0 0 0\n",
		"diskstats": "   8       0 sda 1 0 10 0 1 0 20 0 0 0 0 0 0 0 0 0 0 0\n",
		// sectors-read=10 (f[5]), sectors-written=20 (f[9])
	})
	s := New(nil)
	s.newDock = func() (dockerClient, error) {
		return &fakeDocker{info: system.Info{Containers: 7}}, nil
	}
	s.now = func() time.Time { return time.Date(2026, 11, 22, 15, 0, 0, 0, time.UTC) }
	ctx := context.Background()
	s.tick(ctx)
	s.tick(ctx)
	snap := s.Snapshot()
	if len(snap.History) != 2 {
		t.Fatalf("history len: %d", len(snap.History))
	}
	if snap.Latest.Ts != "2026-11-22T15:00:00Z" {
		t.Fatalf("ts: %q", snap.Latest.Ts)
	}
	if snap.Latest.Containers != 7 || !snap.Latest.DockerOK {
		t.Fatalf("docker: %+v", snap.Latest)
	}
	if snap.Latest.MemUsedBytes != (8192000-4096000)*1024 {
		t.Fatalf("mem: %d", snap.Latest.MemUsedBytes)
	}
	if snap.Latest.Load1 != 0.42 || snap.Latest.UptimeSec != 12345.67 {
		t.Fatalf("load/uptime: %+v", snap.Latest)
	}
	if snap.Latest.NetRxBytes != 100 || snap.Latest.NetTxBytes != 200 {
		t.Fatalf("net: %+v", snap.Latest)
	}
	if snap.Latest.DiskReadBytes != 10*512 || snap.Latest.DiskWriteBytes != 20*512 {
		t.Fatalf("disk io: %+v", snap.Latest)
	}
	// First sample carries no delta; second repeats the same
	// counters, so its CPU% must be 0, not a negative clamp.
	if snap.History[0].CPUPercent != 0 {
		t.Fatalf("first tick cpu: %v", snap.History[0].CPUPercent)
	}
}

func TestTickNoDaemonIsZeroNotError(t *testing.T) {
	s := New(nil)
	s.newDock = func() (dockerClient, error) {
		return &fakeDocker{err: context.DeadlineExceeded}, nil
	}
	s.tick(context.Background())
	snap := s.Snapshot()
	if len(snap.History) != 1 {
		t.Fatalf("history: %+v", snap)
	}
	if snap.Latest.Containers != 0 || snap.Latest.DockerOK {
		t.Fatalf("docker absent: %+v", snap.Latest)
	}
}

func TestHandlerServesSnapshot(t *testing.T) {
	s := New(nil)
	s.push(api.PeerStatsSample{Ts: "2026-11-22T15:00:00Z", CPUPercent: 12.5, Containers: 3, DockerOK: true})
	mux := http.NewServeMux()
	RegisterWith(mux, s)
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest("GET", "/peer/stats", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("code: %d", rec.Code)
	}
	var body api.PeerStatsResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	if len(body.History) != 1 || body.Latest.CPUPercent != 12.5 || body.Latest.Containers != 3 {
		t.Fatalf("body: %+v", body)
	}
}

func TestHandlerRangeQuery(t *testing.T) {
	s := New(nil)
	base := time.Now().Truncate(time.Second)
	for i := 0; i < 10; i++ {
		s.push(api.PeerStatsSample{
			Ts:         base.Add(time.Duration(i*5) * time.Second).UTC().Format(time.RFC3339),
			CPUPercent: float64(i * 10),
		})
	}
	mux := http.NewServeMux()
	RegisterWith(mux, s)
	mux.HandleFunc("POST /peer/stats/range", (&Handler{Sampler: s}).ServeRangePost)

	// No store: range degrades to the ring, filtered.
	url := "/peer/stats?since=" + base.Add(10*time.Second).UTC().Format(time.RFC3339) +
		"&until=" + base.Add(30*time.Second).UTC().Format(time.RFC3339)
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest("GET", url, nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("code: %d", rec.Code)
	}
	var body api.PeerStatsResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	if len(body.History) != 5 {
		t.Fatalf("range: got %d samples, want 5 (10s..30s in 5s steps)", len(body.History))
	}
	if body.Latest.CPUPercent != 60 {
		t.Fatalf("latest must be the newest in-window sample: %v", body.Latest.CPUPercent)
	}

	// Unknown/garbage params degrade, never 500.
	for _, bad := range []string{
		"/peer/stats?since=garbage&until=garbage&step=garbage",
		"/peer/stats?step=0",
		"/peer/stats?step=-5",
	} {
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, httptest.NewRequest("GET", bad, nil))
		if rec.Code != http.StatusOK {
			t.Fatalf("%s: code %d, want 200", bad, rec.Code)
		}
	}

	// POST form (ADR 0033): the filter rides in the body.
	rec = httptest.NewRecorder()
	payload, _ := json.Marshal(api.PeerStatsRangeRequest{
		Since: base.Add(10 * time.Second).UTC().Format(time.RFC3339),
		Until: base.Add(30 * time.Second).UTC().Format(time.RFC3339),
	})
	mux.ServeHTTP(rec, httptest.NewRequest("POST", "/peer/stats/range", bytes.NewReader(payload)))
	if rec.Code != http.StatusOK {
		t.Fatalf("POST code: %d", rec.Code)
	}
	body = api.PeerStatsResponse{}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	if len(body.History) != 5 {
		t.Fatalf("POST range: got %d samples, want 5", len(body.History))
	}

	// POST with a malformed body is 400, never 500.
	rec = httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest("POST", "/peer/stats/range", strings.NewReader(`not json`)))
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("POST bad json: code %d, want 400", rec.Code)
	}
}

// Session 384 retry (tester-383 hog arm): REAL daemon one-shot
// shape. ContainerStatsOneShot (one-shot=1) returns a frame
// whose precpu_stats carries cpu_usage totals but NO
// system_cpu_usage (omitted) and NO online_cpus — probed live
// 2026-12-21 (/tmp/p1.json: precpu_sys=None, cpu=3087031000,
// system=38109542520000000, online=18; idle sleep container:
// precpu cpu=0). The old cpuPercent() guard
// (PreCPUStats.SystemUsage==0) therefore zeroed EVERY
// container. The tick must instead delta consecutive
// one-shot cumulative totals (like the host /proc path).
type fake384Docker struct {
	frames [][]byte // one raw frame per tick call, in order
	calls  int
}

func (f *fake384Docker) Info(context.Context) (system.Info, error) {
	return system.Info{Containers: 1, Name: "testhost"}, nil
}
func (f *fake384Docker) ContainerList(context.Context, container.ListOptions) ([]container.Summary, error) {
	return []container.Summary{{ID: "hog1", Names: []string{"/wp7-hog-383"}}}, nil
}
func (f *fake384Docker) ContainerStatsOneShot(context.Context, string) (container.StatsResponseReader, error) {
	i := f.calls
	if i >= len(f.frames) {
		i = len(f.frames) - 1
	}
	f.calls++
	return container.StatsResponseReader{Body: io.NopCloser(bytes.NewReader(f.frames[i]))}, nil
}

// daemonOneShotFrame builds one raw one-shot frame exactly as
// the daemon sends it (precpu without system_cpu_usage).
func daemonOneShotFrame(cpuTotal, sysTotal uint64, online uint32) []byte {
	return []byte(`{"id":"hog1","name":"/wp7-hog-383",` +
		`"precpu_stats":{"cpu_usage":{"total_usage":40151495000,"usage_in_kernelmode":0,"usage_in_usermode":0},"throttling_data":{"periods":0,"throttled_periods":0,"throttled_time":0}},` +
		`"cpu_stats":{"cpu_usage":{"total_usage":` + jsonNum(cpuTotal) + `,"usage_in_kernelmode":0,"usage_in_usermode":0},"system_cpu_usage":` + jsonNum(sysTotal) + `,"online_cpus":` + jsonNum(uint64(online)) + `,"throttling_data":{"periods":0,"throttled_periods":0,"throttled_time":0}},` +
		`"memory_stats":{"usage":5070848,"limit":33574162432},` +
		`"networks":{"eth0":{"rx_bytes":726,"tx_bytes":126}},` +
		`"blkio_stats":{"io_service_bytes_recursive":[{"major":8,"minor":0,"op":"Read","value":1000}]}}`)
}

func jsonNum(n uint64) string {
	b, _ := json.Marshal(n)
	return string(b)
}

func TestTickContainerCPUFromOneShotFrames(t *testing.T) {
	pointAtFixtures(t, map[string]string{
		"stat":    "cpu  100 0 50 150 50 0 0 0 0 0\n",
		"meminfo": "MemTotal:        8192000 kB\nMemAvailable:    4096000 kB\n",
	})
	// Tick1 frames (tester probe values scaled): cpu delta
	// 1049747000ns over system delta 18340000000ns on 18 cpus
	// ~= 103.03%. Tick2: same delta again.
	fake := &fake384Docker{frames: [][]byte{
		daemonOneShotFrame(41201242000, 38098291320000000, 18),
		daemonOneShotFrame(42250992000, 38098309660000000, 18),
	}}
	s := New(nil)
	store := &fake381Store{}
	s.Store = store
	s.newDock = func() (dockerClient, error) { return fake, nil }
	base := time.Date(2026, 12, 21, 12, 0, 0, 0, time.UTC)
	s.now = func() time.Time { return base }
	s.tick(context.Background())
	s.now = func() time.Time { return base.Add(5 * time.Second) }
	s.tick(context.Background())
	if len(store.batches) != 2 || len(store.batches[0]) != 1 || len(store.batches[1]) != 1 {
		t.Fatalf("batches: %+v", store.batches)
	}
	first := store.batches[0][0]
	second := store.batches[1][0]
	t.Logf("tick1 cpu=%v tick2 cpu=%v", first.CPUPercent, second.CPUPercent)
	if first.CPUPercent != 0 {
		t.Fatalf("first tick cpu_percent=%v, want 0 (no previous tick to delta against — honest, like the host path)", first.CPUPercent)
	}
	// Expected: (1049747000/18340000000)*18*100 = 103.0286...
	want := (1049747000.0 / 18340000000.0) * 18 * 100
	if d := second.CPUPercent - want; d < -0.01 || d > 0.01 {
		t.Fatalf("second tick cpu=%v want ~%v", second.CPUPercent, want)
	}
	if first.MemoryBytes != 5070848 || first.MemoryLimit != 33574162432 {
		t.Fatalf("mem mapping: %+v", first)
	}
}

// Session 389 (tester-388 arm 3, PM-adjudicated): container
// CPU-axis garbage ~1e11. Mechanism (proven from code +
// stored frame shape): collectContainers deltas the
// cumulative cpu total in UINT64 — float64(snap.CPUTotalUsage-
// prev.cpuTotal). A container restart resets its total_usage
// to ~0 while the HOST system_cpu_usage keeps rising, so
// the subtraction wraps to ~2^64 and the percent explodes
// to ~1e11, isolated to the restart tick. The 20:34:10Z
// cluster (4 containers at 9.47-9.48e10 at one tick) is the
// same wrap over a 20s gap; the ~2x spread (9.5e10 vs
// 1.9e11) tracks the gap. Fix: a non-positive cpu delta
// (restart/stale boundary) or a physically impossible
// percent skips the sample entirely — prev is still
// re-based, so the NEXT tick deltas from the restarted
// counter and recovers. A hog at ~102% (the proven-legit
// ceiling, wp7-hog-385) must pass unaffected.
func TestTickContainerCPURestartBoundarySkipsGarbage(t *testing.T) {
	pointAtFixtures(t, map[string]string{
		"stat":    "cpu  100 0 50 150 50 0 0 0 0 0\n",
		"meminfo": "MemTotal:        8192000 kB\nMemAvailable:    4096000 kB\n",
	})
	// Daemon-shaped one-shot frames (384 helper): normal
	// tick, host-poll gap restart of the CONTAINER (cpu
	// total resets, system usage keeps rising 20s worth),
	// recovery tick, hog ticks, hog restart tick.
	fake := &fake384Docker{frames: [][]byte{
		daemonOneShotFrame(41201242000, 38098291320000000, 18), // t0 first sighting
		daemonOneShotFrame(42250992000, 38098309660000000, 18), // t1 normal ~103%
		daemonOneShotFrame(500000000, 38098328090000000, 18),   // t2 restarted: cpu reset, sys +20s
		daemonOneShotFrame(1100000000, 38098346430000000, 18),  // t3 recovery vs re-based prev
		daemonOneShotFrame(2110000000, 38098364770000000, 18),  // t4 hog ~99%
		daemonOneShotFrame(2110000000, 38098383110000000, 18),  // t5 idle (cpu unchanged) -> legit 0
		daemonOneShotFrame(30000000, 38098401450000000, 18),    // t6 hog restarted
	}}
	s := New(nil)
	store := &fake381Store{}
	s.Store = store
	s.newDock = func() (dockerClient, error) { return fake, nil }
	base := time.Date(2026, 12, 21, 20, 5, 50, 0, time.UTC)
	for i := 0; i < 7; i++ {
		s.now = func() time.Time { return base.Add(time.Duration(i) * 5 * time.Second) }
		s.tick(context.Background())
	}
	if len(store.batches) != 7 {
		t.Fatalf("batches: got %d want 7", len(store.batches))
	}
	flat := func() []statsdb.ContainerSample {
		var out []statsdb.ContainerSample
		for _, b := range store.batches {
			out = append(out, b...)
		}
		return out
	}()
	for _, smp := range flat {
		if smp.CPUPercent > 2000 {
			t.Fatalf("implausible cpu_percent stored: %v @ %s (restart-boundary garbage must be skipped, not stored)", smp.CPUPercent, smp.Ts)
		}
	}
	// t0 first sighting (0), t1 normal, t3 recovery, t4 hog,
	// t5 idle (legit 0): exactly 5 samples expected
	// (t2/t6 restart ticks skipped).
	if len(flat) != 5 {
		t.Fatalf("samples: got %d (%+v), want 5 (restart ticks skipped)", len(flat), flat)
	}
	if flat[0].CPUPercent != 0 {
		t.Fatalf("first sighting: got %v want 0", flat[0].CPUPercent)
	}
	// t1: (1049747000/18340000000)*18*100 ~= 103.03 (384 numbers).
	wantT1 := (1049747000.0 / 18340000000.0) * 18 * 100
	if d := flat[1].CPUPercent - wantT1; d < -0.01 || d > 0.01 {
		t.Fatalf("t1 normal: got %v want ~%v", flat[1].CPUPercent, wantT1)
	}
	// t3 recovery: (600000000/18340000000)*18*100 ~= 58.89.
	wantT3 := (600000000.0 / 18340000000.0) * 18 * 100
	if d := flat[2].CPUPercent - wantT3; d < -0.01 || d > 0.01 {
		t.Fatalf("t3 recovery: got %v want ~%v", flat[2].CPUPercent, wantT3)
	}
	if flat[4].CPUPercent != 0 {
		t.Fatalf("t5 idle: got %v want 0 (legit zero must survive the reset guard)", flat[4].CPUPercent)
	}
	// t4 hog: (1010000000/18340000000)*18*100 ~= 99.13 — legit
	// multi-core load near 102%+ must pass unaffected.
	wantT4 := (1010000000.0 / 18340000000.0) * 18 * 100
	if d := flat[3].CPUPercent - wantT4; d < -0.01 || d > 0.01 {
		t.Fatalf("t4 hog: got %v want ~%v", flat[3].CPUPercent, wantT4)
	}
	// prev re-based even on skipped ticks: the map must hold
	// the last sighting (restarted counter), never the stale
	// pre-restart total.
	prev := s.prevContainerCPU["wp7-hog-383"]
	if prev.cpuTotal != 30000000 {
		t.Fatalf("prev not re-based after restart: %+v", prev)
	}
}

// Session 389: a one-shot frame whose precpu_stats DOES
// carry system usage (some daemons / streaming frames do)
// with a restarted container total: the stats.cpuPercent
// path must never yield the ~1e11 wrap either.
func TestContainerCPURestartBoundaryViaPreCPUFrame(t *testing.T) {
	pointAtFixtures(t, map[string]string{
		"stat":    "cpu  100 0 50 150 50 0 0 0 0 0\n",
		"meminfo": "MemTotal:        8192000 kB\nMemAvailable:    4096000 kB\n",
	})
	precpu := func(cpu, sys, preCpu, preSys uint64) []byte {
		return []byte(`{"id":"hog1","name":"/wp7-hog-383",` +
			`"precpu_stats":{"cpu_usage":{"total_usage":` + jsonNum(preCpu) + `},"system_cpu_usage":` + jsonNum(preSys) + `},` +
			`"cpu_stats":{"cpu_usage":{"total_usage":` + jsonNum(cpu) + `},"system_cpu_usage":` + jsonNum(sys) + `,"online_cpus":18},` +
			`"memory_stats":{"usage":5070848,"limit":33574162432},"networks":{},"blkio_stats":{}}`)
	}
	fake := &fake384Docker{frames: [][]byte{
		precpu(42250992000, 38098309660000000, 41201242000, 38098291320000000), // normal ~103%
		precpu(500000000, 38098328090000000, 42250992000, 38098309660000000),   // restarted total vs stale precpu
	}}
	s := New(nil)
	store := &fake381Store{}
	s.Store = store
	s.newDock = func() (dockerClient, error) { return fake, nil }
	base := time.Date(2026, 12, 21, 20, 34, 50, 0, time.UTC)
	for i := 0; i < 2; i++ {
		s.now = func() time.Time { return base.Add(time.Duration(i) * 5 * time.Second) }
		s.tick(context.Background())
	}
	var flat []statsdb.ContainerSample
	for _, b := range store.batches {
		flat = append(flat, b...)
	}
	for _, smp := range flat {
		if smp.CPUPercent > 2000 {
			t.Fatalf("implausible cpu_percent via precpu path: %v @ %s", smp.CPUPercent, smp.Ts)
		}
	}
}

// Session 381 (WP-7 container stats, ADR-0055): tick
// collects per-container samples via the docker seam;
// Docker down leaves the host sample untouched.
type fake381Docker struct {
	summary []dockContainerSummary
	failIDs map[string]bool
	infoErr error
}

type dockContainerSummary struct {
	ID    string
	Names []string
}

func (f *fake381Docker) Info(context.Context) (system.Info, error) {
	if f.infoErr != nil {
		return system.Info{}, f.infoErr
	}
	return system.Info{Containers: len(f.summary), Name: "testhost"}, nil
}

func (f *fake381Docker) ContainerList(context.Context, container.ListOptions) ([]container.Summary, error) {
	if f.infoErr != nil {
		return nil, f.infoErr
	}
	out := make([]container.Summary, 0, len(f.summary))
	for _, s := range f.summary {
		out = append(out, container.Summary{ID: s.ID, Names: s.Names})
	}
	return out, nil
}

func (f *fake381Docker) ContainerStatsOneShot(_ context.Context, id string) (container.StatsResponseReader, error) {
	if f.failIDs[id] {
		return container.StatsResponseReader{}, errors.New("stats failed")
	}
	resp := container.StatsResponse{}
	resp.Name = "/" + strings.TrimPrefix(id, "id-")
	resp.CPUStats.CPUUsage.TotalUsage = 150
	resp.CPUStats.SystemUsage = 300
	resp.PreCPUStats.CPUUsage.TotalUsage = 100
	resp.PreCPUStats.SystemUsage = 200
	resp.CPUStats.OnlineCPUs = 1
	resp.MemoryStats.Usage = 100
	resp.MemoryStats.Limit = 200
	resp.Networks = map[string]container.NetworkStats{"eth0": {RxBytes: 10, TxBytes: 20}}
	b, _ := json.Marshal(resp)
	return container.StatsResponseReader{Body: io.NopCloser(strings.NewReader(string(b)))}, nil
}

type fake381Store struct {
	host    []api.PeerStatsSample
	batches [][]statsdb.ContainerSample
	series  []api.ContainerStatsSeries
}

func (f *fake381Store) Insert(s api.PeerStatsSample) error {
	f.host = append(f.host, s)
	return nil
}
func (f *fake381Store) Query(since, until, stepSec, limit int64) ([]api.PeerStatsSample, error) {
	return f.host, nil
}
func (f *fake381Store) InsertContainers(b []statsdb.ContainerSample) error {
	f.batches = append(f.batches, b)
	return nil
}
func (f *fake381Store) QueryContainers(since, until, stepSec, limit int64, names []string) ([]api.ContainerStatsSeries, error) {
	return f.series, nil
}

func TestTickStoresHostAndContainers(t *testing.T) {
	pointAtFixtures(t, map[string]string{
		"stat":    "cpu  100 0 50 150 50 0 0 0 0 0\n",
		"meminfo": "MemTotal:        8192000 kB\nMemAvailable:    4096000 kB\n",
	})
	s := New(nil)
	store := &fake381Store{}
	s.Store = store
	s.newDock = func() (dockerClient, error) {
		return &fake381Docker{summary: []dockContainerSummary{
			{ID: "id-good", Names: []string{"/web-1"}},
			{ID: "id-bad", Names: []string{"/db-1"}},
		}, failIDs: map[string]bool{"id-bad": true}}, nil
	}
	s.now = func() time.Time { return time.Date(2026, 12, 21, 12, 0, 0, 0, time.UTC) }
	s.tick(context.Background())
	if len(store.host) != 1 {
		t.Fatalf("host samples: %d", len(store.host))
	}
	if len(store.batches) != 1 || len(store.batches[0]) != 1 {
		t.Fatalf("container batches: %+v", store.batches)
	}
	got := store.batches[0][0]
	if got.Container != "web-1" || got.Ts != "2026-12-21T12:00:00Z" {
		t.Fatalf("container sample: %+v", got)
	}
	// Docker down: host-only, no container batch.
	s2 := New(nil)
	store2 := &fake381Store{}
	s2.Store = store2
	s2.newDock = func() (dockerClient, error) {
		return &fake381Docker{infoErr: errors.New("daemon down")}, nil
	}
	s2.now = s.now
	s2.tick(context.Background())
	if len(store2.host) != 1 {
		t.Fatalf("docker-down host samples: %d", len(store2.host))
	}
	for _, b := range store2.batches {
		if len(b) != 0 {
			t.Fatalf("docker-down must store no containers: %+v", b)
		}
	}
}

func TestRangePostContainersAdditive(t *testing.T) {
	s := New(nil)
	store := &fake381Store{series: []api.ContainerStatsSeries{
		{Container: "web-1", Samples: []api.ContainerStatsSample{{Ts: "2026-12-21T12:00:00Z", CPUPercent: 42}}},
		{Container: "ghost", Samples: []api.ContainerStatsSample{}},
	}}
	s.Store = store
	s.push(api.PeerStatsSample{Ts: "2026-12-21T12:00:00Z", CPUPercent: 5})
	h := &Handler{Sampler: s}
	// Absent containers: host-only, no container_series key.
	rec := httptest.NewRecorder()
	payload, _ := json.Marshal(api.PeerStatsRangeRequest{})
	req := httptest.NewRequest(http.MethodPost, "/peer/stats/range", bytes.NewReader(payload))
	h.ServeRangePost(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("absent: %d", rec.Code)
	}
	if strings.Contains(rec.Body.String(), "container_series") {
		t.Fatalf("absent param must be byte-identical host-only: %s", rec.Body.String())
	}
	// Present containers: series ride along, host intact.
	rec = httptest.NewRecorder()
	payload, _ = json.Marshal(api.PeerStatsRangeRequest{Containers: []string{"web-1", "ghost"}})
	req = httptest.NewRequest(http.MethodPost, "/peer/stats/range", bytes.NewReader(payload))
	h.ServeRangePost(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("present: %d", rec.Code)
	}
	var body api.PeerStatsResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	if len(body.ContainerSeries) != 2 || body.ContainerSeries[0].Container != "web-1" || len(body.ContainerSeries[0].Samples) != 1 {
		t.Fatalf("series: %+v", body.ContainerSeries)
	}
	if body.ContainerSeries[1].Container != "ghost" || len(body.ContainerSeries[1].Samples) != 0 {
		t.Fatalf("unknown name empty series: %+v", body.ContainerSeries[1])
	}
	if len(body.History) != 1 || body.History[0].CPUPercent != 5 {
		t.Fatalf("host series intact: %+v", body.History)
	}
}

// Session 381 follow-up: `"containers":[]` (present, empty)
// is the discovery ask — every container with in-window
// samples. Absent field stays host-only (byte-identical).
func TestRangePostContainersEmptyDiscoversAll(t *testing.T) {
	s := New(nil)
	store := &fake381Store{series: []api.ContainerStatsSeries{
		{Container: "db-1", Samples: []api.ContainerStatsSample{{Ts: "2026-12-21T12:00:00Z", CPUPercent: 7}}},
		{Container: "web-1", Samples: []api.ContainerStatsSample{{Ts: "2026-12-21T12:00:00Z", CPUPercent: 42}}},
	}}
	s.Store = store
	s.push(api.PeerStatsSample{Ts: "2026-12-21T12:00:00Z", CPUPercent: 5})
	h := &Handler{Sampler: s}
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/peer/stats/range", strings.NewReader(`{"containers":[]}`))
	h.ServeRangePost(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("discovery: %d %s", rec.Code, rec.Body.String())
	}
	var body api.PeerStatsResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	if len(body.ContainerSeries) != 2 {
		t.Fatalf("present-empty must discover all in-window containers: %+v", body.ContainerSeries)
	}
	// Absent field: still host-only even though store has series.
	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodPost, "/peer/stats/range", strings.NewReader(`{}`))
	h.ServeRangePost(rec, req)
	if strings.Contains(rec.Body.String(), "container_series") {
		t.Fatalf("absent must stay host-only: %s", rec.Body.String())
	}
}

// Session 391 A3: collectContainers must stop at the
// per-tick budget (ContainerTickBudget) instead of running
// unboundedly against a hundreds-of-containers host. The
// fake clock jumps past the deadline after the first
// container; the partial batch is still returned and no
// further stats calls are made.
type fake391BudgetDocker struct {
	frame []byte
	calls int
}

func (f *fake391BudgetDocker) Info(context.Context) (system.Info, error) {
	return system.Info{Containers: 5, Name: "testhost"}, nil
}
func (f *fake391BudgetDocker) ContainerList(context.Context, container.ListOptions) ([]container.Summary, error) {
	out := make([]container.Summary, 0, 5)
	for i := 0; i < 5; i++ {
		out = append(out, container.Summary{ID: string(rune('a' + i)), Names: []string{"/c" + string(rune('0'+i))}})
	}
	return out, nil
}
func (f *fake391BudgetDocker) ContainerStatsOneShot(context.Context, string) (container.StatsResponseReader, error) {
	f.calls++
	return container.StatsResponseReader{Body: io.NopCloser(bytes.NewReader(f.frame))}, nil
}

func TestCollectContainersTickBudgetSkipsRemainder(t *testing.T) {
	fake := &fake391BudgetDocker{frame: daemonOneShotFrame(41201242000, 38098291320000000, 18)}
	s := New(nil)
	s.newDock = func() (dockerClient, error) { return fake, nil }
	base := time.Date(2026, 12, 21, 22, 0, 0, 0, time.UTC)
	nowCalls := 0
	s.now = func() time.Time {
		nowCalls++
		if nowCalls <= 2 {
			return base // deadline computation + first pre-check
		}
		return base.Add(ContainerTickBudget + time.Second) // past deadline
	}
	out := s.collectContainers(context.Background(), base.Format(time.RFC3339))
	if len(out) != 1 {
		t.Fatalf("collected=%d want 1 (partial batch past budget survives)", len(out))
	}
	if fake.calls != 1 {
		t.Fatalf("stats calls=%d want 1 (remainder skipped, no more daemon calls)", fake.calls)
	}
}
