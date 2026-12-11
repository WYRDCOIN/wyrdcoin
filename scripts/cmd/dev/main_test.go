package main

import (
	"os"
	"path/filepath"
	"testing"
)

func TestHasDiscordToken(t *testing.T) {
	tests := []struct {
		name, env string
		file      string
		want      bool
	}{
		{name: "process environment", env: "token", want: true},
		{name: "dotenv assignment", file: "DISCORD_BOT_TOKEN=token\n", want: true},
		{name: "export dotenv assignment", file: "export DISCORD_BOT_TOKEN='token'\n", want: true},
		{name: "blank dotenv assignment", file: "DISCORD_BOT_TOKEN=\n", want: false},
		{name: "missing credentials", file: "WYRDCOIN_API_URL=http://localhost\n", want: false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), ".env")
			if tt.file != "" {
				if err := os.WriteFile(path, []byte(tt.file), 0600); err != nil {
					t.Fatal(err)
				}
			}
			if got := hasDiscordToken(tt.env, path); got != tt.want {
				t.Fatalf("hasDiscordToken() = %v, want %v", got, tt.want)
			}
		})
	}
}
