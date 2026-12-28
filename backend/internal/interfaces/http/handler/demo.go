package handler

import (
	"encoding/json"
	"net/http"

	"github.com/sachin-sivadasan/ledgerguard/internal/application/service"
	"github.com/sachin-sivadasan/ledgerguard/internal/domain/repository"
	"github.com/sachin-sivadasan/ledgerguard/internal/infrastructure/logging"
	"github.com/sachin-sivadasan/ledgerguard/internal/interfaces/http/middleware"
	"github.com/sachin-sivadasan/ledgerguard/pkg/apierror"
	"go.uber.org/zap"
)

// DemoHandler turns demo mode on and off for the caller's partner account.
//
// There is no "get" endpoint: the demo app's presence in GET /api/v1/apps, where
// it carries is_demo, IS the state. Demo mode was previously a client-side flag
// that persisted nowhere, so a reload lost it.
type DemoHandler struct {
	demoSvc     *service.DemoService
	partnerRepo repository.PartnerAccountRepository
}

func NewDemoHandler(demoSvc *service.DemoService, partnerRepo repository.PartnerAccountRepository) *DemoHandler {
	return &DemoHandler{demoSvc: demoSvc, partnerRepo: partnerRepo}
}

// Enable seeds the demo app, replacing any existing one.
// POST /api/v1/demo
//
// Enabling twice is safe and deliberately re-seeds: the fixture's dates are
// offsets from the seeding instant, so an old demo app shows every store months
// past due.
func (h *DemoHandler) Enable(w http.ResponseWriter, r *http.Request) {
	if middleware.UserFromContext(r.Context()) == nil {
		apierror.WriteStatus(w, http.StatusUnauthorized, "authentication required")
		return
	}

	account, lookupErr := resolvePartnerAccount(r, h.partnerRepo)
	if lookupErr != nil {
		apierror.WriteStatus(w, lookupErr.statusCode, lookupErr.message)
		return
	}

	app, err := h.demoSvc.Enable(r.Context(), account.ID)
	if err != nil {
		logging.FromContext(r.Context()).Error("failed to enable demo mode",
			zap.String("partner_account_id", account.ID.String()), zap.Error(err))
		apierror.WriteStatus(w, http.StatusInternalServerError, "failed to enable demo mode")
		return
	}

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]interface{}{
		"uuid":    app.ID.String(),
		"id":      extractNumericAppID(app.PartnerAppID),
		"name":    app.Name,
		"is_demo": true,
	})
}

// Disable removes the demo app and everything derived from it.
// DELETE /api/v1/demo
//
// Disabling when demo mode is already off is not an error — the client's toggle
// may be out of step with the server, and the end state is the same either way.
func (h *DemoHandler) Disable(w http.ResponseWriter, r *http.Request) {
	if middleware.UserFromContext(r.Context()) == nil {
		apierror.WriteStatus(w, http.StatusUnauthorized, "authentication required")
		return
	}

	account, lookupErr := resolvePartnerAccount(r, h.partnerRepo)
	if lookupErr != nil {
		apierror.WriteStatus(w, lookupErr.statusCode, lookupErr.message)
		return
	}

	if err := h.demoSvc.Disable(r.Context(), account.ID); err != nil {
		logging.FromContext(r.Context()).Error("failed to disable demo mode",
			zap.String("partner_account_id", account.ID.String()), zap.Error(err))
		apierror.WriteStatus(w, http.StatusInternalServerError, "failed to disable demo mode")
		return
	}

	w.WriteHeader(http.StatusNoContent)
}
