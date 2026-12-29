// Package deploy brings a stack directory's Compose file into a
// healthy state on the local daemon, gating on container health.
//
// Deploy shells out to `docker compose` (the CLI the operator
// already has; compose-go is a Phase 3 evaluation, per the session
// 009 decision: no new dependency for this milestone). The gate
// itself is pure Docker Engine API: it reads each container's
// daemon-reported Health status.
package deploy

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/docker/docker/api/types/container"
	"github.com/docker/docker/client"
)

// Error is a deploy failure classified for HTTP mapping.
type Error struct {
	Code string
	Msg  string
}

func (e *Error) Error() string { return e.Msg }

func badRequest(msg string) error { return &Error{Code: "bad_request", Msg: msg} }
func internal(msg string) error   { return &Error{Code: "internal", Msg: msg} }

// Result is a deploy outcome: per-service health after the gate.
type Result struct {
	Stack    string `json:"stack"`
	Services []Svc  `json:"services"`
	Healthy  bool   `json:"healthy"`
	Detail   string `json:"detail,omitempty"`
}

// Svc is one service's gated state.
type Svc struct {
	Name      string `json:"name"`
	Health    string `json:"health"`
	HasHealth bool   `json:"has_healthcheck"`
	Running   bool   `json:"running"`
}

// Config tunes the deploy gate.
type Config struct {
	// Compose is the compose CLI path ("docker" → `docker compose`).
	Compose string
	// Timeout bounds the up call and the health gate together.
	Timeout time.Duration
	// Poll is the health-gate poll interval.
	Poll time.Duration
}

// DefaultConfig is the production tuning.
func DefaultConfig() Config {
	return Config{Compose: "docker", Timeout: 120 * time.Second, Poll: 2 * time.Second}
}

// StackComposeFiles is the managed-stack resolver (WP-7
// §2.2): exactly [compose.yaml], plus compose.override.yaml
// iff a regular file with that exact name exists in the
// stack dir at call time. No .yml variant, no other
// auto-merge. Absent override ⇒ argv byte-identical to the
// pre-587 single -f.
func StackComposeFiles(dir string) []string {
	files := []string{"compose.yaml"}
	info, err := os.Lstat(filepath.Join(dir, "compose.override.yaml"))
	if err == nil && info.Mode().IsRegular() {
		files = append(files, "compose.override.yaml")
	}
	return files
}

// stackComposeFiles is the unexported twin for in-package use.
func stackComposeFiles(dir string) []string { return StackComposeFiles(dir) }

func composeFileArgs(files []string, project string) []string {
	full := []string{"compose"}
	for _, f := range files {
		if f == "" {
			f = "compose.yaml"
		}
		full = append(full, "-f", f)
	}
	return append(full, "-p", project)
}

// composeCmdManaged builds the invocation for a MANAGED stack
// via StackComposeFiles (override-aware, §2.2).
func composeCmdManaged(compose, project, stackDir string, args ...string) *exec.Cmd {
	full := append(composeFileArgs(stackComposeFiles(stackDir), project), args...)
	return exec.Command(compose, full...)
}

// composeCmdManagedContext is composeCmdManaged with a
// cancellable context (deploy jobs).
func composeCmdManagedContext(ctx context.Context, compose, project, stackDir string, args ...string) *exec.Cmd {
	full := append(composeFileArgs(stackComposeFiles(stackDir), project), args...)
	return exec.CommandContext(ctx, compose, full...)
}

// composeCmd builds the `docker compose` invocation for a stack dir.
func composeCmd(compose, stackDir string, args ...string) *exec.Cmd {
	return composeCmdManaged(compose, filepath.Base(stackDir), stackDir, args...)
}

// composeCmdProject builds the invocation with an explicit
// project + compose file. Adopted stacks run in the
// operator's checkout (ADR 0041), whose dir name is
// almost never the compose project and whose compose
// file may be docker-compose.yml, not compose.yaml.
func composeCmdProject(compose, project, file, stackDir string, args ...string) *exec.Cmd {
	if file == "" {
		file = "compose.yaml"
	}
	full := append([]string{"compose", "-f", file, "-p", project}, args...)
	return exec.Command(compose, full...)
}

// composeCmdProjectContext is composeCmdProject with a
// cancellable context (ADR 0044 deploy jobs): cancelling
// ctx kills the compose subprocess mid-up.
func composeCmdProjectContext(ctx context.Context, compose, project, file, stackDir string, args ...string) *exec.Cmd {
	if file == "" {
		file = "compose.yaml"
	}
	full := append([]string{"compose", "-f", file, "-p", project}, args...)
	return exec.CommandContext(ctx, compose, full...)
}

// errText caps captured CLI stderr for error messages.
// composeCmdFor resolves the builder by managed intent:
// managed stacks use the S2.2 resolver, adopted use single -f.
func composeCmdFor(compose, project, file, stackDir string, managed bool, args ...string) *exec.Cmd {
	if managed {
		return composeCmdManaged(compose, project, stackDir, args...)
	}
	return composeCmdProject(compose, project, file, stackDir, args...)
}

// composeCmdForContext is composeCmdFor with a context.
func composeCmdForContext(ctx context.Context, compose, project, file, stackDir string, managed bool, args ...string) *exec.Cmd {
	if managed {
		return composeCmdManagedContext(ctx, compose, project, stackDir, args...)
	}
	return composeCmdProjectContext(ctx, compose, project, file, stackDir, args...)
}

func errText(b []byte) string {
	s := strings.TrimSpace(string(b))
	if len(s) > 500 {
		s = s[:500] + "…"
	}
	return s
}

// PullServices runs `docker compose pull <svc...>` for the named
// services only (ADR 0043): the fetch half of a scoped update.
// An unknown service fails the pull inside compose and surfaces
// as the returned error — the scoped up is never reached.
func PullServices(ctx context.Context, project, file, stackDir string, services []string, cfg Config) error {
	return PullServicesManaged(ctx, project, file, stackDir, services, cfg, false)
}

func PullServicesManaged(ctx context.Context, project, file, stackDir string, services []string, cfg Config, managed bool) error {
	if cfg.Compose == "" {
		cfg.Compose = "docker"
	}
	var stderr bytes.Buffer
	args := append([]string{"pull"}, services...)
	cmd := composeCmdFor(cfg.Compose, project, file, stackDir, managed, args...)
	cmd.Dir = stackDir
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		return internal(fmt.Sprintf("docker compose pull: %v: %s", err, errText(stderr.Bytes())))
	}
	return nil
}

// Deploy runs `docker compose up -d` for the stack in stackDir, then
// polls the daemon until every health-checked container is healthy
// (or the timeout expires). Containers without a healthcheck count
// as healthy once running. On gate failure the result still names
// the returning services; the stack is left running (the operator
// decides; Ferriage never tears down a failed deploy on its own).
func Deploy(ctx context.Context, stackDir string, cfg Config) (*Result, error) {
	return DeployProjectManaged(ctx, filepath.Base(stackDir), "compose.yaml", stackDir, cfg, true)
}

// DeployServices is Deploy scoped to the named services (ADR 0043):
// `docker compose pull <svc...>` then `docker compose up -d
// --no-deps <svc...>`, so a per-container Update recreates ONLY
// the clicked containers from the compose model (latest images)
// and touches nothing else in the stack. The health gate covers
// only the named services. An empty services list is the full
// deploy (DeployProject) — callers pass the full list only when
// they mean it, and the handler rejects an explicit empty list
// before reaching here.
func DeployServices(ctx context.Context, project, file, stackDir string, services []string, cfg Config) (*Result, error) {
	return DeployServicesManaged(ctx, project, file, stackDir, services, cfg, false)
}

func DeployServicesManaged(ctx context.Context, project, file, stackDir string, services []string, cfg Config, managed bool) (*Result, error) {
	if cfg.Compose == "" {
		cfg.Compose = "docker"
	}
	if cfg.Timeout <= 0 {
		cfg.Timeout = 120 * time.Second
	}
	if cfg.Poll <= 0 {
		cfg.Poll = 2 * time.Second
	}
	if len(services) == 0 {
		return DeployProjectManaged(ctx, project, file, stackDir, cfg, managed)
	}
	if err := PullServicesManaged(ctx, project, file, stackDir, services, cfg, managed); err != nil {
		return nil, err
	}
	upCtx, cancel := context.WithTimeout(ctx, cfg.Timeout)
	defer cancel()
	var stderr bytes.Buffer
	args := append([]string{"up", "-d", "--no-deps"}, services...)
	cmd := composeCmdFor(cfg.Compose, project, file, stackDir, managed, args...)
	cmd.Dir = stackDir
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		if upCtx.Err() == context.DeadlineExceeded {
			return nil, internal("docker compose up timed out")
		}
		return nil, internal(fmt.Sprintf("docker compose up: %v: %s", err, errText(stderr.Bytes())))
	}
	return gateProject(upCtx, project, cfg, services)
}

// DeployProject is Deploy with an explicit compose project
// (adopted checkouts, ADR 0041). The project — not the dir
// basename — keys the health gate and `-p`. file is the
// compose file basename ("" = compose.yaml).
func DeployProject(ctx context.Context, project, file, stackDir string, cfg Config) (*Result, error) {
	return DeployProjectManaged(ctx, project, file, stackDir, cfg, false)
}

func DeployProjectManaged(ctx context.Context, project, file, stackDir string, cfg Config, managed bool) (*Result, error) {
	if cfg.Compose == "" {
		cfg.Compose = "docker"
	}
	if cfg.Timeout <= 0 {
		cfg.Timeout = 120 * time.Second
	}
	if cfg.Poll <= 0 {
		cfg.Poll = 2 * time.Second
	}

	upCtx, cancel := context.WithTimeout(ctx, cfg.Timeout)
	defer cancel()

	var stderr bytes.Buffer
	// --remove-orphans: a project can carry containers
	// compose does not know (seeded by hand, an older
	// compose file, a previous failed up). They would
	// stop the health gate forever (an exited orphan
	// reads as a sick service) and survive `compose
	// stop` while the list still counts them — the
	// stop-says-ok-but-running lie (session 102). Up
	// prunes them so the project converges to exactly
	// the compose model. Stop/restart get the same
	// treatment in StopProject/RestartProject: orphan
	// containers are stopped daemon-direct there, since
	// --remove-orphans on stop removes instead of
	// stopping (down -v semantics the operator did not
	// ask for).
	runUp := func() error {
		cmd := composeCmdFor(cfg.Compose, project, file, stackDir, managed, "up", "-d", "--remove-orphans")
		cmd.Dir = stackDir
		var e bytes.Buffer
		cmd.Stderr = &e
		if err := cmd.Run(); err != nil {
			stderr = e
			return err
		}
		return nil
	}
	if err := runUp(); err != nil {
		if upCtx.Err() == context.DeadlineExceeded {
			return nil, internal("docker compose up timed out")
		}
		// F7 (WP-7 DG-21/DG-23): the project-name container
		// is raw-run adopted (same name, compose labels but
		// no compose ownership) — compose up conflicts on
		// the name instead of adopting it, and the handler
		// 500s. One deterministic retry: remove the
		// conflicting container daemon-direct (it is the
		// adopted stack's own container; compose recreates
		// it from the checkout model), then up again.
		// A genuinely foreign name-holder (another
		// project's container) never matches the label
		// check, so the conflict still 500s honestly.
		// The existing container is REMOVED and RECREATED
		// by compose (same name, checkout spec); state
		// stacks with compose-owned containers never hit
		// this branch (their up succeeds first try).
		if !strings.Contains(stderr.String(), "is already in use by container") || !removeNameConflicts(upCtx, project) {
			return nil, internal(fmt.Sprintf("docker compose up: %v: %s", err, errText(stderr.Bytes())))
		}
		if err := runUp(); err != nil {
			if upCtx.Err() == context.DeadlineExceeded {
				return nil, internal("docker compose up timed out")
			}
			return nil, internal(fmt.Sprintf("docker compose up: %v: %s", err, errText(stderr.Bytes())))
		}
	}

	return gateProject(upCtx, project, cfg, nil)
}

// removeNameConflicts removes containers of project whose
// name compose would reuse for a service (project-svc-N
// or project-svc-<n> with a numeric suffix) and which
// compose does not own (no config-hash label). Owned
// containers are never removed. One-off containers
// (docker compose run) are untouched.
func removeNameConflicts(ctx context.Context, project string) bool {
	cli, err := client.NewClientWithOpts(client.FromEnv)
	if err != nil {
		return false
	}
	defer func() { _ = cli.Close() }()
	containers, err := cli.ContainerList(ctx, container.ListOptions{All: true})
	if err != nil {
		return false
	}
	removed := false
	for _, c := range containers {
		if c.Labels["com.docker.compose.project"] != project {
			continue
		}
		if c.Labels["com.docker.compose.oneoff"] == "True" {
			continue
		}
		if _, owned := c.Labels["com.docker.compose.config-hash"]; owned {
			continue
		}
		name := strings.TrimPrefix(firstName(c.Names), "/")
		svc := c.Labels["com.docker.compose.service"]
		if name != project+"-"+svc && !numericSuffixName(name, project+"-"+svc+"-") {
			continue
		}
		_ = cli.ContainerStop(ctx, c.ID, container.StopOptions{Timeout: intPtr(5)})
		if err := cli.ContainerRemove(ctx, c.ID, container.RemoveOptions{Force: true}); err == nil {
			removed = true
		}
	}
	return removed
}

// numericSuffixName reports whether name is base + digits
// (the compose replica suffix, e.g. app-1).
func numericSuffixName(name, base string) bool {
	if !strings.HasPrefix(name, base) {
		return false
	}
	rest := name[len(base):]
	if rest == "" {
		return false
	}
	for _, r := range rest {
		if r < '0' || r > '9' {
			return false
		}
	}
	return true
}

// firstName returns the container's first name (Docker
// summaries carry "/name"; callers trim the slash).
func firstName(names []string) string {
	if len(names) == 0 {
		return ""
	}
	return names[0]
}

// Down runs `docker compose down` for the stack
// (ADR 0029 remove with volumes kept): containers and
// networks removed, named volumes kept. After compose
// owns its share, any container of the project compose
// does not manage (hand-seeded, session 102) is removed
// daemon-direct — otherwise remove answers ok while the
// stack still runs under its labels (session 107 #3).
func Down(ctx context.Context, stackDir string, cfg Config) error {
	if cfg.Compose == "" {
		cfg.Compose = "docker"
	}
	var stderr bytes.Buffer
	cmd := composeCmd(cfg.Compose, stackDir, "down")
	cmd.Dir = stackDir
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		return internal(fmt.Sprintf("docker compose down: %v: %s", err, errText(stderr.Bytes())))
	}
	return downRemainder(ctx, filepath.Base(stackDir), cfg)
}

// DownV runs `docker compose down -v` for the stack
// (ADR 0025 move-full cleanup): containers AND volumes
// removed. Destructive — callers must confirm.
func DownV(ctx context.Context, stackDir string, cfg Config) error {
	if cfg.Compose == "" {
		cfg.Compose = "docker"
	}
	var stderr bytes.Buffer
	cmd := composeCmd(cfg.Compose, stackDir, "down", "-v")
	cmd.Dir = stackDir
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		return internal(fmt.Sprintf("docker compose down -v: %v: %s", err, errText(stderr.Bytes())))
	}
	return downRemainder(ctx, filepath.Base(stackDir), cfg)
}

// downRemainder removes every remaining container of the
// project daemon-direct (session 107 #3): `compose down`
// only removes the containers compose itself created —
// a hand-seeded original (the test fleet, session 102)
// survives it, so remove answered ok while the stack
// kept running under its labels. Exited remainders are
// removed too (remove means gone, not stopped).
func downRemainder(ctx context.Context, project string, cfg Config) error {
	cli, err := client.NewClientWithOpts(client.FromEnv)
	if err != nil {
		return nil // best-effort: compose down already ran
	}
	defer func() { _ = cli.Close() }()
	containers, err := cli.ContainerList(ctx, container.ListOptions{All: true})
	if err != nil {
		return nil
	}
	for _, c := range containers {
		if c.Labels["com.docker.compose.project"] != project {
			continue
		}
		if c.Labels["com.docker.compose.oneoff"] == "True" {
			continue
		}
		_ = cli.ContainerStop(ctx, c.ID, container.StopOptions{Timeout: intPtr(5)})
		_ = cli.ContainerRemove(ctx, c.ID, container.RemoveOptions{Force: true})
	}
	return nil
}

// Render runs `docker compose config --format json`
// (ADR 0031 verify_render): the Compose file is parsed
// and interpolated end-to-end (env, extends, anchors)
// without creating or starting anything. Mirrors
// internal/update's renderCompose shape; only the
// exit status matters here, so the JSON is discarded.
func Render(ctx context.Context, stackDir string, cfg Config) error {
	if cfg.Compose == "" {
		cfg.Compose = "docker"
	}
	var stderr bytes.Buffer
	cmd := composeCmd(cfg.Compose, stackDir, "config", "--format", "json")
	cmd.Dir = stackDir
	cmd.Stdout = &bytes.Buffer{}
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		return internal(fmt.Sprintf("docker compose config: %v: %s", err, errText(stderr.Bytes())))
	}
	return nil
}

// Pull runs `docker compose pull` (ADR 0025 pull_images,
// made live by ADR 0031 as the verify-pull preflight).
func Pull(ctx context.Context, stackDir string, cfg Config) error {
	if cfg.Compose == "" {
		cfg.Compose = "docker"
	}
	var stderr bytes.Buffer
	cmd := composeCmd(cfg.Compose, stackDir, "pull")
	cmd.Dir = stackDir
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		return internal(fmt.Sprintf("docker compose pull: %v: %s", err, errText(stderr.Bytes())))
	}
	return nil
}

// Stop runs `docker compose stop` for the stack (ADR
// 0024): graceful down, containers kept (not removed).
func Stop(ctx context.Context, stackDir string, cfg Config) error {
	return StopProjectManaged(ctx, filepath.Base(stackDir), "compose.yaml", stackDir, cfg, true)
}

// StopProject is Stop with an explicit compose project
// (adopted checkouts, ADR 0041). After compose stops its
// own containers, any other containers of the project
// (seeded by hand, a previous failed up — the list
// counts them) are stopped daemon-direct, so "stopped"
// really means 0 running (session 102). Compose stop
// alone left them running while answering ok.
func StopProject(ctx context.Context, project, file, stackDir string, cfg Config) error {
	return StopProjectManaged(ctx, project, file, stackDir, cfg, false)
}

func StopProjectManaged(ctx context.Context, project, file, stackDir string, cfg Config, managed bool) error {
	if cfg.Compose == "" {
		cfg.Compose = "docker"
	}
	var stderr bytes.Buffer
	cmd := composeCmdFor(cfg.Compose, project, file, stackDir, managed, "stop")
	cmd.Dir = stackDir
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		return internal(fmt.Sprintf("docker compose stop: %v: %s", err, errText(stderr.Bytes())))
	}
	return stopProjectRemainder(ctx, project, cfg)
}

// Restart runs `docker compose restart` for the stack
// (ADR 0041): stop + start every service, containers
// kept. Project-explicit twin of Stop (adopted stacks).
// A restart on an exited orphan is a no-op — orphans
// are stopped only (stopProjectRemainder); compose
// owns the start, which refuses to adopt orphans it
// did not create.
func RestartProject(ctx context.Context, project, file, stackDir string, cfg Config) error {
	return RestartProjectManaged(ctx, project, file, stackDir, cfg, false)
}

func RestartProjectManaged(ctx context.Context, project, file, stackDir string, cfg Config, managed bool) error {
	if cfg.Compose == "" {
		cfg.Compose = "docker"
	}
	var stderr bytes.Buffer
	cmd := composeCmdFor(cfg.Compose, project, file, stackDir, managed, "restart")
	cmd.Dir = stackDir
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		return internal(fmt.Sprintf("docker compose restart: %v: %s", err, errText(stderr.Bytes())))
	}
	return stopProjectRemainder(ctx, project, cfg)
}

// PullProject is Pull with an explicit compose project
// (adopted checkouts, ADR 0041).
func PullProject(ctx context.Context, project, file, stackDir string, cfg Config) error {
	return PullProjectManaged(ctx, project, file, stackDir, cfg, false)
}

func PullProjectManaged(ctx context.Context, project, file, stackDir string, cfg Config, managed bool) error {
	if cfg.Compose == "" {
		cfg.Compose = "docker"
	}
	var stderr bytes.Buffer
	cmd := composeCmdFor(cfg.Compose, project, file, stackDir, managed, "pull")
	cmd.Dir = stackDir
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		return internal(fmt.Sprintf("docker compose pull: %v: %s", err, errText(stderr.Bytes())))
	}
	return nil
}

// RenderProject is Render with an explicit compose project
// (adopted checkouts, ADR 0041).
func RenderProject(ctx context.Context, project, file, stackDir string, cfg Config) error {
	return RenderProjectManaged(ctx, project, file, stackDir, cfg, false)
}

func RenderProjectManaged(ctx context.Context, project, file, stackDir string, cfg Config, managed bool) error {
	if cfg.Compose == "" {
		cfg.Compose = "docker"
	}
	var stderr bytes.Buffer
	cmd := composeCmdFor(cfg.Compose, project, file, stackDir, managed, "config", "--format", "json")
	cmd.Dir = stackDir
	cmd.Stdout = &bytes.Buffer{}
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		return internal(fmt.Sprintf("docker compose config: %v: %s", err, errText(stderr.Bytes())))
	}
	return nil
}

// stopProjectRemainder stops every still-running
// container of the project daemon-direct (session 102):
// containers compose does not manage (seeded by hand,
// older models) survive `compose stop` while the list
// still counts them, so stop answered ok with the stack
// still running. Already-exited containers are left
// alone. A daemon without the socket yields no
// remainder — compose stop alone still stands.
func stopProjectRemainder(ctx context.Context, project string, cfg Config) error {
	cli, err := client.NewClientWithOpts(client.FromEnv)
	if err != nil {
		return nil // best-effort: compose stop already ran
	}
	defer func() { _ = cli.Close() }()
	containers, err := cli.ContainerList(ctx, container.ListOptions{All: true})
	if err != nil {
		return nil
	}
	for _, c := range containers {
		if c.Labels["com.docker.compose.project"] != project {
			continue
		}
		if c.Labels["com.docker.compose.oneoff"] == "True" {
			continue
		}
		if c.State != container.StateRunning {
			continue
		}
		_ = cli.ContainerStop(ctx, c.ID, container.StopOptions{Timeout: intPtr(5)})
	}
	return nil
}

func intPtr(i int) *int { return &i }

// gateProject polls container health until all health-checked containers
// are healthy; on context expiry it returns the last observed state
// as a bad-request error so the caller can report what was sick.
// The project — not the dir basename — keys the gate (adopted
// checkouts, ADR 0041, whose dir name is almost never the project).
// Duplicate containers per service (a seeded original next to a
// compose-created -1) collapse to the newest: compose only
// manages its own, and an exited duplicate must not fail the
// gate while `up --remove-orphans` converges the project.
// A non-empty only restricts the gate (and the returned model)
// to those services — a scoped deploy (ADR 0043) must not fail
// on a sick sibling it never touched.
func gateProject(ctx context.Context, project string, cfg Config, only []string) (*Result, error) {
	cli, err := client.NewClientWithOpts(client.FromEnv)
	if err != nil {
		return nil, internal(fmt.Sprintf("docker client: %v", err))
	}
	defer func() { _ = cli.Close() }()

	for {
		svcs, err := listHealth(ctx, cli, project)
		if err != nil {
			return nil, internal(err.Error())
		}
		if len(only) > 0 {
			svcs = filterServices(svcs, only)
		}
		res := &Result{Stack: project, Services: svcs, Healthy: allHealthy(svcs)}
		if res.Healthy {
			return res, nil
		}
		select {
		case <-ctx.Done():
			res.Detail = "health gate timed out: " + unhealthyNames(svcs)
			return res, badRequest(res.Detail)
		case <-time.After(cfg.Poll):
		}
	}
}

func filterServices(svcs []Svc, only []string) []Svc {
	keep := make(map[string]bool, len(only))
	for _, s := range only {
		keep[s] = true
	}
	var out []Svc
	for _, s := range svcs {
		if keep[s.Name] {
			out = append(out, s)
		}
	}
	return out
}

func allHealthy(svcs []Svc) bool {
	if len(svcs) == 0 {
		return false
	}
	for _, s := range svcs {
		if !s.Running {
			return false
		}
		if s.HasHealth && s.Health != "healthy" {
			return false
		}
	}
	return true
}

// unhealthyNames names services that are not yet healthy.
func unhealthyNames(svcs []Svc) string {
	var out []string
	for _, s := range svcs {
		if !s.Running || (s.HasHealth && s.Health != "healthy") {
			out = append(out, fmt.Sprintf("%s(%s)", s.Name, s.Health))
		}
	}
	sort.Strings(out)
	return strings.Join(out, ", ")
}

// listHealth returns one Svc per compose service of the project,
// from daemon container summaries. Duplicate containers for one
// service (a seeded original next to a compose-created -1)
// collapse to the newest: compose only manages its own, and an
// exited duplicate must not fail the gate while
// `up --remove-orphans` converges the project.
func listHealth(ctx context.Context, cli *client.Client, project string) ([]Svc, error) {
	containers, err := cli.ContainerList(ctx, container.ListOptions{All: true})
	if err != nil {
		return nil, fmt.Errorf("list containers: %w", err)
	}
	newest := map[string]container.Summary{}
	for _, c := range containers {
		if c.Labels["com.docker.compose.project"] != project {
			continue
		}
		if c.Labels["com.docker.compose.oneoff"] == "True" {
			continue
		}
		svc := c.Labels["com.docker.compose.service"]
		if cur, ok := newest[svc]; !ok || c.Created > cur.Created {
			newest[svc] = c
		}
	}
	var svcs []Svc
	for svc, c := range newest {
		s := Svc{
			Name:    svc,
			Running: c.State == container.StateRunning,
		}
		if c.State == container.StateRunning {
			s.Health = "running"
			s.HasHealth = false
		}
		// Health status needs an inspect; summaries don't carry it.
		details, err := cli.ContainerInspect(ctx, c.ID)
		if err == nil && details.State != nil {
			if details.State.Health != nil {
				s.HasHealth = true
				s.Health = details.State.Health.Status
			}
		}
		svcs = append(svcs, s)
	}
	sort.Slice(svcs, func(i, j int) bool { return svcs[i].Name < svcs[j].Name })
	return svcs, nil
}

// Report is the JSON body of the deploy response.
func Report(r *Result) []byte {
	b, _ := json.Marshal(r)
	return b
}
