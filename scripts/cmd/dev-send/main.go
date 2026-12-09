// Command dev-send sends raw units from the bundled development network's
// genesis account. It is the Go port of backend/scripts/dev-send.py.
package main

import (
	"fmt"
	"io"
	"os"
	"strconv"
	"strings"

	"github.com/wyrdcoin/scripts/internal/devsend"
)

const usage = "usage: dev-send [-h] [--rpc-host {::1,127.0.0.1}] [--rpc-port RPC_PORT] target amount\n"

const description = "Send raw units from the bundled development network's genesis account.\n"

const helpText = "Send raw units from the bundled development network's genesis account.\n" +
	"\n" +
	"positional arguments:\n" +
	"  target                recipient account ID\n" +
	"  amount                positive whole number in raw units\n" +
	"\n" +
	"options:\n" +
	"  -h, --help            show this help message and exit\n" +
	"  --rpc-host {::1,127.0.0.1}\n" +
	"                        (default: ::1)\n" +
	"  --rpc-port RPC_PORT   dev node RPC port (default: 45000)\n"

func main() {
	os.Exit(run(os.Args[1:], os.Stdout, os.Stderr))
}

type options struct {
	target  string
	amount  string
	rpcHost string
	rpcPort int
	rpcSet  bool
}

// parseArgs mirrors the argparse interface of the Python original: two
// positional arguments plus --rpc-host and --rpc-port, each accepting the
// "--flag value" and "--flag=value" forms, in any order relative to the
// positionals.
func parseArgs(args []string) (options, error) {
	var opts options
	var positionals []string
	for i := 0; i < len(args); i++ {
		arg := args[i]
		if strings.HasPrefix(arg, "--") {
			name, value, hasValue := strings.Cut(arg[2:], "=")
			switch name {
			case "rpc-host", "rpc-port":
				if !hasValue {
					if i+1 >= len(args) {
						return opts, fmt.Errorf("argument --%s: expected one argument", name)
					}
					i++
					value = args[i]
				}
				if name == "rpc-host" {
					if value != "::1" && value != "127.0.0.1" {
						return opts, fmt.Errorf("argument --rpc-host: invalid choice: %q (choose from '::1', '127.0.0.1')", value)
					}
					opts.rpcHost = value
					continue
				}
				port, err := strconv.Atoi(value)
				if err != nil {
					return opts, fmt.Errorf("argument --rpc-port: invalid int value: %q", value)
				}
				opts.rpcPort = port
				opts.rpcSet = true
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

func run(args []string, stdout, stderr io.Writer) int {
	if len(args) > 0 && (args[0] == "-h" || args[0] == "--help") {
		fmt.Fprint(stdout, helpText)
		return 0
	}
	opts, err := parseArgs(args)
	if err != nil {
		fmt.Fprint(stderr, usage)
		fmt.Fprintf(stderr, "dev-send: error: %v\n", err)
		return 2
	}
	if opts.rpcHost == "" {
		opts.rpcHost = "::1"
	}
	if !opts.rpcSet {
		opts.rpcPort = 45000
	}
	if opts.rpcPort < 1 || opts.rpcPort > 65535 {
		fmt.Fprint(stderr, usage)
		fmt.Fprintln(stderr, "dev-send: error: RPC port must be between 1 and 65535")
		return 2
	}
	if !devsend.ValidAccount(opts.target) {
		fmt.Fprint(stderr, usage)
		fmt.Fprintln(stderr, "dev-send: error: invalid target account ID")
		return 2
	}

	amount, err := devsend.RawAmount(opts.amount)
	if err != nil {
		fmt.Fprintf(stderr, "dev-send: %v\n", err)
		return 1
	}
	client := &devsend.HTTPClient{Host: opts.rpcHost, Port: opts.rpcPort}
	reference, err := devsend.Send(client, opts.target, amount)
	if err != nil {
		fmt.Fprintf(stderr, "dev-send: %v\n", err)
		return 1
	}
	fmt.Fprintln(stdout, reference)
	return 0
}
