package backup

import (
	"context"
	"io"
	"os/exec"
)

// tar helpers for the D2 fake backend (real tar, host binary —
// the same mechanism fakeBackend uses).
func runTar(ctx context.Context, dir string, w io.Writer, _ string) error {
	cmd := exec.CommandContext(ctx, "tar", "-cf", "-", "-C", dir, ".")
	cmd.Stdout = w
	return cmd.Run()
}

func runTarIn(ctx context.Context, dir string, r io.Reader) error {
	cmd := exec.CommandContext(ctx, "tar", "-xf", "-", "-C", dir)
	cmd.Stdin = r
	return cmd.Run()
}
