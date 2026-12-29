package domain

import (
	"context"
	"errors"
	"time"
)

// Organization RBAC roles in ascending privilege order: member < admin < owner.
const (
	RoleOwner  = "owner"
	RoleAdmin  = "admin"
	RoleMember = "member"
)

var (
	ErrOrganizationNotFound     = errors.New("organization not found")
	ErrOrganizationNameRequired = errors.New("organization name is required")
	ErrNotOrganizationMember    = errors.New("user is not a member of this organization")
	ErrMemberNotFound           = errors.New("organization member not found")
	ErrAlreadyMember            = errors.New("user is already a member of this organization")
	ErrCannotRemoveLastOwner    = errors.New("cannot remove the last owner of an organization")
	ErrCannotDemoteLastOwner    = errors.New("cannot demote the last owner of an organization")
	ErrInvalidRole              = errors.New("invalid organization role")
	ErrInvitationNotFound       = errors.New("invitation not found")
	ErrInvitationExpired        = errors.New("invitation has expired")
	ErrInvitationAlreadyUsed    = errors.New("invitation has already been accepted")
	ErrInvitationEmailMismatch  = errors.New("authenticated user email does not match invitation")
	ErrSeatLimitReached         = errors.New("license seat limit reached")
	ErrInvalidEmail             = errors.New("invalid email address")
)

// RoleRank maps each valid RBAC role to its privilege level.
func RoleRank(role string) int {
	switch role {
	case RoleMember:
		return 1
	case RoleAdmin:
		return 2
	case RoleOwner:
		return 3
	default:
		return 0
	}
}

// IsValidRole reports whether role is one of owner, admin, or member.
func IsValidRole(role string) bool {
	return RoleRank(role) > 0
}

// IsValidInviteRole reports whether role may be granted via an invitation (admin or member).
func IsValidInviteRole(role string) bool {
	return role == RoleAdmin || role == RoleMember
}

// RoleHasMinimum reports whether role meets or exceeds minRole in the RBAC hierarchy.
func RoleHasMinimum(role, minRole string) bool {
	r := RoleRank(role)
	m := RoleRank(minRole)
	return r > 0 && m > 0 && r >= m
}

type Organization struct {
	ID        string
	Name      string
	Slug      string
	Role      string // Populated on ListByUserID to reflect caller's membership role.
	CreatedAt time.Time
}

type OrganizationMember struct {
	OrganizationID string
	UserID         string
	Email          string
	Role           string
	CreatedAt      time.Time
}

type OrganizationInvitation struct {
	ID             string
	OrganizationID string
	Email          string
	Role           string
	TokenHash      string
	InvitedBy      *string
	ExpiresAt      time.Time
	AcceptedAt     *time.Time
	CreatedAt      time.Time
}

type OrganizationRepository interface {
	CreateWithOwner(ctx context.Context, org *Organization, ownerUserID string) error
	GetByID(ctx context.Context, id string) (*Organization, error)
	ListByUserID(ctx context.Context, userID string) ([]*Organization, error)

	GetMember(ctx context.Context, orgID, userID string) (*OrganizationMember, error)
	ListMembers(ctx context.Context, orgID string) ([]*OrganizationMember, error)
	AddMember(ctx context.Context, orgID, userID, role string) error
	UpdateMemberRole(ctx context.Context, orgID, userID, role string) error
	RemoveMember(ctx context.Context, orgID, userID string) error
	CountMembers(ctx context.Context, orgID string) (int, error)
	CountDistinctMembers(ctx context.Context) (int, error)
	IsMemberOfAnyOrganization(ctx context.Context, userID string) (bool, error)

	CreateInvitation(ctx context.Context, inv *OrganizationInvitation) error
	FindInvitationByTokenHash(ctx context.Context, tokenHash string) (*OrganizationInvitation, error)
	ListPendingInvitations(ctx context.Context, orgID string) ([]*OrganizationInvitation, error)
	CountPendingInvitations(ctx context.Context, orgID string) (int, error)
	DeleteInvitation(ctx context.Context, orgID, invitationID string) error
	AcceptInvitation(ctx context.Context, invitationID, userID string) error
}
