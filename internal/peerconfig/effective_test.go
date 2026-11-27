package peerconfig

import "testing"

// WP-4 (ADR 0036): the effective dial set is
// (pin-in ∪ gossip) − pin-out, capped.

func TestEffectiveMergesPinInAndGossip(t *testing.T) {
	p, err := New(t.TempDir(), []string{"http://b:8080"}, "http://self:8080", selfID)
	if err != nil {
		t.Fatal(err)
	}
	g1 := "1111111122222222333333334444444455555555666666667777777788888888"
	g2 := "2222222233333333444444445555555566666666777777778888888899999999"
	got := p.Effective([]string{g2, g1}) // unsorted input
	if len(got) != 3 || got[0] != "http://b:8080" || got[1] != g1 || got[2] != g2 {
		t.Fatalf("effective = %v, want [pin-in, g1, g2] sorted", got)
	}
}

func TestEffectiveDropsExcluded(t *testing.T) {
	p, err := New(t.TempDir(), nil, "http://self:8080", selfID)
	if err != nil {
		t.Fatal(err)
	}
	excl := "1111111122222222333333334444444455555555666666667777777788888888"
	if _, err := p.SetConfig(PeerConfigUpdate{
		SyncPeers:     []string{},
		ExcludePeers:  []string{excl},
		MaxNeighbours: MaxPeers,
	}); err != nil {
		t.Fatal(err)
	}
	got := p.Effective([]string{excl})
	if len(got) != 0 {
		t.Fatalf("effective with excluded gossip = %v, want []", got)
	}
}

func TestEffectiveDropsSelfAndCaps(t *testing.T) {
	p, err := New(t.TempDir(), nil, "http://self:8080", selfID)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := p.SetConfig(PeerConfigUpdate{
		SyncPeers:     []string{},
		ExcludePeers:  []string{},
		MaxNeighbours: 2,
	}); err != nil {
		t.Fatal(err)
	}
	ids := []string{
		selfID, // self always dropped
		"1111111122222222333333334444444455555555666666667777777788888888",
		"2222222233333333444444445555555566666666777777778888888899999999",
		"33333333444444445555555566666666777777778888888899999999aaaaaaaa",
	}
	got := p.Effective(ids)
	if len(got) != 2 {
		t.Fatalf("effective capped = %v, want 2 (self dropped, cap 2)", got)
	}
}

func TestEffectivePinInSurvivesEmptyGossip(t *testing.T) {
	p, err := New(t.TempDir(), []string{"http://b:8080"}, "http://self:8080", selfID)
	if err != nil {
		t.Fatal(err)
	}
	if got := p.Effective(nil); len(got) != 1 || got[0] != "http://b:8080" {
		t.Fatalf("effective (no gossip) = %v, want pin-in only", got)
	}
}
