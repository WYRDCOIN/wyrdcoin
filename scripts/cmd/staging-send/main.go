// Command staging-send bootstraps funds on the deployed staging network: it
// transfers a given amount of WYRD from the staging genesis account to a given
// account over the node's loopback RPC (reached through an SSH tunnel). The
// genesis private key is read from a protected file or environment variable,
// never from the command line, and is never printed. Amounts are given in WYRD
// (1 WYRD = 10^30 raw units) and are converted to exact raw units before
// submission.
package main

import (
	"fmt"
	"io"
	"os"
	"strconv"
	"strings"

	"github.com/wyrdcoin/scripts/internal/devsend"
	"github.com/wyrdcoin/scripts/internal/stagingsend"
)

const usage = "usage: staging-send [-h] [--rpc-url URL] [--key-file PATH] [--yes] target amount\n"

const helpText = "Send WYRD from the staging deployment's genesis account.\n" +
	"\n" +
	"positional arguments:\n" +
	"  target                recipient account ID\n" +
	"  amount                positive amount in WYRD (up to 30 decimal places; 1 WYRD = 10^30 raw units)\n" +
	"\n" +
	"options:\n" +
	"  -h, --help            show this help message and exit\n" +
	"  --rpc-url URL         staging node RPC endpoint, loopback only\n" +
	"                        (default: http://127.0.0.1:24500)\n" +
	"  --key-file PATH       file containing the genesis private key (hex);\n" +
	"                        the file must be readable only by its owner\n" +
	"  --yes                 skip the interactive confirmation prompt\n" +
	"\n" +
	"The genesis private key may also be provided through the\n" +
	"WYRD_GENESIS_PRIVATE_KEY environment variable. The key is never\n" +
	"accepted on the command line and is never printed.\n"

func main() {
	os.Exit(run(os.Args[1:], os.Stdin, os.Stdout, os.Stderr, os.Getenv))
}

type options struct {
	target    string
	amount    string
	rpcURL    string
	keyFile   string
	assumeYes bool
}

func parseArgs(args []string) (options, error) {
	var opts options
	opts.rpcURL = "http://127.0.0.1:" + strconv.Itoa(stagingsend.DefaultRPCPort)
	var positionals []string
	for i := 0; i < len(args); i++ {
		arg := args[i]
		if strings.HasPrefix(arg, "--") {
			name, value, hasValue := strings.Cut(arg[2:], "=")
			switch name {
			case "rpc-url", "key-file":
				if !hasValue {
					if i+1 >= len(args) {
						return opts, fmt.Errorf("argument --%s: expected one argument", name)
					}
					i++
					value = args[i]
				}
				if name == "rpc-url" {
					opts.rpcURL = value
					continue
				}
				opts.keyFile = value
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
	host, port, err := stagingsend.ParseRPCURL(opts.rpcURL)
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
	key, err := stagingsend.LoadPrivateKey(env, opts.keyFile)
	if err != nil {
		fmt.Fprintf(stderr, "staging-send: %v\n", err)
		return 1
	}
	client := &devsend.HTTPClient{Host: host, Port: port}
	hash, err := stagingsend.Send(client, stagingsend.Request{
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
