package blockchain

import "testing"

func TestValidateAccountAddress(t *testing.T) {
	addresses := []string{
		"wyrd_3t6k35gi95xu6tergt6p69ck76ogmitsa8mnijtpxm9fkcm736xtoncuohr3",
		"wyrd_1111111111111111111111111111111111111111111111111111hifc8npp",
		"wyrd_18gmu6engqhgtjnppqam181o5nfhj4sdtgyhy36dan3jr9spt84rzwmktafc",
	}
	for _, address := range addresses {
		if err := ValidateAccountAddress(address); err != nil {
			t.Errorf("ValidateAccountAddress(%q) error = %v", address, err)
		}
	}
}

func TestValidateAccountAddressRejectsInvalidInput(t *testing.T) {
	valid := "wyrd_3t6k35gi95xu6tergt6p69ck76ogmitsa8mnijtpxm9fkcm736xtoncuohr3"

	for _, address := range []string{"", "wyrd_invalid", "nano_" + valid[5:], "xrb_" + valid[5:], "wyrd_4" + valid[6:], valid[:len(valid)-1] + "4", "wyrd_0" + valid[6:]} {
		if err := ValidateAccountAddress(address); err == nil {
			t.Errorf("ValidateAccountAddress(%q) error = nil, want error", address)
		}
	}
}

func TestDecodeNanoBase32KnownPayload(t *testing.T) {
	decoded, err := decodeNanoBase32("1111111111111111111111111111111111111111111111111111hifc8npp")
	if err != nil {
		t.Fatal(err)
	}
	if len(decoded) != 37 || decoded[31] != 0 || decoded[32] != 0x7c || decoded[33] != 0x1a || decoded[34] != 0xa3 || decoded[35] != 0x52 || decoded[36] != 0xd6 {
		t.Fatalf("decoded payload = %x", decoded)
	}
}
