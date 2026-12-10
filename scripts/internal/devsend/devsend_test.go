package devsend

import (
	"math/big"
	"strings"
	"testing"
)

func TestWyrdAmountConvertsExactly(t *testing.T) {
	cases := []struct {
		input string
		want  string
	}{
		{"1", "1000000000000000000000000000000"},
		{"0.000000000000000000000000000001", "1"},
		{"0.5", "500000000000000000000000000000"},
		{"1.5", "1500000000000000000000000000000"},
		{"2.25", "2250000000000000000000000000000"},
		{"007", "7000000000000000000000000000000"},
		{"1.", "1000000000000000000000000000000"},
		{"1.230", "1230000000000000000000000000000"},
	}
	for _, testCase := range cases {
		got, err := WyrdAmount(testCase.input)
		if err != nil {
			t.Errorf("WyrdAmount(%q) returned error: %v", testCase.input, err)
			continue
		}
		if got.String() != testCase.want {
			t.Errorf("WyrdAmount(%q) = %s, want %s", testCase.input, got, testCase.want)
		}
	}
}

func TestWyrdAmountRejectsInvalidInput(t *testing.T) {
	for _, input := range []string{
		"", "0", "0.0", "0.000", "000", "-1", "+1", "1e5", ".5", "1.2.3",
		"abc", "1 ", " 1", "1,", "0x1", "١",
		// More precision than one raw unit can express.
		"0.0000000000000000000000000000001",
		"1.0000000000000000000000000000001",
		strings.Repeat("9", 31),
		// Above the largest balance the node can hold.
		"340282367",
		"340282366.920938463463374607431768211456",
		strings.Repeat("1", 40),
	} {
		if _, err := WyrdAmount(input); err == nil {
			t.Errorf("WyrdAmount(%q) accepted an invalid amount", input)
		}
	}
}

func TestWyrdAmountRejectsAmountAboveMaxBalance(t *testing.T) {
	if MaxWyrdAmount() != "340282366" {
		t.Errorf("MaxWyrdAmount() = %q, want 340282366", MaxWyrdAmount())
	}
	// The largest whole-WYRD amount still fits in the raw balance.
	if got, err := WyrdAmount(MaxWyrdAmount()); err != nil {
		t.Errorf("WyrdAmount(%q) returned error: %v", MaxWyrdAmount(), err)
	} else if got.Cmp(MaxAmount) > 0 {
		t.Errorf("WyrdAmount(%q) = %s, above the maximum raw balance", MaxWyrdAmount(), got)
	}
	// Any extra fractional WYRD on top of it overflows the raw balance.
	if _, err := WyrdAmount(MaxWyrdAmount() + ".999999999999999999999999999999"); err == nil {
		t.Fatal("WyrdAmount accepted an amount above the maximum raw balance")
	}
}

func TestWyrdAmountNeverLosesPrecision(t *testing.T) {
	// A fractional amount with all 30 decimal places must round-trip through
	// the exact raw value rather than a floating-point approximation.
	input := "1.123456789012345678901234567890"
	got, err := WyrdAmount(input)
	if err != nil {
		t.Fatal(err)
	}
	want, ok := new(big.Int).SetString("1123456789012345678901234567890", 10)
	if !ok {
		t.Fatal("test setup failed")
	}
	if got.Cmp(want) != 0 {
		t.Errorf("WyrdAmount(%q) = %s, want %s", input, got, want)
	}
}

func TestValidPrivateKey(t *testing.T) {
	valid := "184FBF7A757BF58B623ABD54122D51395BE7C099F440AC5A12CDF753A2DD6608"
	for _, key := range []string{valid, strings.ToLower(valid)} {
		if !ValidPrivateKey(key) {
			t.Errorf("ValidPrivateKey(%q) = false, want true", key)
		}
	}
	for _, key := range []string{"", "00", strings.Repeat("0", 63), strings.Repeat("0", 65), strings.Repeat("g", 64), valid + "0", " " + valid[:63]} {
		if ValidPrivateKey(key) {
			t.Errorf("ValidPrivateKey accepted an invalid key %q", key)
		}
	}
}

// stubClient records actions and returns canned responses, for SendWithKey
// validation tests that must not reach a node.
type stubClient struct {
	calls []string
}

func (c *stubClient) RPC(action string, fields map[string]any) (map[string]any, error) {
	c.calls = append(c.calls, action)
	return map[string]any{}, nil
}

func TestSendWithKeyValidatesBeforeRPC(t *testing.T) {
	target := "wyrd_1" + strings.Repeat("1", 59)
	amount, err := WyrdAmount("1")
	if err != nil {
		t.Fatal(err)
	}
	client := &stubClient{}
	if _, err := SendWithKey(client, target, amount, "not-a-key", GenesisAccount); err == nil {
		t.Error("SendWithKey accepted an invalid private key")
	}
	if _, err := SendWithKey(client, target, amount, strings.Repeat("0", 64), "bad-account"); err == nil {
		t.Error("SendWithKey accepted an invalid account")
	}
	if len(client.calls) != 0 {
		t.Errorf("SendWithKey made RPC calls with invalid input: %v", client.calls)
	}
}
