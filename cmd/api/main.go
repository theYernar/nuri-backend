package main

import (
	"context"
	"errors"
	"flag"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"github.com/google/uuid"

	"github.com/theYernar/nuri-backend/internal/config"
	httpapi "github.com/theYernar/nuri-backend/internal/http"
	"github.com/theYernar/nuri-backend/internal/http/handler"
	"github.com/theYernar/nuri-backend/internal/jobs"
	"github.com/theYernar/nuri-backend/internal/media"
	"github.com/theYernar/nuri-backend/internal/push"
	"github.com/theYernar/nuri-backend/internal/realtime"
	"github.com/theYernar/nuri-backend/internal/repository"
	"github.com/theYernar/nuri-backend/internal/repository/sqlcgen"
	"github.com/theYernar/nuri-backend/internal/service"
)

func main() {
	migrateOnly := flag.Bool("migrate-only", false, "run database migrations and exit")
	flag.Parse()

	cfg, err := config.Load()
	if err != nil {
		slog.Error("failed to load config", "err", err)
		os.Exit(1)
	}

	log := newLogger(cfg.LogLevel)
	slog.SetDefault(log)

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	if cfg.AutoMigrate || *migrateOnly {
		log.Info("running database migrations")
		if err := repository.RunMigrations(ctx, cfg.DatabaseURL); err != nil {
			log.Error("database migrations failed", "err", err)
			os.Exit(1)
		}
		if *migrateOnly {
			log.Info("migrations complete, exiting")
			return
		}
	}

	store, err := repository.NewStore(ctx, cfg.DatabaseURL)
	if err != nil {
		log.Error("database connection failed", "err", err)
		os.Exit(1)
	}
	defer store.Close()

	localStorage, err := media.NewLocalStorage(cfg.MediaDir)
	if err != nil {
		log.Error("media storage init failed", "err", err)
		os.Exit(1)
	}
	var storage media.Storage = localStorage
	if cfg.MediaEncryptionKey != "" {
		encKey, err := media.ParseEncryptionKey(cfg.MediaEncryptionKey)
		if err != nil {
			log.Error("invalid MEDIA_ENCRYPTION_KEY", "err", err)
			os.Exit(1)
		}
		encStorage, err := media.NewEncryptedStorage(localStorage, encKey)
		if err != nil {
			log.Error("encrypted media storage init failed", "err", err)
			os.Exit(1)
		}
		storage = encStorage
		log.Info("media encryption at rest enabled (AES-256-GCM)")
	} else {
		log.Warn("MEDIA_ENCRYPTION_KEY not set; storing media unencrypted")
	}
	signer := media.NewSigner(cfg.PublicBaseURL, cfg.MediaSigningKey, cfg.MediaURLTTL)
	hub := realtime.NewHub(log)

	var pushProvider push.Provider
	if cfg.FirebaseCredentials != "" {
		fcm, err := push.NewFCMProvider(ctx, cfg.FirebaseCredentials)
		if err != nil {
			log.Error("firebase init failed", "err", err)
			os.Exit(1)
		}
		pushProvider = fcm
		log.Info("fcm push provider enabled")
	} else {
		pushProvider = push.NewNoopProvider(log)
		log.Warn("FIREBASE_CREDENTIALS not set; push notifications run in noop mode")
	}

	pushQueue := push.NewQueue(log, pushProvider, cfg.PushWorkers, cfg.PushQueueSize, func(cleanCtx context.Context, userID uuid.UUID, token string) {
		if err := store.ClearUserPushToken(cleanCtx, sqlcgen.ClearUserPushTokenParams{
			ID:        userID,
			PushToken: repository.TextFromString(token),
		}); err != nil {
			log.Warn("failed to clear invalid push token", "user_id", userID, "err", err)
		}
	})
	pushQueue.Start(ctx)

	userSvc := service.NewUserService(log, store, storage, signer, hub, pushQueue)
	pairSvc := service.NewPairService(log, store, storage, signer, hub, pushQueue, cfg.PairRequestTTL)
	momentSvc := service.NewMomentService(log, store, storage, signer, hub, pushQueue)
	moodSvc := service.NewMoodService(log, store, hub, pushQueue)

	jobRunner := jobs.NewRunner(log, store, storage, pairSvc, cfg.InactiveUserDays)
	jobRunner.Start(ctx)

	router := httpapi.NewRouter(ctx, httpapi.RouterDeps{
		Log:        log,
		TrustProxy: cfg.TrustProxy,
		Auth:       userSvc,
		Users:      handler.NewUserHandler(log, userSvc, signer, cfg.MaxUploadBytes),
		Pairs:      handler.NewPairHandler(log, pairSvc, signer),
		Moments:    handler.NewMomentHandler(log, momentSvc, signer, cfg.MaxUploadBytes),
		Moods:      handler.NewMoodHandler(log, moodSvc),
		Media:      handler.NewMediaHandler(log, storage, signer),
		WS:         handler.NewWSHandler(hub),
		Health:     handler.NewHealthHandler(store),
		Legal:      handler.NewLegalHandler(cfg.SupportEmail, cfg.InactiveUserDays),
	})

	srv := &http.Server{
		Addr:              cfg.Addr,
		Handler:           router,
		ReadHeaderTimeout: 10 * time.Second,
		IdleTimeout:       120 * time.Second,
	}

	errCh := make(chan error, 1)
	go func() {
		log.Info("http server listening", "addr", cfg.Addr)
		if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			errCh <- err
		}
		close(errCh)
	}()

	select {
	case <-ctx.Done():
		log.Info("shutdown signal received")
	case err := <-errCh:
		if err != nil {
			log.Error("http server error", "err", err)
			stop()
		}
	}

	shutdownCtx, cancel := context.WithTimeout(context.Background(), cfg.ShutdownTimeout)
	defer cancel()

	hub.CloseAll()
	if err := srv.Shutdown(shutdownCtx); err != nil {
		log.Error("http server shutdown error", "err", err)
	}
	jobRunner.Wait()
	pushQueue.Stop()
	log.Info("server stopped cleanly")
}

func newLogger(level string) *slog.Logger {
	var lvl slog.Level
	switch strings.ToLower(strings.TrimSpace(level)) {
	case "debug":
		lvl = slog.LevelDebug
	case "warn":
		lvl = slog.LevelWarn
	case "error":
		lvl = slog.LevelError
	default:
		lvl = slog.LevelInfo
	}
	return slog.New(slog.NewJSONHandler(os.Stdout, &slog.HandlerOptions{Level: lvl}))
}
