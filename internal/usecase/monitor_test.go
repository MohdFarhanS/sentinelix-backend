package usecase_test

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"

	"github.com/MohdFarhanS/sentinelix-backend/internal/domain"
	"github.com/MohdFarhanS/sentinelix-backend/internal/usecase"
)

type mockMonitorSyncPublisher struct {
	mock.Mock
}

func (m *mockMonitorSyncPublisher) Publish(ctx context.Context, projectID, eventType string, data interface{}) error {
	args := m.Called(ctx, projectID, eventType, data)
	return args.Error(0)
}

func TestMonitorUsecase_Create_Success(t *testing.T) {
	monitorRepo := new(mockMonitorRepo)
	checkRepo := new(mockMonitorCheckRepo)
	projectRepo := new(mockProjectRepo)
	orgRepo := new(mockOrganizationRepo)
	publisher := new(mockMonitorSyncPublisher)

	projectRepo.On("GetByID", mock.Anything, "proj-1").Return(&domain.Project{ID: "proj-1", OrganizationID: "org-1"}, nil)
	stubOrgRole(orgRepo, "org-1", "member-1", domain.RoleMember)
	monitorRepo.On("Create", mock.Anything, mock.AnythingOfType("*domain.Monitor")).Return(nil)
	publisher.On("Publish", mock.Anything, "", domain.MonitorSyncCreated, mock.Anything).Return(nil)

	uc := usecase.NewMonitorUsecase(monitorRepo, checkRepo, projectRepo, orgRepo, publisher)
	monitor, err := uc.Create(context.Background(), usecase.CreateMonitorInput{
		UserID:           "member-1",
		ProjectID:        "proj-1",
		URL:              "https://example.com/health",
		IntervalSec:      60,
		Channel:          domain.ChannelEmail,
		ChannelTarget:    "a@b.com",
		FailureThreshold: 3,
	})

	assert.NoError(t, err)
	assert.Equal(t, "monitor-generated-id", monitor.ID)
	publisher.AssertCalled(t, "Publish", mock.Anything, "", domain.MonitorSyncCreated, mock.Anything)
}

func TestMonitorUsecase_Create_ProjectNotFound(t *testing.T) {
	monitorRepo := new(mockMonitorRepo)
	checkRepo := new(mockMonitorCheckRepo)
	projectRepo := new(mockProjectRepo)
	orgRepo := new(mockOrganizationRepo)
	publisher := new(mockMonitorSyncPublisher)

	projectRepo.On("GetByID", mock.Anything, "proj-x").Return(nil, domain.ErrProjectNotFound)

	uc := usecase.NewMonitorUsecase(monitorRepo, checkRepo, projectRepo, orgRepo, publisher)
	_, err := uc.Create(context.Background(), usecase.CreateMonitorInput{UserID: "user-1", ProjectID: "proj-x"})

	assert.ErrorIs(t, err, domain.ErrProjectNotFound)
	monitorRepo.AssertNotCalled(t, "Create", mock.Anything, mock.Anything)
}

func TestMonitorUsecase_Create_CrossOrgForbidden(t *testing.T) {
	monitorRepo := new(mockMonitorRepo)
	checkRepo := new(mockMonitorCheckRepo)
	projectRepo := new(mockProjectRepo)
	orgRepo := new(mockOrganizationRepo)
	publisher := new(mockMonitorSyncPublisher)

	projectRepo.On("GetByID", mock.Anything, "proj-1").Return(&domain.Project{ID: "proj-1", OrganizationID: "org-other"}, nil)
	orgRepo.On("GetMember", mock.Anything, "org-other", "user-1").Return(nil, domain.ErrNotOrganizationMember)

	uc := usecase.NewMonitorUsecase(monitorRepo, checkRepo, projectRepo, orgRepo, publisher)
	_, err := uc.Create(context.Background(), usecase.CreateMonitorInput{UserID: "user-1", ProjectID: "proj-1"})

	assert.ErrorIs(t, err, usecase.ErrForbidden)
	monitorRepo.AssertNotCalled(t, "Create", mock.Anything, mock.Anything)
}

func TestMonitorUsecase_Create_ValidationError_InvalidURL(t *testing.T) {
	monitorRepo := new(mockMonitorRepo)
	checkRepo := new(mockMonitorCheckRepo)
	projectRepo := new(mockProjectRepo)
	orgRepo := new(mockOrganizationRepo)
	publisher := new(mockMonitorSyncPublisher)

	projectRepo.On("GetByID", mock.Anything, "proj-1").Return(&domain.Project{ID: "proj-1", OrganizationID: "org-1"}, nil)
	stubOrgRole(orgRepo, "org-1", "user-1", domain.RoleOwner)

	uc := usecase.NewMonitorUsecase(monitorRepo, checkRepo, projectRepo, orgRepo, publisher)
	_, err := uc.Create(context.Background(), usecase.CreateMonitorInput{
		UserID:           "user-1",
		ProjectID:        "proj-1",
		URL:              "/health",
		IntervalSec:      60,
		Channel:          domain.ChannelEmail,
		ChannelTarget:    "a@b.com",
		FailureThreshold: 3,
	})

	assert.ErrorIs(t, err, domain.ErrMonitorURLInvalid)
	monitorRepo.AssertNotCalled(t, "Create", mock.Anything, mock.Anything)
}

func TestMonitorUsecase_List_Forbidden(t *testing.T) {
	monitorRepo := new(mockMonitorRepo)
	checkRepo := new(mockMonitorCheckRepo)
	projectRepo := new(mockProjectRepo)
	orgRepo := new(mockOrganizationRepo)
	publisher := new(mockMonitorSyncPublisher)

	projectRepo.On("GetByID", mock.Anything, "proj-1").Return(&domain.Project{ID: "proj-1", OrganizationID: "org-other"}, nil)
	orgRepo.On("GetMember", mock.Anything, "org-other", "user-1").Return(nil, domain.ErrNotOrganizationMember)

	uc := usecase.NewMonitorUsecase(monitorRepo, checkRepo, projectRepo, orgRepo, publisher)
	_, err := uc.List(context.Background(), usecase.ListMonitorsInput{UserID: "user-1", ProjectID: "proj-1"})

	assert.ErrorIs(t, err, usecase.ErrForbidden)
}

func TestMonitorUsecase_GetByID_NotFound(t *testing.T) {
	monitorRepo := new(mockMonitorRepo)
	checkRepo := new(mockMonitorCheckRepo)
	projectRepo := new(mockProjectRepo)
	orgRepo := new(mockOrganizationRepo)
	publisher := new(mockMonitorSyncPublisher)

	monitorRepo.On("GetByID", mock.Anything, "mon-x").Return(nil, domain.ErrMonitorNotFound)

	uc := usecase.NewMonitorUsecase(monitorRepo, checkRepo, projectRepo, orgRepo, publisher)
	_, err := uc.GetByID(context.Background(), "user-1", "mon-x")

	assert.ErrorIs(t, err, domain.ErrMonitorNotFound)
}

func TestMonitorUsecase_Update_PartialFields_OnlyChangesGiven(t *testing.T) {
	monitorRepo := new(mockMonitorRepo)
	checkRepo := new(mockMonitorCheckRepo)
	projectRepo := new(mockProjectRepo)
	orgRepo := new(mockOrganizationRepo)
	publisher := new(mockMonitorSyncPublisher)

	existing := &domain.Monitor{
		ID: "mon-1", ProjectID: "proj-1", URL: "https://old.example.com",
		IntervalSec: 60, Channel: domain.ChannelEmail, ChannelTarget: "old@email.com",
		FailureThreshold: 3, Status: domain.MonitorStatusUp,
	}

	monitorRepo.On("GetByID", mock.Anything, "mon-1").Return(existing, nil)
	projectRepo.On("GetByID", mock.Anything, "proj-1").Return(&domain.Project{ID: "proj-1", OrganizationID: "org-1"}, nil)
	stubOrgRole(orgRepo, "org-1", "member-1", domain.RoleMember)
	monitorRepo.On("Update", mock.Anything, mock.AnythingOfType("*domain.Monitor")).Return(nil)
	publisher.On("Publish", mock.Anything, "", domain.MonitorSyncUpdated, mock.Anything).Return(nil)

	newInterval := 120
	uc := usecase.NewMonitorUsecase(monitorRepo, checkRepo, projectRepo, orgRepo, publisher)
	updated, err := uc.Update(context.Background(), usecase.UpdateMonitorInput{
		UserID:      "member-1",
		MonitorID:   "mon-1",
		IntervalSec: &newInterval,
	})

	assert.NoError(t, err)
	assert.Equal(t, 120, updated.IntervalSec)
	assert.Equal(t, "https://old.example.com", updated.URL)
	assert.Equal(t, "old@email.com", updated.ChannelTarget)
	publisher.AssertCalled(t, "Publish", mock.Anything, "", domain.MonitorSyncUpdated, mock.Anything)
}

func TestMonitorUsecase_Delete_AdminAllowed_MemberForbidden(t *testing.T) {
	monitorRepo := new(mockMonitorRepo)
	checkRepo := new(mockMonitorCheckRepo)
	projectRepo := new(mockProjectRepo)
	orgRepo := new(mockOrganizationRepo)
	publisher := new(mockMonitorSyncPublisher)

	existing := &domain.Monitor{ID: "mon-1", ProjectID: "proj-1"}
	monitorRepo.On("GetByID", mock.Anything, "mon-1").Return(existing, nil)
	projectRepo.On("GetByID", mock.Anything, "proj-1").Return(&domain.Project{ID: "proj-1", OrganizationID: "org-1"}, nil)
	stubOrgRole(orgRepo, "org-1", "member-1", domain.RoleMember)
	stubOrgRole(orgRepo, "org-1", "admin-1", domain.RoleAdmin)
	monitorRepo.On("Delete", mock.Anything, "mon-1").Return(nil)
	publisher.On("Publish", mock.Anything, "", domain.MonitorSyncDeleted, mock.Anything).Return(nil)

	uc := usecase.NewMonitorUsecase(monitorRepo, checkRepo, projectRepo, orgRepo, publisher)

	err := uc.Delete(context.Background(), usecase.DeleteMonitorInput{UserID: "member-1", MonitorID: "mon-1"})
	assert.ErrorIs(t, err, usecase.ErrForbidden)
	monitorRepo.AssertNotCalled(t, "Delete", mock.Anything, mock.Anything)
	publisher.AssertNotCalled(t, "Publish", mock.Anything, mock.Anything, mock.Anything, mock.Anything)

	err = uc.Delete(context.Background(), usecase.DeleteMonitorInput{UserID: "admin-1", MonitorID: "mon-1"})
	assert.NoError(t, err)
	publisher.AssertCalled(t, "Publish", mock.Anything, "", domain.MonitorSyncDeleted, mock.Anything)
}
