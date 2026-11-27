package peerconfig

import "testing"

// Lock 2 (ADR 0036): gossip is announcement-only.
// A peer that merely announces — including a
// stranger on a different namespace — is never
// dialed. The Go-side enforcement: gossip
// presence is *only* a dial candidate; a
// foreign id that the operator pins out (or that
// never survives Effective) is never dialed.
// This test pins the wire rule: Effective with
// an exclude entry drops the foreign gossip id.

func TestStrangerAnnounceNeverDialed(t *testing.T) {
	p, err := New(t.TempDir(), []string{"http://seed:8080"}, "http://self:8080", selfID)
	if err != nil {
		t.Fatal(err)
	}
	// A stranger announces in the room (gossip).
	stranger := "9999999988888888777777776666666655555555444444443333333322222222"
	if _, err := p.SetConfig(PeerConfigUpdate{
		SyncPeers:     []string{"http://seed:8080"},
		ExcludePeers:  []string{stranger},
		MaxNeighbours: MaxPeers,
	}); err != nil {
		t.Fatal(err)
	}
	got := p.Effective([]string{stranger})
	for _, s := range got {
		if s == stranger {
			t.Fatalf("stranger %s dialed despite pin-out: %v", stranger, got)
		}
	}
	if len(got) != 1 || got[0] != "http://seed:8080" {
		t.Fatalf("effective = %v, want seed only", got)
	}
}
