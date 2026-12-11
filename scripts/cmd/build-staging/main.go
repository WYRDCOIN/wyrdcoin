// Command build-staging prints the path to a new staging release bundle.
// It is the Go port of deploy/build-staging.sh: it builds the backend and the
// wallet entrypoint from the committed repository, packages two Docker
// images (node and wallet) plus bundle metadata, and writes them to a new
// release directory. Build on Linux amd64.
package main

import (
	"compress/gzip"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"time"
)

// archivePaths are the committed inputs packaged from the parent commit.
var archivePaths = []string{
	"backend",
	"frontend/public",
	"deploy/compose.beta.yaml",
	"deploy/nginx.conf",
	"deploy/supervisord.conf",
	"scripts",
	"discord",
}

func main() {
	os.Exit(run())
}

func run() int {
	// Match the original `umask 077`.
	oldUmask := syscall.Umask(0o077)
	defer syscall.Umask(oldUmask)

	if len(os.Args) != 2 {
		usage()
		return 2
	}
	nodeBinary := os.Args[1]
	info, err := os.Stat(nodeBinary)
	if err != nil || info.IsDir() || info.Mode().Perm()&0o111 == 0 {
		usage()
		return 2
	}
	if runtime.GOOS != "linux" || runtime.GOARCH != "amd64" {
		fmt.Fprintln(os.Stderr, "Build on Linux x86_64 (the NAS architecture).")
		return 1
	}
	nodeBinary, err = filepath.Abs(nodeBinary)
	if err != nil {
		fmt.Fprintf(os.Stderr, "Cannot resolve %s: %v\n", os.Args[1], err)
		return 1
	}

	// Locate the repository and the pinned node checkout.
	repo, err := gitOutput("", "rev-parse", "--show-toplevel")
	if err != nil {
		fmt.Fprintln(os.Stderr, "Not inside a git repository.")
		return 1
	}
	parent, err := gitOutput(repo, "rev-parse", "HEAD")
	if err != nil {
		return exitStatus(err)
	}
	nodeCommit, err := gitOutput(repo, "rev-parse", parent+":"+filepath.Join("node", "nano-node"))
	if err != nil {
		return exitStatus(err)
	}
	nodeHead, err := gitOutput(filepath.Join(repo, "node", "nano-node"), "rev-parse", "HEAD")
	if err != nil {
		return exitStatus(err)
	}
	if nodeHead != nodeCommit {
		fmt.Fprintf(os.Stderr, "The node checkout must match the pinned commit %s.\n", nodeCommit)
		return 1
	}

	release := fmt.Sprintf("%s-%s-%s",
		time.Now().UTC().Format("20060102T150405Z"),
		parent[:12], nodeCommit[:12])

	work, err := os.MkdirTemp("", "")
	if err != nil {
		fmt.Fprintf(os.Stderr, "Could not create a work directory: %v\n", err)
		return 1
	}
	defer os.RemoveAll(work)

	tmpDir := os.Getenv("TMPDIR")
	if tmpDir == "" {
		tmpDir = "/tmp"
	}
	bundle, err := os.MkdirTemp(tmpDir, fmt.Sprintf("wyrdcoin-staging-%s.XXXXXX", release))
	if err != nil {
		fmt.Fprintf(os.Stderr, "Could not create the bundle directory: %v\n", err)
		return 1
	}
	// The original script removed the bundle on any failure; keep it on
	// success and print its path.
	failed := true
	defer func() {
		if failed {
			os.RemoveAll(bundle)
		}
	}()

	source := filepath.Join(work, "source")
	context := filepath.Join(work, "context")
	for _, dir := range []string{
		filepath.Join(source, "backend"),
		filepath.Join(context, "bin"),
		filepath.Join(context, "frontend"),
	} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			fmt.Fprintf(os.Stderr, "Could not create %s: %v\n", dir, err)
			return 1
		}
	}

	// Extract the committed sources, then build the Go service and the
	// entrypoint. Serve only committed public assets, not local state.
	archive := exec.Command("git", "-C", repo, "archive", parent)
	archive.Args = append(archive.Args, archivePaths...)
	// `-p` keeps the committed file modes; the builder's umask would
	// otherwise strip the read bits the container nginx user needs.
	extract := exec.Command("tar", "-p", "-xf", "-", "-C", source)
	archiveOut, err := archive.StdoutPipe()
	if err != nil {
		fmt.Fprintf(os.Stderr, "Could not pipe git archive: %v\n", err)
		return 1
	}
	extract.Stdin = archiveOut
	extract.Stderr = os.Stderr
	if err := archive.Start(); err != nil {
		fmt.Fprintf(os.Stderr, "git archive failed: %v\n", err)
		return 1
	}
	if err := extract.Run(); err != nil {
		fmt.Fprintf(os.Stderr, "Could not extract git archive: %v\n", err)
		_ = archive.Wait()
		return 1
	}
	if err := archive.Wait(); err != nil {
		fmt.Fprintf(os.Stderr, "git archive failed: %v\n", err)
		return 1
	}

	backendBuild := exec.Command("go", "build", "-trimpath", "-o",
		filepath.Join(context, "bin", "wyrdcoin-backend"), ".")
	backendBuild.Dir = filepath.Join(source, "backend")
	backendBuild.Stdout = os.Stderr
	backendBuild.Stderr = os.Stderr
	backendBuild.Env = append(os.Environ(),
		"CGO_ENABLED=1", "GOOS=linux", "GOARCH=amd64")
	if err := backendBuild.Run(); err != nil {
		fmt.Fprintln(os.Stderr, "Backend build failed.")
		return exitStatus(err)
	}
	// Force the mode; the process umask would otherwise hide it from the
	// non-root container user.
	if err := os.Chmod(filepath.Join(context, "bin", "wyrdcoin-backend"), 0o755); err != nil {
		fmt.Fprintf(os.Stderr, "Could not set the backend mode: %v\n", err)
		return 1
	}

	entrypointBuild := exec.Command("go", "build", "-trimpath", "-o",
		filepath.Join(context, "bin", "wallet-entrypoint"), "./cmd/wallet-entrypoint")
	entrypointBuild.Dir = filepath.Join(source, "scripts")
	entrypointBuild.Stdout = os.Stderr
	entrypointBuild.Stderr = os.Stderr
	entrypointBuild.Env = append(os.Environ(),
		"CGO_ENABLED=0", "GOOS=linux", "GOARCH=amd64")
	if err := entrypointBuild.Run(); err != nil {
		fmt.Fprintln(os.Stderr, "Wallet entrypoint build failed.")
		return exitStatus(err)
	}
	if err := os.Chmod(filepath.Join(context, "bin", "wallet-entrypoint"), 0o755); err != nil {
		fmt.Fprintf(os.Stderr, "Could not set the entrypoint mode: %v\n", err)
		return 1
	}

	discordBuild := exec.Command("go", "build", "-trimpath", "-o",
		filepath.Join(context, "bin", "wyrdcoin-discord"), ".")
	discordBuild.Dir = filepath.Join(source, "discord")
	discordBuild.Stdout = os.Stderr
	discordBuild.Stderr = os.Stderr
	discordBuild.Env = append(os.Environ(), "CGO_ENABLED=0", "GOOS=linux", "GOARCH=amd64")
	if err := discordBuild.Run(); err != nil {
		fmt.Fprintln(os.Stderr, "Discord bot build failed.")
		return exitStatus(err)
	}
	if err := os.Chmod(filepath.Join(context, "bin", "wyrdcoin-discord"), 0o755); err != nil {
		fmt.Fprintf(os.Stderr, "Could not set the Discord bot mode: %v\n", err)
		return 1
	}

	if err := installExecutable(nodeBinary, filepath.Join(context, "bin", "nano_node")); err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	if err := copyTree(filepath.Join(source, "frontend", "public"),
		filepath.Join(context, "frontend", "public")); err != nil {
		fmt.Fprintf(os.Stderr, "Could not copy frontend assets: %v\n", err)
		return 1
	}
	if err := copyFile(filepath.Join(source, "deploy", "supervisord.conf"),
		filepath.Join(context, "supervisord.conf"), 0o644); err != nil {
		fmt.Fprintf(os.Stderr, "Could not copy supervisord.conf: %v\n", err)
		return 1
	}
	if err := writeNginxStagingConf(filepath.Join(source, "deploy", "nginx.conf"),
		filepath.Join(context, "nginx-staging.conf")); err != nil {
		fmt.Fprintf(os.Stderr, "Could not write nginx-staging.conf: %v\n", err)
		return 1
	}

	dockerfile := filepath.Join(repo, "deploy", "staging.Dockerfile")
	images := make([]string, 0, 3)
	for _, service := range []string{"node", "wallet", "discord"} {
		image := fmt.Sprintf("wyrdcoin/staging-%s:%s", service, release)
		build := exec.Command("docker", "build",
			"--platform", "linux/amd64", "--target", service,
			"-t", image, "-f", dockerfile, context)
		build.Stderr = os.Stderr
		if err := build.Run(); err != nil {
			fmt.Fprintf(os.Stderr, "Docker build of %s failed.\n", service)
			return exitStatus(err)
		}
		images = append(images, image)
	}

	compose, err := os.ReadFile(filepath.Join(repo, "deploy", "compose.staging.yaml"))
	if err != nil {
		fmt.Fprintf(os.Stderr, "Could not read compose.staging.yaml: %v\n", err)
		return 1
	}
	if err := os.WriteFile(filepath.Join(bundle, "compose.yaml"), compose, 0o600); err != nil {
		fmt.Fprintf(os.Stderr, "Could not write compose.yaml: %v\n", err)
		return 1
	}
	if err := copyFile(filepath.Join(source, "deploy", "compose.beta.yaml"), filepath.Join(bundle, "compose.beta.yaml"), 0o600); err != nil {
		fmt.Fprintf(os.Stderr, "Could not copy compose.beta.yaml: %v\n", err)
		return 1
	}
	if err := os.WriteFile(filepath.Join(bundle, "release.env"),
		[]byte(fmt.Sprintf("WYRDCOIN_RELEASE=%s\nWYRDCOIN_NODE_RELEASE=%s\nWYRDCOIN_WALLET_RELEASE=%s\nWYRDCOIN_DISCORD_RELEASE=%s\n", release, release, release, release)), 0o600); err != nil {
		fmt.Fprintf(os.Stderr, "Could not write release.env: %v\n", err)
		return 1
	}
	nodeSHA, err := fileSHA256(filepath.Join(context, "bin", "nano_node"))
	if err != nil {
		fmt.Fprintf(os.Stderr, "Could not hash the node binary: %v\n", err)
		return 1
	}
	buildInfo := fmt.Sprintf("parent_commit=%s\nnode_commit=%s\nnode_binary_sha256=%s\n",
		parent, nodeCommit, nodeSHA)
	if err := os.WriteFile(filepath.Join(bundle, "BUILD_INFO"), []byte(buildInfo), 0o600); err != nil {
		fmt.Fprintf(os.Stderr, "Could not write BUILD_INFO: %v\n", err)
		return 1
	}

	composeCheckEnv := append(os.Environ(), "WYRDCOIN_RELEASE="+release, "DISCORD_BOT_TOKEN=compose-validation-placeholder")
	for _, composeName := range []string{"compose.yaml", "compose.beta.yaml"} {
		composeCheck := exec.Command("docker", "compose", "-f", filepath.Join(bundle, composeName), "config", "-q")
		composeCheck.Env = composeCheckEnv
		composeCheck.Stderr = os.Stderr
		if err := composeCheck.Run(); err != nil {
			fmt.Fprintf(os.Stderr, "Compose configuration check failed for %s.\n", composeName)
			return exitStatus(err)
		}
	}

	if err := saveImages(images, filepath.Join(bundle, "images.tar.gz")); err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}

	sums := exec.Command("sha256sum", "images.tar.gz", "compose.yaml", "compose.beta.yaml", "release.env", "BUILD_INFO")
	sums.Dir = bundle
	sums.Stderr = os.Stderr
	sumsOut, err := sums.StdoutPipe()
	if err != nil {
		fmt.Fprintf(os.Stderr, "Could not capture checksums: %v\n", err)
		return 1
	}
	sumsFile, err := os.OpenFile(filepath.Join(bundle, "SHA256SUMS"),
		os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0o600)
	if err != nil {
		fmt.Fprintf(os.Stderr, "Could not create SHA256SUMS: %v\n", err)
		return 1
	}
	if err := sums.Start(); err != nil {
		sumsFile.Close()
		fmt.Fprintf(os.Stderr, "Could not compute checksums: %v\n", err)
		return 1
	}
	if _, err := io.Copy(sumsFile, sumsOut); err != nil {
		sumsFile.Close()
		_ = sums.Wait()
		fmt.Fprintf(os.Stderr, "Could not write SHA256SUMS: %v\n", err)
		return 1
	}
	sumsFile.Close()
	if err := sums.Wait(); err != nil {
		fmt.Fprintln(os.Stderr, "Checksum computation failed.")
		return exitStatus(err)
	}

	failed = false
	fmt.Println(bundle)
	return 0
}

func usage() {
	fmt.Fprintf(os.Stderr, "Usage: %s /path/to/built/nano_node\n", os.Args[0])
}

// gitOutput runs git in dir and returns its trimmed stdout.
func gitOutput(dir string, args ...string) (string, error) {
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	out, err := cmd.Output()
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(string(out)), nil
}

// installExecutable copies src to dst with mode 0755, like `install -m 0755`.
func installExecutable(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return fmt.Errorf("could not read %s: %w", src, err)
	}
	defer in.Close()
	out, err := os.OpenFile(dst, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0o755)
	if err != nil {
		return fmt.Errorf("could not create %s: %w", dst, err)
	}
	if _, err := io.Copy(out, in); err != nil {
		out.Close()
		return fmt.Errorf("could not copy %s: %w", src, err)
	}
	if err := out.Close(); err != nil {
		return fmt.Errorf("could not finish %s: %w", dst, err)
	}
	return os.Chmod(dst, 0o755)
}

// copyFile copies a single file and forces the given mode. The chmod is
// explicit because the process umask (077) would otherwise strip the read
// bits the non-root container user needs.
func copyFile(src, dst string, mode fs.FileMode) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.OpenFile(dst, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, mode)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		out.Close()
		return err
	}
	if err := out.Close(); err != nil {
		return err
	}
	return os.Chmod(dst, mode)
}

// copyTree copies a directory tree, preserving file modes, like `cp -R`.
func copyTree(src, dst string) error {
	return filepath.WalkDir(src, func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(src, path)
		if err != nil {
			return err
		}
		target := filepath.Join(dst, rel)
		if entry.IsDir() {
			info, err := entry.Info()
			if err != nil {
				return err
			}
			if err := os.MkdirAll(target, info.Mode().Perm()); err != nil {
				return err
			}
			// Force the mode; the process umask would otherwise hide it.
			return os.Chmod(target, info.Mode().Perm())
		}
		info, err := entry.Info()
		if err != nil {
			return err
		}
		return copyFile(path, target, info.Mode().Perm())
	})
}

// writeNginxStagingConf applies the original sed rewrites to the dev nginx
// configuration for the staging context.
func writeNginxStagingConf(src, dst string) error {
	data, err := os.ReadFile(src)
	if err != nil {
		return err
	}
	rewritten := strings.ReplaceAll(string(data), "build/nginx/", "/tmp/wyrdcoin-nginx-")
	rewritten = strings.ReplaceAll(rewritten, "127.0.0.1:8000", "127.0.0.1:18080")
	rewritten = strings.ReplaceAll(rewritten, "127.0.0.1:8080", "127.0.0.1:18081")
	if err := os.WriteFile(dst, []byte(rewritten), 0o644); err != nil {
		return err
	}
	// Force the mode; the process umask would otherwise hide it from the
	// non-root container user.
	return os.Chmod(dst, 0o644)
}

// saveImages streams `docker save` through gzip level 1 into dst, matching
// `docker save ... | gzip -1`.
func saveImages(images []string, dst string) error {
	save := exec.Command("docker", "save")
	save.Args = append(save.Args, images...)
	save.Stderr = os.Stderr
	out, err := save.StdoutPipe()
	if err != nil {
		return fmt.Errorf("could not pipe docker save: %w", err)
	}
	file, err := os.OpenFile(dst, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0o600)
	if err != nil {
		return fmt.Errorf("could not create %s: %w", dst, err)
	}
	// gzip level 1 matches the original `gzip -1`.
	gzipOut, gzipErr := gzip.NewWriterLevel(file, gzip.BestSpeed)
	if gzipErr != nil {
		file.Close()
		return fmt.Errorf("could not gzip %s: %w", dst, gzipErr)
	}
	if err := save.Start(); err != nil {
		file.Close()
		return fmt.Errorf("could not start docker save: %w", err)
	}
	if _, err := io.Copy(gzipOut, out); err != nil {
		file.Close()
		_ = save.Wait()
		return fmt.Errorf("could not archive images: %w", err)
	}
	if err := gzipOut.Close(); err != nil {
		file.Close()
		_ = save.Wait()
		return fmt.Errorf("could not finish %s: %w", dst, err)
	}
	if err := file.Close(); err != nil {
		return fmt.Errorf("could not finish %s: %w", dst, err)
	}
	if err := save.Wait(); err != nil {
		return fmt.Errorf("docker save failed: %w", err)
	}
	return nil
}

// fileSHA256 hashes a file, streaming so large binaries fit in memory.
func fileSHA256(path string) (string, error) {
	file, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer file.Close()
	hash := sha256.New()
	if _, err := io.Copy(hash, file); err != nil {
		return "", err
	}
	return fmt.Sprintf("%x", hash.Sum(nil)), nil
}

func exitStatus(err error) int {
	var exitErr *exec.ExitError
	if errors.As(err, &exitErr) {
		return exitErr.ExitCode()
	}
	return 1
}
