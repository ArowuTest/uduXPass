package sessions

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
)

const (
	PrincipalUser      = "user"
	PrincipalAdmin     = "admin"
	PrincipalOrganizer = "organizer"
	PrincipalScanner   = "scanner"
)

var (
	ErrInvalidRefreshSession = errors.New("invalid refresh session")
	ErrRefreshTokenReuse     = errors.New("refresh token reuse detected")
)

// Store persists only SHA-256 token fingerprints. Raw refresh tokens never enter
// the database, logs, or audit payloads.
type Store struct {
	db  *sql.DB
	ttl time.Duration
}

func NewStore(db *sql.DB, ttl time.Duration) *Store {
	store := &Store{db: db, ttl: ttl}
	if db == nil {
		return store
	}

	// Refresh sessions are part of the login transaction boundary: every
	// successful login must persist the newly issued refresh-token fingerprint.
	// A missing relation therefore turns valid credentials into HTTP 500s. Verify
	// the physical schema after migrations and fail startup instead of advertising
	// a healthy API whose authentication endpoints cannot create sessions.
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	var relation sql.NullString
	if err := db.QueryRowContext(ctx, `SELECT to_regclass('public.refresh_sessions')`).Scan(&relation); err != nil {
		panic(fmt.Sprintf("verify refresh session schema: %v", err))
	}
	if !relation.Valid || relation.String == "" {
		panic("refresh session schema is unavailable: relation public.refresh_sessions does not exist")
	}
	if err := verifyRefreshSessionInsert(ctx, db); err != nil {
		panic(fmt.Sprintf("refresh session schema is not writable by the runtime role: %v", err))
	}
	return store
}

// verifyRefreshSessionInsert exercises the exact login persistence boundary in a
// transaction that is always rolled back. Merely checking to_regclass is not
// sufficient: a legacy table can exist with missing columns, incompatible types,
// row-security rules or inadequate runtime privileges and still make every valid
// login fail with HTTP 500.
func verifyRefreshSessionInsert(ctx context.Context, db *sql.DB) error {
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin canary transaction: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	rawToken := "startup-canary-" + uuid.NewString()
	_, err = tx.ExecContext(ctx, `
        INSERT INTO refresh_sessions
            (id, family_id, principal_type, principal_id, token_hash, expires_at, ip_address, user_agent)
        VALUES ($1,$2,$3,$4,$5,$6,NULLIF($7,'')::inet,NULLIF($8,''))`,
		uuid.New(), uuid.New(), PrincipalUser, uuid.New(), TokenHash(rawToken), time.Now().UTC().Add(time.Minute), "127.0.0.1", "uduxpass-startup-canary",
	)
	if err != nil {
		return fmt.Errorf("insert canary refresh session: %w", err)
	}
	if err := tx.Rollback(); err != nil {
		return fmt.Errorf("rollback canary refresh session: %w", err)
	}
	return nil
}

func validPrincipalType(value string) bool {
	switch value {
	case PrincipalUser, PrincipalAdmin, PrincipalOrganizer, PrincipalScanner:
		return true
	default:
		return false
	}
}

func TokenHash(raw string) string {
	sum := sha256.Sum256([]byte(raw))
	return hex.EncodeToString(sum[:])
}

// Scanner issuance and rotation serialize with logout on the scanner parent row.
func lockScannerEpoch(ctx context.Context, tx *sql.Tx, id uuid.UUID, epoch []int64) error {
	if len(epoch) != 1 || epoch[0] < 1 {
		return ErrInvalidRefreshSession
	}
	var current int64
	err := tx.QueryRowContext(ctx, `SELECT offline_authority_epoch FROM scanner_users WHERE id=$1 FOR UPDATE`, id).Scan(&current)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrInvalidRefreshSession
	}
	if err != nil {
		return fmt.Errorf("lock scanner refresh authority: %w", err)
	}
	if current != epoch[0] {
		return ErrInvalidRefreshSession
	}
	return nil
}

func (s *Store) Issue(ctx context.Context, principalType string, principalID uuid.UUID, rawToken, ipAddress, userAgent string, scannerEpoch ...int64) error {
	if s == nil || s.db == nil || !validPrincipalType(principalType) || rawToken == "" || principalID == uuid.Nil {
		return ErrInvalidRefreshSession
	}
	var exec interface {
		ExecContext(context.Context, string, ...any) (sql.Result, error)
	} = s.db
	var tx *sql.Tx
	if principalType == PrincipalScanner {
		var err error
		tx, err = s.db.BeginTx(ctx, nil)
		if err != nil {
			return err
		}
		defer func() { _ = tx.Rollback() }()
		if err = lockScannerEpoch(ctx, tx, principalID, scannerEpoch); err != nil {
			return err
		}
		exec = tx
	}
	_, err := exec.ExecContext(ctx, `
        INSERT INTO refresh_sessions
            (id, family_id, principal_type, principal_id, token_hash, expires_at, ip_address, user_agent)
        VALUES ($1,$2,$3,$4,$5,$6,NULLIF($7,'')::inet,NULLIF($8,''))`,
		uuid.New(), uuid.New(), principalType, principalID, TokenHash(rawToken), time.Now().UTC().Add(s.ttl), ipAddress, userAgent,
	)
	if err != nil {
		return fmt.Errorf("issue refresh session: %w", err)
	}
	if tx != nil {
		return tx.Commit()
	}
	return nil
}

func (s *Store) Rotate(ctx context.Context, principalType string, principalID uuid.UUID, oldRawToken, newRawToken, ipAddress, userAgent string, scannerEpoch ...int64) error {
	if s == nil || s.db == nil || !validPrincipalType(principalType) || oldRawToken == "" || newRawToken == "" || principalID == uuid.Nil {
		return ErrInvalidRefreshSession
	}
	tx, err := s.db.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelSerializable})
	if err != nil {
		return fmt.Errorf("begin refresh rotation: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	if principalType == PrincipalScanner {
		if err = lockScannerEpoch(ctx, tx, principalID, scannerEpoch); err != nil {
			return err
		}
	}
	var familyID uuid.UUID
	var storedType string
	var storedID uuid.UUID
	var expiresAt time.Time
	var usedAt, revokedAt sql.NullTime
	err = tx.QueryRowContext(ctx, `
        SELECT family_id, principal_type, principal_id, expires_at, used_at, revoked_at
        FROM refresh_sessions WHERE token_hash=$1 FOR UPDATE`, TokenHash(oldRawToken),
	).Scan(&familyID, &storedType, &storedID, &expiresAt, &usedAt, &revokedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrInvalidRefreshSession
	}
	if err != nil {
		return fmt.Errorf("load refresh session: %w", err)
	}

	now := time.Now().UTC()
	if storedType != principalType || storedID != principalID {
		if _, revokeErr := tx.ExecContext(ctx, `UPDATE refresh_sessions SET revoked_at=COALESCE(revoked_at,$1) WHERE family_id=$2`, now, familyID); revokeErr != nil {
			return fmt.Errorf("revoke mismatched refresh family: %w", revokeErr)
		}
		if err := tx.Commit(); err != nil {
			return fmt.Errorf("commit mismatched refresh revocation: %w", err)
		}
		return ErrInvalidRefreshSession
	}
	if usedAt.Valid {
		if _, err := tx.ExecContext(ctx, `
            UPDATE refresh_sessions SET revoked_at=COALESCE(revoked_at,$1), reuse_detected_at=COALESCE(reuse_detected_at,$1)
            WHERE family_id=$2`, now, familyID); err != nil {
			return fmt.Errorf("revoke replayed refresh family: %w", err)
		}
		if err := tx.Commit(); err != nil {
			return fmt.Errorf("commit refresh replay revocation: %w", err)
		}
		return ErrRefreshTokenReuse
	}
	if revokedAt.Valid || !expiresAt.After(now) {
		if _, err := tx.ExecContext(ctx, `UPDATE refresh_sessions SET revoked_at=COALESCE(revoked_at,$1) WHERE family_id=$2`, now, familyID); err != nil {
			return fmt.Errorf("revoke expired refresh family: %w", err)
		}
		if err := tx.Commit(); err != nil {
			return fmt.Errorf("commit expired refresh revocation: %w", err)
		}
		return ErrInvalidRefreshSession
	}

	newHash := TokenHash(newRawToken)
	if _, err := tx.ExecContext(ctx, `
        UPDATE refresh_sessions SET used_at=$1, replaced_by_hash=$2 WHERE token_hash=$3`, now, newHash, TokenHash(oldRawToken)); err != nil {
		return fmt.Errorf("consume refresh session: %w", err)
	}
	if _, err := tx.ExecContext(ctx, `
        INSERT INTO refresh_sessions
            (id, family_id, principal_type, principal_id, token_hash, expires_at, ip_address, user_agent)
        VALUES ($1,$2,$3,$4,$5,$6,NULLIF($7,'')::inet,NULLIF($8,''))`,
		uuid.New(), familyID, principalType, principalID, newHash, now.Add(s.ttl), ipAddress, userAgent,
	); err != nil {
		return fmt.Errorf("insert rotated refresh session: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit refresh rotation: %w", err)
	}
	return nil
}

func (s *Store) RevokeToken(ctx context.Context, rawToken string) error {
	if s == nil || s.db == nil || rawToken == "" {
		return nil
	}
	_, err := s.db.ExecContext(ctx, `
        UPDATE refresh_sessions SET revoked_at=COALESCE(revoked_at,NOW())
        WHERE family_id=(SELECT family_id FROM refresh_sessions WHERE token_hash=$1)`, TokenHash(rawToken))
	if err != nil {
		return fmt.Errorf("revoke refresh token family: %w", err)
	}
	return nil
}

func (s *Store) RevokePrincipal(ctx context.Context, principalType string, principalID uuid.UUID) error {
	if s == nil || s.db == nil || principalID == uuid.Nil {
		return nil
	}
	_, err := s.db.ExecContext(ctx, `
        UPDATE refresh_sessions SET revoked_at=COALESCE(revoked_at,NOW())
        WHERE principal_type=$1 AND principal_id=$2 AND revoked_at IS NULL`, principalType, principalID)
	if err != nil {
		return fmt.Errorf("revoke principal refresh sessions: %w", err)
	}
	return nil
}
