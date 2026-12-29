package usecase_test

import (
	"context"
	"errors"
	"testing"

	"github.com/rs/zerolog"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"github.com/MohdFarhanS/sentinelix-backend/internal/domain"
	"github.com/MohdFarhanS/sentinelix-backend/internal/usecase"
)

type mockIssueBroadcaster struct{ mock.Mock }

func (m *mockIssueBroadcaster) Publish(ctx context.Context, projectID, eventType string, data interface{}) error {
	return m.Called(ctx, projectID, eventType, data).Error(0)
}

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

	uc := usecase.NewIssueUsecase(issueRepo, projectRepo, nil, orgRepo, nil, nil, zerolog.Nop())
	issue, err := uc.GetByID(context.Background(), "member-1", "issue-1")

	assert.NoError(t, err)
	assert.Equal(t, "TypeError", issue.Title)
}

func TestIssueUsecase_GetByID_NotFound(t *testing.T) {
	issueRepo := new(mockIssueRepo)
	issueRepo.On("GetByID", mock.Anything, "issue-x").Return(nil, domain.ErrIssueNotFound)

	projectRepo := new(mockProjectRepo)
	orgRepo := new(mockOrganizationRepo)

	uc := usecase.NewIssueUsecase(issueRepo, projectRepo, nil, orgRepo, nil, nil, zerolog.Nop())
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

	uc := usecase.NewIssueUsecase(issueRepo, projectRepo, eventRepo, orgRepo, nil, nil, zerolog.Nop())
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

	uc := usecase.NewIssueUsecase(issueRepo, projectRepo, eventRepo, orgRepo, nil, nil, zerolog.Nop())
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

	uc := usecase.NewIssueUsecase(issueRepo, projectRepo, nil, orgRepo, nil, nil, zerolog.Nop())
	_, err := uc.GetByID(context.Background(), "user-1", "issue-1")

	assert.ErrorIs(t, err, usecase.ErrForbidden)
}

func TestIssueUsecase_List_ProjectNotFound(t *testing.T) {
	issueRepo := new(mockIssueRepo)
	projectRepo := new(mockProjectRepo)
	orgRepo := new(mockOrganizationRepo)
	projectRepo.On("GetByID", mock.Anything, "proj-x").Return(nil, domain.ErrProjectNotFound)

	uc := usecase.NewIssueUsecase(issueRepo, projectRepo, nil, orgRepo, nil, nil, zerolog.Nop())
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

	uc := usecase.NewIssueUsecase(issueRepo, projectRepo, nil, orgRepo, nil, nil, zerolog.Nop())
	_, err := uc.List(context.Background(), usecase.ListIssuesInput{
		UserID: "user-1", ProjectID: "proj-1", Page: 1, Limit: 20,
	})

	assert.ErrorIs(t, err, usecase.ErrForbidden)
	issueRepo.AssertNotCalled(t, "List", mock.Anything, mock.Anything)
}

func TestIssueUsecase_UpdateStatus_Success_AuditsAndBroadcasts(t *testing.T) {
	issueRepo := new(mockIssueRepo)
	projectRepo := new(mockProjectRepo)
	orgRepo := new(mockOrganizationRepo)
	auditRepo := new(mockAuditLogRepo)
	broadcaster := new(mockIssueBroadcaster)

	issueRepo.On("GetByID", mock.Anything, "issue-1").Return(&domain.Issue{
		ID: "issue-1", ProjectID: "proj-1", Status: domain.IssueStatusUnresolved, Count: 7,
	}, nil)
	projectRepo.On("GetByID", mock.Anything, "proj-1").Return(&domain.Project{
		ID: "proj-1", OrganizationID: "org-1",
	}, nil)
	orgRepo.On("GetMember", mock.Anything, "org-1", "member-1").Return(&domain.OrganizationMember{
		OrganizationID: "org-1", UserID: "member-1", Role: domain.RoleMember,
	}, nil)
	issueRepo.On("UpdateStatus", mock.Anything, "issue-1", domain.IssueStatusResolved).Return(&domain.Issue{
		ID: "issue-1", ProjectID: "proj-1", Status: domain.IssueStatusResolved, Count: 7,
	}, nil)
	auditRepo.On("Create", mock.Anything, mock.MatchedBy(func(log *domain.AuditLog) bool {
		return log.Action == domain.ActionIssueStatusUpdated &&
			log.ResourceType == domain.ResourceTypeIssue &&
			log.ResourceID == "issue-1" &&
			log.Metadata["previous_status"] == domain.IssueStatusUnresolved &&
			log.Metadata["new_status"] == domain.IssueStatusResolved
	})).Return(nil)
	broadcaster.On("Publish", mock.Anything, "proj-1", "issue.updated", mock.MatchedBy(func(d interface{}) bool {
		m, ok := d.(map[string]any)
		return ok && m["id"] == "issue-1" && m["status"] == domain.IssueStatusResolved && m["count"] == 7
	})).Return(nil)

	uc := usecase.NewIssueUsecase(issueRepo, projectRepo, nil, orgRepo, auditRepo, broadcaster, zerolog.Nop())
	updated, err := uc.UpdateStatus(context.Background(), usecase.UpdateIssueStatusInput{
		UserID:  "member-1",
		IssueID: "issue-1",
		Status:  " RESOLVED ",
	})

	require.NoError(t, err)
	assert.Equal(t, domain.IssueStatusResolved, updated.Status)
	auditRepo.AssertExpectations(t)
	broadcaster.AssertExpectations(t)
}

func TestIssueUsecase_UpdateStatus_InvalidStatusAndForbidden(t *testing.T) {
	t.Run("invalid status rejected", func(t *testing.T) {
		issueRepo := new(mockIssueRepo)
		projectRepo := new(mockProjectRepo)
		orgRepo := new(mockOrganizationRepo)

		issueRepo.On("GetByID", mock.Anything, "issue-1").Return(&domain.Issue{
			ID: "issue-1", ProjectID: "proj-1", Status: domain.IssueStatusUnresolved,
		}, nil)
		projectRepo.On("GetByID", mock.Anything, "proj-1").Return(&domain.Project{
			ID: "proj-1", OrganizationID: "org-1",
		}, nil)
		orgRepo.On("GetMember", mock.Anything, "org-1", "member-1").Return(&domain.OrganizationMember{
			OrganizationID: "org-1", UserID: "member-1", Role: domain.RoleMember,
		}, nil)

		uc := usecase.NewIssueUsecase(issueRepo, projectRepo, nil, orgRepo, nil, nil, zerolog.Nop())
		_, err := uc.UpdateStatus(context.Background(), usecase.UpdateIssueStatusInput{
			UserID:  "member-1",
			IssueID: "issue-1",
			Status:  "closed",
		})
		assert.ErrorIs(t, err, domain.ErrInvalidIssueStatus)
		issueRepo.AssertNotCalled(t, "UpdateStatus", mock.Anything, mock.Anything, mock.Anything)
	})

	t.Run("cross-org caller forbidden", func(t *testing.T) {
		issueRepo := new(mockIssueRepo)
		projectRepo := new(mockProjectRepo)
		orgRepo := new(mockOrganizationRepo)

		issueRepo.On("GetByID", mock.Anything, "issue-1").Return(&domain.Issue{
			ID: "issue-1", ProjectID: "proj-1",
		}, nil)
		projectRepo.On("GetByID", mock.Anything, "proj-1").Return(&domain.Project{
			ID: "proj-1", OrganizationID: "org-other",
		}, nil)
		orgRepo.On("GetMember", mock.Anything, "org-other", "outsider").Return(nil, domain.ErrNotOrganizationMember)

		uc := usecase.NewIssueUsecase(issueRepo, projectRepo, nil, orgRepo, nil, nil, zerolog.Nop())
		_, err := uc.UpdateStatus(context.Background(), usecase.UpdateIssueStatusInput{
			UserID:  "outsider",
			IssueID: "issue-1",
			Status:  domain.IssueStatusIgnored,
		})
		assert.ErrorIs(t, err, usecase.ErrForbidden)
		issueRepo.AssertNotCalled(t, "UpdateStatus", mock.Anything, mock.Anything, mock.Anything)
	})

	t.Run("broadcast error does not fail update", func(t *testing.T) {
		issueRepo := new(mockIssueRepo)
		projectRepo := new(mockProjectRepo)
		orgRepo := new(mockOrganizationRepo)
		broadcaster := new(mockIssueBroadcaster)

		issueRepo.On("GetByID", mock.Anything, "issue-1").Return(&domain.Issue{
			ID: "issue-1", ProjectID: "proj-1", Status: domain.IssueStatusUnresolved,
		}, nil)
		projectRepo.On("GetByID", mock.Anything, "proj-1").Return(&domain.Project{
			ID: "proj-1", OrganizationID: "org-1",
		}, nil)
		orgRepo.On("GetMember", mock.Anything, "org-1", "member-1").Return(&domain.OrganizationMember{
			OrganizationID: "org-1", UserID: "member-1", Role: domain.RoleMember,
		}, nil)
		issueRepo.On("UpdateStatus", mock.Anything, "issue-1", domain.IssueStatusIgnored).Return(&domain.Issue{
			ID: "issue-1", ProjectID: "proj-1", Status: domain.IssueStatusIgnored,
		}, nil)
		broadcaster.On("Publish", mock.Anything, "proj-1", "issue.updated", mock.Anything).Return(errors.New("redis down"))

		uc := usecase.NewIssueUsecase(issueRepo, projectRepo, nil, orgRepo, nil, broadcaster, zerolog.Nop())
		updated, err := uc.UpdateStatus(context.Background(), usecase.UpdateIssueStatusInput{
			UserID:  "member-1",
			IssueID: "issue-1",
			Status:  domain.IssueStatusIgnored,
		})
		require.NoError(t, err)
		assert.Equal(t, domain.IssueStatusIgnored, updated.Status)
	})
}
