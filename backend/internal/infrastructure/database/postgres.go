package database

import (
	"context"
	"fmt"
	"os"
	"strconv"
	"time"

	"github.com/jmoiron/sqlx"
	_ "github.com/lib/pq"

	"github.com/uduxpass/backend/internal/domain/repositories"
	"github.com/uduxpass/backend/internal/infrastructure/database/postgres"
)

// envInt reads a positive integer from an env var, falling back to def if unset,
// empty, or invalid.
func envInt(key string, def int) int {
	v := os.Getenv(key)
	if v == "" {
		return def
	}
	n, err := strconv.Atoi(v)
	if err != nil || n <= 0 {
		return def
	}
	return n
}

type DatabaseManager struct {
	db *sqlx.DB

	// Repository instances
	userRepo                    repositories.UserRepository
	adminUserRepo               repositories.AdminUserRepository
	orderRepo                   repositories.OrderRepository
	orderLineRepo               repositories.OrderLineRepository
	organizerRepo               repositories.OrganizerRepository
	eventRepo                   repositories.EventRepository
	eventCreationRepo           repositories.EventCreationOperationRepository
	ticketTierRepo              repositories.TicketTierRepository
	tourRepo                    repositories.TourRepository
	ticketRepo                  repositories.TicketRepository
	paymentRepo                 repositories.PaymentRepository
	inventoryHoldRepo           repositories.InventoryHoldRepository
	otpTokenRepo                repositories.OTPTokenRepository
	scannerUserRepo             repositories.ScannerUserRepository
	scannerOfflineAuthorityRepo repositories.ScannerOfflineAuthorityRepository
	organizerUserRepo           repositories.OrganizerUserRepository
	categoryRepo                repositories.CategoryRepository
	analyticsRepo               repositories.AnalyticsRepository
	settingsRepo                repositories.SystemSettingsRepository
	deliveryJobRepo             repositories.DeliveryJobRepository
}

func NewDatabaseManager(databaseURL string) (*DatabaseManager, error) {
	// Retry connection with exponential backoff — critical for cloud deployments
	// where the DB may not be ready when the service container starts.
	var db *sqlx.DB
	var err error
	maxRetries := 10
	for i := 1; i <= maxRetries; i++ {
		db, err = sqlx.Open("postgres", databaseURL)
		if err != nil {
			return nil, fmt.Errorf("failed to open database: %w", err)
		}
		if pingErr := db.Ping(); pingErr == nil {
			break
		} else {
			_ = db.Close()
			if i == maxRetries {
				return nil, fmt.Errorf("failed to connect to database after %d attempts: %w", maxRetries, pingErr)
			}
			wait := time.Duration(i*i) * time.Second // 1, 4, 9, 16 … seconds
			if wait > 30*time.Second {
				wait = 30 * time.Second
			}
			fmt.Printf("[db] connection attempt %d/%d failed, retrying in %s...\n", i, maxRetries, wait)
			time.Sleep(wait)
		}
	}

	// Configure connection pool for high-concurrency workloads, sized so it stays
	// under Render's starter-tier ~97-connection cap even if the API scales out
	// to 2 instances: 2 * 40 = 80, leaving ~17 conns of headroom for migrations,
	// psql/admin sessions, and the background expiry-sweep job. The previous
	// default of 50 was NOT actually safe at 2 instances (2 * 50 = 100 > 97) —
	// found during the Jul 2026 concurrency/load-readiness audit. Env-overridable
	// so replica count or DB plan can change without a code change; if you bump
	// instance count or DB_MAX_OPEN_CONNS, keep (instances * this value) < the
	// DB plan's connection cap.
	// DB_MAX_OPEN_CONNS: simultaneous DB operations per instance (default 40).
	// DB_MAX_IDLE_CONNS: warm connections kept to avoid reconnect overhead (default 10).
	// ConnMaxLifetime: recycle connections every 5 min to avoid stale TCP issues.
	// ConnMaxIdleTime: close connections idle for 2 min to free DB-side resources.
	db.SetMaxOpenConns(envInt("DB_MAX_OPEN_CONNS", 40))
	db.SetMaxIdleConns(envInt("DB_MAX_IDLE_CONNS", 10))
	db.SetConnMaxLifetime(5 * time.Minute)
	db.SetConnMaxIdleTime(2 * time.Minute)

	return &DatabaseManager{
		db:                          db,
		userRepo:                    postgres.NewUserRepository(db),
		adminUserRepo:               postgres.NewAdminUserRepository(db),
		orderRepo:                   postgres.NewOrderRepository(db),
		orderLineRepo:               postgres.NewOrderLineRepository(db),
		organizerRepo:               postgres.NewOrganizerRepository(db),
		eventRepo:                   postgres.NewEventRepository(db),
		eventCreationRepo:           postgres.NewEventCreationRepository(db),
		ticketTierRepo:              postgres.NewTicketTierRepository(db),
		tourRepo:                    postgres.NewTourRepository(db),
		ticketRepo:                  postgres.NewTicketRepository(db),
		paymentRepo:                 postgres.NewPaymentRepository(db),
		inventoryHoldRepo:           postgres.NewInventoryHoldRepository(db),
		otpTokenRepo:                postgres.NewOTPTokenRepository(db),
		scannerUserRepo:             postgres.NewScannerUserRepository(db),
		scannerOfflineAuthorityRepo: postgres.NewScannerOfflineAuthorityRepository(db),
		organizerUserRepo:           postgres.NewOrganizerUserRepository(db),
		categoryRepo:                postgres.NewCategoryRepository(db),
		analyticsRepo:               postgres.NewAnalyticsRepository(db),
		settingsRepo:                postgres.NewSystemSettingsRepository(db),
		deliveryJobRepo:             postgres.NewDeliveryJobRepository(db),
	}, nil
}

func (dm *DatabaseManager) Close() error {
	return dm.db.Close()
}

func (dm *DatabaseManager) Health(ctx context.Context) error {
	return dm.db.PingContext(ctx)
}

// Repository accessors
func (dm *DatabaseManager) Users() repositories.UserRepository {
	return dm.userRepo
}

func (dm *DatabaseManager) AdminUsers() repositories.AdminUserRepository {
	return dm.adminUserRepo
}

func (dm *DatabaseManager) Orders() repositories.OrderRepository {
	return dm.orderRepo
}

func (dm *DatabaseManager) OrderLines() repositories.OrderLineRepository {
	return dm.orderLineRepo
}

func (dm *DatabaseManager) Organizers() repositories.OrganizerRepository {
	return dm.organizerRepo
}

func (dm *DatabaseManager) Events() repositories.EventRepository {
	return dm.eventRepo
}

// EventCreationOperations owns durable idempotency and worker leases only.
// Canonical EventService UnitOfWork still owns actual Event/Tier/Seat rows.
func (dm *DatabaseManager) EventCreationOperations() repositories.EventCreationOperationRepository {
	return dm.eventCreationRepo
}

func (dm *DatabaseManager) TicketTiers() repositories.TicketTierRepository {
	return dm.ticketTierRepo
}

func (dm *DatabaseManager) Tours() repositories.TourRepository {
	return dm.tourRepo
}

func (dm *DatabaseManager) Tickets() repositories.TicketRepository {
	return dm.ticketRepo
}

func (dm *DatabaseManager) Payments() repositories.PaymentRepository {
	return dm.paymentRepo
}

func (dm *DatabaseManager) InventoryHolds() repositories.InventoryHoldRepository {
	return dm.inventoryHoldRepo
}

func (dm *DatabaseManager) OTPTokens() repositories.OTPTokenRepository {
	return dm.otpTokenRepo
}

func (dm *DatabaseManager) DeliveryJobs() repositories.DeliveryJobRepository {
	return dm.deliveryJobRepo
}

// Transaction support
func (dm *DatabaseManager) BeginTx(ctx context.Context) (*sqlx.Tx, error) {
	return dm.db.BeginTxx(ctx, nil)
}

// Note: Transaction support would require repository interface changes
// For now, repositories work with the main DB connection

func (dm *DatabaseManager) ScannerUsers() repositories.ScannerUserRepository {
	return dm.scannerUserRepo
}

func (dm *DatabaseManager) ScannerOfflineAuthority() repositories.ScannerOfflineAuthorityRepository {
	return dm.scannerOfflineAuthorityRepo
}

func (dm *DatabaseManager) OrganizerUsers() repositories.OrganizerUserRepository {
	return dm.organizerUserRepo
}

func (dm *DatabaseManager) Categories() repositories.CategoryRepository {
	return dm.categoryRepo
}

func (dm *DatabaseManager) Analytics() repositories.AnalyticsRepository {
	return dm.analyticsRepo
}

func (dm *DatabaseManager) SystemSettings() repositories.SystemSettingsRepository {
	return dm.settingsRepo
}

// UnitOfWork returns the unit of work for transaction management
func (dm *DatabaseManager) UnitOfWork() repositories.UnitOfWork {
	return postgres.NewUnitOfWork(dm.db)
}

// GetDB returns the database connection for direct queries
func (dm *DatabaseManager) GetDB() *sqlx.DB {
	return dm.db
}
