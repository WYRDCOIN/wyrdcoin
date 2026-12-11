// Package nasconfig loads workstation-specific NAS connection settings from
// the process environment. Values belong in a gitignored local env file, not
// in source code or deployment bundles.
package nasconfig

import (
	"fmt"
	"net"
	"os"
	"regexp"
	"strings"
)

const (
	HostEnvVar   = "WYRDCOIN_NAS_HOST"
	UserEnvVar   = "WYRDCOIN_NAS_USER"
	SSHKeyEnvVar = "WYRDCOIN_SSH_KEY"
	EnvFileHint  = "deploy/.env.nas.local"
)

var (
	usernamePattern  = regexp.MustCompile(`^[a-zA-Z0-9_][a-zA-Z0-9_.-]*$`)
	hostLabelPattern = regexp.MustCompile(`^[A-Za-z0-9](?:[A-Za-z0-9-]{0,61}[A-Za-z0-9])?$`)
)

// Config contains the local SSH target details used by deployment tooling.
type Config struct {
	Host   string
	User   string
	SSHKey string
}

// Load reads and validates the required NAS connection environment variables.
func Load() (Config, error) {
	cfg := Config{
		Host:   strings.TrimSpace(os.Getenv(HostEnvVar)),
		User:   strings.TrimSpace(os.Getenv(UserEnvVar)),
		SSHKey: strings.TrimSpace(os.Getenv(SSHKeyEnvVar)),
	}
	if cfg.Host == "" || cfg.User == "" || cfg.SSHKey == "" {
		return Config{}, fmt.Errorf("set %s, %s, and %s (source %s)", HostEnvVar, UserEnvVar, SSHKeyEnvVar, EnvFileHint)
	}
	if !validHost(cfg.Host) {
		return Config{}, fmt.Errorf("%s must be a hostname or IP address", HostEnvVar)
	}
	if !usernamePattern.MatchString(cfg.User) {
		return Config{}, fmt.Errorf("%s is not a valid SSH username", UserEnvVar)
	}
	if !strings.HasPrefix(cfg.SSHKey, "/") {
		return Config{}, fmt.Errorf("%s must be an absolute path", SSHKeyEnvVar)
	}
	return cfg, nil
}

func validHost(host string) bool {
	if net.ParseIP(host) != nil {
		return true
	}
	if len(host) == 0 || len(host) > 253 {
		return false
	}
	for _, label := range strings.Split(host, ".") {
		if !hostLabelPattern.MatchString(label) {
			return false
		}
	}
	return true
}
