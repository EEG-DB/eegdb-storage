// Package accountdata defines the persistence records shared by the account
// repository and the server's authentication service.
package accountdata

import (
	"errors"
	"time"
)

type Role string

const (
	RoleRead  Role = "read"
	RoleWrite Role = "write"
	RoleAdmin Role = "admin"
)

type UserRecord struct {
	ID           int64                `json:"id"`
	Username     string               `json:"username"`
	IsAdmin      bool                 `json:"is_admin"`
	Permissions  []DatabasePermission `json:"permissions,omitempty"`
	CreatedAt    time.Time            `json:"created_at"`
	DisabledAt   *time.Time           `json:"disabled_at,omitempty"`
	Role         Role                 `json:"-"`
	TokenVersion int                  `json:"-"`
	SessionID    string               `json:"-"`
}

type DatabasePermission struct {
	DatabaseID string `json:"database_id"`
	Permission Role   `json:"permission"`
}

type SessionRecord struct {
	ID        string     `json:"id"`
	UserID    int64      `json:"user_id"`
	CreatedAt time.Time  `json:"created_at"`
	ExpiresAt time.Time  `json:"expires_at"`
	RevokedAt *time.Time `json:"revoked_at,omitempty"`
}

var (
	ErrUserNotFound               = errors.New("user not found")
	ErrDatabasePermissionNotFound = errors.New("database permission not found")
	ErrSessionNotFound            = errors.New("session not found")
	ErrLastAdministrator          = errors.New("cannot remove the last administrator")
	ErrAlreadyExists              = errors.New("already exists")
	ErrInvalidInput               = errors.New("invalid account input")
)
