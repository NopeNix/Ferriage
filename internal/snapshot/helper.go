package snapshot

import (
	"archive/tar"
	"context"
	"fmt"
	"io"
	"path/filepath"
	"strings"

	"github.com/docker/docker/api/types"
	"github.com/docker/docker/api/types/container"
	"github.com/docker/docker/api/types/image"
	"github.com/docker/docker/api/types/volume"
	"github.com/docker/docker/client"
)

func pullOptions() image.PullOptions { return image.PullOptions{} }

// BackendFor returns a Backend backed by the daemon at DOCKER_HOST.
func BackendFor() (Backend, func(), error) {
	cli, err := client.NewClientWithOpts(client.FromEnv)
	if err != nil {
		return nil, func() {}, fmt.Errorf("docker client: %w", err)
	}
	return &dockerBackend{cli: cli}, func() { _ = cli.Close() }, nil
}

type dockerBackend struct {
	cli *client.Client
}

func (d *dockerBackend) VolumeList(ctx context.Context, options volume.ListOptions) (volume.ListResponse, error) {
	return d.cli.VolumeList(ctx, options)
}

func (d *dockerBackend) VolumeInspect(ctx context.Context, volumeID string) (volume.Volume, error) {
	return d.cli.VolumeInspect(ctx, volumeID)
}

func (d *dockerBackend) VolumeCreate(ctx context.Context, options volume.CreateOptions) (volume.Volume, error) {
	return d.cli.VolumeCreate(ctx, options)
}

func (d *dockerBackend) VolumeRemove(ctx context.Context, volumeID string, force bool) error {
	return d.cli.VolumeRemove(ctx, volumeID, force)
}

// ListStackVolumes returns the daemon volume names mounted into
// the stack's containers. This is the discovery path for bare
// `docker volume create` volumes: they carry no compose project
// label, so VolumeList can never see them — only the containers
// that mount them know they belong to the stack (2026-11-24).
func (d *dockerBackend) ListStackVolumes(ctx context.Context, stack string) ([]string, error) {
	containers, err := d.cli.ContainerList(ctx, container.ListOptions{All: true})
	if err != nil {
		return nil, err
	}
	var out []string
	seen := map[string]bool{}
	// Pass 1: summaries carry labels, so project membership is
	// free. Pass 2: inspect only the stack's containers to
	// read their mounts.
	var ids []string
	for _, c := range containers {
		if c.Labels["com.docker.compose.project"] != stack {
			continue
		}
		ids = append(ids, c.ID)
	}
	for _, id := range ids {
		details, err := d.cli.ContainerInspect(ctx, id)
		if err != nil {
			continue // container vanished mid-scan; mounts are best-effort
		}
		for _, m := range details.Mounts {
			if m.Type != "volume" || m.Name == "" {
				continue
			}
			if seen[m.Name] {
				continue
			}
			seen[m.Name] = true
			out = append(out, m.Name)
		}
	}
	return out, nil
}

// ListServiceVolumes returns the daemon volume names mounted by
// each of the stack's services (WP-7 schedule §3.2 attribution
// seam): container inspect grouped by the
// com.docker.compose.service label — the same inspect pass
// ListStackVolumes already does, kept per-service. All:true,
// oneoff containers (com.docker.compose.oneoff=True, `docker
// compose run` transients — adopt.List rules) excluded. A volume
// shared by two services appears under both. Names are full
// daemon volume names; a service with no container contributes
// no entry (compose-model attribution is OUT v1, §3.2).
func (d *dockerBackend) ListServiceVolumes(ctx context.Context, stack string) (map[string][]string, error) {
	containers, err := d.cli.ContainerList(ctx, container.ListOptions{All: true})
	if err != nil {
		return nil, err
	}
	return groupServiceVolumes(ctx, containers, stack, d.cli.ContainerInspect), nil
}

// groupServiceVolumes is ListServiceVolumes' grouping core over an
// injected inspect (unit-testable without a daemon): project +
// oneoff filtering, service-label attribution, mount de-dup.
func groupServiceVolumes(ctx context.Context, containers []container.Summary, stack string, inspect func(context.Context, string) (container.InspectResponse, error)) map[string][]string {
	out := map[string][]string{}
	seen := map[string]map[string]bool{}
	for _, c := range containers {
		if c.Labels["com.docker.compose.project"] != stack {
			continue
		}
		if c.Labels["com.docker.compose.oneoff"] == "True" {
			continue
		}
		svc := c.Labels["com.docker.compose.service"]
		if svc == "" {
			continue
		}
		details, err := inspect(ctx, c.ID)
		if err != nil {
			continue // container vanished mid-scan; mounts are best-effort
		}
		if seen[svc] == nil {
			seen[svc] = map[string]bool{}
		}
		for _, m := range details.Mounts {
			if m.Type != "volume" || m.Name == "" {
				continue
			}
			if seen[svc][m.Name] {
				continue
			}
			seen[svc][m.Name] = true
			out[svc] = append(out[svc], m.Name)
		}
	}
	return out
}

// VolumeCopyOut copies the contents of the volume's mountpoint to w
// as a tar archive of volume-relative paths, via the daemon's
// CopyFromContainer API (a throwaway container with the volume
// bound at /vol).
func (d *dockerBackend) VolumeCopyOut(ctx context.Context, volumeName string, w io.Writer) error {
	id, err := d.sleepingContainer(ctx, helperImage, volumeName)
	if err != nil {
		return err
	}
	defer func() { _ = d.cli.ContainerRemove(ctx, id, container.RemoveOptions{Force: true}) }()
	rc, _, err := d.cli.CopyFromContainer(ctx, id, "/vol")
	if err != nil {
		return fmt.Errorf("copy volume %s: %w", volumeName, err)
	}
	defer func() { _ = rc.Close() }()
	return copyTarRebase(rc, w)
}

// VolumeCopyIn extracts the tar archive read from r into the volume,
// via the daemon's CopyToContainer API.
func (d *dockerBackend) VolumeCopyIn(ctx context.Context, volumeName string, r io.Reader) error {
	id, err := d.sleepingContainer(ctx, helperImage, volumeName)
	if err != nil {
		return err
	}
	defer func() { _ = d.cli.ContainerRemove(ctx, id, container.RemoveOptions{Force: true}) }()
	if err := d.cli.CopyToContainer(ctx, id, "/vol", r, container.CopyToContainerOptions{}); err != nil {
		return fmt.Errorf("copy into volume %s: %w", volumeName, err)
	}
	return nil
}

// sleepingContainer creates and starts a throwaway container with the
// volume bound at /vol, running `sleep infinity`, so the daemon's
// copy APIs have a container to operate on. The caller owns removal.
func (d *dockerBackend) sleepingContainer(ctx context.Context, image, volumeName string) (string, error) {
	if _, err := d.cli.ImageInspect(ctx, image); err != nil {
		rc, err := d.cli.ImagePull(ctx, image, pullOptions())
		if err != nil {
			return "", fmt.Errorf("pull %s: %w", image, err)
		}
		_, _ = io.Copy(io.Discard, rc)
		_ = rc.Close()
	}
	cfg := &container.Config{Image: image, Cmd: []string{"sleep", "infinity"}}
	host := &container.HostConfig{Binds: []string{volumeName + ":/vol"}, AutoRemove: true}
	created, err := d.cli.ContainerCreate(ctx, cfg, host, nil, nil, "")
	if err != nil {
		return "", fmt.Errorf("create helper container: %w", err)
	}
	id := created.ID
	if err := d.cli.ContainerStart(ctx, id, container.StartOptions{}); err != nil {
		_ = d.cli.ContainerRemove(ctx, id, container.RemoveOptions{Force: true})
		return "", fmt.Errorf("start helper container: %w", err)
	}
	return id, nil
}

// copyTarRebase re-emits a tar whose entries are rooted at the
// copied directory's base name (CopyFromContainer of /vol yields
// "vol/...") with volume-relative paths.
func copyTarRebase(r io.Reader, w io.Writer) error {
	tr := tar.NewReader(r)
	tw := tar.NewWriter(w)
	root := ""
	for {
		hdr, err := tr.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			_ = tw.Close()
			return fmt.Errorf("read volume archive: %w", err)
		}
		slashName := filepath.ToSlash(hdr.Name)
		name := strings.TrimPrefix(slashName, "./")
		if name == "" || name == "." {
			continue
		}
		if root == "" {
			if i := strings.Index(name, "/"); i >= 0 {
				root = name[:i]
			}
		}
		if root != "" && strings.HasPrefix(name, root+"/") {
			name = strings.TrimPrefix(name, root+"/")
		}
		nh := *hdr
		nh.Name = name
		if err := tw.WriteHeader(&nh); err != nil {
			_ = tw.Close()
			return fmt.Errorf("write %s: %w", name, err)
		}
		if hdr.Typeflag == tar.TypeReg {
			if _, err := io.Copy(tw, tr); err != nil {
				_ = tw.Close()
				return fmt.Errorf("copy %s: %w", name, err)
			}
		}
	}
	return tw.Close()
}

// VolumeSizes implements the backup volumeSizer seam (§2.2).
func (d *dockerBackend) VolumeSizes(ctx context.Context) (map[string]int64, error) {
	du, err := d.cli.DiskUsage(ctx, types.DiskUsageOptions{Types: []types.DiskUsageObject{types.VolumeObject}})
	if err != nil {
		return nil, err
	}
	out := map[string]int64{}
	for _, v := range du.Volumes {
		if v == nil || v.UsageData == nil {
			continue
		}
		out[v.Name] = v.UsageData.Size
	}
	return out, nil
}
