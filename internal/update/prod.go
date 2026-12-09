package update

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"github.com/NopeNix/Ferriage/internal/adopt"
	"github.com/NopeNix/Ferriage/internal/deploy"
	"github.com/NopeNix/Ferriage/internal/snapshot"
)

// prodPeers adapts adopt.List onto PeerLister.
type prodPeers struct{}

func (prodPeers) List(ctx context.Context) ([]adoptedStack, error) {
	cli, err := adopt.NewClient()
	if err != nil {
		return nil, err
	}
	defer func() { _ = cli.Close() }()
	stacks, err := adopt.List(ctx, cli)
	if err != nil {
		return nil, err
	}
	out := make([]adoptedStack, 0, len(stacks))
	for _, s := range stacks {
		a := adoptedStack{Name: s.Name, WorkingDir: s.WorkingDir, ComposeFile: s.ComposeFile}
		for _, svc := range s.Services {
			if svc.Image == "" {
				continue
			}
			a.Services = append(a.Services, adoptedService{Name: svc.Name, Image: svc.Image})
		}
		out = append(out, a)
	}
	return out, nil
}

// prodUpdater implements DeployAndSnapshot with the real snapshot
// and deploy packages.
type prodUpdater struct {
	StateDir string
	PeerID   string
	// Lister overrides the adopted listing (tests); nil =
	// the daemon via prodPeers. Deploy resolves an
	// adopted stack's checkout through it.
	Lister func(context.Context) ([]adoptedStack, error)
}

// checkoutDir resolves an adopted stack's checkout
// directory (ADR 0041): the label working_dir through
// /host-root (peer container) else same-fs, requiring the
// compose file to exist there. False = not adopted or
// unreachable — the caller keeps the state-dir path.
// Mirrors deploy.Handler.adoptedDir, without importing
// the deploy handler (this package only needs the dir).
func checkoutDir(ctx context.Context, list func(context.Context) ([]adoptedStack, error), stack string) (string, string, bool) {
	if list == nil {
		list = prodPeers{}.List
	}
	stacks, err := list(ctx)
	if err != nil {
		return "", "", false
	}
	var s *adoptedStack
	for i := range stacks {
		if stacks[i].Name == stack {
			s = &stacks[i]
			break
		}
	}
	if s == nil {
		return "", "", false
	}
	file := "compose.yaml"
	if s.ComposeFile != "" {
		file = filepath.Base(s.ComposeFile)
	}
	candidates := []string{}
	if s.WorkingDir != "" {
		candidates = append(candidates, s.WorkingDir)
		if p, ok := adopt.HostRootPath(s.WorkingDir); ok {
			candidates = append(candidates, p)
		}
	}
	if s.ComposeFile != "" {
		dir := filepath.Dir(s.ComposeFile)
		candidates = append(candidates, dir)
		if p, ok := adopt.HostRootPath(dir); ok {
			candidates = append(candidates, p)
		}
	}
	for _, dir := range candidates {
		if st, err := os.Stat(dir); err == nil && st.IsDir() {
			if _, err := os.Stat(filepath.Join(dir, file)); err == nil {
				return dir, file, true
			}
		}
	}
	return "", "", false
}

func isAdopted(ctx context.Context, list func(context.Context) ([]adoptedStack, error), stack string) bool {
	if list == nil {
		list = prodPeers{}.List
	}
	stacks, err := list(ctx)
	if err != nil {
		return false
	}
	for _, s := range stacks {
		if s.Name == stack {
			return true
		}
	}
	return false
}

func (p *prodUpdater) Snapshot(ctx context.Context, stack string) (string, error) {
	// Adopted stacks have no state dir to archive (session
	// 104 #7): the snapshot-before-update gate does not apply
	// — the containers still hold the live config, and the
	// update itself is the daemon-direct recreate. State
	// stacks keep the real snapshot.
	if _, err := os.Stat(filepath.Join(p.StateDir, stack, "compose.yaml")); err != nil {
		return "", nil
	}
	backend, done, err := snapshot.BackendFor()
	if err != nil {
		return "", err
	}
	defer done()
	dir := filepath.Join(p.StateDir, ".ferriage", "snapshots", stack)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", fmt.Errorf("snapshot dir: %w", err)
	}
	name := time.Now().UTC().Format("20060102T150405Z") + ".tar.gz"
	path := filepath.Join(dir, name)
	f, err := os.Create(path)
	if err != nil {
		return "", fmt.Errorf("snapshot file: %w", err)
	}
	defer func() { _ = f.Close() }()
	if err := snapshot.Export(ctx, f, p.StateDir, stack, p.PeerID, backend); err != nil {
		_ = os.Remove(path)
		return "", err
	}
	return filepath.Join("snapshots", stack, name), nil
}

// Deploy runs the deploy flow for a stack (ADR 0041,
// resolution order like deploy.Handler.composeRun):
// state dir first; an adopted stack deploys from its
// checkout (label working_dir / /host-root), never
// from the state dir — the pre-172 code unconditionally
// joined StateDir+stack, so run_update on an adopted
// stack died `chdir /stacks/<name>: no such file`
// (WP-7 DG-24, F9). An adopted stack whose checkout is
// unreachable answers (false, detail, nil) honestly
// rather than dying on a bogus chdir.
func (p *prodUpdater) Deploy(ctx context.Context, stack string) (bool, string, error) {
	stackDir := filepath.Join(p.StateDir, stack)
	var res *deploy.Result
	var err error
	if _, serr := os.Stat(filepath.Join(stackDir, "compose.yaml")); serr == nil {
		res, err = deploy.Deploy(ctx, stackDir, deploy.DefaultConfig())
	} else if dir, file, ok := checkoutDir(ctx, p.Lister, stack); ok {
		res, err = deploy.DeployProject(ctx, stack, file, dir, deploy.DefaultConfig())
	} else if isAdopted(ctx, p.Lister, stack) {
		return false, "stack \"" + stack + "\" is adopted only and its checkout is not reachable on this host — adopt it into Ferriage first (POST /stacks/" + stack + "/adopt-state) or restore the checkout", nil
	} else {
		res, err = deploy.Deploy(ctx, stackDir, deploy.DefaultConfig())
	}
	if err != nil {
		if res != nil {
			return false, res.Detail, err
		}
		return false, "", err
	}
	if res == nil {
		return false, "no result", nil
	}
	return res.Healthy, res.Detail, nil
}

// NewProdManager builds the production Manager: real adopt,
// digest, snapshot, and deploy backends. Audit and Notifier are
// wired by the caller (cmd/peer) via SetNotifier/SetAudit so
// this package never imports the audit/notify implementations.
func NewProdManager(stateDir string, cfg Config, peerID string) (*Manager, error) {
	checker, err := NewDockerChecker()
	if err != nil {
		return nil, err
	}
	m := NewManager(stateDir, cfg, prodPeers{}, checker, &prodUpdater{StateDir: stateDir, PeerID: peerID}, nil, nil)
	return m, nil
}

// SetNotifier wires the notifier (nil-safe).
func (m *Manager) SetNotifier(n Notifier) { m.Notifier = n }

// SetAudit wires the audit sink (nil-safe).
func (m *Manager) SetAudit(a AuditSink) { m.Audit = a }

// parseDur is a tiny wrapper so handler.go can share the
// duration parse without exporting time.
func parseDur(s string) (time.Duration, error) { return time.ParseDuration(s) }

func readDirNames(dir string) ([]string, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, err
	}
	var names []string
	for _, e := range entries {
		if e.IsDir() {
			names = append(names, e.Name())
		}
	}
	return names, nil
}

func nowUTC() time.Time { return time.Now() }
