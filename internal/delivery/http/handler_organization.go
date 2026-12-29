package http

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/rs/zerolog"

	"github.com/MohdFarhanS/sentinelix-backend/internal/domain"
	"github.com/MohdFarhanS/sentinelix-backend/internal/usecase"
)

type OrganizationHandler struct {
	orgUsecase *usecase.OrganizationUsecase
	logger     zerolog.Logger
}

func NewOrganizationHandler(orgUsecase *usecase.OrganizationUsecase, logger zerolog.Logger) *OrganizationHandler {
	return &OrganizationHandler{
		orgUsecase: orgUsecase,
		logger:     logger,
	}
}

type organizationResponse struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	Slug      string `json:"slug"`
	Role      string `json:"role,omitempty"`
	CreatedAt string `json:"created_at"`
}

type memberResponse struct {
	OrganizationID string `json:"organization_id"`
	UserID         string `json:"user_id"`
	Email          string `json:"email"`
	Role           string `json:"role"`
	CreatedAt      string `json:"created_at"`
}

type invitationResponse struct {
	ID             string  `json:"id"`
	OrganizationID string  `json:"organization_id"`
	Email          string  `json:"email"`
	Role           string  `json:"role"`
	InvitedBy      *string `json:"invited_by,omitempty"`
	ExpiresAt      string  `json:"expires_at"`
	CreatedAt      string  `json:"created_at"`
}

type createInvitationResponse struct {
	invitationResponse
	Token     string `json:"token"`
	InviteURL string `json:"invite_url"`
}

func toOrganizationResponse(o *domain.Organization) organizationResponse {
	return organizationResponse{
		ID:        o.ID,
		Name:      o.Name,
		Slug:      o.Slug,
		Role:      o.Role,
		CreatedAt: o.CreatedAt.UTC().Format(time.RFC3339),
	}
}

func toMemberResponse(m *domain.OrganizationMember) memberResponse {
	return memberResponse{
		OrganizationID: m.OrganizationID,
		UserID:         m.UserID,
		Email:          m.Email,
		Role:           m.Role,
		CreatedAt:      m.CreatedAt.UTC().Format(time.RFC3339),
	}
}

func toInvitationResponse(inv *domain.OrganizationInvitation) invitationResponse {
	return invitationResponse{
		ID:             inv.ID,
		OrganizationID: inv.OrganizationID,
		Email:          inv.Email,
		Role:           inv.Role,
		InvitedBy:      inv.InvitedBy,
		ExpiresAt:      inv.ExpiresAt.UTC().Format(time.RFC3339),
		CreatedAt:      inv.CreatedAt.UTC().Format(time.RFC3339),
	}
}

func (h *OrganizationHandler) writeOrgError(w http.ResponseWriter, err error) {
	var pwErr *domain.PasswordValidationError
	if errors.As(err, &pwErr) {
		writeError(w, http.StatusBadRequest, "WEAK_PASSWORD", pwErr.Error())
		return
	}

	switch {
	case errors.Is(err, usecase.ErrForbidden):
		writeError(w, http.StatusForbidden, "FORBIDDEN", "Insufficient organization permissions")
	case errors.Is(err, usecase.ErrRateLimited):
		writeError(w, http.StatusTooManyRequests, "RATE_LIMITED", "Too many attempts, please try again later")
	case errors.Is(err, domain.ErrSeatLimitReached):
		writeError(w, http.StatusForbidden, "SEAT_LIMIT_REACHED", "License seat limit reached. Upgrade your license or remove inactive members.")
	case errors.Is(err, domain.ErrInvitationEmailMismatch):
		writeError(w, http.StatusForbidden, "EMAIL_MISMATCH", "Signed-in account email does not match this invitation")
	case errors.Is(err, domain.ErrOrganizationNameRequired),
		errors.Is(err, domain.ErrInvalidRole),
		errors.Is(err, domain.ErrInvalidEmail):
		writeError(w, http.StatusBadRequest, "VALIDATION_ERROR", err.Error())
	case errors.Is(err, domain.ErrOrganizationNotFound):
		writeError(w, http.StatusNotFound, "ORGANIZATION_NOT_FOUND", "Organization not found")
	case errors.Is(err, domain.ErrMemberNotFound):
		writeError(w, http.StatusNotFound, "MEMBER_NOT_FOUND", "Member not found")
	case errors.Is(err, domain.ErrInvitationNotFound):
		writeError(w, http.StatusNotFound, "INVITATION_NOT_FOUND", "Invitation not found")
	case errors.Is(err, domain.ErrInvitationExpired):
		writeError(w, http.StatusGone, "INVITATION_EXPIRED", "Invitation has expired")
	case errors.Is(err, domain.ErrInvitationAlreadyUsed):
		writeError(w, http.StatusConflict, "INVITATION_ALREADY_USED", "Invitation has already been accepted")
	case errors.Is(err, domain.ErrAlreadyMember):
		writeError(w, http.StatusConflict, "ALREADY_MEMBER", "User is already a member of this organization")
	case errors.Is(err, domain.ErrEmailAlreadyExist):
		writeError(w, http.StatusConflict, "EMAIL_EXISTS", "An account with this email already exists; log in to accept the invitation")
	case errors.Is(err, domain.ErrCannotRemoveLastOwner),
		errors.Is(err, domain.ErrCannotDemoteLastOwner):
		writeError(w, http.StatusConflict, "LAST_OWNER_PROTECTED", err.Error())
	default:
		h.logger.Error().Err(err).Msg("unhandled organization usecase error")
		writeError(w, http.StatusInternalServerError, "INTERNAL_ERROR", "Something went wrong on our end")
	}
}

func (h *OrganizationHandler) List(w http.ResponseWriter, r *http.Request) {
	userID, ok := UserIDFromContext(r.Context())
	if !ok {
		writeError(w, http.StatusUnauthorized, "UNAUTHORIZED", "User not authenticated")
		return
	}

	orgs, err := h.orgUsecase.ListByUser(r.Context(), userID)
	if err != nil {
		h.writeOrgError(w, err)
		return
	}

	data := make([]organizationResponse, 0, len(orgs))
	for _, o := range orgs {
		data = append(data, toOrganizationResponse(o))
	}
	writeJSON(w, http.StatusOK, map[string]any{"data": data})
}

type createOrganizationRequest struct {
	Name string `json:"name"`
}

func (h *OrganizationHandler) Create(w http.ResponseWriter, r *http.Request) {
	userID, ok := UserIDFromContext(r.Context())
	if !ok {
		writeError(w, http.StatusUnauthorized, "UNAUTHORIZED", "User not authenticated")
		return
	}

	var req createOrganizationRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "INVALID_BODY", "Invalid request body")
		return
	}

	org, err := h.orgUsecase.Create(r.Context(), usecase.CreateOrganizationInput{
		UserID: userID,
		Name:   req.Name,
	})
	if err != nil {
		h.writeOrgError(w, err)
		return
	}

	writeJSON(w, http.StatusCreated, toOrganizationResponse(org))
}

func (h *OrganizationHandler) ListMembers(w http.ResponseWriter, r *http.Request) {
	userID, ok := UserIDFromContext(r.Context())
	if !ok {
		writeError(w, http.StatusUnauthorized, "UNAUTHORIZED", "User not authenticated")
		return
	}

	orgID := chi.URLParam(r, "orgId")
	members, err := h.orgUsecase.ListMembers(r.Context(), userID, orgID)
	if err != nil {
		h.writeOrgError(w, err)
		return
	}

	data := make([]memberResponse, 0, len(members))
	for _, m := range members {
		data = append(data, toMemberResponse(m))
	}
	writeJSON(w, http.StatusOK, map[string]any{"data": data})
}

func (h *OrganizationHandler) ListInvitations(w http.ResponseWriter, r *http.Request) {
	userID, ok := UserIDFromContext(r.Context())
	if !ok {
		writeError(w, http.StatusUnauthorized, "UNAUTHORIZED", "User not authenticated")
		return
	}

	orgID := chi.URLParam(r, "orgId")
	invitations, err := h.orgUsecase.ListPendingInvitations(r.Context(), userID, orgID)
	if err != nil {
		h.writeOrgError(w, err)
		return
	}

	data := make([]invitationResponse, 0, len(invitations))
	for _, inv := range invitations {
		data = append(data, toInvitationResponse(inv))
	}
	writeJSON(w, http.StatusOK, map[string]any{"data": data})
}

type createInvitationRequest struct {
	Email string `json:"email"`
	Role  string `json:"role"`
}

func (h *OrganizationHandler) CreateInvitation(w http.ResponseWriter, r *http.Request) {
	userID, ok := UserIDFromContext(r.Context())
	if !ok {
		writeError(w, http.StatusUnauthorized, "UNAUTHORIZED", "User not authenticated")
		return
	}

	orgID := chi.URLParam(r, "orgId")
	var req createInvitationRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "INVALID_BODY", "Invalid request body")
		return
	}

	out, err := h.orgUsecase.CreateInvitation(r.Context(), usecase.CreateInvitationInput{
		ActorUserID:    userID,
		OrganizationID: orgID,
		Email:          req.Email,
		Role:           req.Role,
	})
	if err != nil {
		h.writeOrgError(w, err)
		return
	}

	writeJSON(w, http.StatusCreated, createInvitationResponse{
		invitationResponse: toInvitationResponse(out.Invitation),
		Token:              out.Token,
		InviteURL:          out.InviteURL,
	})
}

func (h *OrganizationHandler) RevokeInvitation(w http.ResponseWriter, r *http.Request) {
	userID, ok := UserIDFromContext(r.Context())
	if !ok {
		writeError(w, http.StatusUnauthorized, "UNAUTHORIZED", "User not authenticated")
		return
	}

	orgID := chi.URLParam(r, "orgId")
	invitationID := chi.URLParam(r, "invitationId")
	if err := h.orgUsecase.RevokeInvitation(r.Context(), userID, orgID, invitationID); err != nil {
		h.writeOrgError(w, err)
		return
	}

	w.WriteHeader(http.StatusNoContent)
}

type updateMemberRoleRequest struct {
	Role string `json:"role"`
}

func (h *OrganizationHandler) UpdateMemberRole(w http.ResponseWriter, r *http.Request) {
	userID, ok := UserIDFromContext(r.Context())
	if !ok {
		writeError(w, http.StatusUnauthorized, "UNAUTHORIZED", "User not authenticated")
		return
	}

	orgID := chi.URLParam(r, "orgId")
	targetUserID := chi.URLParam(r, "userId")

	var req updateMemberRoleRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "INVALID_BODY", "Invalid request body")
		return
	}

	if err := h.orgUsecase.UpdateMemberRole(r.Context(), usecase.UpdateMemberRoleInput{
		ActorUserID:    userID,
		OrganizationID: orgID,
		TargetUserID:   targetUserID,
		Role:           req.Role,
	}); err != nil {
		h.writeOrgError(w, err)
		return
	}

	writeJSON(w, http.StatusOK, map[string]string{
		"organization_id": orgID,
		"user_id":         targetUserID,
		"role":            req.Role,
	})
}

func (h *OrganizationHandler) RemoveMember(w http.ResponseWriter, r *http.Request) {
	userID, ok := UserIDFromContext(r.Context())
	if !ok {
		writeError(w, http.StatusUnauthorized, "UNAUTHORIZED", "User not authenticated")
		return
	}

	orgID := chi.URLParam(r, "orgId")
	targetUserID := chi.URLParam(r, "userId")

	if err := h.orgUsecase.RemoveMember(r.Context(), usecase.RemoveMemberInput{
		ActorUserID:    userID,
		OrganizationID: orgID,
		TargetUserID:   targetUserID,
	}); err != nil {
		h.writeOrgError(w, err)
		return
	}

	w.WriteHeader(http.StatusNoContent)
}

type acceptInvitationRequest struct {
	Password string `json:"password"`
}

func (h *OrganizationHandler) AcceptInvitation(w http.ResponseWriter, r *http.Request) {
	token := chi.URLParam(r, "token")
	authUserID, _ := UserIDFromContext(r.Context())

	var req acceptInvitationRequest
	if r.Body != nil {
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil && !errors.Is(err, io.EOF) {
			writeError(w, http.StatusBadRequest, "INVALID_BODY", "Invalid request body")
			return
		}
	}

	out, err := h.orgUsecase.AcceptInvitation(r.Context(), usecase.AcceptInvitationInput{
		Token:               token,
		AuthenticatedUserID: authUserID,
		Password:            req.Password,
		IP:                  extractClientIP(r),
	})
	if err != nil {
		h.writeOrgError(w, err)
		return
	}

	writeJSON(w, http.StatusOK, out)
}
