package handler

import (
	"encoding/json"
	"net/http"

	"github.com/sachin-sivadasan/ledgerguard/internal/domain/repository"
	"github.com/sachin-sivadasan/ledgerguard/internal/interfaces/http/middleware"
	"github.com/sachin-sivadasan/ledgerguard/pkg/apierror"
)

type IntegrationStatusHandler struct {
	partnerRepo repository.PartnerAccountRepository
}

func NewIntegrationStatusHandler(partnerRepo repository.PartnerAccountRepository) *IntegrationStatusHandler {
	return &IntegrationStatusHandler{
		partnerRepo: partnerRepo,
	}
}

// GetStatus returns the current integration status for the user.
// GET /api/v1/integrations/shopify/status
func (h *IntegrationStatusHandler) GetStatus(w http.ResponseWriter, r *http.Request) {
	user := middleware.UserFromContext(r.Context())
	if user == nil {
		apierror.WriteStatus(w, http.StatusUnauthorized, "authentication required")
		return
	}

	account, lookupErr := resolvePartnerAccount(r, h.partnerRepo)
	if lookupErr != nil {
		// Not connected
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]interface{}{
			"connected":  false,
			"partner_id": nil,
		})
		return
	}

	// Connected
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]interface{}{
		"connected":        true,
		"partner_id":       account.PartnerID,
		"integration_type": account.IntegrationType.String(),
		"connected_at":     account.CreatedAt,
	})
}
