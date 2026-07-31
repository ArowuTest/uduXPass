package main

import (
	"context"
	"database/sql"
	"errors"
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
	"github.com/lib/pq"
	appconfig "github.com/uduxpass/backend/internal/config"
	"github.com/uduxpass/backend/internal/infrastructure/database"
	"github.com/uduxpass/backend/internal/infrastructure/email"
	"github.com/uduxpass/backend/internal/interfaces/http/server"
	"github.com/uduxpass/backend/internal/usecases/delivery"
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

	environment := getEnv("ENV", "development")
	jwtSecret := os.Getenv("JWT_SECRET")
	if jwtSecret == "" {
		jwtSecret = "uduxpass-development-only-secret"
	}

	config := &server.Config{
		Host:               getEnv("HOST", "0.0.0.0"),
		Port:               getEnv("PORT", "8080"),
		Environment:        environment,
		JWTSecret:          jwtSecret,
		CORSAllowedOrigins: getEnv("CORS_ALLOWED_ORIGINS", ""),
	}

	// ── Connect to database (with retry backoff) ───────────────────────────
	dbManager, err := initializeDatabase()
	if err != nil {
		log.Fatalf("Failed to initialize database: %v", err)
	}
	defer func() { _ = dbManager.Close() }()

	// ── Run migrations + schema repair BEFORE serving traffic ────────────
	// Fix #12: migrations run synchronously so the schema is fully up-to-date
	// before the first request is accepted. A 30-second timeout prevents
	// indefinite hangs on a cold database; Render health checks start after
	// the process is up, so a brief startup delay is acceptable.
	dsn := buildDSN()
	migrCtx, migrCancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer migrCancel()
	if migrErr := runMigrationsCtx(migrCtx, dsn); migrErr != nil {
		if environment == "production" {
			log.Fatalf("FATAL: migrations failed in production: %v", migrErr)
		}
		log.Printf("WARNING: migrations failed: %v", migrErr)
	}
	// One-shot maintenance: wipe demo/test data for go-live, then exit.
	if isTrue(os.Getenv("WIPE_DEMO_DATA")) {
		if err := wipeDemoData(dsn); err != nil {
			log.Fatalf("FATAL: demo data wipe failed: %v", err)
		}
		log.Println("[wipe] done — exiting (unset WIPE_DEMO_DATA to start normally)")
		return
	}

	// Schema safety-net — gated by ENABLE_SCHEMA_REPAIR (default true). The migration
	// baseline + reconciled ledger are the real source of truth; flip this to false
	// once the baseline is trusted to take repairSchema fully out of the boot path.
	if envBoolDefault("ENABLE_SCHEMA_REPAIR", environment == "development" || environment == "test") {
		if repErr := ensureSchema(dsn); repErr != nil {
			log.Printf("WARNING: schema check failed: %v", repErr)
		}
	} else {
		log.Println("[ensure-schema] disabled (ENABLE_SCHEMA_REPAIR=false)")
	}

	// Seed reference data + bootstrap accounts — gated by SEED_DEMO_DATA (default
	// true for testing). Set to false and run once with WIPE_DEMO_DATA=true to go live.
	if envBoolDefault("SEED_DEMO_DATA", environment == "development" || environment == "test") {
		if seedErr := seedBaseData(dsn); seedErr != nil {
			log.Printf("WARNING: base data seeding failed: %v", seedErr)
		}
	} else {
		log.Println("[seed] disabled (SEED_DEMO_DATA=false)")
	}

	srv := server.NewServer(config, dbManager)

	deliveryCtx, stopDelivery := context.WithCancel(context.Background())
	defer stopDelivery()
	if !isTrue(os.Getenv("EMAIL_DELIVERY_DISABLED")) {
		deliveryWorker := delivery.NewWorker(
			dbManager.DeliveryJobs(),
			dbManager.Orders(),
			dbManager.Tickets(),
			dbManager.OrderLines(),
			dbManager.Events(),
			email.NewSMTPEmailService(),
		)
		go deliveryWorker.Run(deliveryCtx)
		log.Println("[delivery] durable ticket-email worker started")
	} else {
		log.Println("[delivery] email delivery disabled; jobs will remain pending")
	}

	addr := fmt.Sprintf("%s:%s", config.Host, config.Port)
	log.Printf("Starting uduXPass API server on %s", addr)

	quit := make(chan os.Signal, 1)
	signal.Notify(quit, syscall.SIGINT, syscall.SIGTERM)

	go func() {
		if err := srv.Start(); err != nil {
			log.Printf("Server stopped: %v", err)
		}
	}()

	// ── Background jobs (start after schema is ready) ──────────────────────
	go func() {
		if shouldSeedE2EData() {
			if seedErr := seedE2EData(dsn); seedErr != nil {
				log.Printf("WARNING: E2E seed failed: %v", seedErr)
			}
		}
		// ── Start background order-expiry job ────────────────────────────
		orderSvc := orders.NewOrderService(
			dbManager.Orders(),
			dbManager.OrderLines(),
			dbManager.InventoryHolds(),
			dbManager.Events(),
			dbManager.TicketTiers(),
			dbManager.Users(),
			dbManager.UnitOfWork(),
			appconfig.New(dbManager.SystemSettings(), 30*time.Second),
		)
		go runOrderExpiryJob(orderSvc)
		log.Println("[startup] background initialization complete")
	}()

	<-quit
	stopDelivery()
	log.Println("Shutting down server — draining in-flight requests...")

	// GCP autoscaling terminates instances constantly on scale-down, each via
	// SIGTERM. Without a drain, an in-flight request (a payment webhook being
	// processed, a checkout mid-transaction) is killed the instant the signal
	// arrives. srv.Shutdown stops accepting new connections and waits for active
	// handlers to finish, up to the deadline. 25s stays under Cloud Run's default
	// 30s (and a typical GKE terminationGracePeriodSeconds) so the platform
	// doesn't SIGKILL us mid-drain.
	shutdownCtx, cancel := context.WithTimeout(context.Background(), 25*time.Second)
	defer cancel()
	if err := srv.Shutdown(shutdownCtx); err != nil {
		log.Printf("graceful shutdown incomplete (forcing exit): %v", err)
	} else {
		log.Println("server drained cleanly")
	}
}

// ── Auto-migration ─────────────────────────────────────────────────────────

// ensureSchema is a defensive safety-net that guarantees every column the API's
// SQL references exists, applying idempotent ALTER ... IF NOT EXISTS statements.
// It is SEPARATE from data seeding (see seedBaseData) and gated by
// ENABLE_SCHEMA_REPAIR. With the migration baseline + reconciled ledger this is no
// longer load-bearing; it can be disabled once the baseline is trusted.
// Each statement runs individually so one failure never blocks the rest.
func ensureSchema(dsn string) error {
	db, err := sql.Open("postgres", dsn)
	if err != nil {
		return fmt.Errorf("open: %w", err)
	}
	defer func() { _ = db.Close() }()

	stmts := []string{
		// categories table (needed for category_id FK on events)
		`CREATE TABLE IF NOT EXISTS categories (
			id UUID PRIMARY KEY DEFAULT uuid_generate_v4(),
			name VARCHAR(100) NOT NULL UNIQUE,
			slug VARCHAR(100) NOT NULL UNIQUE,
			description TEXT,
			icon VARCHAR(50),
			color VARCHAR(20),
			is_active BOOLEAN DEFAULT true,
			display_order INTEGER DEFAULT 0,
			created_at TIMESTAMP WITH TIME ZONE DEFAULT NOW(),
			updated_at TIMESTAMP WITH TIME ZONE DEFAULT NOW()
		)`,
		// events: category_id
		`ALTER TABLE events ADD COLUMN IF NOT EXISTS category_id UUID REFERENCES categories(id) ON DELETE SET NULL`,
		// events: thumbnail_url (migration 021)
		`ALTER TABLE events ADD COLUMN IF NOT EXISTS thumbnail_url VARCHAR(500)`,
		// events: promo_video_url (migration 021)
		`ALTER TABLE events ADD COLUMN IF NOT EXISTS promo_video_url VARCHAR(500)`,
		// events: gallery_images (migration 021)
		`ALTER TABLE events ADD COLUMN IF NOT EXISTS gallery_images JSONB DEFAULT '[]'::jsonb`,
		// events: payment toggles (migration 012)
		`ALTER TABLE events ADD COLUMN IF NOT EXISTS enable_momo BOOLEAN NOT NULL DEFAULT true`,
		`ALTER TABLE events ADD COLUMN IF NOT EXISTS enable_paystack BOOLEAN NOT NULL DEFAULT true`,
		// events: fix NULL values for payment toggles on rows inserted before migration 012
		`UPDATE events SET enable_momo = true WHERE enable_momo IS NULL`,
		`UPDATE events SET enable_paystack = true WHERE enable_paystack IS NULL`,
		// events: ensure column is NOT NULL (ALTER cannot add NOT NULL if column exists as nullable;
		// use a separate ALTER COLUMN to enforce the constraint going forward)
		`ALTER TABLE events ALTER COLUMN enable_momo SET NOT NULL`,
		`ALTER TABLE events ALTER COLUMN enable_momo SET DEFAULT true`,
		`ALTER TABLE events ALTER COLUMN enable_paystack SET NOT NULL`,
		`ALTER TABLE events ALTER COLUMN enable_paystack SET DEFAULT true`,
		// ticket_tiers: sold (migration 016)
		`ALTER TABLE ticket_tiers ADD COLUMN IF NOT EXISTS sold INTEGER NOT NULL DEFAULT 0`,
		// ticket_tiers: held_count (migration 023)
		`ALTER TABLE ticket_tiers ADD COLUMN IF NOT EXISTS held_count INTEGER NOT NULL DEFAULT 0`,
		// ticket_tiers: is_on_sale (migration 023)
		`ALTER TABLE ticket_tiers ADD COLUMN IF NOT EXISTS is_on_sale BOOLEAN NOT NULL DEFAULT true`,
		// ticket_tiers: image_url (migration 021)
		`ALTER TABLE ticket_tiers ADD COLUMN IF NOT EXISTS image_url VARCHAR(500)`,
		// ticket_tiers: meta_info — entity uses db:"meta_info" but initial schema used "settings"
		`ALTER TABLE ticket_tiers ADD COLUMN IF NOT EXISTS meta_info JSONB NOT NULL DEFAULT '{}'`,
		// orders: customer_* columns (used by order_repository.go but missing from initial schema)
		`ALTER TABLE orders ADD COLUMN IF NOT EXISTS customer_email VARCHAR(255)`,
		`ALTER TABLE orders ADD COLUMN IF NOT EXISTS customer_phone VARCHAR(20)`,
		`ALTER TABLE orders ADD COLUMN IF NOT EXISTS customer_first_name VARCHAR(100)`,
		`ALTER TABLE orders ADD COLUMN IF NOT EXISTS customer_last_name VARCHAR(100)`,
		// orders: payment tracking columns
		`ALTER TABLE orders ADD COLUMN IF NOT EXISTS booking_fee DECIMAL(10,2) NOT NULL DEFAULT 0`, // Fix #4
		`ALTER TABLE orders ADD COLUMN IF NOT EXISTS payment_id VARCHAR(255)`,
		`ALTER TABLE orders ADD COLUMN IF NOT EXISTS payment_reference VARCHAR(255)`,
		`ALTER TABLE orders ADD COLUMN IF NOT EXISTS paid_at TIMESTAMP WITH TIME ZONE`,
		`ALTER TABLE orders ADD COLUMN IF NOT EXISTS notes TEXT`,
		`ALTER TABLE orders ADD COLUMN IF NOT EXISTS confirmed_at TIMESTAMP WITH TIME ZONE`,
		`ALTER TABLE orders ADD COLUMN IF NOT EXISTS cancelled_at TIMESTAMP WITH TIME ZONE`,
		`ALTER TABLE orders ADD COLUMN IF NOT EXISTS locale VARCHAR(10) NOT NULL DEFAULT 'en-NG'`,
		`ALTER TABLE orders ADD COLUMN IF NOT EXISTS comment TEXT`,
		`ALTER TABLE orders ADD COLUMN IF NOT EXISTS meta_info JSONB NOT NULL DEFAULT '{}'`,
		`ALTER TABLE orders ADD COLUMN IF NOT EXISTS is_active BOOLEAN NOT NULL DEFAULT true`,
		// order_lines: extra financial columns
		`ALTER TABLE order_lines ADD COLUMN IF NOT EXISTS subtotal DECIMAL(10,2) NOT NULL DEFAULT 0`,
		`ALTER TABLE order_lines ADD COLUMN IF NOT EXISTS fees DECIMAL(10,2) NOT NULL DEFAULT 0`,
		`ALTER TABLE order_lines ADD COLUMN IF NOT EXISTS taxes DECIMAL(10,2) NOT NULL DEFAULT 0`,
		`ALTER TABLE order_lines ADD COLUMN IF NOT EXISTS discount_amount DECIMAL(10,2) NOT NULL DEFAULT 0`,
		`ALTER TABLE order_lines ADD COLUMN IF NOT EXISTS updated_at TIMESTAMP WITH TIME ZONE NOT NULL DEFAULT NOW()`,
		// inventory_holds: repository creates order-scoped holds and tracks lifecycle status
		`ALTER TABLE inventory_holds ADD COLUMN IF NOT EXISTS order_id UUID REFERENCES orders(id) ON DELETE CASCADE`,
		`ALTER TABLE inventory_holds ALTER COLUMN session_id DROP NOT NULL`,
		`ALTER TABLE inventory_holds ADD COLUMN IF NOT EXISTS status VARCHAR(20) NOT NULL DEFAULT 'active'`,
		// tickets: order_id shortcut column (used by CreateBatch; tickets.order_line_id is canonical FK)
		`ALTER TABLE tickets ADD COLUMN IF NOT EXISTS order_id UUID REFERENCES orders(id) ON DELETE CASCADE`,
		// tickets: qr_code_data holds a signed JWT — can exceed VARCHAR(500); widen to TEXT
		`ALTER TABLE tickets ALTER COLUMN qr_code_data TYPE TEXT`,
		// tickets: qr_code_image_url holds a base64 QR image — widen to TEXT
		//   First drop any btree index that would explode on large TEXT values
		`DROP INDEX IF EXISTS idx_tickets_qr_image_url`,
		`ALTER TABLE tickets ALTER COLUMN qr_code_image_url TYPE TEXT`,
		// otp_tokens: align with the OTPToken entity (migration 001 created an older
		// shape missing code/status/attempt_count/etc.). See migration 038.
		`ALTER TABLE otp_tokens ADD COLUMN IF NOT EXISTS code          VARCHAR(10)`,
		`ALTER TABLE otp_tokens ADD COLUMN IF NOT EXISTS email         VARCHAR(255)`,
		`ALTER TABLE otp_tokens ADD COLUMN IF NOT EXISTS status        VARCHAR(20) NOT NULL DEFAULT 'pending'`,
		`ALTER TABLE otp_tokens ADD COLUMN IF NOT EXISTS attempt_count INTEGER NOT NULL DEFAULT 0`,
		`ALTER TABLE otp_tokens ADD COLUMN IF NOT EXISTS max_attempts  INTEGER NOT NULL DEFAULT 5`,
		`ALTER TABLE otp_tokens ADD COLUMN IF NOT EXISTS updated_at    TIMESTAMP WITH TIME ZONE NOT NULL DEFAULT NOW()`,
		`ALTER TABLE otp_tokens ADD COLUMN IF NOT EXISTS ip_address    VARCHAR(64)`,
		`ALTER TABLE otp_tokens ADD COLUMN IF NOT EXISTS user_agent    TEXT`,
		// token is a legacy NOT NULL column not managed by the active OTP flow
		// (which keys on `code`). Make it nullable + default so inserts succeed.
		`ALTER TABLE otp_tokens ALTER COLUMN token DROP NOT NULL`,
		`ALTER TABLE otp_tokens ALTER COLUMN token SET DEFAULT ''`,

		// system_settings table (required by SystemSettingsRepository)
		`CREATE TABLE IF NOT EXISTS system_settings (
			key         VARCHAR(255) PRIMARY KEY,
			value       TEXT         NOT NULL DEFAULT '',
			description TEXT,
			updated_at  TIMESTAMP WITH TIME ZONE DEFAULT NOW()
		)`,
	}

	for _, stmt := range stmts {
		if _, err := db.Exec(stmt); err != nil {
			log.Printf("[ensure-schema] WARN %s: %v", stmt[:min(40, len(stmt))], err)
		}
	}
	log.Println("[ensure-schema] schema check complete")
	return nil
}

// seedBaseData inserts reference data (categories, default system settings) and
// the bootstrap admin/scanner accounts. SEPARATE from schema management and gated
// by SEED_DEMO_DATA so it can be turned off — and the data wiped — before go-live.
// All inserts are idempotent (ON CONFLICT DO NOTHING): nothing is ever overwritten.
func seedBaseData(dsn string) error {
	db, err := sql.Open("postgres", dsn)
	if err != nil {
		return fmt.Errorf("open: %w", err)
	}
	defer func() { _ = db.Close() }()

	stmts := []string{
		// default categories
		`INSERT INTO categories (name, slug, icon, color, display_order) VALUES
			('Music','music','🎵','#FF6B6B',1),
			('Sports','sports','⚽','#4ECDC4',2),
			('Comedy','comedy','😂','#FFE66D',3),
			('Festivals','festivals','🎉','#FFD3B6',4),
			('Nightlife','nightlife','🌃','#FF8B94',5),
			('Other','other','📅','#B8B8D1',6)
		ON CONFLICT (slug) DO NOTHING`,

		// default platform settings (admin can edit these later via the settings UI)
		`INSERT INTO system_settings (key, value, description) VALUES
			('maintenance_mode',       'false',                'Set to true to enable maintenance mode'),
			('max_tickets_per_order',  '10',                   'Maximum tickets a single user can buy per order'),
			('booking_fee_percentage', '2.5',                  'Platform booking fee as a percentage of order total'),
			('support_email',          'support@uduxpass.com', 'Customer support email address'),
			('currency',               'NGN',                  'Default currency for all transactions'),
			('paystack_enabled',       'true',                 'Enable Paystack payment gateway'),
			('momo_enabled',           'true',                 'Enable MoMo payment gateway')
		ON CONFLICT (key) DO NOTHING`,

		// ── Bootstrap admin: tunde@uduxpass.com / Admin@123 (seed once; DO NOTHING) ──
		// must_change_password=true forces a password change before production use.
		// Hash: bcrypt cost 10 of "Admin@123" (CHANGE IMMEDIATELY AFTER FIRST LOGIN)
		`INSERT INTO admin_users (id, email, password_hash, first_name, last_name, role,
			is_active, must_change_password, login_attempts, created_at, updated_at)
		VALUES ('55555555-5555-5555-5555-555555555555',
			'tunde@uduxpass.com',
			'$2a$10$tmacJjLIQB4d/nInSMPtZulK0y4ivOU2LBu0TEiv/1LdQ8oRkL.xy',
			'Tunde','Adeyemi','super_admin',true,true,0,NOW(),NOW())
		ON CONFLICT (email) DO NOTHING`,

		// ── Bootstrap scanner: bisi / Scanner@123 (seed once; DO NOTHING) ──────────
		`INSERT INTO scanner_users (id, username, password_hash, name, email, role,
			status, must_change_password, login_attempts, created_at, updated_at)
		VALUES ('66666666-6666-6666-6666-666666666666','bisi',
			'$2a$10$w67rO8jTyEfIKSk8yyM20ONHr0.xtV93PpvmP3uu1J54k293./J3C',
			'Bisi Okafor','bisi@uduxpass.com','scanner_operator','active',true,0,NOW(),NOW())
		ON CONFLICT (username) DO NOTHING`,
	}

	for _, stmt := range stmts {
		if _, err := db.Exec(stmt); err != nil {
			log.Printf("[seed] WARN %s: %v", stmt[:min(40, len(stmt))], err)
		}
	}
	log.Println("[seed] base data seeding complete")
	return nil
}

// wipeDemoData removes seeded/test data so the platform can go live clean. It
// deletes the bootstrap accounts and the demo organizer/events (and their
// dependent rows) but LEAVES system_settings and categories intact (those are
// real config/reference data). Triggered by running with WIPE_DEMO_DATA=true.
func wipeDemoData(dsn string) error {
	db, err := sql.Open("postgres", dsn)
	if err != nil {
		return fmt.Errorf("open: %w", err)
	}
	defer func() { _ = db.Close() }()

	stmts := []string{
		// Bootstrap accounts (well-known seed UUIDs).
		`DELETE FROM admin_users   WHERE id = '55555555-5555-5555-5555-555555555555'`,
		`DELETE FROM scanner_users WHERE id = '66666666-6666-6666-6666-666666666666'`,
		// E2E/demo organizer and everything under it (FKs cascade where defined).
		`DELETE FROM organizers WHERE id = '11111111-1111-1111-1111-111111111111'`,
	}
	for _, stmt := range stmts {
		if _, err := db.Exec(stmt); err != nil {
			log.Printf("[wipe] WARN %s: %v", stmt[:min(60, len(stmt))], err)
		}
	}
	log.Println("[wipe] demo data wipe complete")
	return nil
}

func min(a, b int) int {
	if a < b {
		return a
	}
	return b
}

// isAlreadyAppliedDDLError reports whether a migration error is a benign
// "object already exists" condition (duplicate column/table/object/etc.). These
// occur because repairSchema() and historically-unrecorded migration runs add
// the same objects, leaving schema_migrations out of sync with the live schema.
// Such errors mean the migration's intent is already satisfied, so it is safe to
// mark it applied and continue instead of failing the deploy.
func isAlreadyAppliedDDLError(err error) bool {
	var pqErr *pq.Error
	if !errors.As(err, &pqErr) {
		return false
	}
	switch pqErr.Code {
	case "42701", // duplicate_column
		"42P07", // duplicate_table
		"42710", // duplicate_object (incl. constraints, enum values, indexes)
		"42723", // duplicate_function
		"42P06", // duplicate_schema
		"42P04": // duplicate_database
		return true
	default:
		return false
	}
}

// runMigrationsCtx applies pending SQL migrations synchronously with a context deadline.
// Fix #12: called before srv.Start() so the schema is ready before the first request.
func runMigrationsCtx(ctx context.Context, dsn string) error {
	db, err := sql.Open("postgres", dsn)
	if err != nil {
		return fmt.Errorf("open: %w", err)
	}
	defer func() { _ = db.Close() }()

	// Under GCP autoscaling, a scale-up boots several instances at once and each
	// runs this migrator. A Postgres session-level advisory lock serializes them:
	// the first instance to arrive migrates, the rest block here until it's done,
	// then sail through with "all migrations already applied". Without this, two
	// instances could execute the same ALTER concurrently and one crash-loops on a
	// duplicate-object error (or worse, deadlock). The lock key is an arbitrary
	// constant unique to this migration routine. Held on a dedicated connection so
	// the pool can't hand the locking session to someone else; released explicitly
	// (and on db.Close as a backstop).
	const migrationLockKey = 774615123400
	lockConn, err := db.Conn(ctx)
	if err != nil {
		return fmt.Errorf("acquire migration lock connection: %w", err)
	}
	defer func() { _ = lockConn.Close() }()
	if _, err := lockConn.ExecContext(ctx, "SELECT pg_advisory_lock($1)", migrationLockKey); err != nil {
		return fmt.Errorf("acquire migration advisory lock: %w", err)
	}
	defer func() {
		if _, unlockErr := lockConn.ExecContext(context.Background(), "SELECT pg_advisory_unlock($1)", migrationLockKey); unlockErr != nil {
			log.Printf("[migrate] WARN failed to release advisory lock: %v", unlockErr)
		}
	}()

	// Ensure migrations table exists
	if _, err := db.ExecContext(ctx, `CREATE TABLE IF NOT EXISTS schema_migrations (
		version    VARCHAR(255) PRIMARY KEY,
		applied_at TIMESTAMP WITH TIME ZONE DEFAULT NOW()
	)`); err != nil {
		return fmt.Errorf("create migrations table: %w", err)
	}

	// Read applied versions
	rows, err := db.QueryContext(ctx, "SELECT version FROM schema_migrations")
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
	baselinePath := ""
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".sql") {
			continue
		}
		parts := strings.SplitN(e.Name(), "_", 2)
		if len(parts) < 2 {
			continue
		}
		version := parts[0]
		if version == "000" {
			baselinePath = filepath.Join(migrDir, e.Name())
		}
		if !applied[version] {
			if isProductionLike() && isSeedMigration(e.Name()) {
				log.Printf("[migrate] skipping seed/demo migration in production: %s", e.Name())
				continue
			}
			pending = append(pending, mig{version, filepath.Join(migrDir, e.Name())})
		}
	}
	sort.Slice(pending, func(i, j int) bool { return pending[i].version < pending[j].version })

	// ── Baseline squash ──────────────────────────────────────────────────────
	// On a FRESH database (nothing applied) with a 000_baseline present, apply the
	// baseline — the full schema in one shot — and record it as applied. We do NOT
	// blanket-mark every other migration version as applied here: any migration file
	// added after the baseline snapshot was taken (e.g. a later feature migration)
	// would never have its SQL executed otherwise, silently leaving its columns
	// missing on every fresh database (CI, local resets) while existing/incremental
	// databases apply it correctly. Instead we fall through into the normal pending-
	// migration loop below: migrations the baseline already subsumes hit a duplicate-
	// object error there (tolerated, marked applied without re-running), while
	// genuinely new migrations execute for real.
	isFresh := len(applied) == 0
	if isFresh && baselinePath != "" {
		sqlBytes, err := os.ReadFile(baselinePath)
		if err != nil {
			return fmt.Errorf("read baseline %s: %w", baselinePath, err)
		}
		if _, err := db.ExecContext(ctx, string(sqlBytes)); err != nil && !isAlreadyAppliedDDLError(err) {
			return fmt.Errorf("apply 000_baseline: %w", err)
		}
		if _, recErr := db.ExecContext(ctx, "INSERT INTO schema_migrations (version) VALUES ($1) ON CONFLICT DO NOTHING", "000"); recErr != nil {
			log.Printf("[migrate] WARN record 000: %v", recErr)
		}
		log.Println("[migrate] ✓ 000_baseline applied")
	}
	// Never replay the baseline file itself through the per-migration loop below
	// (already applied above, or it's an existing DB that predates this code path).
	filtered := pending[:0]
	for _, m := range pending {
		if m.version == "000" {
			continue
		}
		filtered = append(filtered, m)
	}
	pending = filtered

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
		// Check context before each migration
		if err := ctx.Err(); err != nil {
			return fmt.Errorf("migration aborted (context deadline): %w", err)
		}
		if _, err := db.ExecContext(ctx, string(sqlBytes)); err != nil {
			// Schema-drift tolerance: repairSchema() and earlier (unrecorded) runs may
			// have already created objects this migration adds. A "duplicate/already
			// exists" error therefore means the desired state is present — record the
			// migration as applied and continue rather than crash-looping in prod.
			if isAlreadyAppliedDDLError(err) {
				log.Printf("[migrate] ~ %s already satisfied (idempotent), marking applied: %v", filepath.Base(m.path), err)
				if _, rollbackErr := db.Exec("ROLLBACK"); rollbackErr != nil {
					log.Printf("[migrate] WARN rollback after %s: %v", filepath.Base(m.path), rollbackErr)
				}
				if _, recErr := db.ExecContext(ctx, "INSERT INTO schema_migrations (version) VALUES ($1) ON CONFLICT DO NOTHING", m.version); recErr != nil {
					log.Printf("[migrate] WARN record %s: %v", m.version, recErr)
				}
				continue
			}
			if isProductionLike() {
				return fmt.Errorf("apply %s: %w", m.path, err)
			}
			// Log and continue — some migrations may contain IF NOT EXISTS or idempotent DDL
			log.Printf("[migrate] WARN %s: %v", m.path, err)
			if _, rollbackErr := db.Exec("ROLLBACK"); rollbackErr != nil {
				log.Printf("[migrate] WARN rollback after %s: %v", filepath.Base(m.path), rollbackErr)
			}
		} else {
			if _, err := db.ExecContext(ctx, "INSERT INTO schema_migrations (version) VALUES ($1) ON CONFLICT DO NOTHING", m.version); err != nil {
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
		runExpirySweepOnce(svc)
	}
}

// runExpirySweepOnce runs one sweep inside its own recover scope so a panic
// (bad row, nil deref) logs and the ticker keeps firing, rather than killing
// the goroutine and silently freezing expiry — which would strand held
// inventory on abandoned orders forever while the HTTP server stays up.
func runExpirySweepOnce(svc *orders.OrderService) {
	defer func() {
		if r := recover(); r != nil {
			log.Printf("[expiry-job] recovered from panic: %v", r)
		}
	}()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	if err := svc.ProcessExpiredOrders(ctx); err != nil {
		log.Printf("[expiry-job] error processing expired orders: %v", err)
	}
}

// ── Helpers ────────────────────────────────────────────────────────────────

func getEnv(key, defaultValue string) string {
	if value := os.Getenv(key); value != "" {
		return value
	}
	return defaultValue
}

func shouldSeedE2EData() bool {
	return isTrue(os.Getenv("UDUXPASS_E2E_SEED"))
}

// isTrue parses common truthy strings.
func isTrue(v string) bool {
	switch strings.ToLower(strings.TrimSpace(v)) {
	case "true", "1", "yes", "on":
		return true
	default:
		return false
	}
}

// envBoolDefault reads a boolean env var, returning def when unset.
func envBoolDefault(key string, def bool) bool {
	v := strings.TrimSpace(os.Getenv(key))
	if v == "" {
		return def
	}
	return isTrue(v)
}

func seedE2EData(dsn string) error {
	db, err := sql.Open("postgres", dsn)
	if err != nil {
		return fmt.Errorf("open: %w", err)
	}
	defer func() { _ = db.Close() }()

	stmts := []string{
		`INSERT INTO organizers (
			id, name, slug, email, phone, description, logo_url, is_active, created_at, updated_at
		) VALUES (
			'11111111-1111-1111-1111-111111111111',
			'E2E Test Organizer',
			'e2e-test-organizer',
			'organizer@e2etest.com',
			'+2348030000000',
			'Test organizer for browser E2E verification',
			'https://images.unsplash.com/photo-1540039155733-5bb30b4f5a1d?w=200',
			true,
			NOW(),
			NOW()
		)
		ON CONFLICT (id) DO UPDATE SET
			slug = EXCLUDED.slug,
			name = EXCLUDED.name,
			email = EXCLUDED.email,
			updated_at = NOW()`,
		`INSERT INTO events (
			id, organizer_id, tour_id, name, slug, description,
			event_date, doors_open,
			venue_name, venue_address, venue_city, venue_state, venue_country, venue_capacity,
			event_image_url, thumbnail_url, promo_video_url, gallery_images,
			status, sale_start, sale_end,
			enable_momo, enable_paystack,
			settings, is_active, created_at, updated_at
		) VALUES (
			'22222222-2222-2222-2222-222222222222',
			'11111111-1111-1111-1111-111111111111',
			NULL,
			'Davido Timeless Lagos - E2E Test',
			'davido-timeless-lagos-e2e-test',
			'E2E test event for the buyer checkout browser gate.',
			'2026-12-31 20:00:00+01',
			'2026-12-31 18:00:00+01',
			'Eko Atlantic Energy City',
			'Plot 1, Eko Atlantic City',
			'Lagos',
			'Lagos',
			'Nigeria',
			50000,
			'https://images.unsplash.com/photo-1470229722913-7c0e2dbbafd3?w=800',
			'https://images.unsplash.com/photo-1470229722913-7c0e2dbbafd3?w=400',
			NULL,
			'[]'::jsonb,
			'published',
			'2026-01-01 00:00:00+01',
			'2026-12-31 18:00:00+01',
			true,
			true,
			'{}'::jsonb,
			true,
			NOW(),
			NOW()
		)
		ON CONFLICT (organizer_id, slug) DO UPDATE SET
			name = EXCLUDED.name,
			status = EXCLUDED.status,
			sale_start = EXCLUDED.sale_start,
			sale_end = EXCLUDED.sale_end,
			enable_momo = EXCLUDED.enable_momo,
			enable_paystack = EXCLUDED.enable_paystack,
			updated_at = NOW()`,
		`INSERT INTO ticket_tiers (
			id, event_id, name, description, price, quota,
			sale_start, sale_end, min_per_order, max_per_order,
			is_active, is_on_sale, created_at, updated_at
		) VALUES
			(
				'33333333-3333-3333-3333-333333333333',
				'22222222-2222-2222-2222-222222222222',
				'Regular',
				'General admission',
				30000.00,
				1000,
				'2026-01-01 00:00:00+01',
				'2026-12-31 18:00:00+01',
				1,
				10,
				true,
				true,
				NOW(),
				NOW()
			),
			(
				'44444444-4444-4444-4444-444444444444',
				'22222222-2222-2222-2222-222222222222',
				'VIP Gold',
				'Premium VIP experience',
				150000.00,
				100,
				'2026-01-01 00:00:00+01',
				'2026-12-31 18:00:00+01',
				1,
				10,
				true,
				true,
				NOW(),
				NOW()
			)
		ON CONFLICT (id) DO UPDATE SET
			name = EXCLUDED.name,
			price = EXCLUDED.price,
			quota = EXCLUDED.quota,
			is_active = true,
			is_on_sale = true,
			updated_at = NOW()`,
	}

	for _, stmt := range stmts {
		if _, err := db.Exec(stmt); err != nil {
			return err
		}
	}
	log.Println("[seed] E2E data ready")
	return nil
}

func isProductionLike() bool {
	env := strings.ToLower(strings.TrimSpace(getEnv("ENV", "development")))
	return env == "production" || env == "staging"
}

func isSeedMigration(name string) bool {
	lower := strings.ToLower(name)
	return strings.Contains(lower, "seed") ||
		strings.Contains(lower, "e2e") ||
		strings.Contains(lower, "fix_admin_password")
}
