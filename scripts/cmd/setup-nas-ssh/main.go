// Command setup-nas-ssh installs a dedicated SSH key on the staging NAS.
// It is the Go port of deploy/setup-nas-ssh.sh: it prompts for a password
// through ssh-copy-id, verifies key access, and never overwrites an existing
// keypair.
package main

import (
	"bufio"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
)

const host = "${WYRDCOIN_NAS_HOST}"

func main() {
	os.Exit(run())
}

func run() int {
	if len(os.Args) > 2 {
		fmt.Fprintf(os.Stderr, "Usage: %s [ssh-username]\n", os.Args[0])
		return 2
	}
	username := ""
	if len(os.Args) == 2 {
		username = os.Args[1]
	} else {
		fmt.Printf("SSH username for %s: ", host)
		reader := bufio.NewReader(os.Stdin)
		line, err := reader.ReadString('\n')
		if err != nil {
			fmt.Fprintln(os.Stderr, "Could not read the SSH username.")
			return 1
		}
		username = trimNewline(line)
	}
	if !validUsername(username) {
		fmt.Fprintln(os.Stderr, "Invalid SSH username.")
		return 2
	}
	target := username + "@" + host

	home, err := os.UserHomeDir()
	if err != nil {
		fmt.Fprintf(os.Stderr, "Cannot determine home directory: %v\n", err)
		return 1
	}
	key := filepath.Join(home, ".ssh", "${WYRDCOIN_SSH_KEY}")

	for _, command := range []string{"ssh", "ssh-keygen", "ssh-copy-id"} {
		if _, err := exec.LookPath(command); err != nil {
			fmt.Fprintf(os.Stderr, "Missing command: %s\n", command)
			return 1
		}
	}

	if !fileExists(key) && !fileExists(key+".pub") {
		if err := os.MkdirAll(filepath.Dir(key), 0o700); err != nil {
			fmt.Fprintf(os.Stderr, "Could not create %s: %v\n", filepath.Dir(key), err)
			return 1
		}
		// ssh-keygen prompts for the passphrase interactively, like the
		// original script.
		keygen := exec.Command("ssh-keygen", "-t", "ed25519",
			"-C", "wyrdcoin-staging@"+host, "-f", key)
		keygen.Stdin = os.Stdin
		keygen.Stdout = os.Stdout
		keygen.Stderr = os.Stderr
		if err := keygen.Run(); err != nil {
			return exitStatus(err)
		}
	}
	if !fileExists(key) || !fileExists(key+".pub") {
		fmt.Fprintf(os.Stderr, "Expected both %s and %s.pub; refusing to overwrite either.\n", key, key)
		return 1
	}

	// Require the known host key; do not send a password to an unverified host.
	copyID := exec.Command("ssh-copy-id", "-i", key+".pub",
		"-o", "StrictHostKeyChecking=yes", target)
	copyID.Stdin = os.Stdin
	copyID.Stdout = os.Stdout
	copyID.Stderr = os.Stderr
	if err := copyID.Run(); err != nil {
		return exitStatus(err)
	}

	// Verify that the newly installed identity works without an account password.
	verify := exec.Command("ssh", "-i", key,
		"-o", "IdentitiesOnly=yes",
		"-o", "StrictHostKeyChecking=yes",
		"-o", "PreferredAuthentications=publickey",
		target, "true")
	verify.Stdin = os.Stdin
	verify.Stdout = os.Stdout
	verify.Stderr = os.Stderr
	if err := verify.Run(); err != nil {
		return exitStatus(err)
	}
	fmt.Printf("Key access verified. Connect with:\n  ssh -i '%s' -o IdentitiesOnly=yes '%s'\n", key, target)
	return 0
}

var usernamePattern = regexp.MustCompile(`^[a-zA-Z0-9_][a-zA-Z0-9_.-]*$`)

func validUsername(username string) bool {
	return usernamePattern.MatchString(username)
}

func fileExists(path string) bool {
	info, err := os.Stat(path)
	return err == nil && !info.IsDir()
}

func trimNewline(s string) string {
	for len(s) > 0 && (s[len(s)-1] == '\n' || s[len(s)-1] == '\r') {
		s = s[:len(s)-1]
	}
	return s
}

func exitStatus(err error) int {
	var exitErr *exec.ExitError
	if errors.As(err, &exitErr) {
		return exitErr.ExitCode()
	}
	return 1
}
