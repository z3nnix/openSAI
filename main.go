package main

import (
	"context"
	"flag"
	"io"
	"log"
	"os"
	"os/signal"
	"path/filepath"
	"sync"
	"syscall"
	"time"

	"OpenSAI/internal/collector"
	"OpenSAI/internal/config"
	"OpenSAI/internal/core"
	"OpenSAI/internal/engines"
	"OpenSAI/internal/store"
	"OpenSAI/internal/transport"
	"OpenSAI/internal/transport/console"
	"OpenSAI/internal/transport/discord"
	"OpenSAI/internal/transport/telegram"
)

func main() {
	configPath := flag.String("config", config.DefaultPath, "path to config.toml")
	flag.Parse()

	cfg, err := config.Load(*configPath)
	if err != nil {
		log.Fatalf("config error: %v", err)
	}

	closeLog := setupLogging(cfg.Logging)
	defer closeLog()

	startTime := time.Now()

	st, err := store.NewFileStore(
		cfg.Storage.VocabularyPath,
		cfg.Storage.NeglectedPath,
		cfg.Storage.LocalDictsDir,
		cfg.Behavior.LearnBlocklist,
	)
	if err != nil {
		log.Fatalf("store init error: %v", err)
	}
	log.Printf("loaded %d phrases from %s", st.VocabCount(), cfg.Storage.VocabularyPath)

	engine, err := engines.New(cfg.Bot.Engine, engines.Deps{
		Names:           cfg.NamesMap(),
		Responses:       cfg.Bot.Responses,
		Store:           st,
		CommandPrefix:   cfg.Bot.CommandPrefix,
		TypingDelay:     cfg.TypingDelay(),
		RandomEvery:     cfg.Behavior.RandomReplyEvery,
		HistorySize:     cfg.Behavior.RecentHistorySize,
		CaseInsensitive: cfg.Bot.CaseInsensitiveNames,
		Lenka: engines.LenkaOptions{
			Endpoint:          cfg.Lenka.Endpoint,
			Timeout:           cfg.LenkaTimeout(),
			HistoryTurns:      cfg.Lenka.HistoryTurns,
			MaxNewTokens:      cfg.Lenka.MaxNewTokens,
			Temperature:       cfg.Lenka.Temperature,
			TopP:              cfg.Lenka.TopP,
			TopK:              cfg.Lenka.TopK,
			RepetitionPenalty: cfg.Lenka.RepetitionPenalty,
			NoRepeatNgramSize: cfg.Lenka.NoRepeatNgramSize,
			SchizoProb:        cfg.Lenka.SchizoProb,
			SchizoTemp:        cfg.Lenka.SchizoTemp,
			FallbackToVocab:   cfg.Lenka.FallbackToVocab,
		},
	})
	if err != nil {
		log.Fatalf("engine init error: %v", err)
	}
	log.Printf("using engine: %s", engine.Name())

	registry := core.NewRegistry()
	registry.Register(core.NewFetchCommand(startTime, cfg.Bot.Info, engine.Name(), st))
	registry.Register(core.NewAmnesiaCommand(st))

	limiter := core.NewRateLimiter(cfg.RateLimit.SoftLimit, cfg.RateLimit.HardLimit, cfg.RateWindow())
	router := core.NewRouter(startTime, cfg.Bot.CommandPrefix, registry, engine, limiter)

	if cfg.Dataset.Enabled && cfg.Dataset.File != "" {
		col, err := collector.NewJSONL(cfg.Dataset.File, cfg.Behavior.LearnBlocklist)
		if err != nil {
			log.Fatalf("dataset init error: %v", err)
		}
		defer func() {
			if err := col.Close(); err != nil {
				log.Printf("dataset close error: %v", err)
			}
		}()
		router.SetCollector(col, st.IsNeglected)
		log.Printf("collecting dataset to %s", cfg.Dataset.File)
	}

	adapters, err := buildAdapters(cfg)
	if err != nil {
		log.Fatalf("transport init error: %v", err)
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	handlers := router.Handlers()
	cmdSpecs := router.CommandSpecs()

	var wg sync.WaitGroup
	for _, adapter := range adapters {
		adapter := adapter
		wg.Add(1)
		go func() {
			defer wg.Done()
			log.Printf("starting transport: %s", adapter.Name())
			if err := adapter.Start(ctx, cmdSpecs, handlers); err != nil {
				log.Printf("[%s] transport stopped with error: %v", adapter.Name(), err)
			}
		}()
	}

	<-ctx.Done()
	log.Println("shutting down...")
	wg.Wait()
	log.Println("stopped.")
}

func buildAdapters(cfg config.Config) ([]transport.Adapter, error) {
	var adapters []transport.Adapter

	if cfg.Tokens.Telegram != "" {
		tg, err := telegram.New(telegram.Options{
			Token: cfg.Tokens.Telegram,
			Debug: cfg.Telegram.Debug,
		})
		if err != nil {
			return nil, err
		}
		adapters = append(adapters, tg)
	}

	if cfg.Tokens.Discord != "" {
		dc, err := discord.New(discord.Options{
			Token:            cfg.Tokens.Discord,
			GuildID:          cfg.Discord.GuildID,
			RegisterCommands: cfg.Discord.RegisterCommands,
		})
		if err != nil {
			return nil, err
		}
		adapters = append(adapters, dc)
	}

	if cfg.Console.Enabled {
		adapters = append(adapters, console.New())
	}

	return adapters, nil
}

func setupLogging(cfg config.LoggingConfig) func() {
	if !cfg.Enabled || cfg.File == "" {
		return func() {}
	}
	if dir := filepath.Dir(cfg.File); dir != "" && dir != "." {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			log.Printf("cannot create log dir %q: %v (using stdout only)", dir, err)
			return func() {}
		}
	}
	f, err := os.OpenFile(cfg.File, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
	if err != nil {
		log.Printf("cannot open log file %q: %v (using stdout only)", cfg.File, err)
		return func() {}
	}
	log.SetOutput(io.MultiWriter(os.Stderr, f))
	return func() {
		_ = f.Close()
	}
}
