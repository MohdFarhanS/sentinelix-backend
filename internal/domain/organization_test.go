package domain_test

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/MohdFarhanS/sentinelix-backend/internal/domain"
)

func TestOrganizationRoleHelpers(t *testing.T) {
	assert.True(t, domain.IsValidRole(domain.RoleOwner))
	assert.True(t, domain.IsValidRole(domain.RoleAdmin))
	assert.True(t, domain.IsValidRole(domain.RoleMember))
	assert.False(t, domain.IsValidRole("superadmin"))
	assert.False(t, domain.IsValidRole(""))

	assert.False(t, domain.IsValidInviteRole(domain.RoleOwner))
	assert.True(t, domain.IsValidInviteRole(domain.RoleAdmin))
	assert.True(t, domain.IsValidInviteRole(domain.RoleMember))
	assert.False(t, domain.IsValidInviteRole("viewer"))

	assert.True(t, domain.RoleHasMinimum(domain.RoleOwner, domain.RoleOwner))
	assert.True(t, domain.RoleHasMinimum(domain.RoleOwner, domain.RoleAdmin))
	assert.True(t, domain.RoleHasMinimum(domain.RoleOwner, domain.RoleMember))

	assert.False(t, domain.RoleHasMinimum(domain.RoleAdmin, domain.RoleOwner))
	assert.True(t, domain.RoleHasMinimum(domain.RoleAdmin, domain.RoleAdmin))
	assert.True(t, domain.RoleHasMinimum(domain.RoleAdmin, domain.RoleMember))

	assert.False(t, domain.RoleHasMinimum(domain.RoleMember, domain.RoleOwner))
	assert.False(t, domain.RoleHasMinimum(domain.RoleMember, domain.RoleAdmin))
	assert.True(t, domain.RoleHasMinimum(domain.RoleMember, domain.RoleMember))

	assert.False(t, domain.RoleHasMinimum("", domain.RoleMember))
	assert.False(t, domain.RoleHasMinimum(domain.RoleOwner, "invalid"))
}
