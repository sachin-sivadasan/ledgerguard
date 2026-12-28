package handler

import (
	"context"
	"encoding/json"

	"github.com/google/uuid"
	"go.uber.org/zap"

	"github.com/sachin-sivadasan/ledgerguard/internal/infrastructure/logging"
	"net/http"

	"github.com/sachin-sivadasan/ledgerguard/internal/domain/entity"
	"github.com/sachin-sivadasan/ledgerguard/internal/domain/repository"
	"github.com/sachin-sivadasan/ledgerguard/internal/domain/valueobject"
	"github.com/sachin-sivadasan/ledgerguard/internal/interfaces/http/middleware"
	"github.com/sachin-sivadasan/ledgerguard/pkg/apierror"
)

// IntegrationAuditor records attaching or removing the Partner API credential.
//
// This is the credential the entire product reads revenue through, so its
// lifecycle is the highest-value non-admin thing in the audit log: adding one
// starts data flowing, removing one stops it, and replacing one changes whose
// data arrives.
type IntegrationAuditor interface {
	LogIntegrationConnect(ctx context.Context, userID uuid.UUID, partnerID, integrationType, ipAddress, userAgent string)
	LogIntegrationDisconnect(ctx context.Context, userID, partnerAccountID uuid.UUID, ipAddress, userAgent string)
}

type ManualTokenHandler struct {
	encryptor   Encryptor
	partnerRepo repository.PartnerAccountRepository
	auditor     IntegrationAuditor
}

// SetAuditor supplies the activity audit sink.
func (h *ManualTokenHandler) SetAuditor(a IntegrationAuditor) { h.auditor = a }

func NewManualTokenHandler(encryptor Encryptor, partnerRepo repository.PartnerAccountRepository) *ManualTokenHandler {
	return &ManualTokenHandler{
		encryptor:   encryptor,
		partnerRepo: partnerRepo,
	}
}

type addTokenRequest struct {
	Token     string `json:"token"`
	PartnerID string `json:"partner_id"`
	Name      string `json:"name"`
}

// AddToken handles adding a manual partner token.
// POST /api/v1/integrations/shopify/token
func (h *ManualTokenHandler) AddToken(w http.ResponseWriter, r *http.Request) {
	user := middleware.UserFromContext(r.Context())
	if user == nil {
		apierror.WriteStatus(w, http.StatusUnauthorized, "authentication required")
		return
	}

	var req addTokenRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		apierror.WriteStatus(w, http.StatusBadRequest, "invalid request body")
		return
	}

	if req.Token == "" {
		apierror.WriteStatus(w, http.StatusBadRequest, "token is required")
		return
	}

	if req.PartnerID == "" {
		apierror.WriteStatus(w, http.StatusBadRequest, "partner_id is required")
		return
	}

	// Encrypt token
	encryptedToken, err := h.encryptor.Encrypt([]byte(req.Token))
	if err != nil {
		apierror.WriteStatus(w, http.StatusInternalServerError, "failed to encrypt token")
		return
	}

	// Check if account already exists
	existingAccount, lookupErr := resolvePartnerAccount(r, h.partnerRepo)
	if lookupErr == nil && existingAccount != nil {
		// Update existing account
		existingAccount.PartnerID = req.PartnerID
		existingAccount.EncryptedAccessToken = encryptedToken
		existingAccount.IntegrationType = valueobject.IntegrationTypeManual
		existingAccount.Name = req.Name

		if err := h.partnerRepo.Update(r.Context(), existingAccount); err != nil {
			apierror.WriteStatus(w, http.StatusInternalServerError, "failed to update partner account")
			return
		}

		w.Header().Set("Content-Type", "application/json")
		// A REPLACED credential, which is the case most worth recording: the
		// account keeps its id while the token behind it changes.
		if h.auditor != nil {
			h.auditor.LogIntegrationConnect(r.Context(), user.ID, req.PartnerID,
				"manual_token_replaced", r.RemoteAddr, r.UserAgent())
		}

		w.WriteHeader(http.StatusOK)
		json.NewEncoder(w).Encode(map[string]interface{}{
			"message":      "Manual token updated successfully",
			"id":           existingAccount.ID.String(),
			"partner_id":   req.PartnerID,
			"name":         req.Name,
			"masked_token": maskToken(req.Token),
		})
		return
	}

	// Resolve org from context (set by OrgContextMW)
	org := middleware.OrgFromContext(r.Context())
	if org == nil {
		apierror.WriteStatus(w, http.StatusBadRequest, "organization context required")
		return
	}

	// Create new account
	account := entity.NewPartnerAccount(user.ID, org.ID, req.PartnerID, valueobject.IntegrationTypeManual, encryptedToken)
	account.Name = req.Name

	if err := h.partnerRepo.Create(r.Context(), account); err != nil {
		apierror.WriteStatus(w, http.StatusInternalServerError, "failed to save partner account")
		return
	}

	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusCreated)
	json.NewEncoder(w).Encode(map[string]interface{}{
		"message":      "Manual token added successfully",
		"id":           account.ID.String(),
		"partner_id":   req.PartnerID,
		"name":         req.Name,
		"masked_token": maskToken(req.Token),
	})
}

// GetToken retrieves the current token info (masked).
// GET /api/v1/integrations/shopify/token
func (h *ManualTokenHandler) GetToken(w http.ResponseWriter, r *http.Request) {
	user := middleware.UserFromContext(r.Context())
	if user == nil {
		apierror.WriteStatus(w, http.StatusUnauthorized, "authentication required")
		return
	}

	account, lookupErr := resolvePartnerAccount(r, h.partnerRepo)
	if lookupErr != nil {
		apierror.WriteStatus(w, lookupErr.statusCode, lookupErr.message)
		return
	}

	// Decrypt token to show masked version
	decryptedToken, err := h.encryptor.Decrypt(account.EncryptedAccessToken)
	if err != nil {
		apierror.WriteStatus(w, http.StatusInternalServerError, "failed to decrypt token")
		return
	}

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]interface{}{
		"id":               account.ID.String(),
		"partner_id":       account.PartnerID,
		"name":             account.Name,
		"integration_type": account.IntegrationType.String(),
		"masked_token":     maskToken(string(decryptedToken)),
		"created_at":       account.CreatedAt,
	})
}

// RevokeToken deletes the partner account and token.
// DELETE /api/v1/integrations/shopify/token
func (h *ManualTokenHandler) RevokeToken(w http.ResponseWriter, r *http.Request) {
	user := middleware.UserFromContext(r.Context())
	if user == nil {
		apierror.WriteStatus(w, http.StatusUnauthorized, "authentication required")
		return
	}

	// Read the account id BEFORE deleting it. The audit helper takes the
	// partner account id, and after the delete there is nothing to read it
	// from — the first version of this passed user.ID in that position, which
	// would have recorded a real-looking id that identifies the wrong object
	// entirely. A failed lookup leaves it nil rather than inventing one.
	var partnerAccountID *uuid.UUID
	if existing, err := h.partnerRepo.FindByUserID(r.Context(), user.ID); err == nil && existing != nil {
		id := existing.ID
		partnerAccountID = &id
	}

	if err := h.partnerRepo.Delete(r.Context(), user.ID); err != nil {
		apierror.WriteStatus(w, http.StatusNotFound, "no partner account found")
		return
	}

	// Recorded after the delete succeeds. Removing this credential stops every
	// sync for the account, so "revenue data stopped arriving on the 14th" needs
	// an answer that is not a guess.
	if h.auditor != nil && partnerAccountID != nil {
		h.auditor.LogIntegrationDisconnect(r.Context(), user.ID, *partnerAccountID,
			r.RemoteAddr, r.UserAgent())
	} else if h.auditor != nil {
		logging.FromContext(r.Context()).Warn(
			"partner account disconnect not audited: account id could not be read before the delete",
			zap.String("user_id", user.ID.String()))
	}

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]interface{}{
		"message": "Token revoked successfully",
	})
}

// maskToken returns a masked version of the token showing only last 4 characters.
func maskToken(token string) string {
	if len(token) <= 4 {
		return "***..." + token
	}
	return "***..." + token[len(token)-4:]
}
