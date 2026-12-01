package blockchain

import (
	"bytes"
	"encoding/base64"
	"strings"
	"testing"

	"filippo.io/edwards25519"
)

func TestVerifyEnrollmentProof(t *testing.T) {
	const account = "wyrd_3xkm8hx881xpnayyzoyy7dwcnjiwp35wshrktmpx79qmp9otew5d3trwtsbs"
	const browserProof = "KX4XVE036FfbOa2+S4ucGfStpWXfBaLdd0BFt3wGOJFLE/xfsSnBWEXAIKlq6xqzPpWycjINmU8qwqaiKqxNAQ=="
	proof, err := base64.StdEncoding.DecodeString(browserProof)
	if err != nil {
		t.Fatal(err)
	}
	challenge := bytes.Repeat([]byte{0x42}, 32)
	if !VerifyEnrollmentProof(account, challenge, proof) {
		t.Fatal("rejected browser-generated enrollment proof")
	}
	if VerifyEnrollmentProof(account, bytes.Repeat([]byte{0x43}, 32), proof) ||
		VerifyEnrollmentProof("nano_"+strings.TrimPrefix(account, accountPrefix), challenge, proof) ||
		VerifyEnrollmentProof(account, challenge, proof[:63]) {
		t.Fatal("accepted changed challenge, noncanonical account, or truncated proof")
	}

	// With the identity as a public key, s=1 and R=B satisfy the bare
	// verification equation for any challenge, without a signing key.
	const identityAccount = "wyrd_11a11111111111111111111111111111111111111111111111116iq5p4i8"
	if err := ValidateAccountAddress(identityAccount); err != nil {
		t.Fatalf("invalid identity account fixture: %v", err)
	}
	forgery := make([]byte, 64)
	copy(forgery, edwards25519.NewGeneratorPoint().Bytes())
	forgery[32] = 1
	if VerifyEnrollmentProof(identityAccount, challenge, forgery) {
		t.Fatal("accepted a proof for the identity public key")
	}
}
