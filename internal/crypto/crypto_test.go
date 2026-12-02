package crypto

import (
	"testing"
	"time"
)

func TestInviteAndReceiptSignVerify(t *testing.T) {
	hubPub, hubPriv, err := EnsureKeyPair(t.TempDir())
	if err != nil {
		t.Fatalf("EnsureKeyPair hub: %v", err)
	}
	nodePub, nodePriv, err := EnsureKeyPair(t.TempDir())
	if err != nil {
		t.Fatalf("EnsureKeyPair node: %v", err)
	}

	now := time.Now().UTC().Truncate(time.Second)
	inv := InvitePayload{
		NetworkID:      "net_1",
		InviteID:       "inv_1",
		NodeName:       "mac-office",
		HubNodeID:      "hub_1",
		HubPublicKey:   EncodePublicKey(hubPub),
		HubSyncthingID: "ST-HUB-ID",
		HubAddresses:   []string{"tcp://1.2.3.4:22000"},
		IssuedAt:       now,
		ExpiresAt:      now.Add(24 * time.Hour),
	}

	invToken, err := SignInvite(inv, hubPriv)
	if err != nil {
		t.Fatalf("SignInvite: %v", err)
	}

	verifiedInv, err := VerifyInvite(invToken, now.Add(time.Hour))
	if err != nil {
		t.Fatalf("VerifyInvite: %v", err)
	}
	if verifiedInv.InviteID != "inv_1" || verifiedInv.NodeName != "mac-office" {
		t.Fatalf("unexpected verified invite: %+v", verifiedInv)
	}

	// Expired invite must fail.
	if _, err := VerifyInvite(invToken, now.Add(48*time.Hour)); err == nil {
		t.Fatal("expected expired invite to fail")
	}

	// Tampered invite must fail.
	tampered := invToken[:len(invToken)-2] + "AA"
	if _, err := VerifyInvite(tampered, now); err == nil {
		t.Fatal("expected tampered invite to fail")
	}

	rcpt := ReceiptPayload{
		NetworkID:       "net_1",
		InviteID:        "inv_1",
		NodeID:          "node_1",
		NodeName:        "mac-office",
		NodePublicKey:   EncodePublicKey(nodePub),
		NodeSyncthingID: "ST-NODE-ID",
		Spaces:          []string{"work-notes"},
		IssuedAt:        now,
	}
	rcptToken, err := SignReceipt(rcpt, nodePriv)
	if err != nil {
		t.Fatalf("SignReceipt: %v", err)
	}
	verifiedRcpt, err := VerifyReceipt(rcptToken)
	if err != nil {
		t.Fatalf("VerifyReceipt: %v", err)
	}
	if verifiedRcpt.NodeID != "node_1" || len(verifiedRcpt.Spaces) != 1 || verifiedRcpt.Spaces[0] != "work-notes" {
		t.Fatalf("unexpected verified receipt: %+v", verifiedRcpt)
	}
}
