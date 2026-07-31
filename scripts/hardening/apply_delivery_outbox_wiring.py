from pathlib import Path


def replace_once(path: str, old: str, new: str) -> None:
    file = Path(path)
    text = file.read_text()
    count = text.count(old)
    if count != 1:
        raise SystemExit(f"{path}: expected one match, found {count}: {old[:160]!r}")
    file.write_text(text.replace(old, new, 1))


def replace_between(path: str, start: str, end: str, replacement: str) -> None:
    file = Path(path)
    text = file.read_text()
    start_index = text.find(start)
    if start_index < 0:
        raise SystemExit(f"{path}: start marker not found: {start!r}")
    end_index = text.find(end, start_index)
    if end_index < 0:
        raise SystemExit(f"{path}: end marker not found: {end!r}")
    file.write_text(text[:start_index] + replacement + text[end_index:])


# Go 1.25.11 is affected by GO-2026-5856; 1.25.12 contains the stdlib fix.
replace_once("backend/go.mod", "go 1.25.11", "go 1.25.12")
replace_once("backend/Dockerfile", "FROM golang:1.25-alpine", "FROM golang:1.25.12-alpine")

# The production guard must describe only storage providers the server can
# actually construct. S3 can be added later as a real adapter, not as a false option.
replace_once(
    "backend/cmd/production_guard.go",
    '''\tcase "s3":
\t\trequire("S3_BUCKET")
\t\trequire("S3_REGION")
\t\trequire("S3_ACCESS_KEY_ID")
\t\trequire("S3_SECRET_ACCESS_KEY")
\tcase "", "local":
\t\terrors = append(errors, "STORAGE_PROVIDER=local is not permitted in production")
\tdefault:
\t\terrors = append(errors, "STORAGE_PROVIDER must be gcs or s3 in production")''',
    '''\tcase "", "local":
\t\terrors = append(errors, "STORAGE_PROVIDER=local is not permitted in production")
\tdefault:
\t\terrors = append(errors, "STORAGE_PROVIDER must be gcs in production until another durable adapter is implemented")''',
)

# Expose the outbox repository on both the shared manager and transaction.
common = "backend/internal/domain/repositories/common.go"
replace_once(
    common,
    '''\t// Seats returns the seat repository within this transaction (assigned seating)
\tSeats() SeatRepository
}''',
    '''\t// Seats returns the seat repository within this transaction (assigned seating)
\tSeats() SeatRepository

\t// DeliveryJobs returns the durable delivery outbox bound to this transaction.
\t// Creating the job in the payment transaction guarantees a committed paid
\t// order cannot lose its ticket-email work during a process crash.
\tDeliveryJobs() DeliveryJobRepository
}''',
)
replace_once(
    common,
    '''\t// OTPTokens returns the OTP token repository
\tOTPTokens() OTPTokenRepository

\t// ScannerUsers returns the scanner user repository''',
    '''\t// OTPTokens returns the OTP token repository
\tOTPTokens() OTPTokenRepository

\t// DeliveryJobs returns the durable delivery outbox repository.
\tDeliveryJobs() DeliveryJobRepository

\t// ScannerUsers returns the scanner user repository''',
)

# Database manager owns the non-transactional repository used by workers.
db_manager = "backend/internal/infrastructure/database/postgres.go"
replace_once(
    db_manager,
    '''\tsettingsRepo      repositories.SystemSettingsRepository
}''',
    '''\tsettingsRepo      repositories.SystemSettingsRepository
\tdeliveryJobRepo   repositories.DeliveryJobRepository
}''',
)
replace_once(
    db_manager,
    '''\t\tsettingsRepo:      postgres.NewSystemSettingsRepository(db),
\t}, nil''',
    '''\t\tsettingsRepo:      postgres.NewSystemSettingsRepository(db),
\t\tdeliveryJobRepo:   postgres.NewDeliveryJobRepository(db),
\t}, nil''',
)
replace_once(
    db_manager,
    '''func (dm *DatabaseManager) OTPTokens() repositories.OTPTokenRepository {
\treturn dm.otpTokenRepo
}

// Transaction support''',
    '''func (dm *DatabaseManager) OTPTokens() repositories.OTPTokenRepository {
\treturn dm.otpTokenRepo
}

func (dm *DatabaseManager) DeliveryJobs() repositories.DeliveryJobRepository {
\treturn dm.deliveryJobRepo
}

// Transaction support''',
)

# Unit-of-work repository ensures outbox creation commits or rolls back with tickets.
uow = "backend/internal/infrastructure/database/postgres/unit_of_work.go"
replace_once(
    uow,
    '''\tseats          repositories.SeatRepository
}''',
    '''\tseats          repositories.SeatRepository
\tdeliveryJobs   repositories.DeliveryJobRepository
}''',
)
replace_once(
    uow,
    '''// postgresUnitOfWork implements the UnitOfWork interface
type postgresUnitOfWork struct {''',
    '''// DeliveryJobs returns the durable outbox repository within this transaction.
func (t *postgresTransaction) DeliveryJobs() repositories.DeliveryJobRepository {
\tif t.deliveryJobs == nil {
\t\tt.deliveryJobs = NewDeliveryJobRepositoryWithTx(t.tx)
\t}
\treturn t.deliveryJobs
}

// postgresUnitOfWork implements the UnitOfWork interface
type postgresUnitOfWork struct {''',
)

# Replace the old in-process email goroutine with a job inserted before commit.
payment = "backend/internal/usecases/payments/payment_service.go"
replace_between(
    payment,
    '''// ticketEmailDispatchSem bounds how many ticket-PDF-email jobs run their DB reads''',
    '''// PaymentService handles payment processing use cases''',
    '''// PaymentService handles payment processing use cases''',
)
replace_once(
    payment,
    '''\tif err := s.confirmInventoryHolds(tx.Context(), tx, order.ID); err != nil {
\t\treturn nil, nil, false, err
\t}

\tif err := tx.Commit(); err != nil {''',
    '''\tif err := s.confirmInventoryHolds(tx.Context(), tx, order.ID); err != nil {
\t\treturn nil, nil, false, err
\t}
\tif ticketsGenerated {
\t\tjob := entities.NewDeliveryJob(entities.DeliveryJobKindTicketEmail, order.ID)
\t\tif err := tx.DeliveryJobs().Create(tx.Context(), job); err != nil {
\t\t\treturn nil, nil, false, fmt.Errorf("failed to enqueue ticket email: %w", err)
\t\t}
\t}

\tif err := tx.Commit(); err != nil {''',
)
replace_between(
    payment,
    '''\t// Email only AFTER the commit lands, so we never send ticket PDFs for tickets''',
    '''func (s *PaymentService) confirmInventoryHolds''',
    '''\treturn payment, order, ticketsGenerated, nil
}

''',
)
replace_once(
    payment,
    '''\ttickets, err := tx.Tickets().GetByOrder(tx.Context(), order.ID)
\tif err != nil {
\t\treturn nil, fmt.Errorf("failed to check existing tickets: %w", err)
\t}
\tif len(tickets) == 0 {
\t\tif err := s.generateTickets(tx.Context(), tx, order); err != nil {
\t\t\treturn nil, fmt.Errorf("failed to generate tickets: %w", err)
\t\t}
\t}
\tif err := s.confirmInventoryHolds(tx.Context(), tx, order.ID); err != nil {
\t\treturn nil, err
\t}

\t// Count generated tickets''',
    '''\ttickets, err := tx.Tickets().GetByOrder(tx.Context(), order.ID)
\tif err != nil {
\t\treturn nil, fmt.Errorf("failed to check existing tickets: %w", err)
\t}
\tticketsGenerated := false
\tif len(tickets) == 0 {
\t\tif err := s.generateTickets(tx.Context(), tx, order); err != nil {
\t\t\treturn nil, fmt.Errorf("failed to generate tickets: %w", err)
\t\t}
\t\tticketsGenerated = true
\t}
\tif err := s.confirmInventoryHolds(tx.Context(), tx, order.ID); err != nil {
\t\treturn nil, err
\t}
\tif ticketsGenerated {
\t\tjob := entities.NewDeliveryJob(entities.DeliveryJobKindTicketEmail, order.ID)
\t\tif err := tx.DeliveryJobs().Create(tx.Context(), job); err != nil {
\t\t\treturn nil, fmt.Errorf("failed to enqueue ticket email: %w", err)
\t\t}
\t}

\t// Count generated tickets''',
)

# Start one recoverable, multi-instance-safe worker after migrations and cancel
# it before closing database connections during graceful shutdown.
main = "backend/cmd/main.go"
replace_once(
    main,
    '''\t"github.com/uduxpass/backend/internal/infrastructure/database"
\t"github.com/uduxpass/backend/internal/interfaces/http/server"
\t"github.com/uduxpass/backend/internal/usecases/orders"''',
    '''\t"github.com/uduxpass/backend/internal/infrastructure/database"
\t"github.com/uduxpass/backend/internal/infrastructure/email"
\t"github.com/uduxpass/backend/internal/interfaces/http/server"
\t"github.com/uduxpass/backend/internal/usecases/delivery"
\t"github.com/uduxpass/backend/internal/usecases/orders"''',
)
replace_once(
    main,
    '''\tsrv := server.NewServer(config, dbManager)

\taddr := fmt.Sprintf''',
    '''\tsrv := server.NewServer(config, dbManager)

\tdeliveryCtx, stopDelivery := context.WithCancel(context.Background())
\tdefer stopDelivery()
\tif !isTrue(os.Getenv("EMAIL_DELIVERY_DISABLED")) {
\t\tdeliveryWorker := delivery.NewWorker(
\t\t\tdbManager.DeliveryJobs(),
\t\t\tdbManager.Orders(),
\t\t\tdbManager.Tickets(),
\t\t\tdbManager.OrderLines(),
\t\t\tdbManager.Events(),
\t\t\temail.NewSMTPEmailService(),
\t\t)
\t\tgo deliveryWorker.Run(deliveryCtx)
\t\tlog.Println("[delivery] durable ticket-email worker started")
\t} else {
\t\tlog.Println("[delivery] email delivery disabled; jobs will remain pending")
\t}

\taddr := fmt.Sprintf''',
)
replace_once(
    main,
    '''\t<-quit
\tlog.Println("Shutting down server — draining in-flight requests...")''',
    '''\t<-quit
\tstopDelivery()
\tlog.Println("Shutting down server — draining in-flight requests...")''',
)
