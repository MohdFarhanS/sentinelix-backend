package usecase

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"errors"
	"fmt"
	"html"
	"strings"
	"sync"
	"time"

	"github.com/rs/zerolog"
	"golang.org/x/crypto/bcrypt"

	"github.com/MohdFarhanS/sentinelix-backend/internal/domain"
	"github.com/MohdFarhanS/sentinelix-backend/pkg/jwt"
)

// RefreshTokenTTL — 30 hari, disepakati sebagai durasi "tetap login" tanpa
// perlu login ulang tiap hari (Sprint 9). Access token sengaja jauh lebih
// pendek (15 menit, lihat main.go wiring) — refresh flow inilah yang bikin
// access token pendek itu tidak mengganggu UX.
const RefreshTokenTTL = 30 * 24 * time.Hour

// PasswordResetTTL is the single-use expiration window for password reset tokens.
const PasswordResetTTL = 30 * time.Minute

// OrgCreator creates the default organization for a newly registered user.
// Satisfied by domain.OrganizationRepository.
type OrgCreator interface {
	CreateWithOwner(ctx context.Context, org *domain.Organization, ownerUserID string) error
}

// InviteAcceptor handles invitation-based signup when public registration is locked.
// Satisfied by *OrganizationUsecase.
type InviteAcceptor interface {
	AcceptInvitation(ctx context.Context, in AcceptInvitationInput) (*AcceptInvitationOutput, error)
}

// EmailSender sends transactional emails (e.g., password reset links).
// Satisfied by notifier.EmailSender.
type EmailSender interface {
	SendEmail(ctx context.Context, to, subject, htmlBody string) error
}

// AuthUsecaseConfig holds dependencies and runtime flags for AuthUsecase.
type AuthUsecaseConfig struct {
	UserRepo           domain.UserRepository
	RefreshTokenRepo   domain.RefreshTokenRepository
	PasswordResetRepo  domain.PasswordResetTokenRepository
	OrgCreator         OrgCreator
	InviteAcceptor     InviteAcceptor
	AuditLogRepo       domain.AuditLogRepository
	EmailSender        EmailSender
	JWTManager         *jwt.Manager
	IPLimiter          domain.RateLimiter
	EmailLimiter       domain.RateLimiter
	ForgotIPLimiter    domain.RateLimiter
	ForgotEmailLimiter domain.RateLimiter
	ResetIPLimiter     domain.RateLimiter
	AllowPublicSignup  bool
	FrontendURL        string
	Logger             zerolog.Logger
}

type AuthUsecase struct {
	userRepo           domain.UserRepository
	refreshTokenRepo   domain.RefreshTokenRepository
	passwordResetRepo  domain.PasswordResetTokenRepository
	orgCreator         OrgCreator
	inviteAcceptor     InviteAcceptor
	auditLogRepo       domain.AuditLogRepository
	emailSender        EmailSender
	jwtManager         *jwt.Manager
	ipLimiter          domain.RateLimiter
	emailLimiter       domain.RateLimiter
	forgotIPLimiter    domain.RateLimiter
	forgotEmailLimiter domain.RateLimiter
	resetIPLimiter     domain.RateLimiter
	allowPublicSignup  bool
	frontendURL        string
	logger             zerolog.Logger
	bootstrapMu        sync.Mutex
}

func NewAuthUsecase(cfg AuthUsecaseConfig) *AuthUsecase {
	return &AuthUsecase{
		userRepo:           cfg.UserRepo,
		refreshTokenRepo:   cfg.RefreshTokenRepo,
		passwordResetRepo:  cfg.PasswordResetRepo,
		orgCreator:         cfg.OrgCreator,
		inviteAcceptor:     cfg.InviteAcceptor,
		auditLogRepo:       cfg.AuditLogRepo,
		emailSender:        cfg.EmailSender,
		jwtManager:         cfg.JWTManager,
		ipLimiter:          cfg.IPLimiter,
		emailLimiter:       cfg.EmailLimiter,
		forgotIPLimiter:    cfg.ForgotIPLimiter,
		forgotEmailLimiter: cfg.ForgotEmailLimiter,
		resetIPLimiter:     cfg.ResetIPLimiter,
		allowPublicSignup:  cfg.AllowPublicSignup,
		frontendURL:        strings.TrimRight(strings.TrimSpace(cfg.FrontendURL), "/"),
		logger:             cfg.Logger,
	}
}

func (uc *AuthUsecase) writeAuditLog(ctx context.Context, actorUserID, action, resourceID string, metadata map[string]any) {
	if uc.auditLogRepo == nil {
		return
	}
	var actor *string
	if actorUserID != "" {
		actor = &actorUserID
	}
	if err := uc.auditLogRepo.Create(ctx, &domain.AuditLog{
		ActorUserID:  actor,
		Action:       action,
		ResourceType: domain.ResourceTypeUser,
		ResourceID:   resourceID,
		Metadata:     metadata,
	}); err != nil {
		uc.logger.Error().
			Err(err).
			Str("action", action).
			Str("resource_id", resourceID).
			Msg("failed to write auth audit log")
	}
}

func normalizeEmail(email string) string {
	return strings.ToLower(strings.TrimSpace(email))
}

// generateRefreshToken — random opaque token (BUKAN JWT), pola sama persis
// seperti generateAPIKey di project.go: plaintext dikembalikan sekali ke
// caller, hash-nya yang disimpan ke DB.
func generateRefreshToken() (plaintext, hash string, err error) {
	raw := make([]byte, 32)
	if _, err := rand.Read(raw); err != nil {
		return "", "", err
	}
	plaintext = hex.EncodeToString(raw)
	sum := sha256.Sum256([]byte(plaintext))
	hash = hex.EncodeToString(sum[:])
	return plaintext, hash, nil
}

// ConstantTimeHashEqual compares two hex-encoded token hashes without early-exit
// timing leaks.
func ConstantTimeHashEqual(a, b string) bool {
	return subtle.ConstantTimeCompare([]byte(a), []byte(b)) == 1
}

type BootstrapStatusOutput struct {
	NeedsSetup        bool `json:"needs_setup"`
	AllowPublicSignup bool `json:"allow_public_signup"`
}

// BootstrapStatus reports whether the instance still requires first-admin setup
// and whether public registration is enabled.
func (uc *AuthUsecase) BootstrapStatus(ctx context.Context) (*BootstrapStatusOutput, error) {
	count, err := uc.userRepo.Count(ctx)
	if err != nil {
		return nil, err
	}
	return &BootstrapStatusOutput{
		NeedsSetup:        count == 0,
		AllowPublicSignup: uc.allowPublicSignup,
	}, nil
}

// BootstrapInitialAdmin optionally creates the first owner account from
// INITIAL_ADMIN_EMAIL / INITIAL_ADMIN_PASSWORD when the database has zero users.
// Returns (true, nil) if an admin was created, (false, nil) if skipped.
func (uc *AuthUsecase) BootstrapInitialAdmin(ctx context.Context, rawEmail, password string) (bool, error) {
	trimmedEmail := strings.TrimSpace(rawEmail)
	if trimmedEmail == "" && password == "" {
		return false, nil
	}
	if trimmedEmail == "" || password == "" {
		return false, errors.New("both INITIAL_ADMIN_EMAIL and INITIAL_ADMIN_PASSWORD must be provided")
	}

	uc.bootstrapMu.Lock()
	defer uc.bootstrapMu.Unlock()

	count, err := uc.userRepo.Count(ctx)
	if err != nil {
		return false, err
	}
	if count > 0 {
		return false, nil
	}

	email, err := validateAndNormalizeEmail(trimmedEmail)
	if err != nil {
		return false, err
	}
	if pwErrs := domain.ValidatePassword(password); len(pwErrs) > 0 {
		return false, &domain.PasswordValidationError{Errors: pwErrs}
	}

	if _, err := uc.createUserWithDefaultOrg(ctx, email, password); err != nil {
		return false, err
	}
	return true, nil
}

type RegisterInput struct {
	Email       string
	Password    string
	InviteToken string
	IP          string
}

type RegisterOutput struct {
	ID             string
	Email          string
	OrganizationID string
	Role           string
}

func (uc *AuthUsecase) Register(ctx context.Context, in RegisterInput) (*RegisterOutput, error) {
	inviteToken := strings.TrimSpace(in.InviteToken)
	if inviteToken != "" {
		if uc.inviteAcceptor == nil {
			return nil, domain.ErrInvitationNotFound
		}
		accepted, err := uc.inviteAcceptor.AcceptInvitation(ctx, AcceptInvitationInput{
			Token:         inviteToken,
			ExpectedEmail: in.Email,
			Password:      in.Password,
			IP:            in.IP,
		})
		if err != nil {
			return nil, err
		}
		return &RegisterOutput{
			ID:             accepted.UserID,
			Email:          accepted.Email,
			OrganizationID: accepted.OrganizationID,
			Role:           accepted.Role,
		}, nil
	}

	email, err := validateAndNormalizeEmail(in.Email)
	if err != nil {
		return nil, err
	}
	if pwErrs := domain.ValidatePassword(in.Password); len(pwErrs) > 0 {
		return nil, &domain.PasswordValidationError{Errors: pwErrs}
	}

	// Guard against concurrent first-admin bootstrap races when public signup is locked.
	if !uc.allowPublicSignup {
		uc.bootstrapMu.Lock()
		defer uc.bootstrapMu.Unlock()
	}

	userCount, err := uc.userRepo.Count(ctx)
	if err != nil {
		return nil, err
	}
	if userCount > 0 && !uc.allowPublicSignup {
		return nil, domain.ErrPublicSignupDisabled
	}

	return uc.createUserWithDefaultOrg(ctx, email, in.Password)
}

func (uc *AuthUsecase) createUserWithDefaultOrg(ctx context.Context, email, password string) (*RegisterOutput, error) {
	existing, err := uc.userRepo.FindByEmail(ctx, email)
	if err != nil && !errors.Is(err, domain.ErrUserNotFound) {
		return nil, err
	}
	if existing != nil {
		return nil, domain.ErrEmailAlreadyExist
	}

	hash, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.DefaultCost)
	if err != nil {
		return nil, err
	}

	user := &domain.User{
		Email:        email,
		PasswordHash: string(hash),
	}
	if err := uc.userRepo.Create(ctx, user); err != nil {
		return nil, err
	}

	var orgID string
	if uc.orgCreator != nil {
		defaultOrg := &domain.Organization{
			Name: "Personal Workspace",
			Slug: "personal-" + randomSlugSuffix() + "-" + randomSlugSuffix(),
		}
		if err := uc.orgCreator.CreateWithOwner(ctx, defaultOrg, user.ID); err != nil {
			return nil, err
		}
		orgID = defaultOrg.ID
	}

	return &RegisterOutput{
		ID:             user.ID,
		Email:          user.Email,
		OrganizationID: orgID,
		Role:           domain.RoleOwner,
	}, nil
}

type LoginInput struct {
	Email    string
	Password string
	IP       string
}

type LoginOutput struct {
	AccessToken      string
	ExpiresIn        int64
	RefreshToken     string
	RefreshExpiresIn int64
}

func (uc *AuthUsecase) Login(ctx context.Context, in LoginInput) (*LoginOutput, error) {
	if allowed, err := uc.ipLimiter.Allow(ctx, in.IP); err != nil {
		return nil, err
	} else if !allowed {
		return nil, ErrRateLimited
	}

	email := normalizeEmail(in.Email)
	if allowed, err := uc.emailLimiter.Allow(ctx, email); err != nil {
		return nil, err
	} else if !allowed {
		return nil, ErrRateLimited
	}

	user, err := uc.userRepo.FindByEmail(ctx, email)
	if err != nil {
		if err == domain.ErrUserNotFound {
			return nil, domain.ErrInvalidCredential
		}
		return nil, err
	}

	if err := bcrypt.CompareHashAndPassword([]byte(user.PasswordHash), []byte(in.Password)); err != nil {
		return nil, domain.ErrInvalidCredential
	}

	return uc.issueTokens(ctx, user.ID)
}

// Refresh — validasi refresh token, ROTASI (token lama di-revoke, token
// baru diterbitkan), return access token baru. Kalau token yang dikirim
// ternyata SUDAH revoked sebelumnya, itu diperlakukan sebagai indikasi
// pencurian (dua pihak balapan pakai token yang sama) — semua sesi aktif
// user ini langsung di-invalidate sebagai respons defensif, bukan cuma
// token yang kena reuse.
func (uc *AuthUsecase) Refresh(ctx context.Context, rawToken string) (*LoginOutput, error) {
	sum := sha256.Sum256([]byte(rawToken))
	tokenHash := hex.EncodeToString(sum[:])

	stored, err := uc.refreshTokenRepo.FindByTokenHash(ctx, tokenHash)
	if err != nil {
		return nil, err // termasuk domain.ErrRefreshTokenNotFound
	}

	if stored.RevokedAt != nil {
		_ = uc.refreshTokenRepo.RevokeAllByUserID(ctx, stored.UserID)
		return nil, domain.ErrRefreshTokenRevoked
	}
	if time.Now().UTC().After(stored.ExpiresAt) {
		return nil, domain.ErrRefreshTokenExpired
	}

	if err := uc.refreshTokenRepo.Revoke(ctx, stored.ID); err != nil {
		return nil, err
	}

	return uc.issueTokens(ctx, stored.UserID)
}

// Logout — revoke refresh token di DB (bukan cuma hapus cookie di
// browser seperti sebelumnya). Sengaja idempotent & tidak pernah return
// error ke caller yang signifikan — token tidak ketemu/sudah revoked
// dianggap "sudah logout", bukan kegagalan.
func (uc *AuthUsecase) Logout(ctx context.Context, rawToken string) error {
	if rawToken == "" {
		return nil
	}
	sum := sha256.Sum256([]byte(rawToken))
	tokenHash := hex.EncodeToString(sum[:])

	stored, err := uc.refreshTokenRepo.FindByTokenHash(ctx, tokenHash)
	if err != nil {
		if err == domain.ErrRefreshTokenNotFound {
			return nil
		}
		return err
	}
	return uc.refreshTokenRepo.Revoke(ctx, stored.ID)
}

type ForgotPasswordInput struct {
	Email string
	IP    string
}

// ForgotPassword initiates a single-use password reset flow. It is rate-limited
// by both IP and normalized email and always returns nil for unknown emails
// (or email transport failures) to prevent user enumeration.
func (uc *AuthUsecase) ForgotPassword(ctx context.Context, in ForgotPasswordInput) error {
	if uc.forgotIPLimiter != nil && in.IP != "" {
		allowed, err := uc.forgotIPLimiter.Allow(ctx, in.IP)
		if err != nil {
			return err
		}
		if !allowed {
			return ErrRateLimited
		}
	}

	email, err := validateAndNormalizeEmail(in.Email)
	if err != nil {
		return err
	}

	if uc.forgotEmailLimiter != nil {
		allowed, err := uc.forgotEmailLimiter.Allow(ctx, email)
		if err != nil {
			return err
		}
		if !allowed {
			return ErrRateLimited
		}
	}

	user, err := uc.userRepo.FindByEmail(ctx, email)
	if err != nil {
		if errors.Is(err, domain.ErrUserNotFound) {
			return nil
		}
		return err
	}

	rawToken, tokenHash, err := generateOpaqueToken()
	if err != nil {
		return err
	}

	record := &domain.PasswordResetToken{
		UserID:    user.ID,
		TokenHash: tokenHash,
		ExpiresAt: time.Now().UTC().Add(PasswordResetTTL),
	}
	if err := uc.passwordResetRepo.Create(ctx, record); err != nil {
		return err
	}

	// Never store rawToken or tokenHash in audit logs.
	uc.writeAuditLog(ctx, user.ID, domain.ActionPasswordResetRequested, user.ID, map[string]any{
		"expires_at": record.ExpiresAt.UTC().Format(time.RFC3339),
	})

	resetURL := "/reset-password?token=" + rawToken
	if uc.frontendURL != "" {
		resetURL = uc.frontendURL + resetURL
	}

	if uc.emailSender != nil {
		escapedURL := html.EscapeString(resetURL)
		body := fmt.Sprintf(
			"<p>You requested a password reset for your SentinelIX account.</p>"+
				"<p><a href=\"%s\">Reset your password</a></p>"+
				"<p>This link expires in 30 minutes and can only be used once. If you did not request this, you can safely ignore this email.</p>",
			escapedURL,
		)
		if err := uc.emailSender.SendEmail(ctx, user.Email, "[SentinelIX] Reset your password", body); err != nil {
			// Log internally without exposing account existence or transport errors.
			uc.logger.Error().
				Err(err).
				Str("user_id", user.ID).
				Msg("failed to send password reset email")
		}
	}

	return nil
}

type ResetPasswordInput struct {
	Token    string
	Password string
	IP       string
}

// ResetPassword validates the single-use reset token, updates the user's
// password hash, and revokes all active refresh tokens for that user.
func (uc *AuthUsecase) ResetPassword(ctx context.Context, in ResetPasswordInput) error {
	if uc.resetIPLimiter != nil && in.IP != "" {
		allowed, err := uc.resetIPLimiter.Allow(ctx, in.IP)
		if err != nil {
			return err
		}
		if !allowed {
			return ErrRateLimited
		}
	}

	rawToken := strings.TrimSpace(in.Token)
	if rawToken == "" {
		return domain.ErrPasswordResetTokenInvalid
	}

	if pwErrs := domain.ValidatePassword(in.Password); len(pwErrs) > 0 {
		return &domain.PasswordValidationError{Errors: pwErrs}
	}

	tokenHash := hashToken(rawToken)
	stored, err := uc.passwordResetRepo.FindByTokenHash(ctx, tokenHash)
	if err != nil {
		return err
	}

	if !ConstantTimeHashEqual(stored.TokenHash, tokenHash) {
		return domain.ErrPasswordResetTokenInvalid
	}
	if stored.UsedAt != nil {
		return domain.ErrPasswordResetTokenUsed
	}
	if time.Now().UTC().After(stored.ExpiresAt) {
		return domain.ErrPasswordResetTokenExpired
	}

	passwordHash, err := bcrypt.GenerateFromPassword([]byte(in.Password), bcrypt.DefaultCost)
	if err != nil {
		return err
	}

	if err := uc.passwordResetRepo.ConsumeAndUpdatePassword(ctx, stored.ID, stored.UserID, string(passwordHash)); err != nil {
		return err
	}

	if uc.refreshTokenRepo != nil {
		if err := uc.refreshTokenRepo.RevokeAllByUserID(ctx, stored.UserID); err != nil {
			uc.logger.Error().
				Err(err).
				Str("user_id", stored.UserID).
				Msg("failed to revoke refresh tokens after password reset")
		}
	}

	uc.writeAuditLog(ctx, stored.UserID, domain.ActionPasswordResetCompleted, stored.UserID, map[string]any{
		"sessions_revoked": true,
	})

	return nil
}

// issueTokens — dipakai bersama oleh Login & Refresh, satu tempat buat
// generate access token (JWT) + refresh token (opaque, disimpan ke DB).
func (uc *AuthUsecase) issueTokens(ctx context.Context, userID string) (*LoginOutput, error) {
	accessToken, expiresIn, err := uc.jwtManager.Generate(userID)
	if err != nil {
		return nil, err
	}

	rawRefreshToken, refreshHash, err := generateRefreshToken()
	if err != nil {
		return nil, err
	}

	refreshRecord := &domain.RefreshToken{
		UserID:    userID,
		TokenHash: refreshHash,
		ExpiresAt: time.Now().UTC().Add(RefreshTokenTTL),
	}
	if err := uc.refreshTokenRepo.Create(ctx, refreshRecord); err != nil {
		return nil, err
	}

	return &LoginOutput{
		AccessToken:      accessToken,
		ExpiresIn:        expiresIn,
		RefreshToken:     rawRefreshToken,
		RefreshExpiresIn: int64(RefreshTokenTTL.Seconds()),
	}, nil
}
