package usecase

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"net/mail"
	"strings"
	"time"

	"github.com/rs/zerolog"
	"golang.org/x/crypto/bcrypt"

	"github.com/MohdFarhanS/sentinelix-backend/internal/domain"
	"github.com/MohdFarhanS/sentinelix-backend/pkg/license"
)

// InvitationTTL is the lifetime of an organization invitation token.
const InvitationTTL = 7 * 24 * time.Hour

// LicenseStateProvider provides the current evaluated offline license state.
// Satisfied by *LicenseUsecase.
type LicenseStateProvider interface {
	CurrentState() *license.State
}

type OrganizationUsecase struct {
	orgRepo         domain.OrganizationRepository
	userRepo        domain.UserRepository
	auditLogRepo    domain.AuditLogRepository
	licenseProvider LicenseStateProvider
	acceptLimiter   domain.RateLimiter
	frontendURL     string
	logger          zerolog.Logger
}

func NewOrganizationUsecase(
	orgRepo domain.OrganizationRepository,
	userRepo domain.UserRepository,
	auditLogRepo domain.AuditLogRepository,
	licenseProvider LicenseStateProvider,
	acceptLimiter domain.RateLimiter,
	frontendURL string,
	logger zerolog.Logger,
) *OrganizationUsecase {
	return &OrganizationUsecase{
		orgRepo:         orgRepo,
		userRepo:        userRepo,
		auditLogRepo:    auditLogRepo,
		licenseProvider: licenseProvider,
		acceptLimiter:   acceptLimiter,
		frontendURL:     strings.TrimRight(strings.TrimSpace(frontendURL), "/"),
		logger:          logger,
	}
}

func (uc *OrganizationUsecase) writeAuditLog(ctx context.Context, actorUserID, action, orgID string, metadata map[string]any) {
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
		ResourceType: domain.ResourceTypeOrganization,
		ResourceID:   orgID,
		Metadata:     metadata,
	}); err != nil {
		uc.logger.Error().
			Err(err).
			Str("action", action).
			Str("organization_id", orgID).
			Str("actor_user_id", actorUserID).
			Msg("failed to write organization audit log")
	}
}

func generateOpaqueToken() (plaintext, hash string, err error) {
	raw := make([]byte, 32)
	if _, err := rand.Read(raw); err != nil {
		return "", "", err
	}
	plaintext = hex.EncodeToString(raw)
	sum := sha256.Sum256([]byte(plaintext))
	hash = hex.EncodeToString(sum[:])
	return plaintext, hash, nil
}

func hashToken(rawToken string) string {
	sum := sha256.Sum256([]byte(rawToken))
	return hex.EncodeToString(sum[:])
}

func validateAndNormalizeEmail(raw string) (string, error) {
	normalized := normalizeEmail(raw)
	if normalized == "" || len(normalized) > 255 {
		return "", domain.ErrInvalidEmail
	}
	addr, err := mail.ParseAddress(normalized)
	if err != nil || addr.Address != normalized {
		return "", domain.ErrInvalidEmail
	}
	at := strings.LastIndex(normalized, "@")
	if at <= 0 || at == len(normalized)-1 || !strings.Contains(normalized[at+1:], ".") {
		return "", domain.ErrInvalidEmail
	}
	return normalized, nil
}

type CreateOrganizationInput struct {
	UserID string
	Name   string
}

func (uc *OrganizationUsecase) Create(ctx context.Context, in CreateOrganizationInput) (*domain.Organization, error) {
	name := strings.TrimSpace(in.Name)
	if name == "" || len(name) > 120 {
		return nil, domain.ErrOrganizationNameRequired
	}

	org := &domain.Organization{
		Name: name,
		Slug: slugify(name) + "-" + randomSlugSuffix(),
	}
	if err := uc.orgRepo.CreateWithOwner(ctx, org, in.UserID); err != nil {
		return nil, err
	}

	uc.writeAuditLog(ctx, in.UserID, domain.ActionOrgCreated, org.ID, map[string]any{
		"name": org.Name,
		"slug": org.Slug,
	})

	return org, nil
}

func (uc *OrganizationUsecase) ListByUser(ctx context.Context, userID string) ([]*domain.Organization, error) {
	return uc.orgRepo.ListByUserID(ctx, userID)
}

func (uc *OrganizationUsecase) ListMembers(ctx context.Context, userID, orgID string) ([]*domain.OrganizationMember, error) {
	if _, err := AuthorizeOrgRole(ctx, uc.orgRepo, orgID, userID, domain.RoleMember); err != nil {
		return nil, err
	}
	return uc.orgRepo.ListMembers(ctx, orgID)
}

func (uc *OrganizationUsecase) ListPendingInvitations(ctx context.Context, userID, orgID string) ([]*domain.OrganizationInvitation, error) {
	if _, err := AuthorizeOrgRole(ctx, uc.orgRepo, orgID, userID, domain.RoleAdmin); err != nil {
		return nil, err
	}
	return uc.orgRepo.ListPendingInvitations(ctx, orgID)
}

type CreateInvitationInput struct {
	ActorUserID    string
	OrganizationID string
	Email          string
	Role           string
}

type CreateInvitationOutput struct {
	Invitation *domain.OrganizationInvitation
	Token      string
	InviteURL  string
}

func (uc *OrganizationUsecase) CreateInvitation(ctx context.Context, in CreateInvitationInput) (*CreateInvitationOutput, error) {
	if _, err := AuthorizeOrgRole(ctx, uc.orgRepo, in.OrganizationID, in.ActorUserID, domain.RoleAdmin); err != nil {
		return nil, err
	}

	role := strings.ToLower(strings.TrimSpace(in.Role))
	if role == "" {
		role = domain.RoleMember
	}
	if !domain.IsValidInviteRole(role) {
		return nil, domain.ErrInvalidRole
	}

	email, err := validateAndNormalizeEmail(in.Email)
	if err != nil {
		return nil, err
	}

	alreadySeated := false
	existingUser, err := uc.userRepo.FindByEmail(ctx, email)
	if err != nil && !errors.Is(err, domain.ErrUserNotFound) {
		return nil, err
	}
	if existingUser != nil {
		if _, memberErr := uc.orgRepo.GetMember(ctx, in.OrganizationID, existingUser.ID); memberErr == nil {
			return nil, domain.ErrAlreadyMember
		} else if !errors.Is(memberErr, domain.ErrNotOrganizationMember) {
			return nil, memberErr
		}
		alreadySeated, err = uc.orgRepo.IsMemberOfAnyOrganization(ctx, existingUser.ID)
		if err != nil {
			return nil, err
		}
	}

	if err := uc.enforceSeatLimit(ctx, in.OrganizationID, alreadySeated, true); err != nil {
		return nil, err
	}

	rawToken, tokenHash, err := generateOpaqueToken()
	if err != nil {
		return nil, err
	}

	actorID := in.ActorUserID
	inv := &domain.OrganizationInvitation{
		OrganizationID: in.OrganizationID,
		Email:          email,
		Role:           role,
		TokenHash:      tokenHash,
		InvitedBy:      &actorID,
		ExpiresAt:      time.Now().UTC().Add(InvitationTTL),
	}
	if err := uc.orgRepo.CreateInvitation(ctx, inv); err != nil {
		return nil, err
	}

	// Never log rawToken or tokenHash in audit logs.
	uc.writeAuditLog(ctx, in.ActorUserID, domain.ActionOrgMemberInvited, in.OrganizationID, map[string]any{
		"invitation_id": inv.ID,
		"invited_email": inv.Email,
		"role":          inv.Role,
	})

	inviteURL := "/invitations/" + rawToken
	if uc.frontendURL != "" {
		inviteURL = uc.frontendURL + inviteURL
	}

	return &CreateInvitationOutput{
		Invitation: inv,
		Token:      rawToken,
		InviteURL:  inviteURL,
	}, nil
}

func (uc *OrganizationUsecase) RevokeInvitation(ctx context.Context, actorUserID, orgID, invitationID string) error {
	if _, err := AuthorizeOrgRole(ctx, uc.orgRepo, orgID, actorUserID, domain.RoleAdmin); err != nil {
		return err
	}

	if err := uc.orgRepo.DeleteInvitation(ctx, orgID, invitationID); err != nil {
		return err
	}

	uc.writeAuditLog(ctx, actorUserID, domain.ActionOrgInvitationRevoked, orgID, map[string]any{
		"invitation_id": invitationID,
	})

	return nil
}

type UpdateMemberRoleInput struct {
	ActorUserID    string
	OrganizationID string
	TargetUserID   string
	Role           string
}

func (uc *OrganizationUsecase) UpdateMemberRole(ctx context.Context, in UpdateMemberRoleInput) error {
	if _, err := AuthorizeOrgRole(ctx, uc.orgRepo, in.OrganizationID, in.ActorUserID, domain.RoleOwner); err != nil {
		return err
	}

	role := strings.ToLower(strings.TrimSpace(in.Role))
	if !domain.IsValidRole(role) {
		return domain.ErrInvalidRole
	}

	if err := uc.orgRepo.UpdateMemberRole(ctx, in.OrganizationID, in.TargetUserID, role); err != nil {
		return err
	}

	uc.writeAuditLog(ctx, in.ActorUserID, domain.ActionOrgMemberRoleUpdated, in.OrganizationID, map[string]any{
		"target_user_id": in.TargetUserID,
		"new_role":       role,
	})

	return nil
}

type RemoveMemberInput struct {
	ActorUserID    string
	OrganizationID string
	TargetUserID   string
}

func (uc *OrganizationUsecase) RemoveMember(ctx context.Context, in RemoveMemberInput) error {
	actor, err := AuthorizeOrgRole(ctx, uc.orgRepo, in.OrganizationID, in.ActorUserID, domain.RoleAdmin)
	if err != nil {
		return err
	}

	target, err := uc.orgRepo.GetMember(ctx, in.OrganizationID, in.TargetUserID)
	if err != nil {
		if errors.Is(err, domain.ErrNotOrganizationMember) {
			return domain.ErrMemberNotFound
		}
		return err
	}

	// An admin cannot remove an owner; only an owner may remove another owner.
	if actor.Role == domain.RoleAdmin && target.Role == domain.RoleOwner {
		return ErrForbidden
	}

	if err := uc.orgRepo.RemoveMember(ctx, in.OrganizationID, in.TargetUserID); err != nil {
		return err
	}

	uc.writeAuditLog(ctx, in.ActorUserID, domain.ActionOrgMemberRemoved, in.OrganizationID, map[string]any{
		"target_user_id": in.TargetUserID,
		"removed_role":   target.Role,
	})

	return nil
}

type AcceptInvitationInput struct {
	Token               string
	AuthenticatedUserID string
	ExpectedEmail       string
	Password            string
	IP                  string
}

type AcceptInvitationOutput struct {
	OrganizationID string `json:"organization_id"`
	UserID         string `json:"user_id"`
	Email          string `json:"email"`
	Role           string `json:"role"`
}

func (uc *OrganizationUsecase) AcceptInvitation(ctx context.Context, in AcceptInvitationInput) (*AcceptInvitationOutput, error) {
	if uc.acceptLimiter != nil && in.IP != "" {
		allowed, err := uc.acceptLimiter.Allow(ctx, in.IP)
		if err != nil {
			return nil, err
		}
		if !allowed {
			return nil, ErrRateLimited
		}
	}

	rawToken := strings.TrimSpace(in.Token)
	if rawToken == "" {
		return nil, domain.ErrInvitationNotFound
	}

	inv, err := uc.orgRepo.FindInvitationByTokenHash(ctx, hashToken(rawToken))
	if err != nil {
		return nil, err
	}
	if inv.AcceptedAt != nil {
		return nil, domain.ErrInvitationAlreadyUsed
	}
	if time.Now().UTC().After(inv.ExpiresAt) {
		return nil, domain.ErrInvitationExpired
	}

	if in.ExpectedEmail != "" && !strings.EqualFold(normalizeEmail(in.ExpectedEmail), inv.Email) {
		return nil, domain.ErrInvitationEmailMismatch
	}

	var user *domain.User
	if in.AuthenticatedUserID != "" {
		user, err = uc.userRepo.FindByID(ctx, in.AuthenticatedUserID)
		if err != nil {
			return nil, err
		}
		if !strings.EqualFold(user.Email, inv.Email) {
			return nil, domain.ErrInvitationEmailMismatch
		}

		alreadySeated, seatErr := uc.orgRepo.IsMemberOfAnyOrganization(ctx, user.ID)
		if seatErr != nil {
			return nil, seatErr
		}
		if err := uc.enforceSeatLimit(ctx, inv.OrganizationID, alreadySeated, false); err != nil {
			return nil, err
		}
	} else {
		existing, findErr := uc.userRepo.FindByEmail(ctx, inv.Email)
		if findErr != nil && !errors.Is(findErr, domain.ErrUserNotFound) {
			return nil, findErr
		}
		if existing != nil {
			// Existing users must authenticate before accepting an invitation
			// so unauthenticated callers cannot hijack an existing account.
			return nil, domain.ErrEmailAlreadyExist
		}

		if pwErrs := domain.ValidatePassword(in.Password); len(pwErrs) > 0 {
			return nil, &domain.PasswordValidationError{Errors: pwErrs}
		}

		if err := uc.enforceSeatLimit(ctx, inv.OrganizationID, false, false); err != nil {
			return nil, err
		}

		passwordHash, hashErr := bcrypt.GenerateFromPassword([]byte(in.Password), bcrypt.DefaultCost)
		if hashErr != nil {
			return nil, hashErr
		}

		user = &domain.User{
			Email:        inv.Email,
			PasswordHash: string(passwordHash),
		}
		if err := uc.userRepo.Create(ctx, user); err != nil {
			return nil, err
		}
	}

	if err := uc.orgRepo.AcceptInvitation(ctx, inv.ID, user.ID); err != nil {
		return nil, err
	}

	uc.writeAuditLog(ctx, user.ID, domain.ActionOrgMemberJoined, inv.OrganizationID, map[string]any{
		"invitation_id": inv.ID,
		"email":         user.Email,
		"role":          inv.Role,
	})

	return &AcceptInvitationOutput{
		OrganizationID: inv.OrganizationID,
		UserID:         user.ID,
		Email:          user.Email,
		Role:           inv.Role,
	}, nil
}

func (uc *OrganizationUsecase) enforceSeatLimit(ctx context.Context, orgID string, alreadySeated, includePending bool) error {
	if uc.licenseProvider == nil {
		return domain.ErrSeatLimitReached
	}
	state := uc.licenseProvider.CurrentState()
	if !state.IsValid() {
		return domain.ErrSeatLimitReached
	}
	if alreadySeated || state.MaxSeats == 0 {
		return nil
	}

	activeSeats, err := uc.orgRepo.CountDistinctMembers(ctx)
	if err != nil {
		return err
	}

	projectedSeats := activeSeats
	if includePending {
		pending, err := uc.orgRepo.CountPendingInvitations(ctx, orgID)
		if err != nil {
			return err
		}
		projectedSeats += pending
	}

	if !state.CanAddSeat(projectedSeats) {
		return domain.ErrSeatLimitReached
	}
	return nil
}
