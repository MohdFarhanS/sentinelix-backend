package http

import (
	"net/http"

	"github.com/MohdFarhanS/sentinelix-backend/internal/usecase"
)

type LicenseHandler struct {
	licenseUsecase *usecase.LicenseUsecase
}

func NewLicenseHandler(licenseUsecase *usecase.LicenseUsecase) *LicenseHandler {
	return &LicenseHandler{licenseUsecase: licenseUsecase}
}

func (h *LicenseHandler) Get(w http.ResponseWriter, r *http.Request) {
	if _, ok := UserIDFromContext(r.Context()); !ok {
		writeError(w, http.StatusUnauthorized, "UNAUTHORIZED", "User not authenticated")
		return
	}

	out, err := h.licenseUsecase.GetStatus(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, "INTERNAL_ERROR", "Failed to fetch license status")
		return
	}

	writeJSON(w, http.StatusOK, out)
}
