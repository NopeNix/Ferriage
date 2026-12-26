package snapshot

import (
	"context"
	"fmt"
	"testing"

	"github.com/docker/docker/api/types/container"
)

// TestGroupServiceVolumes pins the §3.2 attribution seam grouping:
// project filter, oneoff exclusion, shared volume under both
// services, non-volume mounts ignored, vanished inspect skipped.
func TestGroupServiceVolumes(t *testing.T) {
	mk := func(id, project, svc, oneoff string) container.Summary {
		return container.Summary{ID: id, Labels: map[string]string{
			"com.docker.compose.project": project,
			"com.docker.compose.service": svc,
			"com.docker.compose.oneoff":  oneoff,
		}}
	}
	containers := []container.Summary{
		mk("db1", "demo", "db", "False"),
		mk("cache1", "demo", "cache", "False"),
		mk("run1", "demo", "db", "True"), // oneoff: excluded
		mk("other1", "elsewhere", "db", "False"),
		mk("gone1", "demo", "worker", "False"),
		mk("nosvc", "demo", "", "False"),
	}
	mounts := map[string][]container.MountPoint{
		"db1": {
			{Type: "volume", Name: "demo_dbdata"},
			{Type: "volume", Name: "demo_shared"},
			{Type: "bind", Name: "/host/path"},
			{Type: "volume", Name: ""},
		},
		"cache1": {
			{Type: "volume", Name: "demo_shared"},
			{Type: "volume", Name: "demo_cachedata"},
		},
		"run1":   {{Type: "volume", Name: "demo_oneoffvol"}},
		"other1": {{Type: "volume", Name: "elsewhere_x"}},
		"nosvc":  {{Type: "volume", Name: "demo_nosvc"}},
	}
	out := groupServiceVolumes(context.Background(), containers, "demo",
		func(_ context.Context, id string) (container.InspectResponse, error) {
			if id == "gone1" {
				return container.InspectResponse{}, fmt.Errorf("no such container")
			}
			return container.InspectResponse{Mounts: mounts[id]}, nil
		})
	if got := out["db"]; len(got) != 2 || got[0] != "demo_dbdata" || got[1] != "demo_shared" {
		t.Fatalf("db volumes = %v, want [demo_dbdata demo_shared]", got)
	}
	if got := out["cache"]; len(got) != 2 || got[0] != "demo_shared" || got[1] != "demo_cachedata" {
		t.Fatalf("cache volumes = %v, want [demo_shared demo_cachedata]", got)
	}
	if _, ok := out["worker"]; ok {
		t.Fatal("worker (inspect vanished) must contribute no entry")
	}
	if len(out) != 2 {
		t.Fatalf("services = %v, want exactly db+cache (oneoff/other/nosvc excluded)", out)
	}
}
