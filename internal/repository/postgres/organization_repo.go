package postgres

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/MohdFarhanS/sentinelix-backend/internal/domain"
)

const pgUniqueViolationCode = "23505"

type OrganizationRepository struct {
	db *pgxpool.Pool
}

func NewOrganizationRepository(db *pgxpool.Pool) *OrganizationRepository {
	return &OrganizationRepository{db: db}
}

func isUniqueViolation(err error) bool {
	var pgErr *pgconn.PgError
	return errors.As(err, &pgErr) && pgErr.Code == pgUniqueViolationCode
}

// CreateWithOwner atomically creates the organization, adds ownerUserID as owner,
// and seeds a default workspace_settings row.
func (r *OrganizationRepository) CreateWithOwner(ctx context.Context, org *domain.Organization, ownerUserID string) error {
	tx, err := r.db.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	err = tx.QueryRow(ctx, `
		INSERT INTO organizations (name, slug)
		VALUES ($1, $2)
		RETURNING id, created_at
	`, org.Name, org.Slug).Scan(&org.ID, &org.CreatedAt)
	if err != nil {
		return err
	}

	if _, err = tx.Exec(ctx, `
		INSERT INTO organization_members (organization_id, user_id, role)
		VALUES ($1, $2, $3)
	`, org.ID, ownerUserID, domain.RoleOwner); err != nil {
		return err
	}

	if _, err = tx.Exec(ctx, `
		INSERT INTO workspace_settings (organization_id)
		VALUES ($1)
		ON CONFLICT (organization_id) DO NOTHING
	`, org.ID); err != nil {
		return err
	}

	if err := tx.Commit(ctx); err != nil {
		return err
	}

	org.Role = domain.RoleOwner
	return nil
}

func (r *OrganizationRepository) GetByID(ctx context.Context, id string) (*domain.Organization, error) {
	var org domain.Organization
	err := r.db.QueryRow(ctx, `
		SELECT id, name, slug, created_at
		FROM organizations
		WHERE id = $1
	`, id).Scan(&org.ID, &org.Name, &org.Slug, &org.CreatedAt)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, domain.ErrOrganizationNotFound
		}
		return nil, err
	}
	return &org, nil
}

func (r *OrganizationRepository) ListByUserID(ctx context.Context, userID string) ([]*domain.Organization, error) {
	rows, err := r.db.Query(ctx, `
		SELECT o.id, o.name, o.slug, om.role, o.created_at
		FROM organizations o
		INNER JOIN organization_members om ON om.organization_id = o.id
		WHERE om.user_id = $1
		ORDER BY o.created_at ASC, o.id ASC
	`, userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var orgs []*domain.Organization
	for rows.Next() {
		var org domain.Organization
		if err := rows.Scan(&org.ID, &org.Name, &org.Slug, &org.Role, &org.CreatedAt); err != nil {
			return nil, err
		}
		orgs = append(orgs, &org)
	}
	return orgs, rows.Err()
}

func (r *OrganizationRepository) GetMember(ctx context.Context, orgID, userID string) (*domain.OrganizationMember, error) {
	var m domain.OrganizationMember
	err := r.db.QueryRow(ctx, `
		SELECT om.organization_id, om.user_id, u.email, om.role, om.created_at
		FROM organization_members om
		INNER JOIN users u ON u.id = om.user_id
		WHERE om.organization_id = $1 AND om.user_id = $2
	`, orgID, userID).Scan(&m.OrganizationID, &m.UserID, &m.Email, &m.Role, &m.CreatedAt)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, domain.ErrNotOrganizationMember
		}
		return nil, err
	}
	return &m, nil
}

func (r *OrganizationRepository) ListMembers(ctx context.Context, orgID string) ([]*domain.OrganizationMember, error) {
	rows, err := r.db.Query(ctx, `
		SELECT om.organization_id, om.user_id, u.email, om.role, om.created_at
		FROM organization_members om
		INNER JOIN users u ON u.id = om.user_id
		WHERE om.organization_id = $1
		ORDER BY om.created_at ASC, u.email ASC
	`, orgID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var members []*domain.OrganizationMember
	for rows.Next() {
		var m domain.OrganizationMember
		if err := rows.Scan(&m.OrganizationID, &m.UserID, &m.Email, &m.Role, &m.CreatedAt); err != nil {
			return nil, err
		}
		members = append(members, &m)
	}
	return members, rows.Err()
}

func (r *OrganizationRepository) AddMember(ctx context.Context, orgID, userID, role string) error {
	_, err := r.db.Exec(ctx, `
		INSERT INTO organization_members (organization_id, user_id, role)
		VALUES ($1, $2, $3)
	`, orgID, userID, role)
	if err != nil {
		if isUniqueViolation(err) {
			return domain.ErrAlreadyMember
		}
		return err
	}
	return nil
}

// UpdateMemberRole updates a member's role under row-level locks to prevent
// concurrent demotion of the last owner.
func (r *OrganizationRepository) UpdateMemberRole(ctx context.Context, orgID, userID, role string) error {
	tx, err := r.db.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	currentRole, ownerCount, err := lockOrgMembersForMutation(ctx, tx, orgID, userID)
	if err != nil {
		return err
	}
	if currentRole == "" {
		return domain.ErrMemberNotFound
	}
	if currentRole == domain.RoleOwner && role != domain.RoleOwner && ownerCount <= 1 {
		return domain.ErrCannotDemoteLastOwner
	}

	if _, err := tx.Exec(ctx, `
		UPDATE organization_members
		SET role = $3
		WHERE organization_id = $1 AND user_id = $2
	`, orgID, userID, role); err != nil {
		return err
	}

	return tx.Commit(ctx)
}

// RemoveMember removes a member under row-level locks to guarantee an
// organization can never lose its last owner.
func (r *OrganizationRepository) RemoveMember(ctx context.Context, orgID, userID string) error {
	tx, err := r.db.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	currentRole, ownerCount, err := lockOrgMembersForMutation(ctx, tx, orgID, userID)
	if err != nil {
		return err
	}
	if currentRole == "" {
		return domain.ErrMemberNotFound
	}
	if currentRole == domain.RoleOwner && ownerCount <= 1 {
		return domain.ErrCannotRemoveLastOwner
	}

	if _, err := tx.Exec(ctx, `
		DELETE FROM organization_members
		WHERE organization_id = $1 AND user_id = $2
	`, orgID, userID); err != nil {
		return err
	}

	return tx.Commit(ctx)
}

func lockOrgMembersForMutation(ctx context.Context, tx pgx.Tx, orgID, targetUserID string) (targetRole string, ownerCount int, err error) {
	rows, err := tx.Query(ctx, `
		SELECT user_id, role
		FROM organization_members
		WHERE organization_id = $1
		FOR UPDATE
	`, orgID)
	if err != nil {
		return "", 0, err
	}
	defer rows.Close()

	for rows.Next() {
		var uid, role string
		if scanErr := rows.Scan(&uid, &role); scanErr != nil {
			return "", 0, scanErr
		}
		if role == domain.RoleOwner {
			ownerCount++
		}
		if uid == targetUserID {
			targetRole = role
		}
	}
	if err := rows.Err(); err != nil {
		return "", 0, err
	}
	return targetRole, ownerCount, nil
}

func (r *OrganizationRepository) CountMembers(ctx context.Context, orgID string) (int, error) {
	var count int
	if err := r.db.QueryRow(ctx, `
		SELECT COUNT(*) FROM organization_members WHERE organization_id = $1
	`, orgID).Scan(&count); err != nil {
		return 0, err
	}
	return count, nil
}

func (r *OrganizationRepository) CountDistinctMembers(ctx context.Context) (int, error) {
	var count int
	if err := r.db.QueryRow(ctx, `
		SELECT COUNT(DISTINCT user_id) FROM organization_members
	`).Scan(&count); err != nil {
		return 0, err
	}
	return count, nil
}

// Count satisfies usecase.SeatCounter using active distinct organization members.
func (r *OrganizationRepository) Count(ctx context.Context) (int, error) {
	return r.CountDistinctMembers(ctx)
}

func (r *OrganizationRepository) IsMemberOfAnyOrganization(ctx context.Context, userID string) (bool, error) {
	var exists bool
	if err := r.db.QueryRow(ctx, `
		SELECT EXISTS (SELECT 1 FROM organization_members WHERE user_id = $1)
	`, userID).Scan(&exists); err != nil {
		return false, err
	}
	return exists, nil
}

func (r *OrganizationRepository) CreateInvitation(ctx context.Context, inv *domain.OrganizationInvitation) error {
	return r.db.QueryRow(ctx, `
		INSERT INTO organization_invitations (organization_id, email, role, token_hash, invited_by, expires_at)
		VALUES ($1, $2, $3, $4, $5, $6)
		RETURNING id, created_at
	`, inv.OrganizationID, inv.Email, inv.Role, inv.TokenHash, inv.InvitedBy, inv.ExpiresAt).
		Scan(&inv.ID, &inv.CreatedAt)
}

func (r *OrganizationRepository) FindInvitationByTokenHash(ctx context.Context, tokenHash string) (*domain.OrganizationInvitation, error) {
	var inv domain.OrganizationInvitation
	err := r.db.QueryRow(ctx, `
		SELECT id, organization_id, email, role, token_hash, invited_by, expires_at, accepted_at, created_at
		FROM organization_invitations
		WHERE token_hash = $1
	`, tokenHash).Scan(
		&inv.ID,
		&inv.OrganizationID,
		&inv.Email,
		&inv.Role,
		&inv.TokenHash,
		&inv.InvitedBy,
		&inv.ExpiresAt,
		&inv.AcceptedAt,
		&inv.CreatedAt,
	)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, domain.ErrInvitationNotFound
		}
		return nil, err
	}
	return &inv, nil
}

func (r *OrganizationRepository) ListPendingInvitations(ctx context.Context, orgID string) ([]*domain.OrganizationInvitation, error) {
	rows, err := r.db.Query(ctx, `
		SELECT id, organization_id, email, role, token_hash, invited_by, expires_at, accepted_at, created_at
		FROM organization_invitations
		WHERE organization_id = $1
		  AND accepted_at IS NULL
		  AND expires_at > now()
		ORDER BY created_at DESC
	`, orgID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var invitations []*domain.OrganizationInvitation
	for rows.Next() {
		var inv domain.OrganizationInvitation
		if err := rows.Scan(
			&inv.ID,
			&inv.OrganizationID,
			&inv.Email,
			&inv.Role,
			&inv.TokenHash,
			&inv.InvitedBy,
			&inv.ExpiresAt,
			&inv.AcceptedAt,
			&inv.CreatedAt,
		); err != nil {
			return nil, err
		}
		invitations = append(invitations, &inv)
	}
	return invitations, rows.Err()
}

func (r *OrganizationRepository) CountPendingInvitations(ctx context.Context, orgID string) (int, error) {
	var count int
	if err := r.db.QueryRow(ctx, `
		SELECT COUNT(*)
		FROM organization_invitations
		WHERE organization_id = $1
		  AND accepted_at IS NULL
		  AND expires_at > now()
	`, orgID).Scan(&count); err != nil {
		return 0, err
	}
	return count, nil
}

func (r *OrganizationRepository) DeleteInvitation(ctx context.Context, orgID, invitationID string) error {
	tag, err := r.db.Exec(ctx, `
		DELETE FROM organization_invitations
		WHERE id = $1 AND organization_id = $2 AND accepted_at IS NULL
	`, invitationID, orgID)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return domain.ErrInvitationNotFound
	}
	return nil
}

// AcceptInvitation atomically validates, marks accepted, and inserts membership
// inside a single transaction with row locking to prevent double-accept races.
func (r *OrganizationRepository) AcceptInvitation(ctx context.Context, invitationID, userID string) error {
	tx, err := r.db.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	var orgID, role string
	var expiresAt time.Time
	var acceptedAt *time.Time

	err = tx.QueryRow(ctx, `
		SELECT organization_id, role, expires_at, accepted_at
		FROM organization_invitations
		WHERE id = $1
		FOR UPDATE
	`, invitationID).Scan(&orgID, &role, &expiresAt, &acceptedAt)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return domain.ErrInvitationNotFound
		}
		return err
	}

	if acceptedAt != nil {
		return domain.ErrInvitationAlreadyUsed
	}
	if time.Now().UTC().After(expiresAt) {
		return domain.ErrInvitationExpired
	}

	if _, err := tx.Exec(ctx, `
		INSERT INTO organization_members (organization_id, user_id, role)
		VALUES ($1, $2, $3)
	`, orgID, userID, role); err != nil {
		if isUniqueViolation(err) {
			return domain.ErrAlreadyMember
		}
		return err
	}

	if _, err := tx.Exec(ctx, `
		UPDATE organization_invitations
		SET accepted_at = now()
		WHERE id = $1
	`, invitationID); err != nil {
		return err
	}

	return tx.Commit(ctx)
}
