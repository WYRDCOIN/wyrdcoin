// Command dev starts the full local development stack: the bundled dev node,
// the Go backend, NGINX in front of the wallet, and the optional Discord bot.
// It is the Go port of the
// root dev.sh script; behavior (service checks, build step, supervision, and
// exit statuses) mirrors the original.
package main

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"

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

	for _, command := range []string{"go", "nginx"} {
		if _, err := exec.LookPath(command); err != nil {
			fmt.Fprintf(os.Stderr, "Missing required command: %s\n", command)
			return 1
		}
	}

	node := filepath.Join(root, "node", "nano-node", "nano_node")
	if !executable(node) {
		fmt.Fprintf(os.Stderr, "Nano node executable not found: %s\nBuild the bundled node first.\n", node)
		return 1
	}

	nginxDirs := []string{"client_body", "proxy", "fastcgi", "uwsgi", "scgi"}
	for _, dir := range nginxDirs {
		path := filepath.Join(root, "build", "nginx", dir)
		if err := os.MkdirAll(path, 0o755); err != nil {
			fmt.Fprintf(os.Stderr, "Could not create %s: %v\n", path, err)
			return 1
		}
	}

	backendDir := filepath.Join(root, "backend")
	discordDir := filepath.Join(root, "discord")
	buildBackend := filepath.Join(root, "build", "wyrdcoin-backend")
	buildCmd := exec.Command("go", "build", "-o", buildBackend, ".")
	buildCmd.Dir = backendDir
	buildCmd.Stdout = os.Stdout
	buildCmd.Stderr = os.Stderr
	if err := buildCmd.Run(); err != nil {
		return exitStatus(err)
	}

	nginxTest := exec.Command("nginx", "-p", root+"/", "-c", "deploy/nginx.conf", "-t")
	nginxTest.Dir = root
	nginxTest.Stdout = os.Stdout
	nginxTest.Stderr = os.Stderr
	if err := nginxTest.Run(); err != nil {
		return exitStatus(err)
	}

	fmt.Println("Starting the dev node, backend, and wallet at http://localhost:8000")
	fmt.Println("Press Ctrl-C to stop all services.")

	var discordCmd *exec.Cmd
	if hasDiscordToken(os.Getenv("DISCORD_BOT_TOKEN"), filepath.Join(discordDir, ".env")) {
		buildDiscord := filepath.Join(root, "build", "wyrdcoin-discord")
		cmd := exec.Command("go", "build", "-o", buildDiscord, ".")
		cmd.Dir = discordDir
		cmd.Stdout, cmd.Stderr = os.Stdout, os.Stderr
		if err := cmd.Run(); err != nil {
			return exitStatus(err)
		}
		discordCmd = exec.Command(buildDiscord)
		discordCmd.Dir = discordDir
		fmt.Println("Discord bot enabled (credentials loaded from environment or discord/.env).")
	} else {
		fmt.Fprintln(os.Stderr, "Skipping Discord bot: set DISCORD_BOT_TOKEN in the environment or discord/.env to enable local interactions.")
	}

	nodeCmd := exec.Command("./nano-node/nano_node",
		"--enable_rpc", "--data_path", "./nano_data/dev", "--daemon",
		"--network", "dev", "--config", "enable_voting=true",
		"--rpcconfig", "enable_control=true")
	nodeCmd.Dir = filepath.Join(root, "node")

	backendCmd := exec.Command(buildBackend)
	backendCmd.Dir = backendDir
	if _, err := os.Stat(filepath.Join(backendDir, ".env")); errors.Is(err, os.ErrNotExist) {
		rpcURL := os.Getenv("NANO_RPC_URL")
		if rpcURL == "" {
			rpcURL = "http://[::1]:45000"
		}
		backendCmd.Env = append(os.Environ(), "NANO_RPC_URL="+rpcURL)
	}

	nginxRun := exec.Command("nginx", "-p", root+"/", "-c", "deploy/nginx.conf", "-g", "daemon off;")
	nginxRun.Dir = root

	services := []*exec.Cmd{nodeCmd, backendCmd, nginxRun}
	if discordCmd != nil {
		services = append(services, discordCmd)
	}
	procs := make([]*devService, 0, len(services))
	first := make(chan *devService, len(services))
	for _, service := range services {
		service.Stdout = os.Stdout
		service.Stderr = os.Stderr
		proc := &devService{cmd: service, finished: make(chan struct{})}
		if err := service.Start(); err != nil {
			fmt.Fprintf(os.Stderr, "Could not start a dev service: %v\n", err)
			stopServices(procs)
			return 1
		}
		procs = append(procs, proc)
		go func(proc *devService) {
			proc.status = waitStatus(proc.cmd)
			close(proc.finished)
			first <- proc
		}(proc)
	}

	signals := make(chan os.Signal, 1)
	signal.Notify(signals, syscall.SIGINT, syscall.SIGTERM)
	defer signal.Stop(signals)

	select {
	case exited := <-first:
		<-exited.finished
		status := exited.status
		// These services are meant to run together; if any one stops, stop
		// the others. A clean exit still counts as a failure, matching the
		// original's `wait -n` handling.
		if status == 0 {
			status = 1
		}
		fmt.Fprintln(os.Stderr, "A dev service exited; stopping the remaining services.")
		stopServices(procs)
		return status
	case sig := <-signals:
		stopServices(procs)
		if sig == syscall.SIGTERM {
			return 143
		}
		return 130
	}
}

// devService tracks one started process and its exit status.
type devService struct {
	cmd      *exec.Cmd
	finished chan struct{}
	status   int
}

// stopServices terminates every listed service and waits for all of them.
func stopServices(procs []*devService) {
	for _, proc := range procs {
		if proc.cmd.Process != nil {
			_ = proc.cmd.Process.Signal(syscall.SIGTERM)
		}
	}
	for _, proc := range procs {
		<-proc.finished
	}
}

// waitStatus runs a started command to completion and converts the outcome
// into an exit status, including the shell-style 128+signal form.
func waitStatus(service *exec.Cmd) int {
	err := service.Wait()
	if err == nil {
		return 0
	}
	var exitErr *exec.ExitError
	if errors.As(err, &exitErr) {
		if waitStatus, ok := exitErr.Sys().(syscall.WaitStatus); ok && waitStatus.Signaled() {
			return 128 + int(waitStatus.Signal())
		}
		return exitErr.ExitCode()
	}
	return 1
}

// exitStatus converts a command failure into a process exit status.
func exitStatus(err error) int {
	var exitErr *exec.ExitError
	if errors.As(err, &exitErr) {
		return exitErr.ExitCode()
	}
	return 1
}

// hasDiscordToken recognizes an explicitly provided process token or a non-empty
// token assignment in the bot's optional dotenv file. The bot loads that file
// itself from its working directory.
func hasDiscordToken(envToken, envPath string) bool {
	if strings.TrimSpace(envToken) != "" {
		return true
	}
	data, err := os.ReadFile(envPath)
	if err != nil {
		return false
	}
	for _, line := range strings.Split(string(data), "\n") {
		line = strings.TrimSpace(line)
		line = strings.TrimPrefix(line, "export ")
		key, value, ok := strings.Cut(line, "=")
		if ok && strings.TrimSpace(key) == "DISCORD_BOT_TOKEN" && strings.Trim(strings.TrimSpace(value), `"'`) != "" {
			return true
		}
	}
	return false
}

func executable(path string) bool {
	info, err := os.Stat(path)
	return err == nil && info.Mode().Perm()&0o111 != 0
}
