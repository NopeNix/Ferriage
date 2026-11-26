package peerstats

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/NopeNix/Ferriage/internal/api"
	"github.com/docker/docker/api/types/system"
)

type fakeDocker struct {
	info system.Info
	err  error
}

func (f *fakeDocker) Info(context.Context) (system.Info, error) {
	return f.info, f.err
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
