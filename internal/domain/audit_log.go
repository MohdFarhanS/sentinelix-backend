package domain

import (
	"context"
	"time"
)

// Action — daftar tertutup, single source of truth. Usecase HARUS pakai
// constant ini, bukan string literal — cegah typo yang lolos compile
// tapi rusak di runtime.
const (
	ActionAlertRuleCreated     = "alert_rule.created"
	ActionAlertRuleUpdated     = "alert_rule.updated"
	ActionAlertRuleDeleted     = "alert_rule.deleted"
	ActionProjectAPIKeyCreated = "project.api_key_created"
	ActionProjectDeleted       = "project.deleted"
	ActionOrgCreated           = "organization.created"
	ActionOrgMemberInvited     = "organization.member_invited"
	ActionOrgInvitationRevoked = "organization.invitation_revoked"
	ActionOrgMemberJoined      = "organization.member_joined"
	ActionOrgMemberRoleUpdated = "organization.member_role_updated"
	ActionOrgMemberRemoved     = "organization.member_removed"
)

// ResourceType — sama alasannya seperti Action di atas.
const (
	ResourceTypeAlertRule    = "alert-rule"
	ResourceTypeProject      = "project"
	ResourceTypeOrganization = "organization"
)

type AuditLog struct {
	ID				string
	ActorUserID		*string
	Action			string
	ResourceType	string
	ResourceID		string
	Metadata		map[string]any
	CreatedAt		time.Time
}

type AuditLogRepository interface {
	Create(ctx context.Context, log *AuditLog) error
}