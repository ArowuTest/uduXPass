package main

import (
	"context"
	"database/sql"
	"fmt"
	"log"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"sort"
	"strings"
	"syscall"
	"time"

	"github.com/joho/godotenv"
	_ "github.com/lib/pq"
	"github.com/uduxpass/backend/internal/infrastructure/database"
	"github.com/uduxpass/backend/internal/interfaces/http/server"
	"github.com/uduxpass/backend/internal/usecases/orders"
)

func main() {
	// ── Health-check probe (used by Docker HEALTHCHECK) ────────────────────
	if len(os.Args) > 1 && os.Args[1] == "-healthcheck" {
		port := getEnv("PORT", "8080")
		url := fmt.Sprintf("http://localhost:%s/health", port)
		resp, err := http.Get(url) //nolint:gosec,noctx
		if err != nil || resp.StatusCode != http.StatusOK {
			os.Exit(1)
		}
		os.Exit(0)
	}

	if err := godotenv.Load(); err != nil {
		log.Println("Warning: .env file not found, using environment variables")
	}

	config := &server.Config{
		Host:               getEnv("HOST", "0.0.0.0"),
		Port:               getEnv("PORT", "8080"),
		Environment:        getEnv("ENV", "development"),
		JWTSecret:          getEnv("JWT_SECRET", "uduxpass-default-secret-key"),
		CORSAllowedOrigins: getEnv("CORS_ALLOWED_ORIGINS", "*"),
	}

	// ── Connect to database (with retry backoff) ───────────────────────────
	dbManager, err := initializeDatabase()
	if err != nil {
		log.Fatalf("Failed to initialize database: %v", err)
	}
	defer func() { _ = dbManager.Close() }()

	// ── Run migrations automatically on startup ────────────────────────────
	dsn := buildDSN()
	if migrErr := runMigrations(dsn); migrErr != nil {
		log.Printf("WARNING: migrations failed: %v — continuing startup", migrErr)
	}

	// ── Start background order-expiry job ──────────────────────────────────
	orderSvc := orders.NewOrderService(
		dbManager.Orders(),
		dbManager.OrderLines(),
		dbManager.InventoryHolds(),
		dbManager.Events(),
		dbManager.TicketTiers(),
		dbManager.Users(),
	)
	go runOrderExpiryJob(orderSvc)

	// ── Start HTTP server ──────────────────────────────────────────────────
	srv := server.NewServer(config, dbManager)

	addr := fmt.Sprintf("%s:%s", config.Host, config.Port)
	log.Printf("Starting uduXPass API server on %s", addr)

	quit := make(chan os.Signal, 1)
	signal.Notify(quit, syscall.SIGINT, syscall.SIGTERM)

	go func() {
		if err := srv.Start(); err != nil {
			log.Printf("Server stopped: %v", err)
		}
	}()

	<-quit
	log.Println("Shutting down server...")
}

// ── Auto-migration ─────────────────────────────────────────────────────────

// runMigrations applies any pending .sql migrations from ./migrations/ directory.
func runMigrations(dsn string) error {
	db, err := sql.Open("postgres", dsn)
	if err != nil {
		return fmt.Errorf("open: %w", err)
	}
	defer func() { _ = db.Close() }()

	// Ensure migrations table exists
	if _, err := db.Exec(`CREATE TABLE IF NOT EXISTS schema_migrations (
		version    VARCHAR(255) PRIMARY KEY,
		applied_at TIMESTAMP WITH TIME ZONE DEFAULT NOW()
	)`); err != nil {
		return fmt.Errorf("create migrations table: %w", err)
	}

	// Read applied versions
	rows, err := db.Query("SELECT version FROM schema_migrations")
	if err != nil {
		return fmt.Errorf("read migrations: %w", err)
	}
	applied := map[string]bool{}
	for rows.Next() {
		var v string
		_ = rows.Scan(&v)
		applied[v] = true
	}
	_ = rows.Close()

	// Load migration files
	migrDir := getEnv("MIGRATIONS_DIR", "./migrations")
	entries, err := os.ReadDir(migrDir)
	if err != nil {
		return fmt.Errorf("read migrations dir %s: %w", migrDir, err)
	}

	type mig struct{ version, path string }
	var pending []mig
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".sql") {
			continue
		}
		parts := strings.SplitN(e.Name(), "_", 2)
		if len(parts) < 2 {
			continue
		}
		version := parts[0]
		if !applied[version] {
			pending = append(pending, mig{version, filepath.Join(migrDir, e.Name())})
		}
	}
	sort.Slice(pending, func(i, j int) bool { return pending[i].version < pending[j].version })

	if len(pending) == 0 {
		log.Println("[migrate] all migrations already applied")
		return nil
	}
	log.Printf("[migrate] applying %d pending migration(s)", len(pending))

	for _, m := range pending {
		sqlBytes, err := os.ReadFile(m.path)
		if err != nil {
			return fmt.Errorf("read %s: %w", m.path, err)
		}
		if _, err := db.Exec(string(sqlBytes)); err != nil {
			// Log and continue — some migrations may contain IF NOT EXISTS or idempotent DDL
			log.Printf("[migrate] WARN %s: %v", m.path, err)
		} else {
			if _, err := db.Exec("INSERT INTO schema_migrations (version) VALUES ($1) ON CONFLICT DO NOTHING", m.version); err != nil {
				log.Printf("[migrate] WARN record %s: %v", m.version, err)
			} else {
				log.Printf("[migrate] ✓ %s", filepath.Base(m.path))
			}
		}
	}
	log.Println("[migrate] done")
	return nil
}

// buildDSN returns the database connection string from env vars.
func buildDSN() string {
	if dsn := os.Getenv("DATABASE_URL"); dsn != "" {
		return dsn
	}
	return fmt.Sprintf("host=%s port=%s user=%s password=%s dbname=%s sslmode=%s",
		getEnv("DB_HOST", "localhost"),
		getEnv("DB_PORT", "5432"),
		getEnv("DB_USER", "ubuntu"),
		getEnv("DB_PASSWORD", "ubuntu"),
		getEnv("DB_NAME", "uduxpass_db"),
		getEnv("DB_SSLMODE", "disable"),
	)
}

// ── Database init ──────────────────────────────────────────────────────────

func initializeDatabase() (*database.DatabaseManager, error) {
	dsn := buildDSN()
	if strings.HasPrefix(dsn, "postgresql://") || strings.HasPrefix(dsn, "postgres://") {
		log.Printf("[db] using DATABASE_URL DSN")
	} else {
		log.Printf("[db] using individual DB_* vars")
	}
	return database.NewDatabaseManager(dsn)
}

// ── Background jobs ────────────────────────────────────────────────────────

func runOrderExpiryJob(svc *orders.OrderService) {
	ticker := time.NewTicker(1 * time.Minute)
	defer ticker.Stop()
	for range ticker.C {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		if err := svc.ProcessExpiredOrders(ctx); err != nil {
			log.Printf("[expiry-job] error processing expired orders: %v", err)
		}
		cancel()
	}
}

// ── Helpers ────────────────────────────────────────────────────────────────

func getEnv(key, defaultValue string) string {
	if value := os.Getenv(key); value != "" {
		return value
	}
	return defaultValue
}
