package config

import (
	"os"
	"path/filepath"
	"testing"
)

func TestLoadTOMLAndDefaults(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "config.toml")
	content := `
[tokens]
telegram = "tg-123"
discord = "dc-456"

[bot]
info = "Test bot"
names = ["Alpha", "Beta"]
responses = ["hi"]
`
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}

	cfg, err := Load(path)
	if err != nil {
		t.Fatalf("Load failed: %v", err)
	}

	if cfg.Tokens.Telegram != "tg-123" || cfg.Tokens.Discord != "dc-456" {
		t.Fatalf("unexpected tokens: %+v", cfg.Tokens)
	}
	if cfg.Bot.Engine != "embeddingsV1" {
		t.Fatalf("expected default engine embeddingsV1, got %q", cfg.Bot.Engine)
	}
	if cfg.Bot.CommandPrefix != "/" {
		t.Fatalf("expected default prefix '/', got %q", cfg.Bot.CommandPrefix)
	}
	if cfg.Behavior.RandomReplyEvery != 200 {
		t.Fatalf("expected default random_reply_every 200, got %d", cfg.Behavior.RandomReplyEvery)
	}
	if !cfg.Discord.RegisterCommands {
		t.Fatalf("expected discord.register_commands default true")
	}
	if cfg.Logging.Enabled || cfg.Logging.File != "logs.bot" {
		t.Fatalf("unexpected default logging config: %+v", cfg.Logging)
	}
}

func TestLoadLoggingToggle(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "config.toml")
	content := `
[console]
enabled = true

[logging]
enabled = true
file = "custom.log"
`
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}

	cfg, err := Load(path)
	if err != nil {
		t.Fatalf("Load failed: %v", err)
	}
	if !cfg.Logging.Enabled || cfg.Logging.File != "custom.log" {
		t.Fatalf("unexpected logging config: %+v", cfg.Logging)
	}
}

func TestLoadEnvFallback(t *testing.T) {
	t.Setenv("TELEGRAM_TOKEN", "env-tg")
	t.Setenv("DISCORD_TOKEN", "env-dc")

	dir := t.TempDir()
	path := filepath.Join(dir, "config.toml")
	if err := os.WriteFile(path, []byte("[bot]\ninfo = \"hi\"\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	cfg, err := Load(path)
	if err != nil {
		t.Fatalf("Load failed: %v", err)
	}
	if cfg.Tokens.Telegram != "env-tg" || cfg.Tokens.Discord != "env-dc" {
		t.Fatalf("expected env fallback tokens, got %+v", cfg.Tokens)
	}
}

func TestLoadValidationNoTransport(t *testing.T) {
	t.Setenv("TELEGRAM_TOKEN", "")
	t.Setenv("DISCORD_TOKEN", "")

	dir := t.TempDir()
	path := filepath.Join(dir, "config.toml")
	if err := os.WriteFile(path, []byte("[bot]\ninfo = \"hi\"\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	if _, err := Load(path); err == nil {
		t.Fatal("expected error when no transport is configured")
	}
}
