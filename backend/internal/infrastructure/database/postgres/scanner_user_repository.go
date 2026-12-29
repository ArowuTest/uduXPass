package postgres

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jmoiron/sqlx"
	"github.com/lib/pq"

	"github.com/uduxpass/backend/internal/domain/entities"
	"github.com/uduxpass/backend/internal/domain/repositories"
)

type scannerUserRepository struct {
	db interface {
		ExecContext(ctx context.Context, query string, args ...interface{}) (sql.Result, error)
		GetContext(ctx context.Context, dest interface{}, query string, args ...interface{}) error
		SelectContext(ctx context.Context, dest interface{}, query string, args ...interface{}) error
		NamedExecContext(ctx context.Context, query string, arg interface{}) (sql.Result, error)
		QueryRowContext(ctx context.Context, query string, args ...interface{}) *sql.Row
	}
}

// NewScannerUserRepository creates a new scanner user repository
func NewScannerUserRepository(db *sqlx.DB) repositories.ScannerUserRepository {
	return &scannerUserRepository{db: db}
}

// NewScannerUserRepositoryWithTx creates a new scanner user repository with a transaction
func NewScannerUserRepositoryWithTx(tx *sqlx.Tx) repositories.ScannerUserRepository {
	return &scannerUserRepository{db: tx}
}

// scanScannerUser scans a row into a ScannerUser struct using the actual DB columns
// DB columns: id, username, email, password_hash, name, role, status, last_login,
//
//	login_attempts, locked_until, must_change_password, created_by, created_at, updated_at
func scanScannerUser(row interface{ Scan(...interface{}) error }) (*entities.ScannerUser, error) {
	var scanner entities.ScannerUser
	var name sql.NullString
	var lastLogin sql.NullTime
	var createdBy sql.NullString
	var lockedUntil sql.NullTime
	var permissions []byte

	err := row.Scan(
		&scanner.ID,
		&scanner.Username,
		&scanner.Email,
		&scanner.PasswordHash,
		&name,
		&scanner.Role,
		&permissions,
		&scanner.PermissionsExplicit,
		&scanner.AuthorityRevision,
		&scanner.OfflineAuthorityEpoch,
		&scanner.Status,
		&lastLogin,
		&scanner.LoginAttempts,
		&lockedUntil,
		&scanner.MustChangePassword,
		&createdBy,
		&scanner.CreatedAt,
		&scanner.UpdatedAt,
	)
	if err != nil {
		return nil, err
	}
	scanner.Permissions, err = decodeScannerPermissions(permissions, scanner.PermissionsExplicit)
	if err != nil {
		return nil, err
	}
	scanner.PermissionsExplicit = scanner.PermissionsExplicit || scanner.Permissions != nil

	if name.Valid {
		scanner.Name = name.String
	}
	if lastLogin.Valid {
		scanner.LastLogin = &lastLogin.Time
	}
	if createdBy.Valid {
		if createdByUUID, err := uuid.Parse(createdBy.String); err == nil {
			scanner.CreatedBy = &createdByUUID
		}
	}
	if lockedUntil.Valid {
		scanner.LockedUntil = &lockedUntil.Time
	}

	return &scanner, nil
}

const scannerUserSelectCols = `id, username, email, password_hash, name, role, permissions, permissions_explicit, authority_revision, offline_authority_epoch, status,
	last_login, login_attempts, locked_until, must_change_password, created_by, created_at, updated_at`

func decodeScannerPermissions(raw []byte, explicit bool) ([]string, error) {
	var values []json.RawMessage
	if err := json.Unmarshal(raw, &values); err != nil || values == nil {
		return nil, fmt.Errorf("%w: stored scanner permissions must be a JSON array", repositories.ErrScannerAuthorityDenied)
	}
	permissions := make([]string, len(values))
	for i, value := range values {
		if string(value) == "null" || json.Unmarshal(value, &permissions[i]) != nil {
			return nil, fmt.Errorf("%w: stored scanner permissions must contain strings", repositories.ErrScannerAuthorityDenied)
		}
	}
	if !explicit && len(permissions) == 0 {
		return nil, nil
	}
	return permissions, nil
}

func encodeScannerPermissions(scanner *entities.ScannerUser) ([]byte, bool, error) {
	if scanner == nil {
		return nil, false, entities.ErrInvalidInput
	}
	if _, err := scanner.EffectivePermissions(); err != nil {
		return nil, false, err
	}
	explicit := scanner.PermissionsExplicit || scanner.Permissions != nil
	values := scanner.Permissions
	if values == nil {
		values = []string{}
	}
	raw, err := json.Marshal(values)
	return raw, explicit, err
}

// scannerTransaction reuses an existing transaction and never checks a second
// connection out of the pool. This is required when MaxOpenConns is one.
func (r *scannerUserRepository) scannerTransaction(ctx context.Context, fn func(context.Context, *scannerUserRepository) error) error {
	if _, ok := r.db.(*sqlx.Tx); ok {
		return fn(ctx, r)
	}
	db, ok := r.db.(*sqlx.DB)
	if !ok {
		return fmt.Errorf("scanner mutation requires a transaction-capable database")
	}
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	tx, err := db.BeginTxx(ctx, &sql.TxOptions{Isolation: sql.LevelReadCommitted})
	if err != nil {
		return fmt.Errorf("begin scanner authority transaction: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	if err := fn(ctx, &scannerUserRepository{db: tx}); err != nil {
		return err
	}
	return tx.Commit()
}

func (r *scannerUserRepository) lockScannerAccount(ctx context.Context, scannerID uuid.UUID) (*entities.ScannerUser, error) {
	if _, ok := r.db.(*sqlx.Tx); !ok {
		return nil, fmt.Errorf("scanner authority lock requires an existing transaction")
	}
	if _, err := r.db.ExecContext(ctx, `SELECT set_config('lock_timeout', '2s', true)`); err != nil {
		return nil, fmt.Errorf("bound scanner authority lock wait: %w", err)
	}
	row := r.db.QueryRowContext(ctx, fmt.Sprintf(`SELECT %s FROM scanner_users WHERE id = $1 FOR UPDATE`, scannerUserSelectCols), scannerID)
	account, err := scanScannerUser(row)
	if err != nil {
		return nil, err
	}
	if err = repositories.CheckScannerBearer(ctx, account); err != nil {
		return nil, err
	}
	return account, nil
}

// RevokeScannerSessions uses the same parent lock as admission and session creation.
func (r *scannerUserRepository) RevokeScannerSessions(ctx context.Context, scannerID uuid.UUID) error {
	return r.scannerTransaction(ctx, func(ctx context.Context, tx *scannerUserRepository) error {
		if _, err := tx.lockScannerAccount(ctx, scannerID); err != nil {
			return err
		}
		if _, err := tx.db.ExecContext(ctx, `UPDATE scanner_users SET offline_authority_epoch=offline_authority_epoch+1 WHERE id=$1`, scannerID); err != nil {
			return fmt.Errorf("revoke scanner epoch: %w", err)
		}
		if _, err := tx.db.ExecContext(ctx, `UPDATE scanner_sessions SET end_time=NOW(),is_active=false WHERE scanner_id=$1 AND end_time IS NULL`, scannerID); err != nil {
			return fmt.Errorf("end scanner sessions: %w", err)
		}
		if _, err := tx.db.ExecContext(ctx, `UPDATE refresh_sessions SET revoked_at=COALESCE(revoked_at,NOW()) WHERE principal_type='scanner' AND principal_id=$1 AND revoked_at IS NULL`, scannerID); err != nil {
			return fmt.Errorf("revoke scanner refresh sessions: %w", err)
		}
		return nil
	})
}

// LockAuthority holds the scanner parent row first, then assignment and session
// locks until the caller commits ticket writes. Every repository assignment and
// session writer follows the same parent order, across processes/connections.
func (r *scannerUserRepository) LockAuthority(ctx context.Context, scannerID, eventID, sessionID uuid.UUID, required ...entities.ScannerPermission) (*entities.ScannerUser, error) {
	account, err := r.lockScannerAccount(ctx, scannerID)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, fmt.Errorf("%w: scanner missing", repositories.ErrScannerAuthorityDenied)
		}
		return nil, fmt.Errorf("load scanner authority: %w", err)
	}
	if account.Status != entities.ScannerStatusActive || account.IsLocked() {
		return nil, fmt.Errorf("%w: account inactive or locked", repositories.ErrScannerAuthorityDenied)
	}
	permissions, err := account.EffectivePermissions()
	if err != nil {
		return nil, fmt.Errorf("%w: invalid permission configuration: %v", repositories.ErrScannerAuthorityDenied, err)
	}
	for _, permission := range required {
		allowed := false
		for _, current := range permissions {
			if current == string(permission) {
				allowed = true
				break
			}
		}
		if !allowed {
			return nil, fmt.Errorf("%w: permission %s required", repositories.ErrScannerAuthorityDenied, permission)
		}
	}
	if eventID == uuid.Nil {
		if sessionID != uuid.Nil {
			return nil, fmt.Errorf("%w: session requires event", repositories.ErrScannerAuthorityDenied)
		}
		return account, nil
	}
	var assigned bool
	err = r.db.GetContext(ctx, &assigned, `SELECT true FROM scanner_event_assignments WHERE scanner_id = $1 AND event_id = $2 AND is_active = true FOR SHARE`, scannerID, eventID)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, fmt.Errorf("%w: event assignment revoked", repositories.ErrScannerAuthorityDenied)
	}
	if err != nil {
		return nil, fmt.Errorf("lock scanner assignment: %w", err)
	}
	if sessionID != uuid.Nil {
		var active bool
		err = r.db.GetContext(ctx, &active, `SELECT true FROM scanner_sessions WHERE id = $1 AND scanner_id = $2 AND event_id = $3 AND end_time IS NULL AND is_active = true FOR UPDATE`, sessionID, scannerID, eventID)
		if errors.Is(err, sql.ErrNoRows) {
			return nil, fmt.Errorf("%w: session inactive or event changed", repositories.ErrScannerAuthorityDenied)
		}
		if err != nil {
			return nil, fmt.Errorf("lock scanner session: %w", err)
		}
	}
	return account, nil
}

// Authentication methods
func (r *scannerUserRepository) GetByUsername(ctx context.Context, username string) (*entities.ScannerUser, error) {
	query := fmt.Sprintf(`SELECT %s FROM scanner_users WHERE username = $1`, scannerUserSelectCols)

	row := r.db.QueryRowContext(ctx, query, username)
	scanner, err := scanScannerUser(row)
	if err != nil {
		if err == sql.ErrNoRows {
			return nil, entities.ErrNotFoundError
		}
		return nil, fmt.Errorf("failed to get scanner user by username: %w", err)
	}

	return scanner, nil
}

func (r *scannerUserRepository) GetByID(ctx context.Context, id uuid.UUID) (*entities.ScannerUser, error) {
	query := fmt.Sprintf(`SELECT %s FROM scanner_users WHERE id = $1`, scannerUserSelectCols)

	row := r.db.QueryRowContext(ctx, query, id)
	scanner, err := scanScannerUser(row)
	if err != nil {
		if err == sql.ErrNoRows {
			return nil, entities.ErrNotFoundError
		}
		return nil, fmt.Errorf("failed to get scanner user by ID: %w", err)
	}

	return scanner, nil
}

func (r *scannerUserRepository) GetByEmail(ctx context.Context, email string) (*entities.ScannerUser, error) {
	query := fmt.Sprintf(`SELECT %s FROM scanner_users WHERE email = $1`, scannerUserSelectCols)

	row := r.db.QueryRowContext(ctx, query, email)
	scanner, err := scanScannerUser(row)
	if err != nil {
		if err == sql.ErrNoRows {
			return nil, entities.ErrNotFoundError
		}
		return nil, fmt.Errorf("failed to get scanner user by email: %w", err)
	}

	return scanner, nil
}

// CRUD operations
func (r *scannerUserRepository) Create(ctx context.Context, scanner *entities.ScannerUser) error {
	permissions, explicit, err := encodeScannerPermissions(scanner)
	if err != nil {
		return err
	}
	if scanner.ID == uuid.Nil {
		scanner.ID = uuid.New()
	}

	now := time.Now()
	scanner.CreatedAt = now
	scanner.UpdatedAt = now
	scanner.PermissionsExplicit = explicit
	scanner.AuthorityRevision = 1
	scanner.OfflineAuthorityEpoch = 1

	query := `
		INSERT INTO scanner_users (id, username, email, password_hash, name, role, status,
			login_attempts, must_change_password, created_by, created_at, updated_at,
			permissions, permissions_explicit, authority_revision)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, $15)`

	var createdBy interface{}
	if scanner.CreatedBy != nil {
		createdBy = *scanner.CreatedBy
	}

	_, err = r.db.ExecContext(ctx, query,
		scanner.ID,
		scanner.Username,
		scanner.Email,
		scanner.PasswordHash,
		scanner.Name,
		scanner.Role,
		scanner.Status,
		scanner.LoginAttempts,
		scanner.MustChangePassword,
		createdBy,
		scanner.CreatedAt,
		scanner.UpdatedAt,
		permissions,
		explicit,
		scanner.AuthorityRevision,
	)
	if err != nil {
		if pqErr, ok := err.(*pq.Error); ok {
			switch pqErr.Code {
			case "23505": // unique_violation
				return entities.ErrConflictError
			}
		}
		return fmt.Errorf("failed to create scanner user: %w", err)
	}

	return nil
}

var ErrScannerRoleGrantsConflict = entities.ErrConflictError

// UpdateAdminFields applies only Admin-editable Scanner fields. A role change is
// accepted only when every stored explicit grant remains inside the new role's
// permission ceiling. The check and UPDATE happen in one PostgreSQL statement,
// so a concurrent grant edit cannot race the decision.
// CreateWithAssignments commits the Scanner principal and its initial event
// assignments as one unit. This closes the historical partial-provisioning path
// where account creation succeeded but one or more assignment writes failed.
func (r *scannerUserRepository) CreateWithAssignments(ctx context.Context, scanner *entities.ScannerUser, eventIDs []uuid.UUID, assignedBy uuid.UUID) error {
	if scanner == nil {
		return entities.ErrInvalidInput
	}
	if len(eventIDs) > 0 && assignedBy == uuid.Nil {
		return entities.ErrInvalidInput
	}
	return r.scannerTransaction(ctx, func(ctx context.Context, txRepo *scannerUserRepository) error {
		if err := txRepo.Create(ctx, scanner); err != nil {
			return err
		}
		seen := make(map[uuid.UUID]struct{}, len(eventIDs))
		for _, eventID := range eventIDs {
			if eventID == uuid.Nil {
				return entities.ErrInvalidInput
			}
			if _, duplicate := seen[eventID]; duplicate {
				continue
			}
			seen[eventID] = struct{}{}
			if err := txRepo.AssignToEvent(ctx, scanner.ID, eventID, assignedBy); err != nil {
				return err
			}
		}
		return nil
	})
}

func (r *scannerUserRepository) UpdateAdminFields(ctx context.Context, id uuid.UUID, name, email *string, role *entities.ScannerRole, status *entities.ScannerStatus) (*entities.ScannerUser, error) {
	var proposedRole, allowedJSON interface{}
	if role != nil {
		switch *role {
		case entities.ScannerRoleOperator, entities.ScannerRoleLead, entities.ScannerRoleSupervisor:
		default:
			return nil, entities.ErrInvalidRole
		}
		proposedRole = string(*role)
		grants := entities.GetDefaultScannerPermissions(*role)
		allowed := make([]string, len(grants))
		for i, grant := range grants {
			allowed[i] = string(grant)
		}
		encoded, err := json.Marshal(allowed)
		if err != nil {
			return nil, fmt.Errorf("encode scanner role permission ceiling: %w", err)
		}
		allowedJSON = string(encoded)
	}
	var proposedStatus interface{}
	if status != nil {
		switch *status {
		case entities.ScannerStatusActive, entities.ScannerStatusInactive, entities.ScannerStatusLocked, entities.ScannerStatusSuspended:
		default:
			return nil, entities.ErrInvalidInput
		}
		proposedStatus = string(*status)
	}

	var updatedID uuid.UUID
	err := r.db.QueryRowContext(ctx, `UPDATE scanner_users
		SET name = COALESCE($2, name),
		    email = COALESCE($3, email),
		    role = COALESCE($4::scanner_role, role),
		    status = COALESCE($5::scanner_status, status),
		    updated_at = NOW()
		WHERE id = $1
		  AND ($4::text IS NULL OR
		       CASE WHEN jsonb_typeof(permissions) = 'array' THEN (
		           permissions <@ $6::jsonb
		           AND jsonb_array_length(permissions) = (
		               SELECT count(DISTINCT g.value)
		               FROM jsonb_array_elements_text(permissions) AS g(value)
		           )
		       ) ELSE false END)
		RETURNING id`, id, name, email, proposedRole, proposedStatus, allowedJSON).Scan(&updatedID)
	if errors.Is(err, sql.ErrNoRows) {
		var exists bool
		if checkErr := r.db.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM scanner_users WHERE id = $1)`, id).Scan(&exists); checkErr != nil {
			return nil, fmt.Errorf("check scanner existence after admin edit: %w", checkErr)
		}
		if !exists {
			return nil, entities.ErrNotFoundError
		}
		return nil, ErrScannerRoleGrantsConflict
	}
	if err != nil {
		return nil, fmt.Errorf("atomic scanner admin edit: %w", err)
	}
	return r.GetByID(ctx, updatedID)
}

// UpdateAdminPasswordHash changes only the password hash. It deliberately does
// not round-trip a previously-read ScannerUser, which could overwrite a
// concurrent role/status/permission revocation with stale values.
func (r *scannerUserRepository) UpdateAdminPasswordHash(ctx context.Context, id uuid.UUID, passwordHash string) error {
	result, err := r.db.ExecContext(ctx, `UPDATE scanner_users SET password_hash = $2, updated_at = NOW() WHERE id = $1`, id, passwordHash)
	if err != nil {
		return fmt.Errorf("update scanner credential: %w", err)
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return fmt.Errorf("read scanner credential update result: %w", err)
	}
	if affected == 0 {
		return entities.ErrNotFoundError
	}
	if affected != 1 {
		return fmt.Errorf("scanner credential update affected %d rows", affected)
	}
	return nil
}

func (r *scannerUserRepository) Update(ctx context.Context, scanner *entities.ScannerUser) error {
	permissions, explicit, err := encodeScannerPermissions(scanner)
	if err != nil {
		return err
	}
	if scanner.AuthorityRevision < 1 {
		return entities.ErrConflictError
	}
	scanner.UpdatedAt = time.Now()

	query := `
		UPDATE scanner_users 
		SET username = $2, email = $3, password_hash = $4, name = $5, role = $6, 
			status = $7, updated_at = $8, login_attempts = $9, must_change_password = $10,
			last_login = $11, permissions = $12, permissions_explicit = $13
		WHERE id = $1 AND authority_revision = $14
		RETURNING authority_revision`

	var revision int64
	err = r.db.QueryRowContext(ctx, query,
		scanner.ID,
		scanner.Username,
		scanner.Email,
		scanner.PasswordHash,
		scanner.Name,
		scanner.Role,
		scanner.Status,
		scanner.UpdatedAt,
		scanner.LoginAttempts,
		scanner.MustChangePassword,
		scanner.LastLogin,
		permissions,
		explicit,
		scanner.AuthorityRevision,
	).Scan(&revision)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return entities.ErrConflictError
		}
		return fmt.Errorf("failed to update scanner user: %w", err)
	}
	scanner.AuthorityRevision = revision
	scanner.PermissionsExplicit = explicit

	return nil
}

// UpdateLoginState persists only the brute-force bookkeeping columns.
func (r *scannerUserRepository) UpdateLoginState(ctx context.Context, scannerID uuid.UUID, attempts int, lockedUntil *time.Time) error {
	query := `UPDATE scanner_users SET login_attempts = $2, locked_until = $3, updated_at = now() WHERE id = $1`
	_, err := r.db.ExecContext(ctx, query, scannerID, attempts, lockedUntil)
	if err != nil {
		return fmt.Errorf("failed to update scanner login state: %w", err)
	}
	return nil
}

func (r *scannerUserRepository) Delete(ctx context.Context, id uuid.UUID) error {
	// Soft delete by setting status to 'inactive'
	query := `UPDATE scanner_users SET status = 'inactive', updated_at = NOW() WHERE id = $1`

	result, err := r.db.ExecContext(ctx, query, id)
	if err != nil {
		return fmt.Errorf("failed to delete scanner user: %w", err)
	}

	rowsAffected, err := result.RowsAffected()
	if err != nil {
		return fmt.Errorf("failed to get rows affected: %w", err)
	}

	if rowsAffected == 0 {
		return entities.ErrNotFoundError
	}

	return nil
}

// List and search
func (r *scannerUserRepository) List(ctx context.Context, filter *repositories.ScannerUserFilter) ([]*entities.ScannerUser, *repositories.PaginationResult, error) {
	var conditions []string
	var args []interface{}
	argIndex := 1

	// Keep soft-deleted accounts out of the default list.
	if filter != nil && filter.Status != nil {
		conditions = append(conditions, "status = $1")
		args = append(args, *filter.Status)
	} else {
		conditions = append(conditions, "status != $1")
		args = append(args, entities.ScannerStatusInactive)
	}
	argIndex++

	if filter != nil {
		if filter.Role != nil {
			conditions = append(conditions, fmt.Sprintf("role = $%d", argIndex))
			args = append(args, *filter.Role)
			argIndex++
		}

		if filter.Search != "" {
			conditions = append(conditions, fmt.Sprintf("(username ILIKE $%d OR email ILIKE $%d OR name ILIKE $%d)", argIndex, argIndex, argIndex))
			args = append(args, "%"+filter.Search+"%")
			argIndex++
		}
	}

	whereClause := ""
	if len(conditions) > 0 {
		whereClause = "WHERE " + strings.Join(conditions, " AND ")
	}

	// Count total records
	countQuery := fmt.Sprintf("SELECT COUNT(*) FROM scanner_users %s", whereClause)
	var total int
	err := r.db.GetContext(ctx, &total, countQuery, args...)
	if err != nil {
		return nil, nil, fmt.Errorf("failed to count scanner users: %w", err)
	}

	// Use SelectContext with manual scanning since the struct tags differ from column names
	type scannerRow struct {
		ID                    uuid.UUID              `db:"id"`
		Username              string                 `db:"username"`
		Email                 string                 `db:"email"`
		PasswordHash          string                 `db:"password_hash"`
		Name                  sql.NullString         `db:"name"`
		Role                  entities.ScannerRole   `db:"role"`
		Permissions           []byte                 `db:"permissions"`
		PermissionsExplicit   bool                   `db:"permissions_explicit"`
		AuthorityRevision     int64                  `db:"authority_revision"`
		OfflineAuthorityEpoch int64                  `db:"offline_authority_epoch"`
		Status                entities.ScannerStatus `db:"status"`
		LastLogin             sql.NullTime           `db:"last_login"`
		LoginAttempts         int                    `db:"login_attempts"`
		LockedUntil           sql.NullTime           `db:"locked_until"`
		MustChangePassword    bool                   `db:"must_change_password"`
		CreatedBy             sql.NullString         `db:"created_by"`
		CreatedAt             time.Time              `db:"created_at"`
		UpdatedAt             time.Time              `db:"updated_at"`
	}

	var scannerRows []scannerRow
	selectQuery := fmt.Sprintf(`
		SELECT id, username, email, password_hash, name, role, permissions, permissions_explicit, authority_revision, offline_authority_epoch, status,
			last_login, login_attempts, locked_until, must_change_password, created_by, created_at, updated_at
		FROM scanner_users %s
		ORDER BY created_at DESC, id DESC`, whereClause)

	if filter != nil && filter.Limit > 0 {
		selectQuery += fmt.Sprintf(" LIMIT $%d", argIndex)
		args = append(args, filter.Limit)
		argIndex++

		if filter.GetOffset() > 0 {
			selectQuery += fmt.Sprintf(" OFFSET $%d", argIndex)
			args = append(args, filter.GetOffset())
		}
	}

	err = r.db.SelectContext(ctx, &scannerRows, selectQuery, args...)
	if err != nil {
		return nil, nil, fmt.Errorf("failed to list scanner users: %w", err)
	}

	var scanners []*entities.ScannerUser
	for _, row := range scannerRows {
		su := &entities.ScannerUser{
			ID:                    row.ID,
			Username:              row.Username,
			Email:                 row.Email,
			PasswordHash:          row.PasswordHash,
			Role:                  row.Role,
			PermissionsExplicit:   row.PermissionsExplicit,
			AuthorityRevision:     row.AuthorityRevision,
			OfflineAuthorityEpoch: row.OfflineAuthorityEpoch,
			Status:                row.Status,
			LoginAttempts:         row.LoginAttempts,
			MustChangePassword:    row.MustChangePassword,
			CreatedAt:             row.CreatedAt,
			UpdatedAt:             row.UpdatedAt,
		}
		var err error
		su.Permissions, err = decodeScannerPermissions(row.Permissions, row.PermissionsExplicit)
		if err != nil {
			return nil, nil, fmt.Errorf("decode scanner permissions: %w", err)
		}
		su.PermissionsExplicit = su.PermissionsExplicit || su.Permissions != nil
		if row.Name.Valid {
			su.Name = row.Name.String
		}
		if row.LastLogin.Valid {
			su.LastLogin = &row.LastLogin.Time
		}
		if row.LockedUntil.Valid {
			su.LockedUntil = &row.LockedUntil.Time
		}
		if row.CreatedBy.Valid {
			if id, err := uuid.Parse(row.CreatedBy.String); err == nil {
				su.CreatedBy = &id
			}
		}
		scanners = append(scanners, su)
	}

	if scanners == nil {
		scanners = []*entities.ScannerUser{}
	}

	// Fetch assignments once per page. A failed lookup must never appear as zero grants.
	if len(scanners) > 0 {
		ids := make([]uuid.UUID, 0, len(scanners))
		byID := make(map[uuid.UUID]*entities.ScannerUser, len(scanners))
		for _, sc := range scanners {
			ids = append(ids, sc.ID)
			byID[sc.ID] = sc
		}
		events, err := r.assignedEvents(ctx, ids)
		if err != nil {
			return nil, nil, err
		}
		for _, event := range events {
			sc := byID[event.ScannerID]
			sc.AssignedEvents = append(sc.AssignedEvents, event)
		}
	}
	page, limit := 1, max(1, len(scanners))
	if filter != nil && filter.Limit > 0 {
		page, limit = max(1, filter.Page), filter.Limit
	}
	pagination := repositories.NewPaginationResult(page, limit, total)

	return scanners, pagination, nil
}

func (r *scannerUserRepository) Search(ctx context.Context, query string, filter *repositories.ScannerUserFilter) ([]*entities.ScannerUser, *repositories.PaginationResult, error) {
	if filter == nil {
		filter = &repositories.ScannerUserFilter{}
	}
	filter.Search = query
	return r.List(ctx, filter)
}

// Event assignments
func (r *scannerUserRepository) AssignToEvent(ctx context.Context, scannerID, eventID, assignedBy uuid.UUID) error {
	return r.scannerTransaction(ctx, func(ctx context.Context, txRepo *scannerUserRepository) error {
		if _, err := txRepo.lockScannerAccount(ctx, scannerID); err != nil {
			return fmt.Errorf("lock scanner for assignment: %w", err)
		}
		_, err := txRepo.db.ExecContext(ctx, `INSERT INTO scanner_event_assignments (scanner_id, event_id, assigned_by, assigned_at, is_active)
			VALUES ($1, $2, $3, NOW(), true)
			ON CONFLICT (scanner_id, event_id) DO UPDATE SET assigned_by = EXCLUDED.assigned_by, assigned_at = NOW(), is_active = true`, scannerID, eventID, assignedBy)
		if err != nil {
			return fmt.Errorf("failed to assign scanner to event: %w", err)
		}
		return nil
	})
}

func (r *scannerUserRepository) UnassignFromEvent(ctx context.Context, scannerID, eventID uuid.UUID) error {
	return r.scannerTransaction(ctx, func(ctx context.Context, txRepo *scannerUserRepository) error {
		if _, err := txRepo.lockScannerAccount(ctx, scannerID); err != nil {
			return fmt.Errorf("lock scanner for revocation: %w", err)
		}
		if _, err := txRepo.db.ExecContext(ctx, `UPDATE scanner_event_assignments SET is_active = false WHERE scanner_id = $1 AND event_id = $2`, scannerID, eventID); err != nil {
			return fmt.Errorf("revoke scanner event assignment: %w", err)
		}
		if _, err := txRepo.db.ExecContext(ctx, `UPDATE scanner_sessions SET end_time = NOW(), is_active = false WHERE scanner_id = $1 AND event_id = $2 AND end_time IS NULL`, scannerID, eventID); err != nil {
			return fmt.Errorf("end revoked event scanner sessions: %w", err)
		}
		return nil
	})
}

func (r *scannerUserRepository) GetAssignedEvents(ctx context.Context, scannerID uuid.UUID) ([]*entities.ScannerAssignedEvent, error) {
	return r.assignedEvents(ctx, []uuid.UUID{scannerID})
}

func (r *scannerUserRepository) assignedEvents(ctx context.Context, ids []uuid.UUID) ([]*entities.ScannerAssignedEvent, error) {
	query := `
		SELECT 
			sea.scanner_id,
			sea.event_id,
			sea.assigned_by,
			sea.assigned_at,
			e.name as event_name,
			e.event_date,
			e.venue_name,
			e.venue_city,
			e.status as event_status
		FROM scanner_event_assignments sea
		JOIN events e ON sea.event_id = e.id
		WHERE sea.scanner_id = ANY($1) AND sea.is_active = true
		ORDER BY e.event_date ASC`

	var assignments []*entities.ScannerAssignedEvent
	err := r.db.SelectContext(ctx, &assignments, query, pq.Array(ids))
	if err != nil {
		return nil, fmt.Errorf("failed to get assigned events: %w", err)
	}

	return assignments, nil
}

func (r *scannerUserRepository) GetEventScanners(ctx context.Context, eventID uuid.UUID) ([]*entities.ScannerUser, error) {
	query := `
		SELECT 
			su.id, su.username, su.email, su.password_hash, su.name, 
			su.role, su.permissions, su.permissions_explicit, su.authority_revision, su.offline_authority_epoch, su.status, su.last_login, su.login_attempts, su.locked_until,
			su.must_change_password, su.created_by, su.created_at, su.updated_at
		FROM scanner_users su
		JOIN scanner_event_assignments sea ON su.id = sea.scanner_id
		WHERE sea.event_id = $1 AND sea.is_active = true AND su.status != 'inactive'
		ORDER BY su.username ASC`

	type scannerRow struct {
		ID                    uuid.UUID              `db:"id"`
		Username              string                 `db:"username"`
		Email                 string                 `db:"email"`
		PasswordHash          string                 `db:"password_hash"`
		Name                  sql.NullString         `db:"name"`
		Role                  entities.ScannerRole   `db:"role"`
		Permissions           []byte                 `db:"permissions"`
		PermissionsExplicit   bool                   `db:"permissions_explicit"`
		AuthorityRevision     int64                  `db:"authority_revision"`
		OfflineAuthorityEpoch int64                  `db:"offline_authority_epoch"`
		Status                entities.ScannerStatus `db:"status"`
		LastLogin             sql.NullTime           `db:"last_login"`
		LoginAttempts         int                    `db:"login_attempts"`
		LockedUntil           sql.NullTime           `db:"locked_until"`
		MustChangePassword    bool                   `db:"must_change_password"`
		CreatedBy             sql.NullString         `db:"created_by"`
		CreatedAt             time.Time              `db:"created_at"`
		UpdatedAt             time.Time              `db:"updated_at"`
	}

	var scannerRows []scannerRow
	err := r.db.SelectContext(ctx, &scannerRows, query, eventID)
	if err != nil {
		return nil, fmt.Errorf("failed to get event scanners: %w", err)
	}

	var scanners []*entities.ScannerUser
	for _, row := range scannerRows {
		su := &entities.ScannerUser{
			ID:                    row.ID,
			Username:              row.Username,
			Email:                 row.Email,
			PasswordHash:          row.PasswordHash,
			Role:                  row.Role,
			PermissionsExplicit:   row.PermissionsExplicit,
			AuthorityRevision:     row.AuthorityRevision,
			OfflineAuthorityEpoch: row.OfflineAuthorityEpoch,
			Status:                row.Status,
			LoginAttempts:         row.LoginAttempts,
			MustChangePassword:    row.MustChangePassword,
			CreatedAt:             row.CreatedAt,
			UpdatedAt:             row.UpdatedAt,
		}
		var err error
		su.Permissions, err = decodeScannerPermissions(row.Permissions, row.PermissionsExplicit)
		if err != nil {
			return nil, fmt.Errorf("decode scanner permissions: %w", err)
		}
		su.PermissionsExplicit = su.PermissionsExplicit || su.Permissions != nil
		if row.Name.Valid {
			su.Name = row.Name.String
		}
		if row.LastLogin.Valid {
			su.LastLogin = &row.LastLogin.Time
		}
		if row.LockedUntil.Valid {
			su.LockedUntil = &row.LockedUntil.Time
		}
		if row.CreatedBy.Valid {
			if id, err := uuid.Parse(row.CreatedBy.String); err == nil {
				su.CreatedBy = &id
			}
		}
		scanners = append(scanners, su)
	}

	return scanners, nil
}

// Session management
func (r *scannerUserRepository) CreateSession(ctx context.Context, session *entities.ScannerSession) error {
	return r.scannerTransaction(ctx, func(ctx context.Context, txRepo *scannerUserRepository) error {
		if _, err := txRepo.LockAuthority(ctx, session.ScannerID, session.EventID, uuid.Nil); err != nil {
			return err
		}
		// Legacy databases may contain more than one active session. Ending only
		// the newest lets an older session reappear when its successor ends.
		// The scanner parent lock makes this full retirement and insert atomic.
		if _, err := txRepo.db.ExecContext(ctx, `UPDATE scanner_sessions
			SET end_time = COALESCE(end_time, NOW()), is_active = false
			WHERE scanner_id = $1 AND (end_time IS NULL OR is_active = true)`, session.ScannerID); err != nil {
			return fmt.Errorf("retire previous scanner sessions: %w", err)
		}
		if session.ID == uuid.Nil {
			session.ID = uuid.New()
		}

		now := time.Now()
		session.StartTime = now

		query := `
			INSERT INTO scanner_sessions (id, scanner_id, event_id, start_time, scans_count, valid_scans, invalid_scans, total_revenue, is_active, offline_authority_expires_at, location, notes)
			VALUES (:id, :scanner_id, :event_id, :start_time, :scans_count, :valid_scans, :invalid_scans, :total_revenue, :is_active, :offline_authority_expires_at, :location, :notes)`

		_, err := txRepo.db.NamedExecContext(ctx, query, session)
		if err != nil {
			return fmt.Errorf("failed to create scanner session: %w", err)
		}

		return nil
	})
}

func (r *scannerUserRepository) GetActiveSession(ctx context.Context, scannerID uuid.UUID) (*entities.ScannerSession, error) {
	query := `
		SELECT ss.id, ss.scanner_id, ss.event_id, COALESCE(e.name, '') as event_name,
			   ss.start_time, ss.end_time, ss.scans_count, ss.offline_authority_expires_at,
			   ss.valid_scans, ss.invalid_scans, ss.total_revenue, ss.is_active, ss.location, ss.notes
		FROM scanner_sessions ss
		LEFT JOIN events e ON ss.event_id = e.id
		WHERE ss.scanner_id = $1 AND ss.end_time IS NULL AND ss.is_active = true
		ORDER BY ss.start_time DESC
		LIMIT 1`

	var session entities.ScannerSession
	err := r.db.GetContext(ctx, &session, query, scannerID)
	if err != nil {
		if err == sql.ErrNoRows {
			return nil, entities.ErrNotFoundError
		}
		return nil, fmt.Errorf("failed to get active session: %w", err)
	}

	return &session, nil
}

func (r *scannerUserRepository) EndSession(ctx context.Context, sessionID uuid.UUID) error {
	return r.scannerTransaction(ctx, func(ctx context.Context, txRepo *scannerUserRepository) error {
		var scannerID uuid.UUID
		if err := txRepo.db.GetContext(ctx, &scannerID, `SELECT scanner_id FROM scanner_sessions WHERE id = $1`, sessionID); err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				return entities.ErrNotFoundError
			}
			return fmt.Errorf("load scanner session owner: %w", err)
		}
		if _, err := txRepo.lockScannerAccount(ctx, scannerID); err != nil {
			return fmt.Errorf("lock scanner to end session: %w", err)
		}
		query := `
		UPDATE scanner_sessions 
		SET end_time = NOW(), is_active = false 
		WHERE id = $1 AND end_time IS NULL`

		result, err := txRepo.db.ExecContext(ctx, query, sessionID)
		if err != nil {
			return fmt.Errorf("failed to end session: %w", err)
		}

		rowsAffected, err := result.RowsAffected()
		if err != nil {
			return fmt.Errorf("failed to get rows affected: %w", err)
		}

		if rowsAffected == 0 {
			return entities.ErrNotFoundError
		}

		return nil
	})
}

func (r *scannerUserRepository) UpdateSessionStats(ctx context.Context, sessionID uuid.UUID, scansCount, validScans, invalidScans int, totalRevenue float64) error {
	// Use atomic increments to prevent race conditions and stat overwrites.
	// Multiple concurrent scans must not clobber each other's counts.
	query := `
		UPDATE scanner_sessions 
		SET scans_count    = scans_count    + $2,
		    valid_scans    = valid_scans    + $3,
		    invalid_scans  = invalid_scans  + $4,
		    total_revenue  = total_revenue  + $5
		WHERE id = $1`

	result, err := r.db.ExecContext(ctx, query, sessionID, scansCount, validScans, invalidScans, totalRevenue)
	if err != nil {
		return fmt.Errorf("failed to update session stats: %w", err)
	}

	rows, err := result.RowsAffected()
	if err != nil {
		return fmt.Errorf("check scanner session statistics update: %w", err)
	}
	if rows != 1 {
		return entities.ErrNotFoundError
	}

	return nil
}

// Audit and logging
func (r *scannerUserRepository) LogActivity(ctx context.Context, log *entities.ScannerAuditLog) error {
	if log.ID == uuid.Nil {
		log.ID = uuid.New()
	}

	log.CreatedAt = time.Now()

	query := `
		INSERT INTO scanner_audit_logs (id, scanner_id, session_id, action, resource_type, 
										resource_id, details, ip_address, user_agent, created_at)
		VALUES (:id, :scanner_id, :session_id, :action, :resource_type, :resource_id, 
				:details, :ip_address, :user_agent, :created_at)`

	_, err := r.db.NamedExecContext(ctx, query, log)
	if err != nil {
		return fmt.Errorf("failed to log scanner activity: %w", err)
	}

	return nil
}

func (r *scannerUserRepository) RecordLogin(ctx context.Context, loginHistory *entities.ScannerLoginHistory) error {
	if loginHistory.ID == uuid.Nil {
		loginHistory.ID = uuid.New()
	}

	loginHistory.LoginAt = time.Now()

	query := `
		INSERT INTO scanner_login_history (id, scanner_id, login_at, ip_address, user_agent, success)
		VALUES (:id, :scanner_id, :login_at, :ip_address, :user_agent, :success)`

	_, err := r.db.NamedExecContext(ctx, query, loginHistory)
	if err != nil {
		return fmt.Errorf("failed to record login history: %w", err)
	}

	return nil
}

func (r *scannerUserRepository) GetLoginHistory(ctx context.Context, scannerID uuid.UUID, limit int) ([]*entities.ScannerLoginHistory, error) {
	query := `
		SELECT id, scanner_id, login_at, ip_address, user_agent, success
		FROM scanner_login_history 
		WHERE scanner_id = $1
		ORDER BY login_at DESC
		LIMIT $2`

	var history []*entities.ScannerLoginHistory
	err := r.db.SelectContext(ctx, &history, query, scannerID, limit)
	if err != nil {
		return nil, fmt.Errorf("failed to get login history: %w", err)
	}

	return history, nil
}

func (r *scannerUserRepository) UpdateLoginAttempts(ctx context.Context, id uuid.UUID, attempts int, lockedUntil *time.Time) error {
	query := `UPDATE scanner_users SET login_attempts = $2, locked_until = $3, updated_at = NOW() WHERE id = $1`
	_, err := r.db.ExecContext(ctx, query, id, attempts, lockedUntil)
	if err != nil {
		return fmt.Errorf("failed to update login attempts: %w", err)
	}
	return nil
}

func (r *scannerUserRepository) UpdateLastLogin(ctx context.Context, id uuid.UUID) error {
	query := `UPDATE scanner_users SET last_login = NOW(), login_attempts = 0, updated_at = NOW() WHERE id = $1`
	_, err := r.db.ExecContext(ctx, query, id)
	if err != nil {
		return fmt.Errorf("failed to update last login: %w", err)
	}
	return nil
}

func (r *scannerUserRepository) GetAuditLog(ctx context.Context, scannerID uuid.UUID, filter *repositories.ScannerAuditFilter) ([]*entities.ScannerAuditLog, *repositories.PaginationResult, error) {
	var conditions []string
	var args []interface{}
	argIndex := 1

	conditions = append(conditions, fmt.Sprintf("scanner_id = $%d", argIndex))
	args = append(args, scannerID)
	argIndex++

	if filter != nil {
		if filter.SessionID != nil {
			conditions = append(conditions, fmt.Sprintf("session_id = $%d", argIndex))
			args = append(args, *filter.SessionID)
			argIndex++
		}

		if filter.Action != "" {
			conditions = append(conditions, fmt.Sprintf("action = $%d", argIndex))
			args = append(args, filter.Action)
			argIndex++
		}

		if filter.ResourceType != "" {
			conditions = append(conditions, fmt.Sprintf("resource_type = $%d", argIndex))
			args = append(args, filter.ResourceType)
			argIndex++
		}
	}

	whereClause := "WHERE " + strings.Join(conditions, " AND ")
	countQuery := fmt.Sprintf("SELECT COUNT(*) FROM scanner_audit_logs %s", whereClause)
	var total int
	err := r.db.GetContext(ctx, &total, countQuery, args...)
	if err != nil {
		return nil, nil, fmt.Errorf("failed to count audit logs: %w", err)
	}

	query := fmt.Sprintf(`
		SELECT id, scanner_id, session_id, action, resource_type, resource_id, 
			   details, ip_address, user_agent, created_at
		FROM scanner_audit_logs %s
		ORDER BY created_at DESC`, whereClause)

	if filter != nil && filter.Limit > 0 {
		query += fmt.Sprintf(" LIMIT $%d", argIndex)
		args = append(args, filter.Limit)
		argIndex++

		if filter.GetOffset() > 0 {
			query += fmt.Sprintf(" OFFSET $%d", argIndex)
			args = append(args, filter.GetOffset())
		}
	}

	var logs []*entities.ScannerAuditLog
	err = r.db.SelectContext(ctx, &logs, query, args...)
	if err != nil {
		return nil, nil, fmt.Errorf("failed to get audit logs: %w", err)
	}

	pagination := repositories.NewPaginationResult(filter.Page, filter.Limit, total)

	return logs, pagination, nil
}

// Ticket validation
func (r *scannerUserRepository) ValidateTicket(ctx context.Context, validation *entities.TicketValidation) error {
	if validation.ID == uuid.Nil {
		validation.ID = uuid.New()
	}

	// Preserve a caller-provided timestamp (offline scans carry the time they actually
	// happened on the device); only default to now() when unset.
	if validation.ValidationTimestamp.IsZero() {
		validation.ValidationTimestamp = time.Now()
	}

	// The service recognizes legitimate replay before ticket mutation. A concurrent
	// client-id collision must fail the transaction, so a different ticket cannot be
	// redeemed without its own authoritative audit row.
	query := `
		INSERT INTO ticket_validations (id, ticket_id, scanner_id, session_id, validation_result,
										validation_timestamp, notes, is_offline, client_validation_id)
		VALUES (:id, :ticket_id, :scanner_id, :session_id, :validation_result,
				:validation_timestamp, :notes, :is_offline, :client_validation_id)
		ON CONFLICT (client_validation_id) WHERE client_validation_id IS NOT NULL DO NOTHING`

	result, err := r.db.NamedExecContext(ctx, query, validation)
	if err != nil {
		return fmt.Errorf("failed to validate ticket: %w", err)
	}
	rows, err := result.RowsAffected()
	if err != nil {
		return fmt.Errorf("check inserted ticket validation: %w", err)
	}
	if rows != 1 {
		return entities.ErrConflictError
	}

	return nil
}

func (r *scannerUserRepository) GetValidationHistory(ctx context.Context, scannerID uuid.UUID, filter *repositories.TicketValidationFilter) ([]*entities.TicketValidation, *repositories.PaginationResult, error) {
	var conditions []string
	var args []interface{}
	argIndex := 1

	conditions = append(conditions, fmt.Sprintf("scanner_id = $%d", argIndex))
	args = append(args, scannerID)
	argIndex++

	if filter != nil {
		if filter.SessionID != nil {
			conditions = append(conditions, fmt.Sprintf("session_id = $%d", argIndex))
			args = append(args, *filter.SessionID)
			argIndex++
		}

		if filter.ValidationResult != "" {
			conditions = append(conditions, fmt.Sprintf("validation_result = $%d", argIndex))
			args = append(args, filter.ValidationResult)
			argIndex++
		}
	}

	whereClause := "WHERE " + strings.Join(conditions, " AND ")
	cursorMode := filter != nil && filter.Keyset
	if filter != nil && filter.Cursor != nil {
		conditions = append(conditions, fmt.Sprintf("(validation_timestamp, id) < ($%d, $%d)", argIndex, argIndex+1))
		args = append(args, filter.Cursor.Time, filter.Cursor.ID)
		argIndex += 2
		whereClause = "WHERE " + strings.Join(conditions, " AND ")
	}

	countQuery := fmt.Sprintf("SELECT COUNT(*) FROM ticket_validations %s", whereClause)
	var total int
	if !cursorMode {
		err := r.db.GetContext(ctx, &total, countQuery, args...)
		if err != nil {
			return nil, nil, fmt.Errorf("failed to count validations: %w", err)
		}
	}

	query := fmt.Sprintf(`
		SELECT id, ticket_id, scanner_id, session_id, validation_result,
			   validation_timestamp, notes, is_offline, client_validation_id
		FROM ticket_validations %s
		ORDER BY validation_timestamp DESC, id DESC`, whereClause)

	if filter != nil && filter.Limit > 0 {
		query += fmt.Sprintf(" LIMIT $%d", argIndex)
		queryLimit := filter.Limit
		if cursorMode {
			queryLimit++
		}
		args = append(args, queryLimit)
		argIndex++

		if filter.GetOffset() > 0 {
			query += fmt.Sprintf(" OFFSET $%d", argIndex)
			args = append(args, filter.GetOffset())
		}
	}

	var validations []*entities.TicketValidation
	err := r.db.SelectContext(ctx, &validations, query, args...)
	if err != nil {
		return nil, nil, fmt.Errorf("failed to get validation history: %w", err)
	}
	hasMore := cursorMode && len(validations) > filter.Limit
	if hasMore {
		validations = validations[:filter.Limit]
	}

	pagination := repositories.NewPaginationResult(filter.Page, filter.Limit, total)
	pagination.HasMore = hasMore

	return validations, pagination, nil
}

// GetValidationByClientID returns the validation recorded for a device-generated
// client_validation_id, or (nil, nil) when none exists. Enables idempotent
// offline batch sync: a replayed item is recognised and its stored outcome
// returned instead of being re-applied.
func (r *scannerUserRepository) GetValidationByClientID(ctx context.Context, clientValidationID string) (*entities.TicketValidation, error) {
	if strings.TrimSpace(clientValidationID) == "" {
		return nil, nil
	}
	var v entities.TicketValidation
	err := r.db.GetContext(ctx, &v, `
		SELECT id, ticket_id, scanner_id, session_id, validation_result,
			   validation_timestamp, notes, is_offline, client_validation_id
		FROM ticket_validations
		WHERE client_validation_id = $1
		LIMIT 1`, clientValidationID)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, nil
		}
		return nil, fmt.Errorf("failed to look up validation by client id: %w", err)
	}
	return &v, nil
}

// Statistics
func (r *scannerUserRepository) GetScannerStats(ctx context.Context, scannerID uuid.UUID, eventID *uuid.UUID) (*repositories.ScannerStats, error) {
	var conditions []string
	var args []interface{}
	argIndex := 1

	conditions = append(conditions, fmt.Sprintf("scanner_id = $%d", argIndex))
	args = append(args, scannerID)
	argIndex++

	if eventID != nil {
		conditions = append(conditions, fmt.Sprintf("event_id = $%d", argIndex))
		args = append(args, *eventID)
	}

	whereClause := "WHERE " + strings.Join(conditions, " AND ")

	query := fmt.Sprintf(`
		SELECT 
			scanner_id,
			COUNT(*) as total_sessions,
			COALESCE(SUM(scans_count), 0) as total_scans,
			COALESCE(SUM(valid_scans), 0) as valid_scans,
			COALESCE(SUM(invalid_scans), 0) as invalid_scans,
			COALESCE(SUM(total_revenue), 0) as total_revenue,
			CASE 
				WHEN SUM(scans_count) > 0 THEN (SUM(valid_scans)::float / SUM(scans_count)::float) * 100
				ELSE 0 
			END as success_rate,
			MAX(start_time) as last_active_at
		FROM scanner_sessions %s
		GROUP BY scanner_id`, whereClause)

	var stats repositories.ScannerStats
	err := r.db.GetContext(ctx, &stats, query, args...)
	if err != nil {
		if err == sql.ErrNoRows {
			return &repositories.ScannerStats{
				ScannerID: scannerID,
			}, nil
		}
		return nil, fmt.Errorf("failed to get scanner stats: %w", err)
	}

	eventCountQuery := `SELECT COUNT(*) FROM scanner_event_assignments WHERE scanner_id = $1`
	err = r.db.GetContext(ctx, &stats.EventsAssigned, eventCountQuery, scannerID)
	if err != nil {
		return nil, fmt.Errorf("failed to get events assigned count: %w", err)
	}

	return &stats, nil
}

func (r *scannerUserRepository) GetEventScanStats(ctx context.Context, eventID uuid.UUID) (*repositories.EventScanStats, error) {
	query := `
		SELECT 
			$1::uuid as event_id,
			COUNT(DISTINCT scanner_id) as total_scanners,
			COUNT(DISTINCT CASE WHEN end_time IS NULL THEN scanner_id END) as active_scanners,
			COALESCE(SUM(scans_count), 0) as total_scans,
			COALESCE(SUM(valid_scans), 0) as valid_scans,
			COALESCE(SUM(invalid_scans), 0) as invalid_scans,
			COALESCE(SUM(total_revenue), 0) as total_revenue,
			CASE 
				WHEN SUM(scans_count) > 0 THEN (SUM(valid_scans)::float / SUM(scans_count)::float) * 100
				ELSE 0 
			END as success_rate
		FROM scanner_sessions 
		WHERE event_id = $1`

	var stats repositories.EventScanStats
	err := r.db.GetContext(ctx, &stats, query, eventID)
	if err != nil {
		if err == sql.ErrNoRows {
			return &repositories.EventScanStats{
				EventID: eventID,
			}, nil
		}
		return nil, fmt.Errorf("failed to get event scan stats: %w", err)
	}

	// Get scanner breakdown - use su.name instead of first_name/last_name
	breakdownQuery := `
		SELECT 
			ss.scanner_id,
			su.name as scanner_name,
			COALESCE(SUM(ss.scans_count), 0) as total_scans,
			COALESCE(SUM(ss.valid_scans), 0) as valid_scans,
			COALESCE(SUM(ss.invalid_scans), 0) as invalid_scans,
			COALESCE(SUM(ss.total_revenue), 0) as revenue,
			CASE 
				WHEN SUM(ss.scans_count) > 0 THEN (SUM(ss.valid_scans)::float / SUM(ss.scans_count)::float) * 100
				ELSE 0 
			END as success_rate,
			MAX(ss.start_time) as last_scan_at
		FROM scanner_sessions ss
		JOIN scanner_users su ON ss.scanner_id = su.id
		WHERE ss.event_id = $1
		GROUP BY ss.scanner_id, su.name
		ORDER BY total_scans DESC`

	var breakdown []repositories.ScannerEventStats
	err = r.db.SelectContext(ctx, &breakdown, breakdownQuery, eventID)
	if err != nil {
		return nil, fmt.Errorf("failed to get scanner breakdown: %w", err)
	}

	stats.ScannerBreakdown = breakdown

	return &stats, nil
}
