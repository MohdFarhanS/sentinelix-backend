package usecase_test

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"

	"github.com/MohdFarhanS/sentinelix-backend/internal/domain"
	"github.com/MohdFarhanS/sentinelix-backend/internal/usecase"
)

func TestIssueUsecase_GetByID_Success_MemberAllowed(t *testing.T) {
	issueRepo := new(mockIssueRepo)
	issueRepo.On("GetByID", mock.Anything, "issue-1").Return(&domain.Issue{
		ID: "issue-1", ProjectID: "proj-1", Title: "TypeError",
	}, nil)

	projectRepo := new(mockProjectRepo)
	projectRepo.On("GetByID", mock.Anything, "proj-1").Return(&domain.Project{
		ID: "proj-1", OrganizationID: "org-1",
	}, nil)

	orgRepo := new(mockOrganizationRepo)
	orgRepo.On("GetMember", mock.Anything, "org-1", "member-1").Return(&domain.OrganizationMember{
		OrganizationID: "org-1", UserID: "member-1", Role: domain.RoleMember,
	}, nil)

	uc := usecase.NewIssueUsecase(issueRepo, projectRepo, nil, orgRepo)
	issue, err := uc.GetByID(context.Background(), "member-1", "issue-1")

	assert.NoError(t, err)
	assert.Equal(t, "TypeError", issue.Title)
}

func TestIssueUsecase_GetByID_NotFound(t *testing.T) {
	issueRepo := new(mockIssueRepo)
	issueRepo.On("GetByID", mock.Anything, "issue-x").Return(nil, domain.ErrIssueNotFound)

	projectRepo := new(mockProjectRepo)
	orgRepo := new(mockOrganizationRepo)

	uc := usecase.NewIssueUsecase(issueRepo, projectRepo, nil, orgRepo)
	_, err := uc.GetByID(context.Background(), "user-1", "issue-x")

	assert.ErrorIs(t, err, domain.ErrIssueNotFound)
	projectRepo.AssertNotCalled(t, "GetByID", mock.Anything, mock.Anything)
}

func TestIssueUsecase_ListEvents_Success(t *testing.T) {
	issueRepo := new(mockIssueRepo)
	issueRepo.On("GetByID", mock.Anything, "issue-1").Return(&domain.Issue{
		ID: "issue-1", ProjectID: "proj-1",
	}, nil)

	projectRepo := new(mockProjectRepo)
	projectRepo.On("GetByID", mock.Anything, "proj-1").Return(&domain.Project{
		ID: "proj-1", OrganizationID: "org-1",
	}, nil)

	orgRepo := new(mockOrganizationRepo)
	orgRepo.On("GetMember", mock.Anything, "org-1", "user-1").Return(&domain.OrganizationMember{
		OrganizationID: "org-1", UserID: "user-1", Role: domain.RoleMember,
	}, nil)

	eventRepo := new(mockEventRepo)
	eventRepo.On("ListByIssueID", mock.Anything, "issue-1", 50).Return([]*domain.Event{
		{ID: "event-1", IssueID: "issue-1"},
	}, nil)

	uc := usecase.NewIssueUsecase(issueRepo, projectRepo, eventRepo, orgRepo)
	events, err := uc.ListEvents(context.Background(), usecase.ListEventsInput{
		UserID: "user-1", IssueID: "issue-1", Limit: 50,
	})

	assert.NoError(t, err)
	assert.Len(t, events, 1)
}

func TestIssueUsecase_ListEvents_CrossOrgForbidden(t *testing.T) {
	issueRepo := new(mockIssueRepo)
	issueRepo.On("GetByID", mock.Anything, "issue-1").Return(&domain.Issue{
		ID: "issue-1", ProjectID: "proj-1",
	}, nil)

	projectRepo := new(mockProjectRepo)
	projectRepo.On("GetByID", mock.Anything, "proj-1").Return(&domain.Project{
		ID: "proj-1", OrganizationID: "org-other",
	}, nil)

	orgRepo := new(mockOrganizationRepo)
	orgRepo.On("GetMember", mock.Anything, "org-other", "user-1").Return(nil, domain.ErrNotOrganizationMember)

	eventRepo := new(mockEventRepo)

	uc := usecase.NewIssueUsecase(issueRepo, projectRepo, eventRepo, orgRepo)
	_, err := uc.ListEvents(context.Background(), usecase.ListEventsInput{
		UserID: "user-1", IssueID: "issue-1", Limit: 50,
	})

	assert.ErrorIs(t, err, usecase.ErrForbidden)
	eventRepo.AssertNotCalled(t, "ListByIssueID", mock.Anything, mock.Anything, mock.Anything)
}

func TestIssueUsecase_GetByID_Forbidden(t *testing.T) {
	issueRepo := new(mockIssueRepo)
	issueRepo.On("GetByID", mock.Anything, "issue-1").Return(&domain.Issue{
		ID: "issue-1", ProjectID: "proj-1",
	}, nil)

	projectRepo := new(mockProjectRepo)
	projectRepo.On("GetByID", mock.Anything, "proj-1").Return(&domain.Project{
		ID: "proj-1", OrganizationID: "org-other",
	}, nil)

	orgRepo := new(mockOrganizationRepo)
	orgRepo.On("GetMember", mock.Anything, "org-other", "user-1").Return(nil, domain.ErrNotOrganizationMember)

	uc := usecase.NewIssueUsecase(issueRepo, projectRepo, nil, orgRepo)
	_, err := uc.GetByID(context.Background(), "user-1", "issue-1")

	assert.ErrorIs(t, err, usecase.ErrForbidden)
}

func TestIssueUsecase_List_ProjectNotFound(t *testing.T) {
	issueRepo := new(mockIssueRepo)
	projectRepo := new(mockProjectRepo)
	orgRepo := new(mockOrganizationRepo)
	projectRepo.On("GetByID", mock.Anything, "proj-x").Return(nil, domain.ErrProjectNotFound)

	uc := usecase.NewIssueUsecase(issueRepo, projectRepo, nil, orgRepo)
	_, err := uc.List(context.Background(), usecase.ListIssuesInput{
		UserID: "user-1", ProjectID: "proj-x", Page: 1, Limit: 20,
	})

	assert.ErrorIs(t, err, domain.ErrProjectNotFound)
	issueRepo.AssertNotCalled(t, "List", mock.Anything, mock.Anything)
}

func TestIssueUsecase_List_Forbidden(t *testing.T) {
	issueRepo := new(mockIssueRepo)
	projectRepo := new(mockProjectRepo)
	orgRepo := new(mockOrganizationRepo)
	projectRepo.On("GetByID", mock.Anything, "proj-1").Return(&domain.Project{
		ID: "proj-1", OrganizationID: "org-other",
	}, nil)
	orgRepo.On("GetMember", mock.Anything, "org-other", "user-1").Return(nil, domain.ErrNotOrganizationMember)

	uc := usecase.NewIssueUsecase(issueRepo, projectRepo, nil, orgRepo)
	_, err := uc.List(context.Background(), usecase.ListIssuesInput{
		UserID: "user-1", ProjectID: "proj-1", Page: 1, Limit: 20,
	})

	assert.ErrorIs(t, err, usecase.ErrForbidden)
	issueRepo.AssertNotCalled(t, "List", mock.Anything, mock.Anything)
}
