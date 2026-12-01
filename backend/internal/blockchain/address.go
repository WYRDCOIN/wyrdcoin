// Package blockchain contains Nano blockchain integration.
package blockchain

import (
	"fmt"
	"strings"

	"golang.org/x/crypto/blake2b"
)

const nanoBase32Alphabet = "13456789abcdefghijkmnopqrstuwxyz"

// ValidateAccountAddress performs local Nano account format and checksum
// validation. It accepts nano_ and xrb_ account addresses and makes no RPC call.
func ValidateAccountAddress(account string) error {
	account = strings.TrimSpace(account)
	prefixLength := 0
	switch {
	case strings.HasPrefix(account, "nano_"):
		prefixLength = len("nano_")
	case strings.HasPrefix(account, "xrb_"):
		prefixLength = len("xrb_")
	default:
		return fmt.Errorf("Nano account address must start with nano_ or xrb_")
	}
	if len(account) != prefixLength+60 {
		return fmt.Errorf("Nano account address must be %d characters", prefixLength+60)
	}
	payload := account[prefixLength:]
	if payload[0] != '1' && payload[0] != '3' {
		return fmt.Errorf("Nano account address public key must start with 1 or 3")
	}
	decoded, err := decodeNanoBase32(payload)
	if err != nil {
		return fmt.Errorf("Nano account address has invalid base32 encoding: %w", err)
	}
	if len(decoded) != 37 {
		return fmt.Errorf("Nano account address payload has invalid length")
	}

	hash, err := blake2b.New(5, nil)
	if err != nil {
		return fmt.Errorf("initialize Nano address checksum: %w", err)
	}
	_, _ = hash.Write(decoded[:32])
	checksum := hash.Sum(nil)
	for left, right := 0, len(checksum)-1; left < right; left, right = left+1, right-1 {
		checksum[left], checksum[right] = checksum[right], checksum[left]
	}
	var difference byte
	for i := range checksum {
		difference |= checksum[i] ^ decoded[32+i]
	}
	if difference != 0 {
		return fmt.Errorf("Nano account address checksum is invalid")
	}
	return nil
}

// AccountPublicKey validates the account checksum and returns its public key.
func AccountPublicKey(account string) ([]byte, error) {
	account = strings.TrimSpace(account)
	if err := ValidateAccountAddress(account); err != nil {
		return nil, err
	}
	decoded, err := decodeNanoBase32(account[strings.IndexByte(account, '_')+1:])
	if err != nil {
		return nil, err
	}
	return decoded[:32], nil
}

func decodeNanoBase32(value string) ([]byte, error) {
	if len(value) != 60 {
		return nil, fmt.Errorf("Nano base32 payload must contain 60 characters")
	}
	decoded := make([]byte, 37)
	for i := 0; i < 60; i++ {
		character := value[i]
		if character >= 'A' && character <= 'Z' {
			character += 'a' - 'A'
		}
		value5 := strings.IndexByte(nanoBase32Alphabet, character)
		if value5 < 0 {
			return nil, fmt.Errorf("invalid Nano base32 character %q", value[i])
		}
		for bit := 0; bit < 5; bit++ {
			if value5&(1<<(4-bit)) == 0 {
				continue
			}
			streamBit := i*5 + bit
			if streamBit < 4 {
				return nil, fmt.Errorf("Nano base32 value exceeds 296-bit payload")
			}
			dataBit := streamBit - 4
			if dataBit < len(decoded)*8 {
				decoded[dataBit/8] |= 1 << (7 - dataBit%8)
			}
		}
	}
	return decoded, nil
}
