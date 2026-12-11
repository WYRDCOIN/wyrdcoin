package nasconfig

import "testing"

func TestLoad(t *testing.T) {
	t.Setenv(HostEnvVar, "nas.example.net")
	t.Setenv(UserEnvVar, "deploy-user")
	t.Setenv(SSHKeyEnvVar, "/home/example/.ssh/nas-ed25519")
	cfg, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Host != "nas.example.net" || cfg.User != "deploy-user" || cfg.SSHKey != "/home/example/.ssh/nas-ed25519" {
		t.Errorf("Load() = %+v", cfg)
	}
}

func TestLoadRejectsMissingOrUnsafeValues(t *testing.T) {
	for _, test := range []struct {
		name string
		host string
		user string
		key  string
	}{
		{name: "missing", host: "nas.example.net", user: "deploy-user"},
		{name: "unsafe host", host: "-oProxyCommand=bad", user: "deploy-user", key: "/tmp/key"},
		{name: "unsafe user", host: "nas.example.net", user: "deploy user", key: "/tmp/key"},
		{name: "relative key", host: "nas.example.net", user: "deploy-user", key: "~/.ssh/key"},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Setenv(HostEnvVar, test.host)
			t.Setenv(UserEnvVar, test.user)
			t.Setenv(SSHKeyEnvVar, test.key)
			if _, err := Load(); err == nil {
				t.Fatal("Load() accepted unsafe or missing configuration")
			}
		})
	}
}
