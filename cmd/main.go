package main

import (
	"context"
	"fmt"
	"log/slog"
	"os"
	"strconv"
	"time"

	"github.com/tgustinak/poh-web/internal/admin"
	"github.com/tgustinak/poh-web/internal/app"
	"github.com/tgustinak/poh-web/internal/auth"
	"github.com/tgustinak/poh-web/internal/config"
	"github.com/tgustinak/poh-web/internal/database"
	"github.com/tgustinak/poh-web/internal/db"
	"github.com/tgustinak/poh-web/internal/logbuffer"
	"github.com/tgustinak/poh-web/internal/server"
	"github.com/tgustinak/poh-web/internal/site"
)

func main() {
	cfg := config.Load()

	if err := cfg.Validate(); err != nil {
		fmt.Fprintf(os.Stderr, "Invalid configuration: %v\n", err)
		os.Exit(1)
	}

	level, _ := config.ParseLogLevel(cfg.LogLevel)
	logs := logbuffer.New(logbuffer.DefaultMaxEntries)
	slog.SetDefault(slog.New(logbuffer.TeeHandler(os.Stderr, &slog.HandlerOptions{Level: level}, logs)))

	ctx := context.Background()

	sqlDB, err := database.Open(ctx, cfg.DatabasePath)
	if err != nil {
		slog.Error("open database", "error", err)
		os.Exit(1)
	}
	defer sqlDB.Close()

	queries := db.New(sqlDB)
	authSvc := auth.NewService(queries)

	if healed, err := authSvc.BackfillSessionCsrf(ctx); err != nil {
		slog.Error("backfill session csrf", "error", err)
		os.Exit(1)
	} else if healed > 0 {
		slog.Info("healed sessions missing csrf token", "count", healed)
	}

	seedAdmin(ctx, authSvc, cfg)

	auth.ConfigureCookies(cfg.BehindProxy, cfg.CookieSecure)
	site.SetBaseURL(cfg.SiteURL)
	site.SetAnalyticsID(cfg.GAMeasurementID)

	shutdownTimeout, err := strconv.Atoi(cfg.ForceShutdownAfterInSeconds)
	if err != nil || shutdownTimeout <= 0 {
		slog.Warn("invalid FORCE_SHUTDOWN_AFTER_IN_SECONDS, using default 10s", "value", cfg.ForceShutdownAfterInSeconds)
		shutdownTimeout = 10
	}

	srv := server.NewServer(server.NewServerOptions{
		Port:                    cfg.Port,
		GracefulShutdownTimeout: time.Duration(shutdownTimeout) * time.Second,
	})

	srv.Mount("/", app.NewMux(app.Deps{
		Auth:              authSvc,
		Queries:           queries,
		UploadDir:         cfg.UploadDir,
		AuthHandler:       admin.NewAuthHandlerWithLimiter(authSvc, auth.DefaultLoginRateLimiter(), cfg.BehindProxy),
		LogsHandler:       admin.NewLogsHandler(logs),
		ConcertsHandler:   admin.NewConcertsHandler(queries),
		VideosHandler:     admin.NewVideosHandler(queries),
		SongsHandler:      admin.NewSongsHandler(queries),
		PlaylistsHandler:  admin.NewPlaylistsHandler(queries),
		GalleryHandler:    admin.NewGalleryHandler(queries, cfg.UploadDir),
		MusicHandler:      admin.NewMusicHandler(queries, cfg.UploadDir),
		AboutHandler:      admin.NewAboutHandler(queries),
		SocialHandler:     admin.NewSocialHandler(queries),
		OrganizersHandler: admin.NewOrganizersHandler(queries, cfg.UploadDir),
		ContactHandler:    admin.NewContactHandler(queries, cfg.UploadDir),
		VPSHandler:        admin.NewVPSHandler(),
	}))

	srv.Start()
}

// seedAdmin creates the initial admin account when ADMIN_EMAIL and
// ADMIN_PASSWORD are set and no users exist yet.
func seedAdmin(ctx context.Context, authSvc *auth.Service, cfg config.Config) {
	if !cfg.NeedsAdminSeed() {
		slog.Warn("ADMIN_EMAIL or ADMIN_PASSWORD not set, skipping admin seed (see .env.example)")

		return
	}

	created, err := authSvc.EnsureAdminUser(ctx, cfg.AdminEmail, cfg.AdminPassword)
	if err != nil {
		slog.Error("seed admin user", "error", err)
		os.Exit(1)
	}

	if created {
		slog.Info("seeded admin user", "email", cfg.AdminEmail)
	}
}
