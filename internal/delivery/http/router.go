package http

import (
	"net/http"

	"github.com/go-chi/chi/v5"
	"github.com/go-chi/chi/v5/middleware"

	"github.com/MohdFarhanS/sentinelix-backend/internal/domain"
	"github.com/MohdFarhanS/sentinelix-backend/internal/usecase"
	"github.com/MohdFarhanS/sentinelix-backend/pkg/jwt"
)

func NewRouter(
	authHandler *AuthHandler,
	ingestHandler *IngestHandler,
	projectHandler *ProjectHandler,
	issueHandler *IssueHandler,
	alertRuleHandler *AlertRuleHandler,
	monitorHandler *MonitorHandler,
	organizationHandler *OrganizationHandler,
	licenseHandler *LicenseHandler,
	wsHandler *WSHandler,
	orgChecker usecase.OrgMembershipChecker,
	jwtManager *jwt.Manager,
	dashboardRateLimiter domain.RateLimiter,
	frontendURL string,
) *chi.Mux {
	r := chi.NewRouter()

	r.Use(middleware.Logger)
	r.Use(middleware.Recoverer)
	r.Use(CORSMiddleware(frontendURL))

	r.Get("/healthz", func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	})

	r.Route("/api/v1", func(r chi.Router) {
		// Public endpoints
		r.Get("/auth/bootstrap-status", authHandler.BootstrapStatus)
		r.Post("/auth/register", authHandler.Register)
		r.Post("/auth/login", authHandler.Login)
		r.Post("/auth/refresh", authHandler.Refresh)
		r.Post("/auth/logout", authHandler.Logout)
		r.Post("/auth/forgot-password", authHandler.ForgotPassword)
		r.Post("/auth/reset-password", authHandler.ResetPassword)
		r.Post("/ingest/event", ingestHandler.HandleIngestEvent)
		r.With(OptionalAuthMiddleware(jwtManager)).Post("/invitations/{token}/accept", organizationHandler.AcceptInvitation)

		// Protected dashboard endpoints (JWT cookie + per-user rate limit)
		r.Group(func(r chi.Router) {
			r.Use(AuthMiddleware(jwtManager))
			r.Use(DashboardRateLimitMiddleware(dashboardRateLimiter))

			// Organizations & RBAC team management
			r.Get("/organizations", organizationHandler.List)
			r.Post("/organizations", organizationHandler.Create)
			r.Route("/organizations/{orgId}", func(r chi.Router) {
				r.With(RequireOrgRole(orgChecker, domain.RoleMember)).Get("/members", organizationHandler.ListMembers)
				r.With(RequireOrgRole(orgChecker, domain.RoleAdmin)).Get("/invitations", organizationHandler.ListInvitations)
				r.With(RequireOrgRole(orgChecker, domain.RoleAdmin)).Post("/invitations", organizationHandler.CreateInvitation)
				r.With(RequireOrgRole(orgChecker, domain.RoleAdmin)).Delete("/invitations/{invitationId}", organizationHandler.RevokeInvitation)
				r.With(RequireOrgRole(orgChecker, domain.RoleOwner)).Patch("/members/{userId}", organizationHandler.UpdateMemberRole)
				r.With(RequireOrgRole(orgChecker, domain.RoleAdmin)).Delete("/members/{userId}", organizationHandler.RemoveMember)
			})

			r.Post("/projects", projectHandler.Create)
			r.Get("/projects", projectHandler.List)
			r.Post("/projects/{id}/rotate-key", projectHandler.RotateKey)
			r.Delete("/projects/{id}", projectHandler.Delete)
			r.Get("/projects/{projectId}/issues", issueHandler.List)
			r.Get("/issues/{id}", issueHandler.GetByID)
			r.Patch("/issues/{id}", issueHandler.UpdateStatus)
			r.Get("/issues/{id}/events", issueHandler.ListEvents)
			r.Post("/projects/{projectId}/alert-rules", alertRuleHandler.Create)
			r.Get("/projects/{projectId}/alert-rules", alertRuleHandler.List)
			r.Patch("/alert-rules/{id}", alertRuleHandler.Update)
			r.Delete("/alert-rules/{id}", alertRuleHandler.Delete)
			r.Post("/projects/{projectId}/monitors", monitorHandler.Create)
			r.Get("/projects/{projectId}/monitors", monitorHandler.List)
			r.Get("/monitors/{id}", monitorHandler.GetByID)
			r.Patch("/monitors/{id}", monitorHandler.Update)
			r.Delete("/monitors/{id}", monitorHandler.Delete)
			r.Get("/monitors/{id}/checks", monitorHandler.ListChecks)
			r.Get("/license", licenseHandler.Get)
			r.Get("/ws/projects/{id}", wsHandler.HandleConnection(frontendURL))
		})
	})

	return r
}
