// Command staging-send transfers WYRD from the dev or beta genesis account to
// a target account over a loopback RPC endpoint (normally reached through an
// SSH tunnel). The genesis key is read from a protected file, environment
// variable, or the beta keypair file; it is never accepted on the command line
// and is never printed.
package main

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/wyrdcoin/scripts/internal/devsend"
	"github.com/wyrdcoin/scripts/internal/repodir"
	"github.com/wyrdcoin/scripts/internal/stagingsend"
)

const usage = "usage: staging-send [-h] [--network {dev,beta}] [--rpc-url URL] [--key-file PATH] [--yes] target amount\n"

const helpText = "Send WYRD from a dev or beta network's genesis account.\n" +
	"\n" +
	"positional arguments:\n" +
	"  target                recipient account ID\n" +
	"  amount                positive amount in WYRD (up to 30 decimal places; 1 WYRD = 10^30 raw units)\n" +
	"\n" +
	"options:\n" +
	"  -h, --help            show this help message and exit\n" +
	"  --network {dev,beta}  expected network (default: dev)\n" +
	"  --rpc-url URL         loopback RPC; defaults to port 24500 for dev or 55000 for beta\n" +
	"  --key-file PATH       raw genesis private key file (mode 600)\n" +
	"  --yes                 skip the interactive confirmation prompt\n" +
	"\n" +
	"The key may also be provided through WYRD_GENESIS_PRIVATE_KEY. For beta,\n" +
	"the default source is genesis_beta_keypair.json in the repository root\n" +
	"(mode 600). The key is never accepted on the command line or printed.\n"

func loadPrivateKey(opts options, env func(string) string) (string, error) {
	if opts.keyFile != "" || strings.TrimSpace(env(stagingsend.KeyEnvVar)) != "" || opts.network != "beta" {
		return stagingsend.LoadPrivateKey(env, opts.keyFile)
	}
	root, err := repodir.Root()
	if err != nil {
		return "", err
	}
	return stagingsend.LoadBetaPrivateKey(filepath.Join(root, "genesis_beta_keypair.json"))
}

func main() {
	os.Exit(run(os.Args[1:], os.Stdin, os.Stdout, os.Stderr, os.Getenv))
}

type options struct {
	target    string
	amount    string
	network   string
	rpcURL    string
	rpcSet    bool
	keyFile   string
	assumeYes bool
}

func parseArgs(args []string) (options, error) {
	var opts options
	opts.network = "dev"
	var positionals []string
	for i := 0; i < len(args); i++ {
		arg := args[i]
		if strings.HasPrefix(arg, "--") {
			name, value, hasValue := strings.Cut(arg[2:], "=")
			switch name {
			case "network", "rpc-url", "key-file":
				if !hasValue {
					if i+1 >= len(args) {
						return opts, fmt.Errorf("argument --%s: expected one argument", name)
					}
					i++
					value = args[i]
				}
				switch name {
				case "network":
					if value != "dev" && value != "beta" {
						return opts, fmt.Errorf("argument --network: invalid choice %q (choose from 'dev', 'beta')", value)
					}
					opts.network = value
				case "rpc-url":
					opts.rpcURL = value
					opts.rpcSet = true
				case "key-file":
					opts.keyFile = value
				}
			case "yes":
				if hasValue {
					return opts, fmt.Errorf("argument --yes: does not accept a value")
				}
				opts.assumeYes = true
			default:
				return opts, fmt.Errorf("unrecognized arguments: %s", arg)
			}
			continue
		}
		if strings.HasPrefix(arg, "-") && arg != "-" {
			return opts, fmt.Errorf("unrecognized arguments: %s", arg)
		}
		if len(positionals) >= 2 {
			return opts, fmt.Errorf("unrecognized arguments: %s", arg)
		}
		positionals = append(positionals, arg)
	}
	if len(positionals) >= 1 {
		opts.target = positionals[0]
	}
	if len(positionals) >= 2 {
		opts.amount = positionals[1]
	}
	if !opts.rpcSet {
		port := stagingsend.DefaultRPCPort
		if opts.network == "beta" {
			port = stagingsend.BetaDefaultRPCPort
		}
		opts.rpcURL = "http://127.0.0.1:" + strconv.Itoa(port)
	}
	if opts.target == "" || opts.amount == "" {
		missing := []string{}
		if opts.target == "" {
			missing = append(missing, "target")
		}
		if opts.amount == "" {
			missing = append(missing, "amount")
		}
		return opts, fmt.Errorf("the following arguments are required: %s", strings.Join(missing, ", "))
	}
	return opts, nil
}

func run(args []string, stdin io.Reader, stdout, stderr io.Writer, env func(string) string) int {
	if len(args) > 0 && (args[0] == "-h" || args[0] == "--help") {
		fmt.Fprint(stdout, helpText)
		return 0
	}
	opts, err := parseArgs(args)
	if err != nil {
		fmt.Fprint(stderr, usage)
		fmt.Fprintf(stderr, "staging-send: error: %v\n", err)
		return 2
	}
	host, port, err := stagingsend.ParseNetworkRPCURL(opts.rpcURL, opts.network)
	if err != nil {
		fmt.Fprint(stderr, usage)
		fmt.Fprintf(stderr, "staging-send: error: %v\n", err)
		return 2
	}
	if !devsend.ValidAccount(opts.target) {
		fmt.Fprint(stderr, usage)
		fmt.Fprintln(stderr, "staging-send: error: invalid target account ID")
		return 2
	}
	amount, err := devsend.WyrdAmount(opts.amount)
	if err != nil {
		fmt.Fprintf(stderr, "staging-send: %v\n", err)
		return 1
	}
	key, err := loadPrivateKey(opts, env)
	if err != nil {
		fmt.Fprintf(stderr, "staging-send: %v\n", err)
		return 1
	}
	client := &devsend.HTTPClient{Host: host, Port: port}
	hash, err := stagingsend.Send(client, stagingsend.Request{
		Network:    opts.network,
		RPCURL:     opts.rpcURL,
		Target:     opts.target,
		Amount:     amount,
		AmountText: opts.amount,
		Key:        key,
		AssumeYes:  opts.assumeYes,
	}, stdin, stdout)
	if err != nil {
		fmt.Fprintf(stderr, "staging-send: %v\n", err)
		return 1
	}
	fmt.Fprintln(stdout, hash)
	return 0
}
