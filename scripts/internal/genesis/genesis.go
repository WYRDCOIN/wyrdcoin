// Package genesis is the Go port of generate_genesis.py: it generates genesis
// data with the bundled node CLI, reuses or creates network keypair files,
// patches the fork's network parameter source, loads the genesis key into a
// running node's RPC wallet, and rebuilds the node afterwards.
package genesis

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math/big"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"
)

// DefaultRPCURL is the loopback RPC endpoint used when none is given.
const DefaultRPCURL = "http://[::1]:45000"

// NanoRawRatio is 10^30 raw units per nano.
var NanoRawRatio = new(big.Int).Exp(big.NewInt(10), big.NewInt(30), nil)

// MaxUint128 is 2^128 − 1, the largest representable raw-unit balance.
var MaxUint128 = new(big.Int).Sub(new(big.Int).Lsh(big.NewInt(1), 128), big.NewInt(1))

// NetworkTypes lists the networks whose ledger constants this fork supports,
// mapping each to its C++ account and network constants.
var NetworkTypes = map[string][2]string{
	"dev":  {"nano_dev_account", "nano_dev_network"},
	"test": {"nano_test_account", "nano_test_network"},
	"beta": {"nano_beta_account", "nano_beta_network"},
	"live": {"nano_live_account", "nano_live_network"},
}

// KeyPair is a saved or freshly generated genesis keypair.
type KeyPair struct {
	PrivateKey string
	PublicKey  string
	Account    string
}

// GenesisBlockResult is the outcome of one --debug_bootstrap_generate run.
type GenesisBlockResult struct {
	Block      *Object
	AllBlocks  []*Object
	SupplyNano string
}

// NanoNodeDir returns the bundled node source directory for a repository root.
func NanoNodeDir(root string) string {
	return filepath.Join(root, "node", "nano-node")
}

// NetworkParamsCPP returns the fork's network parameter source for a root.
func NetworkParamsCPP(root string) string {
	return filepath.Join(NanoNodeDir(root), "nano", "secure", "network_params.cpp")
}

// NodeBinary resolves the node executable from the build directory.
func NodeBinary(root string) string {
	return filepath.Join(NanoNodeDir(root), "nano_node")
}

// KeyPairPath returns the network-specific keypair file path.
func KeyPairPath(root, network string) string {
	return filepath.Join(root, fmt.Sprintf("genesis_%s_keypair.json", network))
}

// RunCommand runs a command and returns its status, stdout, and stderr. It
// mirrors the Python original's run_command, including the progress line.
func RunCommand(dir, name string, args ...string) (int, string, string) {
	fmt.Printf("Running command: %s\n", strings.Join(append([]string{name}, args...), " "))
	cmd := exec.Command(name, args...)
	cmd.Dir = dir
	var stdout, stderr strings.Builder
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	err := cmd.Run()
	if err != nil {
		var exitErr *exec.ExitError
		if errors.As(err, &exitErr) {
			return exitErr.ExitCode(), stdout.String(), stderr.String()
		}
		return -1, "", fmt.Sprintf("Command not found: %s", name)
	}
	return 0, stdout.String(), stderr.String()
}

// CheckBinaryExists reports whether the node executable exists and is
// executable, checking both the build root and an executable path layout,
// like the Python original.
func CheckBinaryExists(root string) bool {
	nodeDir := NanoNodeDir(root)
	candidates := []string{
		filepath.Join(nodeDir, "nano_node", "nano_node"),
		filepath.Join(nodeDir, "nano_node"),
	}
	for _, path := range candidates {
		info, err := os.Stat(path)
		if err == nil && info.Mode().Perm()&0o111 != 0 {
			return true
		}
	}
	return false
}

// ParseKeyPairOutput extracts the keypair fields from `--key_create` output.
func ParseKeyPairOutput(stdout string) (KeyPair, bool) {
	type field struct{ label, name string }
	fields := []field{
		{"Private:", "private_key"},
		{"Public:", "public_key"},
		{"Account:", "account"},
	}
	values := map[string]string{}
	for _, line := range strings.Split(stdout, "\n") {
		trimmed := strings.TrimSpace(line)
		for _, f := range fields {
			if strings.HasPrefix(trimmed, f.label) {
				values[f.name] = strings.TrimSpace(trimmed[len(f.label):])
			}
		}
	}
	if values["private_key"] == "" || values["public_key"] == "" || values["account"] == "" {
		return KeyPair{}, false
	}
	return KeyPair{
		PrivateKey: values["private_key"],
		PublicKey:  values["public_key"],
		Account:    values["account"],
	}, true
}

// GenerateKeyPair generates a keypair using the node CLI.
func GenerateKeyPair(root string) (KeyPair, bool) {
	fmt.Println("Generating new keypair...")
	code, stdout, stderr := RunCommand("", NodeBinary(root), "--key_create", "1")
	if code != 0 {
		fmt.Printf("Failed to generate keypair: %s\n", stderr)
		return KeyPair{}, false
	}
	keypair, ok := ParseKeyPairOutput(stdout)
	if !ok {
		fmt.Println("Failed to parse keypair output")
		fmt.Printf("Stdout: %s\nStderr: %s\n", stdout, stderr)
		return KeyPair{}, false
	}
	return keypair, true
}

// GenerateGenesisBlock generates a genesis block using
// --debug_bootstrap_generate and its private key.
func GenerateGenesisBlock(root, privateKey, account string, supply *big.Int) (*GenesisBlockResult, bool) {
	fmt.Printf("\nGenerating genesis block...\n   Supply: %s nano\n   Account: %s\n", supply, account)
	rawBalance := new(big.Int).Mul(supply, NanoRawRatio)
	if rawBalance.Cmp(MaxUint128) > 0 {
		maxNano := new(big.Int).Quo(MaxUint128, NanoRawRatio)
		fmt.Printf("Supply of %s nano overflows uint128; maximum is %s nano\n", supply, maxNano)
		return nil, false
	}
	code, stdout, stderr := RunCommand("", NodeBinary(root),
		"--debug_bootstrap_generate",
		"--key", privateKey,
		"--balance", rawBalance.String(),
	)
	if code != 0 {
		detail := strings.TrimSpace(stderr)
		if detail == "" {
			detail = strings.TrimSpace(stdout)
		}
		fmt.Printf("Failed to generate genesis block (exit code %d): %s\n", code, detail)
		return nil, false
	}

	blocks := ScanBlocks(stdout)
	if len(blocks) == 0 {
		fmt.Println("No genesis blocks found in node output.")
		if trimmed := strings.TrimSpace(stdout); trimmed != "" {
			fmt.Printf("Node stdout:\n%s\n", trimmed)
		}
		if trimmed := strings.TrimSpace(stderr); trimmed != "" {
			fmt.Printf("Node stderr:\n%s\n", trimmed)
		}
		return nil, false
	}
	return &GenesisBlockResult{
		Block:      blocks[0],
		AllBlocks:  blocks,
		SupplyNano: supply.String(),
	}, true
}

// PatchNetworkParams updates the fork's network parameters for a generated
// genesis block. It mirrors the Python original's modify_source_code: only
// networks whose ledger constants are represented in this fork are supported,
// and it fails before returning any output if the source layout or network
// support is incompatible.
func PatchNetworkParams(content, network, genesisData, account, privateKey, balance string) (string, error) {
	parsed, err := UnmarshalOrdered([]byte(genesisData))
	if err != nil {
		return "", fmt.Errorf("invalid genesis JSON: %w", err)
	}
	if _, known := NetworkTypes[network]; !known {
		return "", fmt.Errorf("Unsupported network: %s", network)
	}
	genesis, ok := parsed.(*Object)
	if !ok {
		return "", fmt.Errorf("Genesis JSON must contain non-empty string source and account fields")
	}
	source, sourceOK := genesis.Get("source")
	genesisAccount, accountOK := genesis.Get("account")
	sourceText, sourceStr := source.(string)
	accountText, accountStr := genesisAccount.(string)
	if !sourceOK || !accountOK || !sourceStr || sourceText == "" || !accountStr || accountText == "" {
		return "", fmt.Errorf("Genesis JSON must contain non-empty string source and account fields")
	}

	networkName := strings.ToLower(network)
	genesisMarker := networkName + "_genesis_data"
	genesisStart := strings.Index(content, genesisMarker)
	if genesisStart < 0 {
		return "", fmt.Errorf("Could not find the existing %s genesis declaration", network)
	}

	var rawStart, rawEnd int
	if network == "test" {
		// Preserve the test network's environment override and replace its fallback.
		testPrefix := `std::string const test_genesis_data = nano::env::get ("NANO_TEST_GENESIS_BLOCK").value_or (`
		declarationStart := strings.Index(content, testPrefix)
		if declarationStart < 0 {
			return "", fmt.Errorf("Could not find the test genesis environment override")
		}
		rawStart = strings.Index(content[declarationStart+len(testPrefix):], `R"%%%(`)
		if rawStart < 0 {
			return "", fmt.Errorf("Could not locate the test genesis fallback initializer")
		}
		rawStart += declarationStart + len(testPrefix)
		rawEnd = strings.Index(content[rawStart:], `)%%%"`)
		if rawEnd < 0 {
			return "", fmt.Errorf("Could not locate the test genesis fallback initializer")
		}
		rawEnd += rawStart
	} else {
		// Replace only the raw-string initializer to preserve surrounding syntax.
		rawStart = strings.Index(content[genesisStart:], `R"%%%(`)
		if rawStart < 0 {
			return "", fmt.Errorf("Could not locate the %s genesis initializer", network)
		}
		rawStart += genesisStart
		rawEnd = strings.Index(content[rawStart:], `)%%%"`)
		if rawEnd < 0 {
			return "", fmt.Errorf("Could not locate the %s genesis initializer", network)
		}
		rawEnd += rawStart
	}
	replacement := `R"%%%(` + Marshal(genesis) + `)%%%"`
	content = content[:rawStart] + replacement + content[rawEnd+5:]

	// Keep the account comment beside the public key declaration, as in the
	// existing network parameter definitions.
	keyCommentPattern := "// " + account
	var keyDeclaration string
	if network == "test" {
		keyDeclaration = "std::string const test_public_key_data"
	} else {
		keyDeclaration = fmt.Sprintf("char const * %s_public_key_data", networkName)
	}
	declarationIndex := strings.Index(content, keyDeclaration)
	if declarationIndex < 0 {
		return "", fmt.Errorf("Could not locate the %s public key declaration line", network)
	}
	keyLineStart := strings.LastIndex(content[:declarationIndex], "\n") + 1
	keyLineEnd := strings.Index(content[keyLineStart:], "\n")
	if keyLineEnd < 0 {
		return "", fmt.Errorf("Could not locate the %s public key declaration line", network)
	}
	keyLineEnd += keyLineStart
	keyLine := content[keyLineStart:keyLineEnd]
	if commentIndex := strings.Index(keyLine, "//"); commentIndex >= 0 {
		keyLine = keyLine[:commentIndex]
	}
	keyLine = strings.TrimRight(keyLine, " \t\r")
	content = content[:keyLineStart] + keyLine + " " + keyCommentPattern + content[keyLineEnd:]

	if network == "dev" {
		// The dev keypair is used by tests and dev signing. "source" in the
		// open block is the public key; the private key must come from the
		// keypair file that signed the block.
		if privateKey == "" {
			return "", fmt.Errorf("A private key is required to update the dev network parameters")
		}
		for _, replacement := range []struct{ declaration, value string }{
			{"char const * dev_private_key_data =", strings.ToUpper(strings.TrimSpace(privateKey))},
			{"char const * dev_public_key_data =", sourceText},
		} {
			updated, err := replaceCInitializer(content, replacement.declaration, replacement.value)
			if err != nil {
				return "", err
			}
			content = updated
		}
	} else if network == "test" {
		// Keep the runtime override while updating the fallback to the new key.
		keyDeclaration := `std::string const test_public_key_data = nano::env::get ("NANO_TEST_GENESIS_PUB").value_or (`
		keyStart := strings.Index(content, keyDeclaration)
		if keyStart < 0 {
			return "", fmt.Errorf("Could not find the test public key environment override")
		}
		valueStart := keyStart + len(keyDeclaration)
		rawStart := strings.Index(content[valueStart:], `"`)
		if rawStart < 0 {
			return "", fmt.Errorf("Could not locate the test public key fallback")
		}
		rawStart += valueStart
		rawEnd := strings.Index(content[rawStart+1:], `"`)
		if rawEnd < 0 {
			return "", fmt.Errorf("Could not locate the test public key fallback")
		}
		rawEnd += rawStart + 1
		content = content[:rawStart] + `"` + sourceText + `"` + content[rawEnd+1:]
	} else {
		// Beta/live account data is represented by one existing C string each.
		declaration := fmt.Sprintf("char const * %s_public_key_data =", networkName)
		updated, err := replaceCInitializer(content, declaration, sourceText)
		if err != nil {
			return "", err
		}
		content = updated
	}

	// Patch the per-network genesis supply constant alongside the genesis block.
	if balance != "" {
		declaration := fmt.Sprintf("char const * %s_genesis_balance_data =", networkName)
		updated, err := replaceCInitializer(content, declaration, balance)
		if err != nil {
			return "", err
		}
		content = updated
	}

	// Validate the account before any disk write. The address encoding isn't
	// derivable from the public key text alone, so require it to match the block.
	if accountText != account {
		return "", fmt.Errorf("Genesis block account does not match the requested account")
	}
	return content, nil
}

// replaceCInitializer swaps the quoted value of a `char const * name = "…";`
// declaration for a new value, keeping the initializer's terminating semicolon.
func replaceCInitializer(content, declaration, value string) (string, error) {
	start := strings.Index(content, declaration)
	if start < 0 {
		return "", fmt.Errorf("Could not find the %s declaration", declaration)
	}
	valueStart := start + len(declaration)
	end := strings.Index(content[valueStart:], ";")
	if end < 0 {
		return "", fmt.Errorf("Could not locate the %s initializer", declaration)
	}
	end += valueStart
	return content[:valueStart] + ` "` + value + `"` + content[end:], nil
}

// PatchGenesisFile writes patched network parameters to outputFile, refusing
// to modify any file other than the fork's network_params.cpp.
func PatchGenesisFile(root, outputFile, network, genesisData, account, privateKey, balance string) error {
	info, err := os.Stat(outputFile)
	if err != nil {
		return fmt.Errorf("no such file: %s", outputFile)
	}
	if !info.Mode().IsRegular() && info.Mode()&os.ModeSymlink == 0 {
		return fmt.Errorf("not a regular file: %s", outputFile)
	}
	resolvedOutput, err := filepath.EvalSymlinks(outputFile)
	if err != nil {
		return err
	}
	expected, err := filepath.EvalSymlinks(NetworkParamsCPP(root))
	if err != nil {
		return fmt.Errorf("Refusing to modify an unexpected source file: %s", outputFile)
	}
	if resolvedOutput != expected {
		return fmt.Errorf("Refusing to modify an unexpected source file: %s", outputFile)
	}
	data, err := os.ReadFile(outputFile)
	if err != nil {
		return err
	}
	content, err := PatchNetworkParams(string(data), network, genesisData, account, privateKey, balance)
	if err != nil {
		return err
	}
	if err := os.WriteFile(outputFile, []byte(content), 0o644); err != nil {
		return err
	}
	fmt.Printf("Updated %s genesis data and key in %s\n", network, outputFile)
	return nil
}

// LoadKeyPair loads and validates a saved keypair file.
func LoadKeyPair(path string) (KeyPair, bool) {
	data, err := os.ReadFile(path)
	if err != nil {
		fmt.Printf("Could not read keypair file %s: %v\n", path, err)
		return KeyPair{}, false
	}
	parsed, err := UnmarshalOrdered(data)
	if err != nil {
		fmt.Printf("Could not read keypair file %s: %v\n", path, err)
		return KeyPair{}, false
	}
	decoded, isObject := parsed.(*Object)
	if !isObject {
		fmt.Printf("Could not read keypair file %s: not a JSON object\n", path)
		return KeyPair{}, false
	}
	nonEmpty := func(key string) string {
		if value, ok := decoded.Get(key); ok {
			if text, isText := value.(string); isText && text != "" {
				return text
			}
		}
		return ""
	}
	keypair := KeyPair{
		PrivateKey: nonEmpty("private_key"),
		PublicKey:  nonEmpty("public_key"),
		Account:    nonEmpty("account"),
	}
	if keypair.PrivateKey == "" || keypair.PublicKey == "" || keypair.Account == "" {
		fmt.Printf("Keypair file is missing required fields: %s\n", path)
		return KeyPair{}, false
	}
	return keypair, true
}

// SaveKeyPair saves a keypair file without replacing an existing one.
func SaveKeyPair(path string, keypair KeyPair) bool {
	object := NewObject()
	object.Set("private_key", keypair.PrivateKey)
	object.Set("public_key", keypair.PublicKey)
	object.Set("account", keypair.Account)
	file, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		if errors.Is(err, os.ErrExist) {
			fmt.Printf("Refusing to overwrite existing keypair file: %s\n", path)
			return false
		}
		fmt.Printf("Could not save keypair file %s: %v\n", path, err)
		return false
	}
	if _, err := file.WriteString(Marshal(object) + "\n"); err != nil {
		file.Close()
		fmt.Printf("Could not save keypair file %s: %v\n", path, err)
		return false
	}
	if err := file.Chmod(0o600); err != nil {
		file.Close()
		fmt.Printf("Could not set permissions on %s: %v\n", path, err)
		return false
	}
	file.Close()
	return true
}

// GetOrCreateKeyPair offers to reuse or create a network-specific keypair.
// Input mirrors the Python original's prompts.
func GetOrCreateKeyPair(root, network string, nonInteractive bool, input func(prompt string) string) (KeyPair, bool) {
	path := KeyPairPath(root, network)
	if _, err := os.Stat(path); err == nil {
		prompt := fmt.Sprintf("Keypair file for %s already exists at %s. Reuse it? (Y/n)", network, path)
		var choice string
		if nonInteractive {
			choice = "y"
		} else {
			choice = strings.ToLower(input(prompt))
		}
		switch choice {
		case "", "y", "yes":
			keypair, ok := LoadKeyPair(path)
			if ok {
				return keypair, true
			}
			fmt.Println("The saved keypair is invalid; cannot safely reuse it.")
			return KeyPair{}, false
		case "n", "no":
			fmt.Println("A new keypair would overwrite the existing file. Aborting without changes.")
			return KeyPair{}, false
		default:
			fmt.Println("Please answer yes or no.")
			return KeyPair{}, false
		}
	}

	keypair, ok := GenerateKeyPair(root)
	if !ok {
		return KeyPair{}, false
	}
	if !SaveKeyPair(path, keypair) {
		fmt.Println("Could not safely save the new keypair; it will not be used.")
		return KeyPair{}, false
	}
	fmt.Printf("Keypair saved to: %s. Keep it secure!\n", path)
	return keypair, true
}

// RPCRequest posts one JSON-RPC action to a local node, bypassing environment
// proxies, and returns the decoded response object.
func RPCRequest(rpcURL string, payload map[string]any) (map[string]any, error) {
	encoded, err := json.Marshal(payload)
	if err != nil {
		return nil, err
	}
	client := &http.Client{
		Timeout: 10 * time.Second,
		Transport: &http.Transport{
			Proxy: func(*http.Request) (*url.URL, error) { return nil, nil },
		},
	}
	request, err := http.NewRequest(http.MethodPost, rpcURL, strings.NewReader(string(encoded)))
	if err != nil {
		return nil, err
	}
	request.Header.Set("Content-Type", "application/json")
	response, err := client.Do(request)
	if err != nil {
		return nil, err
	}
	defer response.Body.Close()
	if response.StatusCode < 200 || response.StatusCode > 299 {
		return nil, fmt.Errorf("HTTP Error %s", response.Status)
	}
	data, err := readAll(response)
	if err != nil {
		return nil, err
	}
	var decoded map[string]any
	if err := json.Unmarshal(data, &decoded); err != nil {
		return nil, errors.New("non-JSON response")
	}
	return decoded, nil
}

func readAll(response *http.Response) ([]byte, error) {
	return io.ReadAll(response.Body)
}

// ValidatePrivateKey reports whether key is 64 uppercase hexadecimal
// characters after trimming surrounding whitespace.
func ValidatePrivateKey(key string) bool {
	trimmed := strings.ToUpper(strings.TrimSpace(key))
	if len(trimmed) != 64 {
		return false
	}
	for _, character := range trimmed {
		if !strings.ContainsRune("0123456789ABCDEF", character) {
			return false
		}
	}
	return true
}

// BinaryIsFresh checks that the built binary is newer than the source file.
func BinaryIsFresh(binary, source string) bool {
	binaryInfo, err := os.Stat(binary)
	if err != nil {
		return false
	}
	sourceInfo, err := os.Stat(source)
	if err != nil {
		return false
	}
	return !binaryInfo.ModTime().Before(sourceInfo.ModTime())
}

// RebuildNode recompiles the node after network parameter changes. It runs an
// incremental make first; if the build directory is missing or the build
// fails, it falls back to a full cmake reconfigure and rebuild.
func RebuildNode(root string) bool {
	buildDir := NanoNodeDir(root)

	runBuild := func(args ...string) bool {
		fmt.Printf("Running build command: %s\n", strings.Join(args, " "))
		cmd := exec.Command(args[0], args[1:]...)
		cmd.Dir = buildDir
		cmd.Stdout = os.Stdout
		cmd.Stderr = os.Stderr
		return cmd.Run() == nil
	}
	cores := runtime.NumCPU()
	if cores < 1 {
		cores = 1
	}
	makeArgs := []string{fmt.Sprintf("-j%d", cores), "nano_node"}

	// Incremental build works when a configured build tree already exists.
	if _, err := os.Stat(filepath.Join(buildDir, "CMakeCache.txt")); err == nil {
		fmt.Println("\nRebuilding node (incremental)...")
		if runBuild(append([]string{"make"}, makeArgs...)...) {
			return true
		}
		fmt.Println("Incremental build failed; retrying with a full cmake reconfigure...")
	}

	fmt.Println("\nRebuilding node (full cmake configure)...")
	if !runBuild("cmake", ".") {
		fmt.Println("cmake configuration failed; cannot rebuild the node automatically.")
		fmt.Printf("Fix the build manually:\n   cd %s\n   cmake . && make -j$(nproc)\n", buildDir)
		return false
	}
	if !runBuild(append([]string{"make"}, makeArgs...)...) {
		fmt.Println("Build failed; cannot rebuild the node automatically.")
		fmt.Printf("Fix the build manually:\n   cd %s\n   make -j$(nproc)\n", buildDir)
		return false
	}
	return true
}
