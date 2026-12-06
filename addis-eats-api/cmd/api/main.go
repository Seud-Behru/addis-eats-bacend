package main

import (
	"https/github.com/Seud-Behru/addis-eats-bacend/internal/menu"
	"https/github.com/Seud-Behru/addis-eats-bacend/internal/order"
	"log"
	"log/slog"
	"net/http"
	"os"
	"strings"
	"time"
)

// version is overridden at build time so a log line can be tied to a commit:
//
//	go build -ldflags "-X main.version=$(git rev-parse --short HEAD)" ./cmd/api
var version = "dev"

type config struct {
	addr    string   // listen address
	env     string   // "development" or anything else (= production)
	origins []string // allowed CORS origins
}

type application struct {
	config config
	logger *slog.Logger // was *log.Logger
	dishes menu.DishReader
	orders order.Store
}

// @title        Addis Eats API
// @version      1.0
// @description  Food delivery API for Addis Ababa.
// @host         localhost:8080
// @BasePath     /
func main() {
	cfg := config{
		addr:    getEnv("API_ADDR", ":8080"),
		env:     getEnv("APP_ENV", "development"),
		origins: readOrigins(),
	}

	// One stream (stdout), one if statement. The environment decides the format.
	var handler slog.Handler
	if cfg.env == "development" {
		handler = slog.NewTextHandler(os.Stdout, &slog.HandlerOptions{Level: slog.LevelDebug})
	} else {
		handler = slog.NewJSONHandler(os.Stdout, &slog.HandlerOptions{Level: slog.LevelInfo})
	}
	logger := slog.New(handler)

	app := &application{
		config: cfg,
		logger: logger,
		dishes: menu.NewMemoryStore(),
		orders: order.NewMemoryStore(),
	}

	srv := &http.Server{
		Addr:         cfg.addr,
		Handler:      app.routes(),
		ErrorLog:     slog.NewLogLogger(handler, slog.LevelError), // net/http's own errors use slog too
		ReadTimeout:  5 * time.Second,
		WriteTimeout: 10 * time.Second,
		IdleTimeout:  time.Minute,
	}

	// Constant message, detail in attributes. Never log the whole config struct.
	logger.Info("starting server",
		"addr", cfg.addr,
		"env", cfg.env,
		"version", version)

	// A server that cannot bind its port must exit non-zero: log.Fatal stays.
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