// Command backend-test runs the backend's Go test suite with coverage and
// prints the coverage summary. It is the Go port of the former
// backend/scripts/test.sh.
package main

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"

	"github.com/wyrdcoin/scripts/internal/repodir"
)

func main() {
	os.Exit(run())
}

func run() int {
	root, err := repodir.Root()
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	backendDir := filepath.Join(root, "backend")
	coverageFile := filepath.Join(backendDir, "coverage.out")
	cacheDir, err := os.MkdirTemp("", "wyrdcoin-go-cache.")
	if err != nil {
		fmt.Fprintf(os.Stderr, "Could not create a temporary Go cache: %v\n", err)
		return 1
	}
	defer func() {
		_ = os.Remove(coverageFile)
		_ = os.RemoveAll(cacheDir)
	}()

	env := append(os.Environ(), "GOCACHE="+cacheDir)

	fmt.Println("Running Go tests with coverage...")
	testCmd := exec.Command("go", "test", "-v", "-coverprofile="+coverageFile, "./...")
	testCmd.Dir = backendDir
	testCmd.Env = env
	testCmd.Stdout = os.Stdout
	testCmd.Stderr = os.Stderr
	if err := testCmd.Run(); err != nil {
		return exitStatus(err)
	}

	fmt.Printf("\n%s\n", "Coverage summary:")
	coverCmd := exec.Command("go", "tool", "cover", "-func="+coverageFile)
	coverCmd.Dir = backendDir
	coverCmd.Env = env
	coverCmd.Stdout = os.Stdout
	coverCmd.Stderr = os.Stderr
	if err := coverCmd.Run(); err != nil {
		return exitStatus(err)
	}
	return 0
}

// exitStatus converts a command failure into a process exit status.
func exitStatus(err error) int {
	var exitErr *exec.ExitError
	if errors.As(err, &exitErr) {
		return exitErr.ExitCode()
	}
	return 1
}
