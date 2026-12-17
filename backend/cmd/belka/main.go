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
	"github.com/Mihail-mm/belka/backend/internal/google"
	"github.com/Mihail-mm/belka/backend/internal/gtd"
	"github.com/Mihail-mm/belka/backend/internal/identity"
	"github.com/Mihail-mm/belka/backend/internal/ops"
	"github.com/Mihail-mm/belka/backend/internal/postgres"
	"github.com/Mihail-mm/belka/backend/internal/scheduler"
	"github.com/Mihail-mm/belka/backend/internal/settings"
	"github.com/Mihail-mm/belka/backend/internal/telegram"
	"github.com/Mihail-mm/belka/backend/internal/voice"
	"github.com/Mihail-mm/belka/backend/internal/web"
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
	voiceEnabled := cfg.OpenAIAPIKey != ""
	if !voiceEnabled {
		logger.Warn("voice capture is off: BELKA_OPENAI_API_KEY is not set")
	}
	var (
		googleService *google.Service
		googleClient  *google.Client
		googleStore   *google.PGStore
		tokenCipher   *google.Cipher
		calendar      telegram.Google // stays a nil interface when Google Calendar is off
	)
	if cfg.Google == nil {
		logger.Warn("Google Calendar is off: BELKA_GOOGLE_CLIENT_ID is not set")
	} else {
		tokenCipher, err = google.NewCipher(cfg.Google.TokenKey)
		if err != nil {
			return fmt.Errorf("BELKA_TOKEN_KEY: %w", err)
		}
		googleClient = google.NewClient(cfg.Google.ClientID, cfg.Google.ClientSecret, cfg.Google.PublicURL+google.CallbackPath)
		googleStore = google.NewPGStore(pool)
		googleService = google.NewService(googleClient, googleStore, tokenCipher)
		calendar = googleService
	}
	users := identity.NewService(pool, sched)
	handlers := telegram.NewHandlers(
		users,
		gtdService,
		settings.NewService(pool, sched),
		telegram.NewPGDialogs(pool),
		voiceEnabled,
		calendar,
		cfg.WebURL,
	)
	tgBot, err := telegram.NewBot(ctx, cfg.TelegramToken, handlers, logger)
	if err != nil {
		return err
	}
	var (
		puller       *google.Puller
		calendarSync web.CalendarSync // stays a nil interface when Google Calendar is off
	)
	if googleService != nil {
		puller = google.NewPuller(googleStore, googleClient, tokenCipher, sched, tgBot, logger)
		handlers.SetCalendarSync(puller)
		calendarSync = puller
	}

	if cfg.WebURL != "" {
		if err := tgBot.SetBoardButton(ctx, cfg.WebURL); err != nil {
			return err
		}
	}

	opsHandler := ops.NewHandler()
	api, err := web.NewServer(users, web.NewPGSessions(pool), gtdService, tgBot, calendarSync, cfg.TelegramToken, tgBot.Username(), logger)
	if err != nil {
		return err
	}
	api.Routes(opsHandler)
	if cfg.WebDir != "" {
		app, err := web.App(cfg.WebDir)
		if err != nil {
			return err
		}
		opsHandler.Handle("GET /app/", app)
		opsHandler.Handle("GET /app", http.RedirectHandler("/app/", http.StatusMovedPermanently))
	}
	if googleService != nil {
		opsHandler.Handle("GET "+google.CallbackPath, google.NewCallbackHandler(googleService, tgBot, logger))
	}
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
	if voiceEnabled {
		worker := voice.NewWorker(gtdService, tgBot, voice.NewOpenAI(cfg.OpenAIAPIKey), logger)
		go func() {
			defer close(voiceDone)
			worker.Run(ctx)
		}()
	} else {
		close(voiceDone)
	}
	pushDone := make(chan struct{})
	pullDone := make(chan struct{})
	if googleService != nil {
		pusher := google.NewPusher(googleStore, googleClient, tokenCipher, tgBot, logger)
		go func() {
			defer close(pushDone)
			pusher.Run(ctx)
		}()
		go func() {
			defer close(pullDone)
			puller.Run(ctx)
		}()
	} else {
		close(pushDone)
		close(pullDone)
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
	<-pushDone
	<-pullDone
	shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := srv.Shutdown(shutdownCtx); err != nil && !errors.Is(err, http.ErrServerClosed) {
		runErr = errors.Join(runErr, fmt.Errorf("http shutdown: %w", err))
	}
	return runErr
}
