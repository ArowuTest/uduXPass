package main

import (
	"context"
	"fmt"
	"log"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/joho/godotenv"
	"github.com/uduxpass/backend/internal/infrastructure/database"
	"github.com/uduxpass/backend/internal/interfaces/http/server"
	"github.com/uduxpass/backend/internal/usecases/orders"
)

func main() {
	// ── Health-check probe (used by Docker HEALTHCHECK) ────────────────────
	// Running the binary with -healthcheck just hits /health and exits.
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

	dbManager, err := initializeDatabase()
	if err != nil {
		log.Fatalf("Failed to initialize database: %v", err)
	}
	defer func() { _ = dbManager.Close() }()

	// PF-02 fix: start background order-expiry job.
	// Scans for pending orders past their ExpiresAt every minute, marks them
	// expired, and releases held_count back to ticket_tiers so inventory is
	// available for other buyers.
	orderSvc := orders.NewOrderService(
		dbManager.Orders(),
		dbManager.OrderLines(),
		dbManager.InventoryHolds(),
		dbManager.Events(),
		dbManager.TicketTiers(),
		dbManager.Users(),
	)
	go runOrderExpiryJob(orderSvc)

	srv := server.NewServer(config, dbManager)

	addr := fmt.Sprintf("%s:%s", config.Host, config.Port)
	log.Printf("Starting uduXPass API server on %s", addr)

	// Graceful shutdown on SIGINT / SIGTERM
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

// runOrderExpiryJob runs ProcessExpiredOrders every minute for the lifetime of the process.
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

func initializeDatabase() (*database.DatabaseManager, error) {
	// Prefer full DATABASE_URL DSN if set (Render, Railway, etc.)
	if dsn := os.Getenv("DATABASE_URL"); dsn != "" {
		return database.NewDatabaseManager(dsn)
	}

	host := getEnv("DB_HOST", "localhost")
	port := getEnv("DB_PORT", "5432")
	user := getEnv("DB_USER", "ubuntu")
	password := getEnv("DB_PASSWORD", "ubuntu")
	dbname := getEnv("DB_NAME", "uduxpass_db")
	sslmode := getEnv("DB_SSLMODE", "disable")

	databaseURL := fmt.Sprintf("host=%s port=%s user=%s password=%s dbname=%s sslmode=%s",
		host, port, user, password, dbname, sslmode)

	return database.NewDatabaseManager(databaseURL)
}

func getEnv(key, defaultValue string) string {
	if value := os.Getenv(key); value != "" {
		return value
	}
	return defaultValue
}
