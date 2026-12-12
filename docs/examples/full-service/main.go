//go:build ignore

// Example: Complete HTTP service combining multiple GoKart components.
//
// This loopback-only example demonstrates:
//   - Structured logging
//   - Configuration from file + environment
//   - PostgreSQL database with connection pooling
//   - Redis caching for individual users only
//   - HTTP server with middleware and graceful shutdown
//   - Health check and API endpoints
//   - Transaction support
//
// Prerequisites:
//   - PostgreSQL running
//   - Redis running on localhost:6379
//   - config.yaml file (or environment variables)
//
// Run with: go run main.go
// Test offline with: go test main.go main_test.go
// GET /api/users?after=42&limit=25 returns an array ordered by increasing ID.
// Start without after, then pass the last ID until the array is empty.
// The default and maximum page size is 100.
package main

import (
	"context"
	"fmt"
	"log"
	"log/slog"
	"net/http"
	"os"
	"strconv"
	"time"

	"github.com/dotcommander/gokart"
	"github.com/dotcommander/gokart/cache"
	"github.com/dotcommander/gokart/logger"
	"github.com/dotcommander/gokart/postgres"
	"github.com/dotcommander/gokart/web"
	"github.com/go-chi/chi/v5"
	"github.com/go-chi/chi/v5/middleware"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// Config holds application configuration
type Config struct {
	Port     int    `mapstructure:"port"`
	LogLevel string `mapstructure:"log_level"`

	Database struct {
		URL      string `mapstructure:"url"`
		MaxConns int32  `mapstructure:"max_conns"`
	} `mapstructure:"database"`

	Redis struct {
		Addr      string `mapstructure:"addr"`
		KeyPrefix string `mapstructure:"key_prefix"`
	} `mapstructure:"redis"`
}

// User represents a user in the system
type User struct {
	ID        int       `json:"id"`
	Name      string    `json:"name"`
	Email     string    `json:"email"`
	CreatedAt time.Time `json:"created_at"`
}

// App holds application dependencies
type App struct {
	config *Config
	log    *slog.Logger
	db     *pgxpool.Pool
	cache  *cache.Cache
}

func main() {
	if err := run(context.Background()); err != nil {
		log.Printf("full-service: %v", err)
		os.Exit(1)
	}
}

func run(ctx context.Context) error {

	// Load configuration with defaults
	defaults := Config{
		Port:     8080,
		LogLevel: "info",
		Database: struct {
			URL      string `mapstructure:"url"`
			MaxConns int32  `mapstructure:"max_conns"`
		}{
			URL:      os.Getenv("DATABASE_URL"),
			MaxConns: 25,
		},
		Redis: struct {
			Addr      string `mapstructure:"addr"`
			KeyPrefix string `mapstructure:"key_prefix"`
		}{
			Addr:      "localhost:6379",
			KeyPrefix: "fullservice:",
		},
	}

	cfg, err := gokart.LoadConfigWithDefaults(defaults, "config.yaml")
	if err != nil {
		log.Printf("Config warning: %v (using defaults)", err)
		cfg = defaults
	}

	// Initialize logger
	appLog := logger.New(logger.Config{
		Level:  cfg.LogLevel,
		Format: "json",
	})

	appLog.Info("Starting application", "port", cfg.Port)

	// Initialize database (skip if no URL configured)
	var db *pgxpool.Pool
	if cfg.Database.URL != "" {
		db, err = postgres.OpenWithConfig(ctx, postgres.Config{
			URL:      cfg.Database.URL,
			MaxConns: cfg.Database.MaxConns,
		})
		if err != nil {
			return fmt.Errorf("connect to database: %w", err)
		}
		defer db.Close()
		appLog.Info("Connected to PostgreSQL")
	} else {
		appLog.Warn("No DATABASE_URL configured, running without database")
	}

	// Initialize cache
	cacheClient, err := cache.OpenWithConfig(ctx, cache.Config{
		Addr:      cfg.Redis.Addr,
		KeyPrefix: cfg.Redis.KeyPrefix,
	})
	if err != nil {
		appLog.Warn("Cache connection failed, running without cache", "err", err)
		cacheClient = nil
	} else {
		defer cacheClient.Close()
		appLog.Info("Connected to Redis")
	}

	// Create application instance
	app := &App{
		config: &cfg,
		log:    appLog,
		db:     db,
		cache:  cacheClient,
	}

	// Setup router with caller-selected middleware
	router := web.NewRouter(web.RouterConfig{
		Middleware: []func(http.Handler) http.Handler{
			middleware.RequestID,
			middleware.RealIP,
			middleware.Recoverer,
		},
		Timeout: 30 * time.Second,
	})

	// Health check
	router.Get("/health", app.healthHandler)

	// API routes
	router.Route("/api", func(r chi.Router) {
		r.Get("/users", app.listUsersHandler)
		r.Get("/users/{id}", app.getUserHandler)
		r.Post("/users", app.createUserHandler)
	})

	// Start server with graceful shutdown
	addr := listenAddr(cfg.Port)
	appLog.Info("Server starting", "addr", addr)

	if err := web.ListenAndServe(addr, router); err != nil {
		return fmt.Errorf("serve: %w", err)
	}
	return nil
}

// healthHandler returns service health status
func (app *App) healthHandler(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()

	health := map[string]string{
		"status": "ok",
	}

	// Check database
	if app.db != nil {
		if err := app.db.Ping(ctx); err != nil {
			health["database"] = "unhealthy"
			health["status"] = "degraded"
		} else {
			health["database"] = "healthy"
		}
	} else {
		health["database"] = "not configured"
	}

	// Check cache
	if app.cache != nil {
		if _, err := app.cache.Client().Get(ctx, app.cache.Key("_health_check")).Result(); err != nil && !cache.IsNil(err) {
			health["cache"] = "unhealthy"
			health["status"] = "degraded"
		} else {
			health["cache"] = "healthy"
		}
	} else {
		health["cache"] = "not configured"
	}

	status := http.StatusOK
	if health["status"] == "degraded" {
		status = http.StatusServiceUnavailable
	}

	web.JSONStatus(w, status, health)
}

func listenAddr(port int) string {
	return fmt.Sprintf("127.0.0.1:%d", port)
}

// Read pages directly: an in-flight list read could otherwise repopulate
// the cache with a stale snapshot after a create commits.
func (app *App) listUsersHandler(w http.ResponseWriter, r *http.Request) {
	if app.db == nil {
		web.Error(w, http.StatusServiceUnavailable, "Database not available")
		return
	}

	serveUserPage(w, r, app.db.Query, app.log)
}

type queryUsers func(context.Context, string, ...any) (pgx.Rows, error)

func serveUserPage(w http.ResponseWriter, r *http.Request, query queryUsers, logger *slog.Logger) {
	const maxLimit = 100
	params := r.URL.Query()
	after, limit := 0, maxLimit
	if params.Has("after") {
		id, err := strconv.ParseInt(params.Get("after"), 10, 32)
		if err != nil || id < 0 {
			web.Error(w, http.StatusBadRequest, "Invalid after ID")
			return
		}
		after = int(id)
	}
	if params.Has("limit") {
		n, err := strconv.Atoi(params.Get("limit"))
		if err != nil || n < 1 {
			web.Error(w, http.StatusBadRequest, "Invalid limit")
			return
		}
		limit = min(n, maxLimit)
	}

	users, err := fetchUsers(r.Context(), query, after, limit)
	if err != nil {
		logger.Error("Failed to fetch users", "err", err)
		web.Error(w, http.StatusInternalServerError, "Failed to fetch users")
		return
	}

	web.JSON(w, users)
}

// getUserHandler returns a single user by ID
func (app *App) getUserHandler(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	id := chi.URLParam(r, "id")

	// Try cache first
	cacheKey := fmt.Sprintf("user:%s", id)
	if app.cache != nil {
		var user User
		err := app.cache.GetJSON(ctx, cacheKey, &user)
		if err == nil {
			web.JSON(w, user)
			return
		}
	}

	if app.db == nil {
		web.Error(w, http.StatusServiceUnavailable, "Database not available")
		return
	}

	var user User
	err := app.db.QueryRow(ctx,
		"SELECT id, name, email, created_at FROM users WHERE id = $1",
		id,
	).Scan(&user.ID, &user.Name, &user.Email, &user.CreatedAt)

	if err != nil {
		if err == pgx.ErrNoRows {
			web.Error(w, http.StatusNotFound, "User not found")
			return
		}
		app.log.Error("Failed to fetch user", "err", err, "id", id)
		web.Error(w, http.StatusInternalServerError, "Failed to fetch user")
		return
	}

	// Cache the result
	if app.cache != nil {
		if err := app.cache.SetJSON(ctx, cacheKey, user, 10*time.Minute); err != nil {
			app.log.Warn("Failed to cache user", "err", err, "id", id)
		}
	}

	web.JSON(w, user)
}

// createUserHandler creates a new user
func (app *App) createUserHandler(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()

	if app.db == nil {
		web.Error(w, http.StatusServiceUnavailable, "Database not available")
		return
	}

	var input struct {
		Name  string `json:"name" validate:"notblank"`
		Email string `json:"email" validate:"required,email"`
	}

	fields, err := web.BindAndValidate(r, web.NewStandardValidator(), &input)
	if err != nil {
		web.Error(w, http.StatusBadRequest, "Invalid request body")
		return
	}
	if fields != nil {
		web.JSONStatus(w, http.StatusUnprocessableEntity, map[string]any{"errors": fields})
		return
	}

	// Use transaction for the insert
	var user User
	err = postgres.Transaction(ctx, app.db, func(tx pgx.Tx) error {
		return tx.QueryRow(ctx,
			"INSERT INTO users (name, email) VALUES ($1, $2) RETURNING id, name, email, created_at",
			input.Name, input.Email,
		).Scan(&user.ID, &user.Name, &user.Email, &user.CreatedAt)
	})

	if err != nil {
		app.log.Error("Failed to create user", "err", err)
		web.Error(w, http.StatusInternalServerError, "Failed to create user")
		return
	}

	app.log.Info("User created", "id", user.ID, "email", user.Email)
	web.JSONStatus(w, http.StatusCreated, user)
}

func fetchUsers(ctx context.Context, query queryUsers, after, limit int) ([]User, error) {
	rows, err := query(ctx, "SELECT id, name, email, created_at FROM users WHERE id > $1 ORDER BY id LIMIT $2", after, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	users := make([]User, 0, limit)
	for rows.Next() {
		var u User
		if err := rows.Scan(&u.ID, &u.Name, &u.Email, &u.CreatedAt); err != nil {
			return nil, err
		}
		users = append(users, u)
	}

	return users, rows.Err()
}

// Example: Database schema for this service
//
// Run this SQL to create the required table:
//
//	CREATE TABLE users (
//	    id SERIAL PRIMARY KEY,
//	    name TEXT NOT NULL,
//	    email TEXT NOT NULL UNIQUE,
//	    created_at TIMESTAMP DEFAULT NOW()
//	);
//
// Example: config.yaml
//
//	port: 8080
//	log_level: debug
//
//	database:
//	  url: postgres://user:password@localhost:5432/mydb
//	  max_conns: 25
//
//	redis:
//	  addr: localhost:6379
//	  key_prefix: "myapp:"
//
// Example: Environment variables
//
// All config values can be overridden with env vars:
//   export PORT=9000
//   export LOG_LEVEL=debug
//   export DATABASE_URL=postgres://user:pass@localhost:5432/db
//   export DATABASE_MAX_CONNS=50
//   export REDIS_ADDR=redis.example.com:6379
