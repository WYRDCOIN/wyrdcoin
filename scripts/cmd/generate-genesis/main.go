// Command generate-genesis generates genesis data for Wyrdcoin using the
// bundled node CLI. It is the Go port of the root generate_genesis.py script.
package main

import (
	"bufio"
	"fmt"
	"math/big"
	"os"
	"strings"

	"github.com/wyrdcoin/scripts/internal/genesis"
	"github.com/wyrdcoin/scripts/internal/repodir"
)

const docstring = `Generate genesis data for Wyrdcoin using the node CLI.

Usage:
  generate-genesis [command] [options]

Commands:
  generate          Generate genesis for a selected network (default: dev)
  generate-keypair  Reuse or create a network-specific keypair
  load-key          Load the genesis key into a running node's RPC wallet
                    so it votes and confirms its own blocks
  help              Show this help

Options (for ` + "`generate`" + `):
  --network, -n NAME     Network type: dev, test, beta, or live (default: dev)
  --supply, -s NANO      Initial supply in nano (default: 100000000)
  --account ADDRESS      Account address to use for the genesis block
  --private-key HEX      Private key (hex) matching --account
  --yes, -y              Accept all defaults / reuse existing keypairs,
                         never prompting

If --account is not given, the script reuses or creates the network-specific
keypair file (genesis_<network>_keypair.json). All arguments are optional;
when a value is missing the script falls back to interactive prompts.

Options (for ` + "`load-key`" + `):
  --rpc-url URL     Node RPC endpoint (default: http://[::1]:45000)
  --account ADDRESS / --private-key HEX   Key to load, instead of the
                      network-specific keypair file

Examples:
  generate-genesis generate
  generate-genesis generate --network dev --supply 1000000000 --yes
  generate-genesis generate-keypair --network test --yes
  # A single-node dev chain needs the genesis key loaded into the node so
  # it has a representative to confirm blocks:
  nano_node --daemon --network dev --data_path ./nano_data/dev \
    --enable_rpc --rpcconfig enable_control=true
  generate-genesis load-key --network dev
`

func printHelp() {
	fmt.Print("usage: generate-genesis [-h] [--network NAME] [--supply NANO]\n" +
		"                     [--account ADDRESS] [--private-key HEX] [--rpc-url URL]\n" +
		"                     [--yes] [command]\n\n")
	fmt.Print(docstring)
	fmt.Print("\npositional arguments:\n")
	fmt.Print("  command               generate, generate-keypair, load-key, or help\n")
	fmt.Print("\noptions:\n")
	fmt.Print("  -h, --help            show this help message and exit\n")
	fmt.Print("  --network, -n NAME    Network type: dev, test, beta, or live\n")
	fmt.Print("  --supply, -s NANO     Initial supply in nano\n")
	fmt.Print("  --account ADDRESS     Account address for the genesis block\n")
	fmt.Print("  --private-key HEX     Private key (hex) matching --account\n")
	fmt.Print("  --rpc-url URL         Node RPC endpoint for load-key (default: http://[::1]:45000)\n")
	fmt.Print("  --yes, -y             Accept defaults / reuse existing keypairs without prompting\n")
}

type options struct {
	command    string
	network    string
	supply     *big.Int
	account    string
	privateKey string
	rpcURL     string
	yes        bool
	networkSet bool
	supplySet  bool
}

// parseArgs mirrors the Python original's argparse interface: one optional
// command positional plus the shared flags, in any order. It supports the
// "--flag value", "--flag=value", and short (-n, -s, -y) forms. Unlike
// argparse it does not accept abbreviated long flags.
func parseArgs(args []string) (options, error) {
	var opts options
	opts.command = "help"
	commandSeen := false
	for i := 0; i < len(args); i++ {
		arg := args[i]
		if arg == "-h" || arg == "--help" {
			printHelp()
			os.Exit(0)
		}
		if arg == "--yes" || arg == "-y" {
			opts.yes = true
			continue
		}
		flag := ""
		var inline string
		hasInline := false
		switch arg {
		case "-n", "--network":
			flag = "network"
		case "-s", "--supply":
			flag = "supply"
		case "--account":
			flag = "account"
		case "--private-key":
			flag = "private-key"
		case "--rpc-url":
			flag = "rpc-url"
		default:
			if strings.HasPrefix(arg, "--") {
				name, value, found := strings.Cut(arg[2:], "=")
				switch name {
				case "network":
					flag, inline, hasInline = "network", value, found
				case "supply":
					flag, inline, hasInline = "supply", value, found
				case "account":
					flag, inline, hasInline = "account", value, found
				case "private-key":
					flag, inline, hasInline = "private-key", value, found
				case "rpc-url":
					flag, inline, hasInline = "rpc-url", value, found
				default:
					return opts, fmt.Errorf("unrecognized arguments: %s", arg)
				}
			} else if strings.HasPrefix(arg, "-") && arg != "-" {
				return opts, fmt.Errorf("unrecognized arguments: %s", arg)
			} else {
				if commandSeen {
					return opts, fmt.Errorf("unrecognized arguments: %s", arg)
				}
				opts.command = arg
				commandSeen = true
				continue
			}
		}
		var value string
		if hasInline {
			value = inline
		} else {
			if i+1 >= len(args) {
				return opts, fmt.Errorf("argument --%s: expected one argument", flag)
			}
			i++
			value = args[i]
		}
		switch flag {
		case "network":
			opts.network = strings.ToLower(value)
			opts.networkSet = true
		case "supply":
			supply, ok := new(big.Int).SetString(strings.TrimSpace(value), 10)
			if !ok {
				return opts, fmt.Errorf("argument --supply/-s: invalid int value: %q", value)
			}
			opts.supply = supply
			opts.supplySet = true
		case "account":
			opts.account = value
		case "private-key":
			opts.privateKey = value
		case "rpc-url":
			opts.rpcURL = value
		}
	}
	return opts, nil
}

// getUserInput reads input, applying the default when the response is empty.
// In non-interactive mode the prompt is skipped entirely and the default (or
// an empty string) is returned, like the Python original.
func getUserInput(prompt string, def string, hasDefault bool, nonInteractive bool) string {
	if nonInteractive {
		return def
	}
	if hasDefault {
		fmt.Printf("%s [%s]: ", prompt, def)
	} else {
		fmt.Printf("%s: ", prompt)
	}
	reader := bufio.NewReader(os.Stdin)
	response, _ := reader.ReadString('\n')
	response = strings.TrimSpace(response)
	if response != "" {
		return response
	}
	return def
}

func main() {
	os.Exit(run(os.Args[1:]))
}

func run(args []string) int {
	opts, err := parseArgs(args)
	if err != nil {
		printHelp()
		fmt.Fprintf(os.Stderr, "generate-genesis: error: %v\n", err)
		return 2
	}

	root, err := repodir.Root()
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}

	command := strings.ToLower(opts.command)
	if command == "prod" {
		command = "generate"
	}
	switch command {
	case "help", "-h":
		printHelp()
		return 0
	case "load-key":
		return loadGenesisKey(root, opts)
	case "generate", "generate-keypair":
	default:
		fmt.Printf("Unknown command: %s\nUse 'help' for available commands\n", command)
		return 1
	}

	nonInteractive := opts.yes
	if !genesis.CheckBinaryExists(root) {
		fmt.Printf("nano_node binary not found at %s\nPlease build the node first.\n", genesis.NodeBinary(root))
		return 1
	}

	if command == "generate-keypair" {
		network := opts.network
		if !opts.networkSet {
			network = strings.ToLower(getUserInput("Network type (dev/test/beta/live)", "dev", true, nonInteractive))
		}
		if _, known := genesis.NetworkTypes[network]; !known {
			fmt.Println("Invalid network type. Use: dev, test, beta, or live")
			return 1
		}
		if _, ok := genesis.GetOrCreateKeyPair(root, network, nonInteractive, promptInput); !ok {
			return 1
		}
		return 0
	}

	supply := big.NewInt(100000000)
	network := opts.network
	if !opts.networkSet {
		network = strings.ToLower(getUserInput("Network type (dev/test/beta/live)", "dev", true, nonInteractive))
	}
	if _, known := genesis.NetworkTypes[network]; !known {
		fmt.Println("Invalid network type. Use: dev, test, beta, or live")
		return 1
	}
	if opts.supplySet {
		supply = opts.supply
	} else {
		response := getUserInput("Initial supply in nano", supply.String(), true, nonInteractive)
		parsed, ok := new(big.Int).SetString(strings.TrimSpace(response), 10)
		if !ok {
			fmt.Println("Invalid supply amount. Please enter a positive whole number.")
			return 1
		}
		supply = parsed
	}
	if supply.Sign() <= 0 {
		fmt.Println("Invalid supply amount. Please enter a positive whole number.")
		return 1
	}

	account := opts.account
	if account == "" && !nonInteractive {
		account = getUserInput("Account address (leave empty to reuse or create a keypair)", "", false, nonInteractive)
	}
	var keypair genesis.KeyPair
	if account != "" {
		privateKey := opts.privateKey
		if privateKey == "" && !nonInteractive {
			privateKey = getUserInput("Private key (hex)", "", false, nonInteractive)
		}
		if privateKey == "" {
			fmt.Println("Private key is required for existing accounts")
			return 1
		}
		keypair = genesis.KeyPair{PrivateKey: privateKey, Account: account}
	} else {
		created, ok := genesis.GetOrCreateKeyPair(root, network, nonInteractive, promptInput)
		if !ok {
			return 1
		}
		keypair = created
		account = keypair.Account
	}

	result, ok := genesis.GenerateGenesisBlock(root, keypair.PrivateKey, account, supply)
	if !ok {
		return 1
	}
	blockAccount, _ := result.Block.Get("account")
	blockAccountText, _ := blockAccount.(string)
	if blockAccountText != account {
		fmt.Println("Generated genesis account does not match the selected account. " +
			"Source code was not modified. Check that the keypair matches the account.")
		return 1
	}

	fmt.Printf("\nGenesis block generated:\n%s\n", genesis.Marshal(result.Block))
	genesisData := genesis.Marshal(result.Block)
	balance := new(big.Int).Mul(supply, genesis.NanoRawRatio).String()
	if err := genesis.PatchGenesisFile(root, genesis.NetworkParamsCPP(root), network, genesisData, account, keypair.PrivateKey, balance); err != nil {
		fmt.Fprintf(os.Stderr, "generate-genesis: %v\n", err)
		return 1
	}
	fmt.Printf("\nModified file: %s\n", genesis.NetworkParamsCPP(root))
	if !genesis.RebuildNode(root) {
		return 1
	}
	if !genesis.BinaryIsFresh(genesis.NodeBinary(root), genesis.NetworkParamsCPP(root)) {
		fmt.Println("Warning: the nano_node binary is older than the modified source; verify the rebuild.")
	}
	fmt.Printf("\nTest the genesis with: ./nano_node --network %s --data_path /tmp/%s_test --initialize\n", network, network)
	return 0
}

// promptInput is the interactive prompt callback used when a prompt callback
// is needed (for example by GetOrCreateKeyPair).
func promptInput(prompt string) string {
	reader := bufio.NewReader(os.Stdin)
	response, _ := reader.ReadString('\n')
	return strings.TrimSpace(response)
}

func loadGenesisKey(root string, opts options) int {
	network := opts.network
	if network == "" {
		network = "dev"
	}
	network = strings.ToLower(network)
	var account, privateKey string
	if opts.account != "" && opts.privateKey != "" {
		account, privateKey = opts.account, opts.privateKey
	} else {
		keypair, ok := genesis.LoadKeyPair(genesis.KeyPairPath(root, network))
		if !ok {
			fmt.Printf("No keypair file for network %s; pass --account and --private-key instead.\n", network)
			return 1
		}
		account, privateKey = keypair.Account, keypair.PrivateKey
	}
	trimmedKey := strings.ToUpper(strings.TrimSpace(privateKey))
	if len(trimmedKey) != 64 || strings.Trim(trimmedKey, "0123456789ABCDEF") != "" {
		fmt.Printf("Private key must be exactly 64 hexadecimal characters: %s\n", genesis.ReprString(trimmedKey))
		return 1
	}

	rpcURL := opts.rpcURL
	if rpcURL == "" {
		rpcURL = genesis.DefaultRPCURL
	}
	wallet, err := genesis.RPCRequest(rpcURL, map[string]any{"action": "wallet_create"})
	if err != nil {
		return nodeUnreachable(rpcURL, err)
	}
	walletID, _ := wallet["wallet"].(string)
	if walletID == "" {
		fmt.Printf("wallet_create returned no wallet id: %s\n", genesis.ReprJSON(wallet))
		return 1
	}
	fmt.Printf("Created node wallet %s\n", walletID)

	result, err := genesis.RPCRequest(rpcURL, map[string]any{
		"action": "wallet_add",
		"wallet": walletID,
		"key":    trimmedKey,
		"work":   "false",
	})
	if err != nil {
		return nodeUnreachable(rpcURL, err)
	}
	loadedAccount, _ := result["account"].(string)
	if loadedAccount != account {
		fmt.Printf("wallet_add did not load the genesis account: %s\n", genesis.ReprJSON(result))
		return 1
	}
	fmt.Printf("Loaded genesis account %s into the node wallet\n", loadedAccount)

	online, err := genesis.RPCRequest(rpcURL, map[string]any{"action": "representatives_online"})
	if err != nil {
		return nodeUnreachable(rpcURL, err)
	}
	if representativeOnline(online, account) {
		fmt.Println("Genesis account is online as a representative and can confirm its own blocks.")
	} else {
		fmt.Println("Genesis account is loaded but not yet listed online; give the node a moment and re-check 'representatives_online'.")
	}

	fmt.Printf("\nThe key is persisted in the node's wallets database; you only need this once.\nVerify confirmation with: curl -s -d '{\"action\":\"confirmation_active\"}' %s\n", rpcURL)
	return 0
}

// representativeOnline mirrors the Python `account in representatives` check,
// which covers both a string substring and a list membership.
func representativeOnline(response map[string]any, account string) bool {
	switch representatives := response["representatives"].(type) {
	case string:
		return strings.Contains(representatives, account)
	case []any:
		for _, item := range representatives {
			if text, ok := item.(string); ok && text == account {
				return true
			}
		}
	}
	return false
}

func nodeUnreachable(rpcURL string, err error) int {
	if err.Error() == "non-JSON response" {
		fmt.Println("Node RPC returned a non-JSON response; is that endpoint a nano RPC?")
		return 1
	}
	fmt.Printf("Could not reach the node RPC at %s: %v\n", rpcURL, err)
	fmt.Println("Start the node with RPC enabled first, e.g.:")
	fmt.Println("  nano_node --daemon --network dev --data_path ./nano_data/dev \\")
	fmt.Println("    --enable_rpc --rpcconfig enable_control=true")
	return 1
}
