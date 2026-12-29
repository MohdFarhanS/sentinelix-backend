package http

import (
	"encoding/json"
	"errors"
	"net/http"

	"github.com/MohdFarhanS/sentinelix-backend/internal/domain"
	"github.com/MohdFarhanS/sentinelix-backend/internal/usecase"
)

// refreshTokenCookiePath — SENGAJA beda dari Path access token ("/").
// Refresh token cuma perlu dikirim browser ke endpoint /auth/refresh &
// /auth/logout, jadi Path-nya dipersempit ke situ — mengecilkan attack
// surface (makin jarang token sensitif ini "ikut lewat" di request lain).
const refreshTokenCookiePath = "/api/v1/auth"

type AuthHandler struct {
	authUsecase  *usecase.AuthUsecase
	secureCookie bool
}

func NewAuthHandler(authUsecase *usecase.AuthUsecase, secureCookie bool) *AuthHandler {
	return &AuthHandler{authUsecase: authUsecase, secureCookie: secureCookie}
}

type registerRequest struct {
	Email       string `json:"email"`
	Password    string `json:"password"`
	InviteToken string `json:"invite_token,omitempty"`
}

type errorResponse struct {
	Error struct {
		Code    string `json:"code"`
		Message string `json:"message"`
	} `json:"error"`
}

func writeError(w http.ResponseWriter, status int, code, message string) {
	resp := errorResponse{}
	resp.Error.Code = code
	resp.Error.Message = message
	writeJSON(w, status, resp)
}

func writeJSON(w http.ResponseWriter, status int, payload interface{}) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(payload)
}

// cookieSameSite — frontend (Vercel) dan backend (Render) berada di site
// yang BEDA di production (bukan cuma beda port seperti local dev), jadi
// ini genuine cross-site request dari sudut pandang browser. SameSite=Lax
// TIDAK PERNAH dikirim browser pada request fetch/XHR lintas-site (cuma
// dikecualikan untuk navigasi halaman penuh) — harus SameSite=None supaya
// cookie ikut terkirim di request API biasa.
//
// SameSite=None WAJIB berpasangan dengan Secure=true (browser menolak
// cookie-nya kalau tidak) — makanya field ini dipetakan dari flag yang
// SAMA dengan Secure (h.secureCookie), bukan hardcode terpisah. Di local
// dev (secureCookie=false, http://localhost), tetap pakai Lax karena
// frontend-backend di situ same-site (port beda tidak dihitung beda site).
func (h *AuthHandler) cookieSameSite() http.SameSite {
	if h.secureCookie {
		return http.SameSiteNoneMode
	}
	return http.SameSiteLaxMode
}

// setAuthCookies & clearAuthCookies dipusatkan di sini — dipakai Login,
// Refresh, DAN error path Refresh (token invalid tetap harus dibersihkan
// dari browser, bukan dibiarkan nyangkut) — hindari duplikasi http.SetCookie
// 4x di tempat berbeda dengan risiko field-nya beda-beda tipis (misal lupa
// Secure di salah satu).
func (h *AuthHandler) setAuthCookies(w http.ResponseWriter, out *usecase.LoginOutput) {
	http.SetCookie(w, &http.Cookie{
		Name:     AccessTokenCookieName,
		Value:    out.AccessToken,
		Path:     "/",
		HttpOnly: true,
		Secure:   h.secureCookie,
		SameSite: h.cookieSameSite(),
		MaxAge:   int(out.ExpiresIn),
	})
	http.SetCookie(w, &http.Cookie{
		Name:     RefreshTokenCookieName,
		Value:    out.RefreshToken,
		Path:     refreshTokenCookiePath,
		HttpOnly: true,
		Secure:   h.secureCookie,
		SameSite: h.cookieSameSite(),
		MaxAge:   int(out.RefreshExpiresIn),
	})
}

func (h *AuthHandler) clearAuthCookies(w http.ResponseWriter) {
	http.SetCookie(w, &http.Cookie{
		Name: AccessTokenCookieName, Value: "", Path: "/",
		HttpOnly: true, Secure: h.secureCookie, SameSite: h.cookieSameSite(), MaxAge: -1,
	})
	http.SetCookie(w, &http.Cookie{
		Name: RefreshTokenCookieName, Value: "", Path: refreshTokenCookiePath,
		HttpOnly: true, Secure: h.secureCookie, SameSite: h.cookieSameSite(), MaxAge: -1,
	})
}

func (h *AuthHandler) BootstrapStatus(w http.ResponseWriter, r *http.Request) {
	status, err := h.authUsecase.BootstrapStatus(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, "INTERNAL_ERROR", "Failed to determine bootstrap status")
		return
	}
	writeJSON(w, http.StatusOK, status)
}

func (h *AuthHandler) Register(w http.ResponseWriter, r *http.Request) {
	var req registerRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "INVALID_BODY", "Invalid request body")
		return
	}

	out, err := h.authUsecase.Register(r.Context(), usecase.RegisterInput{
		Email:       req.Email,
		Password:    req.Password,
		InviteToken: req.InviteToken,
		IP:          extractClientIP(r),
	})
	if err != nil {
		var pwErr *domain.PasswordValidationError
		switch {
		case errors.As(err, &pwErr):
			writeError(w, http.StatusBadRequest, "WEAK_PASSWORD", pwErr.Error())
		case errors.Is(err, domain.ErrInvalidEmail):
			writeError(w, http.StatusBadRequest, "INVALID_EMAIL", "A valid email address is required")
		case errors.Is(err, domain.ErrPublicSignupDisabled):
			writeError(w, http.StatusForbidden, "SIGNUP_DISABLED", "Public signup is disabled. Ask an administrator for an invitation.")
		case errors.Is(err, domain.ErrInvitationEmailMismatch):
			writeError(w, http.StatusForbidden, "EMAIL_MISMATCH", "Email address does not match this invitation")
		case errors.Is(err, domain.ErrSeatLimitReached):
			writeError(w, http.StatusForbidden, "SEAT_LIMIT_REACHED", "Active license seat limit has been reached")
		case errors.Is(err, domain.ErrInvitationNotFound):
			writeError(w, http.StatusNotFound, "INVITATION_NOT_FOUND", "Invitation not found")
		case errors.Is(err, domain.ErrInvitationExpired):
			writeError(w, http.StatusGone, "INVITATION_EXPIRED", "Invitation has expired")
		case errors.Is(err, domain.ErrInvitationAlreadyUsed):
			writeError(w, http.StatusConflict, "INVITATION_ALREADY_USED", "Invitation has already been accepted")
		case errors.Is(err, domain.ErrEmailAlreadyExist):
			writeError(w, http.StatusConflict, "EMAIL_EXISTS", "Email is already registered")
		case errors.Is(err, usecase.ErrRateLimited):
			writeError(w, http.StatusTooManyRequests, "RATE_LIMITED", "Too many registration attempts, please try again later")
		default:
			writeError(w, http.StatusInternalServerError, "INTERNAL_ERROR", "Something went wrong on our end")
		}
		return
	}

	resp := map[string]string{
		"id":    out.ID,
		"email": out.Email,
	}
	if out.OrganizationID != "" {
		resp["organization_id"] = out.OrganizationID
	}
	if out.Role != "" {
		resp["role"] = out.Role
	}
	writeJSON(w, http.StatusCreated, resp)
}

type loginRequest struct {
	Email    string `json:"email"`
	Password string `json:"password"`
}

func (h *AuthHandler) Login(w http.ResponseWriter, r *http.Request) {
	var req loginRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "INVALID_BODY", "Invalid request body")
		return
	}

	out, err := h.authUsecase.Login(r.Context(), usecase.LoginInput{
		Email:    req.Email,
		Password: req.Password,
		IP:       extractClientIP(r),
	})
	if err != nil {
		switch {
		case errors.Is(err, domain.ErrInvalidCredential):
			writeError(w, http.StatusUnauthorized, "INVALID_CREDENTIAL", "Invalid email or password")
		case errors.Is(err, usecase.ErrRateLimited):
			writeError(w, http.StatusTooManyRequests, "RATE_LIMITED", "Too many login attempts, please try again later")
		default:
			writeError(w, http.StatusInternalServerError, "INTERNAL_ERROR", "Something went wrong on our end")
		}
		return
	}

	h.setAuthCookies(w, out)
	writeJSON(w, http.StatusOK, map[string]interface{}{
		"access_token": out.AccessToken,
		"expires_in":   out.ExpiresIn,
	})
}

// Refresh — endpoint baru (Sprint 9). Baca refresh token dari cookie
// (BUKAN dari body — refresh token tidak pernah dikirim balik ke client
// lewat JSON, cuma lewat httpOnly cookie), validasi & rotasi lewat
// usecase, set cookie baru.
func (h *AuthHandler) Refresh(w http.ResponseWriter, r *http.Request) {
	cookie, err := r.Cookie(RefreshTokenCookieName)
	if err != nil {
		writeError(w, http.StatusUnauthorized, "UNAUTHORIZED", "Refresh token not found")
		return
	}

	out, err := h.authUsecase.Refresh(r.Context(), cookie.Value)
	if err != nil {
		// Token invalid/expired/revoked — bersihkan cookie di browser juga,
		// jangan biarkan client terus-terusan ngirim token yang sudah pasti
		// ditolak.
		h.clearAuthCookies(w)
		switch {
		case errors.Is(err, domain.ErrRefreshTokenNotFound),
			errors.Is(err, domain.ErrRefreshTokenExpired),
			errors.Is(err, domain.ErrRefreshTokenRevoked):
			writeError(w, http.StatusUnauthorized, "INVALID_REFRESH_TOKEN", "Session expired, please login again")
		default:
			writeError(w, http.StatusInternalServerError, "INTERNAL_ERROR", "Something went wrong on our end")
		}
		return
	}

	h.setAuthCookies(w, out)
	writeJSON(w, http.StatusOK, map[string]interface{}{
		"access_token": out.AccessToken,
		"expires_in":   out.ExpiresIn,
	})
}

// Logout — sekarang revoke refresh token di DB (Sprint 9), bukan cuma
// hapus cookie di browser. Tetap tidak butuh AuthMiddleware (idempotent,
// aman dipanggil walau access token sudah invalid/expired) — kalau
// refresh token cookie tidak ada/sudah invalid, tetap dianggap "berhasil
// logout" (best-effort, error dari usecase sengaja diabaikan di sini).
func (h *AuthHandler) Logout(w http.ResponseWriter, r *http.Request) {
	if cookie, err := r.Cookie(RefreshTokenCookieName); err == nil {
		_ = h.authUsecase.Logout(r.Context(), cookie.Value)
	}
	h.clearAuthCookies(w)
	writeJSON(w, http.StatusOK, map[string]string{"message": "logged out"})
}

type forgotPasswordRequest struct {
	Email string `json:"email"`
}

func (h *AuthHandler) ForgotPassword(w http.ResponseWriter, r *http.Request) {
	var req forgotPasswordRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "INVALID_BODY", "Invalid request body")
		return
	}

	err := h.authUsecase.ForgotPassword(r.Context(), usecase.ForgotPasswordInput{
		Email: req.Email,
		IP:    extractClientIP(r),
	})
	if err != nil {
		switch {
		case errors.Is(err, domain.ErrInvalidEmail):
			writeError(w, http.StatusBadRequest, "INVALID_EMAIL", "A valid email address is required")
		case errors.Is(err, usecase.ErrRateLimited):
			writeError(w, http.StatusTooManyRequests, "RATE_LIMITED", "Too many password reset requests, please try again later")
		default:
			writeError(w, http.StatusInternalServerError, "INTERNAL_ERROR", "Something went wrong on our end")
		}
		return
	}

	writeJSON(w, http.StatusOK, map[string]string{
		"message": "If an account with that email exists, a password reset link has been sent.",
	})
}

type resetPasswordRequest struct {
	Token    string `json:"token"`
	Password string `json:"password"`
}

func (h *AuthHandler) ResetPassword(w http.ResponseWriter, r *http.Request) {
	var req resetPasswordRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "INVALID_BODY", "Invalid request body")
		return
	}

	err := h.authUsecase.ResetPassword(r.Context(), usecase.ResetPasswordInput{
		Token:    req.Token,
		Password: req.Password,
		IP:       extractClientIP(r),
	})
	if err != nil {
		var pwErr *domain.PasswordValidationError
		switch {
		case errors.As(err, &pwErr):
			writeError(w, http.StatusBadRequest, "WEAK_PASSWORD", pwErr.Error())
		case errors.Is(err, domain.ErrPasswordResetTokenInvalid),
			errors.Is(err, domain.ErrPasswordResetTokenExpired),
			errors.Is(err, domain.ErrPasswordResetTokenUsed):
			writeError(w, http.StatusBadRequest, "INVALID_RESET_TOKEN", "Password reset token is invalid or has expired")
		case errors.Is(err, usecase.ErrRateLimited):
			writeError(w, http.StatusTooManyRequests, "RATE_LIMITED", "Too many password reset attempts, please try again later")
		default:
			writeError(w, http.StatusInternalServerError, "INTERNAL_ERROR", "Something went wrong on our end")
		}
		return
	}

	h.clearAuthCookies(w)
	writeJSON(w, http.StatusOK, map[string]string{
		"message": "Password has been reset successfully. Please login with your new password.",
	})
}