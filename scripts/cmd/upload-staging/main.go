// Command upload-staging copies a completed staging bundle to the NAS over
// SSH. It is the Go port of deploy/upload-staging.sh: it verifies the bundle
// checksums locally, streams a tar over SSH, and unpacks and verifies it in a
// new release directory on the NAS. It does not run Docker or change
// services.
package main

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/wyrdcoin/scripts/internal/nasconfig"
)

var (
	releasePattern = regexp.MustCompile(`^WYRDCOIN_RELEASE=([0-9]{8}T[0-9]{6}Z-[a-f0-9]{12}-[a-f0-9]{12})$`)
	files          = []string{"compose.yaml", "compose.beta.yaml", "release.env", "BUILD_INFO", "images.tar.gz", "SHA256SUMS"}
)

const remoteScript = `
    set -eu
    umask 077
    dest="$HOME/wyrdcoin-staging-%s"
    tmp=$(mktemp -d "$HOME/.wyrdcoin-upload.XXXXXX")
    trap 'rm -rf -- "$tmp"' 0
    cd "$tmp"
    tar -xf -
    sha256sum -c SHA256SUMS
    mkdir "$dest"
    mv compose.yaml compose.beta.yaml release.env BUILD_INFO images.tar.gz SHA256SUMS "$dest/"
    printf 'Uploaded: %%s\n' "$dest"
`

func main() {
	os.Exit(run())
}

func run() int {
	if len(os.Args) != 2 {
		usage()
		return 2
	}
	bundle := os.Args[1]
	info, err := os.Stat(bundle)
	if err != nil || !info.IsDir() {
		usage()
		return 2
	}
	cfg, err := nasconfig.Load()
	if err != nil {
		fmt.Fprintf(os.Stderr, "upload-staging: %v\n", err)
		return 2
	}
	target := cfg.User + "@" + cfg.Host
	keyInfo, err := os.Stat(cfg.SSHKey)
	if err != nil || !keyInfo.Mode().IsRegular() {
		fmt.Fprintln(os.Stderr, "upload-staging: configured SSH key is not a regular file")
		return 1
	}

	data, err := os.ReadFile(filepath.Join(bundle, "release.env"))
	if err != nil {
		fmt.Fprintf(os.Stderr, "Cannot read %s/release.env: %v\n", bundle, err)
		return 1
	}
	firstLine := string(data)
	if idx := strings.IndexByte(firstLine, '\n'); idx >= 0 {
		firstLine = firstLine[:idx]
	}
	match := releasePattern.FindStringSubmatch(firstLine)
	if match == nil {
		fmt.Fprintln(os.Stderr, "Invalid bundle release tag.")
		return 1
	}
	release := match[1]

	// Verify the bundle checksums before sending anything.
	check := exec.Command("sha256sum", "-c", "SHA256SUMS")
	check.Dir = bundle
	check.Stdout = os.Stdout
	check.Stderr = os.Stderr
	if err := check.Run(); err != nil {
		return exitStatus(err)
	}

	sshCmd := exec.Command("ssh", "-T", "-i", cfg.SSHKey,
		"-o", "IdentitiesOnly=yes",
		"-o", "BatchMode=yes",
		"-o", "StrictHostKeyChecking=yes",
		target, fmt.Sprintf(remoteScript, release))
	sshIn, sshOut, err := os.Pipe()
	if err != nil {
		fmt.Fprintf(os.Stderr, "Could not create the ssh stdin pipe: %v\n", err)
		return 1
	}
	sshCmd.Stdin = sshIn
	sshCmd.Stdout = os.Stdout
	sshCmd.Stderr = os.Stderr
	if err := sshCmd.Start(); err != nil {
		fmt.Fprintf(os.Stderr, "Could not start ssh: %v\n", err)
		sshIn.Close()
		sshOut.Close()
		return 1
	}

	tarCmd := exec.Command("tar", "-cf", "-", "-C", bundle)
	tarCmd.Args = append(tarCmd.Args, files...)
	tarCmd.Stdout = sshOut
	tarCmd.Stderr = os.Stderr
	if err := tarCmd.Start(); err != nil {
		fmt.Fprintf(os.Stderr, "Could not start tar: %v\n", err)
		sshIn.Close()
		sshOut.Close()
		_ = sshCmd.Wait()
		return 1
	}
	tarErr := tarCmd.Wait()
	sshIn.Close()
	sshOut.Close()
	sshErr := sshCmd.Wait()
	if tarErr != nil {
		return exitStatus(tarErr)
	}
	if sshErr != nil {
		return exitStatus(sshErr)
	}
	return 0
}

func usage() {
	fmt.Fprintf(os.Stderr, "Usage: %s /path/to/bundle (source %s first)\n", os.Args[0], nasconfig.EnvFileHint)
}

func exitStatus(err error) int {
	var exitErr *exec.ExitError
	if errors.As(err, &exitErr) {
		return exitErr.ExitCode()
	}
	return 1
}
