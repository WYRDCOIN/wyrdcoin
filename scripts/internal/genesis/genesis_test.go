package genesis

import (
	"math/big"
	"strings"
	"testing"
)

func TestMarshalMatchesPythonIndent2(t *testing.T) {
	object := NewObject()
	object.Set("type", "open")
	object.Set("source", "ABCDEF")
	object.Set("balance", RawNumber("1000000000000000000000000000000"))
	object.Set("work", "false")
	nested := NewObject()
	nested.Set("empty", NewObject())
	nested.Set("list", Array{RawNumber("1"), "two"})
	object.Set("nested", nested)

	got := Marshal(object)
	want := `{
  "type": "open",
  "source": "ABCDEF",
  "balance": 1000000000000000000000000000000,
  "work": "false",
  "nested": {
    "empty": {},
    "list": [
      1,
      "two"
    ]
  }
}`
	if got != want {
		t.Fatalf("Marshal mismatch:\ngot:\n%s\nwant:\n%s", got, want)
	}
}

func TestMarshalEscapesStrings(t *testing.T) {
	got := Marshal("a\"b\\c\ndé")
	// Python json.dumps escapes quotes, backslashes, newlines, and
	// non-ASCII characters (ensure_ascii default).
	want := `"a\"b\\c\nd\u00e9"`
	if got != want {
		t.Fatalf("Marshal mismatch: got %s want %s", got, want)
	}
}

func TestUnmarshalOrderedPreservesMemberOrder(t *testing.T) {
	parsed, err := UnmarshalOrdered([]byte(`{"b": 1, "a": {"z": true, "y": null}, "b2": "s"}`))
	if err != nil {
		t.Fatal(err)
	}
	object, ok := parsed.(*Object)
	if !ok {
		t.Fatal("expected object")
	}
	want := []string{"b", "a", "b2"}
	if len(object.Keys) != len(want) {
		t.Fatalf("keys = %v, want %v", object.Keys, want)
	}
	for i, key := range want {
		if object.Keys[i] != key {
			t.Fatalf("keys = %v, want %v", object.Keys, want)
		}
	}
	inner, ok := object.Values["a"].(*Object)
	if !ok {
		t.Fatal("expected nested object")
	}
	if inner.Keys[0] != "z" || inner.Keys[1] != "y" {
		t.Fatalf("nested keys out of order: %v", inner.Keys)
	}
}

func TestScanBlocks(t *testing.T) {
	stdout := "some descriptive line\n{\"type\": \"open\", \"source\": \"A\"}\nmore text {not json}\n{\"type\": \"state\", \"source\": \"B\", \"nested\": {\"type\": \"x\", \"source\": \"C\"}}\n"
	blocks := ScanBlocks(stdout)
	if len(blocks) != 3 {
		t.Fatalf("got %d blocks, want 3 (outer objects plus the nested one)", len(blocks))
	}
	if blocks[0].Values["source"] != "A" || blocks[1].Values["source"] != "B" || blocks[2].Values["source"] != "C" {
		t.Fatalf("unexpected blocks: %v", blocks)
	}
}

func TestScanBlocksSkipsIncompleteObjects(t *testing.T) {
	blocks := ScanBlocks("{\"type\": \"open\", ")
	if len(blocks) != 0 {
		t.Fatalf("got %d blocks, want 0", len(blocks))
	}
}

func TestParseKeyPairOutput(t *testing.T) {
	keypair, ok := ParseKeyPairOutput("Private: 184FBF7A757BF58B623ABD54122D51395BE7C099F440AC5A12CDF753A2DD6608\nPublic: C321440A4F16B0DE353CCF0F92E2039C4BDCF3740A7E170910BA4FF02697AF10\nAccount: wyrd_3is3ai76y7oiurtmsmrhkdj1994dumsqa4my4w6j3gkhy1mbhdri6s8haiaa\n")
	if !ok {
		t.Fatal("expected keypair")
	}
	if keypair.Account != "wyrd_3is3ai76y7oiurtmsmrhkdj1994dumsqa4my4w6j3gkhy1mbhdri6s8haiaa" {
		t.Fatalf("account = %q", keypair.Account)
	}
	if _, ok := ParseKeyPairOutput("Private: 123\n"); ok {
		t.Fatal("expected incomplete keypair to fail")
	}
}

const patchFixture = `// header
char const * dev_private_key_data = "OLDPRIV"; // wyrd_old
char const * dev_public_key_data = "OLDPUB"; // wyrd_old
char const * beta_public_key_data = "BETAPUB"; // wyrd_beta
char const * live_public_key_data = "LIVEPUB"; // wyrd_live
std::string const test_public_key_data = nano::env::get ("NANO_TEST_GENESIS_PUB").value_or ("TESTPUB"); // wyrd_test
char const * dev_genesis_data = R"%%%(
{
  "type": "open",
  "source": "OLDPUB"
}
)%%%";
char const * beta_genesis_data = R"%%%(
{
  "type": "open",
  "source": "OLD betasource"
}
)%%%";
char const * live_genesis_data = R"%%%(
{
  "type": "open",
  "source": "OLDlivesource"
}
)%%%";
std::string const test_genesis_data = nano::env::get ("NANO_TEST_GENESIS_BLOCK").value_or (R"%%%(
{
  "type": "open",
  "source": "OLDtestsource"
}
)%%%");
char const * dev_genesis_balance_data = "111";
char const * beta_genesis_balance_data = "222";
char const * live_genesis_balance_data = "333";
char const * test_genesis_balance_data = "444";
`

func genesisJSON(account, source string) string {
	object := NewObject()
	object.Set("type", "open")
	object.Set("version", RawNumber("18"))
	object.Set("source", source)
	object.Set("account", account)
	return Marshal(object)
}

func TestPatchNetworkParamsDev(t *testing.T) {
	account := "wyrd_newaccount"
	source := "NEWSOURCE"
	privateKey := "184fbf7a757bf58b623abd54122d51395be7c099f440ac5a12cdf753a2dd6608"
	content, err := PatchNetworkParams(patchFixture, "dev", genesisJSON(account, source), account, privateKey, "999")
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		`char const * dev_private_key_data = "184FBF7A757BF58B623ABD54122D51395BE7C099F440AC5A12CDF753A2DD6608";`,
		`char const * dev_public_key_data = "NEWSOURCE"; // wyrd_newaccount`,
		`"account": "wyrd_newaccount"`,
		`char const * dev_genesis_balance_data = "999";`,
		`char const * beta_public_key_data = "BETAPUB"; // wyrd_beta`,
		`"source": "OLD betasource"`,
		`char const * test_genesis_balance_data = "444";`,
	} {
		if !strings.Contains(content, want) {
			t.Fatalf("patched content missing %q:\n%s", want, content)
		}
	}
	if strings.Contains(content, "OLDPRIV") || strings.Contains(content, `"source": "OLDPUB"`) {
		t.Fatalf("patched content still contains old values:\n%s", content)
	}
}

func TestPatchNetworkParamsTest(t *testing.T) {
	account := "wyrd_testaccount"
	source := "TESTNEWSOURCE"
	content, err := PatchNetworkParams(patchFixture, "test", genesisJSON(account, source), account, "", "777")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(content, `nano::env::get ("NANO_TEST_GENESIS_BLOCK").value_or (R"%%%(`) {
		t.Fatalf("test env override not preserved:\n%s", content)
	}
	if !strings.Contains(content, `"source": "TESTNEWSOURCE"`) {
		t.Fatalf("test genesis source not replaced:\n%s", content)
	}
	if !strings.Contains(content, `.value_or ("TESTNEWSOURCE"); // wyrd_testaccount`) {
		t.Fatalf("test public key fallback not replaced:\n%s", content)
	}
	if !strings.Contains(content, `char const * test_genesis_balance_data = "777";`) {
		t.Fatalf("test balance not patched:\n%s", content)
	}
}

func TestPatchNetworkParamsBeta(t *testing.T) {
	account := "wyrd_betaaccount"
	source := "BETANEWSOURCE"
	content, err := PatchNetworkParams(patchFixture, "beta", genesisJSON(account, source), account, "", "")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(content, `char const * beta_public_key_data = "BETANEWSOURCE"; // wyrd_betaaccount`) {
		t.Fatalf("beta public key not patched:\n%s", content)
	}
	if !strings.Contains(content, `"source": "BETANEWSOURCE"`) {
		t.Fatalf("beta genesis source not replaced:\n%s", content)
	}
	if !strings.Contains(content, `char const * beta_genesis_balance_data = "222";`) {
		t.Fatalf("beta balance should be untouched when no balance given:\n%s", content)
	}
}

func TestPatchNetworkParamsErrors(t *testing.T) {
	if _, err := PatchNetworkParams(patchFixture, "mainnet", "{}", "", "", ""); err == nil ||
		!strings.Contains(err.Error(), "Unsupported network: mainnet") {
		t.Fatalf("expected unsupported network error, got %v", err)
	}
	if _, err := PatchNetworkParams("no marker here", "dev", genesisJSON("a", "SRC"), "a", "k", ""); err == nil ||
		!strings.Contains(err.Error(), "Could not find the existing dev genesis declaration") {
		t.Fatalf("expected missing declaration error, got %v", err)
	}
	if _, err := PatchNetworkParams(patchFixture, "dev", `{"type": "open"}`, "a", "k", ""); err == nil ||
		!strings.Contains(err.Error(), "non-empty string source and account fields") {
		t.Fatalf("expected invalid genesis JSON error, got %v", err)
	}
	if _, err := PatchNetworkParams(patchFixture, "dev", genesisJSON("other", "SRC"), "a", "k", ""); err == nil ||
		!strings.Contains(err.Error(), "does not match the requested account") {
		t.Fatalf("expected account mismatch error, got %v", err)
	}
	if _, err := PatchNetworkParams(patchFixture, "dev", genesisJSON("a", "SRC"), "a", "", ""); err == nil ||
		!strings.Contains(err.Error(), "A private key is required") {
		t.Fatalf("expected missing private key error, got %v", err)
	}
}

func TestSupplyOverflow(t *testing.T) {
	// The maximum representable raw balance corresponds to
	// MaxUint128/10^30 nano; anything beyond overflows.
	maxNano := new(big.Int).Quo(MaxUint128, NanoRawRatio)
	if raw := new(big.Int).Mul(maxNano, NanoRawRatio); raw.Cmp(MaxUint128) > 0 {
		t.Fatal("maxNano overflow check failed")
	}
	huge := new(big.Int).Add(maxNano, big.NewInt(1))
	if raw := new(big.Int).Mul(huge, NanoRawRatio); raw.Cmp(MaxUint128) <= 0 {
		t.Fatal("expected overflow for supply above the uint128 limit")
	}
}

func TestValidatePrivateKey(t *testing.T) {
	if !ValidatePrivateKey("184FBF7A757BF58B623ABD54122D51395BE7C099F440AC5A12CDF753A2DD6608") {
		t.Fatal("expected valid key")
	}
	if ValidatePrivateKey("184fbf") {
		t.Fatal("expected short key to fail")
	}
	if ValidatePrivateKey("184FBF7A757BF58B623ABD54122D51395BE7C099F440AC5A12CDF753A2DD660G") {
		t.Fatal("expected non-hex key to fail")
	}
}

func TestReprJSON(t *testing.T) {
	object := NewObject()
	object.Set("wallet", "abc")
	if got := ReprJSON(object); got != "{'wallet': 'abc'}" {
		t.Fatalf("ReprJSON = %q", got)
	}
}
