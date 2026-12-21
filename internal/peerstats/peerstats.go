// Package peerstats samples the peer host's performance
// off the request path (Phase 5 WP 5.0.2, ADR 0014).
//
// A goroutine ticks every 5s, reads one aggregated Docker
// Info call plus /proc, computes the CPU% delta against the
// previous tick, and appends the sample to an in-memory
// 60-entry ring buffer (~5 minutes). GET /peer/stats serves
// latest + history straight from that buffer — a request
// handler never touches the daemon. This is the "fast, not
// slow" answer: sample once, serve many.
//
// The in-memory ring is presentation state (ADR 0013
// spirit): reset on restart. Durable history lives in
// internal/statsdb (ADR 0019) — every tick is also
// appended there, and range queries read from it. The
// ring remains the fast cache the default view serves.
// The UI must render a warming-up history for the first
// minutes rather than treating an empty buffer as an
// error. Zero fields mean "unknown" (no daemon,
// non-Linux host); a sample is never an error.
package peerstats

import (
	"context"
	"encoding/json"
	"io"
	"log"
	"net/http"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/NopeNix/Ferriage/internal/adopt"
	"github.com/NopeNix/Ferriage/internal/api"
	"github.com/NopeNix/Ferriage/internal/events"
	"github.com/NopeNix/Ferriage/internal/stats"
	"github.com/NopeNix/Ferriage/internal/statsdb"
	"github.com/docker/docker/api/types/container"
	"github.com/docker/docker/api/types/system"
	"golang.org/x/sys/unix"
)

// TickInterval is the sampling cadence (ADR 0014 constant
// for v0.1.0).
const TickInterval = 5 * time.Second

// ContainerTickBudget bounds ONE tick's per-container
// collection (session 391 A3): collectContainers is a
// sequential one-shot-stats loop, so against a host with
// hundreds of containers (or one stuck stats call) an
// unbounded tick would overrun the 5s cadence forever —
// the ticker drops ticks and the host sample itself goes
// stale. At the budget the remainder of THIS tick is
// skipped honestly (log line; partial batch still stored);
// the next tick starts from the first container again.
const ContainerTickBudget = 4 * time.Second

// RingSize is the in-memory history window in samples
// (≈5 minutes at TickInterval). Durable history lives in
// internal/statsdb (ADR 0019); the ring stays as the
// sampler's fast cache for the default GET /peer/stats.
const RingSize = 60

// Host describes the /proc paths read each tick. Vars so
// tests can point them at fixtures; paths stay put in
// production.
var Host = struct {
	Stat     string
	MemInfo  string
	LoadAvg  string
	Uptime   string
	NetDev   string
	DiskStat string
	DiskPath string
}{
	Stat:     "/proc/stat",
	MemInfo:  "/proc/meminfo",
	LoadAvg:  "/proc/loadavg",
	Uptime:   "/proc/uptime",
	NetDev:   "/proc/net/dev",
	DiskStat: "/proc/diskstats",
	DiskPath: "/",
}

// dockerClient is the slice of the Docker client the
// sampler needs. List + one-shot stats (ADR-0055) feed
// the per-container dimension on the same 5s tick.
type dockerClient interface {
	Info(ctx context.Context) (system.Info, error)
	ContainerList(ctx context.Context, options container.ListOptions) ([]container.Summary, error)
	ContainerStatsOneShot(ctx context.Context, containerID string) (container.StatsResponseReader, error)
}

// cpuTimes are the raw counters the CPU% delta needs.
type cpuTimes struct {
	idle  float64
	total float64
}

// hostReading is one tick's raw inputs before the delta.
type hostReading struct {
	cpu        cpuTimes
	memUsed    uint64
	memTotal   uint64
	diskUsed   uint64
	diskTotal  uint64
	netRx      uint64
	netTx      uint64
	diskRead   uint64
	diskWrite  uint64
	containers int
	dockerOK   bool
	hostname   string
	load1      float64
	uptime     float64
}

// Store is the sampler's persistence seam (ADR 0019):
// every tick is appended; range queries read from it.
// A nil Store disables persistence; *statsdb.Store
// methods are nil-safe so the sampler works unchanged.
// The container pair (ADR-0055) is the same seam extended.
type Store interface {
	Insert(api.PeerStatsSample) error
	Query(since, until, stepSec, limit int64) ([]api.PeerStatsSample, error)
	InsertContainers(batch []statsdb.ContainerSample) error
	QueryContainers(since, until, stepSec, limit int64, names []string) ([]api.ContainerStatsSeries, error)
}

// Sampler holds the ring buffer and the background loop.
type Sampler struct {
	mu      sync.RWMutex
	ring    []api.PeerStatsSample
	next    int // next write slot
	prev    *cpuTimes
	bus     events.Publisher
	newDock func() (dockerClient, error)
	Store   Store

	now func() time.Time

	// prevContainerCPU holds each container's previous
	// one-shot cumulative totals (session 384): one-shot
	// frames carry no precpu system usage, so per-container
	// CPU% is deltaed tick-over-tick like the host /proc path.
	prevContainerCPU map[string]containerCPUTotals
}

type containerCPUTotals struct {
	cpuTotal    uint64
	systemUsage uint64
	onlineCPUs  uint32
}

// New builds a sampler publishing peerstats events on the
// bus (a nil bus is fine).
func New(bus events.Publisher) *Sampler {
	return &Sampler{
		ring: make([]api.PeerStatsSample, RingSize),
		bus:  bus,
		newDock: func() (dockerClient, error) {
			c, err := adopt.NewClient()
			if err != nil {
				return nil, err
			}
			return c, nil
		},
		now: time.Now,
	}
}

// Snapshot returns latest + history (oldest first) from the
// buffer. Empty until the first tick lands; that is a
// warming-up peer, never an error.
func (s *Sampler) Snapshot() api.PeerStatsResponse {
	s.mu.RLock()
	defer s.mu.RUnlock()
	var latest api.PeerStatsSample
	hist := make([]api.PeerStatsSample, 0, RingSize)
	for i := 0; i < RingSize; i++ {
		idx := (s.next + i) % RingSize
		if s.ring[idx].Ts == "" {
			continue
		}
		hist = append(hist, s.ring[idx])
	}
	if len(hist) > 0 {
		latest = hist[len(hist)-1]
	}
	return api.PeerStatsResponse{Latest: latest, History: hist}
}

func (s *Sampler) push(sample api.PeerStatsSample) {
	s.mu.Lock()
	s.ring[s.next] = sample
	s.next = (s.next + 1) % RingSize
	s.mu.Unlock()
	// Persistence is best-effort (ADR 0019): a broken
	// store logs nothing and breaks nothing — the ring
	// above still serves the default view.
	if s.Store != nil {
		_ = s.Store.Insert(sample)
	}
	if s.bus != nil {
		s.bus.Publish(events.TopicPeerStats)
	}
}

// Range returns stored history in [since, until] (unix
// seconds, 0 = open), optionally thinned to stepSec.
// No store → the in-memory ring filtered to the window
// (range queries on a storeless peer degrade, never
// error). Errors are returned for the handler to log;
// callers must not 500 on them.
func (s *Sampler) Range(since, until, stepSec, limit int64) ([]api.PeerStatsSample, error) {
	if s.Store != nil {
		return s.Store.Query(since, until, stepSec, limit)
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	var out []api.PeerStatsSample
	for i := 0; i < RingSize; i++ {
		smp := s.ring[(s.next+i)%RingSize]
		if smp.Ts == "" {
			continue
		}
		u, err := time.Parse(time.RFC3339, smp.Ts)
		if err != nil {
			continue
		}
		if since > 0 && u.Unix() < since {
			continue
		}
		if until > 0 && u.Unix() > until {
			continue
		}
		out = append(out, smp)
	}
	return out, nil
}

// tick reads one host snapshot and appends it. A missing
// Docker daemon or /proc yields zero fields on that sample,
// never an error.
func (s *Sampler) tick(ctx context.Context) {
	r := readHost(ctx, s.newDock)
	sample := api.PeerStatsSample{
		Ts:             s.now().UTC().Format(time.RFC3339),
		MemUsedBytes:   r.memUsed,
		MemTotalBytes:  r.memTotal,
		DiskUsedBytes:  r.diskUsed,
		DiskTotalBytes: r.diskTotal,
		NetRxBytes:     r.netRx,
		NetTxBytes:     r.netTx,
		DiskReadBytes:  r.diskRead,
		DiskWriteBytes: r.diskWrite,
		Containers:     r.containers,
		Load1:          r.load1,
		UptimeSec:      r.uptime,
		DockerOK:       r.dockerOK,
		Hostname:       r.hostname,
	}
	if s.prev != nil {
		sample.CPUPercent = cpuPercent(*s.prev, r.cpu)
	}
	prev := r.cpu
	s.prev = &prev
	s.push(sample)
	// ADR-0055: same tick, same cadence — per-container
	// one-shot stats appended as one batch. Best-effort
	// like the host insert: failures never affect the
	// host sample above.
	if s.Store != nil {
		_ = s.Store.InsertContainers(s.collectContainers(ctx, sample.Ts))
	}
}

// collectContainers lists containers and takes one-shot
// stats per container, reusing the internal/stats
// mapping/formulas. A failing container is skipped,
// others still stored; Docker down yields an empty
// batch. Names come from the list summary ("/" trimmed)
// so series keys are stable human names.
func (s *Sampler) collectContainers(ctx context.Context, ts string) []statsdb.ContainerSample {
	c, err := s.newDock()
	if err != nil {
		return nil
	}
	if closer, ok := any(c).(interface{ Close() error }); ok {
		defer func() { _ = closer.Close() }()
	}
	summaries, err := c.ContainerList(ctx, container.ListOptions{})
	if err != nil {
		return nil
	}
	// Session 391 A3: per-tick deadline (see
	// ContainerTickBudget). Checked between containers so
	// one slow stats call cannot be interrupted mid-read,
	// but the loop always stops at the budget and the
	// partial batch collected so far is still stored.
	deadline := s.now().Add(ContainerTickBudget)
	var out []statsdb.ContainerSample
	for idx, sum := range summaries {
		if s.now().After(deadline) {
			log.Printf("peerstats: container collection budget %s exhausted; skipping %d remaining containers this tick (collected %d)", ContainerTickBudget, len(summaries)-idx, len(out))
			break
		}
		name := ""
		for _, n := range sum.Names {
			if trimmed := strings.TrimPrefix(n, "/"); trimmed != "" {
				name = trimmed
				break
			}
		}
		id := sum.ID
		if id == "" {
			id = name
		}
		if id == "" {
			continue
		}
		reader, err := c.ContainerStatsOneShot(ctx, id)
		if err != nil {
			continue
		}
		snap, serr := stats.SnapshotOne(reader)
		_ = reader.Body.Close()
		if serr != nil {
			continue
		}
		if name == "" {
			name = strings.TrimPrefix(snap.Container, "/")
		}
		if name == "" {
			name = id
		}
		// Session 384: one-shot frames have no precpu system
		// usage, so snap.CPUPercent is always 0 — delta the
		// cumulative totals against the previous tick (same
		// docker-stats formula; first sighting stays 0).
		//
		// Session 389 sanity: the deltas are SIGNED here too.
		// A container restart resets its cumulative cpu
		// total while the host system counter keeps rising;
		// the old uint64 subtraction wrapped to ~2^64 and
		// stored ~1e11% for that one tick (tester-388,
		// clustered at restart windows). A non-positive cpu
		// delta (reset/stale boundary) or a percent above
		// MaxContainerCPUPercent (see statsdb: orders of
		// magnitude above any legit value — the hog proof
		// measured 102.69%, hard ceiling is online*100)
		// SKIPS the sample entirely: a gap is honest, a
		// fabricated 0/clamp is not. prev is still re-based
		// below, so the next tick deltas from the restarted
		// counter and recovers.
		cpuPct := snap.CPUPercent
		cur := containerCPUTotals{cpuTotal: snap.CPUTotalUsage, systemUsage: snap.SystemUsage, onlineCPUs: snap.OnlineCPUs}
		skip := false
		if prev, ok := s.prevContainerCPU[name]; ok && snap.SystemUsage > prev.systemUsage {
			online := float64(snap.OnlineCPUs)
			if online == 0 {
				online = 1
			}
			cpuDelta := int64(snap.CPUTotalUsage) - int64(prev.cpuTotal)
			sysDelta := int64(snap.SystemUsage) - int64(prev.systemUsage)
			// cpuDelta==0 is a legit idle tick (stored 0s
			// fill the live series); only NEGATIVE is a
			// reset. sysDelta must advance to mean anything.
			if cpuDelta < 0 || sysDelta <= 0 {
				skip = true
			} else {
				cpuPct = (float64(cpuDelta) / float64(sysDelta)) * online * 100
				if cpuPct > statsdb.MaxContainerCPUPercent {
					skip = true
				}
			}
		} else if snap.CPUPercent > statsdb.MaxContainerCPUPercent {
			// Precpu-path frame (stats.cpuPercent already
			// guards its own deltas; this is belt-and-braces
			// for any percent the tick did not compute).
			skip = true
		}
		if s.prevContainerCPU == nil {
			s.prevContainerCPU = map[string]containerCPUTotals{}
		}
		s.prevContainerCPU[name] = cur
		if skip {
			continue
		}
		out = append(out, statsdb.ContainerSample{
			Container:       name,
			Ts:              ts,
			CPUPercent:      cpuPct,
			MemoryBytes:     snap.MemoryBytes,
			MemoryLimit:     snap.MemoryLimit,
			NetRxBytes:      snap.NetRxBytes,
			NetTxBytes:      snap.NetTxBytes,
			BlkioReadBytes:  snap.BlkioReadBytes,
			BlkioWriteBytes: snap.BlkioWriteBytes,
		})
	}
	return out
}

// Loop ticks until ctx is cancelled. Production entry
// point: `go sampler.Loop(ctx)`.
func (s *Sampler) Loop(ctx context.Context) {
	s.tick(ctx) // first sample lands immediately
	t := time.NewTicker(TickInterval)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			s.tick(ctx)
		}
	}
}

// cpuPercent computes CPU% between two readings: the
// fraction of the interval the CPU was busy, scaled to 100.
// Zero or negative intervals (counter reset, first tick)
// report 0, never a negative percent.
func cpuPercent(prev, cur cpuTimes) float64 {
	totalDelta := cur.total - prev.total
	if totalDelta <= 0 {
		return 0
	}
	idleDelta := cur.idle - prev.idle
	busy := totalDelta - idleDelta
	if busy < 0 {
		busy = 0
	}
	return busy / totalDelta * 100
}

// readHost gathers one raw host reading. Every source is
// best-effort: failures leave zero fields.
func readHost(ctx context.Context, newDock func() (dockerClient, error)) hostReading {
	var r hostReading
	if c, err := newDock(); err == nil {
		if info, err := c.Info(ctx); err == nil {
			r.containers = info.Containers
			r.dockerOK = true
			// Hostname = the Docker daemon's own name
			// (same Info RPC — zero extra cost).
			r.hostname = info.Name
		}
		if closer, ok := any(c).(interface{ Close() error }); ok {
			_ = closer.Close()
		}
	}
	r.cpu = readCPU(Host.Stat)
	r.memUsed, r.memTotal = readMem(Host.MemInfo)
	r.diskUsed, r.diskTotal = readDisk(Host.DiskPath)
	r.netRx, r.netTx = readNet(Host.NetDev)
	r.diskRead, r.diskWrite = readDiskIO(Host.DiskStat)
	r.load1 = readLoad(Host.LoadAvg)
	r.uptime = readUptime(Host.Uptime)
	return r
}

func readCPU(path string) cpuTimes {
	b, err := os.ReadFile(path)
	if err != nil {
		return cpuTimes{}
	}
	for _, line := range strings.Split(string(b), "\n") {
		if !strings.HasPrefix(line, "cpu ") {
			continue
		}
		f := strings.Fields(line)
		if len(f) < 5 {
			return cpuTimes{}
		}
		vals := make([]float64, len(f)-1)
		for i := 1; i < len(f); i++ {
			v, _ := strconv.ParseFloat(f[i], 64)
			vals[i-1] = v
		}
		idle := vals[3]
		if len(vals) > 4 {
			idle += vals[4] // iowait counts as idle
		}
		var total float64
		for _, v := range vals {
			total += v
		}
		return cpuTimes{idle: idle, total: total}
	}
	return cpuTimes{}
}

func readMem(path string) (used, total uint64) {
	b, err := os.ReadFile(path)
	if err != nil {
		return 0, 0
	}
	var memTotal, memAvail uint64
	for _, line := range strings.Split(string(b), "\n") {
		if kb, ok := memKBF(line, "MemTotal:"); ok {
			memTotal = kb
			continue
		}
		if kb, ok := memKBF(line, "MemAvailable:"); ok {
			memAvail = kb
		}
	}
	if memTotal == 0 {
		return 0, 0
	}
	return (memTotal - memAvail) * 1024, memTotal * 1024
}

// memKBF extracts the kB value from a "Key: N kB" meminfo
// line (ok=false for other lines).
func memKBF(line, key string) (uint64, bool) {
	if !strings.HasPrefix(line, key) {
		return 0, false
	}
	f := strings.Fields(line)
	if len(f) < 2 {
		return 0, false
	}
	v, err := strconv.ParseUint(f[1], 10, 64)
	if err != nil {
		return 0, false
	}
	return v, true
}

func readNet(path string) (rx, tx uint64) {
	b, err := os.ReadFile(path)
	if err != nil {
		return 0, 0
	}
	for _, line := range strings.Split(string(b), "\n") {
		i := strings.Index(line, ":")
		if i < 0 {
			continue
		}
		iface := strings.TrimSpace(line[:i])
		if iface == "lo" {
			continue // loopback is not host load
		}
		f := strings.Fields(line[i+1:])
		// /proc/net/dev columns: recv_bytes(0) ... send_bytes(8);
		// fields are 0-based after the colon.
		if len(f) < 9 {
			continue
		}
		v, _ := strconv.ParseUint(f[0], 10, 64)
		rx += v
		v, _ = strconv.ParseUint(f[8], 10, 64)
		tx += v
	}
	return rx, tx
}

func readDiskIO(path string) (read, written uint64) {
	b, err := os.ReadFile(path)
	if err != nil {
		return 0, 0
	}
	for _, line := range strings.Split(string(b), "\n") {
		f := strings.Fields(line)
		// /proc/diskstats (1-based): 1 major, 2 minor, 3 name,
		// 4 reads-completed, 5 reads-merged, 6 sectors-read,
		// 7 time-reading, 8 writes-completed, 9 writes-merged,
		// 10 sectors-written, 11 time-writing, ...  Loop
		// devices (f[2] "loopN") are partition noise. Zero-based
		// below: sectors-read=f[5], sectors-written=f[9].
		if len(f) < 15 || strings.HasPrefix(f[2], "loop") {
			continue
		}
		sectorsRead, _ := strconv.ParseUint(f[5], 10, 64)
		sectorsWritten, _ := strconv.ParseUint(f[9], 10, 64)
		read += sectorsRead * 512
		written += sectorsWritten * 512
	}
	return read, written
}

func readLoad(path string) float64 {
	b, err := os.ReadFile(path)
	if err != nil {
		return 0
	}
	f := strings.Fields(string(b))
	if len(f) < 1 {
		return 0
	}
	v, _ := strconv.ParseFloat(f[0], 64)
	return v
}

func readUptime(path string) float64 {
	b, err := os.ReadFile(path)
	if err != nil {
		return 0
	}
	f := strings.Fields(string(b))
	if len(f) < 1 {
		return 0
	}
	v, _ := strconv.ParseFloat(f[0], 64)
	return v
}

// readDisk reports the root filesystem's used/total bytes
// via statfs. Failures leave zeroes.
func readDisk(path string) (used, total uint64) {
	var st unix.Statfs_t
	if err := unix.Statfs(path, &st); err != nil {
		return 0, 0
	}
	bsize := uint64(st.Bsize)
	total = uint64(st.Blocks) * bsize
	used = (uint64(st.Blocks) - uint64(st.Bavail)) * bsize
	return used, total
}

// Handler serves GET /peer/stats (ADR 0014).
type Handler struct {
	Sampler *Sampler
}

// RegisterWith wires the route with an explicit sampler
// (cmd/peer).
func RegisterWith(mux *http.ServeMux, sampler *Sampler) {
	h := &Handler{Sampler: sampler}
	mux.HandleFunc("GET /peer/stats", h.serve)
	// No POST /peer/stats/range here: that path belongs
	// to the meshread RangeHandler, which serves self
	// bodies via ServeRangePost (same shape as the GET
	// /peer/stats range delegation to ServeRange).
}

// Register wires the route with a fresh sampler (no bus).
func Register(mux *http.ServeMux) {
	RegisterWith(mux, New(nil))
}

// ServeRange serves a ?since=&until=&step= range query
// from this sampler (store, else ring). Exported so the
// mesh stats range proxy (ADR 0020) can serve self
// queries without re-registering /peer/stats.
func (h *Handler) ServeRange(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	q := r.URL.Query()
	since := parseUnix(q.Get("since"))
	until := parseUnix(q.Get("until"))
	step, _ := strconv.ParseInt(q.Get("step"), 10, 64)
	h.writeRange(w, since, until, step)
}

func (h *Handler) writeRange(w http.ResponseWriter, since, until, step int64, containers ...[]string) {
	rows, err := h.Sampler.Range(since, until, step, 0)
	if err != nil {
		rows, _ = h.Sampler.Range(0, 0, 0, 0)
	}
	resp := api.PeerStatsResponse{History: rows}
	if len(rows) > 0 {
		resp.Latest = rows[len(rows)-1]
	}
	// ADR-0055 additive arm: containers present (non-nil)
	// attaches container_series — named series, or every
	// in-window container when the list is present-but-empty
	// (discovery). Absent (nil, e.g. a legacy caller or the
	// GET form) leaves the response byte-identical to today:
	// the field is omitted entirely.
	var names []string
	present := false
	if len(containers) > 0 {
		names = containers[0]
		present = names != nil
	}
	if present && h.Sampler != nil && h.Sampler.Store != nil {
		if series, serr := h.Sampler.Store.QueryContainers(since, until, step, 0, names); serr == nil {
			resp.ContainerSeries = series
		}
	} else if present && len(names) > 0 {
		// Storeless peer: requested containers still get
		// honest empty series (never an error). A storeless
		// discovery ask has no names to echo — omit the field.
		resp.ContainerSeries = make([]api.ContainerStatsSeries, 0, len(names))
		for _, name := range names {
			resp.ContainerSeries = append(resp.ContainerSeries, api.ContainerStatsSeries{
				Container: name,
				Samples:   []api.ContainerStatsSample{},
			})
		}
	}
	_ = json.NewEncoder(w).Encode(resp)
}

// ServeRangePost serves POST /peer/stats/range (ADR
// 0033): the same range filter carried in the request
// body. Read-only like GET — the audit middleware
// exempts it so range reads never pollute the log.
func (h *Handler) ServeRangePost(w http.ResponseWriter, r *http.Request) {
	if h.Sampler == nil {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(api.PeerStatsResponse{History: []api.PeerStatsSample{}})
		return
	}
	var req api.PeerStatsRangeRequest
	if err := json.NewDecoder(io.LimitReader(r.Body, 1<<20)).Decode(&req); err != nil {
		http.Error(w, `{"error":"invalid range request"}`, http.StatusBadRequest)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	h.writeRange(w, parseUnix(req.Since), parseUnix(req.Until), req.Step, req.Containers)
}

func (h *Handler) serve(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	// Range query (ADR 0019): ?since=&until= (RFC 3339)
	// and ?step= (seconds, minimum resolution). Unset =
	// the default latest+ring view (ADR 0014, unchanged).
	q := r.URL.Query()
	if h.Sampler != nil && (q.Get("since") != "" || q.Get("until") != "" || q.Get("step") != "") {
		h.ServeRange(w, r)
		return
	}
	var snap api.PeerStatsResponse
	if h.Sampler != nil {
		snap = h.Sampler.Snapshot()
	}
	if snap.History == nil {
		snap.History = []api.PeerStatsSample{}
	}
	_ = json.NewEncoder(w).Encode(snap)
}

func parseUnix(v string) int64 {
	if v == "" {
		return 0
	}
	if u, err := strconv.ParseInt(v, 10, 64); err == nil {
		return u // unix seconds (lenient reader)
	}
	t, err := time.Parse(time.RFC3339, v)
	if err != nil {
		return 0
	}
	return t.Unix()
}
