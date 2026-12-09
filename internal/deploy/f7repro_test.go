package deploy

import (
	"context"
	"fmt"
	"os"
	"testing"
	"time"
)

// TestF7ConflictRepro (session 172): a checkout whose
// project-name container was raw-run adopted (same name,
// compose labels, no config-hash) deploys healthy —
// DeployProject's conflict retry removes the unowned
// container and compose recreates it. Pre-fix this
// 500'd with the daemon Conflict. FERRIAGE_LIVE-gated
// (real daemon + docker CLI), like TestDeployLive;
// the fixture is provisioned by the tester harness.
func TestF7ConflictRepro(t *testing.T) {
	if os.Getenv("FERRIAGE_LIVE") == "" {
		t.Skip("set FERRIAGE_LIVE=1 against a real daemon + docker CLI")
	}
	res, err := DeployProject(context.Background(), "f7probe", "compose.yaml", "/tmp/f7repro", Config{
		Compose: "docker", Timeout: 30 * time.Second, Poll: 500 * time.Millisecond,
	})
	if err != nil {
		fmt.Printf("F7-REPRO-FAIL: %v\n", err)
		t.Errorf("deploy errored: %v", err)
		return
	}
	fmt.Printf("F7-REPRO-PASS: healthy=%v services=%+v\n", res.Healthy, res.Services)
	if !res.Healthy {
		t.Errorf("not healthy: %+v", res)
	}
}
