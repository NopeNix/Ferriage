package migrate

import "testing"

// F2 (session 170) — DG-11/13: snake-b/c/d are mesh-reachable via
// the snake chain but not pinned on deploy — POST /peer/mesh/migrate
// from deploy 400'd "is not in this peer's mesh config".
//
// NEEDS-ADR STOP (session 170): Validate accepting a routed-peer set
// is only half the fix. The orchestrator then direct-dials that peer
// (PeerClient HTTP to peer_id/URL, CarrierPeerClient QUIC to peer_id)
// — on a no-route topology that dial fails, and the blob-set path
// would need a relayed store (Iroh blob_fetch dials the source
// directly; no next-hop store relay exists in Go or in iroh/). A
// Validate-only change that turned the honest 400 into a job that
// fails at resolve-source would be a worse lie, so no product code
// ships here. This test records the FAIL-before shape: a routed peer
// is NOT currently accepted by Validate's configured-peers check.
// It is written against the current signature on purpose so the ADR
// follow-up turns it green by extending validation + next-hop
// forwarding for migration-class calls (incl. the streaming
// export/import twins) per ADR 0046.
func TestF2ValidateRoutedPeerCurrentlyRejected(t *testing.T) {
	configured := []string{"http://b:8080"}
	const farID = "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"

	if err := Validate([]Item{{Stack: "web", Peer: farID}}, "", configured, ""); err == nil {
		t.Error("routed source unexpectedly accepted (F2 fix already landed?)")
	} else {
		t.Logf("FAIL-before (expected): routed source rejected: %v", err)
	}
	if err := Validate([]Item{{Stack: "web"}}, farID, configured, ""); err == nil {
		t.Error("routed target unexpectedly accepted (F2 fix already landed?)")
	} else {
		t.Logf("FAIL-before (expected): routed target rejected: %v", err)
	}
}
