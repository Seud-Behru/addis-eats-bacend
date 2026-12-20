package main

import (
	"context"
	"https/github.com/Seud-Behru/addis-eats-bacend/internal/auth"
	"https/github.com/Seud-Behru/addis-eats-bacend/internal/menu"
	"https/github.com/Seud-Behru/addis-eats-bacend/internal/order"
	"https/github.com/Seud-Behru/addis-eats-bacend/internal/storage"
	"https/github.com/Seud-Behru/addis-eats-bacend/internal/user"
	"log"
	"log/slog"
	"net/http"
	"os"
	"strings"
	"time"

	"golang.org/x/time/rate"
)

// version is overridden at build time so a log line can be tied to a commit:
//
//	go build -ldflags "-X main.version=$(git rev-parse --short HEAD)" ./cmd/api
var version = "dev"

type config struct {
	addr      string   // listen address
	env       string   // "development" or anything else (= production)
	origins   []string // allowed CORS origins
	jwtSecret string   // NEW: signs and verifies access tokens. NEVER logged.
	uploadDir string   // local upload directory
}

type application struct {
	config        config
	logger        *slog.Logger
	dishes        menu.DishStore
	orders        order.Store
	users         user.Store         // NEW
	auth          *auth.Service      // NEW: signs and verifies access tokens
	tokens        *auth.RefreshStore // NEW: refresh tokens (stored hashed)
	uploads       storage.Store
	globalLimiter *ipLimiter
	authLimiter   *ipLimiter
}

// @title						Addis Eats API
// @version					1.0
// @description				Food delivery API for Addis Ababa.
// @host						localhost:8080
// @BasePath					/
// @securityDefinitions.apikey	BearerAuth
// @in							header
// @name						Authorization
// @description				Type "Bearer" followed by a space and the access token.
func main() {
	cfg := config{
		addr:      getEnv("API_ADDR", ":8080"),
		env:       getEnv("APP_ENV", "development"),
		origins:   readOrigins(),
		jwtSecret: os.Getenv("JWT_SECRET"),
		uploadDir: getEnv("UPLOAD_DIR", "./uploads"),
	}

	var handler slog.Handler
	if cfg.env == "development" {
		handler = slog.NewTextHandler(os.Stdout, &slog.HandlerOptions{Level: slog.LevelDebug})
	} else {
		handler = slog.NewJSONHandler(os.Stdout, &slog.HandlerOptions{Level: slog.LevelInfo})
	}
	logger := slog.New(handler)

	// Refuse to start without a strong secret. (Say what is wrong, never print the secret.)
	if len(cfg.jwtSecret) < 32 {
		logger.Error("JWT_SECRET must be set and at least 32 characters long")
		os.Exit(1)
	}

	users, err := user.NewMemoryStore() // seeds three demo users
	if err != nil {
		logger.Error("seeding users failed", "err", err)
		os.Exit(1)
	}
	uploads, err := storage.NewLocalStore(cfg.uploadDir)
	if err != nil {
		logger.Error("initializing upload store failed", "err", err)
		os.Exit(1)
	}

	tokens := auth.NewRefreshStore()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	app := &application{
		config:        cfg,
		logger:        logger,
		dishes:        menu.NewMemoryStore(),
		orders:        order.NewMemoryStore(),
		users:         users,
		auth:          auth.NewService(cfg.jwtSecret, tokens),
		tokens:        tokens,
		uploads:       uploads,
		globalLimiter: newIPLimiter(ctx, rate.Limit(5), 20, 3*time.Minute, time.Minute),
		authLimiter:   newIPLimiter(ctx, rate.Every(12*time.Second), 5, 10*time.Minute, time.Minute),
	}

	srv := &http.Server{
		Addr:         cfg.addr,
		Handler:      app.routes(),
		ErrorLog:     slog.NewLogLogger(handler, slog.LevelError),
		ReadTimeout:  5 * time.Second,
		WriteTimeout: 10 * time.Second,
		IdleTimeout:  time.Minute,
	}

	logger.Info("starting server",
		"addr", cfg.addr,
		"env", cfg.env,
		"version", version)

	log.Fatal(srv.ListenAndServe())
}

func getEnv(key, def string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return def
}

// readOrigins reads CORS_ORIGINS="http://localhost:3000,https://addiseats.et".
func readOrigins() []string {
	raw := os.Getenv("CORS_ORIGINS")
	if raw == "" {
		return []string{"http://localhost:3000"}
	}

	var origins []string
	for _, o := range strings.Split(raw, ",") {
		if o = strings.TrimSpace(o); o != "" {
			origins = append(origins, o)
		}
	}
	return origins
}
