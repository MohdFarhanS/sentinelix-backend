package domain

import (
	"context"
	"time"
)

// Action — daftar tertutup, single source of truth. Usecase HARUS pakai
// constant ini, bukan string literal — cegah typo yang lolos compile
// tapi rusak di runtime.
const (
	ActionAlertRuleCreated       = "alert_rule.created"
	ActionAlertRuleUpdated       = "alert_rule.updated"
	ActionAlertRuleDeleted       = "alert_rule.deleted"
	ActionProjectAPIKeyCreated   = "project.api_key_created"
	ActionProjectKeyRotated      = "project.key_rotated"
	ActionProjectDeleted         = "project.deleted"
	ActionIssueStatusUpdated     = "issue.status_updated"
	ActionOrgCreated             = "organization.created"
	ActionOrgMemberInvited       = "organization.member_invited"
	ActionOrgInvitationRevoked   = "organization.invitation_revoked"
	ActionOrgMemberJoined        = "organization.member_joined"
	ActionOrgMemberRoleUpdated   = "organization.member_role_updated"
	ActionOrgMemberRemoved       = "organization.member_removed"
	ActionPasswordResetRequested = "auth.password_reset_requested"
	ActionPasswordResetCompleted = "auth.password_reset_completed"
)

// ResourceType — sama alasannya seperti Action di atas.
const (
	ResourceTypeAlertRule    = "alert-rule"
	ResourceTypeProject      = "project"
	ResourceTypeIssue        = "issue"
	ResourceTypeOrganization = "organization"
	ResourceTypeUser         = "user"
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