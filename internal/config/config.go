package config

import (
	"errors"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/BurntSushi/toml"
)

const DefaultPath = "config.toml"

type Config struct {
	Tokens    TokensConfig    `toml:"tokens"`
	Bot       BotConfig       `toml:"bot"`
	Behavior  BehaviorConfig  `toml:"behavior"`
	RateLimit RateLimitConfig `toml:"rate_limit"`
	Telegram  TelegramConfig  `toml:"telegram"`
	Discord   DiscordConfig   `toml:"discord"`
	Storage   StorageConfig   `toml:"storage"`
	Logging   LoggingConfig   `toml:"logging"`
	Console   ConsoleConfig   `toml:"console"`
	Lenka     LenkaConfig     `toml:"lenka"`
	Dataset   DatasetConfig   `toml:"dataset"`
}

type TokensConfig struct {
	Telegram string `toml:"telegram"`
	Discord  string `toml:"discord"`
}

type BotConfig struct {
	Info                 string   `toml:"info"`
	Engine               string   `toml:"engine"`
	CommandPrefix        string   `toml:"command_prefix"`
	Names                []string `toml:"names"`
	Responses            []string `toml:"responses"`
	CaseInsensitiveNames bool     `toml:"case_insensitive_names"`
}

type BehaviorConfig struct {
	TypingDelayMs     int      `toml:"typing_delay_ms"`
	RandomReplyEvery  int      `toml:"random_reply_every"`
	RecentHistorySize int      `toml:"recent_history_size"`
	LearnBlocklist    []string `toml:"learn_blocklist"`
}

type RateLimitConfig struct {
	SoftLimit     int `toml:"soft_limit"`
	HardLimit     int `toml:"hard_limit"`
	WindowSeconds int `toml:"window_seconds"`
}

type TelegramConfig struct {
	Debug bool `toml:"debug"`
}

type DiscordConfig struct {
	GuildID          string `toml:"guild_id"`
	RegisterCommands bool   `toml:"register_commands"`
}

type StorageConfig struct {
	VocabularyPath string `toml:"vocabulary_path"`
	NeglectedPath  string `toml:"neglected_path"`
	LocalDictsDir  string `toml:"local_dicts_dir"`
}

type LoggingConfig struct {
	Enabled bool   `toml:"enabled"`
	File    string `toml:"file"`
}

type ConsoleConfig struct {
	Enabled bool `toml:"enabled"`
}

type DatasetConfig struct {
	Enabled bool   `toml:"enabled"`
	File    string `toml:"file"`
}

type LenkaConfig struct {
	Endpoint          string  `toml:"endpoint"`
	TimeoutMs         int     `toml:"timeout_ms"`
	HistoryTurns      int     `toml:"history_turns"`
	MaxNewTokens      int     `toml:"max_new_tokens"`
	Temperature       float64 `toml:"temperature"`
	TopP              float64 `toml:"top_p"`
	TopK              int     `toml:"top_k"`
	RepetitionPenalty float64 `toml:"repetition_penalty"`
	NoRepeatNgramSize int     `toml:"no_repeat_ngram_size"`
	SchizoProb        float64 `toml:"schizo_prob"`
	SchizoTemp        float64 `toml:"schizo_temp"`
	FallbackToVocab   bool    `toml:"fallback_to_vocab"`
}

func Default() Config {
	return Config{
		Bot: BotConfig{
			Info:                 "OpenSAI bot",
			Engine:               "embeddingsV1",
			CommandPrefix:        "/",
			CaseInsensitiveNames: true,
		},
		Behavior: BehaviorConfig{
			TypingDelayMs:     2000,
			RandomReplyEvery:  200,
			RecentHistorySize: 15,
			LearnBlocklist:    []string{"http://", "https://", "@"},
		},
		RateLimit: RateLimitConfig{
			SoftLimit:     50,
			HardLimit:     80,
			WindowSeconds: 60,
		},
		Discord: DiscordConfig{
			RegisterCommands: true,
		},
		Storage: StorageConfig{
			VocabularyPath: "data/vocabulary.bot",
			NeglectedPath:  "data/neglected.bot",
			LocalDictsDir:  "data/local_dicts",
		},
		Logging: LoggingConfig{
			Enabled: false,
			File:    "data/logs.bot",
		},
		Dataset: DatasetConfig{
			Enabled: false,
			File:    "data/dataset.jsonl",
		},
		Lenka: LenkaConfig{
			Endpoint:          "http://127.0.0.1:8000/generate",
			TimeoutMs:         5000,
			HistoryTurns:      3,
			MaxNewTokens:      40,
			Temperature:       1.1,
			TopP:              0.92,
			TopK:              40,
			RepetitionPenalty: 1.18,
			NoRepeatNgramSize: 2,
			SchizoProb:        0.12,
			SchizoTemp:        1.35,
			FallbackToVocab:   true,
		},
	}
}

func Load(path string) (Config, error) {
	cfg := Default()

	data, err := os.ReadFile(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return Config{}, fmt.Errorf("config file %q not found (copy configs/config.example.toml to %s)", path, path)
		}
		return Config{}, fmt.Errorf("read config %q: %w", path, err)
	}

	if _, err := toml.Decode(string(data), &cfg); err != nil {
		return Config{}, fmt.Errorf("parse config %q: %w", path, err)
	}

	cfg.applyEnvAndNormalize()

	if err := cfg.Validate(); err != nil {
		return Config{}, err
	}

	return cfg, nil
}

func (c *Config) applyEnvAndNormalize() {
	c.Tokens.Telegram = strings.TrimSpace(c.Tokens.Telegram)
	c.Tokens.Discord = strings.TrimSpace(c.Tokens.Discord)

	if c.Tokens.Telegram == "" {
		c.Tokens.Telegram = strings.TrimSpace(os.Getenv("TELEGRAM_TOKEN"))
	}
	if c.Tokens.Discord == "" {
		c.Tokens.Discord = strings.TrimSpace(os.Getenv("DISCORD_TOKEN"))
	}

	c.Bot.Engine = strings.TrimSpace(c.Bot.Engine)
	if c.Bot.Engine == "" {
		c.Bot.Engine = "embeddingsV1"
	}
	c.Bot.CommandPrefix = strings.TrimSpace(c.Bot.CommandPrefix)
	if c.Bot.CommandPrefix == "" {
		c.Bot.CommandPrefix = "/"
	}
	c.Bot.Names = cleanLines(c.Bot.Names)
	c.Bot.Responses = cleanLines(c.Bot.Responses)
	c.Behavior.LearnBlocklist = cleanLines(c.Behavior.LearnBlocklist)

	if c.Storage.VocabularyPath == "" {
		c.Storage.VocabularyPath = "data/vocabulary.bot"
	}
	if c.Storage.NeglectedPath == "" {
		c.Storage.NeglectedPath = "data/neglected.bot"
	}
	if c.Storage.LocalDictsDir == "" {
		c.Storage.LocalDictsDir = "data/local_dicts"
	}
	c.Logging.File = strings.TrimSpace(c.Logging.File)
	c.Dataset.File = strings.TrimSpace(c.Dataset.File)
	if c.Dataset.File == "" {
		c.Dataset.File = "data/dataset.jsonl"
	}
	if c.RateLimit.WindowSeconds <= 0 {
		c.RateLimit.WindowSeconds = 60
	}
	c.Lenka.Endpoint = strings.TrimSpace(c.Lenka.Endpoint)
	if c.Lenka.Endpoint == "" {
		c.Lenka.Endpoint = "http://127.0.0.1:8000/generate"
	}
	if c.Lenka.TimeoutMs == 0 {
		c.Lenka.TimeoutMs = 5000
	}
	if c.Lenka.HistoryTurns == 0 {
		c.Lenka.HistoryTurns = 3
	}
	if c.Lenka.MaxNewTokens == 0 {
		c.Lenka.MaxNewTokens = 40
	}
	if c.Lenka.Temperature == 0 {
		c.Lenka.Temperature = 1.1
	}
	if c.Lenka.TopP == 0 {
		c.Lenka.TopP = 0.92
	}
	if c.Lenka.TopK == 0 {
		c.Lenka.TopK = 40
	}
	if c.Lenka.RepetitionPenalty == 0 {
		c.Lenka.RepetitionPenalty = 1.18
	}
	if c.Lenka.SchizoTemp == 0 {
		c.Lenka.SchizoTemp = 1.35
	}
}

func (c *Config) Validate() error {
	if c.Tokens.Telegram == "" && c.Tokens.Discord == "" && !c.Console.Enabled {
		return errors.New("no transport configured: set tokens.telegram, tokens.discord, or console.enabled = true")
	}
	if c.Behavior.TypingDelayMs < 0 {
		return errors.New("behavior.typing_delay_ms must be >= 0")
	}
	if c.Behavior.RandomReplyEvery < 0 {
		return errors.New("behavior.random_reply_every must be >= 0")
	}
	if c.Behavior.RecentHistorySize < 0 {
		return errors.New("behavior.recent_history_size must be >= 0")
	}
	if c.RateLimit.SoftLimit < 0 || c.RateLimit.HardLimit < 0 {
		return errors.New("rate_limit values must be >= 0")
	}
	if c.RateLimit.HardLimit > 0 && c.RateLimit.SoftLimit > c.RateLimit.HardLimit {
		return errors.New("rate_limit.soft_limit must be <= rate_limit.hard_limit")
	}
	if c.Lenka.TimeoutMs < 0 {
		return errors.New("lenka.timeout_ms must be >= 0")
	}
	if c.Lenka.HistoryTurns < 0 {
		return errors.New("lenka.history_turns must be >= 0")
	}
	if c.Lenka.MaxNewTokens < 0 {
		return errors.New("lenka.max_new_tokens must be >= 0")
	}
	if c.Lenka.SchizoProb < 0 || c.Lenka.SchizoProb > 1 {
		return errors.New("lenka.schizo_prob must be between 0 and 1")
	}
	return nil
}

func (c *Config) TypingDelay() time.Duration {
	return time.Duration(c.Behavior.TypingDelayMs) * time.Millisecond
}

func (c *Config) LenkaTimeout() time.Duration {
	return time.Duration(c.Lenka.TimeoutMs) * time.Millisecond
}

func (c *Config) RateWindow() time.Duration {
	return time.Duration(c.RateLimit.WindowSeconds) * time.Second
}

func (c *Config) NamesMap() map[string]bool {
	names := make(map[string]bool, len(c.Bot.Names))
	for _, name := range c.Bot.Names {
		if c.Bot.CaseInsensitiveNames {
			names[strings.ToLower(name)] = true
		} else {
			names[name] = true
		}
	}
	return names
}

func cleanLines(items []string) []string {
	out := make([]string, 0, len(items))
	for _, item := range items {
		trimmed := strings.TrimSpace(item)
		if trimmed != "" {
			out = append(out, trimmed)
		}
	}
	return out
}
