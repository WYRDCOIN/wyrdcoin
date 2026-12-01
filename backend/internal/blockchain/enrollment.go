package blockchain

import (
	"bytes"
	"strings"

	"filippo.io/edwards25519"
	"golang.org/x/crypto/blake2b"
)

const enrollmentDomain = "wyrdcoin:wallet-enrollment:v1\x00"

// VerifyEnrollmentProof verifies a detached proof for a canonical account ID.
// It never verifies a bare ledger hash: the challenge has its own fixed domain.
func VerifyEnrollmentProof(accountID string, challenge, signature []byte) bool {
	if len(challenge) != 32 || len(signature) != 64 || !strings.HasPrefix(accountID, "nano_") ||
		accountID != strings.ToLower(accountID) || accountID != strings.TrimSpace(accountID) || ValidateAccountAddress(accountID) != nil {
		return false
	}
	decoded, err := decodeNanoBase32(accountID[len("nano_"):])
	if err != nil {
		return false
	}
	publicKey := decoded[:32]
	public, err := new(edwards25519.Point).SetBytes(publicKey)
	if err != nil || !bytes.Equal(public.Bytes(), publicKey) || public.Equal(edwards25519.NewIdentityPoint()) == 1 {
		return false
	}
	// Require a prime-subgroup public key. Multiplying by eight removes
	// torsion; multiplying by its inverse recovers only the prime component.
	eightBytes := [32]byte{8}
	eight, _ := new(edwards25519.Scalar).SetCanonicalBytes(eightBytes[:])
	prime := new(edwards25519.Point).MultByCofactor(public)
	if prime.ScalarMult(eight.Invert(eight), prime).Equal(public) != 1 {
		return false
	}
	s, err := new(edwards25519.Scalar).SetCanonicalBytes(signature[32:])
	if err != nil {
		return false
	}

	// This ledger uses BLAKE2b-512, not standard Ed25519's SHA-512.
	input := make([]byte, 0, 64+len(enrollmentDomain)+len(challenge))
	input = append(input, signature[:32]...)
	input = append(input, publicKey...)
	input = append(input, enrollmentDomain...)
	input = append(input, challenge...)
	digest := blake2b.Sum512(input)
	k, _ := new(edwards25519.Scalar).SetUniformBytes(digest[:])
	// R = [s]B - [k]A. Comparing its canonical encoding rejects noncanonical R.
	r := new(edwards25519.Point).VarTimeDoubleScalarBaseMult(k.Negate(k), public, s)
	return bytes.Equal(r.Bytes(), signature[:32])
}
