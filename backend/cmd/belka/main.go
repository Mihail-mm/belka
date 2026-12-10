// Command belka runs the Belka backend: a single binary with all modules.
package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"
	_ "time/tzdata" // user timezones must resolve on any host (Windows, minimal images)

	"github.com/Mihail-mm/belka/backend/internal/config"
	"github.com/Mihail-mm/belka/backend/internal/gtd"
	"github.com/Mihail-mm/belka/backend/internal/identity"
	"github.com/Mihail-mm/belka/backend/internal/ops"
	"github.com/Mihail-mm/belka/backend/internal/postgres"
	"github.com/Mihail-mm/belka/backend/internal/scheduler"
	"github.com/Mihail-mm/belka/backend/internal/settings"
	"github.com/Mihail-mm/belka/backend/internal/telegram"
	"github.com/Mihail-mm/belka/backend/internal/voice"
)

func main() {
	logger := slog.New(slog.NewJSONHandler(os.Stdout, nil))
	if err := run(logger); err != nil {
		logger.Error("fatal", "err", err)
		os.Exit(1)
	}
}

func run(logger *slog.Logger) error {
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	cfg, err := config.Load()
	if err != nil {
		return err
	}

	pool, err := postgres.Open(ctx, cfg.DatabaseURL)
	if err != nil {
		return fmt.Errorf("open database: %w", err)
	}
	defer pool.Close()

	if err := postgres.Migrate(ctx, pool); err != nil {
		return err
	}
	logger.Info("migrations applied")

	sched := scheduler.New(scheduler.NewPGStore(pool), logger)
	gtdService := gtd.NewService(pool, sched)
	var voiceStore voice.ObjectStore
	if cfg.VoiceEnabled {
		voiceStore = voice.NewR2Store(cfg.R2AccountID, cfg.R2AccessKeyID, cfg.R2SecretKey, cfg.R2VoiceBucket)
	} else {
		logger.Warn("voice input disabled: OpenAI and R2 settings are not configured")
	}
	handlers := telegram.NewHandlers(
		identity.NewService(pool, sched),
		gtdService,
		settings.NewService(pool, sched),
		telegram.NewPGDialogs(pool),
	)
	tgBot, err := telegram.NewBot(ctx, cfg.TelegramToken, handlers, logger, voiceStore)
	if err != nil {
		return err
	}

	opsHandler := ops.NewHandler()
	srv := &http.Server{
		Addr:              cfg.HTTPAddr,
		Handler:           opsHandler,
		ReadHeaderTimeout: 5 * time.Second,
	}

	serveErr := make(chan error, 1)
	go func() { serveErr <- srv.ListenAndServe() }()

	botDone := make(chan struct{})
	go func() {
		defer close(botDone)
		tgBot.Run(ctx)
	}()
	schedDone := make(chan struct{})
	go func() {
		defer close(schedDone)
		sched.Run(ctx, tgBot)
	}()
	voiceDone := make(chan struct{})
	if cfg.VoiceEnabled {
		worker := voice.NewWorker(gtdService, voiceStore, cfg.OpenAIAPIKey, tgBot, logger)
		go func() {
			defer close(voiceDone)
			worker.Run(ctx)
		}()
	} else {
		close(voiceDone)
	}

	opsHandler.SetReady()
	logger.Info("started", "http_addr", cfg.HTTPAddr)

	var runErr error
	select {
	case err := <-serveErr:
		runErr = fmt.Errorf("http server: %w", err)
	case <-ctx.Done():
	}

	// Stop the bot and the scheduler and wait for them before the deferred pool.Close runs.
	logger.Info("shutting down")
	stop()
	<-botDone
	<-schedDone
	<-voiceDone
	shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := srv.Shutdown(shutdownCtx); err != nil && !errors.Is(err, http.ErrServerClosed) {
		runErr = errors.Join(runErr, fmt.Errorf("http shutdown: %w", err))
	}
	return runErr
}
