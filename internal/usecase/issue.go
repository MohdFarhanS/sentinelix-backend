package usecase

import (
	"context"
	"errors"
	"strings"

	"github.com/rs/zerolog"

	"github.com/MohdFarhanS/sentinelix-backend/internal/domain"
)

// ErrForbidden is returned when a resource exists (or an organization does not
// grant membership/role) and the authenticated user lacks permission.
var ErrForbidden = errors.New("access forbidden: insufficient permissions")

// IssueBroadcaster publishes realtime issue updates to connected WebSocket clients.
// Satisfied by *redisrepo.Broadcaster.
type IssueBroadcaster interface {
	Publish(ctx context.Context, projectID, eventType string, data interface{}) error
}

type IssueUsecase struct {
	issueRepo    domain.IssueRepository
	projectRepo  domain.ProjectRepository
	eventRepo    domain.EventRepository
	orgRepo      OrgMembershipChecker
	auditLogRepo domain.AuditLogRepository
	broadcaster  IssueBroadcaster
	logger       zerolog.Logger
}

func NewIssueUsecase(
	issueRepo domain.IssueRepository,
	projectRepo domain.ProjectRepository,
	eventRepo domain.EventRepository,
	orgRepo OrgMembershipChecker,
	auditLogRepo domain.AuditLogRepository,
	broadcaster IssueBroadcaster,
	logger zerolog.Logger,
) *IssueUsecase {
	return &IssueUsecase{
		issueRepo:    issueRepo,
		projectRepo:  projectRepo,
		eventRepo:    eventRepo,
		orgRepo:      orgRepo,
		auditLogRepo: auditLogRepo,
		broadcaster:  broadcaster,
		logger:       logger,
	}
}

type ListIssuesInput struct {
	UserID    string
	ProjectID string
	Status    string
	Page      int
	Limit     int
}

func (uc *IssueUsecase) List(ctx context.Context, in ListIssuesInput) (*domain.IssueListResult, error) {
	if _, _, err := AuthorizeProjectRole(ctx, uc.projectRepo, uc.orgRepo, in.UserID, in.ProjectID, domain.RoleMember); err != nil {
		return nil, err
	}

	return uc.issueRepo.List(ctx, domain.IssueFilter{
		ProjectID: in.ProjectID,
		Status:    in.Status,
		Page:      in.Page,
		Limit:     in.Limit,
	})
}

func (uc *IssueUsecase) getOwnedIssue(ctx context.Context, userID, issueID string) (*domain.Issue, error) {
	issue, err := uc.issueRepo.GetByID(ctx, issueID)
	if err != nil {
		return nil, err
	}

	if _, _, err := AuthorizeProjectRole(ctx, uc.projectRepo, uc.orgRepo, userID, issue.ProjectID, domain.RoleMember); err != nil {
		return nil, err
	}

	return issue, nil
}

func (uc *IssueUsecase) GetByID(ctx context.Context, userID, IssueID string) (*domain.Issue, error) {
	return uc.getOwnedIssue(ctx, userID, IssueID)
}

type UpdateIssueStatusInput struct {
	UserID  string
	IssueID string
	Status  string
}

// UpdateStatus changes an issue's triage state (unresolved, resolved, ignored),
// writes an audit log entry, and broadcasts an issue.updated WebSocket event.
// Allowed for member, admin, and owner roles within the issue's organization.
func (uc *IssueUsecase) UpdateStatus(ctx context.Context, in UpdateIssueStatusInput) (*domain.Issue, error) {
	issue, err := uc.getOwnedIssue(ctx, in.UserID, in.IssueID)
	if err != nil {
		return nil, err
	}

	status := strings.ToLower(strings.TrimSpace(in.Status))
	if !domain.IsValidIssueStatus(status) {
		return nil, domain.ErrInvalidIssueStatus
	}

	previousStatus := issue.Status
	updated, err := uc.issueRepo.UpdateStatus(ctx, issue.ID, status)
	if err != nil {
		return nil, err
	}

	if uc.auditLogRepo != nil {
		actorID := in.UserID
		if auditErr := uc.auditLogRepo.Create(ctx, &domain.AuditLog{
			ActorUserID:  &actorID,
			Action:       domain.ActionIssueStatusUpdated,
			ResourceType: domain.ResourceTypeIssue,
			ResourceID:   updated.ID,
			Metadata: map[string]any{
				"project_id":      updated.ProjectID,
				"previous_status": previousStatus,
				"new_status":      updated.Status,
			},
		}); auditErr != nil {
			uc.logger.Error().
				Err(auditErr).
				Str("issue_id", updated.ID).
				Msg("failed to write issue status audit log")
		}
	}

	if uc.broadcaster != nil {
		payload := map[string]any{
			"id":     updated.ID,
			"status": updated.Status,
			"count":  updated.Count,
		}
		if pubErr := uc.broadcaster.Publish(ctx, updated.ProjectID, "issue.updated", payload); pubErr != nil {
			uc.logger.Error().
				Err(pubErr).
				Str("issue_id", updated.ID).
				Str("project_id", updated.ProjectID).
				Msg("failed to broadcast issue status update")
		}
	}

	return updated, nil
}

type ListEventsInput struct {
	UserID  string
	IssueID string
	Limit   int
}

func (uc *IssueUsecase) ListEvents(ctx context.Context, in ListEventsInput) ([]*domain.Event, error) {
	if _, err := uc.getOwnedIssue(ctx, in.UserID, in.IssueID); err != nil {
		return nil, err
	}

	limit := in.Limit
	if limit <= 0 || limit > 50 {
		limit = 50
	}

	return uc.eventRepo.ListByIssueID(ctx, in.IssueID, limit)
}
