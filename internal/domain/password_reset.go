package domain

import (
	"context"
	"errors"
	"time"
)

var (
	ErrPasswordResetTokenInvalid = errors.New("invalid or expired password reset token")
	ErrPasswordResetTokenExpired = errors.New("password reset token expired")
	ErrPasswordResetTokenUsed    = errors.New("password reset token already used")
)

// PasswordResetToken represents a single-use, time-limited password reset token.
// Only the SHA-256 hex digest is persisted in PostgreSQL; the raw token is sent
// once via email and never logged or stored in plaintext.
type PasswordResetToken struct {
	ID        string
	UserID    string
	TokenHash string
	ExpiresAt time.Time
	UsedAt    *time.Time
	CreatedAt time.Time
}

type PasswordResetTokenRepository interface {
	// Create persists a new password reset token record.
	Create(ctx context.Context, token *PasswordResetToken) error

	// FindByTokenHash looks up a password reset token by its SHA-256 hex hash.
	FindByTokenHash(ctx context.Context, tokenHash string) (*PasswordResetToken, error)

	// ConsumeAndUpdatePassword atomically marks the reset token as used (only if
	// unused and unexpired), updates the user's password hash, invalidates any
	// other pending reset tokens for the user, and revokes all active refresh tokens.
	ConsumeAndUpdatePassword(ctx context.Context, tokenID, userID, newPasswordHash string) error
}
