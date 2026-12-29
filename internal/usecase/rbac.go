package usecase

import (
	"context"
	"errors"

	"github.com/MohdFarhanS/sentinelix-backend/internal/domain"
)

// OrgMembershipChecker abstracts organization membership lookup for RBAC guards.
// Satisfied by domain.OrganizationRepository.
type OrgMembershipChecker interface {
	GetMember(ctx context.Context, orgID, userID string) (*domain.OrganizationMember, error)
}

// AuthorizeOrgRole verifies that userID is a member of orgID and holds at least
// minRole in the RBAC hierarchy (member < admin < owner).
// Both non-membership and insufficient privileges return ErrForbidden to prevent
// cross-organization IDOR / existence disclosure.
func AuthorizeOrgRole(
	ctx context.Context,
	checker OrgMembershipChecker,
	orgID, userID, minRole string,
) (*domain.OrganizationMember, error) {
	if checker == nil || orgID == "" || userID == "" {
		return nil, ErrForbidden
	}

	member, err := checker.GetMember(ctx, orgID, userID)
	if err != nil {
		if errors.Is(err, domain.ErrNotOrganizationMember) || errors.Is(err, domain.ErrOrganizationNotFound) {
			return nil, ErrForbidden
		}
		return nil, err
	}

	if !domain.RoleHasMinimum(member.Role, minRole) {
		return nil, ErrForbidden
	}

	return member, nil
}

// AuthorizeProjectRole fetches projectID and verifies that userID belongs to
// the project's organization with at least minRole.
func AuthorizeProjectRole(
	ctx context.Context,
	projectRepo domain.ProjectRepository,
	checker OrgMembershipChecker,
	userID, projectID, minRole string,
) (*domain.Project, *domain.OrganizationMember, error) {
	project, err := projectRepo.GetByID(ctx, projectID)
	if err != nil {
		return nil, nil, err
	}

	member, err := AuthorizeOrgRole(ctx, checker, project.OrganizationID, userID, minRole)
	if err != nil {
		return nil, nil, err
	}

	return project, member, nil
}
