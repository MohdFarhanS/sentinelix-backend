package postgres

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/MohdFarhanS/sentinelix-backend/internal/domain"
)

type ProjectRepository struct {
	db *pgxpool.Pool
}

func NewProjectRepository(db *pgxpool.Pool) *ProjectRepository {
	return &ProjectRepository{db: db}
}

func (r *ProjectRepository) GetByAPIKeyHash(ctx context.Context, apiKeyHash string) (*domain.Project, error) {
	query := `
		SELECT id, COALESCE(user_id::text, ''), organization_id, name, slug, api_key_hash, api_key_prefix, created_at
		FROM projects
		WHERE api_key_hash = $1
	`

	var p domain.Project
	err := r.db.QueryRow(ctx, query, apiKeyHash).Scan(
		&p.ID, &p.UserID, &p.OrganizationID, &p.Name, &p.Slug, &p.APIKeyHash, &p.APIKeyPrefix, &p.CreatedAt,
	)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, domain.ErrProjectNotFound
		}
		return nil, err
	}
	return &p, nil
}

func (r *ProjectRepository) Create(ctx context.Context, p *domain.Project) error {
	var userID any
	if p.UserID != "" {
		userID = p.UserID
	}

	query := `
		INSERT INTO projects (user_id, organization_id, name, slug, api_key_hash, api_key_prefix)
		VALUES ($1, $2, $3, $4, $5, $6)
		RETURNING id, created_at
	`
	return r.db.QueryRow(ctx, query, userID, p.OrganizationID, p.Name, p.Slug, p.APIKeyHash, p.APIKeyPrefix).
		Scan(&p.ID, &p.CreatedAt)
}

func (r *ProjectRepository) GetByID(ctx context.Context, id string) (*domain.Project, error) {
	query := `
		SELECT id, COALESCE(user_id::text, ''), organization_id, name, slug, api_key_hash, api_key_prefix, created_at
		FROM projects
		WHERE id = $1
	`
	var p domain.Project
	err := r.db.QueryRow(ctx, query, id).Scan(
		&p.ID, &p.UserID, &p.OrganizationID, &p.Name, &p.Slug, &p.APIKeyHash, &p.APIKeyPrefix, &p.CreatedAt,
	)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, domain.ErrProjectNotFound
		}
		return nil, err
	}
	return &p, nil
}

func (r *ProjectRepository) ListByUserID(ctx context.Context, userID string) ([]*domain.Project, error) {
	query := `
		SELECT p.id, COALESCE(p.user_id::text, ''), p.organization_id, p.name, p.slug, p.api_key_hash, p.api_key_prefix, p.created_at
		FROM projects p
		INNER JOIN organization_members om ON om.organization_id = p.organization_id
		WHERE om.user_id = $1
		ORDER BY p.created_at DESC
	`
	rows, err := r.db.Query(ctx, query, userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var projects []*domain.Project
	for rows.Next() {
		var p domain.Project
		if err := rows.Scan(&p.ID, &p.UserID, &p.OrganizationID, &p.Name, &p.Slug, &p.APIKeyHash, &p.APIKeyPrefix, &p.CreatedAt); err != nil {
			return nil, err
		}
		projects = append(projects, &p)
	}
	return projects, rows.Err()
}

func (r *ProjectRepository) ListByOrganizationID(ctx context.Context, orgID string) ([]*domain.Project, error) {
	query := `
		SELECT id, COALESCE(user_id::text, ''), organization_id, name, slug, api_key_hash, api_key_prefix, created_at
		FROM projects
		WHERE organization_id = $1
		ORDER BY created_at DESC
	`
	rows, err := r.db.Query(ctx, query, orgID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var projects []*domain.Project
	for rows.Next() {
		var p domain.Project
		if err := rows.Scan(&p.ID, &p.UserID, &p.OrganizationID, &p.Name, &p.Slug, &p.APIKeyHash, &p.APIKeyPrefix, &p.CreatedAt); err != nil {
			return nil, err
		}
		projects = append(projects, &p)
	}
	return projects, rows.Err()
}

func (r *ProjectRepository) UpdateAPIKey(ctx context.Context, id, apiKeyHash, apiKeyPrefix string) error {
	query := `
		UPDATE projects
		SET api_key_hash = $2, api_key_prefix = $3
		WHERE id = $1
	`
	tag, err := r.db.Exec(ctx, query, id, apiKeyHash, apiKeyPrefix)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return domain.ErrProjectNotFound
	}
	return nil
}

func (r *ProjectRepository) Delete(ctx context.Context, id string) error {
	query := `DELETE FROM projects WHERE id = $1`
	_, err := r.db.Exec(ctx, query, id)
	return err
}
