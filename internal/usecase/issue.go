package usecase

import (
	"context"
	"errors"

	"github.com/MohdFarhanS/sentinelix-backend/internal/domain"
)

// ErrForbidden is returned when a resource exists (or an organization does not
// grant membership/role) and the authenticated user lacks permission.
var ErrForbidden = errors.New("access forbidden: insufficient permissions")

type IssueUsecase struct {
	issueRepo   domain.IssueRepository
	projectRepo domain.ProjectRepository
	eventRepo   domain.EventRepository
	orgRepo     OrgMembershipChecker
}

func NewIssueUsecase(
	issueRepo domain.IssueRepository,
	projectRepo domain.ProjectRepository,
	eventRepo domain.EventRepository,
	orgRepo OrgMembershipChecker,
) *IssueUsecase {
	return &IssueUsecase{
		issueRepo:   issueRepo,
		projectRepo: projectRepo,
		eventRepo:   eventRepo,
		orgRepo:     orgRepo,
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
