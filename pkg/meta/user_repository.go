package meta

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"time"

	sqliteinfra "github.com/eegdb/eegdb-storage/internal/sqlite"
	"github.com/eegdb/eegdb-storage/pkg/accountdata"
)

const userSchema = `
CREATE TABLE IF NOT EXISTS users (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    username TEXT NOT NULL UNIQUE,
    password_hash TEXT NOT NULL,
    is_admin INTEGER NOT NULL DEFAULT 0 CHECK (is_admin IN (0, 1)),
	token_version INTEGER NOT NULL DEFAULT 1 CHECK (token_version > 0),
    created_at TEXT NOT NULL,
    disabled_at TEXT
);
CREATE INDEX IF NOT EXISTS idx_users_active ON users(disabled_at);
CREATE TABLE IF NOT EXISTS database_permissions (
    user_id INTEGER NOT NULL,
    database_id TEXT NOT NULL,
    permission TEXT NOT NULL CHECK (permission IN ('read', 'write')),
    created_at TEXT NOT NULL,
    updated_at TEXT NOT NULL,
    PRIMARY KEY (user_id, database_id),
    FOREIGN KEY (user_id) REFERENCES users(id) ON DELETE CASCADE
);
CREATE INDEX IF NOT EXISTS idx_database_permissions_database ON database_permissions(database_id, user_id);
CREATE TABLE IF NOT EXISTS auth_settings (key TEXT PRIMARY KEY, value TEXT NOT NULL);
CREATE TABLE IF NOT EXISTS account_sessions (
    id TEXT PRIMARY KEY,
    user_id INTEGER NOT NULL,
    created_at TEXT NOT NULL,
    expires_at TEXT NOT NULL,
    revoked_at TEXT,
    FOREIGN KEY (user_id) REFERENCES users(id) ON DELETE CASCADE
);
CREATE INDEX IF NOT EXISTS idx_account_sessions_user ON account_sessions(user_id, expires_at);
`

const accountSchemaVersion = 3

type userRepository struct{ db *sqliteinfra.Handle }

const maxSessionsPerUser = 100

func initializeAccountSchema(ctx context.Context, db *sqliteinfra.Handle) error {
	return db.Update(ctx, func(tx *sql.Tx) error {
		var schemaVersion int
		if err := tx.QueryRowContext(ctx, `PRAGMA user_version`).Scan(&schemaVersion); err != nil {
			return err
		}
		if schemaVersion > accountSchemaVersion {
			return fmt.Errorf("unsupported account schema version %d", schemaVersion)
		}
		rows, err := tx.QueryContext(ctx, `PRAGMA table_info(users)`)
		if err != nil {
			return err
		}
		columns := make(map[string]bool)
		for rows.Next() {
			var cid int
			var name, columnType string
			var notNull, primaryKey int
			var defaultValue sql.NullString
			if err := rows.Scan(&cid, &name, &columnType, &notNull, &defaultValue, &primaryKey); err != nil {
				_ = rows.Close()
				return err
			}
			columns[name] = true
		}
		if err := rows.Close(); err != nil {
			return err
		}
		if len(columns) == 0 || columns["is_admin"] {
			if _, err = tx.ExecContext(ctx, userSchema); err != nil {
				return err
			}
			if len(columns) != 0 && !columns["token_version"] {
				if _, err = tx.ExecContext(ctx, `ALTER TABLE users ADD COLUMN token_version INTEGER NOT NULL DEFAULT 1 CHECK (token_version > 0)`); err != nil {
					return err
				}
			}
			_, err = tx.ExecContext(ctx, fmt.Sprintf(`PRAGMA user_version = %d`, accountSchemaVersion))
			return err
		}
		if !columns["role"] {
			return fmt.Errorf("unsupported users table schema")
		}
		if _, err := tx.ExecContext(ctx, `DROP TABLE IF EXISTS database_permissions; DROP INDEX IF EXISTS idx_users_active; ALTER TABLE users RENAME TO users_legacy_role;`); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, userSchema); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `
INSERT INTO users(id, username, password_hash, is_admin, created_at, disabled_at)
SELECT id, username, password_hash, CASE WHEN role = 'admin' THEN 1 ELSE 0 END, created_at, disabled_at
FROM users_legacy_role;
DROP TABLE users_legacy_role;`); err != nil {
			return err
		}
		if _, err = tx.ExecContext(ctx, userSchema); err != nil {
			return err
		}
		_, err = tx.ExecContext(ctx, fmt.Sprintf(`PRAGMA user_version = %d`, accountSchemaVersion))
		return err
	})
}

func (s *AccountStore) UserRepository() *userRepository { return &userRepository{db: s.db} }

func (r *userRepository) LookupUser(ctx context.Context, username string) (accountdata.UserRecord, string, error) {
	var rec accountdata.UserRecord
	var hash, created string
	var disabled sql.NullString
	err := r.db.QueryRowContext(ctx, `SELECT id, username, password_hash, is_admin, token_version, created_at, disabled_at FROM users WHERE username = ?`, username).Scan(&rec.ID, &rec.Username, &hash, &rec.IsAdmin, &rec.TokenVersion, &created, &disabled)
	if errors.Is(err, sql.ErrNoRows) {
		return accountdata.UserRecord{}, "", accountdata.ErrUserNotFound
	}
	if err != nil {
		return accountdata.UserRecord{}, "", err
	}
	rec.CreatedAt, _ = time.Parse(time.RFC3339, created)
	if disabled.Valid {
		t, _ := time.Parse(time.RFC3339, disabled.String)
		rec.DisabledAt = &t
	}
	return rec, hash, nil
}

func (r *userRepository) CreateUser(ctx context.Context, username, hash string, isAdmin bool, createdAt time.Time) (int64, error) {
	var id int64
	err := r.db.Update(ctx, func(tx *sql.Tx) error {
		result, err := tx.ExecContext(ctx, `INSERT INTO users(username, password_hash, is_admin, created_at) VALUES (?, ?, ?, ?)`, username, hash, isAdmin, createdAt.Format(time.RFC3339))
		if err != nil {
			return err
		}
		id, err = result.LastInsertId()
		return err
	})
	return id, err
}

func (r *userRepository) CreateInitialAdmin(ctx context.Context, username, hash string, createdAt time.Time) (int64, bool, error) {
	var id int64
	var created bool
	err := r.db.Update(ctx, func(tx *sql.Tx) error {
		var admins int
		if err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM users WHERE is_admin = 1 AND disabled_at IS NULL`).Scan(&admins); err != nil {
			return err
		}
		if admins != 0 {
			return nil
		}
		result, err := tx.ExecContext(ctx, `INSERT INTO users(username, password_hash, is_admin, created_at) VALUES (?, ?, 1, ?)`, username, hash, createdAt.Format(time.RFC3339))
		if err != nil {
			return err
		}
		id, err = result.LastInsertId()
		created = err == nil
		return err
	})
	return id, created, err
}

func (r *userRepository) ListUsers(ctx context.Context) ([]accountdata.UserRecord, error) {
	rows, err := r.db.QueryContext(ctx, `SELECT id, username, is_admin, created_at, disabled_at FROM users ORDER BY id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var users []accountdata.UserRecord
	for rows.Next() {
		var rec accountdata.UserRecord
		var created string
		var disabled sql.NullString
		if err := rows.Scan(&rec.ID, &rec.Username, &rec.IsAdmin, &created, &disabled); err != nil {
			return nil, err
		}
		rec.CreatedAt, _ = time.Parse(time.RFC3339, created)
		if disabled.Valid {
			t, _ := time.Parse(time.RFC3339, disabled.String)
			rec.DisabledAt = &t
		}
		users = append(users, rec)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	for i := range users {
		permissions, err := r.listDatabasePermissions(ctx, users[i].ID)
		if err != nil {
			return nil, err
		}
		users[i].Permissions = permissions
	}
	return users, nil
}

func (r *userRepository) DisableUser(ctx context.Context, id int64, disabledAt time.Time) (bool, bool, error) {
	var n int64
	var lastAdmin bool
	err := r.db.Update(ctx, func(tx *sql.Tx) error {
		var isAdmin bool
		var disabled sql.NullString
		err := tx.QueryRowContext(ctx, `SELECT is_admin, disabled_at FROM users WHERE id = ?`, id).Scan(&isAdmin, &disabled)
		if errors.Is(err, sql.ErrNoRows) || disabled.Valid {
			return nil
		}
		if err != nil {
			return err
		}
		if isAdmin {
			var admins int
			if err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM users WHERE is_admin = 1 AND disabled_at IS NULL`).Scan(&admins); err != nil {
				return err
			}
			if admins <= 1 {
				lastAdmin = true
				return nil
			}
		}
		result, err := tx.ExecContext(ctx, `UPDATE users SET disabled_at = ? WHERE id = ? AND disabled_at IS NULL`, disabledAt.Format(time.RFC3339), id)
		if err != nil {
			return err
		}
		n, err = result.RowsAffected()
		if err != nil || n == 0 {
			return err
		}
		_, err = tx.ExecContext(ctx, `UPDATE account_sessions SET revoked_at = ? WHERE user_id = ? AND revoked_at IS NULL`, disabledAt.Format(time.RFC3339), id)
		return err
	})
	return n > 0, lastAdmin, err
}

func (r *userRepository) EnableUser(ctx context.Context, id int64) (bool, error) {
	var affected int64
	err := r.db.Update(ctx, func(tx *sql.Tx) error {
		result, err := tx.ExecContext(ctx, `UPDATE users SET disabled_at = NULL, token_version = token_version + 1 WHERE id = ? AND disabled_at IS NOT NULL`, id)
		if err != nil {
			return err
		}
		affected, err = result.RowsAffected()
		return err
	})
	return affected > 0, err
}

func (r *userRepository) UpdatePassword(ctx context.Context, id int64, hash string) (bool, error) {
	var affected int64
	err := r.db.Update(ctx, func(tx *sql.Tx) error {
		result, err := tx.ExecContext(ctx, `UPDATE users SET password_hash = ?, token_version = token_version + 1 WHERE id = ?`, hash, id)
		if err != nil {
			return err
		}
		affected, err = result.RowsAffected()
		if err != nil || affected == 0 {
			return err
		}
		_, err = tx.ExecContext(ctx, `UPDATE account_sessions SET revoked_at = ? WHERE user_id = ? AND revoked_at IS NULL`, time.Now().UTC().Format(time.RFC3339), id)
		return err
	})
	return affected > 0, err
}

func (r *userRepository) SetAdmin(ctx context.Context, id int64, isAdmin bool) (bool, bool, error) {
	var affected int64
	var lastAdmin bool
	err := r.db.Update(ctx, func(tx *sql.Tx) error {
		var current bool
		var disabled sql.NullString
		if err := tx.QueryRowContext(ctx, `SELECT is_admin, disabled_at FROM users WHERE id = ?`, id).Scan(&current, &disabled); errors.Is(err, sql.ErrNoRows) {
			return accountdata.ErrUserNotFound
		} else if err != nil {
			return err
		}
		if current == isAdmin {
			return nil
		}
		if current && !isAdmin && !disabled.Valid {
			var admins int
			if err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM users WHERE is_admin = 1 AND disabled_at IS NULL`).Scan(&admins); err != nil {
				return err
			}
			if admins <= 1 {
				lastAdmin = true
				return nil
			}
		}
		result, err := tx.ExecContext(ctx, `UPDATE users SET is_admin = ?, token_version = token_version + 1 WHERE id = ? AND is_admin != ?`, isAdmin, id, isAdmin)
		if err != nil {
			return err
		}
		affected, err = result.RowsAffected()
		if err != nil || affected == 0 {
			return err
		}
		now := time.Now().UTC().Format(time.RFC3339)
		if _, err = tx.ExecContext(ctx, `UPDATE account_sessions SET revoked_at = ? WHERE user_id = ? AND revoked_at IS NULL`, now, id); err != nil {
			return err
		}
		if isAdmin {
			_, err = tx.ExecContext(ctx, `DELETE FROM database_permissions WHERE user_id = ?`, id)
		}
		return err
	})
	return affected > 0, lastAdmin, err
}

func (r *userRepository) SetDatabasePermission(ctx context.Context, userID int64, databaseID string, permission accountdata.Role, updatedAt time.Time) error {
	return r.db.Update(ctx, func(tx *sql.Tx) error {
		var isAdmin bool
		if err := tx.QueryRowContext(ctx, `SELECT is_admin FROM users WHERE id = ? AND disabled_at IS NULL`, userID).Scan(&isAdmin); errors.Is(err, sql.ErrNoRows) {
			return accountdata.ErrUserNotFound
		} else if err != nil {
			return err
		}
		if isAdmin {
			return fmt.Errorf("%w: administrator does not need database permissions", accountdata.ErrInvalidInput)
		}
		timestamp := updatedAt.Format(time.RFC3339)
		_, err := tx.ExecContext(ctx, `
INSERT INTO database_permissions(user_id, database_id, permission, created_at, updated_at)
VALUES (?, ?, ?, ?, ?)
ON CONFLICT(user_id, database_id) DO UPDATE SET permission = excluded.permission, updated_at = excluded.updated_at`,
			userID, databaseID, string(permission), timestamp, timestamp)
		return err
	})
}

func (r *userRepository) RevokeDatabasePermission(ctx context.Context, userID int64, databaseID string) (bool, error) {
	var affected int64
	err := r.db.Update(ctx, func(tx *sql.Tx) error {
		result, err := tx.ExecContext(ctx, `DELETE FROM database_permissions WHERE user_id = ? AND database_id = ?`, userID, databaseID)
		if err != nil {
			return err
		}
		affected, err = result.RowsAffected()
		return err
	})
	return affected > 0, err
}

func (r *userRepository) DatabasePermission(ctx context.Context, userID int64, databaseID string) (accountdata.Role, error) {
	var permission accountdata.Role
	err := r.db.QueryRowContext(ctx, `SELECT permission FROM database_permissions WHERE user_id = ? AND database_id = ?`, userID, databaseID).Scan(&permission)
	if errors.Is(err, sql.ErrNoRows) {
		return "", accountdata.ErrDatabasePermissionNotFound
	}
	return permission, err
}

func (r *userRepository) DeleteDatabasePermissions(ctx context.Context, databaseID string) error {
	return r.db.Update(ctx, func(tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx, `DELETE FROM database_permissions WHERE database_id = ?`, databaseID)
		return err
	})
}

func (r *userRepository) listDatabasePermissions(ctx context.Context, userID int64) ([]accountdata.DatabasePermission, error) {
	rows, err := r.db.QueryContext(ctx, `SELECT database_id, permission FROM database_permissions WHERE user_id = ? ORDER BY database_id`, userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var permissions []accountdata.DatabasePermission
	for rows.Next() {
		var permission accountdata.DatabasePermission
		if err := rows.Scan(&permission.DatabaseID, &permission.Permission); err != nil {
			return nil, err
		}
		permissions = append(permissions, permission)
	}
	return permissions, rows.Err()
}

func (r *userRepository) SessionSigningKey(ctx context.Context) ([]byte, error) {
	var encoded string
	err := r.db.QueryRowContext(ctx, `SELECT value FROM auth_settings WHERE key = 'session_signing_key'`).Scan(&encoded)
	if errors.Is(err, sql.ErrNoRows) {
		key := make([]byte, 32)
		if _, err := rand.Read(key); err != nil {
			return nil, err
		}
		encoded = hex.EncodeToString(key)
		err = r.db.Update(ctx, func(tx *sql.Tx) error {
			_, err := tx.ExecContext(ctx, `INSERT OR IGNORE INTO auth_settings(key, value) VALUES ('session_signing_key', ?)`, encoded)
			return err
		})
		if err != nil {
			return nil, fmt.Errorf("create session signing key: %w", err)
		}
		if err = r.db.QueryRowContext(ctx, `SELECT value FROM auth_settings WHERE key = 'session_signing_key'`).Scan(&encoded); err != nil {
			return nil, fmt.Errorf("read session signing key: %w", err)
		}
	} else if err != nil {
		return nil, err
	}
	key, err := hex.DecodeString(encoded)
	if err != nil || len(key) != 32 {
		return nil, fmt.Errorf("invalid session signing key")
	}
	return key, nil
}

func (r *userRepository) RotateSessionSigningKey(ctx context.Context) error {
	key := make([]byte, 32)
	if _, err := rand.Read(key); err != nil {
		return err
	}
	encoded := hex.EncodeToString(key)
	return r.db.Update(ctx, func(tx *sql.Tx) error {
		if _, err := tx.ExecContext(ctx, `INSERT INTO auth_settings(key, value) VALUES ('session_signing_key', ?) ON CONFLICT(key) DO UPDATE SET value = excluded.value`, encoded); err != nil {
			return err
		}
		_, err := tx.ExecContext(ctx, `UPDATE account_sessions SET revoked_at = ? WHERE revoked_at IS NULL`, time.Now().UTC().Format(time.RFC3339))
		return err
	})
}

func (r *userRepository) CreateSession(ctx context.Context, session accountdata.SessionRecord) error {
	return r.db.Update(ctx, func(tx *sql.Tx) error {
		if _, err := tx.ExecContext(ctx, `DELETE FROM account_sessions WHERE expires_at <= ?`, session.CreatedAt.Format(time.RFC3339)); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `DELETE FROM account_sessions
WHERE user_id = ? AND id NOT IN (
    SELECT id FROM account_sessions WHERE user_id = ? ORDER BY created_at DESC LIMIT ?
)`, session.UserID, session.UserID, maxSessionsPerUser-1); err != nil {
			return err
		}
		_, err := tx.ExecContext(ctx, `INSERT INTO account_sessions(id, user_id, created_at, expires_at) VALUES (?, ?, ?, ?)`,
			session.ID, session.UserID, session.CreatedAt.Format(time.RFC3339), session.ExpiresAt.Format(time.RFC3339))
		return err
	})
}

func (r *userRepository) SessionActive(ctx context.Context, sessionID string, userID int64, now time.Time) (bool, error) {
	var count int
	err := r.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM account_sessions WHERE id = ? AND user_id = ? AND revoked_at IS NULL AND expires_at > ?`,
		sessionID, userID, now.Format(time.RFC3339)).Scan(&count)
	return count == 1, err
}

func (r *userRepository) ListSessions(ctx context.Context, userID int64) ([]accountdata.SessionRecord, error) {
	var exists int
	if err := r.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM users WHERE id = ?`, userID).Scan(&exists); err != nil {
		return nil, err
	}
	if exists == 0 {
		return nil, accountdata.ErrUserNotFound
	}
	rows, err := r.db.QueryContext(ctx, `SELECT id, user_id, created_at, expires_at, revoked_at FROM account_sessions WHERE user_id = ? ORDER BY created_at DESC`, userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var sessions []accountdata.SessionRecord
	for rows.Next() {
		var rec accountdata.SessionRecord
		var created, expires string
		var revoked sql.NullString
		if err := rows.Scan(&rec.ID, &rec.UserID, &created, &expires, &revoked); err != nil {
			return nil, err
		}
		rec.CreatedAt, _ = time.Parse(time.RFC3339, created)
		rec.ExpiresAt, _ = time.Parse(time.RFC3339, expires)
		if revoked.Valid {
			t, _ := time.Parse(time.RFC3339, revoked.String)
			rec.RevokedAt = &t
		}
		sessions = append(sessions, rec)
	}
	return sessions, rows.Err()
}

func (r *userRepository) RevokeSession(ctx context.Context, sessionID string, revokedAt time.Time) (bool, error) {
	var affected int64
	err := r.db.Update(ctx, func(tx *sql.Tx) error {
		result, err := tx.ExecContext(ctx, `UPDATE account_sessions SET revoked_at = ? WHERE id = ? AND revoked_at IS NULL`, revokedAt.Format(time.RFC3339), sessionID)
		if err != nil {
			return err
		}
		affected, err = result.RowsAffected()
		return err
	})
	return affected > 0, err
}
