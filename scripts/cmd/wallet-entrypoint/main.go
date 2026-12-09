// Command wallet-entrypoint is the container entrypoint for the combined
// wallet image. It is the Go port of deploy/wallet-entrypoint.sh: it creates
// the NGINX temporary directories and then replaces itself with supervisord
// so that supervisord (and the backend and NGINX it supervises) run as the
// container's main process and receive signals directly.
package main

import (
	"fmt"
	"os"
	"syscall"
)

func main() {
	nginxDirs := []string{"client_body", "proxy", "fastcgi", "uwsgi", "scgi"}
	for _, dir := range nginxDirs {
		path := "/tmp/wyrdcoin-nginx-" + dir
		if err := os.MkdirAll(path, 0o755); err != nil {
			fmt.Fprintf(os.Stderr, "mkdir: cannot create directory %q: %v\n", path, err)
			os.Exit(1)
		}
	}

	argv := []string{"/usr/bin/supervisord", "-n", "-c", "/etc/supervisord.conf"}
	// Replace this process so supervisord keeps the entrypoint PID, exit
	// status, and signal handling of the original `exec` invocation.
	if err := syscall.Exec(argv[0], argv, os.Environ()); err != nil {
		fmt.Fprintf(os.Stderr, "exec %s: %v\n", argv[0], err)
		os.Exit(1)
	}
}
