package usecase

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"regexp"
	"strings"

	"github.com/MohdFarhanS/sentinelix-backend/internal/domain"
	"github.com/rs/zerolog"
)

// ProjectOrgReader abstracts organization queries needed by ProjectUsecase.
// Satisfied by domain.OrganizationRepository.
type ProjectOrgReader interface {
	OrgMembershipChecker
	ListByUserID(ctx context.Context, userID string) ([]*domain.Organization, error)
}

// APIKeyCacheInvalidator evicts a cached project entry keyed by its old API key hash.
// Satisfied by *redisrepo.CachedProjectRepository.
type APIKeyCacheInvalidator interface {
	InvalidateAPIKeyCache(ctx context.Context, apiKeyHash string) error
}

type ProjectUsecase struct {
	projectRepo         domain.ProjectRepository
	orgRepo             ProjectOrgReader
	auditLogRepo        domain.AuditLogRepository
	keyCacheInvalidator APIKeyCacheInvalidator
	logger              zerolog.Logger
}

func NewProjectUsecase(
	projectRepo domain.ProjectRepository,
	orgRepo ProjectOrgReader,
	auditLogRepo domain.AuditLogRepository,
	keyCacheInvalidator APIKeyCacheInvalidator,
	logger zerolog.Logger,
) *ProjectUsecase {
	return &ProjectUsecase{
		projectRepo:         projectRepo,
		orgRepo:             orgRepo,
		auditLogRepo:        auditLogRepo,
		keyCacheInvalidator: keyCacheInvalidator,
		logger:              logger,
	}
}

func (uc *ProjectUsecase) writeAuditLog(ctx context.Context, actorUserID, action, resourceID string, metadata map[string]any) {
	if err := uc.auditLogRepo.Create(ctx, &domain.AuditLog{
		ActorUserID:  &actorUserID,
		Action:       action,
		ResourceType: domain.ResourceTypeProject,
		ResourceID:   resourceID,
		Metadata:     metadata,
	}); err != nil {
		uc.logger.Error().
			Err(err).
			Str("action", action).
			Str("resource_id", resourceID).
			Str("actor_user_id", actorUserID).
			Msg("failed to write audit log")
	}
}

type CreateProjectInput struct {
	UserID         string
	OrganizationID string
	Name           string
}

type CreateProjectOutput struct {
	ID             string
	OrganizationID string
	Name           string
	Slug           string
	APIKey         string
	APIKeyPrefix   string
}

var slugSanitizer = regexp.MustCompile(`[^a-z0-9]+`)

func slugify(name string) string {
	s := strings.ToLower(strings.TrimSpace(name))
	s = slugSanitizer.ReplaceAllString(s, "-")
	s = strings.Trim(s, "-")
	if s == "" {
		s = "project"
	}
	return s
}

const APIKeyPrefix = "si_live_"
const apiKeyDisplayPrefixLen = 14 // e.g. "si_live_a1b2c3" (fits VARCHAR(16))

func generateAPIKey() (plaintext, hash, prefix string, err error) {
	raw := make([]byte, 16)
	if _, err := rand.Read(raw); err != nil {
		return "", "", "", err
	}
	plaintext = APIKeyPrefix + hex.EncodeToString(raw)
	sum := sha256.Sum256([]byte(plaintext))
	hash = hex.EncodeToString(sum[:])
	prefix = plaintext[:apiKeyDisplayPrefixLen]
	return plaintext, hash, prefix, nil
}

func randomSlugSuffix() string {
	raw := make([]byte, 3)
	_, _ = rand.Read(raw)
	return hex.EncodeToString(raw)
}

func (uc *ProjectUsecase) Create(ctx context.Context, in CreateProjectInput) (*CreateProjectOutput, error) {
	orgID := strings.TrimSpace(in.OrganizationID)
	if orgID != "" {
		if _, err := AuthorizeOrgRole(ctx, uc.orgRepo, orgID, in.UserID, domain.RoleMember); err != nil {
			return nil, err
		}
	} else {
		if uc.orgRepo == nil {
			return nil, domain.ErrOrganizationNotFound
		}
		orgs, err := uc.orgRepo.ListByUserID(ctx, in.UserID)
		if err != nil {
			return nil, err
		}
		if len(orgs) == 0 {
			return nil, domain.ErrOrganizationNotFound
		}
		orgID = orgs[0].ID
	}

	apiKey, apiKeyHash, apiKeyPrefix, err := generateAPIKey()
	if err != nil {
		return nil, err
	}

	p := &domain.Project{
		UserID:         in.UserID,
		OrganizationID: orgID,
		Name:           in.Name,
		Slug:           slugify(in.Name) + "-" + randomSlugSuffix(),
		APIKeyHash:     apiKeyHash,
		APIKeyPrefix:   apiKeyPrefix,
	}

	if err := uc.projectRepo.Create(ctx, p); err != nil {
		return nil, err
	}

	uc.writeAuditLog(ctx, in.UserID, domain.ActionProjectAPIKeyCreated, p.ID, map[string]any{
		"project_name":    p.Name,
		"organization_id": p.OrganizationID,
	})

	return &CreateProjectOutput{
		ID:             p.ID,
		OrganizationID: p.OrganizationID,
		Name:           p.Name,
		Slug:           p.Slug,
		APIKey:         apiKey,
		APIKeyPrefix:   p.APIKeyPrefix,
	}, nil
}

type ProjectSummary struct {
	ID             string `json:"id"`
	OrganizationID string `json:"organization_id"`
	Name           string `json:"name"`
	Slug           string `json:"slug"`
	APIKeyPrefix   string `json:"api_key_prefix,omitempty"`
}

func (uc *ProjectUsecase) List(ctx context.Context, userID string, orgID ...string) ([]ProjectSummary, error) {
	var projects []*domain.Project
	var err error

	selectedOrg := ""
	if len(orgID) > 0 {
		selectedOrg = strings.TrimSpace(orgID[0])
	}

	if selectedOrg != "" {
		if _, err := AuthorizeOrgRole(ctx, uc.orgRepo, selectedOrg, userID, domain.RoleMember); err != nil {
			return nil, err
		}
		projects, err = uc.projectRepo.ListByOrganizationID(ctx, selectedOrg)
	} else {
		projects, err = uc.projectRepo.ListByUserID(ctx, userID)
	}
	if err != nil {
		return nil, err
	}

	summaries := make([]ProjectSummary, 0, len(projects))
	for _, p := range projects {
		summaries = append(summaries, ProjectSummary{
			ID:             p.ID,
			OrganizationID: p.OrganizationID,
			Name:           p.Name,
			Slug:           p.Slug,
			APIKeyPrefix:   p.APIKeyPrefix,
		})
	}
	return summaries, nil
}

// VerifyOwnership checks that userID is at least a member of the project's organization.
func (uc *ProjectUsecase) VerifyOwnership(ctx context.Context, userID, projectID string) error {
	_, _, err := AuthorizeProjectRole(ctx, uc.projectRepo, uc.orgRepo, userID, projectID, domain.RoleMember)
	return err
}

type RotateAPIKeyOutput struct {
	ID             string
	OrganizationID string
	Name           string
	Slug           string
	APIKey         string
	APIKeyPrefix   string
}

// RotateAPIKey generates a new project API key, updates the stored hash and
// display prefix without deleting issue history, invalidates the old key from
// Redis ingest cache, and writes an audit log entry. Requires admin or owner role.
func (uc *ProjectUsecase) RotateAPIKey(ctx context.Context, userID, projectID string) (*RotateAPIKeyOutput, error) {
	project, _, err := AuthorizeProjectRole(ctx, uc.projectRepo, uc.orgRepo, userID, projectID, domain.RoleAdmin)
	if err != nil {
		return nil, err
	}

	oldHash := project.APIKeyHash
	newAPIKey, newHash, newPrefix, err := generateAPIKey()
	if err != nil {
		return nil, err
	}

	if err := uc.projectRepo.UpdateAPIKey(ctx, project.ID, newHash, newPrefix); err != nil {
		return nil, err
	}

	if uc.keyCacheInvalidator != nil && oldHash != "" {
		if cacheErr := uc.keyCacheInvalidator.InvalidateAPIKeyCache(ctx, oldHash); cacheErr != nil {
			uc.logger.Error().
				Err(cacheErr).
				Str("project_id", project.ID).
				Msg("failed to invalidate rotated project api key cache")
		}
	}

	// Never record the raw API key or its hash in audit logs.
	uc.writeAuditLog(ctx, userID, domain.ActionProjectKeyRotated, project.ID, map[string]any{
		"project_name":    project.Name,
		"organization_id": project.OrganizationID,
		"api_key_prefix":  newPrefix,
	})

	return &RotateAPIKeyOutput{
		ID:             project.ID,
		OrganizationID: project.OrganizationID,
		Name:           project.Name,
		Slug:           project.Slug,
		APIKey:         newAPIKey,
		APIKeyPrefix:   newPrefix,
	}, nil
}

// Delete requires admin or owner role in the project's organization.
// Members are denied with ErrForbidden.
func (uc *ProjectUsecase) Delete(ctx context.Context, userID, projectID string) error {
	project, _, err := AuthorizeProjectRole(ctx, uc.projectRepo, uc.orgRepo, userID, projectID, domain.RoleAdmin)
	if err != nil {
		return err
	}

	if err := uc.projectRepo.Delete(ctx, projectID); err != nil {
		return err
	}

	if uc.keyCacheInvalidator != nil && project.APIKeyHash != "" {
		if cacheErr := uc.keyCacheInvalidator.InvalidateAPIKeyCache(ctx, project.APIKeyHash); cacheErr != nil {
			uc.logger.Error().
				Err(cacheErr).
				Str("project_id", project.ID).
				Msg("failed to invalidate deleted project api key cache")
		}
	}

	uc.writeAuditLog(ctx, userID, domain.ActionProjectDeleted, project.ID, map[string]any{
		"project_name":    project.Name,
		"organization_id": project.OrganizationID,
	})

	return nil
}
