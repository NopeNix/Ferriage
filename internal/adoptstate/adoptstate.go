// Package adoptstate promotes a label-adopted stack into
// Ferriage state (ADR 0032): inventory the operator checkout,
// then copy its files verbatim into stacks/<name>/.
// Containers and volumes are never touched; the checkout is
// never written.
package adoptstate

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"

	"github.com/NopeNix/Ferriage/internal/adopt"
	"github.com/NopeNix/Ferriage/internal/api"
	"github.com/NopeNix/Ferriage/internal/state"
	"github.com/docker/docker/api/types/container"
	"github.com/docker/docker/client"
)

// maxFileBytes caps a single copied file (sync's blob cap).
const maxFileBytes = 64 << 20

type dockerClient interface {
	ContainerList(ctx context.Context, options container.ListOptions) ([]container.Summary, error)
	ContainerInspect(ctx context.Context, containerID string) (container.InspectResponse, error)
	CopyFromContainer(ctx context.Context, containerID, srcPath string) (io.ReadCloser, container.PathStat, error)
	Close() error
}

type lister interface {
	List(context.Context) ([]adopt.Stack, error)
}

type daemonLister struct{}

func (daemonLister) List(ctx context.Context) ([]adopt.Stack, error) {
	c, err := adopt.NewClient()
	if err != nil {
		return nil, err
	}
	defer func() { _ = c.Close() }()
	return adopt.List(ctx, c)
}

func newClient() (dockerClient, error) {
	return client.NewClientWithOpts(client.FromEnv)
}

// findStack resolves an adopted stack by name via the lister.
func findStack(ctx context.Context, l lister, name string) (*adopt.Stack, error) {
	stacks, err := l.List(ctx)
	if err != nil {
		return nil, err
	}
	for i := range stacks {
		if stacks[i].Name == name {
			return &stacks[i], nil
		}
	}
	return nil, nil
}

// readLabelled reads the labelled compose file, in order:
// same-filesystem, then /host-root, then daemon
// CopyFromContainer, then the host-mediated HostRead
// (a one-shot `docker run` with `/:/host:ro`) for checkouts
// outside the /host-root mount, e.g. /tmp/… (ADR 0022 order
// plus the socket-only fallback).
func readLabelled(ctx context.Context, c dockerClient, s *adopt.Stack) ([]byte, string, error) {
	path := s.ComposeFile
	existed := false
	if data, err := os.ReadFile(path); err == nil {
		return data, path, nil
	} else if adoptstateLocalExisted(path, err) {
		existed = true
	}
	if data, ok, ex := readHostRootClassified(path); ok {
		return data, path, nil
	} else if ex {
		existed = true
	}
	if c != nil {
		for _, svc := range s.Services {
			if data, ok := copyFrom(ctx, c, svc.Container, path); ok {
				return data, path, nil
			}
		}
	}
	if data, ok := adopt.HostRead(ctx, path, maxFileBytes); ok {
		return data, path, nil
	}
	// WP-7 §3.1 reason-aware tail (status stays 400; daemon
	// copy never contributes, same aggregation as adopt).
	miss := adopt.ComposeMissUnknown
	if exists, probed := adopt.HostReadProbe(ctx, path); probed && exists {
		miss = adopt.ComposeMissNotAccessible
	} else if existed {
		miss = adopt.ComposeMissNotAccessible
	} else if probed && !exists {
		miss = adopt.ComposeMissNotPresent
	}
	switch miss {
	case adopt.ComposeMissNotPresent:
		return nil, path, fmt.Errorf("compose file %s is not present on this host — restore the checkout file at that path first, then adopt — or import a snapshot instead, or migrate the stack from pasted compose contents", path)
	case adopt.ComposeMissNotAccessible:
		return nil, path, fmt.Errorf("compose file %s is present on this host but the Ferriage peer there can't read it — fix its permissions first, then adopt — or import a snapshot instead, or migrate the stack from pasted compose contents", path)
	}
	return nil, path, fmt.Errorf("compose file %s is not readable — restore the checkout file on this host first, then adopt — or import a snapshot instead", path)
}

// adoptstateLocalExisted mirrors the adopt/compose copies
// (WP-7 §3.1): stat ok or a non-ENOENT read error proves it.
func adoptstateLocalExisted(path string, readErr error) bool {
	if readErr != nil && !os.IsNotExist(readErr) {
		return true
	}
	if _, err := os.Stat(path); err == nil {
		return true
	}
	return false
}

func copyFrom(ctx context.Context, c dockerClient, containerID, srcPath string) ([]byte, bool) {
	rc, _, err := c.CopyFromContainer(ctx, containerID, srcPath)
	if err != nil {
		return nil, false
	}
	defer func() { _ = rc.Close() }()
	buf := &bytes.Buffer{}
	if _, err := buf.ReadFrom(rc); err != nil {
		return nil, false
	}
	// CopyFromContainer returns a tar; extract the single file.
	// Simple approach: if tar, parse; else raw bytes.
	data := buf.Bytes()
	if len(data) > 0 && (data[0] == 0 || isTar(data)) {
		if out, ok := extractTar(data); ok {
			return out, true
		}
		return nil, false
	}
	return data, true
}

func isTar(b []byte) bool {
	if len(b) < 262 {
		return false
	}
	return string(b[257:262]) == "ustar"
}

func extractTar(b []byte) ([]byte, bool) {
	// Minimal tar walk using stdlib via archive/tar would be
	// cleaner; use it here.
	return extractTarStd(b)
}

// readHostRootClassified adds existed (WP-7 §3.1).
func readHostRootClassified(path string) ([]byte, bool, bool) {
	existed := false
	for suffix := path; suffix != "/" && suffix != "." && suffix != ""; {
		joined := filepath.Join("/host-root", suffix)
		if data, err := os.ReadFile(joined); err == nil {
			return data, true, false
		} else if adoptstateLocalExisted(joined, err) {
			existed = true
		}
		suffix = strings.TrimPrefix(suffix, "/")
		if i := strings.Index(suffix, "/"); i >= 0 {
			suffix = suffix[i+1:]
		} else {
			break
		}
	}
	return nil, false, existed
}

// workingDir resolves the checkout dir for a stack: the label's
// working_dir, mapped through /host-root when needed.
func workingDir(s *adopt.Stack) string {
	if s.WorkingDir != "" {
		if _, err := os.Stat(s.WorkingDir); err == nil {
			return s.WorkingDir
		}
		if p, ok := hostRootPath(s.WorkingDir); ok {
			return p
		}
		return s.WorkingDir
	}
	if s.ComposeFile != "" {
		return filepath.Dir(s.ComposeFile)
	}
	return ""
}

func hostRootPath(path string) (string, bool) {
	for suffix := path; suffix != "/" && suffix != "." && suffix != ""; {
		joined := filepath.Join("/host-root", suffix)
		if st, err := os.Stat(joined); err == nil && st.IsDir() {
			return joined, true
		}
		suffix = strings.TrimPrefix(suffix, "/")
		if i := strings.Index(suffix, "/"); i >= 0 {
			suffix = suffix[i+1:]
		} else {
			break
		}
	}
	return "", false
}

// composeSourceDir returns the directory the compose file was
// read from (for sibling discovery), or "" when unknown.
func composeSourceDir(s *adopt.Stack) string {
	if s.WorkingDir != "" {
		if _, err := os.Stat(s.WorkingDir); err == nil {
			return s.WorkingDir
		}
		if p, ok := hostRootPath(s.WorkingDir); ok {
			return p
		}
	}
	if s.ComposeFile != "" {
		dir := filepath.Dir(s.ComposeFile)
		if _, err := os.Stat(dir); err == nil {
			return dir
		}
		if p, ok := hostRootPath(dir); ok {
			return p
		}
	}
	return ""
}

// sanitizeRel walks the checkout and returns inventory entries.
// Symlinks are skipped (reported), .git is ignored.
func inventoryDir(root string) ([]api.AdoptPlanFile, []string, error) {
	var files []api.AdoptPlanFile
	var warnings []string
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(root, path)
		if err != nil {
			return err
		}
		rel = filepath.ToSlash(rel)
		if rel == "." {
			return nil
		}
		if rel == ".git" || strings.HasPrefix(rel, ".git/") {
			files = append(files, api.AdoptPlanFile{Path: rel, Action: "ignored", Reason: ".git is not copied"})
			if d.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		if d.Type()&fs.ModeSymlink != 0 {
			files = append(files, api.AdoptPlanFile{Path: rel, Action: "skipped", Reason: "symlink is not copied"})
			return nil
		}
		if d.IsDir() {
			return nil
		}
		info, err := d.Info()
		if err != nil {
			return err
		}
		if info.Size() > maxFileBytes {
			files = append(files, api.AdoptPlanFile{Path: rel, Bytes: info.Size(), Action: "skipped", Reason: "file exceeds 64MiB sync cap"})
			warnings = append(warnings, rel+": skipped (exceeds 64MiB sync cap)")
			return nil
		}
		files = append(files, api.AdoptPlanFile{Path: rel, Bytes: info.Size(), Action: "will_copy"})
		return nil
	})
	if err != nil {
		return nil, nil, err
	}
	sort.Slice(files, func(i, j int) bool { return files[i].Path < files[j].Path })
	return files, warnings, nil
}

func isEnvFile(rel string) bool {
	base := filepath.Base(rel)
	return base == ".env" || strings.HasSuffix(base, ".env")
}

// renderModel runs `docker compose config --format json` in dir
// and returns the parsed model plus stderr tail on failure.
// The output is used for classification only, never persisted.
func renderModel(ctx context.Context, dir string, composeFile string) (map[string]any, string, error) {
	// -f with the labelled file keeps multi-file/-p semantics
	// identical to the operator's own invocation. When the
	// labelled path is not on this filesystem (host-root
	// mount), pass just the basename — Dir is the resolved dir.
	f := composeFile
	if _, err := os.Stat(f); err != nil && dir != "" {
		f = filepath.Base(composeFile)
	}
	args := []string{"compose"}
	if f != "" {
		args = append(args, "-f", f)
	}
	args = append(args, "config", "--format", "json")
	cmd := exec.CommandContext(ctx, "docker", args...)
	if dir != "" {
		cmd.Dir = dir
	}
	var out, errb bytes.Buffer
	cmd.Stdout = &out
	cmd.Stderr = &errb
	if err := cmd.Run(); err != nil {
		tail := strings.TrimSpace(errb.String())
		if len(tail) > 500 {
			tail = tail[len(tail)-500:]
		}
		return nil, tail, err
	}
	var model map[string]any
	if err := json.Unmarshal(out.Bytes(), &model); err != nil {
		return nil, "", err
	}
	return model, "", nil
}

// classifyModel fills binds/volumes/secrets from the rendered model.
func classifyModel(model map[string]any, root string, plan *api.AdoptPlan) {
	services, _ := model["services"].(map[string]any)
	for svcName, raw := range services {
		svc, _ := raw.(map[string]any)
		if svc == nil {
			continue
		}
		vols, _ := svc["volumes"].([]any)
		for _, v := range vols {
			vm, _ := v.(map[string]any)
			if vm == nil {
				continue
			}
			typ, _ := vm["type"].(string)
			src, _ := vm["source"].(string)
			if typ == "volume" {
				plan.NamedVolumes = append(plan.NamedVolumes, src)
				continue
			}
			if typ == "bind" {
				portable := true
				reason := ""
				if root != "" && !filepath.IsAbs(src) {
					// Relative bind: resolved against the
					// working dir — portable by construction.
				} else if root != "" {
					abs := filepath.Clean(src)
					rel, err := filepath.Rel(root, abs)
					if err != nil || strings.HasPrefix(rel, "..") {
						portable = false
						reason = "bind source is outside the working dir — other peers will lack this host path"
					}
				}
				plan.BindMounts = append(plan.BindMounts, api.AdoptPlanBind{
					Service: svcName, Source: src, Portable: portable, Reason: reason,
				})
				if !portable {
					plan.Warnings = append(plan.Warnings, fmt.Sprintf("bind mount %s (%s) is outside the working dir", src, svcName))
				}
			}
		}
		envs, _ := svc["env_file"].([]any)
		for _, e := range envs {
			em, _ := e.(map[string]any)
			if em == nil {
				continue
			}
			if p, _ := em["path"].(string); p != "" {
				plan.EnvFiles = append(plan.EnvFiles, filepath.Base(p))
			}
		}
	}
	// Top-level secrets/configs with file: refs.
	for _, key := range []string{"secrets", "configs"} {
		m, _ := model[key].(map[string]any)
		for _, raw := range m {
			mm, _ := raw.(map[string]any)
			if mm == nil {
				continue
			}
			if f, _ := mm["file"].(string); f != "" {
				inside := root == "" || func() bool {
					abs := filepath.Clean(f)
					rel, err := filepath.Rel(root, abs)
					return err == nil && !strings.HasPrefix(rel, "..")
				}()
				if inside {
					plan.SecretFiles = append(plan.SecretFiles, f)
				} else {
					plan.Warnings = append(plan.Warnings, fmt.Sprintf("%s file %s is outside the working dir and will not be copied", key, f))
				}
			}
		}
	}
	sort.Strings(plan.NamedVolumes)
	sort.Strings(plan.EnvFiles)
	sort.Strings(plan.SecretFiles)
	sort.Slice(plan.BindMounts, func(i, j int) bool {
		if plan.BindMounts[i].Service == plan.BindMounts[j].Service {
			return plan.BindMounts[i].Source < plan.BindMounts[j].Source
		}
		return plan.BindMounts[i].Service < plan.BindMounts[j].Service
	})
	plan.NamedVolumes = unique(plan.NamedVolumes)
	plan.EnvFiles = unique(plan.EnvFiles)
	plan.SecretFiles = unique(plan.SecretFiles)
}

func unique(in []string) []string {
	if len(in) == 0 {
		return nil
	}
	var out []string
	prev := ""
	for i, s := range in {
		if i == 0 || s != prev {
			out = append(out, s)
			prev = s
		}
	}
	return out
}

// plan builds the inventory. test seams: lister, client, render.
var (
	planLister lister                       = daemonLister{}
	planClient func() (dockerClient, error) = newClient
	planRender                              = renderModel
	planRoot                                = composeSourceDir
)

// Plan returns the adopt inventory for an adopted stack.
// (name must be label-adopted; state stacks return an error.)
func Plan(ctx context.Context, stateDir, name string) (*api.AdoptPlan, error) {
	if state.IsKnownStack(stateDir, name) {
		return nil, fmt.Errorf("stack %q is already Ferriage-managed", name)
	}
	s, err := findStack(ctx, planLister, name)
	if err != nil {
		return nil, err
	}
	if s == nil {
		return nil, fmt.Errorf("stack %q not found", name)
	}
	var c dockerClient
	if cli, err := planClient(); err == nil {
		c = cli
		defer func() { _ = c.Close() }()
	}
	content, labelPath, err := readLabelled(ctx, c, s)
	if err != nil {
		return nil, err
	}
	_ = content
	plan := &api.AdoptPlan{
		Stack:       name,
		WorkingDir:  workingDir(s),
		ComposeFile: filepath.Base(labelPath),
		RenderOK:    true,
	}
	root := planRoot(s)
	if root != "" {
		files, warnings, err := inventoryDir(root)
		if err != nil {
			return nil, err
		}
		plan.Files = files
		plan.Warnings = append(plan.Warnings, warnings...)
		for _, f := range files {
			if f.Action == "will_copy" && isEnvFile(f.Path) {
				plan.EnvFiles = append(plan.EnvFiles, f.Path)
			}
		}
	} else {
		plan.Warnings = append(plan.Warnings, "working dir is not reachable from this peer — only the compose file will be copied")
	}
	model, stderrTail, err := planRender(ctx, root, labelPath)
	if err != nil {
		plan.RenderOK = false
		plan.RenderError = stderrTail
		if stderrTail != "" {
			plan.Warnings = append(plan.Warnings, "compose render failed: "+stderrTail)
		} else {
			plan.Warnings = append(plan.Warnings, "compose render failed — classified from files only")
		}
	} else {
		classifyModel(model, root, plan)
	}
	if len(plan.Files) == 0 {
		plan.Files = []api.AdoptPlanFile{}
	}
	for _, ef := range plan.EnvFiles {
		plan.Warnings = append(plan.Warnings, "env file "+ef+" contains secrets — it will sync to all mesh peers")
	}
	return plan, nil
}

// Adopt copies the inventoried files into stacks/<name>/.
func Adopt(ctx context.Context, stateDir, name string) (*api.AdoptStateResponse, error) {
	plan, err := Plan(ctx, stateDir, name)
	if err != nil {
		return nil, err
	}
	s, err := findStack(ctx, planLister, name)
	if err != nil {
		return nil, err
	}
	root := planRoot(s)
	stackDir := filepath.Join(stateDir, name)
	tmpDir := filepath.Join(stateDir, ".adopt-"+name)
	if err := os.MkdirAll(tmpDir, 0o755); err != nil {
		return nil, err
	}
	defer func() { _ = os.RemoveAll(tmpDir) }()

	var copied []string
	// Compose file first, renamed to compose.yaml.
	var c dockerClient
	if cli, err := planClient(); err == nil {
		c = cli
		defer func() { _ = c.Close() }()
	}
	content, _, err := readLabelled(ctx, c, s)
	if err != nil {
		return nil, err
	}
	if err := os.WriteFile(filepath.Join(tmpDir, "compose.yaml"), content, 0o644); err != nil {
		return nil, err
	}
	copied = append(copied, "compose.yaml")
	// Siblings from the working dir.
	if root != "" {
		for _, f := range plan.Files {
			if f.Action != "will_copy" || f.Path == plan.ComposeFile {
				continue
			}
			src := filepath.Join(root, filepath.FromSlash(f.Path))
			dst := filepath.Join(tmpDir, filepath.FromSlash(f.Path))
			if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
				return nil, err
			}
			data, err := os.ReadFile(src)
			if err != nil {
				return nil, fmt.Errorf("copy %s: %w", f.Path, err)
			}
			if err := os.WriteFile(dst, data, 0o644); err != nil {
				return nil, err
			}
			copied = append(copied, f.Path)
		}
	}
	if err := os.Rename(tmpDir, stackDir); err != nil {
		// Existing state dir / cross-device: merge then drop tmp.
		if _, statErr := os.Stat(stackDir); statErr == nil {
			if err := mergeDir(tmpDir, stackDir); err != nil {
				return nil, err
			}
			_ = os.RemoveAll(tmpDir)
		} else {
			return nil, err
		}
	}
	sort.Strings(copied)
	return &api.AdoptStateResponse{Stack: name, Files: copied, Warnings: plan.Warnings}, nil
}

func mergeDir(src, dst string) error {
	return filepath.WalkDir(src, func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		rel, err := filepath.Rel(src, path)
		if err != nil {
			return err
		}
		target := filepath.Join(dst, rel)
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		if existing, err := os.ReadFile(target); err == nil && bytes.Equal(existing, data) {
			return nil
		}
		if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
			return err
		}
		return os.WriteFile(target, data, 0o644)
	})
}
