package onboard

import (
	"context"
	"net/http"
	"strings"
	"time"
)

// RemoveRequest is one host-removal operation (ADR 0016).
// Same key-only SSH auth as onboarding; PeerURL is the
// removed peer's URL as this peer has it in its sync
// list (for the mesh unlink); Backup requests a node
// restic backup on the host peer before teardown.
type RemoveRequest struct {
	Address    string `json:"address"`
	User       string `json:"user,omitempty"`
	PrivateKey string `json:"private_key"`
	PeerURL    string `json:"peer_url,omitempty"`
	Backup     bool   `json:"backup,omitempty"`
}

// RemoveResult is the outcome of a removal operation.
type RemoveResult struct {
	Address    string `json:"address"`
	Removed    bool   `json:"removed"`
	BackupDone bool   `json:"backup_done,omitempty"`
	VolumeKept bool   `json:"volume_kept"`
	Unlinked   bool   `json:"unlinked,omitempty"`
	Steps      []Step `json:"steps"`
}

// Validate checks the request before any network contact.
// Reuses the same address/user/key rules as onboarding.
func (r *RemoveRequest) Validate() error {
	req := Request{Address: r.Address, User: r.User, PrivateKey: r.PrivateKey, Port: 8080,
		Image: "nopenix/ferriage:latest"}
	if err := req.Validate(); err != nil {
		return err
	}
	r.User = req.User
	return nil
}

// unlinker drops one URL from the operator peer's live
// sync-peer list (the "remove from mesh" half, ADR 0016).
type unlinker interface {
	Remove(peerURL string) (bool, error)
}

// Remove runs the removal flow and returns the result.
// The dial seam exists for tests; production passes nil.
// dirOverride exists for tests only (empty in prod).
func Remove(ctx context.Context, req *RemoveRequest, stateDir string, cfg unlinker,
	dial func(context.Context, *Request, string) (Runner, error), dirOverride string) (*RemoveResult, error) {
	if err := req.Validate(); err != nil {
		return nil, err
	}
	res := &RemoveResult{Address: req.Address, VolumeKept: true, Steps: []Step{}}
	step := func(name string, ok bool, detail string) {
		res.Steps = append(res.Steps, Step{Name: name, OK: ok, Detail: detail})
	}
	if dial == nil {
		dial = func(ctx context.Context, r *Request, sd string) (Runner, error) {
			return Dial(ctx, r, sd)
		}
	}
	req2 := &Request{Address: req.Address, User: req.User, PrivateKey: req.PrivateKey, Port: 8080}
	c, err := dial(ctx, req2, stateDir)
	if err != nil {
		return nil, err
	}
	defer func() { _ = c.Close() }()
	step("ssh", true, "connected as "+req.User+"@"+req.Address)

	hostDir := dirOverride
	if hostDir == "" {
		hostDir = "/opt/ferriage"
		if out, err := c.Exec(ctx, "id -u"); err == nil && strings.TrimSpace(out) != "0" {
			if home, err2 := c.Exec(ctx, "eval echo ~$USER"); err2 == nil {
				hostDir = strings.TrimSpace(home) + "/ferriage"
			}
		}
	}

	if req.Backup {
		if err := backupOnHost(ctx, c, hostDir); err != nil {
			step("backup", false, err.Error())
			return res, upstream("pre-remove backup failed, aborting removal: %v", err)
		}
		res.BackupDone = true
		step("backup", true, "node backup in host restic repo (volume kept)")
	}

	if _, err := c.Exec(ctx, "cd "+shellQuote(hostDir)+" && docker compose down 2>&1"); err != nil {
		step("compose-down", false, err.Error())
		return res, upstream("docker compose down: %v", err)
	}
	res.Removed = true
	step("compose-down", true, "ferriage_state volume kept")

	// verify-down: the host peer must no longer answer
	// its healthz. A host that never answered is
	// reported, never failed (ADR 0016).
	if down := waitDown(ctx, req.Address, 8080); down {
		step("verify-down", true, "peer port no longer answers")
	} else {
		step("verify-down", true, "peer port still answers (host may need a manual check)")
	}

	if req.PeerURL != "" && cfg != nil {
		changed, err := cfg.Remove(req.PeerURL)
		if err != nil {
			step("config-drop", false, err.Error())
			return res, upstream("mesh unlink: %v", err)
		}
		if changed {
			res.Unlinked = true
			step("config-drop", true, req.PeerURL+" dropped from this peer's sync list")
		} else {
			step("config-drop", true, req.PeerURL+" was not in this peer's sync list")
		}
	}
	return res, nil
}

// backupOnHost runs a node backup inside the host peer
// through its own API (curl is in the peer image). The
// snapshot lands in the host peer's restic repo on the
// kept volume, so it survives the teardown and is
// restorable by re-onboarding the host. Failures abort
// removal (ADR 0016): never destroy without the backup
// the operator asked for.
func backupOnHost(ctx context.Context, c Runner, hostDir string) error {
	// Container name is not a contract (compose project
	// naming); find the peer container by the ferriage
	// image label instead of guessing a name.
	out, err := c.Exec(ctx, "docker ps --format '{{.Names}} {{.Image}}' 2>/dev/null | grep 'ferriage' | head -1")
	if err != nil {
		return err
	}
	name := strings.Fields(strings.TrimSpace(out))
	if len(name) == 0 {
		return upstream("no ferriage peer container found on host")
	}
	// shellQuote the container name; body is fixed JSON.
	run := "docker exec " + shellQuote(name[0]) +
		" curl -fsS -X POST http://localhost:8080/backup/run -H 'Content-Type: application/json' -d '{\"stack\":\"\"}'"
	resp, err := c.Exec(ctx, run)
	if err != nil {
		return upstream("backup run: %v: %s", err, strings.TrimSpace(resp))
	}
	// The handler answers 200 with {"snapshot": "..."} on
	// success; anything else is a failure (restic not
	// configured surfaces as a non-200 from the peer).
	if !strings.Contains(resp, "\"snapshot\"") {
		return upstream("backup did not return a snapshot: %s", strings.TrimSpace(resp))
	}
	return nil
}

// waitDown polls the host peer's /healthz until it stops
// answering (or the deadline passes). Best-effort: see
// the verify-down step.
func waitDown(ctx context.Context, host string, port int) bool {
	deadline := time.Now().Add(30 * time.Second)
	url := "http://" + hostForURL(host) + ":" + itoa(port) + "/healthz"
	client := &http.Client{Timeout: 3 * time.Second}
	for {
		if time.Now().After(deadline) {
			return false
		}
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
		if err != nil {
			return true
		}
		resp, err := client.Do(req)
		if err != nil {
			return true
		}
		_ = resp.Body.Close()
		select {
		case <-ctx.Done():
			return true
		case <-time.After(2 * time.Second):
		}
	}
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	var b []byte
	for n > 0 {
		b = append([]byte{byte('0' + n%10)}, b...)
		n /= 10
	}
	return string(b)
}
