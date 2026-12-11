package main

import (
	"bytes"
	"strings"
	"testing"
)

func TestParseArgs(t *testing.T) {
	opts, err := parseArgs([]string{"wyrd_111111111111111111111111111111111111111111111111111111", "1.5"})
	if err != nil || opts.target == "" || opts.amount != "1.5" || opts.rpcURL != "http://127.0.0.1:24500" || opts.network != "dev" || opts.keyFile != "" || opts.assumeYes {
		t.Errorf("parseArgs positionals = %+v, %v", opts, err)
	}
	opts, err = parseArgs([]string{"--rpc-url=http://127.0.0.1:1234", "--key-file", "/tmp/k", "--yes", "acct", "2"})
	if err != nil || opts.rpcURL != "http://127.0.0.1:1234" || opts.keyFile != "/tmp/k" || !opts.assumeYes {
		t.Errorf("parseArgs flags = %+v, %v", opts, err)
	}
	opts, err = parseArgs([]string{"--rpc-url", "http://[::1]:9999", "acct", "2"})
	if err != nil || opts.rpcURL != "http://[::1]:9999" {
		t.Errorf("parseArgs --rpc-url value form = %+v, %v", opts, err)
	}
	opts, err = parseArgs([]string{"--network", "beta", "acct", "1"})
	if err != nil || opts.network != "beta" || opts.rpcURL != "http://127.0.0.1:55000" {
		t.Errorf("parseArgs beta defaults = %+v, %v", opts, err)
	}
	opts, err = parseArgs([]string{"--network=beta", "--rpc-url=http://127.0.0.1:15500", "acct", "1"})
	if err != nil || opts.network != "beta" || opts.rpcURL != "http://127.0.0.1:15500" {
		t.Errorf("parseArgs beta explicit RPC = %+v, %v", opts, err)
	}
	for _, args := range [][]string{
		{},
		{"only-target"},
		{"a", "b", "c"},
		{"--unknown", "x", "y"},
		{"--network", "live", "a", "b"},
		{"--rpc-url"},
		{"--yes=true", "a", "b"},
		{"-x", "a", "b"},
	} {
		if _, err := parseArgs(args); err == nil {
			t.Errorf("parseArgs(%v) accepted invalid arguments", args)
		}
	}
}

func TestHelp(t *testing.T) {
	var stdout, stderr bytes.Buffer
	if code := run([]string{"--help"}, strings.NewReader(""), &stdout, &stderr, func(string) string { return "" }); code != 0 {
		t.Fatalf("run(--help) = %d", code)
	}
	for _, want := range []string{"target", "amount", "--network", "beta", "--key-file", "--rpc-url", "WYRD_GENESIS_PRIVATE_KEY", "genesis_beta_keypair.json"} {
		if !strings.Contains(stdout.String(), want) {
			t.Errorf("help output is missing %q", want)
		}
	}
}

func TestRunRejectsUnsafeEndpointsBeforeRPC(t *testing.T) {
	var stdout, stderr bytes.Buffer
	env := func(string) string { return "" }
	target := "wyrd_1" + strings.Repeat("1", 59)
	// A non-loopback endpoint must be refused before any network access.
	code := run([]string{"--rpc-url", "http://10.0.0.5:24500", target, "1"}, strings.NewReader(""), &stdout, &stderr, env)
	if code != 2 || !strings.Contains(stderr.String(), "loopback") {
		t.Errorf("run(non-loopback) = %d, stderr: %s", code, stderr.String())
	}
	// A missing key must be refused before any network access.
	code = run([]string{target, "1"}, strings.NewReader(""), &stdout, &stderr, env)
	if code != 1 || !strings.Contains(stderr.String(), "WYRD_GENESIS_PRIVATE_KEY") {
		t.Errorf("run(missing key) = %d, stderr: %s", code, stderr.String())
	}
	// An invalid amount must be refused before any network access.
	code = run([]string{target, "abc"}, strings.NewReader(""), &stdout, &stderr, env)
	if code != 1 {
		t.Errorf("run(invalid amount) = %d, stderr: %s", code, stderr.String())
	}
	// A negative amount is rejected at parse time.
	code = run([]string{target, "-1"}, strings.NewReader(""), &stdout, &stderr, env)
	if code != 2 {
		t.Errorf("run(negative amount) = %d, stderr: %s", code, stderr.String())
	}
}
