package http

import (
	"context"
	"errors"
	"net/http"

	"github.com/go-chi/chi/v5"

	"github.com/MohdFarhanS/sentinelix-backend/internal/domain"
	"github.com/MohdFarhanS/sentinelix-backend/internal/usecase"
	"github.com/MohdFarhanS/sentinelix-backend/pkg/jwt"
)

const orgMemberContextKey contextKey = "org_member"

// OptionalAuthMiddleware parses the access_token cookie when present and valid,
// attaching userID to the request context without rejecting unauthenticated callers.
func OptionalAuthMiddleware(jwtManager *jwt.Manager) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if jwtManager != nil {
				if cookie, err := r.Cookie(AccessTokenCookieName); err == nil && cookie.Value != "" {
					if claims, verifyErr := jwtManager.Verify(cookie.Value); verifyErr == nil {
						ctx := context.WithValue(r.Context(), userIDContextKey, claims.UserID)
						next.ServeHTTP(w, r.WithContext(ctx))
						return
					}
				}
			}
			next.ServeHTTP(w, r)
		})
	}
}

// RequireOrgRole enforces organization membership and minimum RBAC role at the
// HTTP boundary for routes containing the {orgId} path parameter.
func RequireOrgRole(checker usecase.OrgMembershipChecker, minRole string) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			userID, ok := UserIDFromContext(r.Context())
			if !ok {
				writeError(w, http.StatusUnauthorized, "UNAUTHORIZED", "User not authenticated")
				return
			}

			orgID := chi.URLParam(r, "orgId")
			member, err := usecase.AuthorizeOrgRole(r.Context(), checker, orgID, userID, minRole)
			if err != nil {
				if errors.Is(err, usecase.ErrForbidden) {
					writeError(w, http.StatusForbidden, "FORBIDDEN", "Insufficient organization permissions")
					return
				}
				writeError(w, http.StatusInternalServerError, "INTERNAL_ERROR", "Failed to verify organization permissions")
				return
			}

			ctx := context.WithValue(r.Context(), orgMemberContextKey, member)
			next.ServeHTTP(w, r.WithContext(ctx))
		})
	}
}

func OrgMemberFromContext(ctx context.Context) (*domain.OrganizationMember, bool) {
	member, ok := ctx.Value(orgMemberContextKey).(*domain.OrganizationMember)
	return member, ok
}
